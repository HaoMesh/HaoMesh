package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func insertTestSourceSnapshot(t *testing.T, s *Store, tenantID, sourceID string) string {
	t.Helper()
	id := uuid.NewString()
	_, err := s.pool.Exec(context.Background(),
		`INSERT INTO source_snapshots (id, tenant_id, source_id, status)
		 VALUES ($1,$2,$3,'success')`,
		id, tenantID, sourceID)
	if err != nil {
		t.Fatalf("insert snapshot: %v", err)
	}
	return id
}

// applyTestNodes imports the given servers through source. The identity hash is
// derived from the server so importing the same server through another source
// resolves to the same node, exactly like a real multi-source sighting.
func applyTestNodes(t *testing.T, s *Store, scope TenantScope, source *Source, servers ...string) IngestResult {
	t.Helper()
	snapshotID := insertTestSourceSnapshot(t, s, scope.TenantID, source.ID)
	nodes := make([]NodeInput, 0, len(servers))
	sightings := make([]SightingInput, 0, len(servers))
	for i, server := range servers {
		nodes = append(nodes, NodeInput{
			ID:           uuid.NewString(),
			IdentityHash: "test:" + server,
			Protocol:     "vless",
			Server:       server,
			Port:         443,
			Visibility:   source.Visibility,
			TrustClass:   source.TrustClass,
		})
		sightings = append(sightings, SightingInput{
			NodeIndex:  i,
			Name:       server,
			TrustClass: source.TrustClass,
			Visibility: source.Visibility,
		})
	}
	result, err := NewIngestRepository(s).Apply(context.Background(), scope, source.ID, snapshotID, nodes, sightings, nil)
	if err != nil {
		t.Fatalf("apply ingest: %v", err)
	}
	return result
}

func loadNodeDerived(t *testing.T, s *Store, tenantID, server string) (category, visibility, trust string) {
	t.Helper()
	err := s.pool.QueryRow(context.Background(),
		`SELECT source_category, visibility, trust_class
		 FROM nodes WHERE tenant_id=$1 AND server=$2`, tenantID, server).
		Scan(&category, &visibility, &trust)
	if err != nil {
		t.Fatalf("load node %s: %v", server, err)
	}
	return category, visibility, trust
}

func TestSourceCategoryDefaultsAndValidationIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Source category defaults")
	defer cleanup()
	repo := NewSourceRepository(s)

	source, err := repo.Create(ctx, scope, Source{
		Name: "default", Kind: "manual", Visibility: "private", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if source.Category != SourceCategoryUnclassified {
		t.Fatalf("default category = %q, want %q", source.Category, SourceCategoryUnclassified)
	}
	loaded, err := repo.Get(ctx, scope, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Category != SourceCategoryUnclassified {
		t.Fatalf("stored default category = %q", loaded.Category)
	}

	paid, err := repo.Create(ctx, scope, Source{
		Name: "paid", Kind: "manual", Visibility: "public", TrustClass: "T1",
		Category: SourceCategoryPaidSubscription, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if paid.Category != SourceCategoryPaidSubscription {
		t.Fatalf("created category = %q", paid.Category)
	}

	// Invalid categories are rejected by the store, not only by the API.
	if _, err := repo.Create(ctx, scope, Source{
		Name: "bad", Kind: "manual", Visibility: "private", TrustClass: "T1",
		Category: "paid", Enabled: true,
	}); err == nil {
		t.Fatal("invalid category was accepted on create")
	}
	if _, err := repo.Update(ctx, scope, source.ID, SourceUpdate{Category: stringPtr("paid")}); err == nil {
		t.Fatal("invalid category was accepted on update")
	}

	wild := SourceCategoryWild
	updated, err := repo.Update(ctx, scope, source.ID, SourceUpdate{Category: &wild})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Category != SourceCategoryWild {
		t.Fatalf("updated category = %q", updated.Category)
	}

	otherScope, otherCleanup := newPoolTestTenant(t, s, "Source category other")
	defer otherCleanup()
	if _, err := repo.Get(ctx, otherScope, source.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant get = %v, want ErrNotFound", err)
	}
	if _, err := repo.Update(ctx, otherScope, source.ID, SourceUpdate{Category: stringPtr(SourceCategoryPublicFree)}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant update = %v, want ErrNotFound", err)
	}
}

func stringPtr(value string) *string { return &value }

func TestNodeSourceCategoryDerivationIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Source category derivation")
	defer cleanup()
	repo := NewSourceRepository(s)
	newSource := func(name string, category string) *Source {
		t.Helper()
		source, err := repo.Create(ctx, scope, Source{
			Name: name, Kind: "manual", Visibility: "private", TrustClass: "T1",
			Category: category, Enabled: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		return source
	}

	free := newSource("free", SourceCategoryPublicFree)
	wild := newSource("wild", SourceCategoryWild)
	paid := newSource("paid", SourceCategoryPaidSubscription)
	unclassified := newSource("unclassified", SourceCategoryUnclassified)

	// Single source.
	applyTestNodes(t, s, scope, free, "single.example.com")
	if category, _, _ := loadNodeDerived(t, s, scope.TenantID, "single.example.com"); category != SourceCategoryPublicFree {
		t.Fatalf("single-source category = %q", category)
	}

	// public_free outranks wild.
	applyTestNodes(t, s, scope, wild, "single.example.com")
	if category, _, _ := loadNodeDerived(t, s, scope.TenantID, "single.example.com"); category != SourceCategoryPublicFree {
		t.Fatalf("public_free/wild category = %q", category)
	}

	// paid outranks public_free regardless of ingest order.
	applyTestNodes(t, s, scope, paid, "paid.example.com")
	applyTestNodes(t, s, scope, free, "paid.example.com")
	if category, _, _ := loadNodeDerived(t, s, scope.TenantID, "paid.example.com"); category != SourceCategoryPaidSubscription {
		t.Fatalf("paid/public_free category = %q", category)
	}

	// unclassified outranks wild.
	applyTestNodes(t, s, scope, wild, "unclassified.example.com")
	applyTestNodes(t, s, scope, unclassified, "unclassified.example.com")
	if category, _, _ := loadNodeDerived(t, s, scope.TenantID, "unclassified.example.com"); category != SourceCategoryUnclassified {
		t.Fatalf("unclassified/wild category = %q", category)
	}

	// A node whose only sighting becomes inactive falls back to unclassified.
	goneSource := newSource("gone", SourceCategoryPaidSubscription)
	applyTestNodes(t, s, scope, goneSource, "gone.example.com")
	if category, _, _ := loadNodeDerived(t, s, scope.TenantID, "gone.example.com"); category != SourceCategoryPaidSubscription {
		t.Fatalf("gone node before removal = %q", category)
	}
	applyTestNodes(t, s, scope, goneSource)
	if category, _, _ := loadNodeDerived(t, s, scope.TenantID, "gone.example.com"); category != SourceCategoryUnclassified {
		t.Fatalf("node without active sightings = %q, want unclassified", category)
	}
}

func TestSourceAttributePropagationIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Source attribute propagation")
	defer cleanup()
	repo := NewSourceRepository(s)
	create := func(name, visibility, trust, category string) *Source {
		t.Helper()
		source, err := repo.Create(ctx, scope, Source{
			Name: name, Kind: "manual", Visibility: visibility, TrustClass: trust,
			Category: category, Enabled: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		return source
	}

	sourceA := create("A", "private", "T1", SourceCategoryPaidSubscription)
	sourceB := create("B", "private", "T2", SourceCategoryWild)
	applyTestNodes(t, s, scope, sourceA, "shared.example.com")
	applyTestNodes(t, s, scope, sourceB, "shared.example.com")

	category, visibility, trust := loadNodeDerived(t, s, scope.TenantID, "shared.example.com")
	if category != SourceCategoryPaidSubscription || visibility != "private" || trust != "T2" {
		t.Fatalf("initial node = %q/%q/%q", category, visibility, trust)
	}

	// B becomes public, T0, public_free: visibility stays private because A is
	// private; trust drops from T2 to T1 (the old ingest merge only ever raised
	// trust); category stays paid because A outranks B.
	public := "public"
	t0 := "T0"
	free := SourceCategoryPublicFree
	if _, err := repo.Update(ctx, scope, sourceB.ID, SourceUpdate{
		Visibility: &public, TrustClass: &t0, Category: &free,
	}); err != nil {
		t.Fatal(err)
	}
	category, visibility, trust = loadNodeDerived(t, s, scope.TenantID, "shared.example.com")
	if category != SourceCategoryPaidSubscription || visibility != "private" || trust != "T1" {
		t.Fatalf("after B update = %q/%q/%q, want paid/private/T1", category, visibility, trust)
	}

	// A becomes public and T4/wild: visibility rises to public, trust follows
	// the least-trusted active source (T4), category falls back to public_free
	// because B outranks A.
	t4 := "T4"
	wild := SourceCategoryWild
	if _, err := repo.Update(ctx, scope, sourceA.ID, SourceUpdate{
		Visibility: &public, TrustClass: &t4, Category: &wild,
	}); err != nil {
		t.Fatal(err)
	}
	category, visibility, trust = loadNodeDerived(t, s, scope.TenantID, "shared.example.com")
	if category != SourceCategoryPublicFree || visibility != "public" || trust != "T4" {
		t.Fatalf("after A update = %q/%q/%q, want public_free/public/T4", category, visibility, trust)
	}

	// A node without an active sighting of the edited source keeps its values.
	lonelyID := insertPoolTestNode(t, s, scope.TenantID, "lonely.example.com", "Lonely", "private", "T3", "good", true, false, nil)
	_ = lonelyID
	paid := SourceCategoryPaidSubscription
	if _, err := repo.Update(ctx, scope, sourceA.ID, SourceUpdate{Category: &paid}); err != nil {
		t.Fatal(err)
	}
	category, visibility, trust = loadNodeDerived(t, s, scope.TenantID, "lonely.example.com")
	if category != SourceCategoryUnclassified || visibility != "private" || trust != "T3" {
		t.Fatalf("node without source sighting changed = %q/%q/%q", category, visibility, trust)
	}

	// Cross-tenant edits are rejected and leave the node untouched.
	otherScope, otherCleanup := newPoolTestTenant(t, s, "Source attribute other")
	defer otherCleanup()
	if _, err := repo.Update(ctx, otherScope, sourceA.ID, SourceUpdate{TrustClass: &t0}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant update = %v, want ErrNotFound", err)
	}
	_, _, trust = loadNodeDerived(t, s, scope.TenantID, "shared.example.com")
	if trust != "T4" {
		t.Fatalf("cross-tenant update changed trust to %q", trust)
	}
}

func TestNodeSearchSourceCategoryAndActiveSourceIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Source category search")
	defer cleanup()
	repo := NewSourceRepository(s)
	source, err := repo.Create(ctx, scope, Source{
		Name: "search", Kind: "manual", Visibility: "private", TrustClass: "T1",
		Category: SourceCategoryPublicFree, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	paidID := insertShareNodeWithCategory(t, s, scope.TenantID, "vless", "paid.example.com", "Paid", "public", SourceCategoryPaidSubscription, nil)
	wildID := insertShareNodeWithCategory(t, s, scope.TenantID, "vless", "wild.example.com", "Wild", "public", SourceCategoryWild, nil)
	activeID := insertShareNodeWithCategory(t, s, scope.TenantID, "vless", "active.example.com", "Active", "private", SourceCategoryUnclassified, nil)
	inactiveID := insertShareNodeWithCategory(t, s, scope.TenantID, "vless", "inactive.example.com", "Inactive", "private", SourceCategoryUnclassified, nil)

	for _, row := range []struct {
		nodeID string
		active bool
	}{
		{activeID, true},
		{inactiveID, false},
	} {
		if _, err := s.pool.Exec(ctx,
			`INSERT INTO sightings (tenant_id, source_id, node_id, trust_class, visibility, active)
			 VALUES ($1,$2,$3,'T1','private',$4)`,
			scope.TenantID, source.ID, row.nodeID, row.active); err != nil {
			t.Fatal(err)
		}
	}

	nodes := NewNodeRepository(s)
	paidNodes, _, err := nodes.Search(ctx, scope, "srccat:paid_subscription", 50, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(paidNodes) != 1 || paidNodes[0].ID != paidID {
		t.Fatalf("srccat paid = %+v", paidNodes)
	}
	aliasNodes, _, err := nodes.Search(ctx, scope, "sourcecategory:wild", 50, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(aliasNodes) != 1 || aliasNodes[0].ID != wildID {
		t.Fatalf("sourcecategory wild = %+v", aliasNodes)
	}

	// src: only matches an active sighting; the inactive row must not surface.
	bySource, _, err := nodes.Search(ctx, scope, "src:"+source.ID, 50, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(bySource) != 1 || bySource[0].ID != activeID {
		t.Fatalf("src active filter = %+v", bySource)
	}

	if _, _, err := nodes.Search(ctx, scope, "srccat:paid", 50, ""); err == nil {
		t.Fatal("invalid srccat value did not fail")
	}

	otherScope, otherCleanup := newPoolTestTenant(t, s, "Source category search other")
	defer otherCleanup()
	if otherNodes, _, err := nodes.Search(ctx, otherScope, "srccat:paid_subscription", 50, ""); err != nil || len(otherNodes) != 0 {
		t.Fatalf("cross-tenant search = %+v, %v", otherNodes, err)
	}
}

func TestSystemTagSourceCleanupIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "System tag source cleanup")
	defer cleanup()
	nodeID := insertPoolTestNode(t, s, scope.TenantID, "tags.example.com", "Tags", "private", "T2", "good", true, false, nil)
	tags := NewTagRepository(s)
	if err := tags.ApplyManualTags(ctx, scope, nodeID,
		[]TagKey{{Namespace: "custom", Value: "keep"}}, nil); err != nil {
		t.Fatal(err)
	}

	sourceOne := uuid.NewString()
	sourceTwo := uuid.NewString()
	if err := tags.ApplySystemTagsForNodes(ctx, scope, sourceOne, []string{nodeID}); err != nil {
		t.Fatal(err)
	}
	keys := loadTagKeys(t, s, scope.TenantID, nodeID)
	if !keys["src:"+sourceOne] {
		t.Fatalf("missing src:sourceOne in %v", keys)
	}
	if !keys["custom:keep"] {
		t.Fatalf("manual tag disappeared in %v", keys)
	}

	if err := tags.ApplySystemTagsForNodes(ctx, scope, sourceTwo, []string{nodeID}); err != nil {
		t.Fatal(err)
	}
	keys = loadTagKeys(t, s, scope.TenantID, nodeID)
	if keys["src:"+sourceOne] {
		t.Fatalf("stale src tag survived: %v", keys)
	}
	if !keys["src:"+sourceTwo] {
		t.Fatalf("missing src:sourceTwo in %v", keys)
	}
	if !keys["custom:keep"] {
		t.Fatalf("manual tag disappeared after resourcing: %v", keys)
	}
}

func loadTagKeys(t *testing.T, s *Store, tenantID, nodeID string) map[string]bool {
	t.Helper()
	var values []string
	if err := s.pool.QueryRow(context.Background(),
		`SELECT tag_keys FROM nodes WHERE tenant_id=$1 AND id=$2`, tenantID, nodeID).
		Scan(&values); err != nil {
		t.Fatalf("load tag keys: %v", err)
	}
	out := make(map[string]bool, len(values))
	for _, value := range values {
		out[value] = true
	}
	return out
}

func TestSourceCategoryMigrationShapeIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var nullable, columnDefault string
	if err := s.pool.QueryRow(ctx,
		`SELECT is_nullable, column_default FROM information_schema.columns
		 WHERE table_schema='public' AND table_name='sources' AND column_name='category'`).
		Scan(&nullable, &columnDefault); err != nil {
		t.Fatalf("sources.category missing: %v", err)
	}
	if nullable != "NO" || columnDefault != "'unclassified'::text" {
		t.Fatalf("sources.category = nullable %q default %q", nullable, columnDefault)
	}
	if err := s.pool.QueryRow(ctx,
		`SELECT is_nullable, column_default FROM information_schema.columns
		 WHERE table_schema='public' AND table_name='nodes' AND column_name='source_category'`).
		Scan(&nullable, &columnDefault); err != nil {
		t.Fatalf("nodes.source_category missing: %v", err)
	}
	if nullable != "NO" || columnDefault != "'unclassified'::text" {
		t.Fatalf("nodes.source_category = nullable %q default %q", nullable, columnDefault)
	}
	if err := s.pool.QueryRow(ctx,
		`SELECT is_nullable, column_default FROM information_schema.columns
		 WHERE table_schema='public' AND table_name='shares' AND column_name='allow_paid'`).
		Scan(&nullable, &columnDefault); err != nil {
		t.Fatalf("shares.allow_paid missing: %v", err)
	}
	if nullable != "NO" || columnDefault != "false" {
		t.Fatalf("shares.allow_paid = nullable %q default %q", nullable, columnDefault)
	}

	var indexes int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_indexes
		 WHERE schemaname='public' AND indexname IN
		   ('sources_tenant_category_idx', 'nodes_tenant_source_category_last_seen_idx')`).
		Scan(&indexes); err != nil {
		t.Fatal(err)
	}
	if indexes != 2 {
		t.Fatalf("category indexes = %d, want 2", indexes)
	}
}
