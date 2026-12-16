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

// groupTestSpec describes one fixture node for the grouping tests.
type groupTestSpec struct {
	Protocol   string
	Trust      string
	Tier       string
	Visibility string
	Category   string
	Country    string
	Enabled    bool
	Name       string
	Tags       []string
}

// groupTestSpecs is a 7-node fixture whose counts are deliberately uneven so
// ordering by count DESC, key ASC is exercised on every dimension.
//
// The country:* tags intentionally drift from the measured metric country for
// some nodes: Alpha is tagged sg but measured JP, Charlie is tagged jp but has
// no measurement, and Delta has no tag but is measured SG. Facets, groups and
// the q=country filter must all follow metric_country, so these tags must never
// influence the country dimension.
//
//	Alpha   vless      T1 good      private paid          JP     on    tag sg
//	Bravo   vmess      T2 core      public  public_free   US     off   tag US
//	Charlie trojan     T3 probation private wild          (none) on    tag jp
//	Delta   ss         T4 dead      private unclassified  SG     off   no tag
//	Echo    hysteria2  T1 archived  public  paid          JP     on    tag JP
//	Foxtrot vless      T2 flaky     private public_free   US     on    tag US
//	Golf    anytls     T3 probation public  wild          (none) off   no tag
func groupTestSpecs() []groupTestSpec {
	return []groupTestSpec{
		{Protocol: "vless", Trust: "T1", Tier: "good", Visibility: "private", Category: SourceCategoryPaidSubscription, Country: "JP", Enabled: true, Name: "Alpha", Tags: []string{"country:sg"}},
		{Protocol: "vmess", Trust: "T2", Tier: "core", Visibility: "public", Category: SourceCategoryPublicFree, Country: "US", Enabled: false, Name: "Bravo", Tags: []string{"country:US"}},
		{Protocol: "trojan", Trust: "T3", Tier: "probation", Visibility: "private", Category: SourceCategoryWild, Country: "", Enabled: true, Name: "Charlie", Tags: []string{"country:jp"}},
		{Protocol: "ss", Trust: "T4", Tier: "dead", Visibility: "private", Category: SourceCategoryUnclassified, Country: "SG", Enabled: false, Name: "Delta", Tags: []string{}},
		{Protocol: "hysteria2", Trust: "T1", Tier: "archived", Visibility: "public", Category: SourceCategoryPaidSubscription, Country: "JP", Enabled: true, Name: "Echo", Tags: []string{"country:JP"}},
		{Protocol: "vless", Trust: "T2", Tier: "flaky", Visibility: "private", Category: SourceCategoryPublicFree, Country: "US", Enabled: true, Name: "Foxtrot", Tags: []string{"country:US"}},
		{Protocol: "anytls", Trust: "T3", Tier: "probation", Visibility: "public", Category: SourceCategoryWild, Country: "", Enabled: false, Name: "Golf", Tags: []string{}},
	}
}

func insertGroupTestNode(t *testing.T, s *Store, tenantID string, spec groupTestSpec) string {
	t.Helper()
	id := uuid.NewString()
	var country any
	if spec.Country != "" {
		country = spec.Country
	}
	tags := spec.Tags
	if tags == nil {
		tags = []string{}
	}
	_, err := s.pool.Exec(context.Background(),
		`INSERT INTO nodes
		 (id, tenant_id, identity_hash, protocol, server, port, display_name, sort_name,
		  visibility, trust_class, tier, source_category, enabled, last_seen_at, tag_keys, metric_country)
		 VALUES ($1,$2,$3,$4,$5,443,$6,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		id, tenantID, id, spec.Protocol, id+".example.com", spec.Name,
		spec.Visibility, spec.Trust, spec.Tier, spec.Category, spec.Enabled, time.Now().UTC(), tags, country)
	if err != nil {
		t.Fatalf("insert group node %s: %v", spec.Name, err)
	}
	return id
}

func seedGroupTestNodes(t *testing.T, s *Store, tenantID string) map[string]string {
	t.Helper()
	ids := make(map[string]string)
	for _, spec := range groupTestSpecs() {
		ids[spec.Name] = insertGroupTestNode(t, s, tenantID, spec)
	}
	return ids
}

func groupCountMap(groups NodeGroups) map[string]int64 {
	out := make(map[string]int64, len(groups.Groups))
	for _, group := range groups.Groups {
		out[group.Key] = group.Count
	}
	return out
}

func assertGroupCounts(t *testing.T, dimension string, groups NodeGroups, want map[string]int64, wantTotal int64) {
	t.Helper()
	got := groupCountMap(groups)
	if len(got) != len(want) {
		t.Fatalf("%s groups = %+v, want %+v", dimension, got, want)
	}
	for key, count := range want {
		if got[key] != count {
			t.Fatalf("%s[%q] = %d, want %d (all=%+v)", dimension, key, got[key], count, got)
		}
	}
	if groups.Total != wantTotal {
		t.Fatalf("%s total = %d, want %d", dimension, groups.Total, wantTotal)
	}
	for i := 1; i < len(groups.Groups); i++ {
		prev, cur := groups.Groups[i-1], groups.Groups[i]
		if cur.Count > prev.Count {
			t.Fatalf("%s not ordered by count desc: %+v", dimension, groups.Groups)
		}
		if cur.Count == prev.Count && cur.Key < prev.Key {
			t.Fatalf("%s ties not ordered by key asc: %+v", dimension, groups.Groups)
		}
	}
}

func facetCountMap(values []NodeFacetValue) map[string]int64 {
	out := make(map[string]int64, len(values))
	for _, value := range values {
		out[value.Value] = value.Count
	}
	return out
}

func int64MapEqual(a, b map[string]int64) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range b {
		if a[key] != value {
			return false
		}
	}
	return true
}

// TestNodeGroupsIntegration pins the per-dimension counts, ordering, total and
// the agreement with the facets endpoint. Country groups and facets both
// include the explicit empty-string unknown bucket.
func TestNodeGroupsIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Node groups")
	defer cleanup()
	seedGroupTestNodes(t, s, scope.TenantID)
	// A second tenant must never contribute to counts.
	otherScope, otherCleanup := newPoolTestTenant(t, s, "Node groups other")
	defer otherCleanup()
	insertGroupTestNode(t, s, otherScope.TenantID, groupTestSpec{
		Protocol: "vless", Trust: "T1", Tier: "core", Visibility: "private",
		Category: SourceCategoryPaidSubscription, Country: "JP", Enabled: true, Name: "Other",
		Tags: []string{"country:JP"},
	})

	repo := NewNodeRepository(s)
	facets, err := repo.Facets(ctx, scope, "")
	if err != nil {
		t.Fatalf("facets: %v", err)
	}

	want := map[NodeGroupKey]map[string]int64{
		NodeGroupTier: {
			"core": 1, "good": 1, "probation": 2, "flaky": 1, "dead": 1, "archived": 1,
		},
		NodeGroupProtocol: {
			"vless": 2, "vmess": 1, "trojan": 1, "ss": 1, "hysteria2": 1, "anytls": 1,
		},
		NodeGroupTrust:      {"T1": 2, "T2": 2, "T3": 2, "T4": 1},
		NodeGroupVisibility: {"private": 4, "public": 3},
		NodeGroupSourceCategory: {
			SourceCategoryPaidSubscription: 2,
			SourceCategoryPublicFree:       2,
			SourceCategoryWild:             2,
			SourceCategoryUnclassified:     1,
		},
		NodeGroupEnabled: {"true": 4, "false": 3},
		NodeGroupCountry: {"JP": 2, "US": 2, "SG": 1, "": 2},
	}
	facetByDimension := map[NodeGroupKey]map[string]int64{
		NodeGroupTier:           facetCountMap(facets.Tier),
		NodeGroupProtocol:       facetCountMap(facets.Protocol),
		NodeGroupTrust:          facetCountMap(facets.TrustClass),
		NodeGroupVisibility:     facetCountMap(facets.Visibility),
		NodeGroupSourceCategory: facetCountMap(facets.SourceCategory),
		NodeGroupCountry:        facetCountMap(facets.Country),
		NodeGroupEnabled:        facetCountMap(facets.Enabled),
	}
	for _, dimension := range []NodeGroupKey{
		NodeGroupTier, NodeGroupProtocol, NodeGroupTrust, NodeGroupVisibility,
		NodeGroupSourceCategory, NodeGroupCountry, NodeGroupEnabled,
	} {
		groups, err := repo.GroupNodes(ctx, scope, "", dimension)
		if err != nil {
			t.Fatalf("GroupNodes(%s): %v", dimension, err)
		}
		assertGroupCounts(t, string(dimension), groups, want[dimension], 7)

		if facetCounts, ok := facetByDimension[dimension]; ok {
			if !int64MapEqual(facetCounts, want[dimension]) {
				t.Fatalf("%s groups disagree with facets: groups=%+v facets=%+v", dimension, want[dimension], facetCounts)
			}
		}
	}

	// Country counts are exhaustive and mutually exclusive: every node lands in
	// exactly one bucket (nodes without a measurement join the empty bucket, and
	// a stale country:* tag never adds a second bucket), so the facet counts sum
	// to the q total.
	if len(facets.Country) != len(want[NodeGroupCountry]) {
		t.Fatalf("country facets have duplicate buckets: %+v", facets.Country)
	}
	var countrySum int64
	for _, bucket := range facets.Country {
		countrySum += bucket.Count
	}
	if countrySum != 7 {
		t.Fatalf("country facet counts sum to %d, want 7 (%+v)", countrySum, facets.Country)
	}

	// q uses the same metric_country source as grouping. Lowercase input must
	// match the stored uppercase code, and a node whose tag disagrees with its
	// measurement is counted under the measurement.
	groups, err := repo.GroupNodes(ctx, scope, "country:us", NodeGroupCountry)
	if err != nil {
		t.Fatal(err)
	}
	assertGroupCounts(t, "country q=country:us", groups, map[string]int64{"US": 2}, 2)
	groups, err = repo.GroupNodes(ctx, scope, "country:sg", NodeGroupCountry)
	if err != nil {
		t.Fatal(err)
	}
	assertGroupCounts(t, "country q=country:sg", groups, map[string]int64{"SG": 1}, 1)

	// q and flag:blocked share the list semantics: the blocked node is
	// excluded and q narrows every group.
	insertGroupTestNode(t, s, scope.TenantID, groupTestSpec{
		Protocol: "vless", Trust: "T1", Tier: "core", Visibility: "private",
		Category: SourceCategoryPaidSubscription, Country: "JP", Enabled: true,
		Name: "Blocked", Tags: []string{"country:JP", "flag:blocked"},
	})
	groups, err = repo.GroupNodes(ctx, scope, "", NodeGroupTier)
	if err != nil {
		t.Fatal(err)
	}
	assertGroupCounts(t, "tier with blocked node", groups, want[NodeGroupTier], 7)

	groups, err = repo.GroupNodes(ctx, scope, "proto:vless", NodeGroupTier)
	if err != nil {
		t.Fatal(err)
	}
	assertGroupCounts(t, "tier q=proto:vless", groups, map[string]int64{"good": 1, "flaky": 1}, 2)

	if _, err := repo.GroupNodes(ctx, scope, "", NodeGroupKey("bogus")); !errors.Is(err, ErrInvalidGroupBy) {
		t.Fatalf("invalid groupBy error = %v, want ErrInvalidGroupBy", err)
	}
}

// insertCountryCaseNode inserts a minimal node with an explicit nullable
// metric_country, bypassing RecordProbeResult so the test can reproduce rows
// written before the UPPER(TRIM(...)) write normalization.
func insertCountryCaseNode(t *testing.T, s *Store, tenantID, name string, country any) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := s.pool.Exec(context.Background(),
		`INSERT INTO nodes
		 (id, tenant_id, identity_hash, protocol, server, port, display_name, sort_name,
		  visibility, trust_class, tier, source_category, enabled, last_seen_at, metric_country)
		 VALUES ($1,$2,$3,'vless',$4,443,$5,$5,'private','T1','good',$6,true,$7,$8)`,
		id, tenantID, id, id+".example.com", name, SourceCategoryPaidSubscription, time.Now().UTC(), country); err != nil {
		t.Fatalf("insert country case node %s: %v", name, err)
	}
	return id
}

// TestNodeCountryCaseBucketingIntegration pins case-insensitive country
// bucketing over historical rows written before migration 000034 and the write
// normalization: "JP", "jp" and " jp " must form one canonical uppercase
// bucket, while NULL, the empty string and whitespace-only values collapse into
// a single unknown bucket. Grouping, facets, q=country and the group filter
// must all report the same counts and row sets.
func TestNodeCountryCaseBucketingIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Node country case")
	defer cleanup()
	insertCountryCaseNode(t, s, scope.TenantID, "Upper", "JP")
	insertCountryCaseNode(t, s, scope.TenantID, "Lower", "jp")
	insertCountryCaseNode(t, s, scope.TenantID, "Padded", " jp ")
	insertCountryCaseNode(t, s, scope.TenantID, "Empty", "")
	insertCountryCaseNode(t, s, scope.TenantID, "Null", nil)

	repo := NewNodeRepository(s)
	groups, err := repo.GroupNodes(ctx, scope, "", NodeGroupCountry)
	if err != nil {
		t.Fatalf("GroupNodes(country): %v", err)
	}
	assertGroupCounts(t, "country mixed case", groups, map[string]int64{"JP": 3, "": 2}, 5)

	facets, err := repo.Facets(ctx, scope, "")
	if err != nil {
		t.Fatalf("Facets: %v", err)
	}
	if got := facetCountMap(facets.Country); !int64MapEqual(got, map[string]int64{"JP": 3, "": 2}) {
		t.Fatalf("country facets = %+v, want JP=3 unknown=2", facets.Country)
	}
	// The unknown group must land exactly once even though it is fed by NULL,
	// the empty string and whitespace-only legacy values.
	if len(facets.Country) != 2 {
		t.Fatalf("country facets have duplicate buckets: %+v", facets.Country)
	}

	// q=country matches every stored casing via the same expression.
	qGroups, err := repo.GroupNodes(ctx, scope, "country:jp", NodeGroupCountry)
	if err != nil {
		t.Fatalf("GroupNodes(q=country:jp): %v", err)
	}
	assertGroupCounts(t, "country q=country:jp", qGroups, map[string]int64{"JP": 3}, 3)

	page, err := repo.SearchPage(ctx, scope, NodeSearchInput{Limit: 500, Query: "country:jp"})
	if err != nil {
		t.Fatalf("SearchPage(q=country:jp): %v", err)
	}
	if len(page.Nodes) != 3 {
		t.Fatalf("q=country:jp rows = %d, want 3", len(page.Nodes))
	}

	// The group filter selects exactly the rows the grouping counted, for the
	// canonical key, its lowercase client form and the unknown bucket. Padding
	// is trimmed before comparison, so the legacy " jp " row is included.
	for _, tc := range []struct {
		group string
		want  int
	}{
		{"JP", 3},
		{"jp", 3},
		{"", 2},
	} {
		page, err := repo.SearchPage(ctx, scope, NodeSearchInput{
			Limit: 500, GroupBy: NodeGroupCountry, Group: tc.group,
		})
		if err != nil {
			t.Fatalf("SearchPage(group=%q): %v", tc.group, err)
		}
		if len(page.Nodes) != tc.want {
			t.Fatalf("group %q rows = %d, want %d", tc.group, len(page.Nodes), tc.want)
		}
		for _, node := range page.Nodes {
			if tc.group == "" {
				if node.LastCountry != "" {
					t.Fatalf("unknown group contains %s with country %q", node.ID, node.LastCountry)
				}
				continue
			}
			if got := strings.ToUpper(strings.TrimSpace(node.LastCountry)); got != "JP" {
				t.Fatalf("group %q contains %s with country %q", tc.group, node.ID, node.LastCountry)
			}
		}
	}
}

func nodeGroupValue(n Node, dimension NodeGroupKey) string {
	switch dimension {
	case NodeGroupTier:
		return n.Tier
	case NodeGroupProtocol:
		return n.Protocol
	case NodeGroupTrust:
		return n.TrustClass
	case NodeGroupVisibility:
		return n.Visibility
	case NodeGroupSourceCategory:
		return n.SourceCategory
	case NodeGroupCountry:
		return n.LastCountry
	case NodeGroupEnabled:
		if n.Enabled {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

// TestNodeGroupFilterIntegration pins that the list group filter returns
// exactly the rows the grouping counted, that unknown values return zero rows,
// and that total keeps its q-only meaning while the page is group-filtered.
func TestNodeGroupFilterIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Node group filter")
	defer cleanup()
	seedGroupTestNodes(t, s, scope.TenantID)
	repo := NewNodeRepository(s)

	for _, dimension := range []NodeGroupKey{
		NodeGroupTier, NodeGroupProtocol, NodeGroupTrust, NodeGroupVisibility,
		NodeGroupSourceCategory, NodeGroupCountry, NodeGroupEnabled,
	} {
		groups, err := repo.GroupNodes(ctx, scope, "", dimension)
		if err != nil {
			t.Fatalf("GroupNodes(%s): %v", dimension, err)
		}
		for _, group := range groups.Groups {
			t.Run(fmt.Sprintf("%s=%q", dimension, group.Key), func(t *testing.T) {
				page, err := repo.SearchPage(ctx, scope, NodeSearchInput{
					Limit: 500, WithTotal: true, GroupBy: dimension, Group: group.Key,
				})
				if err != nil {
					t.Fatalf("SearchPage: %v", err)
				}
				if int64(len(page.Nodes)) != group.Count {
					t.Fatalf("rows = %d, want group count %d", len(page.Nodes), group.Count)
				}
				if page.Total == nil || *page.Total != groups.Total {
					t.Fatalf("total = %v, want q total %d", page.Total, groups.Total)
				}
				if page.NextCursor != "" {
					t.Fatalf("unexpected next cursor %q for %d rows", page.NextCursor, len(page.Nodes))
				}
				for _, node := range page.Nodes {
					if got := nodeGroupValue(node, dimension); got != group.Key {
						t.Fatalf("node %s value %q, want group %q", node.ID, got, group.Key)
					}
				}
			})
		}
	}

	// Unknown group values match no rows instead of erroring.
	for _, tc := range []struct {
		dimension NodeGroupKey
		value     string
	}{
		{NodeGroupTier, "bogus"},
		{NodeGroupProtocol, "bogus"},
		{NodeGroupTrust, "T9"},
		{NodeGroupVisibility, "bogus"},
		{NodeGroupSourceCategory, "bogus"},
		{NodeGroupCountry, "ZZ"},
	} {
		page, err := repo.SearchPage(ctx, scope, NodeSearchInput{Limit: 500, GroupBy: tc.dimension, Group: tc.value})
		if err != nil {
			t.Fatalf("SearchPage(%s=%q): %v", tc.dimension, tc.value, err)
		}
		if len(page.Nodes) != 0 {
			t.Fatalf("%s=%q returned %d rows, want 0", tc.dimension, tc.value, len(page.Nodes))
		}
	}

	// enabled only accepts the canonical boolean text.
	for _, value := range []string{"true", "false"} {
		page, err := repo.SearchPage(ctx, scope, NodeSearchInput{Limit: 500, GroupBy: NodeGroupEnabled, Group: value})
		if err != nil {
			t.Fatalf("enabled=%s: %v", value, err)
		}
		if len(page.Nodes) == 0 {
			t.Fatalf("enabled=%s returned no rows", value)
		}
	}
	if _, err := repo.SearchPage(ctx, scope, NodeSearchInput{Limit: 1, GroupBy: NodeGroupEnabled, Group: "yes"}); !errors.Is(err, ErrInvalidGroup) {
		t.Fatalf("enabled=yes error = %v, want ErrInvalidGroup", err)
	}
	if _, err := repo.SearchPage(ctx, scope, NodeSearchInput{Limit: 1, GroupBy: NodeGroupTier, Group: ""}); !errors.Is(err, ErrInvalidGroup) {
		t.Fatalf("empty tier group error = %v, want ErrInvalidGroup", err)
	}
	// NUL and invalid UTF-8 are not storable text and must be rejected before
	// the SQL round-trip; the group check runs before cursor decoding too.
	if _, err := repo.SearchPage(ctx, scope, NodeSearchInput{
		Limit: 1, Cursor: "not-a-cursor", GroupBy: NodeGroupTier, Group: "core\x00",
	}); !errors.Is(err, ErrInvalidGroup) {
		t.Fatalf("NUL group error = %v, want ErrInvalidGroup", err)
	}
	if _, err := repo.SearchPage(ctx, scope, NodeSearchInput{
		Limit: 1, GroupBy: NodeGroupCountry, Group: string([]byte{0xff}),
	}); !errors.Is(err, ErrInvalidGroup) {
		t.Fatalf("invalid UTF-8 group error = %v, want ErrInvalidGroup", err)
	}

	// The empty country group is the unknown-country bucket.
	page, err := repo.SearchPage(ctx, scope, NodeSearchInput{Limit: 500, GroupBy: NodeGroupCountry, Group: ""})
	if err != nil {
		t.Fatalf("country unknown group: %v", err)
	}
	if len(page.Nodes) != 2 {
		t.Fatalf("country unknown group rows = %d, want 2", len(page.Nodes))
	}
	for _, node := range page.Nodes {
		if node.LastCountry != "" {
			t.Fatalf("country unknown group contains %s with country %q", node.ID, node.LastCountry)
		}
	}

	// Country group values are ISO codes and match case-insensitively, so the
	// lowercase form of a stored key selects the same rows as the key itself.
	page, err = repo.SearchPage(ctx, scope, NodeSearchInput{Limit: 500, GroupBy: NodeGroupCountry, Group: "jp"})
	if err != nil {
		t.Fatalf("country lowercase group: %v", err)
	}
	if len(page.Nodes) != 2 {
		t.Fatalf("country jp group rows = %d, want 2", len(page.Nodes))
	}
	for _, node := range page.Nodes {
		if node.LastCountry != "JP" {
			t.Fatalf("country jp group contains %s with country %q", node.ID, node.LastCountry)
		}
	}

	// Group without groupBy and an invalid dimension are rejected.
	if _, err := repo.SearchPage(ctx, scope, NodeSearchInput{Limit: 1, Group: "core"}); !errors.Is(err, ErrInvalidGroupBy) {
		t.Fatalf("group without groupBy error = %v, want ErrInvalidGroupBy", err)
	}
	if _, err := repo.SearchPage(ctx, scope, NodeSearchInput{Limit: 1, GroupBy: NodeGroupKey("bogus"), Group: "x"}); !errors.Is(err, ErrInvalidGroupBy) {
		t.Fatalf("invalid groupBy error = %v, want ErrInvalidGroupBy", err)
	}

	// q composes with the group predicate.
	page, err = repo.SearchPage(ctx, scope, NodeSearchInput{
		Query: "proto:vless", Limit: 500, GroupBy: NodeGroupTier, Group: "good",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Nodes) != 1 || page.Nodes[0].Tier != "good" || page.Nodes[0].Protocol != "vless" {
		t.Fatalf("q+group rows = %+v", page.Nodes)
	}
}

// TestNodeGroupKeysetIntegration pins that the existing keyset cursor works
// inside one group: page 2 continues the group-local ordering instead of
// leaking rows from other groups.
func TestNodeGroupKeysetIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Node group keyset")
	defer cleanup()
	ids := seedGroupTestNodes(t, s, scope.TenantID)
	repo := NewNodeRepository(s)

	first, err := repo.SearchPage(ctx, scope, NodeSearchInput{
		Limit: 1, Sort: NodeSortName, Dir: NodeSortAsc,
		GroupBy: NodeGroupProtocol, Group: "vless",
	})
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	if len(first.Nodes) != 1 || first.Nodes[0].ID != ids["Alpha"] {
		t.Fatalf("page 1 = %+v, want Alpha", first.Nodes)
	}
	if first.NextCursor == "" {
		t.Fatal("page 1 cursor missing")
	}
	second, err := repo.SearchPage(ctx, scope, NodeSearchInput{
		Limit: 1, Sort: NodeSortName, Dir: NodeSortAsc, Cursor: first.NextCursor,
		GroupBy: NodeGroupProtocol, Group: "vless",
	})
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	if len(second.Nodes) != 1 || second.Nodes[0].ID != ids["Foxtrot"] {
		t.Fatalf("page 2 = %+v, want Foxtrot", second.Nodes)
	}
	if second.NextCursor != "" {
		t.Fatalf("page 2 cursor = %q, want none", second.NextCursor)
	}

	// A second group with two rows sorted by name: Charlie before Golf.
	probation, err := repo.SearchPage(ctx, scope, NodeSearchInput{
		Limit: 1, Sort: NodeSortName, Dir: NodeSortAsc,
		GroupBy: NodeGroupTier, Group: "probation",
	})
	if err != nil || len(probation.Nodes) != 1 {
		t.Fatalf("probation page 1 = %+v, err=%v", probation.Nodes, err)
	}
	if probation.Nodes[0].ID != ids["Charlie"] {
		t.Fatalf("probation page 1 = %s, want Charlie", probation.Nodes[0].ID)
	}
	if probation.NextCursor == "" {
		t.Fatal("probation cursor missing")
	}
	probation2, err := repo.SearchPage(ctx, scope, NodeSearchInput{
		Limit: 1, Sort: NodeSortName, Dir: NodeSortAsc, Cursor: probation.NextCursor,
		GroupBy: NodeGroupTier, Group: "probation",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(probation2.Nodes) != 1 || probation2.Nodes[0].ID != ids["Golf"] {
		t.Fatalf("probation page 2 = %+v, want Golf", probation2.Nodes)
	}
}

// TestNodeGroupPlanIntegration EXPLAINs the exact grouping SQL for every
// dimension. The tenant holds 2k nodes inside a 50k-row multi-tenant table, so
// the tenant predicate stays selective and the planner must reach the rows
// through a tenant-leading index. At the 300k design scale a single-tenant
// full aggregation is a legitimate sequential scan; this fixture pins the
// multi-tenant access path instead.
func TestNodeGroupPlanIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Node group plans")
	defer cleanup()
	bulkScope, bulkCleanup := newPoolTestTenant(t, s, "Node group plans bulk")
	defer bulkCleanup()

	seed := func(tenantID, prefix string, high int) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, `
			INSERT INTO nodes
			  (id, tenant_id, identity_hash, protocol, server, port, display_name, visibility,
			   trust_class, tier, source_category, enabled, last_seen_at, tag_keys, metric_country)
			SELECT md5($2 || '-' || i)::uuid, $1::uuid, $2 || '-' || i,
			       (ARRAY['vless','vmess','trojan','ss'])[1+(i%4)],
			       'group-'||lpad(i::text,5,'0'), 443, 'node-'||lpad(i::text,5,'0'),
			       (ARRAY['private','public'])[1+(i%2)],
			       (ARRAY['T0','T1','T2','T3','T4'])[1+(i%5)],
			       (ARRAY['core','good','probation','flaky','dead','archived'])[1+(i%6)],
			       (ARRAY['paid_subscription','public_free','wild','unclassified'])[1+(i%4)],
			       i%2=0,
			       timestamptz '2026-01-01 00:00:00+00' + make_interval(secs=>i),
			       ARRAY[]::text[],
			       CASE WHEN i%7=0 THEN NULL
			            ELSE (ARRAY['JP','US','SG','DE'])[1+(i%4)] END
			FROM generate_series(0,$3) i`,
			tenantID, prefix, high); err != nil {
			t.Fatalf("seed plan nodes %s: %v", prefix, err)
		}
	}
	// Random prefixes keep the md5-derived node UUIDs unique across processes
	// that share TEST_DATABASE_URL: a fixed prefix would make two overlapping
	// runs insert the same nodes_pkey values and conflict.
	prefix := "group-plan-" + uuid.NewString()
	seed(scope.TenantID, prefix, 1999)
	seed(bulkScope.TenantID, prefix+"-bulk", 49999)
	if _, err := s.pool.Exec(ctx, `ANALYZE nodes`); err != nil {
		t.Fatalf("analyze nodes: %v", err)
	}
	t.Cleanup(func() {
		cleanup()
		bulkCleanup()
		_, _ = s.pool.Exec(context.Background(), `ANALYZE nodes`)
	})

	where, qArgs, err := buildNodeWhere("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	args := append([]any{scope.TenantID}, qArgs...)
	for _, dimension := range []NodeGroupKey{
		NodeGroupTier, NodeGroupProtocol, NodeGroupTrust, NodeGroupVisibility,
		NodeGroupSourceCategory, NodeGroupCountry, NodeGroupEnabled,
	} {
		t.Run(string(dimension), func(t *testing.T) {
			expr, ok := nodeGroupExpr(dimension)
			if !ok {
				t.Fatalf("no expression for %s", dimension)
			}
			rows, err := s.pool.Query(ctx, "EXPLAIN "+buildNodeGroupQuery(where, expr), args...)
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
			if strings.Contains(text, "Seq Scan on nodes") {
				t.Fatalf("%s grouping scans nodes sequentially:\n%s", dimension, text)
			}
			if !strings.Contains(text, "Index") {
				t.Fatalf("%s grouping plan has no index access:\n%s", dimension, text)
			}
		})
	}
}

// TestValidateNodeGroup pins the group-value domain independently of the
// database: enabled accepts only the canonical boolean text, country accepts
// the empty unknown bucket, and no dimension accepts a NUL byte or invalid
// UTF-8 (PostgreSQL text can store neither).
func TestValidateNodeGroup(t *testing.T) {
	invalidUTF8 := string([]byte{0xff})
	valid := []struct {
		key   NodeGroupKey
		value string
	}{
		{NodeGroupTier, "core"},
		{NodeGroupProtocol, "vless"},
		{NodeGroupTrust, "T4"},
		{NodeGroupVisibility, "private"},
		{NodeGroupSourceCategory, SourceCategoryPaidSubscription},
		{NodeGroupCountry, ""},
		{NodeGroupCountry, "JP"},
		{NodeGroupEnabled, "true"},
		{NodeGroupEnabled, "false"},
	}
	for _, tc := range valid {
		if err := ValidateNodeGroup(tc.key, tc.value); err != nil {
			t.Errorf("ValidateNodeGroup(%s, %q) = %v, want nil", tc.key, tc.value, err)
		}
	}
	invalid := []struct {
		key   NodeGroupKey
		value string
	}{
		{NodeGroupTier, ""},
		{NodeGroupProtocol, "vless\x00"},
		{NodeGroupTrust, "T1\x00"},
		{NodeGroupVisibility, invalidUTF8},
		{NodeGroupSourceCategory, invalidUTF8},
		{NodeGroupCountry, "\x00"},
		{NodeGroupCountry, invalidUTF8},
		{NodeGroupEnabled, "TRUE"},
		{NodeGroupEnabled, "yes"},
		{NodeGroupEnabled, "true\x00"},
	}
	for _, tc := range invalid {
		if err := ValidateNodeGroup(tc.key, tc.value); !errors.Is(err, ErrInvalidGroup) {
			t.Errorf("ValidateNodeGroup(%s, %q) = %v, want ErrInvalidGroup", tc.key, tc.value, err)
		}
	}
	if err := ValidateNodeGroup(NodeGroupKey("bogus"), "x"); !errors.Is(err, ErrInvalidGroupBy) {
		t.Errorf("unknown dimension error = %v, want ErrInvalidGroupBy", err)
	}
}
