package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"nodehub/internal/store"
)

// seedRangeFilterAPINodes inserts the same four-node P2-C fixture used by the
// store test, so list, stats, facets and export can be checked against one
// expected set.
//
//	A latency 10    score 10  unlocks 0  seen -1h   checked -30m
//	B latency 100   score 50  unlocks 2  seen -2h   checked -2h
//	C latency NULL  score 30  unlocks NULL seen -10d checked NULL
//	D latency 300   score 90  unlocks 5  seen -20d  checked -30h
func seedRangeFilterAPINodes(t *testing.T, f *nodesAPIFixture) map[string]string {
	t.Helper()
	now := time.Now().UTC()
	latency := func(v int) *int { return &v }
	unlock := func(v int) *int { return &v }
	seen := func(d time.Duration) time.Time { return now.Add(d) }
	checked := func(d time.Duration) *time.Time {
		v := now.Add(d)
		return &v
	}
	specs := []struct {
		label       string
		latency     *int
		score       float64
		unlockCount *int
		lastSeen    time.Time
		lastChecked *time.Time
	}{
		{"A", latency(10), 10, unlock(0), seen(-1 * time.Hour), checked(-30 * time.Minute)},
		{"B", latency(100), 50, unlock(2), seen(-2 * time.Hour), checked(-2 * time.Hour)},
		{"C", nil, 30, nil, seen(-10 * 24 * time.Hour), nil},
		{"D", latency(300), 90, unlock(5), seen(-20 * 24 * time.Hour), checked(-30 * time.Hour)},
	}
	ids := make(map[string]string, len(specs))
	for _, spec := range specs {
		ids[spec.label] = f.insertNode(t, testNodeInput{
			Server:              "range-" + spec.label + ".example.com",
			DisplayName:         "Range " + spec.label,
			Score:               spec.score,
			LastSeenAt:          spec.lastSeen,
			LastCheckedAt:       spec.lastChecked,
			MetricLatencyMS:     spec.latency,
			MetricUnlockGranted: spec.unlockCount,
		})
	}
	return ids
}

func apiNodeIDSet(page nodeListPage) map[string]bool {
	out := make(map[string]bool, len(page.Nodes))
	for _, n := range page.Nodes {
		out[n.ID] = true
	}
	return out
}

func TestNodeRangeFilterAPIIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()
	ids := seedRangeFilterAPINodes(t, f)

	cases := []struct {
		q    string
		want []string
	}{
		{"latency:>50", []string{ids["B"], ids["D"]}},
		{"latency:<100", []string{ids["A"]}}, // NULL never matches
		{"score:>=90", []string{ids["D"]}},
		{"score:<=30", []string{ids["A"], ids["C"]}},
		{"unlock_count:>=2", []string{ids["B"], ids["D"]}},
		{"unlock_count:>=0", []string{ids["A"], ids["B"], ids["D"]}},
		{"last_seen:>7d", []string{ids["A"], ids["B"]}},
		{"last_checked:<24h", []string{ids["D"]}},
		{"latency:>50 AND score:>=80", []string{ids["D"]}},
		{"last_seen:>2000-01-01", []string{ids["A"], ids["B"], ids["C"], ids["D"]}},
	}
	for _, tc := range cases {
		t.Run(tc.q, func(t *testing.T) {
			q := url.QueryEscape(tc.q)

			rec := f.do(t, http.MethodGet, "/api/v1/nodes?limit=100&q="+q, f.tenantID, "")
			if rec.Code != http.StatusOK {
				t.Fatalf("list = %d: %s", rec.Code, rec.Body.String())
			}
			page := decodeNodeListPage(t, rec.Body.Bytes())
			got := apiNodeIDSet(page)
			if len(got) != len(tc.want) {
				t.Fatalf("list returned %d nodes, want %d", len(got), len(tc.want))
			}
			for _, id := range tc.want {
				if !got[id] {
					t.Fatalf("list is missing node %s for %q", id, tc.q)
				}
			}

			rec = f.do(t, http.MethodGet, "/api/v1/nodes/stats?q="+q, f.tenantID, "")
			if rec.Code != http.StatusOK {
				t.Fatalf("stats = %d: %s", rec.Code, rec.Body.String())
			}
			var stats map[string]int64
			if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
				t.Fatalf("decode stats: %v", err)
			}
			if stats["total"] != int64(len(tc.want)) {
				t.Fatalf("stats total = %d, want %d", stats["total"], len(tc.want))
			}

			rec = f.do(t, http.MethodGet, "/api/v1/nodes/facets?q="+q, f.tenantID, "")
			if rec.Code != http.StatusOK {
				t.Fatalf("facets = %d: %s", rec.Code, rec.Body.String())
			}
			var facets store.NodeFacets
			if err := json.Unmarshal(rec.Body.Bytes(), &facets); err != nil {
				t.Fatalf("decode facets: %v", err)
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
}

func TestNodeRangeFilterInvalidAPIIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()
	seedRangeFilterAPINodes(t, f)

	for _, endpoint := range []string{
		"/api/v1/nodes",
		"/api/v1/nodes/stats",
		"/api/v1/nodes/facets",
	} {
		for _, q := range []string{
			"latency:200",                     // missing operator
			"latency:>-1",                     // negative
			"latency:>2147483648",             // int32 overflow
			"throughput:>9223372036854775808", // int64 overflow
			"last_seen:>7y",                   // invalid duration unit
			"last_seen:>2026-13-01",           // invalid date
			`score:>=80'--`,                   // injection attempt
		} {
			path := endpoint + "?q=" + url.QueryEscape(q)
			rec := f.do(t, http.MethodGet, path, f.tenantID, "")
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s = %d: %s", path, rec.Code, rec.Body.String())
			}
			var body struct {
				Code string `json:"code"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("%s body: %v", path, err)
			}
			if body.Code != "invalid_query" {
				t.Fatalf("%s code = %q, want invalid_query", path, body.Code)
			}
		}
	}
}
