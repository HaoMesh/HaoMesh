package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"nodehub/internal/model"

	"nodehub/internal/query"
)

// DetectionTarget is one configured unlock-check target. URLs and expected
// markers are tenant configuration; no provider names are hard-coded in the
// engine. ExpectMarker is matched literally against the bounded response body.
// DetectionTarget/DetectionPlan/DetectionResult/NodeDetectionResult/NodeDetectionPlanStatus
// are neutral DTOs (see internal/model).
type DetectionTarget = model.DetectionTarget
type DetectionPlan = model.DetectionPlan
type DetectionResult = model.DetectionResult
type NodeDetectionResult = model.NodeDetectionResult
type NodeDetectionPlanStatus = model.NodeDetectionPlanStatus

type CreateDetectionPlanInput = model.CreateDetectionPlanInput
type UpdateDetectionPlanInput = model.UpdateDetectionPlanInput

// DetectionPlanRepository owns all SQL for detection plans and results.
// Every tenant-owned method requires a validated TenantScope.
type DetectionPlanRepository struct {
	store *Store
}

func NewDetectionPlanRepository(s *Store) *DetectionPlanRepository {
	return &DetectionPlanRepository{store: s}
}

const detectionPlanColumns = `id::text, tenant_id::text, name, scope_expression, targets,
	interval_sec, enabled, last_run_at, next_run_at, created_at, updated_at`

const (
	MinDetectionIntervalSec = 300
	MaxDetectionTargets     = 50
	MaxDetectionNameLen     = 128
	MaxDetectionScopeLen    = 2000
	MaxDetectionTargetLen   = 2048
	MaxDetectionMarkerLen   = 512
)

// ValidateDetectionTargets checks configuration without touching the network.
func ValidateDetectionTargets(targets []DetectionTarget) error {
	if len(targets) == 0 || len(targets) > MaxDetectionTargets {
		return fmt.Errorf("detection plan requires 1 to %d targets", MaxDetectionTargets)
	}
	seen := make(map[string]struct{}, len(targets))
	for i, target := range targets {
		if strings.TrimSpace(target.Name) == "" || len(target.Name) > MaxDetectionNameLen {
			return fmt.Errorf("detection target %d has an invalid name", i+1)
		}
		if _, dup := seen[target.Name]; dup {
			return fmt.Errorf("detection target name %q is duplicated", target.Name)
		}
		seen[target.Name] = struct{}{}
		value := strings.TrimSpace(target.URL)
		if value == "" || len(value) > MaxDetectionTargetLen {
			return fmt.Errorf("detection target %q has an invalid URL", target.Name)
		}
		if len(target.ExpectMarker) > MaxDetectionMarkerLen {
			return fmt.Errorf("detection target %q has an overlong expect marker", target.Name)
		}
	}
	return nil
}

func normalizeDetectionTargets(targets []DetectionTarget) ([]byte, error) {
	if err := ValidateDetectionTargets(targets); err != nil {
		return nil, err
	}
	normalized := make([]DetectionTarget, len(targets))
	for i, target := range targets {
		normalized[i] = DetectionTarget{
			Name:         strings.TrimSpace(target.Name),
			URL:          strings.TrimSpace(target.URL),
			ExpectMarker: strings.TrimSpace(target.ExpectMarker),
		}
	}
	data, err := json.Marshal(normalized)
	if err != nil {
		return nil, fmt.Errorf("encode detection targets: %w", err)
	}
	return data, nil
}

func validateDetectionName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > MaxDetectionNameLen {
		return fmt.Errorf("detection plan name must be 1 to %d characters", MaxDetectionNameLen)
	}
	return nil
}

func validateDetectionScope(expression string) error {
	expression = strings.TrimSpace(expression)
	if expression == "" || len(expression) > MaxDetectionScopeLen {
		return fmt.Errorf("detection scope expression must be 1 to %d characters", MaxDetectionScopeLen)
	}
	if _, _, err := query.Build(expression, 2); err != nil {
		return fmt.Errorf("invalid detection scope expression: %w", err)
	}
	return nil
}

func normalizeDetectionInterval(sec int) int {
	if sec < MinDetectionIntervalSec {
		return MinDetectionIntervalSec
	}
	return sec
}

func (r *DetectionPlanRepository) Create(ctx context.Context, scope TenantScope, in CreateDetectionPlanInput) (*DetectionPlan, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if err := validateDetectionName(in.Name); err != nil {
		return nil, err
	}
	if err := validateDetectionScope(in.ScopeExpression); err != nil {
		return nil, err
	}
	targets, err := normalizeDetectionTargets(in.Targets)
	if err != nil {
		return nil, err
	}
	interval := normalizeDetectionInterval(in.IntervalSec)
	row := r.store.pool.QueryRow(ctx,
		`INSERT INTO detection_plans
		 (id, tenant_id, name, scope_expression, targets, interval_sec, enabled)
		 VALUES ($1,$2,$3,$4,$5,$6,$7)
		 RETURNING `+detectionPlanColumns,
		uuid.NewString(), scope.TenantID, strings.TrimSpace(in.Name),
		strings.TrimSpace(in.ScopeExpression), targets, interval, in.Enabled)
	plan, err := scanDetectionPlan(row)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrDetectionPlanNameTaken
		}
		return nil, fmt.Errorf("create detection plan: %w", err)
	}
	return plan, nil
}

func (r *DetectionPlanRepository) Get(ctx context.Context, scope TenantScope, id string) (*DetectionPlan, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	id, err := parseUUID("detection plan id", id)
	if err != nil {
		return nil, err
	}
	row := r.store.pool.QueryRow(ctx,
		`SELECT `+detectionPlanColumns+` FROM detection_plans WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, id)
	plan, err := scanDetectionPlan(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get detection plan: %w", err)
	}
	return plan, nil
}

func (r *DetectionPlanRepository) List(ctx context.Context, scope TenantScope) ([]DetectionPlan, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT `+detectionPlanColumns+` FROM detection_plans WHERE tenant_id=$1 ORDER BY name ASC, id ASC`,
		scope.TenantID)
	if err != nil {
		return nil, fmt.Errorf("list detection plans: %w", err)
	}
	defer rows.Close()
	var out []DetectionPlan
	for rows.Next() {
		plan, err := scanDetectionPlan(rows)
		if err != nil {
			return nil, fmt.Errorf("scan detection plan: %w", err)
		}
		out = append(out, *plan)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list detection plans: %w", err)
	}
	if out == nil {
		out = []DetectionPlan{}
	}
	return out, nil
}

func (r *DetectionPlanRepository) Update(ctx context.Context, scope TenantScope, id string, in UpdateDetectionPlanInput) (*DetectionPlan, error) {
	current, err := r.Get(ctx, scope, id)
	if err != nil {
		return nil, err
	}
	name := current.Name
	if in.Name != nil {
		if err := validateDetectionName(*in.Name); err != nil {
			return nil, err
		}
		name = strings.TrimSpace(*in.Name)
	}
	expression := current.ScopeExpression
	if in.ScopeExpression != nil {
		if err := validateDetectionScope(*in.ScopeExpression); err != nil {
			return nil, err
		}
		expression = strings.TrimSpace(*in.ScopeExpression)
	}
	targets := current.Targets
	targetsJSON, err := json.Marshal(targets)
	if err != nil {
		return nil, fmt.Errorf("encode detection targets: %w", err)
	}
	if in.Targets != nil {
		normalized, err := normalizeDetectionTargets(*in.Targets)
		if err != nil {
			return nil, err
		}
		targetsJSON = normalized
	}
	interval := current.IntervalSec
	if in.IntervalSec != nil {
		interval = normalizeDetectionInterval(*in.IntervalSec)
	}
	enabled := current.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	nextRun := current.NextRunAt
	if in.Enabled != nil && enabled && nextRun == nil {
		now := time.Now().UTC()
		nextRun = &now
	}
	row := r.store.pool.QueryRow(ctx,
		`UPDATE detection_plans
		 SET name=$3, scope_expression=$4, targets=$5, interval_sec=$6,
		     enabled=$7, next_run_at=$8, updated_at=now()
		 WHERE tenant_id=$1 AND id=$2
		 RETURNING `+detectionPlanColumns,
		scope.TenantID, current.ID, name, expression, targetsJSON, interval, enabled, nextRun)
	updated, err := scanDetectionPlan(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrDetectionPlanNameTaken
		}
		return nil, fmt.Errorf("update detection plan: %w", err)
	}
	return updated, nil
}

func (r *DetectionPlanRepository) Delete(ctx context.Context, scope TenantScope, id string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	id, err := parseUUID("detection plan id", id)
	if err != nil {
		return err
	}
	tag, err := r.store.pool.Exec(ctx,
		`DELETE FROM detection_plans WHERE tenant_id=$1 AND id=$2`, scope.TenantID, id)
	if err != nil {
		return fmt.Errorf("delete detection plan: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ListDue returns enabled plans whose next_run_at is at or before now. The
// optional limit bounds one scheduler pass; the single-flight lock is owned by
// the caller so DB rows need no lease.
func (r *DetectionPlanRepository) ListDue(ctx context.Context, scope TenantScope, now time.Time, limit int) ([]DetectionPlan, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT `+detectionPlanColumns+` FROM detection_plans
		 WHERE tenant_id=$1 AND enabled=true AND next_run_at <= $2
		 ORDER BY next_run_at ASC, id ASC LIMIT $3`,
		scope.TenantID, now.UTC(), limit)
	if err != nil {
		return nil, fmt.Errorf("list due detection plans: %w", err)
	}
	defer rows.Close()
	var out []DetectionPlan
	for rows.Next() {
		plan, err := scanDetectionPlan(rows)
		if err != nil {
			return nil, fmt.Errorf("scan due detection plan: %w", err)
		}
		out = append(out, *plan)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list due detection plans: %w", err)
	}
	return out, nil
}

// CreatePlanRun marks a plan as started. last_run_at advances and next_run_at
// is pushed forward before the engine work begins, so a slow run cannot cause
// overlapping scheduled executions in this process.
func (r *DetectionPlanRepository) CreatePlanRun(ctx context.Context, scope TenantScope, id string) (*DetectionPlan, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	plan, err := r.Get(ctx, scope, id)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	next := now.Add(time.Duration(plan.IntervalSec) * time.Second)
	row := r.store.pool.QueryRow(ctx,
		`UPDATE detection_plans SET last_run_at=$3, next_run_at=$4, updated_at=now()
		 WHERE tenant_id=$1 AND id=$2 AND enabled=true
		 RETURNING `+detectionPlanColumns,
		scope.TenantID, plan.ID, now, next)
	updated, err := scanDetectionPlan(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("start detection plan run: %w", err)
	}
	return updated, nil
}

func (r *DetectionPlanRepository) CreateResult(ctx context.Context, scope TenantScope, result DetectionResult) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if result.TenantID != "" && result.TenantID != scope.TenantID {
		return errors.New("detection result: tenant mismatch")
	}
	if _, err := parseUUID("detection plan id", result.PlanID); err != nil {
		return err
	}
	if _, err := parseUUID("detection node id", result.NodeID); err != nil {
		return err
	}
	switch result.Status {
	case "granted", "blocked", "unknown":
	default:
		return fmt.Errorf("invalid detection status %q", result.Status)
	}
	if result.DurationMS < 0 {
		return errors.New("detection duration must not be negative")
	}
	probedAt := result.ProbedAt.UTC()
	if probedAt.IsZero() {
		probedAt = time.Now().UTC()
	}
	var httpStatus any
	if result.HTTPStatus != nil && *result.HTTPStatus > 0 {
		httpStatus = *result.HTTPStatus
	}
	evidence := truncateDetectionEvidence(result.Evidence)
	_, err := r.store.pool.Exec(ctx,
		`INSERT INTO detection_results
		 (id, tenant_id, plan_id, node_id, target, status, evidence, http_status, duration_ms, probed_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		uuid.NewString(), scope.TenantID, result.PlanID, result.NodeID,
		result.Target, result.Status, evidence, httpStatus, result.DurationMS, probedAt)
	if err != nil {
		return fmt.Errorf("create detection result: %w", err)
	}
	return nil
}

func (r *DetectionPlanRepository) ListResults(ctx context.Context, scope TenantScope, planID string, limit int) ([]DetectionResult, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	planID, err := parseUUID("detection plan id", planID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT dr.id::text, dr.tenant_id::text, dr.plan_id::text, dr.node_id::text,
		        COALESCE(n.display_name,''), COALESCE(n.server,''), dr.target, dr.status,
		        dr.evidence, dr.http_status, dr.duration_ms, dr.probed_at
		 FROM detection_results dr
		 LEFT JOIN nodes n ON n.tenant_id=dr.tenant_id AND n.id=dr.node_id
		 WHERE dr.tenant_id=$1 AND dr.plan_id=$2 AND dr.probed_at > now() - interval '14 days'
		 ORDER BY dr.probed_at DESC, dr.id DESC LIMIT $3`,
		scope.TenantID, planID, limit)
	if err != nil {
		return nil, fmt.Errorf("list detection results: %w", err)
	}
	defer rows.Close()
	var out []DetectionResult
	for rows.Next() {
		var item DetectionResult
		var status pgtype.Int4
		if err := rows.Scan(&item.ID, &item.TenantID, &item.PlanID, &item.NodeID,
			&item.NodeName, &item.NodeServer, &item.Target, &item.Status, &item.Evidence, &status,
			&item.DurationMS, &item.ProbedAt); err != nil {
			return nil, fmt.Errorf("scan detection result: %w", err)
		}
		if status.Valid {
			v := int(status.Int32)
			item.HTTPStatus = &v
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list detection results: %w", err)
	}
	if out == nil {
		out = []DetectionResult{}
	}
	return out, nil
}

// ListNodeResults returns the latest observation per (plan, target) for nodeID within the 14-day retention window.
func (r *DetectionPlanRepository) ListNodeResults(ctx context.Context, scope TenantScope, nodeID string) ([]NodeDetectionResult, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	nodeID, err := parseUUID("detection node id", nodeID)
	if err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`WITH latest AS (
		    SELECT DISTINCT ON (dr.plan_id, dr.target)
		           dr.id::text AS id, dr.tenant_id::text AS tenant_id, dr.plan_id::text AS plan_id,
		           dr.node_id::text AS node_id, dr.target, dr.status, dr.evidence,
		           dr.http_status, dr.duration_ms, dr.probed_at,
		           COALESCE(dp.name, '') AS plan_name, COALESCE(dp.targets, '[]'::jsonb) AS plan_targets
		    FROM detection_results dr
		    LEFT JOIN detection_plans dp ON dp.tenant_id = dr.tenant_id AND dp.id = dr.plan_id
		    WHERE dr.tenant_id=$1 AND dr.node_id=$2 AND dr.probed_at > now() - interval '14 days'
		    ORDER BY dr.plan_id, dr.target, dr.probed_at DESC, dr.id DESC
		)
		SELECT id, tenant_id, plan_id, node_id, target, status, evidence,
		       http_status, duration_ms, probed_at, plan_name, plan_targets
		FROM latest
		ORDER BY probed_at DESC, id DESC`,
		scope.TenantID, nodeID)
	if err != nil {
		return nil, fmt.Errorf("list node detection results: %w", err)
	}
	defer rows.Close()
	out := []NodeDetectionResult{}
	for rows.Next() {
		var item NodeDetectionResult
		var status pgtype.Int4
		var rawTargets []byte
		if err := rows.Scan(
			&item.ID, &item.TenantID, &item.PlanID, &item.NodeID,
			&item.Target, &item.Status, &item.Evidence, &status,
			&item.DurationMS, &item.ProbedAt, &item.PlanName, &rawTargets,
		); err != nil {
			return nil, fmt.Errorf("scan node detection result: %w", err)
		}
		if status.Valid {
			v := int(status.Int32)
			item.HTTPStatus = &v
		}
		var targets []DetectionTarget
		if json.Unmarshal(rawTargets, &targets) == nil {
			for _, t := range targets {
				if t.Name == item.Target {
					item.TargetURL = t.URL
					break
				}
			}
		}
		item.ProbedAt = item.ProbedAt.UTC()
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list node detection results: %w", err)
	}
	return out, nil
}

// ListPlansForNode returns all tenant detection plans along with whether nodeID currently matches each plan's scope.
func (r *DetectionPlanRepository) ListPlansForNode(ctx context.Context, scope TenantScope, nodeID string) ([]NodeDetectionPlanStatus, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	nodeID, err := parseUUID("detection node id", nodeID)
	if err != nil {
		return nil, err
	}
	plans, err := r.List(ctx, scope)
	if err != nil {
		return nil, err
	}
	out := make([]NodeDetectionPlanStatus, 0, len(plans))
	for _, plan := range plans {
		matches := false
		if where, qArgs, buildErr := query.Build(plan.ScopeExpression, 3); buildErr == nil {
			args := make([]any, 0, len(qArgs)+2)
			args = append(args, scope.TenantID, nodeID)
			args = append(args, qArgs...)
			if scanErr := r.store.pool.QueryRow(ctx,
				`SELECT EXISTS (
					SELECT 1 FROM nodes n
					WHERE n.tenant_id=$1 AND n.id=$2 AND n.enabled=true AND ('flag:blocked' != ALL(n.tag_keys)) AND (`+where+`)
				)`, args...).Scan(&matches); scanErr != nil {
				return nil, fmt.Errorf("match node detection plan: %w", scanErr)
			}
		}
		out = append(out, NodeDetectionPlanStatus{
			Plan:        plan,
			MatchesNode: matches,
		})
	}
	return out, nil
}

// ResolveNodes compiles a plan's scope expression against tenant-owned nodes.
// It is the only join between detection plans and nodes; a node from another
// tenant can never satisfy the predicate.
func (r *DetectionPlanRepository) ResolveNodes(ctx context.Context, scope TenantScope, expression string) ([]string, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	where, args, err := query.Build(expression, 2)
	if err != nil {
		return nil, fmt.Errorf("invalid detection scope expression: %w", err)
	}
	args = append([]any{scope.TenantID}, args...)
	rows, err := r.store.pool.Query(ctx,
		`SELECT n.id::text FROM nodes n
		 WHERE n.tenant_id=$1 AND n.enabled=true AND ('flag:blocked' != ALL(n.tag_keys)) AND (`+where+`)
		 ORDER BY n.id ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("resolve detection scope: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan detection scope node: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("resolve detection scope: %w", err)
	}
	return out, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

var ErrDetectionPlanNameTaken = errors.New("detection plan name already exists in tenant")

type detectionPlanScanner interface {
	Scan(dest ...any) error
}

func scanDetectionPlan(row detectionPlanScanner) (*DetectionPlan, error) {
	var out DetectionPlan
	var targets []byte
	var lastRun, nextRun pgtype.Timestamptz
	if err := row.Scan(&out.ID, &out.TenantID, &out.Name, &out.ScopeExpression, &targets,
		&out.IntervalSec, &out.Enabled, &lastRun, &nextRun, &out.CreatedAt, &out.UpdatedAt); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(targets, &out.Targets); err != nil {
		return nil, fmt.Errorf("decode detection targets: %w", err)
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

func truncateDetectionEvidence(s string) string {
	s = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(s))
	if len(s) > 1024 {
		return s[:1024]
	}
	return s
}
