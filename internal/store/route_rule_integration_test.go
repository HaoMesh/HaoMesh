package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func createRouteTestPool(t *testing.T, s *Store, scope TenantScope, name, trust string, port int) *Pool {
	t.Helper()
	p, err := NewPoolRepository(s).Create(context.Background(), scope, CreatePoolInput{
		Name: name, Expression: "proto:vless", Strategy: PoolStrategySelect,
		MinTrustClass: trust, ListenPort: port, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create pool %s: %v", name, err)
	}
	return p
}

func TestRouteRulesMigration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var table *string
	if err := s.pool.QueryRow(ctx, `SELECT to_regclass('route_rules')::text`).Scan(&table); err != nil {
		t.Fatal(err)
	}
	if table == nil {
		t.Fatal("route_rules table is missing; run migrations")
	}

	// Two unique constraints (tenant,id and tenant,name), one foreign key to
	// tenants and the target-pairing CHECK.
	var constraints int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_constraint
		 WHERE conrelid = 'route_rules'::regclass AND contype IN ('u','f','c')`).Scan(&constraints); err != nil {
		t.Fatal(err)
	}
	if constraints < 4 {
		t.Fatalf("route_rules constraints = %d, want at least two unique, one foreign key and one check", constraints)
	}

	var idx *string
	if err := s.pool.QueryRow(ctx,
		`SELECT to_regclass('route_rules_tenant_priority_idx')::text`).Scan(&idx); err != nil {
		t.Fatal(err)
	}
	if idx == nil {
		t.Fatal("route_rules_tenant_priority_idx is missing")
	}
}

func TestRouteMatchUnmarshal(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  RouteMatch
	}{
		{"string value", `{"type":"domain","value":"example.com"}`, RouteMatch{Type: "domain", Value: "example.com"}},
		{"numeric port", `{"type":"port","value":443}`, RouteMatch{Type: "port", Value: "443"}},
		{"string port", `{"type":"port","value":"8443"}`, RouteMatch{Type: "port", Value: "8443"}},
	}
	for _, tc := range cases {
		var got RouteMatch
		if err := json.Unmarshal([]byte(tc.input), &got); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got != tc.want {
			t.Fatalf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}

	bad := []string{
		`{"type":"domain","value":"example.com","extra":true}`,
		`{"type":"port","value":true}`,
		`{"type":"domain","value":123}`,
		`{"type":"domain","value":null}`,
		`{"type":"domain"}`,
		`{"value":"example.com"}`,
	}
	for _, input := range bad {
		var got RouteMatch
		if err := json.Unmarshal([]byte(input), &got); err == nil {
			t.Fatalf("invalid match accepted: %s", input)
		}
	}
}

func TestRouteRuleRepositoryCRUDIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scopeA, cleanupA := newPoolTestTenant(t, s, "Route A")
	defer cleanupA()
	scopeB, cleanupB := newPoolTestTenant(t, s, "Route B")
	defer cleanupB()

	pool := createRouteTestPool(t, s, scopeA, "Japan T1", "T1", 19001)
	otherPool := createRouteTestPool(t, s, scopeB, "Other T1", "T1", 19001)
	repo := NewRouteRuleRepository(s)

	poolRule, err := repo.Create(ctx, scopeA, CreateRouteRuleInput{
		Name: "pool domain", Priority: intPtr(10),
		Match:      RouteMatch{Type: RouteMatchDomain, Value: "API.Example.com"},
		TargetType: RouteTargetPool, TargetID: pool.ID,
		MinTrustClass: "T2", Enabled: boolPtr(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	if poolRule.Match.Value != "api.example.com" {
		t.Fatalf("domain was not lowercased: %+v", poolRule.Match)
	}
	if poolRule.TargetName != "Japan T1" || poolRule.TargetTrustClass != "T1" {
		t.Fatalf("pool metadata = %+v", poolRule)
	}
	if poolRule.Version != 1 || !poolRule.Enabled || poolRule.Priority != 10 {
		t.Fatalf("pool rule defaults = %+v", poolRule)
	}

	directRule, err := repo.Create(ctx, scopeA, CreateRouteRuleInput{
		Name: "direct suffix", Priority: intPtr(100),
		Match:         RouteMatch{Type: RouteMatchDomainSuffix, Value: "example.com"},
		TargetType:    RouteTargetDirect,
		MinTrustClass: "T4",
	})
	if err != nil {
		t.Fatal(err)
	}
	if directRule.TargetID != "" || directRule.TargetName != "" {
		t.Fatalf("direct rule target metadata = %+v", directRule)
	}

	rejectRule, err := repo.Create(ctx, scopeA, CreateRouteRuleInput{
		Name: "reject port", Priority: intPtr(-5),
		Match:         RouteMatch{Type: RouteMatchPort, Value: "8080"},
		TargetType:    RouteTargetReject,
		MinTrustClass: "T0", Enabled: boolPtr(false),
	})
	if err != nil {
		t.Fatal(err)
	}
	if rejectRule.Enabled {
		t.Fatal("disabled reject rule was enabled")
	}

	// Duplicate name in the same tenant.
	if _, err := repo.Create(ctx, scopeA, CreateRouteRuleInput{
		Name: "pool domain", Match: RouteMatch{Type: RouteMatchDomain, Value: "x.example.com"},
		TargetType: RouteTargetPool, TargetID: pool.ID, MinTrustClass: "T1",
	}); !errors.Is(err, ErrRouteRuleNameExists) {
		t.Fatalf("duplicate name = %v, want ErrRouteRuleNameExists", err)
	}

	// Evaluation order: priority ascending, ties by id.
	list, err := repo.List(ctx, scopeA)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("rules = %d, want 3", len(list))
	}
	wantOrder := []string{rejectRule.ID, poolRule.ID, directRule.ID}
	for i, id := range wantOrder {
		if list[i].ID != id {
			t.Fatalf("order[%d] = %s, want %s", i, list[i].ID, id)
		}
	}
	enabled, err := repo.ListEnabled(ctx, scopeA)
	if err != nil {
		t.Fatal(err)
	}
	if len(enabled) != 2 {
		t.Fatalf("enabled rules = %d, want 2", len(enabled))
	}

	// Match JSON survives the round trip.
	got, err := repo.Get(ctx, scopeA, poolRule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Match != (RouteMatch{Type: RouteMatchDomain, Value: "api.example.com"}) {
		t.Fatalf("match round trip = %+v", got.Match)
	}
	if got.TargetName != "Japan T1" || got.TargetTrustClass != "T1" {
		t.Fatalf("get pool metadata = %+v", got)
	}

	// Tenant isolation: lists, reads and deletes never cross the boundary.
	listB, err := repo.List(ctx, scopeB)
	if err != nil {
		t.Fatal(err)
	}
	if len(listB) != 0 {
		t.Fatalf("tenant B saw %d rules", len(listB))
	}
	if _, err := repo.Get(ctx, scopeB, poolRule.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant get = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, scopeB, poolRule.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant delete = %v, want ErrNotFound", err)
	}
	// A pool owned by tenant B cannot be a target in tenant A.
	if _, err := repo.Create(ctx, scopeA, CreateRouteRuleInput{
		Name: "cross pool", Match: RouteMatch{Type: RouteMatchDomain, Value: "y.example.com"},
		TargetType: RouteTargetPool, TargetID: otherPool.ID, MinTrustClass: "T1",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant pool target = %v, want ErrNotFound", err)
	}

	if err := repo.Delete(ctx, scopeA, poolRule.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, scopeA, poolRule.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete = %v, want ErrNotFound", err)
	}
}

func TestRouteRuleValidationIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Route Validation")
	defer cleanup()
	pool := createRouteTestPool(t, s, scope, "Pool T1", "T1", 19002)
	repo := NewRouteRuleRepository(s)

	base := CreateRouteRuleInput{
		Name: "base", Match: RouteMatch{Type: RouteMatchDomain, Value: "example.com"},
		TargetType: RouteTargetPool, TargetID: pool.ID, MinTrustClass: "T1",
	}

	cases := []struct {
		name   string
		mutate func(*CreateRouteRuleInput)
	}{
		{"empty name", func(in *CreateRouteRuleInput) { in.Name = "  " }},
		{"control name", func(in *CreateRouteRuleInput) { in.Name = "bad\nname" }},
		{"long name", func(in *CreateRouteRuleInput) {
			in.Name = string(make([]byte, maxRouteRuleNameLen+1))
		}},
		{"priority low", func(in *CreateRouteRuleInput) { in.Priority = intPtr(MinRoutePriority - 1) }},
		{"priority high", func(in *CreateRouteRuleInput) { in.Priority = intPtr(MaxRoutePriority + 1) }},
		{"unknown match", func(in *CreateRouteRuleInput) { in.Match.Type = "geoip" }},
		{"empty match", func(in *CreateRouteRuleInput) { in.Match = RouteMatch{} }},
		{"wildcard domain", func(in *CreateRouteRuleInput) { in.Match.Value = "*.example.com" }},
		{"trailing dot", func(in *CreateRouteRuleInput) { in.Match.Value = "example.com." }},
		{"domain with port", func(in *CreateRouteRuleInput) { in.Match.Value = "example.com:443" }},
		{"bad cidr", func(in *CreateRouteRuleInput) { in.Match = RouteMatch{Type: RouteMatchIPCIDR, Value: "10.0.0.0/99"} }},
		{"port zero", func(in *CreateRouteRuleInput) { in.Match = RouteMatch{Type: RouteMatchPort, Value: "0"} }},
		{"port high", func(in *CreateRouteRuleInput) { in.Match = RouteMatch{Type: RouteMatchPort, Value: "65536"} }},
		{"port text", func(in *CreateRouteRuleInput) { in.Match = RouteMatch{Type: RouteMatchPort, Value: "https"} }},
		{"unknown target", func(in *CreateRouteRuleInput) { in.TargetType = "bogus" }},
		{"pool without target", func(in *CreateRouteRuleInput) { in.TargetID = "" }},
		{"direct with target", func(in *CreateRouteRuleInput) {
			in.TargetType = RouteTargetDirect
		}},
		{"bad trust", func(in *CreateRouteRuleInput) { in.MinTrustClass = "T9" }},
	}
	for _, tc := range cases {
		in := base
		tc.mutate(&in)
		if _, err := repo.Create(ctx, scope, in); !errors.Is(err, ErrInvalidRouteRule) {
			t.Fatalf("%s: err = %v, want ErrInvalidRouteRule", tc.name, err)
		}
	}

	// Weak trust target: pool T1 cannot back a T0 rule.
	if _, err := repo.Create(ctx, scope, CreateRouteRuleInput{
		Name: "too strict", Match: RouteMatch{Type: RouteMatchDomain, Value: "strict.example.com"},
		TargetType: RouteTargetPool, TargetID: pool.ID, MinTrustClass: "T0",
	}); !errors.Is(err, ErrRouteTrustMismatch) {
		t.Fatalf("trust mismatch = %v, want ErrRouteTrustMismatch", err)
	}
	// Equal trust is allowed.
	if _, err := repo.Create(ctx, scope, CreateRouteRuleInput{
		Name: "equal trust", Match: RouteMatch{Type: RouteMatchDomain, Value: "equal.example.com"},
		TargetType: RouteTargetPool, TargetID: pool.ID, MinTrustClass: "T1",
	}); err != nil {
		t.Fatalf("equal trust: %v", err)
	}
	// Missing pool target.
	if _, err := repo.Create(ctx, scope, CreateRouteRuleInput{
		Name: "missing pool", Match: RouteMatch{Type: RouteMatchDomain, Value: "missing.example.com"},
		TargetType: RouteTargetPool, TargetID: uuid.NewString(), MinTrustClass: "T1",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing pool = %v, want ErrNotFound", err)
	}
	// A chain target must exist in this tenant.
	if _, err := repo.Create(ctx, scope, CreateRouteRuleInput{
		Name: "chain", Match: RouteMatch{Type: RouteMatchDomain, Value: "chain.example.com"},
		TargetType: RouteTargetChain, TargetID: uuid.NewString(), MinTrustClass: "T1",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("chain target = %v, want ErrNotFound", err)
	}

	// The database CHECK is the last line of defence for target pairing.
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO route_rules (id, tenant_id, name, "match", target_type, target_id, min_trust_class)
		 VALUES ($1,$2,'db direct','{"type":"domain","value":"x.example.com"}','direct',$3,'T1')`,
		uuid.NewString(), scope.TenantID, uuid.NewString()); err == nil {
		t.Fatal("database accepted a direct target with target_id")
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO route_rules (id, tenant_id, name, "match", target_type, min_trust_class)
		 VALUES ($1,$2,'db pool','{"type":"domain","value":"x.example.com"}','pool','T1')`,
		uuid.NewString(), scope.TenantID); err == nil {
		t.Fatal("database accepted a pool target without target_id")
	}
}

func TestRouteRuleMatchCanonicalizationIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Route Canon")
	defer cleanup()
	repo := NewRouteRuleRepository(s)

	cases := []struct {
		name  string
		match RouteMatch
		want  RouteMatch
	}{
		{"domain", RouteMatch{Type: RouteMatchDomain, Value: "MiXeD.Example.COM"},
			RouteMatch{Type: RouteMatchDomain, Value: "mixed.example.com"}},
		{"cidr", RouteMatch{Type: RouteMatchIPCIDR, Value: "10.1.2.3/8"},
			RouteMatch{Type: RouteMatchIPCIDR, Value: "10.0.0.0/8"}},
		{"port", RouteMatch{Type: RouteMatchPort, Value: "0443"},
			RouteMatch{Type: RouteMatchPort, Value: "443"}},
	}
	for i, tc := range cases {
		rule, err := repo.Create(ctx, scope, CreateRouteRuleInput{
			Name: tc.name, Match: tc.match, TargetType: RouteTargetDirect, MinTrustClass: "T4",
			Priority: intPtr(i),
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if rule.Match != tc.want {
			t.Fatalf("%s: got %+v, want %+v", tc.name, rule.Match, tc.want)
		}
	}
}
