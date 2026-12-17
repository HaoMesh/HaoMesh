package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"haomesh/internal/model"
	"haomesh/internal/query"
)

// Inspection center limits. They mirror migration 000032's CHECK constraints
// and the queue/API configuration documented in docs/design/inspection-center.md.
const (
	MaxInspectionJobNameLen          = model.MaxInspectionJobNameLen
	MaxInspectionScopeLen            = model.MaxInspectionScopeLen
	MaxInspectionJobNodes            = model.MaxInspectionJobNodes
	MaxActiveInspectionJobs          = model.MaxActiveInspectionJobs
	MinInspectionScheduleIntervalSec = model.MinInspectionScheduleIntervalSec
	DefaultInspectionJobPageLimit    = model.DefaultInspectionJobPageLimit
	MaxInspectionJobPageLimit        = model.MaxInspectionJobPageLimit
	DefaultInspectionJobItemLimit    = model.DefaultInspectionJobItemLimit
	MaxInspectionJobItemLimit        = model.MaxInspectionJobItemLimit
)

const (
	InspectionJobStatusQueued    = model.InspectionJobStatusQueued
	InspectionJobStatusRunning   = model.InspectionJobStatusRunning
	InspectionJobStatusCompleted = model.InspectionJobStatusCompleted
	InspectionJobStatusPartial   = model.InspectionJobStatusPartial
	InspectionJobStatusFailed    = model.InspectionJobStatusFailed
	InspectionJobStatusCancelled = model.InspectionJobStatusCancelled
)

const (
	InspectionItemStatusQueued    = model.InspectionItemStatusQueued
	InspectionItemStatusRunning   = model.InspectionItemStatusRunning
	InspectionItemStatusCompleted = model.InspectionItemStatusCompleted
	InspectionItemStatusFailed    = model.InspectionItemStatusFailed
	InspectionItemStatusSkipped   = model.InspectionItemStatusSkipped
	InspectionItemStatusCancelled = model.InspectionItemStatusCancelled
)

// Sentinel errors let the API map validation and conflict failures to stable
// HTTP codes instead of exposing SQL text.
var (
	ErrInvalidJob      = model.ErrInvalidJob
	ErrInvalidSchedule = model.ErrInvalidSchedule
	ErrInvalidScope    = model.ErrInvalidScope
	ErrInvalidNodes    = model.ErrInvalidNodes
	ErrTooManyNodes    = model.ErrTooManyNodes
	ErrJobLimit        = model.ErrJobLimit
)

// InspectionJob is one persisted batch. Progress counts are aggregated from
// inspection_job_items on every read, so they always match the item table.
type InspectionJob = model.InspectionJob

// InspectionJobItem is one node in a batch. NodeName/NodeServer are joined
// from nodes for display only; execution uses NodeID and the job's checks.
type InspectionJobItem = model.InspectionJobItem

// ClaimedInspectionItem carries the job's checks and the node's primary source
// category/id so the queue can serialize paid subscriptions to avoid airport
// anti-abuse rate limits while running free/wild pools concurrently.
type ClaimedInspectionItem = model.ClaimedInspectionItem

// InspectionSchedule is a recurring batch definition. Names are unique per
// tenant, case-insensitively.
type InspectionSchedule = model.InspectionSchedule

type CreateInspectionJobInput = model.CreateInspectionJobInput

type CreateInspectionScheduleInput = model.CreateInspectionScheduleInput

type UpdateInspectionScheduleInput = model.UpdateInspectionScheduleInput

type InspectionJobRepository struct {
	store *Store
}

func NewInspectionJobRepository(s *Store) *InspectionJobRepository {
	return &InspectionJobRepository{store: s}
}

type InspectionScheduleRepository struct {
	store *Store
}

func NewInspectionScheduleRepository(s *Store) *InspectionScheduleRepository {
	return &InspectionScheduleRepository{store: s}
}

func validateInspectionCenterName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if !utf8.ValidString(name) || strings.IndexByte(name, 0) >= 0 {
		return "", errors.New("name must be valid UTF-8 without NUL bytes")
	}
	length := utf8.RuneCountInString(name)
	if length < 1 || length > MaxInspectionJobNameLen {
		return "", fmt.Errorf("name must be 1 to %d characters", MaxInspectionJobNameLen)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", errors.New("name must not contain control characters")
		}
	}
	return name, nil
}

func validateInspectionCenterScope(expression string, required bool) (string, error) {
	expression = strings.TrimSpace(expression)
	if required && expression == "" {
		return "", errors.New("scope expression is required")
	}
	if !utf8.ValidString(expression) || strings.IndexByte(expression, 0) >= 0 {
		return "", errors.New("scope expression must be valid UTF-8 without NUL bytes")
	}
	if utf8.RuneCountInString(expression) > MaxInspectionScopeLen {
		return "", fmt.Errorf("scope expression must be at most %d characters", MaxInspectionScopeLen)
	}
	if _, _, err := query.Build(expression, 2); err != nil {
		return "", fmt.Errorf("invalid scope expression: %w", err)
	}
	return expression, nil
}

// normalizeInspectionCenterChecks trims and de-duplicates the requested check
// ids. The API additionally validates the ids against the engine whitelist;
// the store cannot import the engine package without creating a cycle.
func normalizeInspectionCenterChecks(checks []string) ([]string, error) {
	if len(checks) == 0 || len(checks) > MaxInspectionChecks {
		return nil, fmt.Errorf("inspection requires 1 to %d checks", MaxInspectionChecks)
	}
	out := make([]string, 0, len(checks))
	seen := make(map[string]struct{}, len(checks))
	for _, raw := range checks {
		id := strings.TrimSpace(raw)
		if id == "" {
			return nil, errors.New("inspection check id must not be empty")
		}
		if !utf8.ValidString(id) || strings.IndexByte(id, 0) >= 0 {
			return nil, errors.New("inspection check id must be valid UTF-8 without NUL bytes")
		}
		for _, r := range id {
			if unicode.IsControl(r) {
				return nil, errors.New("inspection check id must not contain control characters")
			}
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, nil
}

func normalizeInspectionJobNodeIDs(ids []string) ([]string, error) {
	if len(ids) > MaxInspectionJobNodes {
		return nil, ErrTooManyNodes
	}
	out := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		parsed, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("%w: %q is not a UUID", ErrInvalidNodes, raw)
		}
		id := parsed.String()
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, nil
}

func validInspectionJobStatus(status string) bool {
	switch status {
	case InspectionJobStatusQueued, InspectionJobStatusRunning,
		InspectionJobStatusCompleted, InspectionJobStatusPartial,
		InspectionJobStatusFailed, InspectionJobStatusCancelled:
		return true
	default:
		return false
	}
}

func validInspectionItemFinishStatus(status string) bool {
	switch status {
	case InspectionItemStatusCompleted, InspectionItemStatusFailed,
		InspectionItemStatusSkipped, InspectionItemStatusCancelled:
		return true
	default:
		return false
	}
}

// CreateInspectionJob expands the scope (or validates the explicit node ids),
// inserts the job and its queued items in one transaction, and enforces the
// per-tenant active-job cap. An empty node set creates an already completed
// zero-item job so scheduled runs remain observable.
func (r *InspectionJobRepository) CreateInspectionJob(ctx context.Context, scope TenantScope, in CreateInspectionJobInput) (*InspectionJob, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	name, err := validateInspectionCenterName(in.Name)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidJob, err)
	}
	checks, err := normalizeInspectionCenterChecks(in.Checks)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidJob, err)
	}
	nodeIDs, err := normalizeInspectionJobNodeIDs(in.NodeIDs)
	if err != nil {
		return nil, err
	}
	hasScope := strings.TrimSpace(in.Scope) != ""
	if hasScope == (len(nodeIDs) > 0) {
		return nil, fmt.Errorf("%w: provide exactly one of scope or nodeIds", ErrInvalidScope)
	}
	expression := ""
	if hasScope {
		expression, err = validateInspectionCenterScope(in.Scope, true)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidScope, err)
		}
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("create inspection job: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := lockInspectionTenantTx(ctx, tx, scope); err != nil {
		return nil, err
	}
	job, err := createInspectionJobTx(ctx, tx, scope, name, expression, checks, nodeIDs, in.Concurrency)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("create inspection job: %w", err)
	}
	return job, nil
}

// lockInspectionTenantTx serializes the per-tenant active-job count so two
// concurrent creates cannot both observe MaxActiveInspectionJobs-1. Callers
// must hold this lock before createInspectionJobTx.
func lockInspectionTenantTx(ctx context.Context, tx pgx.Tx, scope TenantScope) error {
	var tenantID string
	if err := tx.QueryRow(ctx,
		`SELECT id::text FROM tenants WHERE id=$1 FOR UPDATE`, scope.TenantID).Scan(&tenantID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("create inspection job: lock tenant: %w", err)
	}
	return nil
}

// createInspectionJobTx enforces the active-job cap, expands the node set and
// inserts the job plus its queued items. The caller owns the transaction and
// must already hold the tenant row lock.
func createInspectionJobTx(ctx context.Context, tx pgx.Tx, scope TenantScope, name, expression string, checks, nodeIDs []string, concurrency int) (*InspectionJob, error) {
	var active int
	if err := tx.QueryRow(ctx,
		`SELECT count(*)::int FROM inspection_jobs
		 WHERE tenant_id=$1 AND status IN ('queued','running')`,
		scope.TenantID).Scan(&active); err != nil {
		return nil, fmt.Errorf("create inspection job: count active jobs: %w", err)
	}
	if active >= MaxActiveInspectionJobs {
		return nil, ErrJobLimit
	}

	nodes, err := resolveInspectionJobNodes(ctx, tx, scope, expression, nodeIDs)
	if err != nil {
		return nil, err
	}

	jobID := uuid.NewString()
	now := time.Now().UTC()
	status := InspectionJobStatusQueued
	var startedAt, finishedAt any
	if len(nodes) == 0 {
		status = InspectionJobStatusCompleted
		startedAt = now
		finishedAt = now
	}
	row := tx.QueryRow(ctx,
		`INSERT INTO inspection_jobs
		 (id, tenant_id, name, scope_expression, checks, total, status, concurrency, started_at, finished_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		 RETURNING id::text, tenant_id::text, name, scope_expression, checks, total, status,
		           created_at, started_at, finished_at`,
		jobID, scope.TenantID, name, expression, checks, len(nodes), status,
		nullableConcurrency(concurrency), startedAt, finishedAt)
	job, err := scanInspectionJobBase(row)
	if err != nil {
		return nil, fmt.Errorf("create inspection job: %w", err)
	}
	if len(nodes) > 0 {
		rows := make([][]any, len(nodes))
		for i, nodeID := range nodes {
			rows[i] = []any{scope.TenantID, jobID, nodeID}
		}
		if _, err := tx.CopyFrom(ctx,
			pgx.Identifier{"inspection_job_items"},
			[]string{"tenant_id", "job_id", "node_id"},
			pgx.CopyFromRows(rows)); err != nil {
			return nil, fmt.Errorf("create inspection job items: %w", err)
		}
		job.Queued = len(nodes)
	}
	return job, nil
}

func resolveInspectionJobNodes(ctx context.Context, tx pgx.Tx, scope TenantScope, expression string, nodeIDs []string) ([]string, error) {
	if len(nodeIDs) > 0 {
		rows, err := tx.Query(ctx,
			`SELECT n.id::text
			 FROM nodes n
			 JOIN unnest($2::text[]) AS input(id_text) ON n.id = input.id_text::uuid
			 WHERE n.tenant_id=$1`,
			scope.TenantID, nodeIDs)
		if err != nil {
			return nil, fmt.Errorf("resolve inspection nodes: %w", err)
		}
		defer rows.Close()
		found := make(map[string]struct{}, len(nodeIDs))
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return nil, fmt.Errorf("scan inspection node: %w", err)
			}
			found[id] = struct{}{}
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("resolve inspection nodes: %w", err)
		}
		for _, id := range nodeIDs {
			if _, ok := found[id]; !ok {
				return nil, fmt.Errorf("%w: node %s is not in this tenant", ErrInvalidNodes, id)
			}
		}
		return nodeIDs, nil
	}

	where, args, err := query.Build(expression, 2)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidScope, err)
	}
	args = append([]any{scope.TenantID}, args...)
	rows, err := tx.Query(ctx,
		fmt.Sprintf(`SELECT n.id::text FROM nodes n
		 WHERE n.tenant_id=$1 AND NOT ('flag:blocked' = ANY(n.tag_keys)) AND (%s)
		 ORDER BY n.id ASC LIMIT %d`, where, MaxInspectionJobNodes+1), args...)
	if err != nil {
		return nil, fmt.Errorf("resolve inspection scope: %w", err)
	}
	defer rows.Close()
	out := make([]string, 0, 64)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan inspection scope node: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("resolve inspection scope: %w", err)
	}
	if len(out) > MaxInspectionJobNodes {
		return nil, ErrTooManyNodes
	}
	return out, nil
}

const inspectionJobCountsLateral = `LEFT JOIN LATERAL (
    SELECT
        count(*) FILTER (WHERE i.status='queued')::int AS queued,
        count(*) FILTER (WHERE i.status='running')::int AS running,
        count(*) FILTER (WHERE i.status='completed')::int AS completed,
        count(*) FILTER (WHERE i.status='failed')::int AS failed,
        count(*) FILTER (WHERE i.status='skipped')::int AS skipped,
        count(*) FILTER (WHERE i.status='cancelled')::int AS cancelled
    FROM inspection_job_items i
    WHERE i.tenant_id = j.tenant_id AND i.job_id = j.id
) c ON true`

const inspectionJobAggregateColumns = `j.id::text, j.tenant_id::text, j.name, j.scope_expression,
    j.checks, j.total, j.status, j.created_at, j.started_at, j.finished_at,
    c.queued, c.running, c.completed, c.failed, c.skipped, c.cancelled`

func (r *InspectionJobRepository) ListInspectionJobs(ctx context.Context, scope TenantScope, limit, offset int, status string) ([]InspectionJob, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	statuses := make([]string, 0, 2)
	for _, raw := range strings.Split(status, ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if !validInspectionJobStatus(raw) {
			return nil, fmt.Errorf("%w: unknown status %q", ErrInvalidJob, raw)
		}
		statuses = append(statuses, raw)
	}
	if limit <= 0 {
		limit = DefaultInspectionJobPageLimit
	}
	if limit > MaxInspectionJobPageLimit {
		limit = MaxInspectionJobPageLimit
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT `+inspectionJobAggregateColumns+`
		 FROM inspection_jobs j `+inspectionJobCountsLateral+`
		 WHERE j.tenant_id=$1 AND (cardinality($2::text[])=0 OR j.status = ANY($2))
		 ORDER BY j.created_at DESC, j.id DESC
		 LIMIT $3 OFFSET $4`,
		scope.TenantID, statuses, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list inspection jobs: %w", err)
	}
	defer rows.Close()
	out := make([]InspectionJob, 0)
	for rows.Next() {
		job, err := scanInspectionJobAggregate(rows)
		if err != nil {
			return nil, fmt.Errorf("scan inspection job: %w", err)
		}
		out = append(out, *job)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list inspection jobs: %w", err)
	}
	return out, nil
}

// GetInspectionJob returns one job plus a page of its items. Item pages are
// ordered by the identity id so callers can page deterministically.
func (r *InspectionJobRepository) GetInspectionJob(ctx context.Context, scope TenantScope, id string, itemLimit, itemOffset int) (*InspectionJob, []InspectionJobItem, error) {
	if err := scope.Validate(); err != nil {
		return nil, nil, err
	}
	id, err := parseUUID("inspection job id", id)
	if err != nil {
		return nil, nil, err
	}
	if itemLimit <= 0 {
		itemLimit = DefaultInspectionJobItemLimit
	}
	if itemLimit > MaxInspectionJobItemLimit {
		itemLimit = MaxInspectionJobItemLimit
	}
	if itemOffset < 0 {
		itemOffset = 0
	}
	row := r.store.pool.QueryRow(ctx,
		`SELECT `+inspectionJobAggregateColumns+`
		 FROM inspection_jobs j `+inspectionJobCountsLateral+`
		 WHERE j.tenant_id=$1 AND j.id=$2`,
		scope.TenantID, id)
	job, err := scanInspectionJobAggregate(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, fmt.Errorf("get inspection job: %w", err)
	}
	items, err := r.listInspectionJobItems(ctx, scope, id, itemLimit, itemOffset)
	if err != nil {
		return nil, nil, err
	}
	return job, items, nil
}

const inspectionJobItemColumns = `i.id, i.job_id::text, i.node_id::text,
    COALESCE(NULLIF(n.display_name,''), n.server, '') AS node_name,
    COALESCE(n.server, '') AS node_server,
    i.status, i.inspection_id::text, i.run_id::text,
    i.error_code, i.error_message,
    i.created_at, i.started_at, i.finished_at`

func (r *InspectionJobRepository) listInspectionJobItems(ctx context.Context, scope TenantScope, jobID string, limit, offset int) ([]InspectionJobItem, error) {
	rows, err := r.store.pool.Query(ctx,
		`SELECT `+inspectionJobItemColumns+`
		 FROM inspection_job_items i
		 LEFT JOIN nodes n ON n.tenant_id=i.tenant_id AND n.id=i.node_id
		 WHERE i.tenant_id=$1 AND i.job_id=$2
		 ORDER BY i.id ASC
		 LIMIT $3 OFFSET $4`,
		scope.TenantID, jobID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list inspection job items: %w", err)
	}
	defer rows.Close()
	out := make([]InspectionJobItem, 0)
	for rows.Next() {
		item, err := scanInspectionJobItem(rows)
		if err != nil {
			return nil, fmt.Errorf("scan inspection job item: %w", err)
		}
		out = append(out, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list inspection job items: %w", err)
	}
	return out, nil
}

// CancelInspectionJob cancels only queued items. Running items finish on their
// own, and the job is re-aggregated from the resulting item states.
func (r *InspectionJobRepository) CancelInspectionJob(ctx context.Context, scope TenantScope, id string) (*InspectionJob, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	id, err := parseUUID("inspection job id", id)
	if err != nil {
		return nil, err
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("cancel inspection job: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM inspection_jobs WHERE tenant_id=$1 AND id=$2)`,
		scope.TenantID, id).Scan(&exists); err != nil {
		return nil, fmt.Errorf("cancel inspection job: %w", err)
	}
	if !exists {
		return nil, ErrNotFound
	}
	if _, err := tx.Exec(ctx,
		`UPDATE inspection_job_items
		 SET status='cancelled', finished_at=now()
		 WHERE tenant_id=$1 AND job_id=$2 AND status='queued'`,
		scope.TenantID, id); err != nil {
		return nil, fmt.Errorf("cancel inspection job items: %w", err)
	}
	job, err := recomputeInspectionJobTx(ctx, tx, scope, id)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("cancel inspection job: %w", err)
	}
	return job, nil
}

// DeleteInspectionJob deletes a single non-active inspection job and its items.
func (r *InspectionJobRepository) DeleteInspectionJob(ctx context.Context, scope TenantScope, id string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	id, err := parseUUID("inspection job id", id)
	if err != nil {
		return err
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("delete inspection job: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status string
	err = tx.QueryRow(ctx,
		`SELECT status FROM inspection_jobs WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, id).Scan(&status)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("delete inspection job: %w", err)
	}
	if status == InspectionJobStatusQueued || status == InspectionJobStatusRunning {
		return fmt.Errorf("%w: cannot delete an active inspection job", ErrInvalidJob)
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM inspection_job_items WHERE tenant_id=$1 AND job_id=$2`,
		scope.TenantID, id); err != nil {
		return fmt.Errorf("delete inspection job items: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM inspection_jobs WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, id); err != nil {
		return fmt.Errorf("delete inspection job: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("delete inspection job: %w", err)
	}
	return nil
}

// CleanupInspectionJobs deletes non-active inspection jobs matching mode
// ("finished" deletes completed/partial/failed/cancelled; "failed"
// deletes failed/partial/cancelled).
func (r *InspectionJobRepository) CleanupInspectionJobs(ctx context.Context, scope TenantScope, mode string) (int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	statuses := []string{
		InspectionJobStatusCompleted,
		InspectionJobStatusPartial,
		InspectionJobStatusFailed,
		InspectionJobStatusCancelled,
	}
	switch strings.TrimSpace(mode) {
	case "", "finished", "all":
		// all non-active jobs
	case "failed", "abnormal":
		statuses = []string{
			InspectionJobStatusPartial,
			InspectionJobStatusFailed,
			InspectionJobStatusCancelled,
		}
	default:
		return 0, fmt.Errorf("%w: cleanup mode must be finished or failed", ErrInvalidJob)
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("cleanup inspection jobs: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx,
		`DELETE FROM inspection_job_items
		 WHERE tenant_id=$1 AND job_id IN (
		   SELECT id FROM inspection_jobs WHERE tenant_id=$1 AND status = ANY($2)
		 )`,
		scope.TenantID, statuses); err != nil {
		return 0, fmt.Errorf("cleanup inspection job items: %w", err)
	}
	tag, err := tx.Exec(ctx,
		`DELETE FROM inspection_jobs WHERE tenant_id=$1 AND status = ANY($2)`,
		scope.TenantID, statuses)
	if err != nil {
		return 0, fmt.Errorf("cleanup inspection jobs: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("cleanup inspection jobs: %w", err)
	}
	return tag.RowsAffected(), nil
}

// ClaimInspectionJobItems atomically claims up to limit queued items with
// FOR UPDATE SKIP LOCKED. It marks them running and flips the owning jobs to
// running (stamping started_at once).
func (r *InspectionJobRepository) ClaimInspectionJobItems(ctx context.Context, scope TenantScope, limit int) ([]ClaimedInspectionItem, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		return []ClaimedInspectionItem{}, nil
	}
	if limit > 1000 {
		limit = 1000
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("claim inspection items: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Capacity is enforced per batch: a job may only have as many items in
	// flight as its own concurrency (or the tenant default). Without this the
	// claim marks every queued item running before it can start, which makes
	// the batch look like it ran everything at once and leaves those rows
	// uncancellable (only queued items can be cancelled).
	rows, err := tx.Query(ctx,
		`WITH capacity AS (
		   SELECT j.id AS job_id,
		          COALESCE(j.concurrency, $3) AS lim,
		          (SELECT count(*) FROM inspection_job_items r
		            WHERE r.tenant_id=j.tenant_id AND r.job_id=j.id
		              AND r.status='running') AS inflight
		   FROM inspection_jobs j
		   WHERE j.tenant_id=$1 AND j.status IN ('queued','running')
		 ),
		 claimable AS (
		   SELECT i.id,
		          ROW_NUMBER() OVER (PARTITION BY i.job_id ORDER BY i.id) AS rn,
		          GREATEST(c.lim - c.inflight, 0) AS free
		   FROM inspection_job_items i
		   JOIN capacity c ON c.job_id=i.job_id
		   WHERE i.tenant_id=$1 AND i.status='queued'
		 )
		 SELECT i.id, i.job_id::text, i.node_id::text, j.checks,
		        COALESCE(owner.source_id::text, ''), COALESCE(n.source_category, 'unclassified'),
		        COALESCE(j.concurrency, 0)
		 FROM inspection_job_items i
		 JOIN claimable cl ON cl.id=i.id AND cl.rn <= cl.free
		 JOIN inspection_jobs j ON j.tenant_id=i.tenant_id AND j.id=i.job_id
		 LEFT JOIN nodes n ON n.tenant_id=i.tenant_id AND n.id=i.node_id
		 LEFT JOIN LATERAL (
		   SELECT sg.source_id
		   FROM sightings sg
		   WHERE sg.tenant_id = i.tenant_id AND sg.node_id = i.node_id AND sg.active
		   ORDER BY sg.first_seen_at ASC, sg.source_id ASC
		   LIMIT 1
		 ) owner ON true
		 -- Re-check the status after a concurrent claim committed while this
		 -- statement waited on the row lock; without it EvalPlanQual keeps a
		 -- row that another transaction already moved to running.
		 WHERE i.tenant_id=$1 AND i.status='queued'
		 ORDER BY i.id ASC
		 LIMIT $2
		 FOR UPDATE OF i SKIP LOCKED`,
		scope.TenantID, limit, model.DefaultConcurrency)
	if err != nil {
		return nil, fmt.Errorf("claim inspection items: %w", err)
	}
	claimed := make([]ClaimedInspectionItem, 0, limit)
	itemIDs := make([]int64, 0, limit)
	jobSet := make(map[string]struct{})
	for rows.Next() {
		var item ClaimedInspectionItem
		if err := rows.Scan(&item.ID, &item.JobID, &item.NodeID, &item.Checks, &item.SourceID, &item.SourceCategory, &item.JobConcurrency); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan claimed inspection item: %w", err)
		}
		item.Status = InspectionItemStatusRunning
		claimed = append(claimed, item)
		itemIDs = append(itemIDs, item.ID)
		jobSet[item.JobID] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("claim inspection items: %w", err)
	}
	rows.Close()
	if len(claimed) == 0 {
		if err := tx.Commit(ctx); err != nil {
			return nil, fmt.Errorf("claim inspection items: %w", err)
		}
		return claimed, nil
	}

	tag, err := tx.Exec(ctx,
		`UPDATE inspection_job_items
		 SET status='running', started_at=now()
		 WHERE tenant_id=$1 AND id = ANY($2::bigint[]) AND status='queued'`,
		scope.TenantID, itemIDs)
	if err != nil {
		return nil, fmt.Errorf("mark inspection items running: %w", err)
	}
	if int(tag.RowsAffected()) != len(claimed) {
		return nil, fmt.Errorf("claim inspection items: claimed %d but updated %d", len(claimed), tag.RowsAffected())
	}
	jobIDs := make([]string, 0, len(jobSet))
	for id := range jobSet {
		jobIDs = append(jobIDs, id)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE inspection_jobs
		 SET status='running', started_at=COALESCE(started_at, now())
		 WHERE tenant_id=$1
		   AND id IN (SELECT x::uuid FROM unnest($2::text[]) AS x)
		   AND status='queued'`,
		scope.TenantID, jobIDs); err != nil {
		return nil, fmt.Errorf("mark inspection jobs running: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("claim inspection items: %w", err)
	}
	now := time.Now().UTC()
	for i := range claimed {
		claimed[i].StartedAt = &now
	}
	return claimed, nil
}

// FinishInspectionJobItem stores the terminal item state and re-aggregates the
// job. Finishing an already terminal item is idempotent and returns the stored
// state instead of an error.
func (r *InspectionJobRepository) FinishInspectionJobItem(ctx context.Context, scope TenantScope, itemID int64, status, inspectionID, runID, errorCode, message string) (*InspectionJobItem, *InspectionJob, error) {
	if err := scope.Validate(); err != nil {
		return nil, nil, err
	}
	if itemID <= 0 {
		return nil, nil, fmt.Errorf("%w: invalid item id", ErrInvalidJob)
	}
	if !validInspectionItemFinishStatus(status) {
		return nil, nil, fmt.Errorf("%w: invalid item status %q", ErrInvalidJob, status)
	}
	inspectionArg, err := nullableUUID("inspection id", inspectionID)
	if err != nil {
		return nil, nil, err
	}
	runArg, err := nullableUUID("inspection run id", runID)
	if err != nil {
		return nil, nil, err
	}
	errorCode = truncateInspectionCenterText(strings.TrimSpace(errorCode), 128)
	message = truncateInspectionCenterText(message, 1024)

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("finish inspection item: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var jobID string
	err = tx.QueryRow(ctx,
		`UPDATE inspection_job_items
		 SET status=$3, inspection_id=$4, run_id=$5, error_code=$6, error_message=$7, finished_at=now()
		 WHERE tenant_id=$1 AND id=$2 AND status IN ('queued','running')
		 RETURNING job_id::text`,
		scope.TenantID, itemID, status, inspectionArg, runArg,
		nullableText(errorCode), nullableText(message)).Scan(&jobID)
	if errors.Is(err, pgx.ErrNoRows) {
		item, itemErr := getInspectionJobItemTx(ctx, tx, scope, itemID)
		if itemErr != nil {
			return nil, nil, itemErr
		}
		// Recompute even on the idempotent path: a retried finish is the last
		// writer for its job, so it must repair any stale status left by an
		// older concurrent finish instead of returning it unchanged.
		job, jobErr := recomputeInspectionJobTx(ctx, tx, scope, item.JobID)
		if jobErr != nil {
			return nil, nil, jobErr
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, nil, fmt.Errorf("finish inspection item: %w", err)
		}
		return item, job, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("finish inspection item: %w", err)
	}
	job, err := recomputeInspectionJobTx(ctx, tx, scope, jobID)
	if err != nil {
		return nil, nil, err
	}
	item, err := getInspectionJobItemTx(ctx, tx, scope, itemID)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, fmt.Errorf("finish inspection item: %w", err)
	}
	return item, job, nil
}

// ReclaimStaleInspectionItems fails running items whose started_at is older
// than olderThan and re-aggregates their jobs. It returns how many rows were
// reclaimed.
func (r *InspectionJobRepository) ReclaimStaleInspectionItems(ctx context.Context, scope TenantScope, olderThan time.Time) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	if olderThan.IsZero() {
		olderThan = time.Now().UTC()
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("reclaim inspection items: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx,
		`UPDATE inspection_job_items
		 SET status='failed', error_code='stale',
		     error_message='inspection execution exceeded the stale threshold',
		     finished_at=now()
		 WHERE tenant_id=$1 AND status='running' AND COALESCE(started_at, created_at) < $2
		 RETURNING job_id::text`,
		scope.TenantID, olderThan.UTC())
	if err != nil {
		return 0, fmt.Errorf("reclaim stale inspection items: %w", err)
	}
	jobSet := make(map[string]struct{})
	count := 0
	for rows.Next() {
		var jobID string
		if err := rows.Scan(&jobID); err != nil {
			rows.Close()
			return 0, fmt.Errorf("scan stale inspection item: %w", err)
		}
		jobSet[jobID] = struct{}{}
		count++
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("reclaim stale inspection items: %w", err)
	}
	rows.Close()
	for jobID := range jobSet {
		if _, err := recomputeInspectionJobTx(ctx, tx, scope, jobID); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("reclaim inspection items: %w", err)
	}
	return count, nil
}

func recomputeInspectionJobTx(ctx context.Context, tx pgx.Tx, scope TenantScope, jobID string) (*InspectionJob, error) {
	// Lock the job row in its own statement before counting. The count and
	// UPDATE below share one READ COMMITTED snapshot; if the lock were taken
	// by that statement, a concurrent finish that commits while this
	// transaction waits would stay invisible and the last writer could
	// overwrite a terminal status with running/queued and clear finished_at.
	// The lock wait ends here, so the following statements take fresh
	// snapshots that include every item update committed before the lock was
	// granted.
	var lockedID string
	err := tx.QueryRow(ctx,
		`SELECT id::text FROM inspection_jobs WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
		scope.TenantID, jobID).Scan(&lockedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("lock inspection job: %w", err)
	}

	if _, err := tx.Exec(ctx,
		`WITH c AS (
		    SELECT
		        count(*) FILTER (WHERE status='queued')::int AS queued,
		        count(*) FILTER (WHERE status='running')::int AS running,
		        count(*) FILTER (WHERE status='completed')::int AS completed,
		        count(*) FILTER (WHERE status='failed')::int AS failed,
		        count(*) FILTER (WHERE status='skipped')::int AS skipped,
		        count(*) FILTER (WHERE status='cancelled')::int AS cancelled,
		        count(*)::int AS item_count
		    FROM inspection_job_items
		    WHERE tenant_id=$1 AND job_id=$2
		)
		UPDATE inspection_jobs j
		SET status = CASE
		        WHEN c.item_count = 0 THEN 'completed'
		        WHEN c.running > 0 THEN 'running'
		        WHEN c.queued > 0 THEN 'queued'
		        WHEN c.completed = c.item_count THEN 'completed'
		        WHEN c.cancelled = c.item_count THEN 'cancelled'
		        WHEN c.completed > 0 THEN 'partial'
		        ELSE 'failed'
		    END,
		    started_at = CASE
		        WHEN c.running > 0 AND j.started_at IS NULL THEN now()
		        ELSE j.started_at
		    END,
		    finished_at = CASE
		        WHEN c.queued = 0 AND c.running = 0 THEN COALESCE(j.finished_at, now())
		        ELSE NULL
		    END
		FROM c
		WHERE j.tenant_id=$1 AND j.id=$2`,
		scope.TenantID, jobID); err != nil {
		return nil, fmt.Errorf("recompute inspection job: %w", err)
	}
	return getInspectionJobTx(ctx, tx, scope, jobID)
}

func getInspectionJobTx(ctx context.Context, tx pgx.Tx, scope TenantScope, jobID string) (*InspectionJob, error) {
	row := tx.QueryRow(ctx,
		`SELECT `+inspectionJobAggregateColumns+`
		 FROM inspection_jobs j `+inspectionJobCountsLateral+`
		 WHERE j.tenant_id=$1 AND j.id=$2`,
		scope.TenantID, jobID)
	job, err := scanInspectionJobAggregate(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get inspection job: %w", err)
	}
	return job, nil
}

func getInspectionJobItemTx(ctx context.Context, tx pgx.Tx, scope TenantScope, itemID int64) (*InspectionJobItem, error) {
	row := tx.QueryRow(ctx,
		`SELECT `+inspectionJobItemColumns+`
		 FROM inspection_job_items i
		 LEFT JOIN nodes n ON n.tenant_id=i.tenant_id AND n.id=i.node_id
		 WHERE i.tenant_id=$1 AND i.id=$2`,
		scope.TenantID, itemID)
	item, err := scanInspectionJobItem(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get inspection job item: %w", err)
	}
	return item, nil
}

// CreateInspectionSchedule validates and inserts a recurring plan. New enabled
// schedules first become due after one interval; use RunNow for an immediate
// job.
func (r *InspectionScheduleRepository) CreateInspectionSchedule(ctx context.Context, scope TenantScope, in CreateInspectionScheduleInput) (*InspectionSchedule, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	name, expression, checks, interval, err := validateInspectionScheduleInput(in.Name, in.ScopeExpression, in.Checks, in.IntervalSec)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	var nextRun any
	if in.Enabled {
		next := now.Add(time.Duration(interval) * time.Second)
		nextRun = next
	}
	row := r.store.pool.QueryRow(ctx,
		`INSERT INTO inspection_schedules
		 (id, tenant_id, name, scope_expression, checks, interval_sec, concurrency, enabled, next_run_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		 RETURNING `+inspectionScheduleColumns,
		uuid.NewString(), scope.TenantID, name, expression, checks, interval,
		nullableConcurrency(in.Concurrency), in.Enabled, nextRun)
	schedule, err := scanInspectionSchedule(row)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, model.ErrNameConflict
		}
		return nil, fmt.Errorf("create inspection schedule: %w", err)
	}
	return schedule, nil
}

func (r *InspectionScheduleRepository) GetInspectionSchedule(ctx context.Context, scope TenantScope, id string) (*InspectionSchedule, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	id, err := parseUUID("inspection schedule id", id)
	if err != nil {
		return nil, err
	}
	row := r.store.pool.QueryRow(ctx,
		`SELECT `+inspectionScheduleColumns+` FROM inspection_schedules
		 WHERE tenant_id=$1 AND id=$2`, scope.TenantID, id)
	schedule, err := scanInspectionSchedule(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get inspection schedule: %w", err)
	}
	return schedule, nil
}

func (r *InspectionScheduleRepository) ListInspectionSchedules(ctx context.Context, scope TenantScope) ([]InspectionSchedule, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT `+inspectionScheduleColumns+` FROM inspection_schedules
		 WHERE tenant_id=$1 ORDER BY name ASC, id ASC`, scope.TenantID)
	if err != nil {
		return nil, fmt.Errorf("list inspection schedules: %w", err)
	}
	defer rows.Close()
	out := make([]InspectionSchedule, 0)
	for rows.Next() {
		schedule, err := scanInspectionSchedule(rows)
		if err != nil {
			return nil, fmt.Errorf("scan inspection schedule: %w", err)
		}
		out = append(out, *schedule)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list inspection schedules: %w", err)
	}
	return out, nil
}

func (r *InspectionScheduleRepository) UpdateInspectionSchedule(ctx context.Context, scope TenantScope, id string, in UpdateInspectionScheduleInput) (*InspectionSchedule, error) {
	current, err := r.GetInspectionSchedule(ctx, scope, id)
	if err != nil {
		return nil, err
	}
	name := current.Name
	if in.Name != nil {
		name, err = validateInspectionCenterName(*in.Name)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidSchedule, err)
		}
	}
	expression := current.ScopeExpression
	if in.ScopeExpression != nil {
		expression, err = validateInspectionCenterScope(*in.ScopeExpression, true)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidSchedule, err)
		}
	}
	checks := current.Checks
	if in.Checks != nil {
		checks, err = normalizeInspectionCenterChecks(*in.Checks)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidSchedule, err)
		}
	}
	interval := current.IntervalSec
	intervalChanged := false
	if in.IntervalSec != nil {
		if *in.IntervalSec < MinInspectionScheduleIntervalSec {
			return nil, fmt.Errorf("%w: interval must be at least %d seconds", ErrInvalidSchedule, MinInspectionScheduleIntervalSec)
		}
		interval = *in.IntervalSec
		intervalChanged = interval != current.IntervalSec
	}
	concurrency := current.Concurrency
	if in.Concurrency != nil {
		concurrency = *in.Concurrency
	}
	enabled := current.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	now := time.Now().UTC()
	var nextRun any
	switch {
	case !enabled:
		// Disabling clears the due time; re-enabling schedules a fresh run.
	case current.NextRunAt == nil || (!current.Enabled && enabled) || intervalChanged:
		nextRun = now.Add(time.Duration(interval) * time.Second)
	default:
		nextRun = *current.NextRunAt
	}
	row := r.store.pool.QueryRow(ctx,
		`UPDATE inspection_schedules
		 SET name=$3, scope_expression=$4, checks=$5, interval_sec=$6,
		     concurrency=$7, enabled=$8, next_run_at=$9, updated_at=now()
		 WHERE tenant_id=$1 AND id=$2
		 RETURNING `+inspectionScheduleColumns,
		scope.TenantID, current.ID, name, expression, checks, interval,
		nullableConcurrency(concurrency), enabled, nextRun)
	updated, err := scanInspectionSchedule(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		if isUniqueViolation(err) {
			return nil, model.ErrNameConflict
		}
		return nil, fmt.Errorf("update inspection schedule: %w", err)
	}
	return updated, nil
}

func (r *InspectionScheduleRepository) DeleteInspectionSchedule(ctx context.Context, scope TenantScope, id string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	id, err := parseUUID("inspection schedule id", id)
	if err != nil {
		return err
	}
	tag, err := r.store.pool.Exec(ctx,
		`DELETE FROM inspection_schedules WHERE tenant_id=$1 AND id=$2`, scope.TenantID, id)
	if err != nil {
		return fmt.Errorf("delete inspection schedule: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DueInspectionScheduleRun is the outcome of one atomically claimed schedule.
// Err reports a job creation failure that still advanced the schedule (today
// only ErrJobLimit), matching the queue's retry-storm protection; Job is nil
// exactly when Err is set.
type DueInspectionScheduleRun = model.DueInspectionScheduleRun

// RunDueInspectionSchedules claims due schedules one at a time with
// FOR UPDATE SKIP LOCKED, creates each job and advances last_run_at /
// next_run_at in the same transaction. A concurrent runner therefore skips a
// row another runner owns instead of creating a duplicate job for the same
// due time, and a crash between job creation and advancement rolls both back.
//
// A deterministic job-creation failure (job limit, too many expanded nodes,
// invalid stored scope) still advances the schedule so a busy tenant does not
// retry the same plan every tick; transient failures roll the schedule back
// and are returned to the caller.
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
		tx, err := r.store.pool.Begin(ctx)
		if err != nil {
			return out, fmt.Errorf("run due inspection schedules: %w", err)
		}
		run, err := runDueInspectionScheduleTx(ctx, tx, scope, now)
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
		out = append(out, *run)
	}
	return out, nil
}

// runDueInspectionScheduleTx locks at most one due schedule. It returns
// (nil, nil) when no due schedule is available to this runner.
func runDueInspectionScheduleTx(ctx context.Context, tx pgx.Tx, scope TenantScope, now time.Time) (*DueInspectionScheduleRun, error) {
	row := tx.QueryRow(ctx,
		`SELECT `+inspectionScheduleColumns+` FROM inspection_schedules
		 WHERE tenant_id=$1 AND enabled=true AND next_run_at <= $2
		 ORDER BY next_run_at ASC, id ASC
		 LIMIT 1
		 FOR UPDATE SKIP LOCKED`,
		scope.TenantID, now)
	schedule, err := scanInspectionSchedule(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim due inspection schedule: %w", err)
	}
	if err := lockInspectionTenantTx(ctx, tx, scope); err != nil {
		return nil, err
	}
	job, jobErr := createInspectionJobTx(ctx, tx, scope, schedule.Name, schedule.ScopeExpression, schedule.Checks, nil, schedule.Concurrency)
	if jobErr != nil && !inspectionScheduleSkipsRun(jobErr) {
		return nil, jobErr
	}
	advanced, err := advanceInspectionScheduleTx(ctx, tx, scope, schedule.ID, now)
	if err != nil {
		return nil, err
	}
	return &DueInspectionScheduleRun{Schedule: *advanced, Job: job, Err: jobErr}, nil
}

// inspectionScheduleSkipsRun reports deterministic job creation failures that
// must consume the due run instead of retrying every tick. It mirrors the old
// runner's advance-on-error behavior for input-class failures while still
// rolling back transient database errors.
func inspectionScheduleSkipsRun(err error) bool {
	return errors.Is(err, ErrJobLimit) || errors.Is(err, ErrTooManyNodes) ||
		errors.Is(err, ErrInvalidScope) || errors.Is(err, ErrInvalidNodes)
}

// advanceInspectionScheduleTx moves the schedule past the run that just
// happened. The caller must already hold the schedule row lock.
func advanceInspectionScheduleTx(ctx context.Context, tx pgx.Tx, scope TenantScope, id string, now time.Time) (*InspectionSchedule, error) {
	row := tx.QueryRow(ctx,
		`UPDATE inspection_schedules
		 SET last_run_at=$3::timestamptz,
		     next_run_at=$3::timestamptz + make_interval(secs => interval_sec),
		     updated_at=now()
		 WHERE tenant_id=$1 AND id=$2
		 RETURNING `+inspectionScheduleColumns,
		scope.TenantID, id, now)
	schedule, err := scanInspectionSchedule(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("advance inspection schedule: %w", err)
	}
	return schedule, nil
}

// RunInspectionScheduleNow creates one job from the schedule scope and advances
// the schedule in one transaction. It holds the schedule row lock, so a
// concurrent due runner cannot also create a job for the same due time.
// Job-limit and other creation failures roll back, leaving next_run_at
// untouched so the caller can retry.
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
	job, err := createInspectionJobTx(ctx, tx, scope, schedule.Name, schedule.ScopeExpression, schedule.Checks, nil, schedule.Concurrency)
	if err != nil {
		return nil, nil, err
	}
	advanced, err := advanceInspectionScheduleTx(ctx, tx, scope, schedule.ID, time.Now().UTC())
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, fmt.Errorf("run inspection schedule now: %w", err)
	}
	return job, advanced, nil
}

const inspectionScheduleColumns = `id::text, tenant_id::text, name, scope_expression, checks,
    interval_sec, COALESCE(concurrency, 0), enabled, last_run_at, next_run_at, created_at, updated_at`

func validateInspectionScheduleInput(name, expression string, checks []string, interval int) (string, string, []string, int, error) {
	normalizedName, err := validateInspectionCenterName(name)
	if err != nil {
		return "", "", nil, 0, fmt.Errorf("%w: %v", ErrInvalidSchedule, err)
	}
	normalizedScope, err := validateInspectionCenterScope(expression, true)
	if err != nil {
		return "", "", nil, 0, fmt.Errorf("%w: %v", ErrInvalidSchedule, err)
	}
	normalizedChecks, err := normalizeInspectionCenterChecks(checks)
	if err != nil {
		return "", "", nil, 0, fmt.Errorf("%w: %v", ErrInvalidSchedule, err)
	}
	if interval < MinInspectionScheduleIntervalSec {
		return "", "", nil, 0, fmt.Errorf("%w: interval must be at least %d seconds",
			ErrInvalidSchedule, MinInspectionScheduleIntervalSec)
	}
	return normalizedName, normalizedScope, normalizedChecks, interval, nil
}

type inspectionJobScanner interface {
	Scan(dest ...any) error
}

func scanInspectionJobBase(row inspectionJobScanner) (*InspectionJob, error) {
	var out InspectionJob
	var checks []string
	var created, started, finished pgtype.Timestamptz
	if err := row.Scan(&out.ID, &out.TenantID, &out.Name, &out.ScopeExpression, &checks,
		&out.Total, &out.Status, &created, &started, &finished); err != nil {
		return nil, err
	}
	out.Checks = checks
	if out.Checks == nil {
		out.Checks = []string{}
	}
	out.CreatedAt = created.Time.UTC()
	if started.Valid {
		t := started.Time.UTC()
		out.StartedAt = &t
	}
	if finished.Valid {
		t := finished.Time.UTC()
		out.FinishedAt = &t
	}
	return &out, nil
}

func scanInspectionJobAggregate(row inspectionJobScanner) (*InspectionJob, error) {
	var out InspectionJob
	var checks []string
	var created, started, finished pgtype.Timestamptz
	if err := row.Scan(&out.ID, &out.TenantID, &out.Name, &out.ScopeExpression, &checks,
		&out.Total, &out.Status, &created, &started, &finished,
		&out.Queued, &out.Running, &out.Completed, &out.Failed, &out.Skipped, &out.Cancelled); err != nil {
		return nil, err
	}
	out.Checks = checks
	if out.Checks == nil {
		out.Checks = []string{}
	}
	out.CreatedAt = created.Time.UTC()
	if started.Valid {
		t := started.Time.UTC()
		out.StartedAt = &t
	}
	if finished.Valid {
		t := finished.Time.UTC()
		out.FinishedAt = &t
	}
	return &out, nil
}

func scanInspectionJobItem(row inspectionJobScanner) (*InspectionJobItem, error) {
	var out InspectionJobItem
	var inspectionID, runID, errorCode, errorMessage pgtype.Text
	var created, started, finished pgtype.Timestamptz
	if err := row.Scan(&out.ID, &out.JobID, &out.NodeID, &out.NodeName, &out.NodeServer,
		&out.Status, &inspectionID, &runID, &errorCode, &errorMessage,
		&created, &started, &finished); err != nil {
		return nil, err
	}
	if inspectionID.Valid {
		out.InspectionID = &inspectionID.String
	}
	if runID.Valid {
		out.RunID = &runID.String
	}
	if errorCode.Valid {
		out.ErrorCode = &errorCode.String
	}
	if errorMessage.Valid {
		out.ErrorMessage = &errorMessage.String
	}
	out.CreatedAt = created.Time.UTC()
	if started.Valid {
		t := started.Time.UTC()
		out.StartedAt = &t
	}
	if finished.Valid {
		t := finished.Time.UTC()
		out.FinishedAt = &t
	}
	return &out, nil
}

func scanInspectionSchedule(row inspectionJobScanner) (*InspectionSchedule, error) {
	var out InspectionSchedule
	var checks []string
	var lastRun, nextRun pgtype.Timestamptz
	if err := row.Scan(&out.ID, &out.TenantID, &out.Name, &out.ScopeExpression, &checks,
		&out.IntervalSec, &out.Concurrency, &out.Enabled, &lastRun, &nextRun,
		&out.CreatedAt, &out.UpdatedAt); err != nil {
		return nil, err
	}
	out.Checks = checks
	if out.Checks == nil {
		out.Checks = []string{}
	}
	if lastRun.Valid {
		t := lastRun.Time.UTC()
		out.LastRunAt = &t
	}
	if nextRun.Valid {
		t := nextRun.Time.UTC()
		out.NextRunAt = &t
	}
	out.CreatedAt = out.CreatedAt.UTC()
	out.UpdatedAt = out.UpdatedAt.UTC()
	return &out, nil
}

func nullableUUID(name, value string) (any, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	parsed, err := parseUUID(name, value)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidJob, err)
	}
	return parsed, nil
}

func nullableText(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// truncateInspectionCenterText removes control characters and bounds stored
// error text. Credentials are never written by the queue; this is a second
// line of defence for display fields.
func truncateInspectionCenterText(value string, limit int) string {
	value = strings.ToValidUTF8(value, "�")
	value = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(value))
	if limit > 0 {
		runes := []rune(value)
		if len(runes) > limit {
			return string(runes[:limit])
		}
	}
	return value
}

// nullableConcurrency writes NULL for the "use the tenant policy" case.
func nullableConcurrency(value int) any {
	if value <= 0 {
		return nil
	}
	return value
}
