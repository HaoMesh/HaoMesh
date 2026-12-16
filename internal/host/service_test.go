package host

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"haomesh/internal/store"
)

type testRepository struct {
	st *store.Store
}

func (r testRepository) Create(ctx context.Context, scope store.TenantScope, in store.CreateHostInput) (*store.HostEntry, error) {
	return store.NewHostRepository(r.st).Create(ctx, scope, in)
}

func (r testRepository) Update(ctx context.Context, scope store.TenantScope, id string, in store.UpdateHostInput) (*store.HostEntry, error) {
	return store.NewHostRepository(r.st).Update(ctx, scope, id, in)
}

func (r testRepository) List(ctx context.Context, scope store.TenantScope) ([]store.HostEntry, error) {
	return store.NewHostRepository(r.st).List(ctx, scope)
}

func (r testRepository) Delete(ctx context.Context, scope store.TenantScope, id string) error {
	return store.NewHostRepository(r.st).Delete(ctx, scope, id)
}

func (r testRepository) EffectiveHosts(ctx context.Context, scope store.TenantScope, kind, scopeID string) (map[string]string, error) {
	return store.NewHostRepository(r.st).EffectiveHosts(ctx, scope, kind, scopeID)
}
func (r testRepository) UpsertGlobalByHostname(ctx context.Context, scope store.TenantScope, in store.CreateHostInput) (*store.HostEntry, bool, error) {
	return store.NewHostRepository(r.st).UpsertGlobalByHostname(ctx, scope, in)
}

func TestNormalizeHostname(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{"simple", "api.example.com", "api.example.com", false},
		{"uppercase", "API.Example.COM", "api.example.com", false},
		{"digits and hyphen", "cdn-1.example.com", "cdn-1.example.com", false},
		{"single label", "localhost", "localhost", false},
		{"empty", "", "", true},
		{"surrounding space", " api.example.com", "", true},
		{"trailing space", "api.example.com ", "", true},
		{"trailing dot", "api.example.com.", "", true},
		{"wildcard", "*.example.com", "", true},
		{"empty label", "api..example.com", "", true},
		{"leading hyphen", "-api.example.com", "", true},
		{"trailing hyphen", "api-.example.com", "", true},
		{"underscore", "api_1.example.com", "", true},
		{"unicode", "xn--bcher-kva.example.com", "xn--bcher-kva.example.com", false},
		{"non ascii", "bücher.example.com", "", true},
		{"long label", strings.Repeat("a", 64) + ".example.com", "", true},
		{"long name", strings.Repeat("a.", 130) + "example.com", "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeHostname(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("NormalizeHostname(%q) = %q, want error", tc.input, got)
				}
				if !errors.Is(err, store.ErrInvalidHostname) {
					t.Fatalf("error = %v, want ErrInvalidHostname", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizeHostname(%q): %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("NormalizeHostname(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestNormalizeIP(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{"ipv4", "192.0.2.10", "192.0.2.10", false},
		{"ipv6", "2001:0db8:0000:0000:0000:0000:0000:0001", "2001:db8::1", false},
		{"empty", "", "", true},
		{"surrounding space", " 192.0.2.10", "", true},
		{"cidr", "192.0.2.10/32", "", true},
		{"hostname", "api.example.com", "", true},
		{"bad", "999.999.999.999", "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeIP(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("NormalizeIP(%q) = %q, want error", tc.input, got)
				}
				if !errors.Is(err, store.ErrInvalidHostIP) {
					t.Fatalf("error = %v, want ErrInvalidHostIP", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizeIP(%q): %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("NormalizeIP(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestValidateScope(t *testing.T) {
	id := uuid.NewString()
	if err := ValidateScope(store.HostScopeGlobal, ""); err != nil {
		t.Fatalf("global scope: %v", err)
	}
	if err := ValidateScope(store.HostScopePool, id); err != nil {
		t.Fatalf("pool scope: %v", err)
	}
	if err := ValidateScope(store.HostScopeShare, id); err != nil {
		t.Fatalf("share scope: %v", err)
	}
	bad := []struct {
		scope string
		id    string
	}{
		{"tenant", ""},
		{store.HostScopeGlobal, id},
		{store.HostScopePool, ""},
		{store.HostScopeShare, ""},
		{store.HostScopePool, "not-a-uuid"},
	}
	for _, tc := range bad {
		if err := ValidateScope(tc.scope, tc.id); !errors.Is(err, store.ErrInvalidHostScope) {
			t.Fatalf("ValidateScope(%q,%q) = %v, want ErrInvalidHostScope", tc.scope, tc.id, err)
		}
	}
}

func TestValidateNote(t *testing.T) {
	if err := ValidateNote(""); err != nil {
		t.Fatalf("empty note: %v", err)
	}
	if err := ValidateNote("primary dns for the office"); err != nil {
		t.Fatalf("plain note: %v", err)
	}
	for _, note := range []string{"line\nbreak", "tab\there", "cr\rhere", "\x1b[31m", "sep here"} {
		if err := ValidateNote(note); !errors.Is(err, store.ErrInvalidHostNote) {
			t.Fatalf("ValidateNote(%q) = %v, want ErrInvalidHostNote", note, err)
		}
	}
	if err := ValidateNote(strings.Repeat("n", 1025)); !errors.Is(err, store.ErrInvalidHostNote) {
		t.Fatalf("oversized note = %v, want ErrInvalidHostNote", err)
	}
}

func openHostTestStore(t *testing.T) *store.Store {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := store.Open(ctx, url)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestServiceEffectiveIntegration(t *testing.T) {
	s := openHostTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	tenantID := uuid.NewString()
	scope := store.TenantScope{TenantID: tenantID}
	tenants := store.NewTenantRepository(s)
	if err := tenants.EnsureDefault(ctx, store.Tenant{
		ID: tenantID, Name: "Host Service", Slug: "host-svc-" + tenantID[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	pool, err := store.NewPoolRepository(s).Create(ctx, scope, store.CreatePoolInput{
		Name: "Host Service Pool", Expression: "proto:vless", Strategy: store.PoolStrategySelect,
		MinTrustClass: "T1", MaxNodes: 10, ListenAddr: "127.0.0.1", ListenPort: 19100, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	share, err := store.NewShareRepository(s).Create(ctx, scope, store.CreateShareInput{
		Name: "Host Service Share", Expression: "proto:vless", Format: store.ShareFormatClash,
		TokenHash: strings.ReplaceAll(uuid.NewString(), "-", "") + strings.ReplaceAll(uuid.NewString(), "-", ""),
		MaxNodes:  10,
	})
	if err != nil {
		t.Fatal(err)
	}

	svc := NewService(testRepository{s})
	create := func(in store.CreateHostInput) *store.HostEntry {
		t.Helper()
		h, err := svc.Create(ctx, scope, in)
		if err != nil {
			t.Fatalf("create host %s: %v", in.Hostname, err)
		}
		return h
	}
	global := create(store.CreateHostInput{Hostname: "dup.example.com", IP: "192.0.2.1", Scope: store.HostScopeGlobal, Enabled: true})
	create(store.CreateHostInput{Hostname: "pool.example.com", IP: "192.0.2.2", Scope: store.HostScopePool, ScopeID: pool.ID, Enabled: true})
	create(store.CreateHostInput{Hostname: "dup.example.com", IP: "192.0.2.3", Scope: store.HostScopePool, ScopeID: pool.ID, Enabled: true})
	create(store.CreateHostInput{Hostname: "share.example.com", IP: "192.0.2.4", Scope: store.HostScopeShare, ScopeID: share.ID, Enabled: true})

	poolHosts, err := svc.Effective(ctx, scope, store.HostScopePool, pool.ID)
	if err != nil {
		t.Fatal(err)
	}
	if poolHosts["dup.example.com"] != "192.0.2.3" || poolHosts["pool.example.com"] != "192.0.2.2" {
		t.Fatalf("pool effective hosts = %v", poolHosts)
	}
	if _, ok := poolHosts["share.example.com"]; ok {
		t.Fatalf("share-scoped host leaked into pool: %v", poolHosts)
	}

	shareHosts, err := svc.Effective(ctx, scope, store.HostScopeShare, share.ID)
	if err != nil {
		t.Fatal(err)
	}
	if shareHosts["dup.example.com"] != "192.0.2.1" || shareHosts["share.example.com"] != "192.0.2.4" {
		t.Fatalf("share effective hosts = %v", shareHosts)
	}
	if _, ok := shareHosts["pool.example.com"]; ok {
		t.Fatalf("pool-scoped host leaked into share: %v", shareHosts)
	}

	if err := svc.Delete(ctx, scope, global.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, scope, global.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second delete = %v, want ErrNotFound", err)
	}

	var nilSvc *Service
	if _, err := nilSvc.Effective(ctx, scope, store.HostScopePool, pool.ID); err == nil {
		t.Fatal("nil service accepted an effective lookup")
	}
}
