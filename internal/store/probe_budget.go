package store

import (
	"context"
	"errors"
	"fmt"
	"nodehub/internal/model"

	"github.com/jackc/pgx/v5"
)

// ProbeBudgetRepository maintains the UTC-daily probe traffic ledger. Amounts
// are guardrails for scheduling, not billing. A zero limit means unlimited;
// the ledger still records usage.
type ProbeBudgetRepository struct {
	store *Store
}

func NewProbeBudgetRepository(s *Store) *ProbeBudgetRepository {
	return &ProbeBudgetRepository{store: s}
}

// Reserve atomically adds bytes to the owner source and tenant ledgers. It
// returns false without changing either ledger when a positive limit would be
// exceeded. sourceID may be empty for unattributed nodes, in which case only
// the global ledger is charged.
func (r *ProbeBudgetRepository) Reserve(ctx context.Context, scope TenantScope, sourceID string, bytes, sourceLimit, globalLimit int64) (bool, error) {
	if err := scope.Validate(); err != nil {
		return false, err
	}
	if bytes < 0 {
		return false, fmt.Errorf("probe budget: bytes must be non-negative")
	}
	if bytes == 0 {
		return true, nil
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if sourceID != "" {
		var charged int64
		err := tx.QueryRow(ctx,
			`INSERT INTO probe_source_usage_daily (tenant_id, source_id, day, bytes)
			 SELECT $1, $2, (now() AT TIME ZONE 'UTC')::date, $3
			 WHERE $4::bigint = 0 OR $3::bigint <= $4::bigint
			 ON CONFLICT (tenant_id, source_id, day) DO UPDATE
			   SET bytes = probe_source_usage_daily.bytes + EXCLUDED.bytes, updated_at = now()
			   WHERE $4::bigint = 0
			      OR probe_source_usage_daily.bytes + EXCLUDED.bytes <= $4::bigint
			 RETURNING bytes`,
			scope.TenantID, sourceID, bytes, sourceLimit).Scan(&charged)
		if err != nil {
			// No row returned means the positive source limit would be exceeded.
			if isNoRows(err) {
				return false, nil
			}
			return false, fmt.Errorf("reserve source probe budget: %w", err)
		}
	}

	var charged int64
	err = tx.QueryRow(ctx,
		`INSERT INTO probe_global_usage_daily (tenant_id, day, bytes)
		 SELECT $1, (now() AT TIME ZONE 'UTC')::date, $2
		 WHERE $3::bigint = 0 OR $2::bigint <= $3::bigint
		 ON CONFLICT (tenant_id, day) DO UPDATE
		   SET bytes = probe_global_usage_daily.bytes + EXCLUDED.bytes, updated_at = now()
		   WHERE $3::bigint = 0
		      OR probe_global_usage_daily.bytes + EXCLUDED.bytes <= $3::bigint
		 RETURNING bytes`,
		scope.TenantID, bytes, globalLimit).Scan(&charged)
	if err != nil {
		if isNoRows(err) {
			return false, nil
		}
		return false, fmt.Errorf("reserve global probe budget: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// SourceUsage is one source's probe budget configuration and UTC-day usage.
type SourceUsage = model.SourceUsage

// ListSourceUsage returns the owner-source budget picture for a tenant.
func (r *ProbeBudgetRepository) ListSourceUsage(ctx context.Context, scope TenantScope) ([]SourceUsage, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT s.id::text, s.name, s.no_speedtest, s.probe_traffic_budget_bytes,
		        COALESCE(u.bytes, 0)
		 FROM sources s
		 LEFT JOIN probe_source_usage_daily u
		   ON u.tenant_id=s.tenant_id AND u.source_id=s.id
		  AND u.day=(now() AT TIME ZONE 'UTC')::date
		 WHERE s.tenant_id=$1
		 ORDER BY s.name, s.id`,
		scope.TenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SourceUsage, 0)
	for rows.Next() {
		var usage SourceUsage
		if err := rows.Scan(&usage.SourceID, &usage.Name, &usage.NoSpeedtest, &usage.LimitBytes, &usage.UsedBytes); err != nil {
			return nil, err
		}
		out = append(out, usage)
	}
	return out, rows.Err()
}

// Usage returns the current UTC-day owner-source and global byte totals.
func (r *ProbeBudgetRepository) Usage(ctx context.Context, scope TenantScope, sourceID string) (sourceBytes, globalBytes int64, err error) {
	if err := scope.Validate(); err != nil {
		return 0, 0, err
	}
	if err := r.store.pool.QueryRow(ctx,
		`SELECT COALESCE((SELECT bytes FROM probe_global_usage_daily
		                  WHERE tenant_id=$1 AND day=(now() AT TIME ZONE 'UTC')::date),0)`,
		scope.TenantID).Scan(&globalBytes); err != nil {
		return 0, 0, err
	}
	if sourceID == "" {
		return 0, globalBytes, nil
	}
	if err := r.store.pool.QueryRow(ctx,
		`SELECT COALESCE((SELECT bytes FROM probe_source_usage_daily
		                  WHERE tenant_id=$1 AND source_id=$2
		                    AND day=(now() AT TIME ZONE 'UTC')::date),0)`,
		scope.TenantID, sourceID).Scan(&sourceBytes); err != nil {
		return 0, 0, err
	}
	return sourceBytes, globalBytes, nil
}

func isNoRows(err error) bool {
	return errors.Is(err, pgx.ErrNoRows)
}
