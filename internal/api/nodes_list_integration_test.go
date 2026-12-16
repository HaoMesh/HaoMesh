package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"

	"nodehub/internal/store"
)

// nodeListTestNode mirrors the columns and maintained list keys used by the
// sort tests so the expected order can be computed independently of the SQL.
type nodeListTestNode struct {
	ID                  string
	Server              string
	Port                int
	Protocol            string
	TrustClass          string
	Tier                string
	SourceCategory      string
	DisplayName         string
	SortName            string
	Score               float64
	Enabled             bool
	LastSeenAt          time.Time
	LastProbeOK         *bool
	LastProbeAt         *time.Time
	LastCheckedAt       *time.Time
	MetricLatencyMS     *int
	MetricThroughputBPS *int64
	MetricCountry       string
	MetricUnlockGranted *int
	MetricUnlockRank    *int
}

func nodeListTimePtr(t time.Time) *time.Time { return &t }
func nodeListIntPtr(v int) *int              { return &v }
func nodeListInt64Ptr(v int64) *int64        { return &v }

// seedNodeListSortNodes inserts the shared 7-node fixture:
//
//	A  vless      T1 good      10 enabled  healthy       paid          Alpha   alias "Zulu alias"
//	B  vmess      T2 core      20 disabled failed        public_free   Bravo   source name "Bravo source"
//	C  trojan     T3 probation 20 enabled  pending       wild          Charlie display fallback
//	D  ss         T4 dead       5 disabled pending       unclassified  ""      no name
//	E  hysteria2  T1 archived   0 enabled  healthy       paid          Delta   (public)
//	F  vless      T1 flaky     10 enabled  failed        wild          Echo
//	G  anytls     T2 probation 15 disabled noConclusion  public_free   Foxtrot
//
// The name column exercises alias -> source name -> displayName fallback. The
// endpoint column is (server, port); servers differ and ports tie. Scores,
// protocol vless, trust T1, tier probation, last_seen, last_checked and several
// other keys contain ties so the id tiebreaker and keyset cursor are exercised.
// C and D are never probed; G is probed without a verdict.
func seedNodeListSortNodes(t *testing.T, f *nodesAPIFixture) []nodeListTestNode {
	t.Helper()
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	healthy := true
	failed := false
	zuluAlias := "Zulu alias"

	specs := []struct {
		protocol    string
		trust       string
		tier        string
		score       float64
		enabled     bool
		seen        time.Duration
		probeOK     *bool
		probeAt     *time.Duration
		checked     *time.Duration
		visibility  string
		category    string
		displayName string
		alias       *string
		sourceName  string
		tags        []string
		latency     *int
		throughput  *int64
		country     string
		granted     *int
		rank        *int
	}{
		{
			protocol: "vless", trust: "T1", tier: "good", score: 10, enabled: true,
			seen: -1 * time.Hour, probeOK: &healthy, probeAt: durationPtr(-10 * time.Minute),
			checked: durationPtr(-5 * time.Minute), visibility: "private",
			category: store.SourceCategoryPaidSubscription, displayName: "Alpha",
			alias: &zuluAlias, sourceName: "Alpha source",
			tags:    []string{"country:jp", "proto:vless"},
			latency: nodeListIntPtr(40), throughput: nodeListInt64Ptr(20_000_000), country: "JP",
			granted: nodeListIntPtr(8), rank: nodeListIntPtr(0),
		},
		{
			protocol: "vmess", trust: "T2", tier: "core", score: 20, enabled: false,
			seen: -2 * time.Hour, probeOK: &failed, probeAt: durationPtr(-20 * time.Minute),
			checked: durationPtr(-20 * time.Minute), visibility: "public",
			category: store.SourceCategoryPublicFree, displayName: "Bravo", sourceName: "Bravo source",
			tags:    []string{"country:us"},
			latency: nodeListIntPtr(10), throughput: nodeListInt64Ptr(50_000_000), country: "US",
			granted: nodeListIntPtr(0), rank: nodeListIntPtr(2),
		},
		{
			protocol: "trojan", trust: "T3", tier: "probation", score: 20, enabled: true,
			seen: -2 * time.Hour, checked: durationPtr(-20 * time.Minute), visibility: "private",
			category: store.SourceCategoryWild, displayName: "Charlie",
			tags: []string{"country:jp"},
		},
		{
			protocol: "ss", trust: "T4", tier: "dead", score: 5, enabled: false,
			seen: -3 * time.Hour, visibility: "private",
			category: store.SourceCategoryUnclassified,
			latency:  nodeListIntPtr(80), country: "SG", granted: nodeListIntPtr(3), rank: nodeListIntPtr(1),
		},
		{
			protocol: "hysteria2", trust: "T1", tier: "archived", score: 0, enabled: true,
			seen: -4 * time.Hour, probeOK: &healthy, probeAt: durationPtr(-40 * time.Minute),
			checked: durationPtr(-30 * time.Minute), visibility: "public",
			category: store.SourceCategoryPaidSubscription, displayName: "Delta",
			tags:       []string{"country:sg"},
			throughput: nodeListInt64Ptr(10_000_000), country: "JP",
			granted: nodeListIntPtr(8), rank: nodeListIntPtr(0),
		},
		{
			protocol: "vless", trust: "T1", tier: "flaky", score: 10, enabled: true,
			seen: -5 * time.Hour, probeOK: &failed, probeAt: durationPtr(-50 * time.Minute),
			checked: durationPtr(-50 * time.Minute), visibility: "private",
			category: store.SourceCategoryWild, displayName: "Echo",
			latency: nodeListIntPtr(40), throughput: nodeListInt64Ptr(30_000_000), country: "US",
			granted: nodeListIntPtr(0), rank: nodeListIntPtr(2),
		},
		{
			protocol: "anytls", trust: "T2", tier: "probation", score: 15, enabled: false,
			seen: -6 * time.Hour, probeAt: durationPtr(-70 * time.Minute),
			checked: durationPtr(-60 * time.Minute), visibility: "private",
			category: store.SourceCategoryPublicFree, displayName: "Foxtrot",
			tags:    []string{"country:jp"},
			latency: nodeListIntPtr(60), granted: nodeListIntPtr(5), rank: nodeListIntPtr(1),
		},
	}
	nodes := make([]nodeListTestNode, 0, len(specs))
	for i, spec := range specs {
		var probeAt, checked *time.Time
		if spec.probeAt != nil {
			probeAt = nodeListTimePtr(base.Add(*spec.probeAt))
		}
		if spec.checked != nil {
			checked = nodeListTimePtr(base.Add(*spec.checked))
		}
		seen := base.Add(spec.seen)
		server := fmt.Sprintf("sort-%d.example.com", i)
		sortName := spec.displayName
		switch {
		case spec.alias != nil:
			sortName = *spec.alias
		case spec.sourceName != "":
			sortName = spec.sourceName
		}
		id := f.insertNode(t, testNodeInput{
			Server:              server,
			DisplayName:         spec.displayName,
			Alias:               spec.alias,
			SortName:            sortName,
			Protocol:            spec.protocol,
			TrustClass:          spec.trust,
			Tier:                spec.tier,
			Score:               spec.score,
			Enabled:             spec.enabled,
			LastSeenAt:          seen,
			Visibility:          spec.visibility,
			Category:            spec.category,
			TagKeys:             spec.tags,
			LastProbeOK:         spec.probeOK,
			LastProbeAt:         probeAt,
			LastCheckedAt:       checked,
			MetricLatencyMS:     spec.latency,
			MetricThroughputBPS: spec.throughput,
			MetricCountry:       spec.country,
			MetricUnlockGranted: spec.granted,
			MetricUnlockRank:    spec.rank,
		})
		nodes = append(nodes, nodeListTestNode{
			ID:                  id,
			Server:              server,
			Port:                443,
			Protocol:            spec.protocol,
			TrustClass:          spec.trust,
			Tier:                spec.tier,
			SourceCategory:      spec.category,
			DisplayName:         spec.displayName,
			SortName:            sortName,
			Score:               spec.score,
			Enabled:             spec.enabled,
			LastSeenAt:          seen,
			LastProbeOK:         spec.probeOK,
			LastProbeAt:         probeAt,
			LastCheckedAt:       checked,
			MetricLatencyMS:     spec.latency,
			MetricThroughputBPS: spec.throughput,
			MetricCountry:       spec.country,
			MetricUnlockGranted: spec.granted,
			MetricUnlockRank:    spec.rank,
		})
	}
	return nodes
}

func durationPtr(d time.Duration) *time.Duration { return &d }

// nodeKeyNull reports whether the sort key is NULL for a test node. The
// last_checked and P2 metric keys are nullable; other keys always have a value
// (reachability uses the semantic rank 0/1/2).
func nodeKeyNull(n nodeListTestNode, key string) bool {
	switch key {
	case "last_checked":
		return n.LastCheckedAt == nil
	case "latency":
		return n.MetricLatencyMS == nil
	case "throughput":
		return n.MetricThroughputBPS == nil
	case "country":
		return n.MetricCountry == ""
	case "unlock":
		return n.MetricUnlockRank == nil
	case "unlock_count":
		return n.MetricUnlockGranted == nil
	default:
		return false
	}
}

func nodeKeyCompare(a, b nodeListTestNode, key string) int {
	cmpInt := func(x, y int) int {
		switch {
		case x < y:
			return -1
		case x > y:
			return 1
		default:
			return 0
		}
	}
	switch key {
	case "last_seen":
		return a.LastSeenAt.Compare(b.LastSeenAt)
	case "score":
		switch {
		case a.Score < b.Score:
			return -1
		case a.Score > b.Score:
			return 1
		default:
			return 0
		}
	case "tier":
		// Same rank as the frontend TIER_RANK map: core < good < probation <
		// flaky < dead < archived.
		return cmpInt(tierRank(a.Tier), tierRank(b.Tier))
	case "trust":
		return strings.Compare(a.TrustClass, b.TrustClass)
	case "protocol":
		return strings.Compare(a.Protocol, b.Protocol)
	case "name":
		// Maintained sort_name: alias, then primary source name, then display.
		return strings.Compare(a.SortName, b.SortName)
	case "endpoint":
		if c := strings.Compare(a.Server, b.Server); c != 0 {
			return c
		}
		return cmpInt(a.Port, b.Port)
	case "enabled":
		switch {
		case a.Enabled == b.Enabled:
			return 0
		case !a.Enabled:
			return -1
		default:
			return 1
		}
	case "reachability":
		// Frontend rank: reachable (0) < unknown (1) < unreachable (2).
		return cmpInt(reachabilityRank(a.LastProbeOK), reachabilityRank(b.LastProbeOK))
	case "last_checked":
		return a.LastCheckedAt.Compare(*b.LastCheckedAt)
	case "source_category":
		return strings.Compare(a.SourceCategory, b.SourceCategory)
	case "latency":
		return cmpInt(*a.MetricLatencyMS, *b.MetricLatencyMS)
	case "throughput":
		switch {
		case *a.MetricThroughputBPS < *b.MetricThroughputBPS:
			return -1
		case *a.MetricThroughputBPS > *b.MetricThroughputBPS:
			return 1
		default:
			return 0
		}
	case "country":
		return strings.Compare(a.MetricCountry, b.MetricCountry)
	case "unlock":
		return cmpInt(*a.MetricUnlockRank, *b.MetricUnlockRank)
	case "unlock_count":
		return cmpInt(*a.MetricUnlockGranted, *b.MetricUnlockGranted)
	default:
		panic("unknown sort key " + key)
	}
}

func tierRank(tier string) int {
	switch tier {
	case "core":
		return 0
	case "good":
		return 1
	case "probation":
		return 2
	case "flaky":
		return 3
	case "dead":
		return 4
	case "archived":
		return 5
	default:
		return 6
	}
}

func reachabilityRank(ok *bool) int {
	switch {
	case ok == nil:
		return 1
	case *ok:
		return 0
	default:
		return 2
	}
}

// nodeSortLess implements the store contract: NULLS LAST in both directions,
// direction applies to non-null values, and id is the stable tiebreaker with
// the same direction.
func nodeSortLess(a, b nodeListTestNode, key, dir string) bool {
	desc := dir == "desc"
	aNull, bNull := nodeKeyNull(a, key), nodeKeyNull(b, key)
	if aNull != bNull {
		return !aNull // null sorts after every non-null value
	}
	if !aNull {
		cmp := nodeKeyCompare(a, b, key)
		if desc {
			cmp = -cmp
		}
		if cmp != 0 {
			return cmp < 0
		}
	}
	cmp := strings.Compare(a.ID, b.ID)
	if desc {
		cmp = -cmp
	}
	return cmp < 0
}

func expectedNodeListIDs(nodes []nodeListTestNode, key, dir string) []string {
	ordered := append([]nodeListTestNode(nil), nodes...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return nodeSortLess(ordered[i], ordered[j], key, dir)
	})
	ids := make([]string, 0, len(ordered))
	for _, n := range ordered {
		ids = append(ids, n.ID)
	}
	return ids
}

type nodeListPage struct {
	Nodes      []nodeResponse `json:"nodes"`
	NextCursor string         `json:"nextCursor"`
	Total      *int64         `json:"total"`
}

func decodeNodeListPage(t *testing.T, body []byte) nodeListPage {
	t.Helper()
	var page nodeListPage
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatalf("decode node list page: %v\nbody=%s", err, body)
	}
	return page
}

func TestNodeListSortKeysetCursorIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()
	nodes := seedNodeListSortNodes(t, f)

	keys := []string{
		"last_seen", "score", "tier", "trust", "protocol",
		"name", "enabled", "reachability", "last_checked", "source_category",
		"endpoint", "latency", "throughput", "country", "unlock", "unlock_count",
	}
	for _, key := range keys {
		for _, dir := range []string{"asc", "desc"} {
			t.Run(key+"_"+dir, func(t *testing.T) {
				want := expectedNodeListIDs(nodes, key, dir)
				var got []string
				cursor := ""
				for page := 0; page < 10; page++ {
					path := fmt.Sprintf("/api/v1/nodes?sort=%s&dir=%s&limit=2&total=1", key, dir)
					if cursor != "" {
						path += "&cursor=" + url.QueryEscape(cursor)
					}
					rec := f.do(t, http.MethodGet, path, f.tenantID, "")
					if rec.Code != http.StatusOK {
						t.Fatalf("page %d = %d: %s", page, rec.Code, rec.Body.String())
					}
					body := decodeNodeListPage(t, rec.Body.Bytes())
					if body.Total == nil || *body.Total != int64(len(nodes)) {
						t.Fatalf("page %d total = %v, want %d", page, body.Total, len(nodes))
					}
					for _, node := range body.Nodes {
						got = append(got, node.ID)
					}
					if body.NextCursor == "" {
						cursor = ""
						break
					}
					cursor = body.NextCursor
				}
				if cursor != "" {
					t.Fatalf("pagination did not terminate")
				}
				if len(got) != len(want) {
					t.Fatalf("got %d ids, want %d\ngot=%v\nwant=%v", len(got), len(want), got, want)
				}
				for i := range want {
					if got[i] != want[i] {
						t.Fatalf("order mismatch at %d\ngot=%v\nwant=%v", i, got, want)
					}
				}
			})
		}
	}
}

func TestNodeListLegacyCursorIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()
	nodes := seedNodeListSortNodes(t, f)

	want := expectedNodeListIDs(nodes, "last_seen", "desc")
	// The pre-D-049 cursor was base64("<RFC3339Nano>|<uuid>") and always meant
	// last_seen DESC, id DESC. Take the third row as the cursor position.
	var anchor nodeListTestNode
	for _, n := range nodes {
		if n.ID == want[2] {
			anchor = n
			break
		}
	}
	raw := anchor.LastSeenAt.UTC().Format(time.RFC3339Nano) + "|" + anchor.ID
	legacy := base64.RawURLEncoding.EncodeToString([]byte(raw))

	rec := f.do(t, http.MethodGet, "/api/v1/nodes?limit=50&cursor="+url.QueryEscape(legacy), f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("legacy cursor = %d: %s", rec.Code, rec.Body.String())
	}
	page := decodeNodeListPage(t, rec.Body.Bytes())
	var got []string
	for _, n := range page.Nodes {
		got = append(got, n.ID)
	}
	if len(got) != len(want)-3 {
		t.Fatalf("legacy page = %v, want %v", got, want[3:])
	}
	for i := range got {
		if got[i] != want[3+i] {
			t.Fatalf("legacy order = %v, want %v", got, want[3:])
		}
	}

	// A legacy cursor carries no sort key, so any non-default ordering must
	// reject it instead of silently misreading the position.
	rec = f.do(t, http.MethodGet, "/api/v1/nodes?limit=50&sort=score&cursor="+url.QueryEscape(legacy), f.tenantID, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("legacy cursor with sort=score = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestNodeListInvalidSortDirCursorIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()
	seedNodeListSortNodes(t, f)

	decodeCode := func(t *testing.T, rec *httptest.ResponseRecorder) string {
		t.Helper()
		var body struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode error body: %v\nbody=%s", err, rec.Body.String())
		}
		return body.Code
	}

	cases := []struct {
		path string
		code string
	}{
		{"/api/v1/nodes?sort=bogus", "invalid_sort"},
		{"/api/v1/nodes?dir=up", "invalid_dir"},
		{"/api/v1/nodes?cursor=not-a-cursor", "invalid_cursor"},
	}
	for _, tc := range cases {
		rec := f.do(t, http.MethodGet, tc.path, f.tenantID, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d: %s", tc.path, rec.Code, rec.Body.String())
		}
		if got := decodeCode(t, rec); got != tc.code {
			t.Fatalf("%s code = %q, want %q", tc.path, got, tc.code)
		}
	}

	rec := f.do(t, http.MethodGet, "/api/v1/nodes?sort=score&dir=desc&limit=2", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("seed page = %d: %s", rec.Code, rec.Body.String())
	}
	cursor := decodeNodeListPage(t, rec.Body.Bytes()).NextCursor
	if cursor == "" {
		t.Fatal("seed page cursor missing")
	}
	for _, path := range []string{
		"/api/v1/nodes?sort=name&dir=desc&cursor=" + url.QueryEscape(cursor),
		"/api/v1/nodes?sort=score&dir=asc&cursor=" + url.QueryEscape(cursor),
	} {
		rec := f.do(t, http.MethodGet, path, f.tenantID, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d: %s", path, rec.Code, rec.Body.String())
		}
		if got := decodeCode(t, rec); got != "invalid_cursor" {
			t.Fatalf("%s code = %q, want invalid_cursor", path, got)
		}
	}
}

// rawNodeCursor builds a cursor body directly, used to feed deliberately
// non-canonical keys past the encoder and into the decoder.
func rawNodeCursor(t *testing.T, sortKey, dir string, key any, id string) string {
	t.Helper()
	keyJSON, err := json.Marshal(key)
	if err != nil {
		t.Fatalf("marshal cursor key: %v", err)
	}
	raw, err := json.Marshal(map[string]any{
		"s": sortKey, "d": dir, "k": json.RawMessage(keyJSON), "i": id,
	})
	if err != nil {
		t.Fatalf("marshal cursor: %v", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// TestNodeListCursorHardeningIntegration pins the canonical cursor contract:
// only canonical UUIDs, canonical decimal numbers and NUL-free text keys are
// accepted; everything else is 400 invalid_cursor, never 500. NUL is the only
// byte PostgreSQL text cannot store, so it is the only text character the
// decoder rejects.
func TestNodeListCursorHardeningIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()
	nodes := seedNodeListSortNodes(t, f)
	id := nodes[0].ID
	// Use a UUID whose uppercase form differs from its canonical form so the
	// canonical check is deterministic.
	nonCanonicalID := "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE"

	cases := []struct {
		name string
		sort string
		dir  string
		key  any
		id   string
	}{
		{"upper_uuid", "score", "desc", "10", nonCanonicalID},
		{"urn_uuid", "score", "desc", "10", "urn:uuid:" + id},
		{"braced_uuid", "score", "desc", "10", "{" + id + "}"},
		{"hex_float", "score", "desc", "0x1p+3", id},
		{"nan", "score", "desc", "NaN", id},
		{"inf", "score", "desc", "Inf", id},
		{"overflow", "score", "desc", "1e9999", id},
		{"underflow", "score", "desc", "1e-9999", id},
		{"leading_plus", "score", "desc", "+1", id},
		{"trailing_dot", "score", "desc", "1.", id},
		{"leading_dot", "score", "desc", ".5", id},
		{"nul_text", "name", "asc", "bad\x00name", id},
		{"tier_text_old_shape", "tier", "asc", "core", id},
		{"reachability_bool_old_shape", "reachability", "asc", true, id},
		{"endpoint_port_zero", "endpoint", "asc", map[string]any{"server": "a", "port": 0}, id},
		{"endpoint_port_high", "endpoint", "asc", map[string]any{"server": "a", "port": 70000}, id},
		{"endpoint_extra_field", "endpoint", "asc", map[string]any{"server": "a", "port": 443, "x": 1}, id},
		{"null_non_nullable", "enabled", "asc", nil, id},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cursor := rawNodeCursor(t, tc.sort, tc.dir, tc.key, tc.id)
			path := "/api/v1/nodes?limit=2&sort=" + tc.sort + "&dir=" + tc.dir + "&cursor=" + url.QueryEscape(cursor)
			rec := f.do(t, http.MethodGet, path, f.tenantID, "")
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s = %d, want 400: %s", tc.name, rec.Code, rec.Body.String())
			}
			var body struct {
				Code string `json:"code"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode error body: %v", err)
			}
			if body.Code != "invalid_cursor" {
				t.Fatalf("%s code = %q, want invalid_cursor", tc.name, body.Code)
			}
		})
	}
}

// TestNodeListCursorControlCharacterRoundTripIntegration pins that the server
// accepts cursors it issued itself when the text key contains a character
// PostgreSQL text accepts. Ingest stores name_in_source verbatim, including
// newlines, and a node server may contain them too; rejecting those keys made
// the second page of an otherwise valid listing fail with 400.
func TestNodeListCursorControlCharacterRoundTripIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()

	// C collation orders both "a..." keys before "m..." and "z...".
	first := f.insertNode(t, testNodeInput{
		Server: "a\nb.example.com", DisplayName: "Ctrl",
		SortName: "a\nb" + string(rune(0x85)),
	})
	second := f.insertNode(t, testNodeInput{
		Server: "m.example.com", DisplayName: "Middle", SortName: "middle",
	})
	f.insertNode(t, testNodeInput{
		Server: "z.example.com", DisplayName: "Last", SortName: "zzz",
	})

	for _, sortKey := range []string{"name", "endpoint"} {
		t.Run(sortKey, func(t *testing.T) {
			path := "/api/v1/nodes?sort=" + sortKey + "&dir=asc&limit=1"
			rec := f.do(t, http.MethodGet, path, f.tenantID, "")
			if rec.Code != http.StatusOK {
				t.Fatalf("page 1 = %d: %s", rec.Code, rec.Body.String())
			}
			page := decodeNodeListPage(t, rec.Body.Bytes())
			if len(page.Nodes) != 1 || page.Nodes[0].ID != first {
				t.Fatalf("page 1 = %+v, want node %s", page.Nodes, first)
			}
			if page.NextCursor == "" {
				t.Fatal("page 1 nextCursor missing")
			}
			rec = f.do(t, http.MethodGet,
				path+"&cursor="+url.QueryEscape(page.NextCursor), f.tenantID, "")
			if rec.Code != http.StatusOK {
				t.Fatalf("page 2 = %d: %s", rec.Code, rec.Body.String())
			}
			page = decodeNodeListPage(t, rec.Body.Bytes())
			if len(page.Nodes) != 1 || page.Nodes[0].ID != second {
				t.Fatalf("page 2 = %+v, want node %s", page.Nodes, second)
			}
		})
	}
}

func TestNodeListInvalidTotalIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()
	seedNodeListSortNodes(t, f)

	for _, total := range []string{"2", "abc", "-1", "1.0", "true"} {
		rec := f.do(t, http.MethodGet, "/api/v1/nodes?total="+url.QueryEscape(total), f.tenantID, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("total=%q = %d, want 400: %s", total, rec.Code, rec.Body.String())
		}
		var body struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode error body: %v", err)
		}
		if body.Code != "invalid_total" {
			t.Fatalf("total=%q code = %q, want invalid_total", total, body.Code)
		}
	}
	for _, total := range []string{"", "0", "1"} {
		path := "/api/v1/nodes?total=" + total
		if total == "" {
			path = "/api/v1/nodes"
		}
		rec := f.do(t, http.MethodGet, path, f.tenantID, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("total=%q = %d, want 200: %s", total, rec.Code, rec.Body.String())
		}
	}
	// total=0 and the omitted parameter must not include the field.
	rec := f.do(t, http.MethodGet, "/api/v1/nodes?total=0", f.tenantID, "")
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["total"]; ok {
		t.Fatal("total must be absent for total=0")
	}
}

func TestNodeListLastCheckedProjectionIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()
	nodes := seedNodeListSortNodes(t, f)

	rec := f.do(t, http.MethodGet, "/api/v1/nodes?sort=last_checked&dir=desc&limit=50", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d: %s", rec.Code, rec.Body.String())
	}
	page := decodeNodeListPage(t, rec.Body.Bytes())
	byID := make(map[string]nodeListTestNode, len(nodes))
	for _, n := range nodes {
		byID[n.ID] = n
	}
	for _, got := range page.Nodes {
		want := byID[got.ID]
		if want.LastCheckedAt == nil {
			if got.LastCheckedAt != "" {
				t.Fatalf("node %s lastCheckedAt = %q, want omitted", got.ID, got.LastCheckedAt)
			}
			continue
		}
		if got.LastCheckedAt == "" {
			t.Fatalf("node %s lastCheckedAt missing, want %s", got.ID, want.LastCheckedAt)
		}
		parsed, err := time.Parse(time.RFC3339, got.LastCheckedAt)
		if err != nil {
			t.Fatalf("node %s lastCheckedAt %q: %v", got.ID, got.LastCheckedAt, err)
		}
		if !parsed.Equal(*want.LastCheckedAt) {
			t.Fatalf("node %s lastCheckedAt = %s, want %s", got.ID, parsed, want.LastCheckedAt)
		}
	}
	// The first page is ordered by the maintained last_checked_at, so the
	// newest inspection-produced time (A, -5m) is first.
	want := expectedNodeListIDs(nodes, "last_checked", "desc")
	if len(page.Nodes) == 0 || page.Nodes[0].ID != want[0] {
		t.Fatalf("first last_checked node = %v, want %s", page.Nodes, want[0])
	}
}

// TestNodeListInvalidQueryIntegration pins the documented 400 contract for a
// malformed q on every endpoint that compiles it. Before this test the store
// error reached writeStoreError and surfaced as 500 internal_error.
func TestNodeListInvalidQueryIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()
	seedNodeListSortNodes(t, f)

	for _, endpoint := range []string{"/api/v1/nodes", "/api/v1/nodes/stats", "/api/v1/nodes/facets"} {
		for _, q := range []string{"(", "\x00", "\xff"} {
			path := endpoint + "?q=" + url.QueryEscape(q)
			rec := f.do(t, http.MethodGet, path, f.tenantID, "")
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s = %d: %s", path, rec.Code, rec.Body.String())
			}
			var body struct {
				Code string `json:"code"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode error body: %v\nbody=%s", err, rec.Body.String())
			}
			if body.Code != "invalid_query" {
				t.Fatalf("%s code = %q, want invalid_query", path, body.Code)
			}
		}
	}
}

func TestNodeListTotalIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()
	nodes := seedNodeListSortNodes(t, f)
	otherID := f.insertNode(t, testNodeInput{
		TenantID: f.otherTenantID, Server: "other-tenant.example.com", DisplayName: "Other",
	})

	rec := f.do(t, http.MethodGet, "/api/v1/nodes?limit=2", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d: %s", rec.Code, rec.Body.String())
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["total"]; ok {
		t.Fatal("total must be absent unless total=1")
	}

	// Cross-tenant ids never appear in the list, and its total stays scoped.
	rec = f.do(t, http.MethodGet, "/api/v1/nodes?limit=500&total=1", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("full list = %d: %s", rec.Code, rec.Body.String())
	}
	full := decodeNodeListPage(t, rec.Body.Bytes())
	if full.Total == nil || *full.Total != 7 {
		t.Fatalf("full total = %v, want 7", full.Total)
	}
	for _, node := range full.Nodes {
		if node.ID == otherID {
			t.Fatal("cross-tenant node leaked into the list")
		}
	}

	rec = f.do(t, http.MethodGet, "/api/v1/nodes?limit=2&total=1&q=proto:vless", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("filtered list = %d: %s", rec.Code, rec.Body.String())
	}
	page := decodeNodeListPage(t, rec.Body.Bytes())
	if page.Total == nil || *page.Total != 2 {
		t.Fatalf("filtered total = %v, want 2", page.Total)
	}
	if len(page.Nodes) != 2 {
		t.Fatalf("filtered nodes = %d, want 2", len(page.Nodes))
	}

	// q and an explicit sort compose: both vless nodes, ordered by name.
	var vless []nodeListTestNode
	for _, n := range nodes {
		if n.Protocol == "vless" {
			vless = append(vless, n)
		}
	}
	wantVless := expectedNodeListIDs(vless, "name", "asc")
	rec = f.do(t, http.MethodGet, "/api/v1/nodes?q=proto:vless&sort=name&dir=asc&limit=50", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("q+sort = %d: %s", rec.Code, rec.Body.String())
	}
	sorted := decodeNodeListPage(t, rec.Body.Bytes())
	var gotVless []string
	for _, n := range sorted.Nodes {
		gotVless = append(gotVless, n.ID)
	}
	if len(gotVless) != 2 || gotVless[0] != wantVless[0] || gotVless[1] != wantVless[1] {
		t.Fatalf("q+sort ids = %v, want %v", gotVless, wantVless)
	}
}

func TestNodeStatsIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()
	seedNodeListSortNodes(t, f)
	// A node in another tenant must never affect counters.
	f.insertNode(t, testNodeInput{TenantID: f.otherTenantID, Server: "other-tenant.example.com"})

	type statsBody struct {
		Total        int64 `json:"total"`
		Enabled      int64 `json:"enabled"`
		Healthy      int64 `json:"healthy"`
		Unavailable  int64 `json:"unavailable"`
		Pending      int64 `json:"pending"`
		NoConclusion int64 `json:"noConclusion"`
		Private      int64 `json:"private"`
		Public       int64 `json:"public"`
	}
	rec := f.do(t, http.MethodGet, "/api/v1/nodes/stats", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("stats = %d: %s", rec.Code, rec.Body.String())
	}
	var stats statsBody
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatal(err)
	}
	want := statsBody{Total: 7, Enabled: 4, Healthy: 2, Unavailable: 2, Pending: 2, NoConclusion: 1, Private: 5, Public: 2}
	if stats != want {
		t.Fatalf("stats = %+v, want %+v", stats, want)
	}
	if stats.Healthy+stats.Unavailable+stats.Pending+stats.NoConclusion != stats.Total {
		t.Fatalf("outcome buckets do not sum to total: %+v", stats)
	}
	if stats.Private+stats.Public != stats.Total {
		t.Fatalf("visibility buckets do not sum to total: %+v", stats)
	}

	rec = f.do(t, http.MethodGet, "/api/v1/nodes/stats?q=proto:vless", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("filtered stats = %d: %s", rec.Code, rec.Body.String())
	}
	stats = statsBody{}
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatal(err)
	}
	want = statsBody{Total: 2, Enabled: 2, Healthy: 1, Unavailable: 1, Pending: 0, NoConclusion: 0, Private: 2, Public: 0}
	if stats != want {
		t.Fatalf("filtered stats = %+v, want %+v", stats, want)
	}
}

func facetMap(values []store.NodeFacetValue) map[string]int64 {
	out := make(map[string]int64, len(values))
	for _, v := range values {
		out[v.Value] = v.Count
	}
	return out
}

func assertFacetOrder(t *testing.T, dimension string, values []store.NodeFacetValue) {
	t.Helper()
	for i := 1; i < len(values); i++ {
		prev, cur := values[i-1], values[i]
		if cur.Count > prev.Count {
			t.Fatalf("%s not ordered by count desc: %+v", dimension, values)
		}
		if cur.Count == prev.Count && cur.Value < prev.Value {
			t.Fatalf("%s ties not ordered by value asc: %+v", dimension, values)
		}
	}
}

func TestNodeFacetsIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()
	seedNodeListSortNodes(t, f)
	f.insertNode(t, testNodeInput{TenantID: f.otherTenantID, Server: "other-tenant.example.com",
		TagKeys: []string{"country:jp"}})

	rec := f.do(t, http.MethodGet, "/api/v1/nodes/facets", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("facets = %d: %s", rec.Code, rec.Body.String())
	}
	var facets store.NodeFacets
	if err := json.Unmarshal(rec.Body.Bytes(), &facets); err != nil {
		t.Fatal(err)
	}

	check := func(name string, values []store.NodeFacetValue, want map[string]int64, wantSum int64) {
		t.Helper()
		got := facetMap(values)
		if len(got) != len(want) {
			t.Fatalf("%s = %+v, want %+v", name, got, want)
		}
		var sum int64
		for value, count := range want {
			if got[value] != count {
				t.Fatalf("%s[%s] = %d, want %d (all=%+v)", name, value, got[value], count, got)
			}
			sum += count
		}
		if sum != wantSum {
			t.Fatalf("%s wanted counts sum to %d, want %d", name, sum, wantSum)
		}
		assertFacetOrder(t, name, values)
	}
	check("protocol", facets.Protocol, map[string]int64{
		"vless": 2, "vmess": 1, "trojan": 1, "ss": 1, "hysteria2": 1, "anytls": 1,
	}, 7)
	check("trustClass", facets.TrustClass, map[string]int64{"T1": 3, "T2": 2, "T3": 1, "T4": 1}, 7)
	check("tier", facets.Tier, map[string]int64{
		"good": 1, "core": 1, "probation": 2, "dead": 1, "archived": 1, "flaky": 1,
	}, 7)
	check("visibility", facets.Visibility, map[string]int64{"private": 5, "public": 2}, 7)
	check("enabled", facets.Enabled, map[string]int64{"true": 4, "false": 3}, 7)
	check("sourceCategory", facets.SourceCategory, map[string]int64{
		store.SourceCategoryPaidSubscription: 2,
		store.SourceCategoryPublicFree:       2,
		store.SourceCategoryWild:             2,
		store.SourceCategoryUnclassified:     1,
	}, 7)
	check("reachability", facets.Reachability, map[string]int64{"ok": 2, "failed": 2, "unknown": 3}, 7)
	// Country follows the maintained metric country, the same source as the
	// list country column and the groups endpoint. The empty bucket counts
	// nodes without a measurement.
	check("country", facets.Country, map[string]int64{"JP": 2, "US": 2, "SG": 1, "": 2}, 7)

	// The q filter applies to every dimension, and the other tenant's
	// country:jp node stays invisible.
	rec = f.do(t, http.MethodGet, "/api/v1/nodes/facets?q=proto:vless", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("filtered facets = %d: %s", rec.Code, rec.Body.String())
	}
	facets = store.NodeFacets{}
	if err := json.Unmarshal(rec.Body.Bytes(), &facets); err != nil {
		t.Fatal(err)
	}
	for name, values := range map[string][]store.NodeFacetValue{
		"protocol": facets.Protocol, "trustClass": facets.TrustClass, "tier": facets.Tier,
		"visibility": facets.Visibility, "enabled": facets.Enabled,
		"sourceCategory": facets.SourceCategory, "reachability": facets.Reachability,
		"country": facets.Country,
	} {
		var sum int64
		for _, v := range values {
			sum += v.Count
		}
		if sum != 2 {
			t.Fatalf("filtered %s counts sum to %d, want 2 (%+v)", name, sum, values)
		}
	}
	// q=proto:vless selects Alpha (JP) and Echo (US); neither country tag nor
	// the other tenant may affect the counts.
	if got := facetMap(facets.Country); got["JP"] != 1 || got["US"] != 1 || len(got) != 2 {
		t.Fatalf("filtered country = %+v", got)
	}
	if got := facetMap(facets.Visibility); got["private"] != 2 || got["public"] != 0 {
		t.Fatalf("filtered visibility = %+v", got)
	}
}

func TestNodeListSecondarySortPaginationIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()

	idA := f.insertNode(t, testNodeInput{
		Server: "a.example.com", DisplayName: "A", Tier: "core", Score: 90,
		MetricLatencyMS: nodeListIntPtr(100),
	})
	idB := f.insertNode(t, testNodeInput{
		Server: "b.example.com", DisplayName: "B", Tier: "core", Score: 70,
		MetricLatencyMS: nodeListIntPtr(50),
	})
	idC := f.insertNode(t, testNodeInput{
		Server: "c.example.com", DisplayName: "C", Tier: "core", Score: 95,
	})
	idD := f.insertNode(t, testNodeInput{
		Server: "d.example.com", DisplayName: "D", Tier: "good", Score: 80,
		MetricLatencyMS: nodeListIntPtr(30),
	})
	idE := f.insertNode(t, testNodeInput{
		Server: "e.example.com", DisplayName: "E", Tier: "good", Score: 60,
	})

	collectPages := func(querySuffix string) ([]string, string) {
		t.Helper()
		var got []string
		var firstCursor string
		cursor := ""
		for pageNum := 0; pageNum < 10; pageNum++ {
			path := "/api/v1/nodes?limit=2&" + querySuffix
			if cursor != "" {
				path += "&cursor=" + url.QueryEscape(cursor)
			}
			rec := f.do(t, http.MethodGet, path, f.tenantID, "")
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s = %d: %s", path, rec.Code, rec.Body.String())
			}
			page := decodeNodeListPage(t, rec.Body.Bytes())
			for _, n := range page.Nodes {
				got = append(got, n.ID)
			}
			if pageNum == 0 {
				firstCursor = page.NextCursor
			}
			if page.NextCursor == "" {
				break
			}
			cursor = page.NextCursor
		}
		return got, firstCursor
	}

	// Primary non-nullable rank + secondary nullable numeric (NULLS LAST).
	got, cursor := collectPages("sort=tier&dir=asc&sort2=latency&dir2=asc")
	wantTierLatency := []string{idB, idA, idC, idD, idE}
	if strings.Join(got, ",") != strings.Join(wantTierLatency, ",") {
		t.Fatalf("tier asc, latency asc = %v, want %v", got, wantTierLatency)
	}

	// Primary nullable numeric + secondary mixed-direction numeric across NULL boundary.
	got, _ = collectPages("sort=latency&dir=asc&sort2=score&dir2=desc")
	wantLatencyScore := []string{idD, idB, idA, idC, idE}
	if strings.Join(got, ",") != strings.Join(wantLatencyScore, ",") {
		t.Fatalf("latency asc, score desc = %v, want %v", got, wantLatencyScore)
	}

	// Cursor mismatch & validation errors.
	for _, tc := range []struct {
		name string
		path string
		code string
	}{
		{"invalid sort2", "/api/v1/nodes?sort2=bogus", "invalid_sort"},
		{"invalid dir2", "/api/v1/nodes?sort2=score&dir2=sideways", "invalid_dir"},
		{"cursor without sort2", "/api/v1/nodes?sort=tier&dir=asc&cursor=" + url.QueryEscape(cursor), "invalid_cursor"},
		{"cursor different dir2", "/api/v1/nodes?sort=tier&dir=asc&sort2=latency&dir2=desc&cursor=" + url.QueryEscape(cursor), "invalid_cursor"},
	} {
		rec := f.do(t, http.MethodGet, tc.path, f.tenantID, "")
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.code) {
			t.Fatalf("%s = %d: %s", tc.name, rec.Code, rec.Body.String())
		}
	}

}
