package store

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// metricColumns is the maintained P2-A projection read directly from nodes.
type metricColumns struct {
	ProbeAt    *time.Time
	Latency    *int
	Level      *int
	Throughput *int64
	Country    *string
	ExitIP     *string
	Granted    *int
	Total      *int
	Rank       *int
}

func readMetricColumns(t *testing.T, s *Store, scope TenantScope, nodeID string) metricColumns {
	t.Helper()
	var m metricColumns
	if err := s.pool.QueryRow(context.Background(),
		`SELECT metric_probe_at, metric_latency_ms, metric_probe_level,
		        metric_throughput_bps, metric_country, metric_exit_ip,
		        metric_unlock_granted, metric_unlock_total, metric_unlock_rank
		 FROM nodes WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, nodeID).Scan(
		&m.ProbeAt, &m.Latency, &m.Level, &m.Throughput,
		&m.Country, &m.ExitIP, &m.Granted, &m.Total, &m.Rank); err != nil {
		t.Fatalf("read metric columns: %v", err)
	}
	return m
}

func insertMetricTestNode(t *testing.T, s *Store, scope TenantScope, server string) string {
	t.Helper()
	nodeID := uuid.NewString()
	if _, err := s.pool.Exec(context.Background(),
		`INSERT INTO nodes (id, tenant_id, identity_hash, protocol, server, port)
		 VALUES ($1,$2,$3,'vless',$4,443)`,
		nodeID, scope.TenantID, "metric-"+nodeID, server); err != nil {
		t.Fatalf("insert metric node: %v", err)
	}
	return nodeID
}

func (m metricColumns) String() string {
	probeAt := "<nil>"
	if m.ProbeAt != nil {
		probeAt = m.ProbeAt.UTC().Format(time.RFC3339Nano)
	}
	throughput := "<nil>"
	if m.Throughput != nil {
		throughput = fmt.Sprintf("%d", *m.Throughput)
	}
	return fmt.Sprintf("probeAt=%s latency=%d level=%d throughput=%s country=%q exitIp=%q granted=%d total=%d rank=%d",
		probeAt, intValue(m.Latency), intValue(m.Level), throughput,
		strValue(m.Country), strValue(m.ExitIP), intValue(m.Granted), intValue(m.Total), intValue(m.Rank))
}

func intValue(v *int) int {
	if v == nil {
		return -999999
	}
	return *v
}

func strValue(v *string) string {
	if v == nil {
		return "<nil>"
	}
	return *v
}

// TestProbeMaintainsMetricColumnsIntegration pins the probe-side maintenance
// contract: newest non-null value per field, no regression from an older
// out-of-order probe, and level always taken from the latency-carrying probe.
func TestProbeMaintainsMetricColumnsIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope, cleanup := newPoolTestTenant(t, s, "Probe metric columns")
	defer cleanup()

	nodeID := insertMetricTestNode(t, s, scope, "metric-probe.example.com")
	repo := NewProbeRepository(s)
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	latency := 100
	throughput := int64(1000)
	if err := repo.RecordProbeResult(ctx, scope, ProbeResult{
		NodeID: nodeID, Level: 1, OK: true, ProbedAt: base,
		LatencyMS: &latency, ThroughputBPS: &throughput,
		Country: "JP", ExitIP: "203.0.113.7",
	}); err != nil {
		t.Fatalf("record first probe: %v", err)
	}
	m := readMetricColumns(t, s, scope, nodeID)
	if intValue(m.Latency) != 100 || intValue(m.Level) != 1 || m.Throughput == nil || *m.Throughput != 1000 ||
		strValue(m.Country) != "JP" || strValue(m.ExitIP) != "203.0.113.7" ||
		m.ProbeAt == nil || !m.ProbeAt.Equal(base) {
		t.Fatalf("after first probe = %+v", m)
	}

	// A newer probe without latency/country/exit_ip updates only throughput and
	// the ordering fence; every empty field keeps its previous value.
	newer := base.Add(10 * time.Minute)
	throughput2 := int64(2000)
	if err := repo.RecordProbeResult(ctx, scope, ProbeResult{
		NodeID: nodeID, Level: 0, OK: true, ProbedAt: newer,
		ThroughputBPS: &throughput2,
	}); err != nil {
		t.Fatalf("record newer partial probe: %v", err)
	}
	m = readMetricColumns(t, s, scope, nodeID)
	if intValue(m.Latency) != 100 || intValue(m.Level) != 1 ||
		m.Throughput == nil || *m.Throughput != 2000 ||
		strValue(m.Country) != "JP" || strValue(m.ExitIP) != "203.0.113.7" ||
		m.ProbeAt == nil || !m.ProbeAt.Equal(newer) {
		t.Fatalf("after newer partial probe = %+v", m)
	}

	// An out-of-order older probe with all metric fields must change nothing,
	// including the ordering fence.
	olderLatency := 50
	olderThroughput := int64(500)
	if err := repo.RecordProbeResult(ctx, scope, ProbeResult{
		NodeID: nodeID, Level: 2, OK: true, ProbedAt: base.Add(-time.Hour),
		LatencyMS: &olderLatency, ThroughputBPS: &olderThroughput,
		Country: "US", ExitIP: "198.51.100.9",
	}); err != nil {
		t.Fatalf("record older probe: %v", err)
	}
	m = readMetricColumns(t, s, scope, nodeID)
	if intValue(m.Latency) != 100 || intValue(m.Level) != 1 ||
		m.Throughput == nil || *m.Throughput != 2000 ||
		strValue(m.Country) != "JP" || strValue(m.ExitIP) != "203.0.113.7" ||
		m.ProbeAt == nil || !m.ProbeAt.Equal(newer) {
		t.Fatalf("after out-of-order probe = %+v", m)
	}

	// A newer latency probe replaces latency and level together, while a NULL
	// throughput keeps the previous throughput and a country alone still
	// advances the fence.
	newest := newer.Add(10 * time.Minute)
	latency3 := 70
	if err := repo.RecordProbeResult(ctx, scope, ProbeResult{
		NodeID: nodeID, Level: 2, OK: true, ProbedAt: newest,
		LatencyMS: &latency3, Country: "SG",
	}); err != nil {
		t.Fatalf("record newest probe: %v", err)
	}
	m = readMetricColumns(t, s, scope, nodeID)
	if intValue(m.Latency) != 70 || intValue(m.Level) != 2 ||
		m.Throughput == nil || *m.Throughput != 2000 ||
		strValue(m.Country) != "SG" || strValue(m.ExitIP) != "203.0.113.7" ||
		m.ProbeAt == nil || !m.ProbeAt.Equal(newest) {
		t.Fatalf("after newest probe = %+v", m)
	}

	// The symmetric case: an exit_ip-only probe advances exit_ip but keeps the
	// previous country, latency and throughput.
	exitOnly := newest.Add(10 * time.Minute)
	if err := repo.RecordProbeResult(ctx, scope, ProbeResult{
		NodeID: nodeID, Level: 2, OK: true, ProbedAt: exitOnly,
		ExitIP: "198.51.100.8",
	}); err != nil {
		t.Fatalf("record exit-only probe: %v", err)
	}
	m = readMetricColumns(t, s, scope, nodeID)
	if intValue(m.Latency) != 70 || intValue(m.Level) != 2 ||
		m.Throughput == nil || *m.Throughput != 2000 ||
		strValue(m.Country) != "SG" || strValue(m.ExitIP) != "198.51.100.8" ||
		m.ProbeAt == nil || !m.ProbeAt.Equal(exitOnly) {
		t.Fatalf("after exit-only probe = %+v", m)
	}
}

// TestProbeNormalizesMetricCountryIntegration pins the write-side country
// canonicalization: the raw probe result keeps the reported casing, while the
// maintained metric_country projection stores UPPER(TRIM(country)). An empty or
// whitespace-only report is not a measurement: it must not clear the column or
// advance the ordering fence.
func TestProbeNormalizesMetricCountryIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope, cleanup := newPoolTestTenant(t, s, "Probe country normalization")
	defer cleanup()

	nodeID := insertMetricTestNode(t, s, scope, "country-normalize.example.com")
	repo := NewProbeRepository(s)
	base := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

	// Lowercase and padded source values land as one canonical uppercase code.
	if err := repo.RecordProbeResult(ctx, scope, ProbeResult{
		NodeID: nodeID, Level: 2, OK: true, ProbedAt: base, Country: " jp ",
	}); err != nil {
		t.Fatalf("record padded lowercase probe: %v", err)
	}
	m := readMetricColumns(t, s, scope, nodeID)
	if strValue(m.Country) != "JP" {
		t.Fatalf("metric_country = %q, want JP", strValue(m.Country))
	}
	if m.ProbeAt == nil || !m.ProbeAt.Equal(base) {
		t.Fatalf("metric_probe_at = %v, want %v", m.ProbeAt, base)
	}
	// The raw measurement stays verbatim for traceability.
	var raw string
	if err := s.pool.QueryRow(ctx,
		`SELECT country FROM probe_results
		 WHERE tenant_id=$1 AND node_id=$2
		 ORDER BY probed_at DESC, id DESC LIMIT 1`,
		scope.TenantID, nodeID).Scan(&raw); err != nil {
		t.Fatalf("read raw probe country: %v", err)
	}
	if raw != " jp " {
		t.Fatalf("raw probe country = %q, want %q", raw, " jp ")
	}

	// Empty and whitespace-only reports carry no measurement: they must not
	// clear the previous country or move the ordering fence.
	emptyAt := base.Add(time.Minute)
	if err := repo.RecordProbeResult(ctx, scope, ProbeResult{
		NodeID: nodeID, Level: 2, OK: true, ProbedAt: emptyAt, Country: "   ",
	}); err != nil {
		t.Fatalf("record whitespace probe: %v", err)
	}
	m = readMetricColumns(t, s, scope, nodeID)
	if strValue(m.Country) != "JP" || m.ProbeAt == nil || !m.ProbeAt.Equal(base) {
		t.Fatalf("whitespace country changed metrics = %+v", m)
	}

	// A later real measurement still replaces the previous country.
	newest := emptyAt.Add(time.Minute)
	if err := repo.RecordProbeResult(ctx, scope, ProbeResult{
		NodeID: nodeID, Level: 2, OK: true, ProbedAt: newest, Country: "us",
	}); err != nil {
		t.Fatalf("record newer lowercase probe: %v", err)
	}
	m = readMetricColumns(t, s, scope, nodeID)
	if strValue(m.Country) != "US" || m.ProbeAt == nil || !m.ProbeAt.Equal(newest) {
		t.Fatalf("canonical country = %+v, want US at %v", m, newest)
	}
}

func insertDoneInspection(t *testing.T, ctx context.Context, s *Store, repo *InspectionRepository, scope TenantScope, nodeID string, status string, results map[string]json.RawMessage) {
	t.Helper()
	created, err := repo.Create(ctx, scope, nodeID, []string{"ai_unlock"}, time.Minute)
	if err != nil {
		t.Fatalf("create inspection: %v", err)
	}
	if running, err := repo.MarkRunning(ctx, scope, created.ID, created.RunID); err != nil || !running {
		t.Fatalf("mark inspection running = %t, err = %v", running, err)
	}
	if _, err := repo.Complete(ctx, scope, created.ID, created.RunID, status, results); err != nil {
		t.Fatalf("complete inspection: %v", err)
	}
}

// TestInspectionMaintainsUnlockMetricIntegration pins the inspection-side
// maintenance contract: only a completed run with a parseable ai_unlock
// granted count moves the columns; failed runs and reports without ai_unlock
// keep the previous values (D-047 retained report semantics).
func TestInspectionMaintainsUnlockMetricIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope, cleanup := newDetectionTestTenant(t, s, "Inspection unlock metric")
	defer cleanup()

	nodeID := insertInspectionTestNode(t, s, scope)
	repo := NewInspectionRepository(s)

	insertDoneInspection(t, ctx, s, repo, scope, nodeID, InspectionStatusCompleted, map[string]json.RawMessage{
		"ai_unlock": json.RawMessage(`{"status":"ok","data":{"granted":3,"total":8}}`),
	})
	m := readMetricColumns(t, s, scope, nodeID)
	if intValue(m.Granted) != 3 || intValue(m.Total) != 8 || intValue(m.Rank) != 1 {
		t.Fatalf("after completed 3/8 = %+v", m)
	}

	insertDoneInspection(t, ctx, s, repo, scope, nodeID, InspectionStatusFailed, nil)
	m = readMetricColumns(t, s, scope, nodeID)
	if intValue(m.Granted) != 3 || intValue(m.Total) != 8 || intValue(m.Rank) != 1 {
		t.Fatalf("failed run changed unlock metric = %+v", m)
	}

	insertDoneInspection(t, ctx, s, repo, scope, nodeID, InspectionStatusCompleted, map[string]json.RawMessage{
		"geolocation": json.RawMessage(`{"status":"ok","data":{"city":"Tokyo"}}`),
	})
	m = readMetricColumns(t, s, scope, nodeID)
	if intValue(m.Granted) != 3 || intValue(m.Total) != 8 || intValue(m.Rank) != 1 {
		t.Fatalf("report without ai_unlock changed unlock metric = %+v", m)
	}

	insertDoneInspection(t, ctx, s, repo, scope, nodeID, InspectionStatusCompleted, map[string]json.RawMessage{
		"ai_unlock": json.RawMessage(`{"status":"ok","data":{"granted":0,"total":4}}`),
	})
	m = readMetricColumns(t, s, scope, nodeID)
	if intValue(m.Granted) != 0 || intValue(m.Total) != 4 || intValue(m.Rank) != 2 {
		t.Fatalf("after completed 0/4 = %+v", m)
	}

	insertDoneInspection(t, ctx, s, repo, scope, nodeID, InspectionStatusCompleted, map[string]json.RawMessage{
		"ai_unlock": json.RawMessage(`{"status":"ok","data":{"granted":4,"total":4}}`),
	})
	m = readMetricColumns(t, s, scope, nodeID)
	if intValue(m.Granted) != 4 || intValue(m.Total) != 4 || intValue(m.Rank) != 0 {
		t.Fatalf("after completed 4/4 = %+v", m)
	}

	// Numeric strings are accepted; an unknown total means partial, not
	// granted.
	insertDoneInspection(t, ctx, s, repo, scope, nodeID, InspectionStatusCompleted, map[string]json.RawMessage{
		"ai_unlock": json.RawMessage(`{"status":"ok","data":{"granted":"2"}}`),
	})
	m = readMetricColumns(t, s, scope, nodeID)
	if intValue(m.Granted) != 2 || m.Total != nil || intValue(m.Rank) != 1 {
		t.Fatalf("after completed granted=2 with unknown total = %+v", m)
	}

	// An unparseable granted count cannot contribute a rank and keeps the last
	// usable values.
	insertDoneInspection(t, ctx, s, repo, scope, nodeID, InspectionStatusCompleted, map[string]json.RawMessage{
		"ai_unlock": json.RawMessage(`{"status":"ok","data":{"granted":"oops","total":4}}`),
	})
	m = readMetricColumns(t, s, scope, nodeID)
	if intValue(m.Granted) != 2 || m.Total != nil || intValue(m.Rank) != 1 {
		t.Fatalf("unparseable granted changed unlock metric = %+v", m)
	}
}

// TestNodeListMetricSortIntegration exercises the five P2 return keys through
// SearchPage directly: both directions, stable id ties, keyset round-trip and
// NULLS LAST.
func TestNodeListMetricSortIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	scope, cleanup := newPoolTestTenant(t, s, "Node metric sort")
	defer cleanup()

	type metricNode struct {
		id         string
		latency    *int
		throughput *int64
		country    string
		granted    *int
		rank       *int
	}
	ptrInt := func(v int) *int { return &v }
	ptrInt64 := func(v int64) *int64 { return &v }

	nodes := []metricNode{
		{latency: ptrInt(10), throughput: ptrInt64(1000), country: "JP", granted: ptrInt(8), rank: ptrInt(0)},
		{latency: ptrInt(20), throughput: ptrInt64(2000), country: "US", granted: ptrInt(3), rank: ptrInt(1)},
		{latency: ptrInt(20), throughput: nil, country: "", granted: ptrInt(0), rank: ptrInt(2)},
		{latency: nil, throughput: ptrInt64(4000), country: "JP", granted: nil, rank: nil},
		{latency: ptrInt(50), throughput: nil, country: "", granted: ptrInt(8), rank: ptrInt(0)},
		{latency: nil, throughput: nil, country: "", granted: nil, rank: nil},
	}
	servers := []string{"a", "b", "c", "d", "e", "f"}
	for i := range nodes {
		nodes[i].id = insertMetricTestNode(t, s, scope, "metric-sort-"+servers[i]+".example.com")
		var country any
		if nodes[i].country != "" {
			country = nodes[i].country
		}
		if _, err := s.pool.Exec(ctx,
			`UPDATE nodes SET metric_latency_ms=$3, metric_probe_level=1,
			        metric_throughput_bps=$4, metric_country=$5,
			        metric_unlock_granted=$6, metric_unlock_rank=$7
			 WHERE tenant_id=$1 AND id=$2`,
			scope.TenantID, nodes[i].id, nodes[i].latency, nodes[i].throughput,
			country, nodes[i].granted, nodes[i].rank); err != nil {
			t.Fatalf("set metric columns: %v", err)
		}
	}

	cmpInt := func(a, b int) int {
		switch {
		case a < b:
			return -1
		case a > b:
			return 1
		default:
			return 0
		}
	}
	keyValue := func(n metricNode, key string) (isNull bool, cmp func(other metricNode) int) {
		switch key {
		case "latency":
			return n.latency == nil, func(o metricNode) int { return cmpInt(*n.latency, *o.latency) }
		case "throughput":
			return n.throughput == nil, func(o metricNode) int { return cmpInt(int(*n.throughput), int(*o.throughput)) }
		case "country":
			return n.country == "", func(o metricNode) int { return strings.Compare(n.country, o.country) }
		case "unlock":
			return n.rank == nil, func(o metricNode) int { return cmpInt(*n.rank, *o.rank) }
		case "unlock_count":
			return n.granted == nil, func(o metricNode) int { return cmpInt(*n.granted, *o.granted) }
		default:
			panic("unknown key " + key)
		}
	}
	expected := func(key, dir string) []string {
		ordered := append([]metricNode(nil), nodes...)
		sort.SliceStable(ordered, func(i, j int) bool {
			desc := dir == "desc"
			ai, ac := keyValue(ordered[i], key)
			aj, _ := keyValue(ordered[j], key)
			if ai != aj {
				return !ai
			}
			if !ai {
				c := ac(ordered[j])
				if desc {
					c = -c
				}
				if c != 0 {
					return c < 0
				}
			}
			c := strings.Compare(ordered[i].id, ordered[j].id)
			if desc {
				c = -c
			}
			return c < 0
		})
		ids := make([]string, 0, len(ordered))
		for _, n := range ordered {
			ids = append(ids, n.id)
		}
		return ids
	}

	repo := NewNodeRepository(s)
	for _, key := range []NodeSortKey{NodeSortLatency, NodeSortThroughput, NodeSortCountry, NodeSortUnlock, NodeSortUnlockCount} {
		for _, dir := range []NodeSortDir{NodeSortAsc, NodeSortDesc} {
			t.Run(string(key)+"_"+string(dir), func(t *testing.T) {
				want := expected(string(key), string(dir))
				var got []string
				cursor := ""
				for page := 0; page < 10; page++ {
					res, err := repo.SearchPage(ctx, scope, NodeSearchInput{
						Limit: 2, Sort: key, Dir: dir, Cursor: cursor,
					})
					if err != nil {
						t.Fatalf("page %d: %v", page, err)
					}
					for _, n := range res.Nodes {
						got = append(got, n.ID)
					}
					if res.NextCursor == "" {
						cursor = ""
						break
					}
					cursor = res.NextCursor
				}
				if cursor != "" {
					t.Fatal("pagination did not terminate")
				}
				if fmt.Sprint(got) != fmt.Sprint(want) {
					t.Fatalf("order = %v, want %v", got, want)
				}
			})
		}
	}
}
