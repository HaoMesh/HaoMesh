package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"haomesh/internal/model"
	"haomesh/internal/query"
)

// normalizeInspectionWaveSize applies the rolling-sweep wave bounds. Zero means
// the default wave size.
func normalizeInspectionWaveSize(n int) (int, error) {
	if n == 0 {
		return model.DefaultInspectionWaveSize, nil
	}
	if n < model.MinInspectionWaveSize || n > model.MaxInspectionWaveSize {
		return 0, fmt.Errorf("%w: waveSize must be between %d and %d",
			ErrInvalidSchedule, model.MinInspectionWaveSize, model.MaxInspectionWaveSize)
	}
	return n, nil
}

// nextInspectionWaveNodes selects the next wave of scope-matching nodes after
// the cursor, ordered by node id. Ordering by a stable key is what makes a
// sweep neither revisit nor skip a node when the scope changes mid-sweep.
func nextInspectionWaveNodes(ctx context.Context, tx pgx.Tx, tenantID, expression, cursor string, limit int) ([]string, error) {
	where, qArgs, err := query.Build(expression, 3)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidScope, err)
	}
	args := make([]any, 0, len(qArgs)+3)
	args = append(args, tenantID)
	var cursorArg any
	if cursor != "" {
		cursorArg = cursor
	}
	args = append(args, cursorArg)
	args = append(args, qArgs...)
	args = append(args, limit)
	sql := fmt.Sprintf(`SELECT n.id::text
		 FROM nodes n
		 WHERE n.tenant_id=$1 AND NOT ('flag:blocked' = ANY(n.tag_keys))
		   AND (n.validity_backoff_until IS NULL OR n.validity_backoff_until <= now())
		   AND ($2::uuid IS NULL OR n.id > $2::uuid)
		   AND (%s)
		 ORDER BY n.id ASC
		 LIMIT $%d`, where, len(args))
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("resolve inspection wave: %w", err)
	}
	defer rows.Close()
	out := make([]string, 0, limit)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan inspection wave node: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("resolve inspection wave: %w", err)
	}
	return out, nil
}

// RunDueInspectionSchedules claims due schedules and emits at most one bounded
// wave per call for each. A schedule with a wave still queued or running is
// skipped, so waves never pile up; after the last wave of a sweep the schedule
// rests for its interval and then starts the next sweep from the beginning.
func (r *InspectionScheduleRepository) RunDueInspectionSchedules(ctx context.Context, scope TenantScope, now time.Time, limit int) ([]DueInspectionScheduleRun, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	now = now.UTC()
	out := make([]DueInspectionScheduleRun, 0, limit)
	for len(out) < limit {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		tx, err := r.store.pool.Begin(ctx)
		if err != nil {
			return out, fmt.Errorf("run due inspection schedules: %w", err)
		}
		run, created, err := runDueInspectionSweepTx(ctx, tx, scope, now)
		if err != nil {
			_ = tx.Rollback(ctx)
			return out, err
		}
		if run == nil {
			_ = tx.Rollback(ctx)
			return out, nil
		}
		if err := tx.Commit(ctx); err != nil {
			return out, fmt.Errorf("run due inspection schedules: %w", err)
		}
		if created {
			out = append(out, *run)
		}
	}
	return out, nil
}

// runDueInspectionSweepTx locks at most one due schedule and advances its
// sweep by one wave. It returns (nil, false, nil) when no due schedule is
// available to this runner.
func runDueInspectionSweepTx(ctx context.Context, tx pgx.Tx, scope TenantScope, now time.Time) (*DueInspectionScheduleRun, bool, error) {
	row := tx.QueryRow(ctx,
		`SELECT `+inspectionScheduleColumns+`
		 FROM inspection_schedules s
		 WHERE s.tenant_id=$1 AND s.enabled
		   AND (s.next_run_at IS NULL OR s.next_run_at <= $2)
		   AND NOT EXISTS (
		     SELECT 1 FROM inspection_jobs j
		     WHERE j.tenant_id=s.tenant_id AND j.schedule_id=s.id
		       AND j.status IN ('queued','running'))
		 ORDER BY s.next_run_at NULLS FIRST, s.id ASC
		 LIMIT 1
		 FOR UPDATE OF s SKIP LOCKED`, scope.TenantID, now)
	schedule, err := scanInspectionSchedule(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("claim due inspection schedule: %w", err)
	}
	if err := lockInspectionTenantTx(ctx, tx, scope); err != nil {
		return nil, false, err
	}
	return advanceInspectionWaveTx(ctx, tx, scope, schedule, now)
}

// advanceInspectionWaveTx creates the next wave job for one locked schedule
// and moves its cursor (or closes the sweep when the scope is exhausted).
func advanceInspectionWaveTx(ctx context.Context, tx pgx.Tx, scope TenantScope, schedule *InspectionSchedule, now time.Time) (*DueInspectionScheduleRun, bool, error) {
	waveSize := schedule.WaveSize
	if waveSize <= 0 {
		waveSize = model.DefaultInspectionWaveSize
	}
	nodes, err := nextInspectionWaveNodes(ctx, tx, scope.TenantID, schedule.ScopeExpression, schedule.CursorNodeID, waveSize)
	if err != nil {
		return nil, false, err
	}
	if len(nodes) == 0 {
		// Either the sweep just reached the end of the scope, or the scope
		// matches nothing at all: rest for one interval in both cases.
		updated, err := finishInspectionSweepTx(ctx, tx, scope, schedule.ID, now)
		if err != nil {
			return nil, false, err
		}
		return &DueInspectionScheduleRun{Schedule: *updated}, false, nil
	}
	job, err := createInspectionJobTx(ctx, tx, scope, schedule.Name, schedule.ScopeExpression, schedule.Checks, nodes, schedule.Concurrency)
	if err != nil {
		// Rolling back keeps the cursor where it was, so a transient failure
		// (including the job cap) retries the same wave on the next tick.
		return nil, false, err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE inspection_jobs SET schedule_id=$3 WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, job.ID, schedule.ID); err != nil {
		return nil, false, fmt.Errorf("link inspection job to schedule: %w", err)
	}
	var updated *InspectionSchedule
	if len(nodes) == waveSize {
		updated, err = updateInspectionWaveCursorTx(ctx, tx, scope, schedule.ID, nodes[len(nodes)-1], len(nodes), now)
	} else {
		// The whole remaining scope fits in this wave: the sweep is complete.
		updated, err = finishInspectionSweepTx(ctx, tx, scope, schedule.ID, now)
	}
	if err != nil {
		return nil, false, err
	}
	return &DueInspectionScheduleRun{Schedule: *updated, Job: job}, true, nil
}

// updateInspectionWaveCursorTx records the wave cursor and progress, keeping
// the schedule due so the next wave starts as soon as this one finishes.
func updateInspectionWaveCursorTx(ctx context.Context, tx pgx.Tx, scope TenantScope, scheduleID, cursor string, wave int, now time.Time) (*InspectionSchedule, error) {
	row := tx.QueryRow(ctx,
		`UPDATE inspection_schedules
		 SET cursor_node_id=$3::uuid,
		     sweep_started_at=COALESCE(sweep_started_at, $4::timestamptz),
		     sweep_done=sweep_done+$5,
		     last_run_at=$4::timestamptz, updated_at=now()
		 WHERE tenant_id=$1 AND id=$2
		 RETURNING `+inspectionScheduleColumns,
		scope.TenantID, scheduleID, cursor, now, wave)
	updated, err := scanInspectionSchedule(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("advance inspection wave: %w", err)
	}
	return updated, nil
}

// finishInspectionSweepTx closes the current sweep and schedules the next one
// one interval later.
func finishInspectionSweepTx(ctx context.Context, tx pgx.Tx, scope TenantScope, scheduleID string, now time.Time) (*InspectionSchedule, error) {
	row := tx.QueryRow(ctx,
		`UPDATE inspection_schedules
		 SET cursor_node_id=NULL, sweep_started_at=NULL, sweep_done=0,
		     last_run_at=$3::timestamptz,
		     next_run_at=$3::timestamptz + make_interval(secs => interval_sec),
		     updated_at=now()
		 WHERE tenant_id=$1 AND id=$2
		 RETURNING `+inspectionScheduleColumns,
		scope.TenantID, scheduleID, now)
	updated, err := scanInspectionSchedule(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("finish inspection sweep: %w", err)
	}
	return updated, nil
}

// RunInspectionScheduleNow creates the next wave immediately, ignoring the
// due time. A finished sweep restarts from the beginning so the button always
// delivers work while the scope has nodes.
func (r *InspectionScheduleRepository) RunInspectionScheduleNow(ctx context.Context, scope TenantScope, id string) (*InspectionJob, *InspectionSchedule, error) {
	if err := scope.Validate(); err != nil {
		return nil, nil, err
	}
	id, err := parseUUID("inspection schedule id", id)
	if err != nil {
		return nil, nil, err
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("run inspection schedule now: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	row := tx.QueryRow(ctx,
		`SELECT `+inspectionScheduleColumns+` FROM inspection_schedules
		 WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, scope.TenantID, id)
	schedule, err := scanInspectionSchedule(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, fmt.Errorf("run inspection schedule now: %w", err)
	}
	if err := lockInspectionTenantTx(ctx, tx, scope); err != nil {
		return nil, nil, err
	}

	waveSize := schedule.WaveSize
	if waveSize <= 0 {
		waveSize = model.DefaultInspectionWaveSize
	}
	now := time.Now().UTC()
	nodes, err := nextInspectionWaveNodes(ctx, tx, scope.TenantID, schedule.ScopeExpression, schedule.CursorNodeID, waveSize)
	if err != nil {
		return nil, nil, err
	}
	if len(nodes) == 0 && schedule.CursorNodeID != "" {
		// The previous sweep is exhausted; this run starts the next one.
		nodes, err = nextInspectionWaveNodes(ctx, tx, scope.TenantID, schedule.ScopeExpression, "", waveSize)
		if err != nil {
			return nil, nil, err
		}
	}
	var job *InspectionJob
	if len(nodes) == 0 {
		// Preserve the observable zero-node batch for an empty scope.
		job, err = createInspectionJobTx(ctx, tx, scope, schedule.Name, schedule.ScopeExpression, schedule.Checks, nil, schedule.Concurrency)
	} else {
		job, err = createInspectionJobTx(ctx, tx, scope, schedule.Name, schedule.ScopeExpression, schedule.Checks, nodes, schedule.Concurrency)
	}
	if err != nil {
		return nil, nil, err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE inspection_jobs SET schedule_id=$3 WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, job.ID, schedule.ID); err != nil {
		return nil, nil, fmt.Errorf("link inspection job to schedule: %w", err)
	}
	var updated *InspectionSchedule
	if len(nodes) > 0 && len(nodes) == waveSize {
		updated, err = updateInspectionWaveCursorTx(ctx, tx, scope, schedule.ID, nodes[len(nodes)-1], len(nodes), now)
	} else {
		updated, err = finishInspectionSweepTx(ctx, tx, scope, schedule.ID, now)
	}
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, fmt.Errorf("run inspection schedule now: %w", err)
	}
	return job, updated, nil
}
