package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func newHostTestTenant(t *testing.T, s *Store, name string) (TenantScope, func()) {
	t.Helper()
	tenantID := uuid.NewString()
	tenants := NewTenantRepository(s)
	if err := tenants.EnsureDefault(context.Background(), Tenant{
		ID: tenantID, Name: name, Slug: "host-" + tenantID[:8],
	}); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	scope := TenantScope{TenantID: tenantID}
	return scope, func() { _ = tenants.Delete(context.Background(), scope) }
}

func createHostTestPool(t *testing.T, s *Store, scope TenantScope, name string, port int) *Pool {
	t.Helper()
	p, err := NewPoolRepository(s).Create(context.Background(), scope, CreatePoolInput{
		Name: name, Expression: "proto:vless", Strategy: PoolStrategySelect,
		MinTrustClass: "T1", MaxNodes: 10, ListenAddr: "127.0.0.1",
		ListenPort: port, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create pool %s: %v", name, err)
	}
	return p
}

func createHostTestShare(t *testing.T, s *Store, scope TenantScope, name, format string) *Share {
	t.Helper()
	sh, err := NewShareRepository(s).Create(context.Background(), scope, CreateShareInput{
		Name: name, Expression: "proto:vless", Format: format,
		TokenHash:   strings.ReplaceAll(uuid.NewString(), "-", "") + strings.ReplaceAll(uuid.NewString(), "-", ""),
		TokenPrefix: "hostpref",
		MaxNodes:    10,
	})
	if err != nil {
		t.Fatalf("create share %s: %v", name, err)
	}
	return sh
}

func TestHostEntriesMigration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var table *string
	if err := s.pool.QueryRow(ctx, `SELECT to_regclass('host_entries')::text`).Scan(&table); err != nil {
		t.Fatal(err)
	}
	if table == nil {
		t.Fatal("host_entries table is missing; run migrations")
	}
	var index *string
	if err := s.pool.QueryRow(ctx, `SELECT to_regclass('host_entries_scope_uidx')::text`).Scan(&index); err != nil {
		t.Fatal(err)
	}
	if index == nil {
		t.Fatal("host_entries_scope_uidx expression index is missing")
	}

	var checks int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_constraint
		 WHERE conrelid = 'host_entries'::regclass AND contype IN ('c', 'u')`).Scan(&checks); err != nil {
		t.Fatal(err)
	}
	if checks < 4 {
		t.Fatalf("host_entries constraints = %d, want at least two CHECK and two UNIQUE", checks)
	}

	scope, cleanup := newHostTestTenant(t, s, "Host Migration")
	defer cleanup()

	id := uuid.NewString()
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO host_entries (id, tenant_id, hostname, ip, scope)
		 VALUES ($1,$2,'bad.example.com','192.0.2.1','bogus')`, id, scope.TenantID); err == nil {
		t.Fatal("invalid scope was accepted by the database")
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO host_entries (id, tenant_id, hostname, ip, scope, scope_id)
		 VALUES ($1,$2,'bad.example.com','192.0.2.1','global',$3)`, id, scope.TenantID, uuid.NewString()); err == nil {
		t.Fatal("global scope with a scope_id was accepted by the database")
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO host_entries (id, tenant_id, hostname, ip, scope)
		 VALUES ($1,$2,'bad.example.com','192.0.2.1','pool')`, id, scope.TenantID); err == nil {
		t.Fatal("pool scope without a scope_id was accepted by the database")
	}
}

func TestHostRepositoryCRUDIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scopeA, cleanupA := newHostTestTenant(t, s, "Host CRUD A")
	defer cleanupA()
	scopeB, cleanupB := newHostTestTenant(t, s, "Host CRUD B")
	defer cleanupB()

	poolA := createHostTestPool(t, s, scopeA, "Host Pool A", 19001)
	shareA := createHostTestShare(t, s, scopeA, "Host Share A", ShareFormatClash)
	repo := NewHostRepository(s)

	global, err := repo.Create(ctx, scopeA, CreateHostInput{
		Hostname: "API.Example.COM", IP: "192.0.2.10", Scope: HostScopeGlobal,
		Enabled: true, Note: "  pinned  ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if global.Hostname != "api.example.com" || global.IP != "192.0.2.10" {
		t.Fatalf("normalized host = %+v", global)
	}
	if global.Scope != HostScopeGlobal || global.ScopeID != "" || global.Note != "pinned" {
		t.Fatalf("global host fields = %+v", global)
	}
	if global.Resolver != "" || global.TenantID != scopeA.TenantID {
		t.Fatalf("global host defaults = %+v", global)
	}

	poolHost, err := repo.Create(ctx, scopeA, CreateHostInput{
		Hostname: "pool.example.com", IP: "2001:db8::1", Scope: HostScopePool,
		ScopeID: poolA.ID, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if poolHost.ScopeID != poolA.ID || poolHost.IP != "2001:db8::1" {
		t.Fatalf("pool host = %+v", poolHost)
	}
	shareHost, err := repo.Create(ctx, scopeA, CreateHostInput{
		Hostname: "share.example.com", IP: "2001:db8::2", Scope: HostScopeShare,
		ScopeID: shareA.ID, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if shareHost.ScopeID != shareA.ID {
		t.Fatalf("share host = %+v", shareHost)
	}

	// The unique expression index covers case-folded hostnames because Create
	// normalizes before insert.
	if _, err := repo.Create(ctx, scopeA, CreateHostInput{
		Hostname: "api.example.com", IP: "192.0.2.11", Scope: HostScopeGlobal, Enabled: true,
	}); !errors.Is(err, ErrHostExists) {
		t.Fatalf("duplicate global = %v, want ErrHostExists", err)
	}
	if _, err := repo.Create(ctx, scopeA, CreateHostInput{
		Hostname: "pool.example.com", IP: "192.0.2.12", Scope: HostScopePool,
		ScopeID: poolA.ID, Enabled: true,
	}); !errors.Is(err, ErrHostExists) {
		t.Fatalf("duplicate pool = %v, want ErrHostExists", err)
	}

	// Another tenant may use the same hostname/scope.
	other, err := repo.Create(ctx, scopeB, CreateHostInput{
		Hostname: "api.example.com", IP: "198.51.100.1", Scope: HostScopeGlobal, Enabled: true,
	})
	if err != nil {
		t.Fatalf("same hostname in another tenant: %v", err)
	}

	list, err := repo.List(ctx, scopeA)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("tenant A hosts = %d, want 3", len(list))
	}
	wantOrder := []string{"api.example.com", "pool.example.com", "share.example.com"}
	for i, want := range wantOrder {
		if list[i].Hostname != want {
			t.Fatalf("host order[%d] = %q, want %q", i, list[i].Hostname, want)
		}
	}

	listB, err := repo.List(ctx, scopeB)
	if err != nil {
		t.Fatal(err)
	}
	if len(listB) != 1 || listB[0].ID != other.ID {
		t.Fatalf("tenant B hosts = %+v", listB)
	}

	if err := repo.Delete(ctx, scopeB, global.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant delete = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, scopeA, global.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, scopeA, global.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete = %v, want ErrNotFound", err)
	}

	// Deleting the tenant cascades to host entries.
	if err := NewTenantRepository(s).Delete(ctx, scopeB); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM host_entries WHERE tenant_id = $1`, scopeB.TenantID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("host entries after tenant deletion = %d", remaining)
	}
}

func TestHostRepositoryValidationIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scopeA, cleanupA := newHostTestTenant(t, s, "Host Validation A")
	defer cleanupA()
	scopeB, cleanupB := newHostTestTenant(t, s, "Host Validation B")
	defer cleanupB()

	poolA := createHostTestPool(t, s, scopeA, "Host Valid Pool", 19002)
	poolB := createHostTestPool(t, s, scopeB, "Host Other Pool", 19003)
	repo := NewHostRepository(s)

	base := CreateHostInput{
		Hostname: "valid.example.com", IP: "192.0.2.1", Scope: HostScopeGlobal, Enabled: true,
	}
	cases := []struct {
		name     string
		mutate   func(*CreateHostInput)
		sentinel error
	}{
		{"empty hostname", func(in *CreateHostInput) { in.Hostname = "" }, ErrInvalidHostname},
		{"hostname whitespace", func(in *CreateHostInput) { in.Hostname = " valid.example.com" }, ErrInvalidHostname},
		{"trailing dot", func(in *CreateHostInput) { in.Hostname = "valid.example.com." }, ErrInvalidHostname},
		{"wildcard", func(in *CreateHostInput) { in.Hostname = "*.example.com" }, ErrInvalidHostname},
		{"underscore", func(in *CreateHostInput) { in.Hostname = "bad_name.example.com" }, ErrInvalidHostname},
		{"leading hyphen", func(in *CreateHostInput) { in.Hostname = "-bad.example.com" }, ErrInvalidHostname},
		{"empty label", func(in *CreateHostInput) { in.Hostname = "bad..example.com" }, ErrInvalidHostname},
		{"long label", func(in *CreateHostInput) { in.Hostname = strings.Repeat("a", 64) + ".example.com" }, ErrInvalidHostname},
		{"long name", func(in *CreateHostInput) {
			in.Hostname = strings.Repeat("a.", 130) + "example.com"
		}, ErrInvalidHostname},
		{"empty ip", func(in *CreateHostInput) { in.IP = "" }, ErrInvalidHostIP},
		{"ip whitespace", func(in *CreateHostInput) { in.IP = " 192.0.2.1" }, ErrInvalidHostIP},
		{"ip cidr", func(in *CreateHostInput) { in.IP = "192.0.2.1/32" }, ErrInvalidHostIP},
		{"bad ip", func(in *CreateHostInput) { in.IP = "not-an-ip" }, ErrInvalidHostIP},
		{"bad scope", func(in *CreateHostInput) { in.Scope = "tenant" }, ErrInvalidHostScope},
		{"global with scope", func(in *CreateHostInput) { in.ScopeID = uuid.NewString() }, ErrInvalidHostScope},
		{"pool without scope", func(in *CreateHostInput) { in.Scope = HostScopePool }, ErrInvalidHostScope},
		{"pool bad uuid", func(in *CreateHostInput) { in.Scope = HostScopePool; in.ScopeID = "nope" }, ErrInvalidHostScope},
		{"note control", func(in *CreateHostInput) { in.Note = "line\nbreak" }, ErrInvalidHostNote},
		{"note too long", func(in *CreateHostInput) { in.Note = strings.Repeat("n", 1024+1) }, ErrInvalidHostNote},
	}
	for _, tc := range cases {
		in := base
		tc.mutate(&in)
		if _, err := repo.Create(ctx, scopeA, in); !errors.Is(err, tc.sentinel) {
			t.Fatalf("%s: err = %v, want %v", tc.name, err, tc.sentinel)
		}
	}

	// Missing and cross-tenant targets collapse to ErrNotFound.
	if _, err := repo.Create(ctx, scopeA, CreateHostInput{
		Hostname: "missing.example.com", IP: "192.0.2.1", Scope: HostScopePool,
		ScopeID: uuid.NewString(), Enabled: true,
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing pool target = %v, want ErrNotFound", err)
	}
	if _, err := repo.Create(ctx, scopeA, CreateHostInput{
		Hostname: "cross.example.com", IP: "192.0.2.1", Scope: HostScopePool,
		ScopeID: poolB.ID, Enabled: true,
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant pool target = %v, want ErrNotFound", err)
	}
	if _, err := repo.Create(ctx, scopeA, CreateHostInput{
		Hostname: "valid.example.com", IP: "192.0.2.1", Scope: HostScopePool,
		ScopeID: poolA.ID, Enabled: true,
	}); err != nil {
		t.Fatalf("valid pool host after error cases: %v", err)
	}
}

func TestHostEffectiveHostsIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scopeA, cleanupA := newHostTestTenant(t, s, "Host Effective A")
	defer cleanupA()
	scopeB, cleanupB := newHostTestTenant(t, s, "Host Effective B")
	defer cleanupB()

	poolA := createHostTestPool(t, s, scopeA, "Effective Pool A", 19004)
	poolB := createHostTestPool(t, s, scopeA, "Effective Pool B", 19005)
	shareA := createHostTestShare(t, s, scopeA, "Effective Share A", ShareFormatClash)
	repo := NewHostRepository(s)

	mustCreate := func(in CreateHostInput) {
		t.Helper()
		if _, err := repo.Create(ctx, scopeA, in); err != nil {
			t.Fatalf("create host %s: %v", in.Hostname, err)
		}
	}
	mustCreate(CreateHostInput{Hostname: "dup.example.com", IP: "192.0.2.1", Scope: HostScopeGlobal, Enabled: true})
	mustCreate(CreateHostInput{Hostname: "global.example.com", IP: "192.0.2.2", Scope: HostScopeGlobal, Enabled: true})
	mustCreate(CreateHostInput{Hostname: "off.example.com", IP: "192.0.2.3", Scope: HostScopeGlobal, Enabled: false})
	mustCreate(CreateHostInput{Hostname: "dup.example.com", IP: "192.0.2.10", Scope: HostScopePool, ScopeID: poolA.ID, Enabled: true})
	mustCreate(CreateHostInput{Hostname: "pool-only.example.com", IP: "192.0.2.11", Scope: HostScopePool, ScopeID: poolA.ID, Enabled: true})
	mustCreate(CreateHostInput{Hostname: "pool-off.example.com", IP: "192.0.2.12", Scope: HostScopePool, ScopeID: poolA.ID, Enabled: false})
	mustCreate(CreateHostInput{Hostname: "pool-b.example.com", IP: "192.0.2.13", Scope: HostScopePool, ScopeID: poolB.ID, Enabled: true})
	mustCreate(CreateHostInput{Hostname: "share-only.example.com", IP: "192.0.2.20", Scope: HostScopeShare, ScopeID: shareA.ID, Enabled: true})

	poolHosts, err := repo.EffectiveHosts(ctx, scopeA, HostScopePool, poolA.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantPool := map[string]string{
		"dup.example.com":       "192.0.2.10",
		"global.example.com":    "192.0.2.2",
		"pool-only.example.com": "192.0.2.11",
	}
	if !equalHostMaps(poolHosts, wantPool) {
		t.Fatalf("pool A effective hosts = %v, want %v", poolHosts, wantPool)
	}

	shareHosts, err := repo.EffectiveHosts(ctx, scopeA, HostScopeShare, shareA.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantShare := map[string]string{
		"dup.example.com":        "192.0.2.1",
		"global.example.com":     "192.0.2.2",
		"share-only.example.com": "192.0.2.20",
	}
	if !equalHostMaps(shareHosts, wantShare) {
		t.Fatalf("share A effective hosts = %v, want %v", shareHosts, wantShare)
	}

	otherHosts, err := repo.EffectiveHosts(ctx, scopeA, HostScopePool, poolB.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantOther := map[string]string{
		"dup.example.com":    "192.0.2.1",
		"global.example.com": "192.0.2.2",
		"pool-b.example.com": "192.0.2.13",
	}
	if !equalHostMaps(otherHosts, wantOther) {
		t.Fatalf("pool B effective hosts = %v, want %v", otherHosts, wantOther)
	}

	tenantBHosts, err := repo.EffectiveHosts(ctx, scopeB, HostScopePool, poolA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tenantBHosts) != 0 {
		t.Fatalf("tenant B saw tenant A hosts: %v", tenantBHosts)
	}

	again, err := repo.EffectiveHosts(ctx, scopeA, HostScopePool, poolA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !equalHostMaps(poolHosts, again) {
		t.Fatal("effective hosts changed between identical calls")
	}

	if _, err := repo.EffectiveHosts(ctx, scopeA, HostScopeGlobal, poolA.ID); !errors.Is(err, ErrInvalidHostScope) {
		t.Fatalf("global effective scope = %v, want ErrInvalidHostScope", err)
	}
	if _, err := repo.EffectiveHosts(ctx, scopeA, HostScopePool, "nope"); !errors.Is(err, ErrInvalidHostScope) {
		t.Fatalf("invalid scope id = %v, want ErrInvalidHostScope", err)
	}
}

func equalHostMaps(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
