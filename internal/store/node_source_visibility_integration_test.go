package store

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestNodeCatalogHidesDisabledSourceNodesIntegration proves the Sources switch
// drives the node catalog. Nodes supplied only by a switched-off source leave
// the list, the stats, the facets and the group counts — including nodes the
// source contributed earlier whose sighting is no longer active. A node that
// another enabled source also lists (currently or previously) stays visible,
// nodes no source owns stay visible, and switching the source back on
// restores every node it contributed.
func TestNodeCatalogHidesDisabledSourceNodesIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	tenantID := uuid.NewString()
	tenants := NewTenantRepository(s)
	if err := tenants.EnsureDefault(ctx, Tenant{ID: tenantID, Name: "Source visibility", Slug: "src-vis-" + tenantID[:8]}); err != nil {
		t.Fatal(err)
	}
	scope := TenantScope{TenantID: tenantID}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	enabled := insertAliasTestSource(t, s, tenantID, "enabled-source", "manual", "public_free")
	disabled := insertAliasTestSource(t, s, tenantID, "disabled-source", "manual", "public_free")
	if _, err := s.pool.Exec(ctx,
		`UPDATE sources SET enabled=false WHERE tenant_id=$1 AND id=$2`, tenantID, disabled); err != nil {
		t.Fatalf("disable source: %v", err)
	}

	labels := []string{
		"onlyEnabled", "onlyDisabled", "both", "inactiveEnabled",
		"noSighting", "inactiveDisabled", "disabledActiveEnabledInactive",
	}
	ids := make(map[string]string, len(labels))
	for _, label := range labels {
		ids[label] = uuid.NewString()
		insertProbeNode(t, ctx, s, tenantID, ids[label], "vless", true)
	}
	now := time.Now().UTC()
	insertAliasTestSighting(t, s, tenantID, enabled, ids["onlyEnabled"], "only-enabled", true, now)
	insertAliasTestSighting(t, s, tenantID, disabled, ids["onlyDisabled"], "only-disabled", true, now)
	insertAliasTestSighting(t, s, tenantID, enabled, ids["both"], "both-enabled", true, now)
	insertAliasTestSighting(t, s, tenantID, disabled, ids["both"], "both-disabled", true, now)
	insertAliasTestSighting(t, s, tenantID, enabled, ids["inactiveEnabled"], "inactive-enabled", false, now)
	insertAliasTestSighting(t, s, tenantID, disabled, ids["inactiveDisabled"], "inactive-disabled", false, now)
	insertAliasTestSighting(t, s, tenantID, disabled, ids["disabledActiveEnabledInactive"], "disabled-active", true, now)
	insertAliasTestSighting(t, s, tenantID, enabled, ids["disabledActiveEnabledInactive"], "enabled-inactive", false, now)

	repo := NewNodeRepository(s)
	visibleIDs := func(t *testing.T) map[string]bool {
		t.Helper()
		res, err := repo.SearchPage(ctx, scope, NodeSearchInput{Limit: 200})
		if err != nil {
			t.Fatalf("search page: %v", err)
		}
		got := make(map[string]bool, len(res.Nodes))
		for _, n := range res.Nodes {
			got[n.ID] = true
		}
		return got
	}
	assertVisible := func(t *testing.T, want ...string) {
		t.Helper()
		got := visibleIDs(t)
		expect := make(map[string]bool, len(want))
		for _, label := range want {
			expect[ids[label]] = true
		}
		if len(got) != len(expect) {
			t.Fatalf("visible nodes = %d, want %d (%v)", len(got), len(expect), want)
		}
		for id := range expect {
			if !got[id] {
				t.Fatalf("expected node %s to be visible; want %v (got %v)", id, want, got)
			}
		}
		stats, err := repo.Stats(ctx, scope, "")
		if err != nil {
			t.Fatalf("stats: %v", err)
		}
		if int(stats.Total) != len(want) {
			t.Fatalf("stats total = %d, want %d", stats.Total, len(want))
		}
		facets, err := repo.Facets(ctx, scope, "")
		if err != nil {
			t.Fatalf("facets: %v", err)
		}
		var protocolTotal int64
		for _, v := range facets.Protocol {
			protocolTotal += v.Count
		}
		if protocolTotal != int64(len(want)) {
			t.Fatalf("facets protocol total = %d, want %d", protocolTotal, len(want))
		}
		groups, err := repo.GroupNodes(ctx, scope, "", NodeGroupProtocol)
		if err != nil {
			t.Fatalf("group nodes: %v", err)
		}
		if int(groups.Total) != len(want) {
			t.Fatalf("group total = %d, want %d", groups.Total, len(want))
		}
	}

	// Switched off: the source's own nodes, active or stale, are hidden.
	assertVisible(t, "onlyEnabled", "both", "inactiveEnabled", "noSighting", "disabledActiveEnabledInactive")

	// Switched back on: every node it contributed returns.
	if _, err := s.pool.Exec(ctx,
		`UPDATE sources SET enabled=true WHERE tenant_id=$1 AND id=$2`, tenantID, disabled); err != nil {
		t.Fatalf("enable source: %v", err)
	}
	assertVisible(t, "onlyEnabled", "onlyDisabled", "both", "inactiveEnabled", "noSighting", "inactiveDisabled", "disabledActiveEnabledInactive")

	// Archiving an enabled source withdraws the nodes no other enabled source supplies.
	if _, err := s.pool.Exec(ctx,
		`UPDATE sources SET archived_at=now() WHERE tenant_id=$1 AND id=$2`, tenantID, enabled); err != nil {
		t.Fatalf("archive source: %v", err)
	}
	assertVisible(t, "onlyDisabled", "both", "inactiveDisabled", "noSighting", "disabledActiveEnabledInactive")
}
