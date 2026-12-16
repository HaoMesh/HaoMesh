package store

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestCrossTenantAccessIsDenied(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	tenantA := uuid.NewString()
	tenantB := uuid.NewString()
	userA := uuid.NewString()
	userB := uuid.NewString()

	tenants := NewTenantRepository(s)
	users := NewUserRepository(s)
	members := NewMemberRepository(s)

	if err := tenants.EnsureDefault(ctx, Tenant{ID: tenantA, Name: "Tenant A", Slug: "tenant-a-" + tenantA[:8]}); err != nil {
		t.Fatal(err)
	}
	if err := tenants.EnsureDefault(ctx, Tenant{ID: tenantB, Name: "Tenant B", Slug: "tenant-b-" + tenantB[:8]}); err != nil {
		t.Fatal(err)
	}
	if err := users.Ensure(ctx, User{ID: userA, Email: "a-" + userA[:8] + "@example.test", DisplayName: "A"}); err != nil {
		t.Fatal(err)
	}
	if err := users.Ensure(ctx, User{ID: userB, Email: "b-" + userB[:8] + "@example.test", DisplayName: "B"}); err != nil {
		t.Fatal(err)
	}
	if err := members.Add(ctx, Member{TenantID: tenantA, UserID: userA, Role: "owner"}); err != nil {
		t.Fatal(err)
	}
	if err := members.Add(ctx, Member{TenantID: tenantB, UserID: userB, Role: "owner"}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM tenant_members WHERE tenant_id = $1 OR tenant_id = $2`, tenantA, tenantB)
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1 OR id = $2`, userA, userB)
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM tenants WHERE id = $1 OR id = $2`, tenantA, tenantB)
	})

	// Same tenant: found.
	if _, err := members.Get(ctx, TenantScope{TenantID: tenantA}, userA); err != nil {
		t.Fatalf("tenant A member should be found: %v", err)
	}

	// Scope A asking for B's user must not expose tenant B's membership.
	if _, err := members.Get(ctx, TenantScope{TenantID: tenantA}, userB); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant read = %v, want ErrNotFound", err)
	}

	// List is scoped, not global.
	list, err := members.List(ctx, TenantScope{TenantID: tenantA})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].UserID != userA {
		t.Fatalf("tenant A list = %+v, want only user A", list)
	}
}
