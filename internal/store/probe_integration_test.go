package store

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func newProbeTenant(t *testing.T, ctx context.Context, s *Store) TenantScope {
	t.Helper()
	id := uuid.NewString()
	tenants := NewTenantRepository(s)
	if err := tenants.EnsureDefault(ctx, Tenant{ID: id, Name: "P3 probe test", Slug: "p3-" + id[:8]}); err != nil {
		t.Fatalf("ensure tenant: %v", err)
	}
	scope := TenantScope{TenantID: id}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })
	return scope
}

func insertProbeNode(t *testing.T, ctx context.Context, s *Store, tenantID, nodeID, protocol string, enabled bool) {
	t.Helper()
	_, err := s.pool.Exec(ctx,
		`INSERT INTO nodes (id, tenant_id, identity_hash, protocol, server, port, tier, enabled)
		 VALUES ($1,$2,$3,$4,$5,443,'probation',$6)`,
		nodeID, tenantID, "hash-"+nodeID, protocol, "203.0.113.10", enabled)
	if err != nil {
		t.Fatalf("insert node %s: %v", nodeID, err)
	}
}

func setScheduleDue(t *testing.T, ctx context.Context, s *Store, tenantID, nodeID string) {
	t.Helper()
	_, err := s.pool.Exec(ctx,
		`UPDATE probe_schedule SET state='pending', next_probe_at=now() - interval '1 second', leased_until=NULL
		 WHERE tenant_id=$1 AND node_id=$2`, tenantID, nodeID)
	if err != nil {
		t.Fatalf("set schedule due: %v", err)
	}
}

func recordProbe(t *testing.T, ctx context.Context, repo *ProbeRepository, scope TenantScope, res ProbeResult) {
	t.Helper()
	if err := repo.RecordProbeResult(ctx, scope, res); err != nil {
		t.Fatalf("record probe result: %v", err)
	}
}

func approxTime(t *testing.T, label string, got, want time.Time, tolerance time.Duration) {
	t.Helper()
	if d := got.Sub(want); d < -tolerance || d > tolerance {
		t.Fatalf("%s = %s, want %s (+/- %s)", label, got, want, tolerance)
	}
}

func TestProbeSchemaIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var name, vantageScope, network, status string
	if err := s.pool.QueryRow(ctx,
		`SELECT name, scope, network, status FROM vantages WHERE id=$1`, PlatformVantageID).
		Scan(&name, &vantageScope, &network, &status); err != nil {
		t.Fatalf("seeded platform vantage missing: %v", err)
	}
	if name != "platform" || vantageScope != "platform" || network != "local" || status != "online" {
		t.Fatalf("platform vantage = %q/%q/%q/%q", name, vantageScope, network, status)
	}

	partitions := map[string]bool{}
	rows, err := s.pool.Query(ctx,
		`SELECT child.relname::text
		 FROM pg_inherits i
		 JOIN pg_class parent ON parent.oid = i.inhparent
		 JOIN pg_class child ON child.oid = i.inhrelid
		 WHERE parent.relname = 'probe_results'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var part string
		if err := rows.Scan(&part); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		partitions[part] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"probe_results_2026_12", "probe_results_2027_01", "probe_results_default"} {
		if !partitions[want] {
			t.Fatalf("partition %s missing, got %v", want, partitions)
		}
	}

	scope := newProbeTenant(t, ctx, s)
	nodeID := uuid.NewString()
	insertProbeNode(t, ctx, s, scope.TenantID, nodeID, "http", true)

	cases := []struct {
		label string
		at    time.Time
		want  string
	}{
		{"2026-12", time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC), "probe_results_2026_12"},
		{"2027-01", time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC), "probe_results_2027_01"},
		{"default", time.Date(2025, 1, 15, 12, 0, 0, 0, time.UTC), "probe_results_default"},
	}
	for _, tc := range cases {
		var part string
		err := s.pool.QueryRow(ctx,
			`INSERT INTO probe_results (tenant_id, node_id, vantage_id, level, ok, probed_at)
			 VALUES ($1,$2,$3,1,true,$4)
			 RETURNING tableoid::regclass::text`,
			scope.TenantID, nodeID, PlatformVantageID, tc.at).Scan(&part)
		if err != nil {
			t.Fatalf("insert %s probe result: %v", tc.label, err)
		}
		if !strings.HasSuffix(part, tc.want) {
			t.Fatalf("%s result landed in %s, want %s", tc.label, part, tc.want)
		}
	}
}

func TestProbeScheduleIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scope := newProbeTenant(t, ctx, s)
	nodeA, nodeB, nodeC := uuid.NewString(), uuid.NewString(), uuid.NewString()
	insertProbeNode(t, ctx, s, scope.TenantID, nodeA, "http", true)
	insertProbeNode(t, ctx, s, scope.TenantID, nodeB, "socks5", true)
	insertProbeNode(t, ctx, s, scope.TenantID, nodeC, "vmess", false)

	repo := NewProbeRepository(s)

	n, err := repo.EnsureSchedules(ctx, scope, 10)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("EnsureSchedules first = %d, want 2 (disabled node excluded)", n)
	}
	n, err = repo.EnsureSchedules(ctx, scope, 10)
	if err != nil || n != 0 {
		t.Fatalf("EnsureSchedules second = %d, %v, want 0", n, err)
	}
	var count int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM probe_schedule WHERE tenant_id=$1 AND node_id=$2`,
		scope.TenantID, nodeC).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("disabled node has %d schedule rows", count)
	}
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM probe_schedule
		 WHERE tenant_id=$1 AND state='pending'
		   AND next_probe_at > now() - interval '5 seconds'
		   AND next_probe_at <= now() + interval '310 seconds'`,
		scope.TenantID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("jittered pending schedules = %d, want 2", count)
	}

	setScheduleDue(t, ctx, s, scope.TenantID, nodeA)
	if _, err := s.pool.Exec(ctx,
		`UPDATE probe_schedule SET next_probe_at=now() + interval '1 hour' WHERE tenant_id=$1 AND node_id=$2`,
		scope.TenantID, nodeB); err != nil {
		t.Fatal(err)
	}

	targets, err := repo.ClaimDue(ctx, scope, 10, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 {
		t.Fatalf("ClaimDue = %d targets, want 1", len(targets))
	}
	target := targets[0]
	if target.NodeID != nodeA || target.TenantID != scope.TenantID {
		t.Fatalf("claimed %+v, want node %s", target, nodeA)
	}
	if target.Protocol != "http" || target.Server != "203.0.113.10" || target.Port != 443 {
		t.Fatalf("target node fields = %+v", target)
	}
	if target.Tier != "probation" || target.TrustClass != "T4" || target.Visibility != "private" {
		t.Fatalf("target policy fields = %+v", target)
	}
	if target.Attempts != 1 {
		t.Fatalf("attempts = %d, want 1", target.Attempts)
	}
	var leaseOK bool
	if err := s.pool.QueryRow(ctx,
		`SELECT leased_until > now() AND leased_until <= now() + interval '2 minutes'
		 FROM probe_schedule WHERE tenant_id=$1 AND node_id=$2`, scope.TenantID, nodeA).Scan(&leaseOK); err != nil {
		t.Fatal(err)
	}
	if !leaseOK {
		t.Fatalf("leased_until = %s, want about now+1m (database clock)", target.LeasedUntil)
	}

	targets, err = repo.ClaimDue(ctx, scope, 10, time.Minute)
	if err != nil || len(targets) != 0 {
		t.Fatalf("immediate re-claim = %d, %v, want 0 (B not due, A leased)", len(targets), err)
	}

	if _, err := s.pool.Exec(ctx,
		`UPDATE probe_schedule SET leased_until=now() - interval '1 second' WHERE tenant_id=$1 AND node_id=$2`,
		scope.TenantID, nodeA); err != nil {
		t.Fatal(err)
	}
	targets, err = repo.ClaimDue(ctx, scope, 10, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0].NodeID != nodeA || targets[0].Attempts != 2 {
		t.Fatalf("expired-lease re-claim = %+v, want node %s attempts 2", targets, nodeA)
	}

	nextAt := time.Now().UTC().Add(10 * time.Minute).Truncate(time.Microsecond)
	if err := repo.CompleteSchedule(ctx, scope, nodeA, nextAt, "pending", 3); err != nil {
		t.Fatal(err)
	}
	var state string
	var gotNext, lastProbe time.Time
	var leased pgtype.Timestamptz
	var failures, attempts int
	if err := s.pool.QueryRow(ctx,
		`SELECT state, next_probe_at, last_probe_at, leased_until, consecutive_failures, attempts
		 FROM probe_schedule WHERE tenant_id=$1 AND node_id=$2`, scope.TenantID, nodeA).
		Scan(&state, &gotNext, &lastProbe, &leased, &failures, &attempts); err != nil {
		t.Fatal(err)
	}
	if state != "pending" || failures != 3 || attempts != 2 || leased.Valid {
		t.Fatalf("completed schedule = state %q failures %d attempts %d leased %v", state, failures, attempts, leased.Valid)
	}
	approxTime(t, "next_probe_at", gotNext, nextAt, 2*time.Second)
	if lastProbe.IsZero() {
		t.Fatal("last_probe_at was not set on completion")
	}

	if err := repo.CompleteSchedule(ctx, scope, uuid.NewString(), nextAt, "pending", 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("complete missing schedule = %v, want ErrNotFound", err)
	}
	if err := repo.CompleteSchedule(ctx, scope, nodeA, nextAt, "bogus", 0); err == nil {
		t.Fatal("invalid schedule state was accepted")
	}
	if err := repo.CompleteSchedule(ctx, scope, nodeA, nextAt, "leased", 0); err == nil {
		t.Fatal("completion into the leased state was accepted")
	}

	// Schedules are tenant-scoped: another tenant's due node is invisible.
	other := newProbeTenant(t, ctx, s)
	otherNode := uuid.NewString()
	insertProbeNode(t, ctx, s, other.TenantID, otherNode, "trojan", true)
	if _, err := repo.EnsureSchedules(ctx, other, 10); err != nil {
		t.Fatal(err)
	}
	setScheduleDue(t, ctx, s, other.TenantID, otherNode)
	if targets, err := repo.ClaimDue(ctx, scope, 10, time.Minute); err != nil || len(targets) != 0 {
		t.Fatalf("cross-tenant claim = %d, %v, want 0", len(targets), err)
	}
	if targets, err := repo.ClaimDue(ctx, other, 10, time.Minute); err != nil || len(targets) != 1 || targets[0].NodeID != otherNode {
		t.Fatalf("other tenant claim = %+v, %v, want its own node", targets, err)
	}
}

func TestProbeResultsIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scope := newProbeTenant(t, ctx, s)
	nodeID := uuid.NewString()
	insertProbeNode(t, ctx, s, scope.TenantID, nodeID, "vless", true)
	repo := NewProbeRepository(s)

	t0 := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Microsecond)
	latency := 120
	recordProbe(t, ctx, repo, scope, ProbeResult{
		NodeID:     nodeID,
		Level:      1,
		OK:         true,
		LatencyMS:  &latency,
		DurationMS: 50,
		ProbedAt:   t0,
	})

	list, err := repo.ListProbeResults(ctx, scope, nodeID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("probe results = %d, want 1", len(list))
	}
	got := list[0]
	if got.ID <= 0 || got.Level != 1 || !got.OK || got.LatencyMS == nil || *got.LatencyMS != latency {
		t.Fatalf("probe result = %+v", got)
	}
	if got.VantageID != PlatformVantageID {
		t.Fatalf("default vantage = %q, want platform", got.VantageID)
	}
	if got.TenantID != scope.TenantID || got.NodeID != nodeID {
		t.Fatalf("probe result scoping = %+v", got)
	}

	var lastOK pgtype.Bool
	var lastAt pgtype.Timestamptz
	if err := s.pool.QueryRow(ctx,
		`SELECT last_probe_ok, last_probe_at FROM nodes WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, nodeID).Scan(&lastOK, &lastAt); err != nil {
		t.Fatal(err)
	}
	if !lastOK.Valid || !lastOK.Bool {
		t.Fatalf("node last_probe_ok = %+v, want true", lastOK)
	}
	approxTime(t, "node last_probe_at", lastAt.Time, t0, time.Second)

	t1 := t0.Add(time.Hour)
	recordProbe(t, ctx, repo, scope, ProbeResult{
		NodeID:       nodeID,
		Level:        1,
		OK:           false,
		ErrorCode:    "timeout",
		ErrorMessage: "dial timeout",
		DurationMS:   1500,
		ProbedAt:     t1,
	})
	if err := s.pool.QueryRow(ctx,
		`SELECT last_probe_ok, last_probe_at FROM nodes WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, nodeID).Scan(&lastOK, &lastAt); err != nil {
		t.Fatal(err)
	}
	if !lastOK.Valid || lastOK.Bool {
		t.Fatalf("node last_probe_ok = %+v, want false", lastOK)
	}
	approxTime(t, "node last_probe_at", lastAt.Time, t1, time.Second)

	// A newer L0 result advances last_probe_at but must not replace the L1 ok flag.
	t2 := t1.Add(30 * time.Minute)
	recordProbe(t, ctx, repo, scope, ProbeResult{NodeID: nodeID, Level: 0, OK: true, ProbedAt: t2})
	if err := s.pool.QueryRow(ctx,
		`SELECT last_probe_ok, last_probe_at FROM nodes WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, nodeID).Scan(&lastOK, &lastAt); err != nil {
		t.Fatal(err)
	}
	if !lastOK.Valid || lastOK.Bool {
		t.Fatalf("L0 overwrote last_probe_ok: %+v", lastOK)
	}
	approxTime(t, "node last_probe_at after L0", lastAt.Time, t2, time.Second)

	// An out-of-order older L1 success must not overwrite the newer state.
	older := t0.Add(-time.Hour)
	recordProbe(t, ctx, repo, scope, ProbeResult{NodeID: nodeID, Level: 1, OK: true, ProbedAt: older})
	if err := s.pool.QueryRow(ctx,
		`SELECT last_probe_ok, last_probe_at FROM nodes WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, nodeID).Scan(&lastOK, &lastAt); err != nil {
		t.Fatal(err)
	}
	if lastOK.Bool {
		t.Fatal("out-of-order result overwrote last_probe_ok")
	}
	approxTime(t, "node last_probe_at after out-of-order", lastAt.Time, t2, time.Second)

	if err := repo.RecordProbeResult(ctx, scope, ProbeResult{NodeID: nodeID, Level: 4, OK: true}); err == nil {
		t.Fatal("invalid level was accepted")
	}
	if err := repo.RecordProbeResult(ctx, scope, ProbeResult{NodeID: "not-a-uuid", Level: 1}); err == nil {
		t.Fatal("invalid node id was accepted")
	}
	if err := repo.RecordProbeResult(ctx, scope, ProbeResult{NodeID: uuid.NewString(), Level: 1}); err == nil {
		t.Fatal("result for a missing node was accepted")
	}
}

func TestProbeTierIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scope := newProbeTenant(t, ctx, s)
	nodeID := uuid.NewString()
	insertProbeNode(t, ctx, s, scope.TenantID, nodeID, "hy2", true)
	repo := NewProbeRepository(s)

	at := time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond)
	changed, err := repo.UpdateNodeTier(ctx, scope, nodeID, "good", "promotion_window_met", at)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("probation -> good reported no change")
	}
	var tier string
	var changedAt time.Time
	var archived pgtype.Timestamptz
	if err := s.pool.QueryRow(ctx,
		`SELECT tier, tier_changed_at, archived_at FROM nodes WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, nodeID).Scan(&tier, &changedAt, &archived); err != nil {
		t.Fatal(err)
	}
	if tier != "good" {
		t.Fatalf("tier = %q, want good", tier)
	}
	approxTime(t, "tier_changed_at", changedAt, at, time.Second)
	if archived.Valid {
		t.Fatalf("archived_at = %v, want NULL", archived.Time)
	}

	var count int
	var fromTier, toTier, reason string
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*), min(from_tier), min(to_tier), min(reason) FROM tier_transitions
		 WHERE tenant_id=$1 AND node_id=$2`, scope.TenantID, nodeID).
		Scan(&count, &fromTier, &toTier, &reason); err != nil {
		t.Fatal(err)
	}
	if count != 1 || fromTier != "probation" || toTier != "good" || reason != "promotion_window_met" {
		t.Fatalf("transition = count %d %q -> %q (%q)", count, fromTier, toTier, reason)
	}

	changed, err = repo.UpdateNodeTier(ctx, scope, nodeID, "good", "duplicate", at)
	if err != nil || changed {
		t.Fatalf("same-tier update = %v, %v, want false", changed, err)
	}
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM tier_transitions WHERE tenant_id=$1 AND node_id=$2`,
		scope.TenantID, nodeID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("same-tier update wrote %d transitions", count)
	}

	at2 := at.Add(time.Minute)
	changed, err = repo.UpdateNodeTier(ctx, scope, nodeID, "archived", "dead_30d", at2)
	if err != nil || !changed {
		t.Fatalf("good -> archived = %v, %v", changed, err)
	}
	if err := s.pool.QueryRow(ctx,
		`SELECT tier, archived_at FROM nodes WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, nodeID).Scan(&tier, &archived); err != nil {
		t.Fatal(err)
	}
	if tier != "archived" || !archived.Valid {
		t.Fatalf("archived state = %q, archived_at valid %v", tier, archived.Valid)
	}
	approxTime(t, "archived_at", archived.Time, at2, time.Second)

	changed, err = repo.UpdateNodeTier(ctx, scope, nodeID, "probation", "restored", at2.Add(time.Minute))
	if err != nil || !changed {
		t.Fatalf("archived -> probation = %v, %v", changed, err)
	}
	if err := s.pool.QueryRow(ctx,
		`SELECT tier, archived_at FROM nodes WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, nodeID).Scan(&tier, &archived); err != nil {
		t.Fatal(err)
	}
	if tier != "probation" || archived.Valid {
		t.Fatalf("restored state = %q, archived_at valid %v", tier, archived.Valid)
	}

	if _, err := repo.UpdateNodeTier(ctx, scope, nodeID, "bogus", "", at); err == nil {
		t.Fatal("invalid tier was accepted")
	}
	if _, err := repo.UpdateNodeTier(ctx, scope, uuid.NewString(), "good", "", at); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing node = %v, want ErrNotFound", err)
	}
}

func TestProbeWindowStatsIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scope := newProbeTenant(t, ctx, s)
	nodeID := uuid.NewString()
	insertProbeNode(t, ctx, s, scope.TenantID, nodeID, "ss", true)
	repo := NewProbeRepository(s)

	now := time.Now().UTC().Truncate(time.Microsecond)
	results := []ProbeResult{
		{NodeID: nodeID, Level: 1, OK: false, ProbedAt: now.Add(-80 * time.Hour)},
		{NodeID: nodeID, Level: 1, OK: false, ProbedAt: now.Add(-48 * time.Hour)},
		{NodeID: nodeID, Level: 1, OK: false, ProbedAt: now.Add(-30 * time.Hour)},
		{NodeID: nodeID, Level: 1, OK: true, ProbedAt: now.Add(-2 * time.Hour)},
		{NodeID: nodeID, Level: 1, OK: false, ProbedAt: now.Add(-time.Hour)},
		{NodeID: nodeID, Level: 1, OK: false, ProbedAt: now.Add(-8 * 24 * time.Hour)},
		{NodeID: nodeID, Level: 2, OK: true, ProbedAt: now.Add(-time.Hour)},
	}
	for _, res := range results {
		recordProbe(t, ctx, repo, scope, res)
	}

	stats, err := repo.ProbeWindowStats(ctx, scope, nodeID, now)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Tier != "probation" || stats.TierChangedAt.IsZero() {
		t.Fatalf("tier info = %q / %s", stats.Tier, stats.TierChangedAt)
	}
	if stats.ProbeCount72h != 4 || stats.SuccessCount72h != 1 {
		t.Fatalf("72h counts = %d/%d, want 4/1", stats.ProbeCount72h, stats.SuccessCount72h)
	}
	if stats.ProbeCount7d != 5 || stats.SuccessCount7d != 1 {
		t.Fatalf("7d counts = %d/%d, want 5/1 (the -80h result is inside 7d)", stats.ProbeCount7d, stats.SuccessCount7d)
	}
	if math.Abs(stats.Availability72h-0.25) > 1e-9 || math.Abs(stats.Availability7d-0.2) > 1e-9 {
		t.Fatalf("availability = %v / %v, want 0.25 / 0.2", stats.Availability72h, stats.Availability7d)
	}
	if stats.SampleCount != 6 {
		t.Fatalf("sample count = %d, want 6 (all levels in 7d)", stats.SampleCount)
	}
	if stats.ConsecutiveFailures != 1 {
		t.Fatalf("consecutive failures = %d, want 1", stats.ConsecutiveFailures)
	}
	if stats.LastProbeOK == nil || *stats.LastProbeOK {
		t.Fatalf("last probe ok = %v, want false", stats.LastProbeOK)
	}

	emptyNode := uuid.NewString()
	insertProbeNode(t, ctx, s, scope.TenantID, emptyNode, "tuic", true)
	empty, err := repo.ProbeWindowStats(ctx, scope, emptyNode, now)
	if err != nil {
		t.Fatal(err)
	}
	if empty.ProbeCount72h != 0 || empty.ProbeCount7d != 0 || empty.SampleCount != 0 ||
		empty.ConsecutiveFailures != 0 || empty.Availability72h != 0 || empty.LastProbeOK != nil {
		t.Fatalf("empty node stats = %+v", empty)
	}

	if _, err := repo.ProbeWindowStats(ctx, scope, uuid.NewString(), now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing node stats = %v, want ErrNotFound", err)
	}
}

func TestProbeOverviewIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scope := newProbeTenant(t, ctx, s)
	node1, node2 := uuid.NewString(), uuid.NewString()
	insertProbeNode(t, ctx, s, scope.TenantID, node1, "http", true)
	insertProbeNode(t, ctx, s, scope.TenantID, node2, "socks5", true)
	repo := NewProbeRepository(s)

	if _, err := repo.UpdateNodeTier(ctx, scope, node2, "good", "promotion_window_met", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.EnsureSchedules(ctx, scope, 10); err != nil {
		t.Fatal(err)
	}
	setScheduleDue(t, ctx, s, scope.TenantID, node1)
	setScheduleDue(t, ctx, s, scope.TenantID, node2)
	if targets, err := repo.ClaimDue(ctx, scope, 1, 5*time.Minute); err != nil || len(targets) != 1 {
		t.Fatalf("claim for overview = %d, %v, want 1", len(targets), err)
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	l100, l300 := 100, 300
	recordProbe(t, ctx, repo, scope, ProbeResult{NodeID: node1, Level: 1, OK: true, LatencyMS: &l100, ProbedAt: now.Add(-3 * time.Minute)})
	recordProbe(t, ctx, repo, scope, ProbeResult{NodeID: node1, Level: 1, OK: false, ProbedAt: now.Add(-2 * time.Minute)})
	recordProbe(t, ctx, repo, scope, ProbeResult{NodeID: node1, Level: 1, OK: true, LatencyMS: &l300, ProbedAt: now.Add(-time.Minute)})

	overview, err := repo.Overview(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}

	tiers := map[string]int{}
	for _, tc := range overview.TierCounts {
		tiers[tc.Tier] = tc.Count
	}
	if tiers["probation"] != 1 || tiers["good"] != 1 || len(overview.TierCounts) != 2 {
		t.Fatalf("tier counts = %v, want probation=1 good=1", tiers)
	}
	states := map[string]int{}
	for _, sc := range overview.ScheduleStates {
		states[sc.State] = sc.Count
	}
	if states["pending"] != 1 || states["leased"] != 1 {
		t.Fatalf("schedule states = %v, want pending=1 leased=1", states)
	}
	if overview.DueCount != 1 {
		t.Fatalf("due count = %d, want 1", overview.DueCount)
	}
	if overview.Probes24h != 3 {
		t.Fatalf("24h probes = %d, want 3", overview.Probes24h)
	}
	if math.Abs(overview.SuccessRate24h-2.0/3.0) > 1e-9 {
		t.Fatalf("24h success rate = %v, want 2/3", overview.SuccessRate24h)
	}
	if overview.P95LatencyMS == nil || math.Abs(*overview.P95LatencyMS-290) > 0.5 {
		t.Fatalf("p95 latency = %v, want about 290", overview.P95LatencyMS)
	}
	if len(overview.RecentResults) != 3 {
		t.Fatalf("recent results = %d, want 3", len(overview.RecentResults))
	}
	if len(overview.RecentTransitions) != 1 {
		t.Fatalf("recent transitions = %d, want 1", len(overview.RecentTransitions))
	}
	if overview.RecentTransitions[0].FromTier != "probation" || overview.RecentTransitions[0].ToTier != "good" {
		t.Fatalf("recent transition = %+v", overview.RecentTransitions[0])
	}

	// Another tenant's probe data must not leak into this overview.
	other := newProbeTenant(t, ctx, s)
	otherNode := uuid.NewString()
	insertProbeNode(t, ctx, s, other.TenantID, otherNode, "trojan", true)
	lat := 999
	recordProbe(t, ctx, repo, other, ProbeResult{NodeID: otherNode, Level: 1, OK: true, LatencyMS: &lat, ProbedAt: time.Now().UTC()})
	otherOverview, err := repo.Overview(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	if otherOverview.Probes24h != 1 || len(otherOverview.RecentResults) != 1 {
		t.Fatalf("other tenant overview = %+v", otherOverview)
	}
	again, err := repo.Overview(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if again.Probes24h != 3 || len(again.RecentResults) != 3 {
		t.Fatalf("overview after other tenant write = probes %d results %d", again.Probes24h, len(again.RecentResults))
	}
}
