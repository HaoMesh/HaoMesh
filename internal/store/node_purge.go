package store

import (
	"context"
	"fmt"
)

// CountUnreachableFromJob reports how many nodes PurgeUnreachableFromJob would
// delete for the given inspection job, without touching any row.
func (r *InspectionRepository) CountUnreachableFromJob(ctx context.Context, scope TenantScope, jobID string) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	jobID, err := parseUUID("inspection job id", jobID)
	if err != nil {
		return 0, err
	}
	var count int
	err = r.store.pool.QueryRow(ctx,
		`SELECT count(*)
		   FROM inspection_job_items i
		   JOIN node_inspections ni ON ni.tenant_id = i.tenant_id AND ni.id = i.inspection_id
		  WHERE i.tenant_id = $1 AND i.job_id = $2
		    AND i.status = 'completed'
		    AND ni.results->'connectivity'->>'status' = 'unknown'
		    AND COALESCE((ni.results->'connectivity'->'data'->>'reachable')::int, -1) = 0`,
		scope.TenantID, jobID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count unreachable nodes: %w", err)
	}
	return count, nil
}

// PurgeUnreachableFromJob deletes every node whose connectivity item in the
// given inspection job came back completely unreachable: the connectivity
// report is "unknown" and reachable is 0. Every deleted node is snapshotted
// into node_deletion_audit in the same transaction, so the deletion can be
// reviewed later. It returns the number of deleted nodes.
func (r *InspectionRepository) PurgeUnreachableFromJob(ctx context.Context, scope TenantScope, jobID string) (int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	jobID, err := parseUUID("inspection job id", jobID)
	if err != nil {
		return 0, err
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("purge unreachable nodes: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx,
		`WITH targets AS (
		    SELECT i.node_id
		      FROM inspection_job_items i
		      JOIN node_inspections ni ON ni.tenant_id = i.tenant_id AND ni.id = i.inspection_id
		     WHERE i.tenant_id = $1 AND i.job_id = $2
		       AND i.status = 'completed'
		       AND ni.results->'connectivity'->>'status' = 'unknown'
		       AND COALESCE((ni.results->'connectivity'->'data'->>'reachable')::int, -1) = 0
		 )
		 INSERT INTO node_deletion_audit (tenant_id, node_id, job_id, reason, snapshot)
		 SELECT n.tenant_id, n.id, $2, 'connectivity_unreachable', to_jsonb(n)
		   FROM nodes n JOIN targets t ON t.node_id = n.id
		 ON CONFLICT DO NOTHING`,
		scope.TenantID, jobID); err != nil {
		return 0, fmt.Errorf("purge unreachable nodes audit: %w", err)
	}
	tag, err := tx.Exec(ctx,
		`WITH targets AS (
		    SELECT i.node_id
		      FROM inspection_job_items i
		      JOIN node_inspections ni ON ni.tenant_id = i.tenant_id AND ni.id = i.inspection_id
		     WHERE i.tenant_id = $1 AND i.job_id = $2
		       AND i.status = 'completed'
		       AND ni.results->'connectivity'->>'status' = 'unknown'
		       AND COALESCE((ni.results->'connectivity'->'data'->>'reachable')::int, -1) = 0
		 )
		 DELETE FROM nodes n USING targets t
		 WHERE n.tenant_id = $1 AND n.id = t.node_id`,
		scope.TenantID, jobID)
	if err != nil {
		return 0, fmt.Errorf("purge unreachable nodes: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("purge unreachable nodes: %w", err)
	}
	return tag.RowsAffected(), nil
}
