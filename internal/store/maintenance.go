package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// MaintenanceRepository owns periodic data-plane housekeeping: probe_results
// monthly partitions and retention pruning for high-volume tables. All methods
// are safe to call concurrently from more than one instance; PostgreSQL
// advisory/DDL locks serialize partition creation and deletes are idempotent.
type MaintenanceRepository struct {
	store *Store
}

func NewMaintenanceRepository(s *Store) *MaintenanceRepository {
	return &MaintenanceRepository{store: s}
}

const (
	maintenanceBatchSize       = 20000
	maintenanceMaxBatches      = 100
	probePartitionAdvisoryLock = int64(0x48414f4d45534801) // "HAOMESH\x01"
)

// RetentionPolicy controls which rows are pruned. Zero or negative day counts
// disable that category. SnapshotDays keeps the newest snapshot per source
// regardless of age so source status can still display its latest result.
type RetentionPolicy struct {
	Now              time.Time
	DefaultDays      int
	SnapshotDays     int
	BatchSize        int
	MaxBatchesPerRun int
}

// RetentionResult reports rows deleted per logical table.
type RetentionResult map[string]int64

// Prune deletes rows older than the configured windows. It intentionally
// leaves node_inspections, node_inspection_runs and node_secrets untouched:
// inspection reports are retained for the life of the node (D-047) and
// credentials live encrypted in node_secrets.
func (r *MaintenanceRepository) Prune(ctx context.Context, policy RetentionPolicy) (RetentionResult, error) {
	if r == nil || r.store == nil || r.store.pool == nil {
		return nil, fmt.Errorf("store is not initialized")
	}
	now := policy.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	batchSize := policy.BatchSize
	if batchSize <= 0 {
		batchSize = maintenanceBatchSize
	}
	maxBatches := policy.MaxBatchesPerRun
	if maxBatches <= 0 {
		maxBatches = maintenanceMaxBatches
	}
	out := RetentionResult{}
	if policy.SnapshotDays > 0 {
		cutoff := now.Add(-time.Duration(policy.SnapshotDays) * 24 * time.Hour)
		n, err := r.pruneSnapshots(ctx, cutoff, batchSize, maxBatches)
		if err != nil {
			return out, err
		}
		out["source_snapshots"] = n
	}
	if policy.DefaultDays > 0 {
		cutoff := now.Add(-time.Duration(policy.DefaultDays) * 24 * time.Hour)
		targets := []struct {
			name string
			col  string
		}{
			{"probe_results", "probed_at"},
			{"gateway_runtime_events", "occurred_at"},
			{"gateway_connection_logs", "last_seen_at"},
			{"share_access_logs", "accessed_at"},
			{"ingest_errors", "occurred_at"},
			{"detection_results", "probed_at"},
			{"tier_transitions", "created_at"},
		}
		for _, target := range targets {
			n, err := r.pruneByTimestamp(ctx, target.name, target.col, cutoff, batchSize, maxBatches)
			if err != nil {
				return out, err
			}
			out[target.name] = n
		}
		n, err := r.pruneGatewayUsage(ctx, cutoff, batchSize, maxBatches)
		if err != nil {
			return out, err
		}
		out["gateway_usage_daily"] = n
	}
	return out, nil
}

// pruneByTimestamp deletes at most batchSize*maxBatches rows from a table
// ordered by an indexed timestamp column. Table/column names come only from
// the fixed allow-list above; callers never pass user input.
func (r *MaintenanceRepository) pruneByTimestamp(ctx context.Context, table, column string, cutoff time.Time, batchSize, maxBatches int) (int64, error) {
	var total int64
	query := fmt.Sprintf(
		`DELETE FROM %s WHERE ctid IN (SELECT ctid FROM %s WHERE %s < $1 LIMIT $2)`,
		table, table, column,
	)
	for range maxBatches {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		tag, err := r.store.pool.Exec(ctx, query, cutoff, batchSize)
		if err != nil {
			return total, fmt.Errorf("prune %s: %w", table, err)
		}
		n := tag.RowsAffected()
		total += n
		if n < int64(batchSize) {
			break
		}
	}
	return total, nil
}

// pruneSnapshots keeps the newest snapshot for each source and removes older
// rows beyond the retention window. A source without recent refreshes still
// retains its latest row for status display.
func (r *MaintenanceRepository) pruneSnapshots(ctx context.Context, cutoff time.Time, batchSize, maxBatches int) (int64, error) {
	const query = `
		DELETE FROM source_snapshots
		WHERE ctid IN (
			SELECT older.ctid
			FROM source_snapshots older
			WHERE older.fetched_at < $1
			  AND EXISTS (
				SELECT 1 FROM source_snapshots newer
				WHERE newer.source_id = older.source_id
				  AND (newer.fetched_at > older.fetched_at
				       OR (newer.fetched_at = older.fetched_at AND newer.id > older.id))
			  )
			LIMIT $2
		)`
	var total int64
	for range maxBatches {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		tag, err := r.store.pool.Exec(ctx, query, cutoff, batchSize)
		if err != nil {
			return total, fmt.Errorf("prune source_snapshots: %w", err)
		}
		n := tag.RowsAffected()
		total += n
		if n < int64(batchSize) {
			break
		}
	}
	return total, nil
}

func (r *MaintenanceRepository) pruneGatewayUsage(ctx context.Context, cutoff time.Time, batchSize, maxBatches int) (int64, error) {
	date := cutoff.UTC().Format("2006-01-02")
	const query = `
		DELETE FROM gateway_usage_daily
		WHERE ctid IN (
			SELECT ctid FROM gateway_usage_daily WHERE usage_date < $1::date LIMIT $2
		)`
	var total int64
	for range maxBatches {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		tag, err := r.store.pool.Exec(ctx, query, date, batchSize)
		if err != nil {
			return total, fmt.Errorf("prune gateway_usage_daily: %w", err)
		}
		n := tag.RowsAffected()
		total += n
		if n < int64(batchSize) {
			break
		}
	}
	return total, nil
}

// ProbePartitionName returns the partition table name for a UTC month.
func ProbePartitionName(year int, month time.Month) string {
	return fmt.Sprintf("probe_results_%04d_%02d", year, int(month))
}

// ProbePartitionBounds returns the [from, to) range for the UTC month containing
// monthStart. The baseline migration partitions probe_results by UTC month.
func ProbePartitionBounds(monthStart time.Time) (time.Time, time.Time) {
	from := time.Date(monthStart.UTC().Year(), monthStart.UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 1, 0)
	return from, to
}

// EnsureProbePartitions creates monthly probe_results partitions from the
// current UTC month through aheadMonths in the future. If the default
// partition already contains rows in a new range, they are moved atomically
// into the new partition inside the same transaction before CREATE PARTITION
// OF validates the default partition. Missing partitions beyond the baseline
// (2026_12 and 2027_01) are created automatically here.
func (r *MaintenanceRepository) EnsureProbePartitions(ctx context.Context, now time.Time, aheadMonths int) ([]string, error) {
	if r == nil || r.store == nil || r.store.pool == nil {
		return nil, fmt.Errorf("store is not initialized")
	}
	if aheadMonths < 0 {
		return nil, nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	monthStart, _ := ProbePartitionBounds(now)
	created := make([]string, 0, aheadMonths+1)
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin probe partition maintenance: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, probePartitionAdvisoryLock); err != nil {
		return nil, fmt.Errorf("lock probe partition maintenance: %w", err)
	}
	for i := range aheadMonths + 1 {
		from, to := ProbePartitionBounds(monthStart.AddDate(0, i, 0))
		name := ProbePartitionName(from.Year(), from.Month())
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+name).Scan(&exists); err != nil {
			return created, fmt.Errorf("check probe partition %s: %w", name, err)
		}
		if exists {
			continue
		}
		if err := r.createProbePartitionTx(ctx, tx, name, from, to); err != nil {
			return created, err
		}
		created = append(created, name)
	}
	if err := tx.Commit(ctx); err != nil {
		return created, fmt.Errorf("commit probe partition maintenance: %w", err)
	}
	return created, nil
}

func (r *MaintenanceRepository) createProbePartitionTx(ctx context.Context, tx pgx.Tx, name string, from, to time.Time) error {
	// A stage temp table copies rows currently sitting in the default
	// partition that fall into this range. CREATE TABLE ... PARTITION OF
	// then creates the partition with matching parent indexes/constraints.
	const stage = "haomesh_probe_partition_stage"
	if _, err := tx.Exec(ctx, `LOCK TABLE probe_results IN ACCESS EXCLUSIVE MODE`); err != nil {
		return fmt.Errorf("lock probe_results for %s: %w", name, err)
	}
	if _, err := tx.Exec(ctx, `DROP TABLE IF EXISTS pg_temp.`+stage); err != nil {
		return fmt.Errorf("drop probe partition stage: %w", err)
	}
	if _, err := tx.Exec(ctx, `CREATE TEMP TABLE `+stage+` (LIKE probe_results INCLUDING DEFAULTS INCLUDING CONSTRAINTS) ON COMMIT DROP`); err != nil {
		return fmt.Errorf("create probe partition stage: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		WITH moved AS (
			DELETE FROM probe_results_default
			WHERE probed_at >= $1 AND probed_at < $2
			RETURNING *
		)
		INSERT INTO pg_temp.`+stage+` SELECT * FROM moved`, from, to); err != nil {
		return fmt.Errorf("stage default partition rows for %s: %w", name, err)
	}
	ddl := fmt.Sprintf(
		`CREATE TABLE %s PARTITION OF probe_results FOR VALUES FROM ('%s') TO ('%s')`,
		name,
		from.Format("2006-01-02 15:04:05+00"),
		to.Format("2006-01-02 15:04:05+00"),
	)
	if _, err := tx.Exec(ctx, ddl); err != nil {
		return fmt.Errorf("create probe partition %s: %w", name, err)
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf(`INSERT INTO %s SELECT * FROM pg_temp.%s`, name, stage)); err != nil {
		return fmt.Errorf("move default partition rows into %s: %w", name, err)
	}
	if _, err := tx.Exec(ctx, `DROP TABLE pg_temp.`+stage); err != nil {
		return fmt.Errorf("drop probe partition stage: %w", err)
	}
	return nil
}
