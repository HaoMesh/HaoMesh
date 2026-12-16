package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func newChainTestTenant(t *testing.T, s *Store, name string) (TenantScope, func()) {
	t.Helper()
	tenantID := uuid.NewString()
	tenants := NewTenantRepository(s)
	if err := tenants.EnsureDefault(context.Background(), Tenant{
		ID: tenantID, Name: name, Slug: "chain-" + tenantID[:8],
	}); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	scope := TenantScope{TenantID: tenantID}
	return scope, func() { _ = tenants.Delete(context.Background(), scope) }
}

type chainTestNode struct {
	Server      string
	DisplayName string
	Visibility  string
	Trust       string
	Tier        string
	Score       float64
	Enabled     bool
	Archived    bool
	Tags        []string
}

func insertChainTestNode(t *testing.T, s *Store, tenantID string, n chainTestNode) string {
	t.Helper()
	id := uuid.NewString()
	if n.Visibility == "" {
		n.Visibility = "private"
	}
	if n.Trust == "" {
		n.Trust = "T2"
	}
	if n.Tier == "" {
		n.Tier = "good"
	}
	if n.Tags == nil {
		n.Tags = []string{}
	}
	var archivedAt any
	if n.Archived {
		archivedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(context.Background(),
		`INSERT INTO nodes
		 (id, tenant_id, identity_hash, protocol, server, port, display_name,
		  visibility, trust_class, tier, score, enabled, archived_at, tag_keys)
		 VALUES ($1,$2,$3,'vless',$4,443,$5,$6,$7,$8,$9,$10,$11,$12)`,
		id, tenantID, id, n.Server, n.DisplayName, n.Visibility, n.Trust,
		n.Tier, n.Score, n.Enabled, archivedAt, n.Tags)
	if err != nil {
		t.Fatalf("insert node %s: %v", n.Server, err)
	}
	return id
}

func TestChainsMigrationIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	for _, table := range []string{"chains", "chain_hops"} {
		var name *string
		if err := s.pool.QueryRow(ctx, `SELECT to_regclass('`+table+`')::text`).Scan(&name); err != nil {
			t.Fatal(err)
		}
		if name == nil {
			t.Fatalf("%s table is missing; run migrations", table)
		}
	}
}

func TestChainRepositoryCRUDIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scopeA, cleanupA := newChainTestTenant(t, s, "Chain A")
	defer cleanupA()
	scopeB, cleanupB := newChainTestTenant(t, s, "Chain B")
	defer cleanupB()

	repo := NewChainRepository(s)
	created, err := repo.Create(ctx, scopeA, CreateChainInput{
		Name:    "Tokyo Loop",
		Enabled: true,
		Hops: []CreateChainHopInput{
			{Expression: "proto:vless"},
			{Expression: "vis:private"},
			{Expression: "trust:T1"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.TenantID != scopeA.TenantID || !created.Enabled {
		t.Fatalf("created chain = %+v", created)
	}
	if len(created.Hops) != 3 {
		t.Fatalf("hops = %d, want 3", len(created.Hops))
	}
	wantRoles := []string{ChainRoleEntry, ChainRoleRelay, ChainRoleExit}
	for i, hop := range created.Hops {
		if hop.Position != i+1 {
			t.Fatalf("hop %d position = %d", i, hop.Position)
		}
		if hop.Role != wantRoles[i] {
			t.Fatalf("hop %d role = %q, want %q", i, hop.Role, wantRoles[i])
		}
		if hop.ID == "" || hop.ChainID != created.ID || hop.TenantID != scopeA.TenantID {
			t.Fatalf("hop identity = %+v", hop)
		}
	}
	if created.Hops[1].SelectorExpression != "vis:private" {
		t.Fatalf("hop expression = %q", created.Hops[1].SelectorExpression)
	}

	got, err := repo.Get(ctx, scopeA, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Tokyo Loop" || len(got.Hops) != 3 || got.Hops[2].Role != ChainRoleExit {
		t.Fatalf("get chain = %+v", got)
	}

	list, err := repo.List(ctx, scopeA)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != created.ID || len(list[0].Hops) != 3 {
		t.Fatalf("list chains = %+v", list)
	}

	// Same name is a per-tenant conflict; another tenant may reuse it.
	if _, err := repo.Create(ctx, scopeA, CreateChainInput{
		Name: "Tokyo Loop", Hops: []CreateChainHopInput{
			{Expression: "proto:http"}, {Expression: "proto:http"},
		},
	}); !errors.Is(err, ErrChainNameTaken) {
		t.Fatalf("duplicate name = %v, want ErrChainNameTaken", err)
	}
	if _, err := repo.Create(ctx, scopeB, CreateChainInput{
		Name: "Tokyo Loop", Hops: []CreateChainHopInput{
			{Expression: "proto:vless"}, {Expression: "proto:vless"},
		},
	}); err != nil {
		t.Fatalf("same name in another tenant: %v", err)
	}

	// Cross-tenant reads and deletes never find the row.
	if _, err := repo.Get(ctx, scopeB, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant get = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, scopeB, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant delete = %v, want ErrNotFound", err)
	}

	// Deleting the chain cascades its hops.
	if err := repo.Delete(ctx, scopeA, created.ID); err != nil {
		t.Fatal(err)
	}
	var hopCount int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM chain_hops WHERE chain_id = $1`, created.ID).Scan(&hopCount); err != nil {
		t.Fatal(err)
	}
	if hopCount != 0 {
		t.Fatalf("hops after chain delete = %d, want 0", hopCount)
	}
	if err := repo.Delete(ctx, scopeA, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete = %v, want ErrNotFound", err)
	}
}

func TestChainRepositoryValidationIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scope, cleanup := newChainTestTenant(t, s, "Chain Validation")
	defer cleanup()
	repo := NewChainRepository(s)

	cases := []struct {
		name string
		in   CreateChainInput
	}{
		{"empty name", CreateChainInput{Hops: []CreateChainHopInput{{Expression: "a"}, {Expression: "b"}}}},
		{"comma name", CreateChainInput{Name: "a,b", Hops: []CreateChainHopInput{{Expression: "a"}, {Expression: "b"}}}},
		{"control name", CreateChainInput{Name: "a\nb", Hops: []CreateChainHopInput{{Expression: "a"}, {Expression: "b"}}}},
		{"one hop", CreateChainInput{Name: "x", Hops: []CreateChainHopInput{{Expression: "a"}}}},
		{"nine hops", CreateChainInput{Name: "x", Hops: make([]CreateChainHopInput, 9)}},
		{"empty expression", CreateChainInput{Name: "x", Hops: []CreateChainHopInput{{Expression: "a"}, {Expression: " "}}}},
		{"bad expression", CreateChainInput{Name: "x", Hops: []CreateChainHopInput{{Expression: "a"}, {Expression: "proto:"}}}},
		{"first role exit", CreateChainInput{Name: "x", Hops: []CreateChainHopInput{{Expression: "a", Role: "exit"}, {Expression: "b", Role: "exit"}}}},
		{"middle role entry", CreateChainInput{Name: "x", Hops: []CreateChainHopInput{{Expression: "a"}, {Expression: "b", Role: "entry"}, {Expression: "c"}}}},
		{"unknown role", CreateChainInput{Name: "x", Hops: []CreateChainHopInput{{Expression: "a", Role: "middle"}, {Expression: "b"}}}},
	}
	for _, tc := range cases {
		if _, err := repo.Create(ctx, scope, tc.in); err == nil {
			t.Fatalf("%s: invalid chain was accepted", tc.name)
		}
	}

	// Explicit, correct roles are accepted. Nine-hop case above used empty
	// expressions; make sure lengths are validated before expressions.
	if _, err := repo.Create(ctx, scope, CreateChainInput{
		Name: "Explicit", Hops: []CreateChainHopInput{
			{Expression: "a", Role: "entry"},
			{Expression: "b", Role: "relay"},
			{Expression: "c", Role: "exit"},
		},
	}); err != nil {
		t.Fatalf("explicit roles: %v", err)
	}
}

func TestChainResolveNodeIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scopeA, cleanupA := newChainTestTenant(t, s, "Chain Resolve A")
	defer cleanupA()
	scopeB, cleanupB := newChainTestTenant(t, s, "Chain Resolve B")
	defer cleanupB()

	repo := NewChainRepository(s)

	// Same display name so the selector matches all of them.
	insertChainTestNode(t, s, scopeA.TenantID, chainTestNode{
		Server: "core-low.example.com", DisplayName: "Shared", Visibility: "public",
		Trust: "T1", Tier: "core", Score: 10, Enabled: true,
	})
	coreHigh := insertChainTestNode(t, s, scopeA.TenantID, chainTestNode{
		Server: "core-high.example.com", DisplayName: "Shared", Visibility: "private",
		Trust: "T0", Tier: "core", Score: 90, Enabled: true,
	})
	insertChainTestNode(t, s, scopeA.TenantID, chainTestNode{
		Server: "good-high.example.com", DisplayName: "Shared", Visibility: "public",
		Trust: "T0", Tier: "good", Score: 99, Enabled: true,
	})
	insertChainTestNode(t, s, scopeA.TenantID, chainTestNode{
		Server: "blocked.example.com", DisplayName: "Shared", Visibility: "public",
		Trust: "T0", Tier: "core", Score: 100, Enabled: true, Tags: []string{"flag:blocked"},
	})
	insertChainTestNode(t, s, scopeA.TenantID, chainTestNode{
		Server: "archived-tier.example.com", DisplayName: "Shared", Visibility: "public",
		Trust: "T0", Tier: "archived", Score: 100, Enabled: true,
	})
	insertChainTestNode(t, s, scopeA.TenantID, chainTestNode{
		Server: "archived-at.example.com", DisplayName: "Shared", Visibility: "public",
		Trust: "T0", Tier: "core", Score: 100, Enabled: true, Archived: true,
	})
	insertChainTestNode(t, s, scopeA.TenantID, chainTestNode{
		Server: "dead.example.com", DisplayName: "Shared", Visibility: "public",
		Trust: "T0", Tier: "dead", Score: 100, Enabled: true,
	})
	insertChainTestNode(t, s, scopeA.TenantID, chainTestNode{
		Server: "disabled.example.com", DisplayName: "Shared", Visibility: "public",
		Trust: "T0", Tier: "core", Score: 100, Enabled: false,
	})
	insertChainTestNode(t, s, scopeB.TenantID, chainTestNode{
		Server: "other-tenant.example.com", DisplayName: "Shared", Visibility: "public",
		Trust: "T0", Tier: "core", Score: 100, Enabled: true,
	})

	node, err := repo.ResolveNode(ctx, scopeA, "Shared")
	if err != nil {
		t.Fatal(err)
	}
	if node == nil || node.ID != coreHigh {
		t.Fatalf("resolved node = %+v, want private core-high (core beats good, higher score; private allowed)", node)
	}
	if node.Visibility != "private" {
		t.Fatalf("private node was not allowed: %+v", node)
	}

	// Tie on tier and score resolves by display name, then id.
	tieA := insertChainTestNode(t, s, scopeA.TenantID, chainTestNode{
		Server: "tie-a.example.com", DisplayName: "Alpha", Visibility: "public",
		Trust: "T2", Tier: "probation", Score: 50, Enabled: true,
	})
	tieB := insertChainTestNode(t, s, scopeA.TenantID, chainTestNode{
		Server: "tie-b.example.com", DisplayName: "Alpha", Visibility: "public",
		Trust: "T2", Tier: "probation", Score: 50, Enabled: true,
	})
	wantTie := "tie-a.example.com"
	if tieB < tieA {
		wantTie = "tie-b.example.com"
	}
	node, err = repo.ResolveNode(ctx, scopeA, "Alpha")
	if err != nil {
		t.Fatal(err)
	}
	if node == nil || node.Server != wantTie {
		t.Fatalf("tie-break node = %+v, want %s (id order)", node, wantTie)
	}

	// A selector with no eligible node returns nil, not an error.
	node, err = repo.ResolveNode(ctx, scopeA, "no-such-node")
	if err != nil {
		t.Fatal(err)
	}
	if node != nil {
		t.Fatalf("unexpected node for empty selector: %+v", node)
	}

	// Tenant isolation and expression validation.
	node, err = repo.ResolveNode(ctx, scopeB, "Shared")
	if err != nil {
		t.Fatal(err)
	}
	if node == nil || node.Server != "other-tenant.example.com" {
		t.Fatalf("tenant B node = %+v", node)
	}
	if _, err := repo.ResolveNode(ctx, scopeA, "proto:"); err == nil {
		t.Fatal("invalid expression was accepted")
	}
	if _, err := repo.ResolveNode(ctx, scopeA, " "); err == nil {
		t.Fatal("empty expression was accepted")
	}
}

func TestChainTenantCascadeIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scope, _ := newChainTestTenant(t, s, "Chain Cascade")
	repo := NewChainRepository(s)
	created, err := repo.Create(ctx, scope, CreateChainInput{
		Name: "Cascade", Hops: []CreateChainHopInput{{Expression: "a"}, {Expression: "b"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := NewTenantRepository(s).Delete(ctx, scope); err != nil {
		t.Fatal(err)
	}
	var chains, hops int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM chains WHERE id = $1`, created.ID).Scan(&chains); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM chain_hops WHERE chain_id = $1`, created.ID).Scan(&hops); err != nil {
		t.Fatal(err)
	}
	if chains != 0 || hops != 0 {
		t.Fatalf("tenant cascade left chains=%d hops=%d", chains, hops)
	}
}

func TestChainUpdateIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	scope, cleanup := newChainTestTenant(t, s, "Chain update")
	defer cleanup()
	otherScope, otherCleanup := newChainTestTenant(t, s, "Chain update other")
	defer otherCleanup()

	repo := NewChainRepository(s)
	chain, err := repo.Create(ctx, scope, CreateChainInput{
		Name: "before", Enabled: true,
		Hops: []CreateChainHopInput{{Expression: "proto:vless"}, {Expression: "vis:private"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	name := "after"
	enabled := false
	hops := []CreateChainHopInput{
		{Expression: "proto:vless"}, {Expression: "trust:T1"}, {Expression: "vis:private"},
	}
	updated, err := repo.Update(ctx, scope, chain.ID, UpdateChainInput{
		Name: &name, Enabled: &enabled, Hops: hops, ReplaceHops: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != chain.ID || updated.Name != name || updated.Enabled || len(updated.Hops) != 3 {
		t.Fatalf("updated chain = %+v", updated)
	}
	if updated.Hops[0].Role != ChainRoleEntry || updated.Hops[1].Role != ChainRoleRelay || updated.Hops[2].Role != ChainRoleExit {
		t.Fatalf("roles = %+v", updated.Hops)
	}

	partial, err := repo.Update(ctx, scope, chain.ID, UpdateChainInput{Enabled: &enabled})
	if err != nil {
		t.Fatal(err)
	}
	if partial.Name != name || len(partial.Hops) != 3 {
		t.Fatalf("partial update changed immutable fields: %+v", partial)
	}

	if _, err := repo.Update(ctx, otherScope, chain.ID, UpdateChainInput{Name: &name}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant update = %v, want ErrNotFound", err)
	}
	if _, err := repo.Update(ctx, scope, chain.ID, UpdateChainInput{Hops: []CreateChainHopInput{{Expression: "proto:vless"}}, ReplaceHops: true}); err == nil {
		t.Fatal("one-hop replacement was accepted")
	}

	second, err := repo.Create(ctx, scope, CreateChainInput{
		Name: "second", Enabled: true,
		Hops: []CreateChainHopInput{{Expression: "proto:vless"}, {Expression: "trust:T1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Update(ctx, scope, second.ID, UpdateChainInput{Name: &name}); !errors.Is(err, ErrChainNameTaken) {
		t.Fatalf("duplicate name update = %v, want ErrChainNameTaken", err)
	}
}
