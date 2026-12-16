package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"nodehub/internal/model"
)

// PlatformVantageID is the single platform observation point seeded by the
// consolidated baseline. P7 adds more vantages.
const PlatformVantageID = model.PlatformVantageID

var validTiers = map[string]bool{"core": true, "good": true, "probation": true, "flaky": true, "dead": true, "archived": true}

// ProbeResult is the neutral probe DTO (see internal/model).
type ProbeResult = model.ProbeResult

// ProbeTarget is the joined node/schedule row handed to a probe worker.
// ProbeTarget is the neutral DTO (see internal/model).
type ProbeTarget = model.ProbeTarget

type TierTransition = model.TierTransition

// ProbeWindowStats summarises level-1 (proxy HTTP) history for tier decisions.
// Availability is success/result count in the window (0 when there are no
// samples). SampleCount counts all probe levels in the 7d window so callers can
// judge whether a window has enough data at all.
// ProbeWindowStats is the neutral DTO (see internal/model).
type ProbeWindowStats = model.ProbeWindowStats

type TierCount = model.TierCount

type ScheduleStateCount = model.ScheduleStateCount

type ProbeOverview = model.ProbeOverview

type ProbeRepository struct {
	store *Store
}

func NewProbeRepository(s *Store) *ProbeRepository {
	return &ProbeRepository{store: s}
}

// EnsureSchedules inserts missing schedule rows for enabled, non-archived
// nodes. Only `max` rows are considered per call so a large tenant can be
// brought online incrementally. Random jitter (0-300s) avoids a thundering herd.
func (r *ProbeRepository) EnsureSchedules(ctx context.Context, scope TenantScope, max int) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	if max <= 0 {
		return 0, nil
	}
	tag, err := r.store.pool.Exec(ctx,
		`INSERT INTO probe_schedule
		   (tenant_id, node_id, next_probe_at, state, attempts, consecutive_failures, updated_at)
		 SELECT $1, n.id, now() + make_interval(secs => random() * 300), 'pending', 0, 0, now()
		 FROM nodes n
		 WHERE n.tenant_id = $1 AND n.enabled AND n.archived_at IS NULL
		   AND NOT EXISTS (
		     SELECT 1 FROM probe_schedule ps
		     WHERE ps.tenant_id = n.tenant_id AND ps.node_id = n.id
		   )
		 ORDER BY n.id
		 LIMIT $2
		 ON CONFLICT (tenant_id, node_id) DO NOTHING`,
		scope.TenantID, max)
	if err != nil {
		return 0, fmt.Errorf("ensure probe schedules: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

// RequeueProbeSchedules makes the given enabled nodes due immediately, inserting
// schedule rows when missing. It backs the source "recheck after refresh" flag.
func (r *ProbeRepository) RequeueProbeSchedules(ctx context.Context, scope TenantScope, nodeIDs []string) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	if len(nodeIDs) == 0 {
		return 0, nil
	}
	tag, err := r.store.pool.Exec(ctx,
		`INSERT INTO probe_schedule
		   (tenant_id, node_id, next_probe_at, state, attempts, consecutive_failures, updated_at)
		 SELECT $1, n.id, now(), 'pending', 0, 0, now()
		 FROM nodes n
		 WHERE n.tenant_id=$1 AND n.id = ANY($2::uuid[])
		   AND n.enabled AND n.archived_at IS NULL
		 ON CONFLICT (tenant_id, node_id) DO UPDATE SET
		   next_probe_at=now(), state='pending', leased_until=NULL, updated_at=now()`,
		scope.TenantID, nodeIDs)
	if err != nil {
		return 0, fmt.Errorf("requeue probe schedules: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

// ClaimDue leases up to limit due schedules to one worker. Due means a pending
// or backed-off schedule whose next_probe_at has passed, or a lease that has
// expired. FOR UPDATE SKIP LOCKED lets concurrent workers claim disjoint rows.
func (r *ProbeRepository) ClaimDue(ctx context.Context, scope TenantScope, limit int, lease time.Duration) ([]ProbeTarget, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 1000 {
		limit = 1000
	}
	if lease <= 0 {
		lease = 30 * time.Second
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx,
		`WITH due AS (
		   SELECT ps.tenant_id, ps.node_id
		   FROM probe_schedule ps
		   JOIN nodes n ON n.tenant_id = ps.tenant_id AND n.id = ps.node_id
		   WHERE ps.tenant_id = $1
		     AND n.archived_at IS NULL AND n.tier <> 'archived'
		     AND ((ps.state IN ('pending', 'backoff') AND ps.next_probe_at <= now())
		       OR (ps.state = 'leased' AND ps.leased_until <= now()))
		   ORDER BY ps.next_probe_at, ps.node_id
		   LIMIT $2
		   FOR UPDATE OF ps SKIP LOCKED
		 ), updated AS (
		   UPDATE probe_schedule ps
		   SET state = 'leased',
		       leased_until = now() + make_interval(secs => $3),
		       attempts = ps.attempts + 1,
		       updated_at = now()
		   FROM due
		   WHERE ps.tenant_id = due.tenant_id AND ps.node_id = due.node_id
		   RETURNING ps.node_id, ps.tenant_id, ps.attempts, ps.consecutive_failures, ps.leased_until
		 )
		 SELECT u.node_id::text, u.tenant_id::text, n.protocol, n.server, n.port,
		        n.tier, n.trust_class, n.visibility,
		        COALESCE(owner.source_id::text, ''), COALESCE(n.source_category, 'unclassified'),
		        COALESCE(src.no_speedtest, false),
		        src.probe_traffic_budget_bytes,
		        u.attempts, u.consecutive_failures, u.leased_until
		 FROM updated u
		 JOIN nodes n ON n.tenant_id = u.tenant_id AND n.id = u.node_id
		 LEFT JOIN LATERAL (
		   SELECT sg.source_id
		   FROM sightings sg
		   WHERE sg.tenant_id = u.tenant_id AND sg.node_id = u.node_id AND sg.active
		   ORDER BY sg.first_seen_at, sg.source_id
		   LIMIT 1
		 ) owner ON true
		 LEFT JOIN sources src
		   ON src.tenant_id = u.tenant_id AND src.id = owner.source_id`,
		scope.TenantID, limit, lease.Seconds())
	if err != nil {
		return nil, fmt.Errorf("claim due probes: %w", err)
	}

	var targets []ProbeTarget
	for rows.Next() {
		var t ProbeTarget
		if err := rows.Scan(&t.NodeID, &t.TenantID, &t.Protocol, &t.Server, &t.Port,
			&t.Tier, &t.TrustClass, &t.Visibility, &t.SourceID, &t.SourceCategory, &t.NoSpeedtest,
			&t.ProbeTrafficBudget, &t.Attempts, &t.ConsecutiveFailures, &t.LeasedUntil); err != nil {
			rows.Close()
			return nil, err
		}
		targets = append(targets, t)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return targets, nil
}

// RecordProbeResult appends a probe result and mirrors the latest level-1
// outcome onto the node. Level-1 is the proxy HTTP check, so lower-level
// failures do not overwrite last_probe_ok (DOMAIN-MODEL 7.2). The raw probe
// payload keeps the reported country verbatim; the maintained metric_country
// projection is canonicalized with UPPER(TRIM(...)) so grouping, facets and
// q=country bucket one ISO code per country regardless of the source casing.
func (r *ProbeRepository) RecordProbeResult(ctx context.Context, scope TenantScope, res ProbeResult) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	nodeID, err := parseUUID("node id", res.NodeID)
	if err != nil {
		return err
	}
	vantageID := res.VantageID
	if vantageID == "" {
		vantageID = PlatformVantageID
	}
	vantageID, err = parseUUID("vantage id", vantageID)
	if err != nil {
		return err
	}
	if !validProbeLevel(res.Level) {
		return fmt.Errorf("invalid probe level %d", res.Level)
	}
	probedAt := normalizeTime(res.ProbedAt)

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	insertTag, err := tx.Exec(ctx,
		`INSERT INTO probe_results
		   (tenant_id, node_id, vantage_id, level, ok, latency_ms, jitter_ms, throughput_bps,
		    exit_ip, country, asn, ip_type, error_code, error_message, duration_ms,
		    bytes_down, bytes_up, probed_at)
		 SELECT $1, $2, v.id, $4, $5, $6, $7, $8,
		        $9::inet, $10, $11, $12, $13, $14, $15, $16, $17, $18
		 FROM vantages v
		 WHERE v.id = $3 AND (v.scope = 'platform' OR v.tenant_id = $1)`,
		scope.TenantID, nodeID, vantageID, res.Level, res.OK,
		nullableIntPtrValue(res.LatencyMS), nullableIntPtrValue(res.JitterMS), nullableInt64PtrValue(res.ThroughputBPS),
		nullableString(res.ExitIP), nullableString(res.Country), nullableIntPtrValue(res.ASN), nullableString(res.IPType),
		nullableString(res.ErrorCode), nullableString(res.ErrorMessage), res.DurationMS,
		nullableInt64PtrValue(res.BytesDown), nullableInt64PtrValue(res.BytesUp), probedAt)
	if err != nil {
		return fmt.Errorf("insert probe result: %w", err)
	}
	if insertTag.RowsAffected() == 0 {
		return fmt.Errorf("vantage %s is not available to tenant", vantageID)
	}

	tag, err := tx.Exec(ctx,
		`UPDATE nodes SET
		   last_probe_at = GREATEST(COALESCE(last_probe_at, $3), $3),
		   last_checked_at = GREATEST(COALESCE(last_checked_at, $3), $3),
		   last_probe_ok = CASE
		     WHEN $4::int = 1 AND (last_probe_at IS NULL OR last_probe_at <= $3) THEN $5::boolean
		     ELSE last_probe_ok
		   END,
		   metric_latency_ms = CASE
		     WHEN $3 >= COALESCE(metric_probe_at, '-infinity'::timestamptz)
		          AND $6::int IS NOT NULL THEN $6::int
		     ELSE metric_latency_ms
		   END,
		   metric_probe_level = CASE
		     WHEN $3 >= COALESCE(metric_probe_at, '-infinity'::timestamptz)
		          AND $6::int IS NOT NULL THEN $4::int
		     ELSE metric_probe_level
		   END,
		   metric_throughput_bps = CASE
		     WHEN $3 >= COALESCE(metric_probe_at, '-infinity'::timestamptz)
		          AND $7::bigint IS NOT NULL THEN $7::bigint
		     ELSE metric_throughput_bps
		   END,
		   metric_country = CASE
		     WHEN $3 >= COALESCE(metric_probe_at, '-infinity'::timestamptz)
		          AND NULLIF(UPPER(TRIM($8::text)), '') IS NOT NULL
		       THEN NULLIF(UPPER(TRIM($8::text)), '')
		     ELSE metric_country
		   END,
		   metric_exit_ip = CASE
		     WHEN $3 >= COALESCE(metric_probe_at, '-infinity'::timestamptz)
		          AND $9::inet IS NOT NULL THEN host($9::inet)
		     ELSE metric_exit_ip
		   END,
		   metric_probe_at = CASE
		     WHEN $3 >= COALESCE(metric_probe_at, '-infinity'::timestamptz)
		          AND ($6::int IS NOT NULL OR $7::bigint IS NOT NULL
		               OR NULLIF(UPPER(TRIM($8::text)), '') IS NOT NULL
		               OR $9::inet IS NOT NULL)
		       THEN $3
		     ELSE metric_probe_at
		   END,
		   updated_at = now()
		 WHERE tenant_id = $1 AND id = $2`,
		scope.TenantID, nodeID, probedAt, res.Level, res.OK,
		nullableIntPtrValue(res.LatencyMS), nullableInt64PtrValue(res.ThroughputBPS),
		nullableString(res.Country), nullableString(res.ExitIP))
	if err != nil {
		return fmt.Errorf("update node probe state: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return nil
}

// UpdateNodeTier changes a node's tier and records the transition in the same
// transaction. It returns false when the tier is already the requested one.
// Moving to archived stamps archived_at; moving out of archived clears it.
func (r *ProbeRepository) UpdateNodeTier(ctx context.Context, scope TenantScope, nodeID, toTier, reason string, at time.Time) (bool, error) {
	if err := scope.Validate(); err != nil {
		return false, err
	}
	nodeID, err := parseUUID("node id", nodeID)
	if err != nil {
		return false, err
	}
	if !validTiers[toTier] {
		return false, fmt.Errorf("invalid tier %q", toTier)
	}
	changedAt := normalizeTime(at)

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var fromTier string
	err = tx.QueryRow(ctx,
		`SELECT tier FROM nodes WHERE tenant_id = $1 AND id = $2 FOR UPDATE`,
		scope.TenantID, nodeID).Scan(&fromTier)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	if fromTier == toTier {
		return false, nil
	}

	if _, err := tx.Exec(ctx,
		`UPDATE nodes SET
		   tier = $3::text,
		   tier_changed_at = $4::timestamptz,
		   archived_at = CASE WHEN $3::text = 'archived' THEN $4::timestamptz ELSE NULL END,
		   updated_at = now()
		 WHERE tenant_id = $1 AND id = $2`,
		scope.TenantID, nodeID, toTier, changedAt); err != nil {
		return false, fmt.Errorf("update node tier: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO tier_transitions (tenant_id, node_id, from_tier, to_tier, reason, created_at)
		 VALUES ($1,$2,$3,$4,$5,$6)`,
		scope.TenantID, nodeID, fromTier, toTier, reason, changedAt); err != nil {
		return false, fmt.Errorf("insert tier transition: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// CompleteSchedule returns a leased schedule to the pool (pending or backoff)
// with its next probe time and failure count.
func (r *ProbeRepository) CompleteSchedule(ctx context.Context, scope TenantScope, nodeID string, nextAt time.Time, state string, consecutiveFailures int) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	nodeID, err := parseUUID("node id", nodeID)
	if err != nil {
		return err
	}
	if state != "pending" && state != "backoff" {
		return fmt.Errorf("invalid completion state %q", state)
	}
	if consecutiveFailures < 0 {
		consecutiveFailures = 0
	}
	nextProbeAt := normalizeTime(nextAt)

	tag, err := r.store.pool.Exec(ctx,
		`UPDATE probe_schedule SET
		   state = $3,
		   next_probe_at = $4,
		   last_probe_at = now(),
		   consecutive_failures = $5,
		   leased_until = NULL,
		   updated_at = now()
		 WHERE tenant_id = $1 AND node_id = $2`,
		scope.TenantID, nodeID, state, nextProbeAt, consecutiveFailures)
	if err != nil {
		return fmt.Errorf("complete probe schedule: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteSchedule removes a node's schedule row, used when a node is archived
// and must no longer be probed.
func (r *ProbeRepository) DeleteSchedule(ctx context.Context, scope TenantScope, nodeID string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	nodeID, err := parseUUID("node id", nodeID)
	if err != nil {
		return err
	}
	_, err = r.store.pool.Exec(ctx,
		`DELETE FROM probe_schedule WHERE tenant_id=$1 AND node_id=$2`,
		scope.TenantID, nodeID)
	return err
}

// ProbeWindowStats returns 72h/7d level-1 availability plus consecutive failed
// level-1 results at the newest end (0 when the latest result succeeded or
// there is no history).
func (r *ProbeRepository) ProbeWindowStats(ctx context.Context, scope TenantScope, nodeID string, now time.Time) (ProbeWindowStats, error) {
	var stats ProbeWindowStats
	if err := scope.Validate(); err != nil {
		return stats, err
	}
	nodeID, err := parseUUID("node id", nodeID)
	if err != nil {
		return stats, err
	}
	now = normalizeTime(now)
	since72h := now.Add(-72 * time.Hour)
	since7d := now.Add(-7 * 24 * time.Hour)
	stats.NodeID = nodeID

	var lastProbeAt pgtype.Timestamptz
	var lastProbeOK pgtype.Bool
	var firstSeen pgtype.Timestamptz
	var p95 pgtype.Float8
	var lastSuccessAt, firstFailureAt pgtype.Timestamptz
	var count72, success72, count7d, success7d, sampleCount int64
	err = r.store.pool.QueryRow(ctx,
		`SELECT n.tier, n.tier_changed_at, n.last_probe_at, n.last_probe_ok, n.first_seen_at,
		        count(pr.id) FILTER (WHERE pr.level = 1 AND pr.probed_at >= $3) AS count_72h,
		        count(pr.id) FILTER (WHERE pr.level = 1 AND pr.probed_at >= $3 AND pr.ok) AS success_72h,
		        count(pr.id) FILTER (WHERE pr.level = 1) AS count_7d,
		        count(pr.id) FILTER (WHERE pr.level = 1 AND pr.ok) AS success_7d,
		        count(pr.id) AS sample_count,
		        percentile_cont(0.95) WITHIN GROUP (ORDER BY pr.latency_ms)
		          FILTER (WHERE pr.level = 1 AND pr.ok AND pr.latency_ms IS NOT NULL) AS p95_ms,
		        MAX(pr.probed_at) FILTER (WHERE pr.level = 1 AND pr.ok) AS last_success_at,
		        MIN(pr.probed_at) FILTER (WHERE pr.level = 1) AS first_failure_at
		 FROM nodes n
		 LEFT JOIN probe_results pr
		   ON pr.tenant_id = n.tenant_id AND pr.node_id = n.id
		  AND pr.probed_at >= $4 AND pr.probed_at <= $5
		 WHERE n.tenant_id = $1 AND n.id = $2
		 GROUP BY n.id, n.tier, n.tier_changed_at, n.last_probe_at, n.last_probe_ok, n.first_seen_at`,
		scope.TenantID, nodeID, since72h, since7d, now).
		Scan(&stats.Tier, &stats.TierChangedAt, &lastProbeAt, &lastProbeOK, &firstSeen,
			&count72, &success72, &count7d, &success7d, &sampleCount, &p95,
			&lastSuccessAt, &firstFailureAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return stats, ErrNotFound
	}
	if err != nil {
		return stats, err
	}
	stats.LastProbeAt = timePtr(lastProbeAt)
	if lastProbeOK.Valid {
		ok := lastProbeOK.Bool
		stats.LastProbeOK = &ok
	}
	if firstSeen.Valid {
		stats.NodeAge = now.Sub(firstSeen.Time)
		if stats.NodeAge < 0 {
			stats.NodeAge = 0
		}
	}
	if p95.Valid {
		stats.P95Latency = time.Duration(p95.Float64 * float64(time.Millisecond))
	}
	// FailureStreak is time since the latest level-1 success; if the node has
	// never succeeded, use the oldest level-1 observation in the window.
	if lastSuccessAt.Valid {
		stats.FailureStreak = now.Sub(lastSuccessAt.Time)
	} else if firstFailureAt.Valid {
		stats.FailureStreak = now.Sub(firstFailureAt.Time)
	}
	if stats.FailureStreak < 0 {
		stats.FailureStreak = 0
	}
	stats.ProbeCount72h = int(count72)
	stats.SuccessCount72h = int(success72)
	stats.ProbeCount7d = int(count7d)
	stats.SuccessCount7d = int(success7d)
	stats.SampleCount = int(sampleCount)
	stats.Availability72h = ratio(success72, count72)
	stats.Availability7d = ratio(success7d, count7d)

	var failures int64
	if err := r.store.pool.QueryRow(ctx,
		`SELECT count(*)
		 FROM (
		   SELECT ok,
		          sum(CASE WHEN ok THEN 1 ELSE 0 END)
		            OVER (ORDER BY probed_at DESC, id DESC ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW) AS ok_seen
		   FROM probe_results
		   WHERE tenant_id = $1 AND node_id = $2 AND level = 1 AND probed_at <= $3
		 ) s
		 WHERE ok_seen = 0`,
		scope.TenantID, nodeID, now).Scan(&failures); err != nil {
		return stats, fmt.Errorf("count consecutive failures: %w", err)
	}
	stats.ConsecutiveFailures = int(failures)
	return stats, nil
}

// ListProbeResults returns a node's probe history, newest first.
func (r *ProbeRepository) ListProbeResults(ctx context.Context, scope TenantScope, nodeID string, limit int) ([]ProbeResult, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	nodeID, err := parseUUID("node id", nodeID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT `+probeResultColumns+`
		 FROM probe_results
		 WHERE tenant_id = $1 AND node_id = $2
		 ORDER BY probed_at DESC, id DESC
		 LIMIT $3`,
		scope.TenantID, nodeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ProbeResult, 0, limit)
	for rows.Next() {
		res, err := scanProbeResult(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *res)
	}
	return out, rows.Err()
}

// Overview aggregates the probe dashboard: tier and schedule distribution, the
// current due queue, 24h throughput/quality and the latest activity.
func (r *ProbeRepository) Overview(ctx context.Context, scope TenantScope) (ProbeOverview, error) {
	var out ProbeOverview
	if err := scope.Validate(); err != nil {
		return out, err
	}
	out.TierCounts = make([]TierCount, 0)
	out.ScheduleStates = make([]ScheduleStateCount, 0)
	out.RecentResults = make([]ProbeResult, 0)
	out.RecentTransitions = make([]TierTransition, 0)

	tx, err := r.store.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tierRows, err := tx.Query(ctx,
		`SELECT tier, count(*) FROM nodes WHERE tenant_id = $1 GROUP BY tier ORDER BY tier`,
		scope.TenantID)
	if err != nil {
		return out, err
	}
	for tierRows.Next() {
		var tc TierCount
		var count int64
		if err := tierRows.Scan(&tc.Tier, &count); err != nil {
			tierRows.Close()
			return out, err
		}
		tc.Count = int(count)
		out.TierCounts = append(out.TierCounts, tc)
	}
	if err := tierRows.Err(); err != nil {
		tierRows.Close()
		return out, err
	}
	tierRows.Close()

	stateRows, err := tx.Query(ctx,
		`SELECT state, count(*) FROM probe_schedule WHERE tenant_id = $1 GROUP BY state ORDER BY state`,
		scope.TenantID)
	if err != nil {
		return out, err
	}
	for stateRows.Next() {
		var sc ScheduleStateCount
		var count int64
		if err := stateRows.Scan(&sc.State, &count); err != nil {
			stateRows.Close()
			return out, err
		}
		sc.Count = int(count)
		out.ScheduleStates = append(out.ScheduleStates, sc)
	}
	if err := stateRows.Err(); err != nil {
		stateRows.Close()
		return out, err
	}
	stateRows.Close()

	var due, probes, successes, queueLag int64
	var p95 pgtype.Float8
	err = tx.QueryRow(ctx,
		`SELECT
		   (SELECT count(*) FROM probe_schedule
		    WHERE tenant_id = $1
		      AND ((state IN ('pending', 'backoff') AND next_probe_at <= now())
		        OR (state = 'leased' AND leased_until <= now()))),
		   (SELECT COALESCE(EXTRACT(EPOCH FROM (now() - MIN(next_probe_at)))::bigint, 0)
		    FROM probe_schedule
		    WHERE tenant_id = $1
		      AND ((state IN ('pending', 'backoff') AND next_probe_at <= now())
		        OR (state = 'leased' AND leased_until <= now()))),
		   (SELECT count(*) FROM probe_results
		    WHERE tenant_id = $1 AND probed_at >= now() - interval '24 hours' AND probed_at <= now()
		      AND COALESCE(error_code, '') NOT IN ('l0_udp_unsupported', 'isolation_required', 'blocked_address')),
		   (SELECT count(*) FROM probe_results
		    WHERE tenant_id = $1 AND probed_at >= now() - interval '24 hours' AND probed_at <= now() AND ok
		      AND COALESCE(error_code, '') NOT IN ('l0_udp_unsupported', 'isolation_required', 'blocked_address')),
		   (SELECT percentile_cont(0.95) WITHIN GROUP (ORDER BY latency_ms)
		    FROM probe_results
		    WHERE tenant_id = $1 AND probed_at >= now() - interval '24 hours' AND probed_at <= now()
		      AND ok AND latency_ms IS NOT NULL)`,
		scope.TenantID).Scan(&due, &queueLag, &probes, &successes, &p95)
	if err != nil {
		return out, err
	}
	out.DueCount = int(due)
	out.QueueLagSeconds = int(queueLag)
	if out.QueueLagSeconds < 0 {
		out.QueueLagSeconds = 0
	}
	out.Probes24h = int(probes)
	out.SuccessRate24h = ratio(successes, probes)
	if p95.Valid {
		v := p95.Float64
		out.P95LatencyMS = &v
	}

	resultRows, err := tx.Query(ctx,
		`SELECT `+probeResultColumns+`
		 FROM probe_results
		 WHERE tenant_id = $1
		 ORDER BY probed_at DESC, id DESC
		 LIMIT 20`,
		scope.TenantID)
	if err != nil {
		return out, err
	}
	for resultRows.Next() {
		res, err := scanProbeResult(resultRows)
		if err != nil {
			resultRows.Close()
			return out, err
		}
		out.RecentResults = append(out.RecentResults, *res)
	}
	if err := resultRows.Err(); err != nil {
		resultRows.Close()
		return out, err
	}
	resultRows.Close()

	transitionRows, err := tx.Query(ctx,
		`SELECT id, tenant_id::text, node_id::text, from_tier, to_tier, reason,
		        window_start, window_end, created_at
		 FROM tier_transitions
		 WHERE tenant_id = $1
		 ORDER BY created_at DESC, id DESC
		 LIMIT 20`,
		scope.TenantID)
	if err != nil {
		return out, err
	}
	for transitionRows.Next() {
		tr, err := scanTierTransition(transitionRows)
		if err != nil {
			transitionRows.Close()
			return out, err
		}
		out.RecentTransitions = append(out.RecentTransitions, *tr)
	}
	if err := transitionRows.Err(); err != nil {
		transitionRows.Close()
		return out, err
	}
	transitionRows.Close()

	if err := tx.Commit(ctx); err != nil {
		return out, err
	}
	return out, nil
}

const probeResultColumns = `id, tenant_id::text, node_id::text, vantage_id::text, level, ok,
	latency_ms, jitter_ms, throughput_bps, COALESCE(host(exit_ip), ''), COALESCE(country, ''),
	asn, COALESCE(ip_type, ''), COALESCE(error_code, ''), COALESCE(error_message, ''),
	duration_ms, bytes_down, bytes_up, probed_at`

func scanProbeResult(row rowScanner) (*ProbeResult, error) {
	var r ProbeResult
	var level int16
	var latency, jitter, asn pgtype.Int4
	var throughput, bytesDown, bytesUp pgtype.Int8
	err := row.Scan(&r.ID, &r.TenantID, &r.NodeID, &r.VantageID, &level, &r.OK,
		&latency, &jitter, &throughput, &r.ExitIP, &r.Country,
		&asn, &r.IPType, &r.ErrorCode, &r.ErrorMessage,
		&r.DurationMS, &bytesDown, &bytesUp, &r.ProbedAt)
	if err != nil {
		return nil, err
	}
	r.Level = int(level)
	r.LatencyMS = intPtrFromInt4(latency)
	r.JitterMS = intPtrFromInt4(jitter)
	r.ASN = intPtrFromInt4(asn)
	r.ThroughputBPS = int64Ptr(throughput)
	r.BytesDown = int64Ptr(bytesDown)
	r.BytesUp = int64Ptr(bytesUp)
	return &r, nil
}

func scanTierTransition(row rowScanner) (*TierTransition, error) {
	var t TierTransition
	var windowStart, windowEnd pgtype.Timestamptz
	err := row.Scan(&t.ID, &t.TenantID, &t.NodeID, &t.FromTier, &t.ToTier, &t.Reason,
		&windowStart, &windowEnd, &t.CreatedAt)
	if err != nil {
		return nil, err
	}
	t.WindowStart = timePtr(windowStart)
	t.WindowEnd = timePtr(windowEnd)
	return &t, nil
}

func parseUUID(name, value string) (string, error) {
	parsed, err := uuid.Parse(value)
	if err != nil {
		return "", fmt.Errorf("invalid %s: %w", name, err)
	}
	return parsed.String(), nil
}

func normalizeTime(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now().UTC()
	}
	return t.UTC()
}

func validProbeLevel(level int) bool {
	return level >= 0 && level <= 3
}

func ratio(success, total int64) float64 {
	if total == 0 {
		return 0
	}
	return float64(success) / float64(total)
}

func intPtrFromInt4(v pgtype.Int4) *int {
	if !v.Valid {
		return nil
	}
	i := int(v.Int32)
	return &i
}

func nullableIntPtrValue(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullableInt64PtrValue(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}
