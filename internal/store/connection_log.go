package store

import (
	"context"
	"errors"
	"fmt"
	"haomesh/internal/model"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	// MaxConnectionLogIDLen bounds the controller connection id accepted from the
	// gateway daemon. Mihomo ids are UUID-sized; the bound protects the primary
	// key and query output.
	MaxConnectionLogIDLen = 256
	// DefaultConnectionLogLimit is used when a caller asks for zero rows.
	DefaultConnectionLogLimit = model.DefaultConnectionLogLimit
	// MaxConnectionLogLimit caps a recent-connections query.
	MaxConnectionLogLimit = model.MaxConnectionLogLimit
)

// ConnectionLog is one observed gateway connection. StartedAt and EndedAt are
// nil when the controller did not report them or the connection is still open.
type ConnectionLog = model.ConnectionLog

// ConnectionLogInput is a controller snapshot for one connection. Byte counters
// are cumulative totals, not deltas.
type ConnectionLogInput = model.ConnectionLogInput

// ConnectionLogRepository stores per-connection snapshots written by the
// gateway daemon. Rows are always tenant- and pool-scoped; logs are for
// audit/troubleshooting and are not the billing ledger.
type ConnectionLogRepository struct {
	store *Store
}

func NewConnectionLogRepository(s *Store) *ConnectionLogRepository {
	return &ConnectionLogRepository{store: s}
}

// Upsert records the latest snapshot of one connection. A missing or
// cross-tenant pool yields ErrNotFound. started_at is kept once known, byte
// counters never decrease, and an upsert reopens a previously ended connection
// (ended_at = NULL).
func (r *ConnectionLogRepository) Upsert(ctx context.Context, scope TenantScope, poolID string, in ConnectionLogInput) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	poolID, err := parseUUID("pool id", poolID)
	if err != nil {
		return err
	}
	connectionID, err := validateConnectionLogID(in.ConnectionID)
	if err != nil {
		return err
	}
	username, err := validateGatewayUsageUsername(in.Username)
	if err != nil {
		return err
	}
	if in.UploadBytes < 0 || in.DownloadBytes < 0 {
		return errors.New("connection log: byte counters must be non-negative")
	}

	var startedAt any
	if in.StartedAt != nil {
		startedAt = in.StartedAt.UTC()
	}
	lastSeen := normalizeTime(in.LastSeenAt)

	tag, err := r.store.pool.Exec(ctx,
		`INSERT INTO gateway_connection_logs
		 (tenant_id, pool_id, connection_id, username, started_at, last_seen_at,
		  ended_at, upload_bytes, download_bytes)
		 SELECT $1, p.id, $3, $4, $5, $6, NULL, $7, $8
		 FROM pools p
		 WHERE p.tenant_id = $1 AND p.id = $2
		 ON CONFLICT (tenant_id, pool_id, connection_id) DO UPDATE
		   SET username = EXCLUDED.username,
		       started_at = COALESCE(gateway_connection_logs.started_at, EXCLUDED.started_at),
		       last_seen_at = GREATEST(gateway_connection_logs.last_seen_at, EXCLUDED.last_seen_at),
		       ended_at = NULL,
		       upload_bytes = GREATEST(gateway_connection_logs.upload_bytes, EXCLUDED.upload_bytes),
		       download_bytes = GREATEST(gateway_connection_logs.download_bytes, EXCLUDED.download_bytes)`,
		scope.TenantID, poolID, connectionID, username, startedAt, lastSeen,
		in.UploadBytes, in.DownloadBytes)
	if err != nil {
		return fmt.Errorf("upsert connection log: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Close marks a connection as ended and raises its final byte counters. It
// returns ErrNotFound when the connection was never observed, so the caller can
// log the race instead of inventing a row. endedAt defaults to now when zero.
func (r *ConnectionLogRepository) Close(ctx context.Context, scope TenantScope, poolID, connectionID string, uploadBytes, downloadBytes int64, endedAt time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	poolID, err := parseUUID("pool id", poolID)
	if err != nil {
		return err
	}
	connectionID, err = validateConnectionLogID(connectionID)
	if err != nil {
		return err
	}
	if uploadBytes < 0 || downloadBytes < 0 {
		return errors.New("connection log: byte counters must be non-negative")
	}
	ended := normalizeTime(endedAt)

	tag, err := r.store.pool.Exec(ctx,
		`UPDATE gateway_connection_logs
		 SET ended_at = $4,
		     upload_bytes = GREATEST(upload_bytes, $5),
		     download_bytes = GREATEST(download_bytes, $6)
		 WHERE tenant_id = $1 AND pool_id = $2 AND connection_id = $3`,
		scope.TenantID, poolID, connectionID, ended, uploadBytes, downloadBytes)
	if err != nil {
		return fmt.Errorf("close connection log: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ListRecent returns a pool's most recently seen connections, newest first. A
// pool that exists but has no logs returns an empty slice; a missing or
// cross-tenant pool yields ErrNotFound. limit is 1..500 with 0 meaning the
// default of 50.
// ActiveCount returns the number of controller connections currently marked
// open (ended_at is null). A stale daemon can leave rows open; callers should
// treat this as a snapshot, not a liveness guarantee.
func (r *ConnectionLogRepository) ActiveCount(ctx context.Context, scope TenantScope, poolID string) (int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	poolID, err := parseUUID("pool id", poolID)
	if err != nil {
		return 0, err
	}
	if err := r.ensurePool(ctx, scope, poolID); err != nil {
		return 0, err
	}
	var count int64
	err = r.store.pool.QueryRow(ctx,
		`SELECT count(*) FROM gateway_connection_logs
		 WHERE tenant_id=$1 AND pool_id=$2 AND ended_at IS NULL`,
		scope.TenantID, poolID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count active connections: %w", err)
	}
	return count, nil
}

func (r *ConnectionLogRepository) ListRecent(ctx context.Context, scope TenantScope, poolID string, limit int) ([]ConnectionLog, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	poolID, err := parseUUID("pool id", poolID)
	if err != nil {
		return nil, err
	}
	if limit == 0 {
		limit = DefaultConnectionLogLimit
	}
	if limit < 1 || limit > MaxConnectionLogLimit {
		return nil, fmt.Errorf("connection log: limit must be between 1 and %d", MaxConnectionLogLimit)
	}
	if err := r.ensurePool(ctx, scope, poolID); err != nil {
		return nil, err
	}

	rows, err := r.store.pool.Query(ctx,
		`SELECT connection_id, username, started_at, last_seen_at, ended_at,
		        upload_bytes, download_bytes
		 FROM gateway_connection_logs
		 WHERE tenant_id = $1 AND pool_id = $2
		 ORDER BY last_seen_at DESC, connection_id ASC
		 LIMIT $3`,
		scope.TenantID, poolID, limit)
	if err != nil {
		return nil, fmt.Errorf("list connection logs: %w", err)
	}
	defer rows.Close()

	out := make([]ConnectionLog, 0)
	for rows.Next() {
		var (
			entry              ConnectionLog
			startedAt, endedAt pgtype.Timestamptz
		)
		if err := rows.Scan(&entry.ConnectionID, &entry.Username, &startedAt,
			&entry.LastSeenAt, &endedAt, &entry.UploadBytes, &entry.DownloadBytes); err != nil {
			return nil, fmt.Errorf("scan connection log: %w", err)
		}
		entry.StartedAt = timePtr(startedAt)
		entry.EndedAt = timePtr(endedAt)
		out = append(out, entry)
	}
	return out, rows.Err()
}

func (r *ConnectionLogRepository) ensurePool(ctx context.Context, scope TenantScope, poolID string) error {
	var exists bool
	err := r.store.pool.QueryRow(ctx,
		`SELECT true FROM pools WHERE tenant_id = $1 AND id = $2`,
		scope.TenantID, poolID).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("check connection log pool: %w", err)
	}
	return nil
}

func validateConnectionLogID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", errors.New("connection log: connection id is required")
	}
	if len(id) > MaxConnectionLogIDLen {
		return "", fmt.Errorf("connection log: connection id must be at most %d bytes", MaxConnectionLogIDLen)
	}
	for _, r := range id {
		if unicode.IsControl(r) {
			return "", errors.New("connection log: connection id must not contain control characters")
		}
	}
	return id, nil
}

// ActiveCountByPool returns open-connection counts for every pool in the
// tenant in one query. Pools with no open connections are absent from the map.
func (r *ConnectionLogRepository) ActiveCountByPool(ctx context.Context, scope TenantScope) (map[string]int64, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT pool_id, count(*) FROM gateway_connection_logs
		 WHERE tenant_id=$1 AND ended_at IS NULL
		 GROUP BY pool_id`,
		scope.TenantID)
	if err != nil {
		return nil, fmt.Errorf("count active connections by pool: %w", err)
	}
	defer rows.Close()

	out := make(map[string]int64)
	for rows.Next() {
		var poolID string
		var count int64
		if err := rows.Scan(&poolID, &count); err != nil {
			return nil, fmt.Errorf("scan active connections by pool: %w", err)
		}
		out[poolID] = count
	}
	return out, rows.Err()
}
