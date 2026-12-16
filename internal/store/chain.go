package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"haomesh/internal/model"
	"haomesh/internal/query"
)

const (
	ChainRoleEntry = model.ChainRoleEntry
	ChainRoleRelay = model.ChainRoleRelay
	ChainRoleExit  = model.ChainRoleExit

	// MinChainHops and MaxChainHops bound an ordered chain. Two hops is the
	// smallest useful entry -> exit link; more than eight is rejected to keep
	// render and latency predictable.
	MinChainHops = model.MinChainHops
	MaxChainHops = model.MaxChainHops
)

// ErrChainNameTaken means another chain in the same tenant already uses the
// name. Names are a per-tenant human key, not an identity.
var ErrChainNameTaken = model.ErrChainNameTaken

// ChainHop is one ordered selector in a chain. Position starts at 1; role is
// derived from position unless explicitly supplied at creation.
// ChainHop and Chain are neutral delivery DTOs (see internal/model).
type ChainHop = model.ChainHop
type Chain = model.Chain

// CreateChainHopInput/CreateChainInput/UpdateChainInput are neutral DTOs (see internal/model).
type CreateChainHopInput = model.CreateChainHopInput
type CreateChainInput = model.CreateChainInput
type UpdateChainInput = model.UpdateChainInput

type ChainRepository struct {
	store *Store
}

func NewChainRepository(s *Store) *ChainRepository {
	return &ChainRepository{store: s}
}

// Create inserts a chain and its hops in one transaction. Roles are derived
// when omitted and validated when supplied; every selector must parse with
// query.Build so an invalid chain can never be persisted.
func (r *ChainRepository) Create(ctx context.Context, scope TenantScope, in CreateChainInput) (*Chain, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if err := ValidateChainName(name); err != nil {
		return nil, err
	}
	hops, err := normalizeChainHops(in.Hops)
	if err != nil {
		return nil, err
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("create chain: begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	ch := Chain{
		ID:       uuid.NewString(),
		TenantID: scope.TenantID,
		Name:     name,
		Enabled:  in.Enabled,
		Hops:     make([]ChainHop, 0, len(hops)),
	}
	row := tx.QueryRow(ctx,
		`INSERT INTO chains (id, tenant_id, name, enabled)
		 VALUES ($1,$2,$3,$4)
		 RETURNING created_at, updated_at`,
		ch.ID, ch.TenantID, ch.Name, ch.Enabled)
	if err := row.Scan(&ch.CreatedAt, &ch.UpdatedAt); err != nil {
		if isChainNameUniqueViolation(err) {
			return nil, ErrChainNameTaken
		}
		return nil, fmt.Errorf("create chain: %w", err)
	}

	for i, hop := range hops {
		h := ChainHop{
			ID:                 uuid.NewString(),
			TenantID:           ch.TenantID,
			ChainID:            ch.ID,
			Position:           i + 1,
			Role:               hop.Role,
			SelectorExpression: hop.Expression,
		}
		row := tx.QueryRow(ctx,
			`INSERT INTO chain_hops
			 (id, tenant_id, chain_id, position, role, selector_expression)
			 VALUES ($1,$2,$3,$4,$5,$6)
			 RETURNING created_at`,
			h.ID, h.TenantID, h.ChainID, h.Position, h.Role, h.SelectorExpression)
		if err := row.Scan(&h.CreatedAt); err != nil {
			return nil, fmt.Errorf("create chain hop %d: %w", h.Position, err)
		}
		ch.Hops = append(ch.Hops, h)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("create chain: commit: %w", err)
	}
	return &ch, nil
}

// Update changes a chain's name/enabled flag and optionally replaces all
// hops in one transaction. Cross-tenant ids resolve to ErrNotFound. A name
// collision maps to ErrChainNameTaken.
func (r *ChainRepository) Update(ctx context.Context, scope TenantScope, id string, in UpdateChainInput) (*Chain, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	chainID, err := parseUUID("chain id", id)
	if err != nil {
		return nil, err
	}
	var name any
	if in.Name != nil {
		trimmed := strings.TrimSpace(*in.Name)
		if err := ValidateChainName(trimmed); err != nil {
			return nil, err
		}
		name = trimmed
	}
	var hops []CreateChainHopInput
	if in.ReplaceHops {
		hops, err = normalizeChainHops(in.Hops)
		if err != nil {
			return nil, err
		}
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("update chain: begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	row := tx.QueryRow(ctx,
		`UPDATE chains SET name=COALESCE($3,name), enabled=COALESCE($4,enabled), updated_at=now()
		 WHERE tenant_id=$1 AND id=$2
		 RETURNING `+chainColumns,
		scope.TenantID, chainID, name, in.Enabled)
	ch, err := scanChainRow(row, &Chain{})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		if isChainNameUniqueViolation(err) {
			return nil, ErrChainNameTaken
		}
		return nil, fmt.Errorf("update chain: %w", err)
	}

	if in.ReplaceHops {
		if _, err := tx.Exec(ctx,
			`DELETE FROM chain_hops WHERE tenant_id=$1 AND chain_id=$2`,
			scope.TenantID, ch.ID); err != nil {
			return nil, fmt.Errorf("replace chain hops: %w", err)
		}
		for i, hop := range hops {
			h := ChainHop{
				ID:                 uuid.NewString(),
				TenantID:           ch.TenantID,
				ChainID:            ch.ID,
				Position:           i + 1,
				Role:               hop.Role,
				SelectorExpression: hop.Expression,
			}
			if _, err := tx.Exec(ctx,
				`INSERT INTO chain_hops
				 (id, tenant_id, chain_id, position, role, selector_expression)
				 VALUES ($1,$2,$3,$4,$5,$6)`,
				h.ID, h.TenantID, h.ChainID, h.Position, h.Role, h.SelectorExpression); err != nil {
				return nil, fmt.Errorf("replace chain hop %d: %w", h.Position, err)
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("update chain: commit: %w", err)
	}
	return r.Get(ctx, scope, ch.ID)
}

// List returns the tenant's chains newest first with hops ordered by position.
func (r *ChainRepository) List(ctx context.Context, scope TenantScope) ([]Chain, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT `+chainColumns+`
		 FROM chains
		 WHERE tenant_id = $1
		 ORDER BY created_at DESC, id DESC`, scope.TenantID)
	if err != nil {
		return nil, fmt.Errorf("list chains: %w", err)
	}
	defer rows.Close()

	var out []Chain
	byID := make(map[string]int)
	for rows.Next() {
		ch, err := scanChainRow(rows, &Chain{})
		if err != nil {
			return nil, err
		}
		out = append(out, *ch)
		byID[ch.ID] = len(out) - 1
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}

	hopRows, err := r.store.pool.Query(ctx,
		`SELECT id::text, tenant_id::text, chain_id::text, position, role,
		        selector_expression, created_at
		 FROM chain_hops
		 WHERE tenant_id = $1
		 ORDER BY chain_id, position`, scope.TenantID)
	if err != nil {
		return nil, fmt.Errorf("list chain hops: %w", err)
	}
	defer hopRows.Close()
	for hopRows.Next() {
		var h ChainHop
		if err := hopRows.Scan(&h.ID, &h.TenantID, &h.ChainID, &h.Position,
			&h.Role, &h.SelectorExpression, &h.CreatedAt); err != nil {
			return nil, err
		}
		if idx, ok := byID[h.ChainID]; ok {
			out[idx].Hops = append(out[idx].Hops, h)
		}
	}
	return out, hopRows.Err()
}

// Get returns one tenant-scoped chain with its hops. Cross-tenant ids resolve
// to ErrNotFound.
func (r *ChainRepository) Get(ctx context.Context, scope TenantScope, id string) (*Chain, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	chainID, err := parseUUID("chain id", id)
	if err != nil {
		return nil, err
	}
	row := r.store.pool.QueryRow(ctx,
		`SELECT `+chainColumns+`
		 FROM chains
		 WHERE tenant_id = $1 AND id = $2`, scope.TenantID, chainID)
	ch, err := scanChainRow(row, &Chain{})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get chain: %w", err)
	}

	hops, err := r.getHops(ctx, scope, ch.ID)
	if err != nil {
		return nil, err
	}
	ch.Hops = hops
	return ch, nil
}

func (r *ChainRepository) getHops(ctx context.Context, scope TenantScope, chainID string) ([]ChainHop, error) {
	rows, err := r.store.pool.Query(ctx,
		`SELECT id::text, tenant_id::text, chain_id::text, position, role,
		        selector_expression, created_at
		 FROM chain_hops
		 WHERE tenant_id = $1 AND chain_id = $2
		 ORDER BY position`, scope.TenantID, chainID)
	if err != nil {
		return nil, fmt.Errorf("get chain hops: %w", err)
	}
	defer rows.Close()

	var out []ChainHop
	for rows.Next() {
		var h ChainHop
		if err := rows.Scan(&h.ID, &h.TenantID, &h.ChainID, &h.Position,
			&h.Role, &h.SelectorExpression, &h.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// Delete removes a chain and, by cascade, its hops. Cross-tenant deletes
// return ErrNotFound.
func (r *ChainRepository) Delete(ctx context.Context, scope TenantScope, id string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	chainID, err := parseUUID("chain id", id)
	if err != nil {
		return err
	}
	tag, err := r.store.pool.Exec(ctx,
		`DELETE FROM chains WHERE tenant_id = $1 AND id = $2`, scope.TenantID, chainID)
	if err != nil {
		return fmt.Errorf("delete chain: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ResolveNode picks exactly one renderable node for a hop selector. Eligibility:
// enabled, non-archived, tier core/good/probation/flaky, not flag:blocked.
// Visibility is intentionally not filtered: chains are authenticated admin
// resources, so private nodes are allowed. Preference is tier quality then
// score DESC, display name ASC, id ASC, matching a stable, deterministic choice.
//
// A selector that matches no eligible node returns (nil, nil); callers surface
// that as a chain_empty error rather than a store failure.
func (r *ChainRepository) ResolveNode(ctx context.Context, scope TenantScope, expression string) (*ProbeNode, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	expression = strings.TrimSpace(expression)
	if expression == "" {
		return nil, errors.New("chain hop expression is required")
	}
	where, qArgs, err := query.Build(expression, 2)
	if err != nil {
		return nil, fmt.Errorf("invalid chain hop expression: %w", err)
	}
	args := make([]any, 0, len(qArgs)+1)
	args = append(args, scope.TenantID)
	args = append(args, qArgs...)

	sql := `SELECT id::text, protocol, server, port,
	               transport::text, security::text, mux::text, extra::text,
	               display_name, visibility, trust_class, tier
	        FROM nodes n
	        WHERE n.tenant_id = $1
	          AND n.enabled = true
	          AND n.archived_at IS NULL
	          AND n.tier IN ('core', 'good', 'probation', 'flaky')
	          AND NOT ('flag:blocked' = ANY(n.tag_keys))
	          AND (` + where + `)
	        ORDER BY CASE n.tier
	                   WHEN 'core' THEN 0
	                   WHEN 'good' THEN 1
	                   WHEN 'probation' THEN 2
	                   WHEN 'flaky' THEN 3
	                   ELSE 9
	                 END,
	                 n.score DESC,
	                 n.display_name ASC,
	                 n.id ASC
	        LIMIT 1`
	var n ProbeNode
	err = r.store.pool.QueryRow(ctx, sql, args...).Scan(&n.ID, &n.Protocol, &n.Server, &n.Port,
		&n.TransportJSON, &n.SecurityJSON, &n.MuxJSON, &n.ExtraJSON,
		&n.DisplayName, &n.Visibility, &n.TrustClass, &n.Tier)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("resolve chain hop: %w", err)
	}
	return &n, nil
}

const chainColumns = `id::text, tenant_id::text, name, enabled, created_at, updated_at`

type chainScanner interface {
	Scan(dest ...any) error
}

func scanChainRow(row chainScanner, ch *Chain) (*Chain, error) {
	if err := row.Scan(&ch.ID, &ch.TenantID, &ch.Name, &ch.Enabled, &ch.CreatedAt, &ch.UpdatedAt); err != nil {
		return nil, err
	}
	return ch, nil
}

func normalizeChainHops(in []CreateChainHopInput) ([]CreateChainHopInput, error) {
	if len(in) < MinChainHops || len(in) > MaxChainHops {
		return nil, fmt.Errorf("chain must have between %d and %d hops", MinChainHops, MaxChainHops)
	}
	out := make([]CreateChainHopInput, len(in))
	for i, h := range in {
		expr := strings.TrimSpace(h.Expression)
		if expr == "" {
			return nil, fmt.Errorf("chain hop %d expression is required", i+1)
		}
		if _, _, err := query.Build(expr, 2); err != nil {
			return nil, fmt.Errorf("chain hop %d invalid expression: %w", i+1, err)
		}
		expected := expectedChainRole(i, len(in))
		role := strings.ToLower(strings.TrimSpace(h.Role))
		if role == "" {
			role = expected
		} else if !ValidChainRole(role) {
			return nil, fmt.Errorf("chain hop %d has invalid role %q (want entry, relay or exit)", i+1, h.Role)
		} else if role != expected {
			return nil, fmt.Errorf("chain hop %d role must be %q", i+1, expected)
		}
		out[i] = CreateChainHopInput{Role: role, Expression: expr}
	}
	return out, nil
}

func expectedChainRole(index, total int) string {
	switch {
	case index == 0:
		return ChainRoleEntry
	case index == total-1:
		return ChainRoleExit
	default:
		return ChainRoleRelay
	}
}

func isChainNameUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return false
	}
	return strings.Contains(pgErr.ConstraintName, "name")
}

// ValidateChainName applies the same safety rules as pool names: bounded,
// non-empty, no surrounding whitespace, no comma/CR/LF or control characters.
func ValidateChainName(name string) error { return model.ValidateChainName(name) }

// ValidChainRole reports whether role is entry, relay or exit.
func ValidChainRole(role string) bool { return model.ValidChainRole(role) }
