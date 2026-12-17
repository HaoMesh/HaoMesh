package store

import (
	"context"
	"errors"
	"fmt"
	"haomesh/internal/model"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
)

// MaxGatewayUsageUsernameLen bounds the connection user name accepted from the
// gateway daemon. Mihomo inbound usernames are short; the bound protects the
// primary key and logs.
const MaxGatewayUsageUsernameLen = 128

// UsageRow is one user's aggregated gateway traffic for one UTC day.
type UsageRow = model.UsageRow

// UsageRepository maintains the per-pool, per-user daily gateway ledger. The
// gateway daemon writes deltas from controller connection snapshots; the API
// only reads them. A zero quota is unlimited but usage is still recorded.
type UsageRepository struct {
	store *Store
}

func NewUsageRepository(s *Store) *UsageRepository {
	return &UsageRepository{store: s}
}

// AddUsage atomically adds deltas to the current UTC day for one user. Negative
// deltas are rejected. The insert selects the pool by tenant, so a missing or
// cross-tenant pool yields ErrNotFound without writing a row; the composite FK
// is the final guard. uploadDelta, downloadDelta and connectionsDelta are
// cumulative counters, not absolute values.
func (r *UsageRepository) AddUsage(ctx context.Context, scope TenantScope, poolID, username string, uploadDelta, downloadDelta, connectionsDelta int64) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	poolID, err := parseUUID("pool id", poolID)
	if err != nil {
		return err
	}
	username, err = validateGatewayUsageUsername(username)
	if err != nil {
		return err
	}
	if uploadDelta < 0 || downloadDelta < 0 || connectionsDelta < 0 {
		return errors.New("gateway usage: deltas must be non-negative")
	}

	tag, err := r.store.pool.Exec(ctx,
		`INSERT INTO gateway_usage_daily
		 (tenant_id, pool_id, username, usage_date, upload_bytes, download_bytes, connections)
		 SELECT $1, p.id, $3, (now() AT TIME ZONE 'UTC')::date, $4, $5, $6
		 FROM pools p
		 WHERE p.tenant_id = $1 AND p.id = $2
		 ON CONFLICT (tenant_id, pool_id, username, usage_date) DO UPDATE
		   SET upload_bytes = gateway_usage_daily.upload_bytes + EXCLUDED.upload_bytes,
		       download_bytes = gateway_usage_daily.download_bytes + EXCLUDED.download_bytes,
		       connections = gateway_usage_daily.connections + EXCLUDED.connections,
		       updated_at = now()`,
		scope.TenantID, poolID, username, uploadDelta, downloadDelta, connectionsDelta)
	if err != nil {
		return fmt.Errorf("add gateway usage: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// GetUsageToday returns today's (UTC) rows for a pool ordered by username. A
// pool that exists but has no traffic returns an empty slice. A missing or
// cross-tenant pool yields ErrNotFound.
func (r *UsageRepository) GetUsageToday(ctx context.Context, scope TenantScope, poolID string) ([]UsageRow, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	poolID, err := parseUUID("pool id", poolID)
	if err != nil {
		return nil, err
	}
	if err := r.ensurePool(ctx, scope, poolID); err != nil {
		return nil, err
	}

	rows, err := r.store.pool.Query(ctx,
		`SELECT username, upload_bytes, download_bytes, connections, usage_date
		 FROM gateway_usage_daily
		 WHERE tenant_id = $1 AND pool_id = $2
		   AND usage_date = (now() AT TIME ZONE 'UTC')::date
		 ORDER BY username ASC`,
		scope.TenantID, poolID)
	if err != nil {
		return nil, fmt.Errorf("get gateway usage: %w", err)
	}
	defer rows.Close()

	out := make([]UsageRow, 0)
	for rows.Next() {
		var u UsageRow
		if err := rows.Scan(&u.Username, &u.UploadBytes, &u.DownloadBytes,
			&u.Connections, &u.UsageDate); err != nil {
			return nil, fmt.Errorf("scan gateway usage: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (r *UsageRepository) ensurePool(ctx context.Context, scope TenantScope, poolID string) error {
	var exists bool
	err := r.store.pool.QueryRow(ctx,
		`SELECT true FROM pools WHERE tenant_id = $1 AND id = $2`,
		scope.TenantID, poolID).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("check gateway usage pool: %w", err)
	}
	return nil
}

func validateGatewayUsageUsername(username string) (string, error) {
	name := strings.TrimSpace(username)
	if name == "" {
		return "", errors.New("gateway usage: username is required")
	}
	if len(name) > MaxGatewayUsageUsernameLen {
		return "", fmt.Errorf("gateway usage: username must be at most %d bytes", MaxGatewayUsageUsernameLen)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", errors.New("gateway usage: username must not contain control characters")
		}
	}
	return name, nil
}

// UsageTodayByPool returns today's (UTC) usage rows for every pool in the
// tenant, grouped by pool id. Pools with no traffic are absent from the map.
// One query replaces the per-pool fan-out the pools page used to issue.
func (r *UsageRepository) UsageTodayByPool(ctx context.Context, scope TenantScope) (map[string][]UsageRow, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT pool_id, username, upload_bytes, download_bytes, connections, usage_date
		 FROM gateway_usage_daily
		 WHERE tenant_id = $1
		   AND usage_date = (now() AT TIME ZONE 'UTC')::date
		 ORDER BY pool_id, username ASC`,
		scope.TenantID)
	if err != nil {
		return nil, fmt.Errorf("list gateway usage by pool: %w", err)
	}
	defer rows.Close()

	out := make(map[string][]UsageRow)
	for rows.Next() {
		var poolID string
		var u UsageRow
		if err := rows.Scan(&poolID, &u.Username, &u.UploadBytes, &u.DownloadBytes,
			&u.Connections, &u.UsageDate); err != nil {
			return nil, fmt.Errorf("scan gateway usage by pool: %w", err)
		}
		out[poolID] = append(out[poolID], u)
	}
	return out, rows.Err()
}
