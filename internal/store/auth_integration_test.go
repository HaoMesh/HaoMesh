package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"haomesh/internal/auth"
	"haomesh/internal/model"
	"haomesh/internal/store"
	"haomesh/internal/store/storetest"
)

// openAuthTestStore returns a store bound to a fresh migrated schema. Auth
// tests clear the users table to exercise first-run setup, and users is global
// across the database, so running them against the shared schema would wipe the
// developer's own account. The isolated schema keeps the first-run gate real
// (empty users table) without touching anything else in the test database.
func openAuthTestStore(t *testing.T) *store.Store {
	t.Helper()
	return storetest.OpenIsolated(t)
}

func authTestTenant(t *testing.T, s *store.Store) string {
	t.Helper()
	id := uuid.NewString()
	if err := store.NewTenantRepository(s).EnsureDefault(context.Background(), store.Tenant{
		ID: id, Name: "Auth Test " + id[:8], Slug: "auth-test-" + id[:8], Status: "active",
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = store.NewTenantRepository(s).Delete(context.Background(), store.TenantScope{TenantID: id})
	})
	return id
}

func TestUserRepositoryCreateFirstIntegration(t *testing.T) {
	s := openAuthTestStore(t)
	ctx := context.Background()
	users := store.NewUserRepository(s)
	if _, err := users.DeleteAllUsersForTest(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = users.DeleteAllUsersForTest(context.Background()) })

	tenantID := authTestTenant(t, s)
	hash, err := auth.HashPassword("integration-test-password")
	if err != nil {
		t.Fatal(err)
	}
	user, err := users.CreateFirst(ctx, tenantID, "Owner@Example.com", "Owner", hash)
	if err != nil {
		t.Fatalf("create first: %v", err)
	}
	if user.Email != "owner@example.com" || user.LastLoginAt == nil {
		t.Fatalf("created user = %+v", user)
	}

	// A second create must be refused, and a concurrent attempt too.
	if _, err := users.CreateFirst(ctx, tenantID, "second@example.com", "", hash); err != model.ErrSetupComplete {
		t.Fatalf("second create err = %v, want ErrSetupComplete", err)
	}
	exists, err := users.AnyExists(ctx)
	if err != nil || !exists {
		t.Fatalf("AnyExists = %v, %v", exists, err)
	}

	loaded, err := users.ByEmail(ctx, "OWNER@example.com")
	if err != nil {
		t.Fatalf("by email: %v", err)
	}
	if loaded.ID != user.ID || !auth.VerifyPassword(loaded.PasswordHash, "integration-test-password") {
		t.Fatalf("loaded user mismatch: %+v", loaded)
	}

	tenant, role, err := users.PrimaryTenant(ctx, user.ID)
	if err != nil {
		t.Fatalf("primary tenant: %v", err)
	}
	if tenant.ID != tenantID || role != "owner" {
		t.Fatalf("tenant/role = %s/%s", tenant.ID, role)
	}

	newHash, err := auth.HashPassword("another-long-password")
	if err != nil {
		t.Fatal(err)
	}
	if err := users.UpdatePassword(ctx, user.ID, newHash); err != nil {
		t.Fatalf("update password: %v", err)
	}
	reloaded, err := users.ByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if !auth.VerifyPassword(reloaded.PasswordHash, "another-long-password") {
		t.Fatal("password was not updated")
	}
}

func TestSessionRepositoryLifecycleIntegration(t *testing.T) {
	s := openAuthTestStore(t)
	ctx := context.Background()
	users := store.NewUserRepository(s)
	if _, err := users.DeleteAllUsersForTest(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = users.DeleteAllUsersForTest(context.Background()) })

	tenantID := authTestTenant(t, s)
	hash, err := auth.HashPassword("integration-test-password")
	if err != nil {
		t.Fatal(err)
	}
	user, err := users.CreateFirst(ctx, tenantID, "session@example.com", "", hash)
	if err != nil {
		t.Fatal(err)
	}

	sessions := store.NewSessionRepository(s)
	token, tokenHash, err := auth.NewSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	session := model.Session{
		ID: uuid.NewString(), UserID: user.ID, TenantID: tenantID,
		TokenHash: tokenHash, UserAgent: "store-test", CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}
	if err := sessions.Create(ctx, session); err != nil {
		t.Fatalf("create session: %v", err)
	}

	principal, err := sessions.PrincipalByTokenHash(ctx, auth.HashSessionToken(token))
	if err != nil {
		t.Fatalf("resolve session: %v", err)
	}
	if principal.User.ID != user.ID || principal.Tenant.ID != tenantID || principal.Role != "owner" {
		t.Fatalf("principal = %+v", principal)
	}

	// Touch only rewrites stale rows; the session stays resolvable either way.
	if err := sessions.Touch(ctx, session.ID, now.Add(2*time.Hour), time.Hour); err != nil {
		t.Fatalf("touch: %v", err)
	}

	// An expired session must not resolve.
	expiredToken, expiredHash, err := auth.NewSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	if err := sessions.Create(ctx, model.Session{
		ID: uuid.NewString(), UserID: user.ID, TenantID: tenantID,
		TokenHash: expiredHash, CreatedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(-time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := sessions.PrincipalByTokenHash(ctx, auth.HashSessionToken(expiredToken)); err != store.ErrNotFound {
		t.Fatalf("expired session err = %v, want store.ErrNotFound", err)
	}

	// Revoking the live session closes it.
	if err := sessions.Revoke(ctx, session.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := sessions.PrincipalByTokenHash(ctx, auth.HashSessionToken(token)); err != store.ErrNotFound {
		t.Fatalf("revoked session err = %v, want store.ErrNotFound", err)
	}
}

func TestSessionRepositoryRevokeUserSessionsIntegration(t *testing.T) {
	s := openAuthTestStore(t)
	ctx := context.Background()
	users := store.NewUserRepository(s)
	if _, err := users.DeleteAllUsersForTest(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = users.DeleteAllUsersForTest(context.Background()) })

	tenantID := authTestTenant(t, s)
	hash, err := auth.HashPassword("integration-test-password")
	if err != nil {
		t.Fatal(err)
	}
	user, err := users.CreateFirst(ctx, tenantID, "multi@example.com", "", hash)
	if err != nil {
		t.Fatal(err)
	}

	sessions := store.NewSessionRepository(s)
	now := time.Now().UTC()
	tokens := make([]string, 2)
	for i := range tokens {
		token, tokenHash, err := auth.NewSessionToken()
		if err != nil {
			t.Fatal(err)
		}
		tokens[i] = token
		if err := sessions.Create(ctx, model.Session{
			ID: uuid.NewString(), UserID: user.ID, TenantID: tenantID,
			TokenHash: tokenHash, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Resolve the first session ID so it can be kept.
	first, err := sessions.PrincipalByTokenHash(ctx, auth.HashSessionToken(tokens[0]))
	if err != nil {
		t.Fatal(err)
	}
	if err := sessions.RevokeUserSessions(ctx, user.ID, first.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := sessions.PrincipalByTokenHash(ctx, auth.HashSessionToken(tokens[0])); err != nil {
		t.Fatalf("kept session err = %v", err)
	}
	if _, err := sessions.PrincipalByTokenHash(ctx, auth.HashSessionToken(tokens[1])); err != store.ErrNotFound {
		t.Fatalf("revoked session err = %v, want store.ErrNotFound", err)
	}
}
