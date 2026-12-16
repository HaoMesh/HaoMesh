package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// rangeTestNode is one row in the P2-C fixture. Label is only used to compute
// expected result sets independently of the database.
type rangeTestNode struct {
	Label       string
	ID          string
	Latency     *int
	Throughput  *int64
	Score       float64
	UnlockCount *int
	LastSeen    time.Time
	LastChecked *time.Time
}

func rangeTestIntPtr(v int) *int              { return &v }
func rangeTestInt64Ptr(v int64) *int64        { return &v }
func rangeTestTimePtr(t time.Time) *time.Time { return &t }

// insertRangeTestNodes creates the four-node fixture:
//
//	A latency 10    throughput 1000    score 10  unlocks 0  seen -1h   checked -30m
//	B latency 100   throughput 50000   score 50  unlocks 2  seen -2h   checked -2h
//	C latency NULL  throughput NULL    score 30  unlocks NULL seen -10d checked NULL
//	D latency 300   throughput 100000  score 90  unlocks 5  seen -20d  checked -30h
//
// C carries NULL metrics so every predicate must leave it out (NULL comparison
// is NULL, not true).
func insertRangeTestNodes(t *testing.T, s *Store, scope TenantScope, now time.Time) map[string]rangeTestNode {
	t.Helper()
	nodes := []rangeTestNode{
		{Label: "A", Latency: rangeTestIntPtr(10), Throughput: rangeTestInt64Ptr(1000), Score: 10,
			UnlockCount: rangeTestIntPtr(0), LastSeen: now.Add(-1 * time.Hour),
			LastChecked: rangeTestTimePtr(now.Add(-30 * time.Minute))},
		{Label: "B", Latency: rangeTestIntPtr(100), Throughput: rangeTestInt64Ptr(50_000), Score: 50,
			UnlockCount: rangeTestIntPtr(2), LastSeen: now.Add(-2 * time.Hour),
			LastChecked: rangeTestTimePtr(now.Add(-2 * time.Hour))},
		{Label: "C", Score: 30, LastSeen: now.Add(-10 * 24 * time.Hour)},
		{Label: "D", Latency: rangeTestIntPtr(300), Throughput: rangeTestInt64Ptr(100_000), Score: 90,
			UnlockCount: rangeTestIntPtr(5), LastSeen: now.Add(-20 * 24 * time.Hour),
			LastChecked: rangeTestTimePtr(now.Add(-30 * time.Hour))},
	}
	byLabel := make(map[string]rangeTestNode, len(nodes))
	for i := range nodes {
		n := &nodes[i]
		n.ID = uuid.NewString()
		server := fmt.Sprintf("range-%s.example.com", strings.ToLower(n.Label))
		if _, err := s.pool.Exec(context.Background(),
			`INSERT INTO nodes
			 (id, tenant_id, identity_hash, protocol, server, port, display_name, sort_name,
			  visibility, trust_class, tier, score, enabled, last_seen_at, last_checked_at,
			  tag_keys, source_category, metric_latency_ms, metric_throughput_bps,
			  metric_unlock_granted)
			 VALUES ($1,$2,$3,'vless',$4,443,$5,$5,'private','T1','good',$6,true,$7,$8,
			         ARRAY[]::text[],'unclassified',$9,$10,$11)`,
			n.ID, scope.TenantID, "range-"+n.ID, server, "Range "+n.Label,
			n.Score, n.LastSeen, n.LastChecked, n.Latency, n.Throughput, n.UnlockCount); err != nil {
			t.Fatalf("insert range node %s: %v", n.Label, err)
		}
		byLabel[n.Label] = *n
	}
	return byLabel
}

func nodeIDSet(nodes []Node) map[string]bool {
	out := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		out[n.ID] = true
	}
	return out
}

func containsID(ids []string, want string) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

// TestNodeRangeFilterIntegration exercises the shared q filter on the list,
// stats and facets paths with numeric and time comparisons, including NULL
// metrics and relative time.
func TestNodeRangeFilterIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	scope, cleanup := newPoolTestTenant(t, s, "Node range filter")
	defer cleanup()

	now := time.Now().UTC()
	byLabel := insertRangeTestNodes(t, s, scope, now)
	repo := NewNodeRepository(s)

	rfcCutoff := now.Add(-3 * time.Hour).Format(time.RFC3339)
	cases := []struct {
		q    string
		want []string
	}{
		{"latency:>50", []string{"B", "D"}},
		{"latency:<=100", []string{"A", "B"}},
		{"latency:=100", []string{"B"}},
		{"latency:<100", []string{"A"}}, // NULL latency never matches
		{"throughput:<10000", []string{"A"}},
		{"throughput:>=100000", []string{"D"}},
		{"score:<=30", []string{"A", "C"}},
		{"score:>=90", []string{"D"}},
		{"score:>30", []string{"B", "D"}},
		{"unlock_count:>=2", []string{"B", "D"}},
		{"unlock_count:>=0", []string{"A", "B", "D"}}, // NULL unlock count never matches
		{"last_seen:>7d", []string{"A", "B"}},
		{"last_seen:<7d", []string{"C", "D"}},
		{"last_seen:>30d", []string{"A", "B", "C", "D"}},
		{"last_seen:<30d", nil},
		{"last_checked:<24h", []string{"D"}}, // checked more than 24h ago; C is NULL
		{"last_checked:>24h", []string{"A", "B"}},
		{"last_seen:>2000-01-01", []string{"A", "B", "C", "D"}},
		{"last_seen:>2999-01-01", nil},
		{"last_seen:>" + rfcCutoff, []string{"A", "B"}},
		{"latency:>50 AND score:>=80", []string{"D"}},
		{"LATENCY:>50", []string{"B", "D"}},
		{"latency:>50 OR unlock_count:=0", []string{"A", "B", "D"}},
	}

	for _, tc := range cases {
		t.Run(tc.q, func(t *testing.T) {
			page, err := repo.SearchPage(ctx, scope, NodeSearchInput{Query: tc.q, Limit: 100})
			if err != nil {
				t.Fatalf("SearchPage: %v", err)
			}
			got := nodeIDSet(page.Nodes)
			if len(got) != len(tc.want) {
				t.Fatalf("list returned %d nodes, want %d (%v)", len(got), len(tc.want), tc.want)
			}
			for _, label := range tc.want {
				if !got[byLabel[label].ID] {
					t.Fatalf("list is missing node %s for %q", label, tc.q)
				}
			}

			stats, err := repo.Stats(ctx, scope, tc.q)
			if err != nil {
				t.Fatalf("Stats: %v", err)
			}
			if stats.Total != int64(len(tc.want)) {
				t.Fatalf("stats total = %d, want %d", stats.Total, len(tc.want))
			}

			facets, err := repo.Facets(ctx, scope, tc.q)
			if err != nil {
				t.Fatalf("Facets: %v", err)
			}
			var protocolTotal int64
			for _, bucket := range facets.Protocol {
				protocolTotal += bucket.Count
			}
			if protocolTotal != int64(len(tc.want)) {
				t.Fatalf("facet protocol total = %d, want %d", protocolTotal, len(tc.want))
			}
		})
	}

	// Detection scope compiles through the same query.Build predicate.
	scoped, err := NewDetectionPlanRepository(s).ResolveNodes(ctx, scope, "latency:>50")
	if err != nil {
		t.Fatalf("ResolveNodes: %v", err)
	}
	if len(scoped) != 2 || !containsID(scoped, byLabel["B"].ID) || !containsID(scoped, byLabel["D"].ID) {
		t.Fatalf("detection scope = %v, want nodes B and D", scoped)
	}
}

// TestNodeRangeFilterInvalidIntegration pins that every malformed range term
// is reported as ErrInvalidQuery (API 400 invalid_query), not a SQL cast error.
func TestNodeRangeFilterInvalidIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope, cleanup := newPoolTestTenant(t, s, "Node range filter invalid")
	defer cleanup()
	insertRangeTestNodes(t, s, scope, time.Now().UTC())
	repo := NewNodeRepository(s)

	for _, q := range []string{
		"latency:200", "latency:>-1", "latency:>2147483648",
		"throughput:>9223372036854775808", "score:=8.5",
		"last_seen:>7y", "last_seen:>2026-13-01",
		`latency:>200;DROP TABLE nodes`, `score:>=80'--`,
	} {
		if _, err := repo.SearchPage(ctx, scope, NodeSearchInput{Query: q, Limit: 10}); !errors.Is(err, ErrInvalidQuery) {
			t.Fatalf("SearchPage(%q) error = %v, want ErrInvalidQuery", q, err)
		}
		if _, err := repo.Stats(ctx, scope, q); !errors.Is(err, ErrInvalidQuery) {
			t.Fatalf("Stats(%q) error = %v, want ErrInvalidQuery", q, err)
		}
		if _, err := repo.Facets(ctx, scope, q); !errors.Is(err, ErrInvalidQuery) {
			t.Fatalf("Facets(%q) error = %v, want ErrInvalidQuery", q, err)
		}
	}
}

// TestNodeRangeFilterPlanIntegration records the plan for a combined range
// predicate. No new index is required by P2-C; the point is that the compiled
// predicate filters on the maintained columns and executes cleanly.
func TestNodeRangeFilterPlanIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope, cleanup := newPoolTestTenant(t, s, "Node range filter plan")
	defer cleanup()
	insertRangeTestNodes(t, s, scope, time.Now().UTC())

	where, qArgs, err := buildNodeWhere("latency:>50 AND last_seen:>7d AND unlock_count:>=2", "", "")
	if err != nil {
		t.Fatal(err)
	}
	args := append([]any{scope.TenantID}, qArgs...)
	rows, err := s.pool.Query(ctx, `EXPLAIN (FORMAT TEXT) SELECT count(*) FROM nodes n WHERE `+where, args...)
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatalf("scan plan: %v", err)
		}
		plan.WriteString(line)
		plan.WriteByte('\n')
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("plan rows: %v", err)
	}
	text := plan.String()
	t.Logf("range filter plan:\n%s", text)
	for _, column := range []string{"metric_latency_ms", "last_seen_at", "metric_unlock_granted"} {
		if !strings.Contains(text, column) {
			t.Fatalf("plan does not filter on %s:\n%s", column, text)
		}
	}
}
