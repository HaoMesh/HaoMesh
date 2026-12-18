package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"haomesh/internal/model"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Inspection is one tenant-owned, multi-check snapshot of a node. There is at
// most one row per (tenant, node): later runs update it in place, so ID stays
// stable for the node. Results is the structured report keyed by check id;
// checks is the requested id list in request order. Results and CompletedAt
// keep the last successful run's report even when the latest run failed. Raw
// IP/UA values are not persisted here.
type Inspection = model.Inspection

var (
	// ErrInspectionInProgress reports that a node already has a pending or
	// running inspection younger than the stale threshold.
	ErrInspectionInProgress = errors.New("inspection already in progress")
	// ErrInspectionSuperseded reports that a completion attempt no longer owns
	// the row: a newer run took over or the row was deleted.
	ErrInspectionSuperseded = errors.New("inspection run superseded")
	// ErrInspectionNodeStamp reports that Complete rolled back because the
	// node's last_checked_at update failed. The inspection row is unchanged and
	// the same run can be retried.
	ErrInspectionNodeStamp = errors.New("inspection node stamp failed")
)

// InspectionInProgressError carries the id and status of the active run so a
// client can poll it instead of starting a second run.
type InspectionInProgressError struct {
	InspectionID string
	Status       string
}

func (e *InspectionInProgressError) Error() string {
	return fmt.Sprintf("inspection %s is already %s", e.InspectionID, e.Status)
}

func (e *InspectionInProgressError) Unwrap() error { return ErrInspectionInProgress }

// DefaultInspectionStaleAfter is the defensive fallback for a non-positive
// stale threshold. The API passes the configured INSPECTION_STALE_SEC value.
const DefaultInspectionStaleAfter = model.DefaultInspectionStaleAfter

// InspectionRepository owns all node_inspections SQL. Every method requires a
// validated TenantScope and every query carries tenant_id in its predicate.
// Pool exposes the underlying pool for inspection integration-test fixtures.
// Production code must use the repository methods instead.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

type InspectionRepository struct {
	store *Store
}

func NewInspectionRepository(s *Store) *InspectionRepository {
	return &InspectionRepository{store: s}
}

const inspectionColumns = `id::text, tenant_id::text, node_id::text, run_id::text, checks, results, status, created_at, completed_at`
const inspectionRunColumns = `inspection_id::text, tenant_id::text, node_id::text, run_id::text, checks, results, status, created_at, completed_at`

const (
	InspectionStatusPending   = model.InspectionStatusPending
	InspectionStatusRunning   = model.InspectionStatusRunning
	InspectionStatusCompleted = model.InspectionStatusCompleted
	InspectionStatusFailed    = model.InspectionStatusFailed
	MaxInspectionChecks       = model.MaxInspectionChecks
)

// Create starts a new inspection run for a node. It is an upsert on the
// singleton (tenant_id, node_id) row: the row id is preserved, checks and
// run_id are replaced, and results/completed_at keep the previous report so
// the UI can still show it while the new run is active. A pending or running
// row younger than staleAfter blocks the new run; an older one is taken over
// because its executor is assumed dead.
func (r *InspectionRepository) Create(ctx context.Context, scope TenantScope, nodeID string, checks []string, staleAfter time.Duration) (*Inspection, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	nodeID, err := parseUUID("inspection node id", nodeID)
	if err != nil {
		return nil, err
	}
	if len(checks) == 0 || len(checks) > MaxInspectionChecks {
		return nil, fmt.Errorf("inspection requires 1 to %d checks", MaxInspectionChecks)
	}
	if staleAfter <= 0 {
		staleAfter = DefaultInspectionStaleAfter
	}
	checkData, err := marshalInspectionChecks(checks)
	if err != nil {
		return nil, err
	}
	runID := uuid.NewString()
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("create inspection: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	row := tx.QueryRow(ctx,
		`INSERT INTO node_inspections (id, tenant_id, node_id, checks, status, run_id)
		 VALUES ($1,$2,$3,$4,'pending',$5)
		 ON CONFLICT (tenant_id, node_id) DO UPDATE
		 SET checks = EXCLUDED.checks,
		     status = EXCLUDED.status,
		     run_id = EXCLUDED.run_id,
		     created_at = now()
		 WHERE node_inspections.status NOT IN ('pending','running')
		    OR node_inspections.created_at < now() - make_interval(secs => $6)
		 RETURNING `+inspectionColumns,
		uuid.NewString(), scope.TenantID, nodeID, checkData, runID, staleAfter.Seconds())
	inspection, err := scanInspection(row)
	if errors.Is(err, pgx.ErrNoRows) {
		_ = tx.Rollback(ctx)
		// The conflict target row exists but is an active run. Read its id and
		// status so the caller can point the client at the running inspection.
		var currentID, currentStatus string
		err := r.store.pool.QueryRow(ctx,
			`SELECT id::text, status FROM node_inspections WHERE tenant_id=$1 AND node_id=$2`,
			scope.TenantID, nodeID).Scan(&currentID, &currentStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("create inspection: read active run: %w", err)
		}
		return nil, &InspectionInProgressError{InspectionID: currentID, Status: currentStatus}
	}
	if err != nil {
		return nil, fmt.Errorf("create inspection: %w", err)
	}
	// Mark any superseded stale active runs as failed before recording the new
	// pending run so history never retains stale running indicators.
	if _, err := tx.Exec(ctx,
		`UPDATE node_inspection_runs
		 SET status = 'failed'
		 WHERE tenant_id=$1 AND node_id=$2 AND run_id <> $3 AND status IN ('pending','running')`,
		scope.TenantID, nodeID, inspection.RunID); err != nil {
		return nil, fmt.Errorf("create inspection: close stale runs: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO node_inspection_runs
		 (run_id, inspection_id, tenant_id, node_id, checks, status, created_at)
		 VALUES ($1,$2,$3,$4,$5,'pending',$6)`,
		inspection.RunID, inspection.ID, scope.TenantID, nodeID, checkData, inspection.CreatedAt); err != nil {
		return nil, fmt.Errorf("create inspection: record run history: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("create inspection: %w", err)
	}
	return inspection, nil
}

func (r *InspectionRepository) Get(ctx context.Context, scope TenantScope, id string) (*Inspection, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	id, err := parseUUID("inspection id", id)
	if err != nil {
		return nil, err
	}
	row := r.store.pool.QueryRow(ctx,
		`SELECT `+inspectionColumns+` FROM node_inspections
		 WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, id)
	inspection, err := scanInspection(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get inspection: %w", err)
	}
	return inspection, nil
}

// List returns inspections for one node. The singleton model means at most one
// row, but the list shape and limit are kept for API compatibility. Rows are
// retained for the life of the node (D-047), not a 14-day window.
func (r *InspectionRepository) List(ctx context.Context, scope TenantScope, nodeID string, limit int) ([]Inspection, error) {
	return r.listByNode(ctx, scope, nodeID, limit,
		`SELECT `+inspectionColumns+` FROM node_inspections
		 WHERE tenant_id=$1 AND node_id=$2
		 ORDER BY created_at DESC, id DESC LIMIT $3`)
}

// ListRuns returns historical inspection runs for one node newest first.
func (r *InspectionRepository) ListRuns(ctx context.Context, scope TenantScope, nodeID string, limit int) ([]Inspection, error) {
	return r.listByNode(ctx, scope, nodeID, limit,
		`SELECT `+inspectionRunColumns+` FROM node_inspection_runs
		 WHERE tenant_id=$1 AND node_id=$2
		 ORDER BY created_at DESC, run_id DESC LIMIT $3`)
}

func (r *InspectionRepository) listByNode(ctx context.Context, scope TenantScope, nodeID string, limit int, query string) ([]Inspection, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	nodeID, err := parseUUID("inspection node id", nodeID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	rows, err := r.store.pool.Query(ctx, query, scope.TenantID, nodeID, limit)
	if err != nil {
		return nil, fmt.Errorf("list inspections: %w", err)
	}
	defer rows.Close()
	out := []Inspection{}
	for rows.Next() {
		inspection, err := scanInspection(rows)
		if err != nil {
			return nil, fmt.Errorf("scan inspection: %w", err)
		}
		out = append(out, *inspection)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list inspections: %w", err)
	}
	return out, nil
}

// MarkRunning claims a pending run for execution. It returns false when the
// run is no longer pending: another run took over (run_id changed) or the row
// was deleted. Callers should treat false as informational, not an error.
func (r *InspectionRepository) MarkRunning(ctx context.Context, scope TenantScope, id, runID string) (bool, error) {
	if err := scope.Validate(); err != nil {
		return false, err
	}
	id, err := parseUUID("inspection id", id)
	if err != nil {
		return false, err
	}
	runID, err = parseUUID("inspection run id", runID)
	if err != nil {
		return false, err
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("mark inspection running: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx,
		`UPDATE node_inspections SET status='running'
		 WHERE tenant_id=$1 AND id=$2 AND run_id=$3 AND status='pending'`,
		scope.TenantID, id, runID)
	if err != nil {
		return false, fmt.Errorf("mark inspection running: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return false, nil
	}
	if _, err := tx.Exec(ctx,
		`UPDATE node_inspection_runs SET status='running'
		 WHERE tenant_id=$1 AND run_id=$2 AND status='pending'`,
		scope.TenantID, runID); err != nil {
		return false, fmt.Errorf("mark inspection run running: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("mark inspection running: %w", err)
	}
	return true, nil
}

// Complete stores the final status for a run. A successful run replaces the
// whole report and stamps completed_at; a failed run only changes status and
// deliberately leaves results/completed_at untouched so the previous report
// survives. The run_id and status predicates fence out superseded runs; a
// mismatch is reported as ErrInspectionSuperseded, while a row missing from
// the tenant is still ErrNotFound.
//
// The status update and the node's last_checked_at stamp share one transaction:
// a failed stamp rolls the inspection row back, so the executor can retry
// instead of finding its run superseded with a lost node timestamp.
func (r *InspectionRepository) Complete(ctx context.Context, scope TenantScope, id, runID, status string, results map[string]json.RawMessage) (*Inspection, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	id, err := parseUUID("inspection id", id)
	if err != nil {
		return nil, err
	}
	runID, err = parseUUID("inspection run id", runID)
	if err != nil {
		return nil, err
	}
	// The maintained unlock sort columns only move on a completed run whose
	// fresh report contains a parseable ai_unlock granted count. A failed run
	// or a completed report without ai_unlock keeps the previous values, which
	// matches D-047's retained-report semantics.
	unlockGranted, unlockRank, hasUnlockMetric := 0, 0, false
	var unlockTotal *int
	var fraudScore *int
	var ipType string
	var aiTags []model.TagKey
	var testedSlugs []string
	hasAIUnlock := false
	riskBlocked := false
	if status == InspectionStatusCompleted {
		unlockGranted, unlockTotal, unlockRank, hasUnlockMetric = inspectionUnlockMetric(results)
		fraudScore, ipType, aiTags, testedSlugs, hasAIUnlock, riskBlocked = inspectionProfile(results)
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("complete inspection: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		row         pgx.Row
		resultsData []byte
	)
	switch status {
	case InspectionStatusCompleted:
		data, err := marshalInspectionResults(results)
		if err != nil {
			return nil, err
		}
		resultsData = data
		row = tx.QueryRow(ctx,
			`UPDATE node_inspections
			 SET status='completed', results=$4, completed_at=now()
			 WHERE tenant_id=$1 AND id=$2 AND run_id=$3
			   AND status IN ('pending','running')
			 RETURNING `+inspectionColumns,
			scope.TenantID, id, runID, data)
	case InspectionStatusFailed:
		row = tx.QueryRow(ctx,
			`UPDATE node_inspections
			 SET status='failed'
			 WHERE tenant_id=$1 AND id=$2 AND run_id=$3
			   AND status IN ('pending','running')
			 RETURNING `+inspectionColumns,
			scope.TenantID, id, runID)
	default:
		return nil, fmt.Errorf("invalid inspection status %q", status)
	}
	inspection, err := scanInspection(row)
	if errors.Is(err, pgx.ErrNoRows) {
		var exists bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM node_inspections WHERE tenant_id=$1 AND id=$2)`,
			scope.TenantID, id).Scan(&exists); err != nil {
			return nil, fmt.Errorf("complete inspection: %w", err)
		}
		if !exists {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("%w: run %s no longer owns inspection %s", ErrInspectionSuperseded, runID, id)
	}
	if err != nil {
		return nil, fmt.Errorf("complete inspection: %w", err)
	}
	switch status {
	case InspectionStatusCompleted:
		if _, err := tx.Exec(ctx,
			`UPDATE node_inspection_runs
			 SET status='completed', results=$3, completed_at=$4
			 WHERE tenant_id=$1 AND run_id=$2`,
			scope.TenantID, runID, resultsData, inspection.CompletedAt); err != nil {
			return nil, fmt.Errorf("complete inspection run history: %w", err)
		}
	case InspectionStatusFailed:
		if _, err := tx.Exec(ctx,
			`UPDATE node_inspection_runs
			 SET status='failed'
			 WHERE tenant_id=$1 AND run_id=$2`,
			scope.TenantID, runID); err != nil {
			return nil, fmt.Errorf("complete inspection run history: %w", err)
		}
	}
	// The list's last_checked_at is max(probe time, inspection created_at).
	// A completed or failed run both mean this inspection checked the node;
	// the superseded path above returns before this point. A completed report
	// also feeds the displayed metric columns (latency, country, exit IP) so
	// the list reflects the latest measurement even before any probe runs.
	// Score/tier stay probe-owned; unlock metrics keep D-047 semantics.
	if _, err := tx.Exec(ctx,
		`UPDATE nodes SET
		   last_checked_at = GREATEST(COALESCE(last_checked_at, $3), $3),
		   metric_unlock_granted = CASE
		     WHEN $4::boolean THEN $5::int ELSE metric_unlock_granted END,
		   metric_unlock_rank = CASE
		     WHEN $4::boolean THEN $6::smallint ELSE metric_unlock_rank END,
		   metric_unlock_total = CASE
		     WHEN $4::boolean THEN $7::int ELSE metric_unlock_total END,
		   metric_latency_ms = CASE
		     WHEN $8::jsonb IS NULL THEN metric_latency_ms
		     ELSE COALESCE(
		       (NULLIF($8::jsonb->'connectivity'->'data'->>'avgLatencyMs', ''))::int,
		       metric_latency_ms
		     )
		   END,
		   metric_country = CASE
		     WHEN $8::jsonb IS NULL THEN metric_country
		     ELSE COALESCE(NULLIF(UPPER(TRIM(COALESCE(
		       NULLIF($8::jsonb->'multi_geo'->'data'->'countries'->>'ipinfo.io', ''),
		       (SELECT value FROM jsonb_each_text($8::jsonb->'multi_geo'->'data'->'countries')
		         WHERE TRIM(value) <> '' LIMIT 1),
		       $8::jsonb->'geolocation'->'data'->>'country'
		     ))), ''), metric_country)
		   END,
		   metric_exit_ip = CASE
		     WHEN $8::jsonb IS NULL THEN metric_exit_ip
		     ELSE COALESCE(NULLIF(TRIM(COALESCE(
		       NULLIF($8::jsonb->'ip_properties'->'data'->>'ip', ''),
		       NULLIF($8::jsonb->'local_network'->'data'->>'visibleIp', ''),
		       NULLIF($8::jsonb->'cloudflare'->'data'->'detail'->>'ip', '')
		     )), ''), metric_exit_ip)
		   END,
		   metric_fraud_score = COALESCE($9::smallint, metric_fraud_score),
		   updated_at = now()
		 WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, inspection.NodeID, inspection.CreatedAt,
		hasUnlockMetric, unlockGranted, unlockRank, unlockTotal, resultsData, nullableIntPtr(fraudScore)); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInspectionNodeStamp, err)
	}
	if status == InspectionStatusCompleted {
		if err := applyInspectionTagsTx(ctx, tx, scope.TenantID, inspection.NodeID, ipType, aiTags, testedSlugs, hasAIUnlock, riskBlocked); err != nil {
			return nil, fmt.Errorf("apply inspection tags: %w", err)
		}
		if err := applyInspectionValidityTx(ctx, tx, scope.TenantID, inspection.NodeID, results); err != nil {
			return nil, fmt.Errorf("apply inspection validity: %w", err)
		}
		if err := applyRelayLandingTagsTx(ctx, tx, scope.TenantID, inspection.NodeID, results); err != nil {
			return nil, fmt.Errorf("apply relay landing tags: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("complete inspection: %w", err)
	}
	return inspection, nil
}

// ExistsNode verifies a node belongs to the tenant before an inspection is
// accepted. Cross-tenant ids are indistinguishable from missing ones.
func (r *InspectionRepository) ExistsNode(ctx context.Context, scope TenantScope, nodeID string) (bool, error) {
	if err := scope.Validate(); err != nil {
		return false, err
	}
	nodeID, err := parseUUID("inspection node id", nodeID)
	if err != nil {
		return false, err
	}
	var exists bool
	err = r.store.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM nodes WHERE tenant_id=$1 AND id=$2)`,
		scope.TenantID, nodeID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check inspection node: %w", err)
	}
	return exists, nil
}

type inspectionScanner interface {
	Scan(dest ...any) error
}

// inspectionUnlockMetric derives the maintained unlock values from the
// ai_unlock report. granted must be a non-negative integer (JSON number or
// numeric string); total is stored only when it is a non-negative integer and
// otherwise counts as unknown, matching migration 000031's rank rule. ok=false
// means the report cannot contribute a rank, so the stored metric columns keep
// their previous values.
func inspectionUnlockMetric(results map[string]json.RawMessage) (granted int, total *int, rank int, ok bool) {
	raw, exists := results["ai_unlock"]
	if !exists {
		return 0, nil, 0, false
	}
	var payload struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return 0, nil, 0, false
	}
	granted, ok = inspectionMetricInt(payload.Data["granted"])
	if !ok || granted < 0 {
		return 0, nil, 0, false
	}
	if parsed, totalOK := inspectionMetricInt(payload.Data["total"]); totalOK && parsed >= 0 {
		total = &parsed
	}
	switch {
	case total != nil && granted >= *total:
		rank = 0
	case granted > 0:
		rank = 1
	default:
		rank = 2
	}
	return granted, total, rank, true
}

// inspectionProfile extracts the fields that drive attribute-based tags and
// the fraud-score projection:
//
//   - fraud score from ip_properties.data (common provider key names; 0..100);
//   - IP type from ip_properties.data.type or the booleans providers use;
//   - one cap:<provider> tag for every AI/streaming check that came back ok.
//
// Missing fields return zero values so the caller keeps the previous metric
// and leaves unrelated tags alone.
func inspectionProfile(results map[string]json.RawMessage) (*int, string, []model.TagKey, []string, bool, bool) {
	var fraudScore *int
	var ipType string
	if raw, ok := results["ip_properties"]; ok {
		var payload struct {
			Data map[string]json.RawMessage `json:"data"`
		}
		if json.Unmarshal(raw, &payload) == nil {
			for _, key := range []string{"fraudScore", "fraud_score", "riskScore", "risk_score", "scamalyticsScore", "scamalytics_score"} {
				v, exists := payload.Data[key]
				if !exists {
					continue
				}
				if n, ok := inspectionMetricInt(v); ok {
					fraudScore = clampFraudScore(n)
					break
				}
				var f float64
				if json.Unmarshal(v, &f) == nil {
					fraudScore = clampFraudScore(int(math.Round(f)))
					break
				}
			}
			ipType = strings.ToLower(strings.TrimSpace(inspectionRawString(payload.Data["type"])))
			if ipType == "" {
				switch {
				case inspectionRawBool(payload.Data["is_residential"]) || inspectionRawBool(payload.Data["residential"]):
					ipType = "residential"
				case inspectionRawBool(payload.Data["is_datacenter"]) || inspectionRawBool(payload.Data["datacenter"]) || inspectionRawBool(payload.Data["hosting"]):
					ipType = "datacenter"
				case inspectionRawBool(payload.Data["is_mobile"]) || inspectionRawBool(payload.Data["mobile"]):
					ipType = "mobile"
				}
			}
		}
	}

	var aiTags []model.TagKey
	var testedSlugs []string
	hasAIUnlock := false
	riskBlocked := false
	if raw, ok := results["ai_unlock"]; ok {
		var payload struct {
			Data struct {
				PerProvider map[string]struct {
					Status  string `json:"status"`
					TagSlug string `json:"tagSlug"`
				} `json:"perProvider"`
			} `json:"data"`
		}
		if json.Unmarshal(raw, &payload) == nil && len(payload.Data.PerProvider) > 0 {
			hasAIUnlock = true
			seenSlug := make(map[string]struct{})
			seenTag := make(map[string]struct{})
			for name, provider := range payload.Data.PerProvider {
				slug := ""
				if tagSlug := strings.TrimSpace(provider.TagSlug); tagSlug != "" {
					slug = aiProviderTagValue(tagSlug)
				}
				if slug == "" {
					slug = aiProviderTagValue(name)
				}
				if slug == "" {
					continue
				}
				if _, ok := seenSlug[slug]; !ok {
					seenSlug[slug] = struct{}{}
					testedSlugs = append(testedSlugs, slug)
				}
				if strings.EqualFold(strings.TrimSpace(provider.Status), "blocked") {
					riskBlocked = true
				}
				if provider.Status != "ok" {
					continue
				}
				if _, ok := seenTag[slug]; ok {
					continue
				}
				seenTag[slug] = struct{}{}
				aiTags = append(aiTags, model.TagKey{Namespace: "cap", Value: slug})
			}
		}
	}
	return fraudScore, ipType, aiTags, testedSlugs, hasAIUnlock, riskBlocked
}

// applyInspectionTagsTx replaces the auto cap tags produced by unlocks and, on
// the first observation, records the IP type from the profile. Probe-owned
// iptype tags win; rule and manual cap tags are never touched.
func applyInspectionTagsTx(ctx context.Context, tx pgx.Tx, tenantID, nodeID, ipType string, aiTags []model.TagKey, testedSlugs []string, hasAIUnlock, riskBlocked bool) error {
	if !hasAIUnlock && ipType == "" {
		return nil
	}
	if hasAIUnlock {
		if riskBlocked {
			ids, err := ensureTagsTx(ctx, tx, tenantID, []model.TagKey{{Namespace: "flag", Value: "risk_blocked"}}, false)
			if err == nil {
				if tagID, ok := ids["flag:risk_blocked"]; ok {
					_, _ = tx.Exec(ctx,
						`INSERT INTO node_tags (tenant_id, node_id, tag_id, origin)
						 VALUES ($1,$2,$3,'auto')
						 ON CONFLICT (tenant_id, node_id, tag_id) DO NOTHING`,
						tenantID, nodeID, tagID)
				}
			}
		} else {
			_, _ = tx.Exec(ctx,
				`DELETE FROM node_tags nt
				 USING tags t
				 WHERE nt.tenant_id=$1 AND t.tenant_id=$1 AND nt.tag_id=t.id
				   AND nt.node_id=$2 AND nt.origin='auto' AND t.namespace='flag' AND t.value='risk_blocked'`,
				tenantID, nodeID)
		}
	}
	if hasAIUnlock && len(testedSlugs) > 0 {
		if _, err := tx.Exec(ctx,
			`DELETE FROM node_tags nt
			 USING tags t
			 WHERE nt.tenant_id=$1 AND t.tenant_id=$1 AND nt.tag_id=t.id
			   AND nt.node_id=$2 AND nt.origin='auto' AND t.namespace='cap'
			   AND t.value = ANY($3::text[])`,
			tenantID, nodeID, testedSlugs); err != nil {
			return fmt.Errorf("clear auto cap tags: %w", err)
		}
		if len(aiTags) > 0 {
			ids, err := ensureTagsTx(ctx, tx, tenantID, aiTags, false)
			if err != nil {
				return err
			}
			for _, tag := range aiTags {
				tagID, ok := ids[tag.String()]
				if !ok {
					continue
				}
				if _, err := tx.Exec(ctx,
					`INSERT INTO node_tags (tenant_id, node_id, tag_id, origin)
					 VALUES ($1,$2,$3,'auto')
					 ON CONFLICT (tenant_id, node_id, tag_id) DO NOTHING`,
					tenantID, nodeID, tagID); err != nil {
					return fmt.Errorf("insert auto cap tag: %w", err)
				}
			}
		}
		rows, err := tx.Query(ctx,
			`SELECT t.value FROM node_tags nt
			   JOIN tags t ON t.tenant_id=nt.tenant_id AND t.id=nt.tag_id
			 WHERE nt.tenant_id=$1 AND nt.node_id=$2 AND t.namespace='cap'
			   AND t.value NOT IN ('ai','streaming')`,
			tenantID, nodeID)
		if err != nil {
			return fmt.Errorf("list cap tags: %w", err)
		}
		hitAI, hitStreaming := false, false
		for rows.Next() {
			var value string
			if err := rows.Scan(&value); err != nil {
				rows.Close()
				return fmt.Errorf("scan cap tag: %w", err)
			}
			switch value {
			case "openai", "chatgpt", "claude", "gemini", "grok", "perplexity", "mistral", "poe", "copilot", "muse":
				hitAI = true
			case "netflix", "youtube", "disney", "spotify", "tiktok", "hbo", "twitch":
				hitStreaming = true
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return fmt.Errorf("iterate cap tags: %w", err)
		}
		rows.Close()
		if hitAI {
			ids, err := ensureTagsTx(ctx, tx, tenantID, []model.TagKey{{Namespace: "cap", Value: "ai"}}, false)
			if err != nil {
				return err
			}
			if tagID, ok := ids["cap:ai"]; ok {
				if _, err := tx.Exec(ctx,
					`INSERT INTO node_tags (tenant_id, node_id, tag_id, origin)
					 VALUES ($1,$2,$3,'auto')
					 ON CONFLICT (tenant_id, node_id, tag_id) DO NOTHING`,
					tenantID, nodeID, tagID); err != nil {
					return fmt.Errorf("insert cap:ai aggregate: %w", err)
				}
			}
		} else {
			if _, err := tx.Exec(ctx,
				`DELETE FROM node_tags nt
				 USING tags t
				 WHERE nt.tenant_id=$1 AND t.tenant_id=$1 AND nt.tag_id=t.id
				   AND nt.node_id=$2 AND nt.origin='auto' AND t.namespace='cap' AND t.value='ai'`,
				tenantID, nodeID); err != nil {
				return fmt.Errorf("clear cap:ai aggregate: %w", err)
			}
		}
		if hitStreaming {
			ids, err := ensureTagsTx(ctx, tx, tenantID, []model.TagKey{{Namespace: "cap", Value: "streaming"}}, false)
			if err != nil {
				return err
			}
			if tagID, ok := ids["cap:streaming"]; ok {
				if _, err := tx.Exec(ctx,
					`INSERT INTO node_tags (tenant_id, node_id, tag_id, origin)
					 VALUES ($1,$2,$3,'auto')
					 ON CONFLICT (tenant_id, node_id, tag_id) DO NOTHING`,
					tenantID, nodeID, tagID); err != nil {
					return fmt.Errorf("insert cap:streaming aggregate: %w", err)
				}
			}
		} else {
			if _, err := tx.Exec(ctx,
				`DELETE FROM node_tags nt
				 USING tags t
				 WHERE nt.tenant_id=$1 AND t.tenant_id=$1 AND nt.tag_id=t.id
				   AND nt.node_id=$2 AND nt.origin='auto' AND t.namespace='cap' AND t.value='streaming'`,
				tenantID, nodeID); err != nil {
				return fmt.Errorf("clear cap:streaming aggregate: %w", err)
			}
		}
	}
	if ipType != "" {
		var hasIptype bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS(
			   SELECT 1 FROM node_tags nt JOIN tags t
			     ON t.tenant_id=nt.tenant_id AND t.id=nt.tag_id
			   WHERE nt.tenant_id=$1 AND nt.node_id=$2
			     AND t.namespace='iptype' AND nt.origin='system')`,
			tenantID, nodeID).Scan(&hasIptype); err != nil {
			return fmt.Errorf("check iptype tag: %w", err)
		}
		if !hasIptype {
			ids, err := ensureTagsTx(ctx, tx, tenantID, []model.TagKey{{Namespace: "iptype", Value: ipType}}, true)
			if err != nil {
				return err
			}
			if tagID, ok := ids["iptype:"+ipType]; ok {
				if _, err := tx.Exec(ctx,
					`INSERT INTO node_tags (tenant_id, node_id, tag_id, origin)
					 VALUES ($1,$2,$3,'system')
					 ON CONFLICT (tenant_id, node_id, tag_id) DO NOTHING`,
					tenantID, nodeID, tagID); err != nil {
					return fmt.Errorf("insert iptype tag: %w", err)
				}
			}
		}
	}
	return recalcTagKeysTx(ctx, tx, tenantID, []string{nodeID})
}

func clampFraudScore(n int) *int {
	if n < 0 {
		n = 0
	}
	if n > 100 {
		n = 100
	}
	return &n
}

func inspectionRawString(raw json.RawMessage) string {
	var text string
	if len(raw) == 0 || json.Unmarshal(raw, &text) != nil {
		return ""
	}
	return text
}

func inspectionRawBool(raw json.RawMessage) bool {
	var value bool
	if len(raw) == 0 || json.Unmarshal(raw, &value) != nil {
		return false
	}
	return value
}

func aiProviderTagValue(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "openai":
		return "openai"
	case "chatgpt":
		return "chatgpt"
	case "claude":
		return "claude"
	case "gemini":
		return "gemini"
	case "grok":
		return "grok"
	case "perplexity":
		return "perplexity"
	case "mistral":
		return "mistral"
	case "poe":
		return "poe"
	case "copilot":
		return "copilot"
	case "muse.ai", "muse":
		return "muse"
	case "netflix":
		return "netflix"
	case "youtube premium", "youtube":
		return "youtube"
	case "disney+", "disney":
		return "disney"
	case "spotify":
		return "spotify"
	case "tiktok":
		return "tiktok"
	}
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			continue
		}
		if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" && strings.TrimSpace(name) != "" {
		h := uint32(2166136261)
		for _, c := range []byte(strings.TrimSpace(name)) {
			h ^= uint32(c)
			h *= 16777619
		}
		slug = fmt.Sprintf("custom-%08x", h)
	}
	return slug
}

func nullableIntPtr(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

// inspectionMetricInt accepts the two shapes the ai_unlock check has emitted:
// a JSON number and a numeric string. Null, floats, booleans and anything else
// are rejected rather than coerced.
func inspectionMetricInt(raw json.RawMessage) (int, bool) {
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return 0, false
	}
	var n int
	if err := json.Unmarshal(raw, &n); err == nil {
		return n, true
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return 0, false
	}
	// Mirror migration 000031's '^[0-9]+$' guard: no sign, whitespace or
	// digit separators.
	if text == "" {
		return 0, false
	}
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.Atoi(text)
	if err != nil {
		return 0, false
	}
	return v, true
}

func marshalInspectionChecks(checks []string) ([]byte, error) {
	data, err := json.Marshal(checks)
	if err != nil {
		return nil, fmt.Errorf("encode inspection checks: %w", err)
	}
	return data, nil
}

func unmarshalInspectionChecks(data []byte, out *[]string) error {
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode inspection checks: %w", err)
	}
	if *out == nil {
		*out = []string{}
	}
	return nil
}

func marshalInspectionResults(results map[string]json.RawMessage) ([]byte, error) {
	if results == nil {
		results = map[string]json.RawMessage{}
	}
	data, err := json.Marshal(results)
	if err != nil {
		return nil, fmt.Errorf("encode inspection results: %w", err)
	}
	return data, nil
}

func unmarshalInspectionResults(data []byte, out *map[string]json.RawMessage) error {
	if len(data) == 0 || string(data) == "null" {
		*out = map[string]json.RawMessage{}
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode inspection results: %w", err)
	}
	if *out == nil {
		*out = map[string]json.RawMessage{}
	}
	return nil
}

func scanInspection(row inspectionScanner) (*Inspection, error) {
	var out Inspection
	var checks, results []byte
	var created, completed pgtype.Timestamptz
	if err := row.Scan(&out.ID, &out.TenantID, &out.NodeID, &out.RunID, &checks, &results, &out.Status, &created, &completed); err != nil {
		return nil, err
	}
	if err := unmarshalInspectionChecks(checks, &out.Checks); err != nil {
		return nil, err
	}
	if err := unmarshalInspectionResults(results, &out.Results); err != nil {
		return nil, err
	}
	out.CreatedAt = created.Time.UTC()
	if completed.Valid {
		t := completed.Time.UTC()
		out.CompletedAt = &t
	}
	return &out, nil
}
