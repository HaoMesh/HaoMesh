package api

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"nodehub/internal/auth"
	"nodehub/internal/model"
	"nodehub/internal/store"
)

// sessionCache memoizes one authenticated cookie per (store, tenant) so each
// integration fixture can turn its tenant argument into a real session without
// touching fixture structs. Tenant scope now comes from the signed-in
// principal, exactly as in production.
var sessionCache = struct {
	mu      sync.Mutex
	cookies map[string]*http.Cookie
}{cookies: make(map[string]*http.Cookie)}

// testSessionFor returns a session cookie authenticating as an account bound to
// tenantID. It creates the account, membership and session on first use and
// registers cleanup for them.
func testSessionFor(t *testing.T, st *store.Store, tenantID string) *http.Cookie {
	t.Helper()
	if st == nil || tenantID == "" {
		return nil
	}
	key := fmt.Sprintf("%p|%s", st, tenantID)
	sessionCache.mu.Lock()
	if cookie, ok := sessionCache.cookies[key]; ok {
		sessionCache.mu.Unlock()
		return cookie
	}
	sessionCache.mu.Unlock()

	cookie := createTestSession(t, st, tenantID)
	sessionCache.mu.Lock()
	sessionCache.cookies[key] = cookie
	sessionCache.mu.Unlock()
	// The cookie is only valid while this test's user row exists, so drop the
	// cache entry when the test ends rather than letting a later test reuse it.
	t.Cleanup(func() {
		sessionCache.mu.Lock()
		delete(sessionCache.cookies, key)
		sessionCache.mu.Unlock()
	})
	return cookie
}

func createTestSession(t *testing.T, st *store.Store, tenantID string) *http.Cookie {
	t.Helper()
	ctx := context.Background()
	userID := uuid.NewString()
	email := fmt.Sprintf("%s@example.test", userID)
	hash, err := auth.HashPassword("integration-test-password")
	if err != nil {
		t.Fatalf("hash test password: %v", err)
	}
	if err := store.NewUserRepository(st).Ensure(ctx, model.User{
		ID: userID, Email: email, DisplayName: "Integration Test", Status: "active", PasswordHash: hash,
	}); err != nil {
		t.Fatalf("seed test user: %v", err)
	}
	if err := store.NewMemberRepository(st).Add(ctx, store.Member{
		TenantID: tenantID, UserID: userID, Role: "owner", Status: "active",
	}); err != nil {
		t.Fatalf("seed tenant member: %v", err)
	}
	token, tokenHash, err := auth.NewSessionToken()
	if err != nil {
		t.Fatalf("session token: %v", err)
	}
	now := time.Now().UTC()
	if err := store.NewSessionRepository(st).Create(ctx, model.Session{
		ID: uuid.NewString(), UserID: userID, TenantID: tenantID,
		TokenHash: tokenHash, UserAgent: "integration-test",
		CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	t.Cleanup(func() {
		_ = store.NewUserRepository(st).Delete(context.Background(), userID)
	})
	return &http.Cookie{Name: SessionCookieName, Value: token, Path: "/"}
}
