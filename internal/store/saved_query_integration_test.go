package store

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSavedQueriesIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	tenantID := uuid.NewString()
	tenants := NewTenantRepository(s)
	if err := tenants.EnsureDefault(ctx, Tenant{ID: tenantID, Name: "Saved Query Test", Slug: "sq-" + tenantID[:8]}); err != nil {
		t.Fatal(err)
	}
	scope := TenantScope{TenantID: tenantID}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	repo := NewSavedQueryRepository(s)
	q, err := repo.Create(ctx, scope, "Fast private", "proto:vless AND vis:private")
	if err != nil {
		t.Fatal(err)
	}
	if q.ID == "" || q.Name != "Fast private" {
		t.Fatalf("created = %+v", q)
	}
	list, err := repo.List(ctx, scope)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %d, %v", len(list), err)
	}
	if _, err := repo.Create(ctx, scope, "Bad", "proto:"); err == nil {
		t.Fatal("invalid expression was accepted")
	}
	if err := repo.Delete(ctx, scope, q.ID); err != nil {
		t.Fatal(err)
	}
	list, err = repo.List(ctx, scope)
	if err != nil || len(list) != 0 {
		t.Fatalf("list after delete = %d, %v", len(list), err)
	}
}
