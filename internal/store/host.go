package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"nodehub/internal/dnsname"

	"nodehub/internal/model"
)

const (
	HostScopeGlobal = model.HostScopeGlobal
	HostScopePool   = model.HostScopePool
	HostScopeShare  = model.HostScopeShare
)

var (
	// ErrHostExists is returned when a hostname is already pinned for the same
	// tenant and scope. The expression unique index is the authority.
	ErrHostExists = model.ErrHostExists

	// ErrHostScopeTargetNotFound wraps ErrNotFound so existing callers still
	// treat a missing pool/share target as "not found" while the API can tell
	// it apart from a missing host entry.
	ErrHostScopeTargetNotFound = model.ErrHostScopeTargetNotFound

	ErrInvalidHostname     = dnsname.ErrInvalidHostname
	ErrInvalidHostIP       = model.ErrInvalidHostIP
	ErrInvalidHostScope    = model.ErrInvalidHostScope
	ErrInvalidHostNote     = model.ErrInvalidHostNote
	ErrInvalidHostResolver = model.ErrInvalidHostResolver
)

// HostEntry/CreateHostInput/UpdateHostInput are neutral DTOs (see internal/model).
type HostEntry = model.HostEntry
type CreateHostInput = model.CreateHostInput
type UpdateHostInput = model.UpdateHostInput

type HostRepository struct {
	store *Store
}

func NewHostRepository(s *Store) *HostRepository {
	return &HostRepository{store: s}
}

// Create validates, normalizes and inserts one host entry. A pool/share scope
// target must already exist in the same tenant; a missing or cross-tenant
// target returns ErrNotFound before any row is written.
func (r *HostRepository) Create(ctx context.Context, scope TenantScope, in CreateHostInput) (*HostEntry, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	resolver, err := NormalizeHostResolver(in.Resolver)
	if err != nil {
		return nil, err
	}
	rawIP := in.IP
	if strings.TrimSpace(rawIP) == "" && resolver != "" {
		rawIP = "0.0.0.0"
	}
	ip, err := NormalizeHostIP(rawIP)
	if err != nil {
		return nil, err
	}
	hostname, err := model.NormalizeHostTarget(in.Hostname, ip, resolver)
	if err != nil {
		return nil, err
	}
	if err := ValidateHostScope(in.Scope, in.ScopeID); err != nil {
		return nil, err
	}
	if err := ValidateHostNote(in.Note); err != nil {
		return nil, err
	}
	note := strings.TrimSpace(in.Note)

	var scopeID any
	if in.Scope != HostScopeGlobal {
		id, err := parseUUID("host scope id", in.ScopeID)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidHostScope, err)
		}
		if err := r.ensureScopeTarget(ctx, r.store.pool, scope, in.Scope, id); err != nil {
			return nil, err
		}
		scopeID = id
	}

	h := HostEntry{
		ID:             uuid.NewString(),
		TenantID:       scope.TenantID,
		Hostname:       hostname,
		IP:             ip,
		Resolver:       resolver,
		Scope:          in.Scope,
		ScopeID:        in.ScopeID,
		Enabled:        in.Enabled,
		Note:           note,
		SourceLabel:    strings.TrimSpace(in.SourceLabel),
		SourceURL:      strings.TrimSpace(in.SourceURL),
		SourceSyncedAt: in.SourceSyncedAt,
	}
	if in.Scope == HostScopeGlobal {
		h.ScopeID = ""
	}
	row := r.store.pool.QueryRow(ctx,
		`INSERT INTO host_entries
		 (id, tenant_id, hostname, ip, resolver, scope, scope_id, enabled, note, source_label, source_url, source_synced_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		 RETURNING `+hostColumns,
		h.ID, h.TenantID, h.Hostname, h.IP, h.Resolver, h.Scope, scopeID, h.Enabled, h.Note,
		h.SourceLabel, h.SourceURL, h.SourceSyncedAt)
	scanned, err := scanHostRow(row, &h)
	if err != nil {
		if isHostUniqueViolation(err) {
			return nil, ErrHostExists
		}
		return nil, fmt.Errorf("create host entry: %w", err)
	}
	return scanned, nil
}

// Update applies a partial change to one tenant-owned host entry. It locks the
// row, merges the supplied fields with the stored values, re-validates the
// merged scope/scope_id pair and any new pool/share target, then writes once.
// Unknown ids and cross-tenant ids both return ErrNotFound.
func (r *HostRepository) Update(ctx context.Context, scope TenantScope, id string, in UpdateHostInput) (*HostEntry, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	hostID, err := parseUUID("host entry id", id)
	if err != nil {
		return nil, err
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin host entry update: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	row := tx.QueryRow(ctx,
		`SELECT `+hostColumns+` FROM host_entries
		 WHERE tenant_id = $1 AND id = $2
		 FOR UPDATE`,
		scope.TenantID, hostID)
	current, err := scanHostRow(row, &HostEntry{})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load host entry: %w", err)
	}

	next := *current
	if in.Resolver != nil {
		next.Resolver, err = NormalizeHostResolver(*in.Resolver)
		if err != nil {
			return nil, err
		}
	}
	if in.IP != nil {
		rawIP := *in.IP
		if strings.TrimSpace(rawIP) == "" && next.Resolver != "" {
			rawIP = "0.0.0.0"
		}
		next.IP, err = NormalizeHostIP(rawIP)
		if err != nil {
			return nil, err
		}
	}
	rawHostname := next.Hostname
	if in.Hostname != nil {
		rawHostname = *in.Hostname
	}
	next.Hostname, err = model.NormalizeHostTarget(rawHostname, next.IP, next.Resolver)
	if err != nil {
		return nil, err
	}
	if in.Scope != nil {
		next.Scope = strings.TrimSpace(*in.Scope)
		if next.Scope == HostScopeGlobal {
			if in.ScopeID != nil && strings.TrimSpace(*in.ScopeID) != "" {
				return nil, fmt.Errorf("%w: global scope must not have a scope id", ErrInvalidHostScope)
			}
			next.ScopeID = ""
		}
	}
	if in.ScopeID != nil {
		next.ScopeID = strings.TrimSpace(*in.ScopeID)
	}
	if in.Enabled != nil {
		next.Enabled = *in.Enabled
	}
	if in.Note != nil {
		if err := ValidateHostNote(*in.Note); err != nil {
			return nil, err
		}
		next.Note = strings.TrimSpace(*in.Note)
	}
	if in.SourceLabel != nil {
		next.SourceLabel = strings.TrimSpace(*in.SourceLabel)
	}
	if in.SourceURL != nil {
		next.SourceURL = strings.TrimSpace(*in.SourceURL)
	}
	if in.SourceSyncedAt != nil {
		next.SourceSyncedAt = in.SourceSyncedAt
	}
	if err := ValidateHostScope(next.Scope, next.ScopeID); err != nil {
		return nil, err
	}

	var scopeID any
	if next.Scope != HostScopeGlobal {
		target, err := parseUUID("host scope id", next.ScopeID)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidHostScope, err)
		}
		if err := r.ensureScopeTarget(ctx, tx, scope, next.Scope, target); err != nil {
			return nil, err
		}
		scopeID = target
	}

	row = tx.QueryRow(ctx,
		`UPDATE host_entries
		 SET hostname = $3, ip = $4, resolver = $5, scope = $6, scope_id = $7,
		     enabled = $8, note = $9, source_label = $10, source_url = $11, source_synced_at = $12,
		     updated_at = now()
		 WHERE tenant_id = $1 AND id = $2
		 RETURNING `+hostColumns,
		scope.TenantID, hostID, next.Hostname, next.IP, next.Resolver,
		next.Scope, scopeID, next.Enabled, next.Note,
		next.SourceLabel, next.SourceURL, next.SourceSyncedAt)
	updated, err := scanHostRow(row, &HostEntry{})
	if err != nil {
		if isHostUniqueViolation(err) {
			return nil, ErrHostExists
		}
		return nil, fmt.Errorf("update host entry: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit host entry update: %w", err)
	}
	return updated, nil
}

// List returns every host entry in the tenant, ordered by hostname then scope
// so API output and UI tables are stable.
func (r *HostRepository) List(ctx context.Context, scope TenantScope) ([]HostEntry, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT `+hostColumns+`
		 FROM host_entries
		 WHERE tenant_id = $1
		 ORDER BY hostname ASC, scope ASC, COALESCE(scope_id::text, '') ASC, id ASC`,
		scope.TenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]HostEntry, 0)
	for rows.Next() {
		h, err := scanHostRow(rows, &HostEntry{})
		if err != nil {
			return nil, err
		}
		out = append(out, *h)
	}
	return out, rows.Err()
}

// Delete removes one tenant-owned host entry. Unknown ids and cross-tenant ids
// both return ErrNotFound.
func (r *HostRepository) Delete(ctx context.Context, scope TenantScope, id string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	hostID, err := parseUUID("host entry id", id)
	if err != nil {
		return err
	}
	tag, err := r.store.pool.Exec(ctx,
		`DELETE FROM host_entries WHERE tenant_id = $1 AND id = $2`,
		scope.TenantID, hostID)
	if err != nil {
		return fmt.Errorf("delete host entry: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// EffectiveHosts resolves the enabled hosts that apply to one pool or share:
// all enabled global entries plus enabled entries bound to that exact scope.
// Pool/share entries override a global entry with the same hostname. The
// returned map is sorted only at render time; resolution itself is order
// independent.
func (r *HostRepository) EffectiveHosts(ctx context.Context, scope TenantScope, kind, scopeID string) (map[string]string, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	var (
		rows pgx.Rows
		err  error
	)
	if kind == HostScopeGlobal {
		if strings.TrimSpace(scopeID) != "" {
			return nil, fmt.Errorf("%w: global effective lookup must not have a scope id", ErrInvalidHostScope)
		}
		rows, err = r.store.pool.Query(ctx,
			`SELECT hostname, host(ip), scope
			 FROM host_entries
			 WHERE tenant_id = $1 AND enabled = true AND scope = 'global'
			 ORDER BY hostname ASC, id ASC`,
			scope.TenantID)
	} else {
		switch kind {
		case HostScopePool, HostScopeShare:
		default:
			return nil, fmt.Errorf("%w: effective lookup requires pool, share or global scope", ErrInvalidHostScope)
		}
		id, errParse := parseUUID("host scope id", scopeID)
		if errParse != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidHostScope, errParse)
		}
		rows, err = r.store.pool.Query(ctx,
			`SELECT hostname, host(ip), scope
			 FROM host_entries
			 WHERE tenant_id = $1
			   AND enabled = true
			   AND (scope = 'global' OR (scope = $2 AND scope_id = $3))
			 ORDER BY hostname ASC,
			          CASE WHEN scope = 'global' THEN 0 ELSE 1 END ASC,
			          id ASC`,
			scope.TenantID, kind, id)
	}
	if err != nil {
		return nil, fmt.Errorf("resolve effective hosts: %w", err)
	}
	defer rows.Close()

	out := make(map[string]string)
	for rows.Next() {
		var hostname, ip, entryScope string
		if err := rows.Scan(&hostname, &ip, &entryScope); err != nil {
			return nil, err
		}
		normalizedHost, err := NormalizeHostname(hostname)
		if err != nil {
			return nil, fmt.Errorf("resolve effective hosts: %w", err)
		}
		normalizedIP, err := NormalizeHostIP(ip)
		if err != nil {
			return nil, fmt.Errorf("resolve effective hosts: %w", err)
		}
		if normalizedIP == "0.0.0.0" {
			// Sentinel IP used for DoH-only resolver overrides; do not emit into static hosts.
			continue
		}
		out[normalizedHost] = normalizedIP
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// EffectiveResolvers returns per-domain custom DoH/DNS resolver mappings for a
// given pool, share, or global scope. Scoped overrides take precedence over global.
func (r *HostRepository) EffectiveResolvers(ctx context.Context, scope TenantScope, kind, scopeID string) (map[string]string, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	var (
		rows pgx.Rows
		err  error
	)
	if kind == HostScopeGlobal {
		if strings.TrimSpace(scopeID) != "" {
			return nil, fmt.Errorf("%w: global effective resolver lookup must not have a scope id", ErrInvalidHostScope)
		}
		rows, err = r.store.pool.Query(ctx,
			`SELECT hostname, resolver
			 FROM host_entries
			 WHERE tenant_id = $1 AND enabled = true AND resolver <> '' AND scope = 'global'
			 ORDER BY hostname ASC, id ASC`,
			scope.TenantID)
	} else {
		switch kind {
		case HostScopePool, HostScopeShare:
		default:
			return nil, fmt.Errorf("%w: effective resolver lookup requires pool, share or global scope", ErrInvalidHostScope)
		}
		id, errParse := parseUUID("host scope id", scopeID)
		if errParse != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidHostScope, errParse)
		}
		rows, err = r.store.pool.Query(ctx,
			`SELECT hostname, resolver
			 FROM host_entries
			 WHERE tenant_id = $1
			   AND enabled = true
			   AND resolver <> ''
			   AND (scope = 'global' OR (scope = $2 AND scope_id = $3))
			 ORDER BY hostname ASC,
			          CASE WHEN scope = 'global' THEN 0 ELSE 1 END ASC,
			          id ASC`,
			scope.TenantID, kind, id)
	}
	if err != nil {
		return nil, fmt.Errorf("resolve effective host resolvers: %w", err)
	}
	defer rows.Close()

	out := make(map[string]string)
	for rows.Next() {
		var hostname, resolver string
		if err := rows.Scan(&hostname, &resolver); err != nil {
			return nil, err
		}
		normalizedHost, err := NormalizeHostname(hostname)
		if err != nil {
			continue
		}
		trimmed := strings.TrimSpace(resolver)
		if trimmed != "" {
			out[normalizedHost] = trimmed
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// hostQueryer is satisfied by both *pgxpool.Pool and pgx.Tx so the same
// target-existence check runs in or out of a transaction.
type hostQueryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func (r *HostRepository) ensureScopeTarget(ctx context.Context, q hostQueryer, scope TenantScope, kind, id string) error {
	var query string
	switch kind {
	case HostScopePool:
		query = `SELECT EXISTS (SELECT 1 FROM pools WHERE tenant_id = $1 AND id = $2)`
	case HostScopeShare:
		query = `SELECT EXISTS (SELECT 1 FROM shares WHERE tenant_id = $1 AND id = $2)`
	default:
		return fmt.Errorf("%w: scope must be pool or share", ErrInvalidHostScope)
	}
	var exists bool
	if err := q.QueryRow(ctx, query, scope.TenantID, id).Scan(&exists); err != nil {
		return fmt.Errorf("validate host scope target: %w", err)
	}
	if !exists {
		return fmt.Errorf("%w: %s target not found", ErrHostScopeTargetNotFound, kind)
	}
	return nil
}

const hostColumns = `id::text, tenant_id::text, hostname, host(ip), resolver, scope,
	COALESCE(scope_id::text, ''), enabled, note, source_label, source_url, source_synced_at, created_at, updated_at`

type hostScanner interface {
	Scan(dest ...any) error
}

func scanHostRow(row hostScanner, h *HostEntry) (*HostEntry, error) {
	if err := row.Scan(&h.ID, &h.TenantID, &h.Hostname, &h.IP, &h.Resolver,
		&h.Scope, &h.ScopeID, &h.Enabled, &h.Note,
		&h.SourceLabel, &h.SourceURL, &h.SourceSyncedAt,
		&h.CreatedAt, &h.UpdatedAt); err != nil {
		return nil, err
	}
	return h, nil
}

// UpsertGlobalByHostname creates or updates a global host entry for hostname
// (case-insensitive) for idempotent GitHub520 / DoH bootstrap syncing.
func (r *HostRepository) UpsertGlobalByHostname(ctx context.Context, scope TenantScope, in CreateHostInput) (*HostEntry, bool, error) {
	if err := scope.Validate(); err != nil {
		return nil, false, err
	}
	hostname, err := NormalizeHostname(strings.TrimSpace(in.Hostname))
	if err != nil {
		return nil, false, err
	}
	in.Hostname = hostname
	in.Scope = HostScopeGlobal
	in.ScopeID = ""

	var existingID string
	err = r.store.pool.QueryRow(ctx, `
		SELECT id::text FROM host_entries
		WHERE tenant_id = $1 AND scope = 'global' AND lower(hostname) = lower($2)
		LIMIT 1
	`, scope.TenantID, hostname).Scan(&existingID)
	if errors.Is(err, pgx.ErrNoRows) {
		created, err := r.Create(ctx, scope, in)
		if err != nil {
			return nil, false, err
		}
		return created, true, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("find global host by hostname: %w", err)
	}
	ip := strings.TrimSpace(in.IP)
	note := in.Note
	sl := in.SourceLabel
	su := in.SourceURL
	enabled := in.Enabled
	updated, err := r.Update(ctx, scope, existingID, UpdateHostInput{
		IP:             &ip,
		Enabled:        &enabled,
		Note:           &note,
		SourceLabel:    &sl,
		SourceURL:      &su,
		SourceSyncedAt: in.SourceSyncedAt,
	})
	if err != nil {
		return nil, false, err
	}
	return updated, false, nil
}

func isHostUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return false
	}
	return strings.Contains(pgErr.ConstraintName, "host_entries_scope_uidx")
}

// NormalizeHostname validates a DNS name for use as a Mihomo/Clash hosts key.
// It rejects surrounding whitespace rather than silently trimming it, rejects
// trailing dots and wildcards (not supported in MVP), lowercases the result and
// enforces the 1..253 byte / 1..63 byte label limits with ASCII
// letters, digits and hyphens only.
func NormalizeHostname(raw string) (string, error) { return dnsname.Normalize(raw) }

// NormalizeHostIP parses an IPv4/IPv6 literal and returns its canonical string.
// CIDR notation, zones and surrounding whitespace are rejected.
func NormalizeHostIP(raw string) (string, error) { return model.NormalizeHostIP(raw) }

func ValidateHostScope(scope, scopeID string) error { return model.ValidateHostScope(scope, scopeID) }

func ValidateHostNote(note string) error { return model.ValidateHostNote(note) }

func NormalizeHostResolver(raw string) (string, error) { return model.NormalizeHostResolver(raw) }
