package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func newPoolTestTenant(t *testing.T, s *Store, name string) (TenantScope, func()) {
	t.Helper()
	tenantID := uuid.NewString()
	tenants := NewTenantRepository(s)
	if err := tenants.EnsureDefault(context.Background(), Tenant{
		ID: tenantID, Name: name, Slug: "pool-" + tenantID[:8],
	}); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	scope := TenantScope{TenantID: tenantID}
	return scope, func() { _ = tenants.Delete(context.Background(), scope) }
}

func insertPoolTestNode(t *testing.T, s *Store, tenantID, server, display, visibility, trust, tier string, enabled, archived bool, tags []string) string {
	t.Helper()
	id := uuid.NewString()
	if tags == nil {
		tags = []string{}
	}
	var archivedAt any
	if archived {
		archivedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(context.Background(),
		`INSERT INTO nodes
		 (id, tenant_id, identity_hash, protocol, server, port, display_name,
		  visibility, trust_class, tier, enabled, archived_at, tag_keys)
		 VALUES ($1,$2,$3,'vless',$4,443,$5,$6,$7,$8,$9,$10,$11)`,
		id, tenantID, id, server, display, visibility, trust, tier, enabled, archivedAt, tags)
	if err != nil {
		t.Fatalf("insert node %s: %v", server, err)
	}
	return id
}

func TestPoolsMigration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var table *string
	if err := s.pool.QueryRow(ctx, `SELECT to_regclass('pools')::text`).Scan(&table); err != nil {
		t.Fatal(err)
	}
	if table == nil {
		t.Fatal("pools table is missing; run migrations")
	}

	// Two unique constraints (tenant,id and tenant,listen_port) plus two foreign
	// keys (tenant, and tenant-scoped saved query).
	var constraints int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_constraint
		 WHERE conrelid = 'pools'::regclass AND contype IN ('u','f')`).Scan(&constraints); err != nil {
		t.Fatal(err)
	}
	if constraints < 4 {
		t.Fatalf("pools constraints = %d, want two unique and two foreign keys", constraints)
	}
}

func TestPoolRepositoryCRUDIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scopeA, cleanupA := newPoolTestTenant(t, s, "Pool A")
	defer cleanupA()
	scopeB, cleanupB := newPoolTestTenant(t, s, "Pool B")
	defer cleanupB()

	repo := NewPoolRepository(s)
	saved, err := NewSavedQueryRepository(s).Create(ctx, scopeA, "pool saved", "proto:vless")
	if err != nil {
		t.Fatal(err)
	}

	created, err := repo.Create(ctx, scopeA, CreatePoolInput{
		Name: "Japan", Expression: "proto:vless", Strategy: PoolStrategyURLTest,
		MinTrustClass: "T1", MaxNodes: 100, ListenAddr: "127.0.0.1",
		ListenPort: 18080, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.TenantID != scopeA.TenantID || created.Strategy != PoolStrategyURLTest {
		t.Fatalf("created pool = %+v", created)
	}
	if !created.Enabled || created.MaxNodes != 100 || created.ListenAddr != "127.0.0.1" {
		t.Fatalf("created pool fields = %+v", created)
	}

	// A saved query is snapshotted so editing it later cannot change the pool.
	fromSaved, err := repo.Create(ctx, scopeA, CreatePoolInput{
		Name: "Saved", SavedQueryID: saved.ID, Strategy: PoolStrategySelect,
		MinTrustClass: "T2", ListenPort: 18081, Enabled: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if fromSaved.Expression != saved.Expression || fromSaved.SavedQueryID != saved.ID {
		t.Fatalf("saved query snapshot = %+v", fromSaved)
	}
	if fromSaved.ListenAddr != DefaultPoolListenAddr || fromSaved.MaxNodes != DefaultPoolMaxNodes {
		t.Fatalf("defaults = %+v", fromSaved)
	}

	// The same tenant cannot reuse a listen port.
	if _, err := repo.Create(ctx, scopeA, CreatePoolInput{
		Name: "Dup", Expression: "proto:vless", Strategy: PoolStrategySelect,
		MinTrustClass: "T1", ListenPort: 18080, Enabled: true,
	}); !errors.Is(err, ErrPoolPortInUse) {
		t.Fatalf("duplicate port = %v, want ErrPoolPortInUse", err)
	}
	// A different tenant may use the same port.
	if _, err := repo.Create(ctx, scopeB, CreatePoolInput{
		Name: "Other", Expression: "proto:vless", Strategy: PoolStrategySelect,
		MinTrustClass: "T1", ListenPort: 18080, Enabled: true,
	}); err != nil {
		t.Fatalf("same port in another tenant: %v", err)
	}

	list, err := repo.List(ctx, scopeA)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("tenant A pools = %d, want 2", len(list))
	}
	got, err := repo.Get(ctx, scopeA, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Japan" {
		t.Fatalf("get pool = %+v", got)
	}

	// Cross-tenant reads and deletes never find the row.
	if _, err := repo.Get(ctx, scopeB, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant get = %v, want ErrNotFound", err)
	}
	listB, err := repo.List(ctx, scopeB)
	if err != nil {
		t.Fatal(err)
	}
	if len(listB) != 1 || listB[0].Name != "Other" {
		t.Fatalf("tenant B list leaked %+v", listB)
	}
	if err := repo.Delete(ctx, scopeB, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant delete = %v, want ErrNotFound", err)
	}

	if err := repo.Delete(ctx, scopeA, created.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, scopeA, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete = %v, want ErrNotFound", err)
	}
}

func TestPoolRepositoryValidationIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scopeA, cleanupA := newPoolTestTenant(t, s, "Pool Validation A")
	defer cleanupA()
	scopeB, cleanupB := newPoolTestTenant(t, s, "Pool Validation B")
	defer cleanupB()
	repo := NewPoolRepository(s)

	base := CreatePoolInput{
		Name: "Valid", Expression: "proto:vless", Strategy: PoolStrategySelect,
		MinTrustClass: "T1", ListenPort: 18100, Enabled: true,
	}
	cases := []struct {
		name   string
		mutate func(*CreatePoolInput)
	}{
		{"empty name", func(in *CreatePoolInput) { in.Name = "  " }},
		{"control name", func(in *CreatePoolInput) { in.Name = "bad\nname" }},
		{"bad strategy", func(in *CreatePoolInput) { in.Strategy = "random" }},
		{"bad trust", func(in *CreatePoolInput) { in.MinTrustClass = "T5" }},
		{"bad max", func(in *CreatePoolInput) { in.MaxNodes = MaxPoolNodes + 1 }},
		{"bad addr", func(in *CreatePoolInput) { in.ListenAddr = "localhost" }},
		{"bad port", func(in *CreatePoolInput) { in.ListenPort = 0 }},
		{"bad expression", func(in *CreatePoolInput) { in.Expression = "proto:" }},
	}
	for _, tc := range cases {
		in := base
		tc.mutate(&in)
		if _, err := repo.Create(ctx, scopeA, in); err == nil {
			t.Fatalf("%s: invalid pool was accepted", tc.name)
		}
	}

	savedB, err := NewSavedQueryRepository(s).Create(ctx, scopeB, "B saved", "proto:vless")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Create(ctx, scopeA, CreatePoolInput{
		Name: "Cross", SavedQueryID: savedB.ID, Strategy: PoolStrategySelect,
		MinTrustClass: "T1", ListenPort: 18101, Enabled: true,
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant saved query = %v, want ErrNotFound", err)
	}
}

func TestPoolNodesIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scopeA, cleanupA := newPoolTestTenant(t, s, "Pool Nodes A")
	defer cleanupA()
	scopeB, cleanupB := newPoolTestTenant(t, s, "Pool Nodes B")
	defer cleanupB()

	alpha := insertPoolTestNode(t, s, scopeA.TenantID, "alpha.example.com", "Alpha", "public", "T0", "core", true, false, nil)
	beta := insertPoolTestNode(t, s, scopeA.TenantID, "beta.example.com", "Beta", "private", "T1", "good", true, false, nil)
	gamma := insertPoolTestNode(t, s, scopeA.TenantID, "gamma.example.com", "Gamma", "private", "T2", "probation", true, false, nil)
	insertPoolTestNode(t, s, scopeA.TenantID, "deadtier.example.com", "DeadTier", "public", "T0", "dead", true, false, nil)
	insertPoolTestNode(t, s, scopeA.TenantID, "blocked.example.com", "Blocked", "public", "T0", "core", true, false, []string{"flag:blocked"})
	insertPoolTestNode(t, s, scopeA.TenantID, "archived.example.com", "Archived", "public", "T0", "archived", true, true, nil)
	insertPoolTestNode(t, s, scopeA.TenantID, "dead.example.com", "Dead", "public", "T0", "core", false, false, nil)
	insertPoolTestNode(t, s, scopeB.TenantID, "other.example.com", "Other", "public", "T0", "core", true, false, nil)

	repo := NewPoolRepository(s)

	// T1 permits T0 and T1. Private nodes are allowed; blocked, archived and
	// disabled nodes are not.
	nodes, err := repo.PoolNodes(ctx, scopeA, "", 100, "T1")
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 || nodes[0].ID != alpha || nodes[1].ID != beta {
		t.Fatalf("T1 nodes = %+v, want alpha,beta (private allowed)", nodes)
	}
	if nodes[1].Visibility != "private" {
		t.Fatalf("private node excluded: %+v", nodes[1])
	}

	// T2 widens the ceiling; T0 does not include T1.
	nodes, err = repo.PoolNodes(ctx, scopeA, "", 100, "T2")
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 3 || nodes[2].ID != gamma {
		t.Fatalf("T2 nodes = %+v", nodes)
	}
	nodes, err = repo.PoolNodes(ctx, scopeA, "", 100, "T0")
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 || nodes[0].ID != alpha {
		t.Fatalf("T0 nodes = %+v, want only alpha", nodes)
	}

	// Expressions filter further; vis:private is legal for authenticated pools.
	nodes, err = repo.PoolNodes(ctx, scopeA, "vis:private", 100, "T4")
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 || nodes[0].ID != beta || nodes[1].ID != gamma {
		t.Fatalf("vis:private nodes = %+v", nodes)
	}
	nodes, err = repo.PoolNodes(ctx, scopeA, "proto:vless AND NOT vis:private", 100, "T4")
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 || nodes[0].ID != alpha {
		t.Fatalf("expression nodes = %+v", nodes)
	}

	// Deterministic cap by display-name order.
	nodes, err = repo.PoolNodes(ctx, scopeA, "", 1, "T4")
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 || nodes[0].ID != alpha {
		t.Fatalf("capped nodes = %+v", nodes)
	}

	// Tenant isolation.
	nodes, err = repo.PoolNodes(ctx, scopeB, "", 100, "T4")
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 || nodes[0].Server != "other.example.com" {
		t.Fatalf("tenant B nodes = %+v", nodes)
	}

	// Dynamic repair: a node that becomes dead disappears, and a new eligible
	// node appears, without changing the pool row.
	if _, err := s.pool.Exec(ctx,
		`UPDATE nodes SET tier='dead' WHERE tenant_id=$1 AND id=$2`,
		scopeA.TenantID, beta); err != nil {
		t.Fatal(err)
	}
	nodes, err = repo.PoolNodes(ctx, scopeA, "", 100, "T4")
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 || nodes[0].ID != alpha || nodes[1].ID != gamma {
		t.Fatalf("nodes after beta died = %+v, want alpha,gamma", nodes)
	}
	if _, err := s.pool.Exec(ctx,
		`UPDATE nodes SET tier='good' WHERE tenant_id=$1 AND id=$2`,
		scopeA.TenantID, beta); err != nil {
		t.Fatal(err)
	}
	delta := insertPoolTestNode(t, s, scopeA.TenantID, "delta.example.com", "Delta", "public", "T1", "good", true, false, nil)
	nodes, err = repo.PoolNodes(ctx, scopeA, "", 100, "T4")
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 4 || nodes[0].ID != alpha || nodes[1].ID != beta || nodes[2].ID != delta || nodes[3].ID != gamma {
		t.Fatalf("nodes after repair = %+v, want alpha,beta,delta,gamma", nodes)
	}

	// Validation.
	if _, err := repo.PoolNodes(ctx, scopeA, "", 100, "T9"); err == nil {
		t.Fatal("invalid trust was accepted")
	}
	if _, err := repo.PoolNodes(ctx, scopeA, "", MaxPoolNodes+1, "T1"); err == nil {
		t.Fatal("oversized max was accepted")
	}
	if _, err := repo.PoolNodes(ctx, scopeA, "proto:", 100, "T1"); err == nil {
		t.Fatal("invalid expression was accepted")
	}
	if _, err := repo.PoolNodes(ctx, TenantScope{TenantID: "not-a-uuid"}, "", 100, "T1"); err == nil {
		t.Fatal("invalid scope was accepted")
	}
}

func TestPoolUpdateSettingsIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	scope, cleanup := newPoolTestTenant(t, s, "Pool settings")
	defer cleanup()

	repo := NewPoolRepository(s)
	pool, err := repo.Create(ctx, scope, CreatePoolInput{
		Name: "settings-before", Strategy: PoolStrategySelect, MinTrustClass: "T4",
		MaxNodes: 10, ListenAddr: "127.0.0.1", ListenPort: 19191, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	name := "settings-after"
	strategy := PoolStrategyFallback
	trust := "T2"
	maxNodes := 25
	enabled := false
	updated, err := repo.UpdateSettings(ctx, scope, pool.ID, UpdatePoolSettingsInput{
		Name: &name, Strategy: &strategy, MinTrustClass: &trust, MaxNodes: &maxNodes, Enabled: &enabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != name || updated.Strategy != strategy || updated.MinTrustClass != trust || updated.MaxNodes != maxNodes || updated.Enabled {
		t.Fatalf("updated pool = %+v", updated)
	}
	loaded, err := repo.Get(ctx, scope, pool.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Name != name || loaded.Strategy != strategy || loaded.Enabled {
		t.Fatalf("stored pool = %+v", loaded)
	}

	otherScope, otherCleanup := newPoolTestTenant(t, s, "Pool settings other")
	defer otherCleanup()
	if _, err := repo.UpdateSettings(ctx, otherScope, pool.ID, UpdatePoolSettingsInput{Name: &name}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant update = %v, want ErrNotFound", err)
	}
	bad := "not-a-strategy"
	if _, err := repo.UpdateSettings(ctx, scope, pool.ID, UpdatePoolSettingsInput{Strategy: &bad}); err == nil {
		t.Fatal("invalid strategy was accepted")
	}
}
