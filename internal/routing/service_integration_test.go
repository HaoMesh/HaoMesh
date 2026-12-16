package routing

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"haomesh/internal/model"
	"haomesh/internal/store"
)

type testRuleSource struct {
	st *store.Store
}

func (s testRuleSource) ListEnabled(ctx context.Context, scope store.TenantScope) ([]model.RouteRule, error) {
	return store.NewRouteRuleRepository(s.st).ListEnabled(ctx, scope)
}

func newRoutingTestFixture(t *testing.T) (*store.Store, store.TenantScope) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)

	tenantID := uuid.NewString()
	scope := store.TenantScope{TenantID: tenantID}
	tenants := store.NewTenantRepository(st)
	if err := tenants.EnsureDefault(ctx, store.Tenant{
		ID: tenantID, Name: "Routing", Slug: "routing-" + tenantID[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })
	return st, scope
}

func TestServiceTestIntegration(t *testing.T) {
	st, scope := newRoutingTestFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	pool, err := store.NewPoolRepository(st).Create(ctx, scope, store.CreatePoolInput{
		Name: "Routing Pool", Expression: "proto:vless", Strategy: store.PoolStrategySelect,
		MinTrustClass: "T1", ListenPort: 19100, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	repo := store.NewRouteRuleRepository(st)
	mustCreate := func(name string, priority int, match store.RouteMatch, targetType, targetID, trust string, enabled bool) {
		t.Helper()
		if _, err := repo.Create(ctx, scope, store.CreateRouteRuleInput{
			Name: name, Priority: &priority, Match: match, TargetType: targetType,
			TargetID: targetID, MinTrustClass: trust, Enabled: &enabled,
		}); err != nil {
			t.Fatalf("create rule %s: %v", name, err)
		}
	}
	mustCreate("disabled blocked", 0, store.RouteMatch{Type: store.RouteMatchDomain, Value: "blocked.example.com"},
		store.RouteTargetReject, "", "T0", false)
	mustCreate("cidr", 1, store.RouteMatch{Type: store.RouteMatchIPCIDR, Value: "10.0.0.0/8"},
		store.RouteTargetDirect, "", "T4", true)
	mustCreate("port", 2, store.RouteMatch{Type: store.RouteMatchPort, Value: "443"},
		store.RouteTargetReject, "", "T3", true)
	mustCreate("reject exact", 5, store.RouteMatch{Type: store.RouteMatchDomain, Value: "reject.example.com"},
		store.RouteTargetReject, "", "T2", true)
	mustCreate("pool suffix", 10, store.RouteMatch{Type: store.RouteMatchDomainSuffix, Value: "example.com"},
		store.RouteTargetPool, pool.ID, "T1", true)

	svc := NewService(testRuleSource{st}, nil)

	cases := []struct {
		name       string
		in         Input
		matched    bool
		ruleName   string
		targetType string
		targetName string
		trust      string
		targetT    string
	}{
		{"disabled skipped", Input{Domain: "blocked.example.com"}, true, "pool suffix",
			store.RouteTargetPool, "Routing Pool", "T1", "T1"},
		{"exact beats suffix", Input{Domain: "reject.example.com"}, true, "reject exact",
			store.RouteTargetReject, RejectName, "T2", ""},
		{"pool suffix", Input{Domain: "api.example.com"}, true, "pool suffix",
			store.RouteTargetPool, "Routing Pool", "T1", "T1"},
		{"no rule", Input{Domain: "other.org"}, false, "",
			store.RouteTargetDirect, DirectName, DefaultNoRuleTrust, ""},
		{"cidr", Input{IP: "10.2.3.4"}, true, "cidr",
			store.RouteTargetDirect, DirectName, "T4", ""},
		{"ip outside", Input{IP: "192.0.2.1"}, false, "",
			store.RouteTargetDirect, DirectName, DefaultNoRuleTrust, ""},
		{"port", Input{Port: portPtr(443)}, true, "port",
			store.RouteTargetReject, RejectName, "T3", ""},
		{"port misses", Input{Port: portPtr(8443)}, false, "",
			store.RouteTargetDirect, DirectName, DefaultNoRuleTrust, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := svc.Test(ctx, scope, tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if got.Matched != tc.matched || got.TargetType != tc.targetType || got.TargetName != tc.targetName {
				t.Fatalf("result = %+v, want matched=%v %s/%s", got, tc.matched, tc.targetType, tc.targetName)
			}
			if got.MinTrustClass != tc.trust {
				t.Fatalf("minTrustClass = %q, want %q", got.MinTrustClass, tc.trust)
			}
			if got.TargetTrustClass != tc.targetT {
				t.Fatalf("targetTrustClass = %q, want %q", got.TargetTrustClass, tc.targetT)
			}
			if tc.ruleName == "" {
				if got.Rule != nil {
					t.Fatalf("unexpected rule %+v", got.Rule)
				}
			} else if got.Rule == nil || got.Rule.Name != tc.ruleName {
				t.Fatalf("rule = %+v, want %s", got.Rule, tc.ruleName)
			}
		})
	}

	// No input is rejected before any query runs.
	if _, err := svc.Test(ctx, scope, Input{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty input = %v, want ErrInvalidInput", err)
	}
	// Invalid tenant scope surfaces as an error rather than an empty result.
	if _, err := svc.Test(ctx, store.TenantScope{TenantID: "not-a-uuid"}, Input{Domain: "api.example.com"}); err == nil {
		t.Fatal("invalid tenant scope was accepted")
	}
}
