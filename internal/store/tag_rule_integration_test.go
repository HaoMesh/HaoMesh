package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func intPtr(v int) *int    { return &v }
func boolPtr(v bool) *bool { return &v }

func newTagRuleTestTenant(t *testing.T, s *Store, name string) (TenantScope, func()) {
	t.Helper()
	tenantID := uuid.NewString()
	tenants := NewTenantRepository(s)
	if err := tenants.EnsureDefault(context.Background(), Tenant{
		ID: tenantID, Name: name, Slug: "rule-" + tenantID[:8],
	}); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	scope := TenantScope{TenantID: tenantID}
	return scope, func() { _ = tenants.Delete(context.Background(), scope) }
}

func TestTagRulesMigration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var table *string
	if err := s.pool.QueryRow(ctx, `SELECT to_regclass('tag_rules')::text`).Scan(&table); err != nil {
		t.Fatal(err)
	}
	if table == nil {
		t.Fatal("tag_rules table is missing; run migrations")
	}

	// Two unique constraints (tenant,id and tenant,name) plus one foreign key.
	var constraints int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_constraint
		 WHERE conrelid = 'tag_rules'::regclass AND contype IN ('u','f')`).Scan(&constraints); err != nil {
		t.Fatal(err)
	}
	if constraints < 3 {
		t.Fatalf("tag_rules constraints = %d, want two unique and one foreign key", constraints)
	}

	var indexes int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_indexes
		 WHERE schemaname = current_schema() AND tablename='tag_rules' AND indexname='tag_rules_tenant_priority_idx'`).Scan(&indexes); err != nil {
		t.Fatal(err)
	}
	if indexes != 1 {
		t.Fatalf("tag_rules priority index = %d, want 1", indexes)
	}

	scope, cleanup := newTagRuleTestTenant(t, s, "Tag Rule Migration")
	defer cleanup()
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO tag_rules (id, tenant_id, name, condition, actions)
		 VALUES ($1,$2,'   ','proto:vless','{}'::jsonb)`,
		uuid.NewString(), scope.TenantID); err == nil {
		t.Fatal("blank rule name was accepted by the database")
	}
}

func TestTagRuleRepositoryCRUDIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scopeA, cleanupA := newTagRuleTestTenant(t, s, "Tag Rule A")
	defer cleanupA()
	scopeB, cleanupB := newTagRuleTestTenant(t, s, "Tag Rule B")
	defer cleanupB()

	repo := NewTagRuleRepository(s)
	created, err := repo.Create(ctx, scopeA, CreateTagRuleInput{
		Name:      "Japan fast",
		Condition: "country:jp AND proto:vless",
		Add:       []TagKey{{Namespace: "use", Value: "japan"}},
		Remove:    []TagKey{{Namespace: "use", Value: "old"}},
		Priority:  intPtr(10),
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.TenantID != scopeA.TenantID || created.Name != "Japan fast" {
		t.Fatalf("created rule = %+v", created)
	}
	if !created.Enabled || created.Priority != 10 {
		t.Fatalf("created defaults = %+v", created)
	}
	if len(created.Add) != 1 || created.Add[0].String() != "use:japan" {
		t.Fatalf("add actions = %+v", created.Add)
	}
	if len(created.Remove) != 1 || created.Remove[0].String() != "use:old" {
		t.Fatalf("remove actions = %+v", created.Remove)
	}

	if _, err := repo.Create(ctx, scopeA, CreateTagRuleInput{
		Name: "Japan fast", Condition: "proto:vless",
		Add: []TagKey{{Namespace: "use", Value: "x"}},
	}); !errors.Is(err, ErrRuleNameExists) {
		t.Fatalf("duplicate name = %v, want ErrRuleNameExists", err)
	}

	// The same name is allowed in a different tenant.
	if _, err := repo.Create(ctx, scopeB, CreateTagRuleInput{
		Name: "Japan fast", Condition: "proto:vless",
		Add: []TagKey{{Namespace: "use", Value: "x"}},
	}); err != nil {
		t.Fatalf("same name in another tenant: %v", err)
	}

	low, err := repo.Create(ctx, scopeA, CreateTagRuleInput{
		Name: "Low first", Condition: "proto:vless", Priority: intPtr(5),
		Add: []TagKey{{Namespace: "flag", Value: "low"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	high, err := repo.Create(ctx, scopeA, CreateTagRuleInput{
		Name: "High last", Condition: "proto:vless", Priority: intPtr(20),
		Add: []TagKey{{Namespace: "flag", Value: "high"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	list, err := repo.List(ctx, scopeA)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("tenant A rules = %d, want 3", len(list))
	}
	if list[0].ID != low.ID || list[1].ID != created.ID || list[2].ID != high.ID {
		t.Fatalf("rule order = %s,%s,%s; want priority order", list[0].Name, list[1].Name, list[2].Name)
	}

	enabled, err := repo.ListEnabled(ctx, scopeA)
	if err != nil || len(enabled) != 3 {
		t.Fatalf("enabled rules = %d, %v", len(enabled), err)
	}

	got, err := repo.Get(ctx, scopeA, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != created.Name || len(got.Add) != 1 {
		t.Fatalf("get rule = %+v", got)
	}

	if _, err := repo.Get(ctx, scopeB, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant get = %v, want ErrNotFound", err)
	}
	listB, err := repo.List(ctx, scopeB)
	if err != nil {
		t.Fatal(err)
	}
	if len(listB) != 1 || listB[0].Name != "Japan fast" {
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

	// Disabled rules stay listable but are not returned by ListEnabled.
	disabled, err := repo.Create(ctx, scopeA, CreateTagRuleInput{
		Name: "Disabled", Condition: "proto:vless",
		Add: []TagKey{{Namespace: "use", Value: "off"}}, Enabled: boolPtr(false),
	})
	if err != nil {
		t.Fatal(err)
	}
	enabled, err = repo.ListEnabled(ctx, scopeA)
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range enabled {
		if rule.ID == disabled.ID {
			t.Fatal("ListEnabled returned a disabled rule")
		}
	}
}

func TestTagRuleValidationIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scope, cleanup := newTagRuleTestTenant(t, s, "Tag Rule Validation")
	defer cleanup()
	repo := NewTagRuleRepository(s)

	valid := func(name string) CreateTagRuleInput {
		return CreateTagRuleInput{
			Name: name, Condition: "proto:vless",
			Add: []TagKey{{Namespace: "use", Value: "ok"}},
		}
	}
	cases := []struct {
		name   string
		mutate func(*CreateTagRuleInput)
	}{
		{"blank name", func(in *CreateTagRuleInput) { in.Name = "   " }},
		{"blank condition", func(in *CreateTagRuleInput) { in.Condition = "  " }},
		{"invalid condition", func(in *CreateTagRuleInput) { in.Condition = "proto:" }},
		{"reserved add", func(in *CreateTagRuleInput) {
			in.Add = []TagKey{{Namespace: "trust", Value: "T1"}}
		}},
		{"reserved remove", func(in *CreateTagRuleInput) {
			in.Remove = []TagKey{{Namespace: "src", Value: uuid.NewString()}}
		}},
		{"reserved range add", func(in *CreateTagRuleInput) {
			in.Add = []TagKey{{Namespace: "score", Value: "high"}}
		}},
		{"reserved range remove", func(in *CreateTagRuleInput) {
			in.Remove = []TagKey{{Namespace: "last_seen", Value: "7d"}}
		}},
		{"priority too low", func(in *CreateTagRuleInput) { in.Priority = intPtr(MinTagRulePriority - 1) }},
		{"priority too high", func(in *CreateTagRuleInput) { in.Priority = intPtr(MaxTagRulePriority + 1) }},
		{"no actions", func(in *CreateTagRuleInput) { in.Add = nil }},
		{"overlap", func(in *CreateTagRuleInput) {
			in.Remove = []TagKey{{Namespace: "use", Value: "ok"}}
		}},
		{"uppercase namespace", func(in *CreateTagRuleInput) {
			in.Add = []TagKey{{Namespace: "Use", Value: "ok"}}
		}},
		{"whitespace value", func(in *CreateTagRuleInput) {
			in.Add = []TagKey{{Namespace: "use", Value: "a b"}}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := valid("case-" + tc.name)
			tc.mutate(&in)
			if _, err := repo.Create(ctx, scope, in); err == nil {
				t.Fatalf("%s was accepted", tc.name)
			}
		})
	}
}

func TestTagRuleTenantCascadeIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	scope, cleanup := newTagRuleTestTenant(t, s, "Tag Rule Cascade")
	defer cleanup()

	repo := NewTagRuleRepository(s)
	if _, err := repo.Create(ctx, scope, CreateTagRuleInput{
		Name: "Cascade", Condition: "proto:vless",
		Add: []TagKey{{Namespace: "use", Value: "cascade"}},
	}); err != nil {
		t.Fatal(err)
	}

	if err := NewTenantRepository(s).Delete(ctx, scope); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM tag_rules WHERE tenant_id=$1`, scope.TenantID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("tag rules after tenant delete = %d, want 0", count)
	}
}
