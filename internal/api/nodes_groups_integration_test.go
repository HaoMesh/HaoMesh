package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
)

func decodeNodeGroups(t *testing.T, body []byte) map[string]int64 {
	t.Helper()
	var groups struct {
		Groups []struct {
			Key   string `json:"key"`
			Count int64  `json:"count"`
		} `json:"groups"`
		Total int64 `json:"total"`
	}
	if err := json.Unmarshal(body, &groups); err != nil {
		t.Fatalf("decode node groups: %v\nbody=%s", err, body)
	}
	out := make(map[string]int64, len(groups.Groups))
	for _, group := range groups.Groups {
		out[group.Key] = group.Count
	}
	return out
}

func groupsTotal(t *testing.T, body []byte) int64 {
	t.Helper()
	var groups struct {
		Total int64 `json:"total"`
	}
	if err := json.Unmarshal(body, &groups); err != nil {
		t.Fatalf("decode node groups total: %v\nbody=%s", err, body)
	}
	return groups.Total
}

func groupMapEqual(got, want map[string]int64) bool {
	if len(got) != len(want) {
		return false
	}
	for key, count := range want {
		if got[key] != count {
			return false
		}
	}
	return true
}

// TestNodeGroupsAPIIntegration pins the groups endpoint counts, total,
// ordering, q composition and error codes against the shared sort fixture.
func TestNodeGroupsAPIIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()
	seedNodeListSortNodes(t, f)
	// A second tenant must not leak into any count.
	f.insertNode(t, testNodeInput{
		TenantID: f.otherTenantID, Server: "other-groups.example.com", DisplayName: "Other",
		Protocol: "vless", Tier: "core", TrustClass: "T1",
		MetricCountry: "JP", TagKeys: []string{"country:jp"},
	})

	want := map[string]map[string]int64{
		"tier": {
			"core": 1, "good": 1, "probation": 2, "flaky": 1, "dead": 1, "archived": 1,
		},
		"protocol": {
			"vless": 2, "vmess": 1, "trojan": 1, "ss": 1, "hysteria2": 1, "anytls": 1,
		},
		"trust":      {"T1": 3, "T2": 2, "T3": 1, "T4": 1},
		"visibility": {"private": 5, "public": 2},
		"source_category": {
			"paid_subscription": 2, "public_free": 2, "wild": 2, "unclassified": 1,
		},
		"enabled": {"true": 4, "false": 3},
		"country": {"JP": 2, "US": 2, "SG": 1, "": 2},
	}
	for dimension, counts := range want {
		rec := f.do(t, http.MethodGet, "/api/v1/nodes/groups?groupBy="+url.QueryEscape(dimension), f.tenantID, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("groups %s = %d: %s", dimension, rec.Code, rec.Body.String())
		}
		got := decodeNodeGroups(t, rec.Body.Bytes())
		if !groupMapEqual(got, counts) {
			t.Fatalf("groups %s = %+v, want %+v", dimension, got, counts)
		}
		if total := groupsTotal(t, rec.Body.Bytes()); total != 7 {
			t.Fatalf("groups %s total = %d, want 7", dimension, total)
		}
	}

	// Ordering is count DESC, key ASC.
	rec := f.do(t, http.MethodGet, "/api/v1/nodes/groups?groupBy=country", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("country groups = %d: %s", rec.Code, rec.Body.String())
	}
	var ordered struct {
		Groups []struct {
			Key   string `json:"key"`
			Count int64  `json:"count"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ordered); err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(ordered.Groups); i++ {
		prev, cur := ordered.Groups[i-1], ordered.Groups[i]
		if cur.Count > prev.Count || (cur.Count == prev.Count && cur.Key < prev.Key) {
			t.Fatalf("country groups out of order: %+v", ordered.Groups)
		}
	}

	// The facets endpoint must report the same country buckets as grouping.
	// Both read the maintained metric country, not country:* tags.
	rec = f.do(t, http.MethodGet, "/api/v1/nodes/facets", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("facets = %d: %s", rec.Code, rec.Body.String())
	}
	var facets struct {
		Country []struct {
			Value string `json:"value"`
			Count int64  `json:"count"`
		} `json:"country"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &facets); err != nil {
		t.Fatal(err)
	}
	countryFacets := make(map[string]int64, len(facets.Country))
	for _, bucket := range facets.Country {
		countryFacets[bucket.Value] = bucket.Count
	}
	if !groupMapEqual(countryFacets, want["country"]) {
		t.Fatalf("country facets = %+v, want %+v", countryFacets, want["country"])
	}
	// Every node falls into exactly one country bucket: the facet counts are
	// exhaustive (sum to the q total) and carry no duplicate bucket rows.
	if len(facets.Country) != len(want["country"]) {
		t.Fatalf("country facets have duplicate buckets: %+v", facets.Country)
	}
	var countrySum int64
	for _, bucket := range facets.Country {
		countrySum += bucket.Count
	}
	if countrySum != 7 {
		t.Fatalf("country facet counts sum to %d, want 7 (%+v)", countrySum, facets.Country)
	}

	// q=country follows the metric country too: only Delta's measured SG
	// matches; the country:sg tag on a JP node never leaks into the SG group.
	rec = f.do(t, http.MethodGet, "/api/v1/nodes/groups?groupBy=country&q=country:sg", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("country q groups = %d: %s", rec.Code, rec.Body.String())
	}
	if got := decodeNodeGroups(t, rec.Body.Bytes()); !groupMapEqual(got, map[string]int64{"SG": 1}) {
		t.Fatalf("country q groups = %+v", got)
	}
	if total := groupsTotal(t, rec.Body.Bytes()); total != 1 {
		t.Fatalf("country q groups total = %d, want 1", total)
	}

	rec = f.do(t, http.MethodGet, "/api/v1/nodes?q=country:sg&limit=500", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("country q list = %d: %s", rec.Code, rec.Body.String())
	}
	page := decodeNodeListPage(t, rec.Body.Bytes())
	if len(page.Nodes) != 1 || page.Nodes[0].Country != "SG" {
		t.Fatalf("country q rows = %+v", page.Nodes)
	}

	rec = f.do(t, http.MethodGet, "/api/v1/nodes?groupBy=country&group=SG&q=country:sg&limit=500", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("country q group list = %d: %s", rec.Code, rec.Body.String())
	}
	page = decodeNodeListPage(t, rec.Body.Bytes())
	if len(page.Nodes) != 1 || page.Nodes[0].Country != "SG" {
		t.Fatalf("country q group rows = %+v", page.Nodes)
	}

	// Country group values match case-insensitively; the canonical key is
	// uppercase because the metric stores ISO codes.
	rec = f.do(t, http.MethodGet, "/api/v1/nodes?groupBy=country&group=jp&limit=500", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("country lowercase group = %d: %s", rec.Code, rec.Body.String())
	}
	page = decodeNodeListPage(t, rec.Body.Bytes())
	if len(page.Nodes) != 2 {
		t.Fatalf("country jp rows = %d, want 2", len(page.Nodes))
	}
	for _, node := range page.Nodes {
		if node.Country != "JP" {
			t.Fatalf("country jp row %s country = %q", node.ID, node.Country)
		}
	}

	// q narrows the groups and total.
	rec = f.do(t, http.MethodGet, "/api/v1/nodes/groups?groupBy=tier&q=proto:vless", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("filtered groups = %d: %s", rec.Code, rec.Body.String())
	}
	got := decodeNodeGroups(t, rec.Body.Bytes())
	if !groupMapEqual(got, map[string]int64{"good": 1, "flaky": 1}) {
		t.Fatalf("filtered tier groups = %+v", got)
	}
	if total := groupsTotal(t, rec.Body.Bytes()); total != 2 {
		t.Fatalf("filtered groups total = %d, want 2", total)
	}

	for _, path := range []string{
		"/api/v1/nodes/groups",
		"/api/v1/nodes/groups?groupBy=bogus",
		"/api/v1/nodes/groups?groupBy=",
	} {
		rec := f.do(t, http.MethodGet, path, f.tenantID, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d: %s", path, rec.Code, rec.Body.String())
		}
		var body struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Code != "invalid_group_by" {
			t.Fatalf("%s code = %q, want invalid_group_by", path, body.Code)
		}
	}

	rec = f.do(t, http.MethodGet, "/api/v1/nodes/groups?groupBy=tier&q="+url.QueryEscape("("), f.tenantID, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid q = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != "invalid_query" {
		t.Fatalf("invalid q code = %q, want invalid_query", body.Code)
	}
}

// TestNodeListGroupFilterAPIIntegration pins the list groupBy/group contract:
// rows equal the counted group, keyset paging stays inside the group, total
// stays q-scoped, and invalid combinations return the documented 400 codes.
func TestNodeListGroupFilterAPIIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()
	seedNodeListSortNodes(t, f)

	rec := f.do(t, http.MethodGet, "/api/v1/nodes?groupBy=tier&group=probation&limit=500&total=1", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("group list = %d: %s", rec.Code, rec.Body.String())
	}
	page := decodeNodeListPage(t, rec.Body.Bytes())
	if len(page.Nodes) != 2 {
		t.Fatalf("probation rows = %d, want 2", len(page.Nodes))
	}
	for _, node := range page.Nodes {
		if node.Tier != "probation" {
			t.Fatalf("row %s tier = %q, want probation", node.ID, node.Tier)
		}
	}
	// total keeps its q-only meaning; per-group counts come from /nodes/groups.
	if page.Total == nil || *page.Total != 7 {
		t.Fatalf("group list total = %v, want q total 7", page.Total)
	}

	// Extra rows are never handed out: keyset page 2 stays inside vless.
	first := f.do(t, http.MethodGet, "/api/v1/nodes?groupBy=protocol&group=vless&sort=name&dir=asc&limit=1", f.tenantID, "")
	if first.Code != http.StatusOK {
		t.Fatalf("vless page 1 = %d: %s", first.Code, first.Body.String())
	}
	page = decodeNodeListPage(t, first.Body.Bytes())
	if len(page.Nodes) != 1 || page.Nodes[0].Protocol != "vless" || page.NextCursor == "" {
		t.Fatalf("vless page 1 = %+v", page)
	}
	second := f.do(t, http.MethodGet, "/api/v1/nodes?groupBy=protocol&group=vless&sort=name&dir=asc&limit=1&cursor="+url.QueryEscape(page.NextCursor), f.tenantID, "")
	if second.Code != http.StatusOK {
		t.Fatalf("vless page 2 = %d: %s", second.Code, second.Body.String())
	}
	page2 := decodeNodeListPage(t, second.Body.Bytes())
	if len(page2.Nodes) != 1 || page2.Nodes[0].Protocol != "vless" || page2.NextCursor != "" {
		t.Fatalf("vless page 2 = %+v", page2)
	}

	// The empty country group is the unknown-country bucket and only allowed
	// when explicitly supplied.
	rec = f.do(t, http.MethodGet, "/api/v1/nodes?groupBy=country&group=&limit=500", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("country unknown group = %d: %s", rec.Code, rec.Body.String())
	}
	page = decodeNodeListPage(t, rec.Body.Bytes())
	if len(page.Nodes) != 2 {
		t.Fatalf("country unknown rows = %d, want 2", len(page.Nodes))
	}
	for _, node := range page.Nodes {
		if node.Country != "" {
			t.Fatalf("unknown country row %s country = %q", node.ID, node.Country)
		}
	}

	// Unknown values are not errors; they simply match no rows.
	rec = f.do(t, http.MethodGet, "/api/v1/nodes?groupBy=tier&group=bogus&limit=500", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("unknown group = %d: %s", rec.Code, rec.Body.String())
	}
	page = decodeNodeListPage(t, rec.Body.Bytes())
	if len(page.Nodes) != 0 {
		t.Fatalf("unknown group rows = %d, want 0", len(page.Nodes))
	}

	// q composes with the group predicate.
	rec = f.do(t, http.MethodGet, "/api/v1/nodes?q=proto:vless&groupBy=tier&group=good&limit=500", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("q+group = %d: %s", rec.Code, rec.Body.String())
	}
	page = decodeNodeListPage(t, rec.Body.Bytes())
	if len(page.Nodes) != 1 || page.Nodes[0].Tier != "good" || page.Nodes[0].Protocol != "vless" {
		t.Fatalf("q+group rows = %+v", page.Nodes)
	}

	cases := []struct {
		path string
		code string
	}{
		{"/api/v1/nodes?groupBy=tier", "invalid_group"},
		{"/api/v1/nodes?group=tier", "invalid_group_by"},
		{"/api/v1/nodes?groupBy=bogus&group=x", "invalid_group_by"},
		{"/api/v1/nodes?groupBy=enabled&group=maybe", "invalid_group"},
		{"/api/v1/nodes?groupBy=tier&group=", "invalid_group"},
		// NUL and invalid UTF-8 are not valid group values; they must map to
		// 400 invalid_group rather than a cursor or database error.
		{"/api/v1/nodes?groupBy=tier&group=%00", "invalid_group"},
		{"/api/v1/nodes?groupBy=country&group=%00", "invalid_group"},
		{"/api/v1/nodes?groupBy=tier&group=%FF", "invalid_group"},
	}
	for _, tc := range cases {
		rec := f.do(t, http.MethodGet, tc.path, f.tenantID, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d: %s", tc.path, rec.Code, rec.Body.String())
		}
		var body struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Code != tc.code {
			t.Fatalf("%s code = %q, want %q", tc.path, body.Code, tc.code)
		}
	}

	// enabled accepts both canonical values.
	for _, value := range []string{"true", "false"} {
		rec := f.do(t, http.MethodGet, "/api/v1/nodes?groupBy=enabled&group="+value+"&limit=500", f.tenantID, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("enabled=%s = %d: %s", value, rec.Code, rec.Body.String())
		}
		page := decodeNodeListPage(t, rec.Body.Bytes())
		if len(page.Nodes) == 0 {
			t.Fatalf("enabled=%s returned no rows", value)
		}
		for _, node := range page.Nodes {
			if node.Enabled != (value == "true") {
				t.Fatalf("enabled=%s row %s enabled=%v", value, node.ID, node.Enabled)
			}
		}
	}
}
