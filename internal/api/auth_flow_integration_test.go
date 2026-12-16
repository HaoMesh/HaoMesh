package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nodehub/internal/config"
	"nodehub/internal/store"
	"nodehub/internal/store/storetest"
)

// authFlowFixture runs the full middleware chain against a fresh tenant with no
// accounts, which is exactly the first-run state.
type authFlowFixture struct {
	t       *testing.T
	store   *store.Store
	tenant  string
	server  *Server
	handler http.Handler
	cleanup func()
}

func (f *authFlowFixture) solveCaptcha(t *testing.T) (string, string) {
	t.Helper()
	rec := f.do(http.MethodGet, "/api/v1/auth/captcha", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("captcha status = %d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		CaptchaID string `json:"captchaId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode captcha: %v", err)
	}
	if body.CaptchaID == "" {
		t.Fatalf("captcha response missing captchaId: %s", rec.Body.String())
	}
	return body.CaptchaID, f.server.captcha.PeekAnswerForTest(body.CaptchaID)
}

func newAuthFlowFixture(t *testing.T) *authFlowFixture {
	t.Helper()
	// Auth tests clear the users table to reach the first-run state. users is
	// global across the database, so this fixture runs in its own migrated
	// schema; otherwise `go test ./...` would delete the developer's accounts.
	st := storetest.OpenIsolated(t)
	ctx := context.Background()
	tenantID := "00000000-0000-0000-0000-0000000000f1"
	if err := store.NewTenantRepository(st).EnsureDefault(ctx, store.Tenant{
		ID: tenantID, Name: "Auth Flow", Slug: "auth-flow", Status: "active",
	}); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		AppEnv: "test", HTTPAddr: ":0", TenantIdentityKey: "auth-flow-identity",
		NodeSecretKey: "auth-flow-secret", DefaultTenantID: tenantID,
		AuthSessionTTL: time.Hour,
	}
	srv := newServer(cfg, st, testLogger())
	return &authFlowFixture{
		t: t, store: st, tenant: tenantID,
		server:  srv,
		handler: srv.handler(),
		cleanup: func() {
			_ = store.NewTenantRepository(st).Delete(context.Background(), store.TenantScope{TenantID: tenantID})
		},
	}
}

func (f *authFlowFixture) do(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

func decodeAuthStatus(t *testing.T, rec *httptest.ResponseRecorder) authStatusResponse {
	t.Helper()
	var out authStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode status: %v (body=%s)", err, rec.Body.String())
	}
	return out
}

func TestAuthFirstRunSetupLoginAndLogoutIntegration(t *testing.T) {
	f := newAuthFlowFixture(t)
	defer f.cleanup()

	status := decodeAuthStatus(t, f.do(http.MethodGet, "/api/v1/auth/status", "", nil))
	if !status.NeedsSetup || status.Authenticated {
		t.Fatalf("initial status = %+v, want needsSetup and unauthenticated", status)
	}

	// Protected endpoints require a session before setup.
	if rec := f.do(http.MethodGet, "/api/v1/nodes", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("pre-setup nodes status = %d, want 401", rec.Code)
	}

	setup := f.do(http.MethodPost, "/api/v1/auth/setup",
		`{"email":"Owner@Example.com","password":"correct-horse-battery","displayName":"Owner"}`, nil)
	if setup.Code != http.StatusOK {
		t.Fatalf("setup status = %d body=%s", setup.Code, setup.Body.String())
	}
	cookies := setup.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != SessionCookieName {
		t.Fatalf("setup did not set a session cookie: %v", cookies)
	}
	session := cookies[0]
	if !session.HttpOnly || session.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie attributes = %+v", session)
	}
	created := decodeAuthStatus(t, setup)
	if !created.Authenticated || created.User == nil || created.User.Email != "owner@example.com" {
		t.Fatalf("setup response = %+v", created)
	}
	if created.Tenant == nil || created.Tenant.ID != f.tenant {
		t.Fatalf("setup tenant = %+v", created.Tenant)
	}

	// Setup closes permanently once an account exists.
	again := f.do(http.MethodPost, "/api/v1/auth/setup",
		`{"email":"second@example.com","password":"another-long-password"}`, nil)
	if again.Code != http.StatusConflict {
		t.Fatalf("second setup status = %d, want 409", again.Code)
	}

	// The session can read protected data.
	if rec := f.do(http.MethodGet, "/api/v1/nodes", "", session); rec.Code != http.StatusOK {
		t.Fatalf("nodes with session status = %d body=%s", rec.Code, rec.Body.String())
	}

	// /auth/status is session-exempt but must still report the signed-in user,
	// otherwise the SPA re-check after setup would bounce back to the login page.
	signedIn := decodeAuthStatus(t, f.do(http.MethodGet, "/api/v1/auth/status", "", session))
	if !signedIn.Authenticated || signedIn.NeedsSetup || signedIn.User == nil || signedIn.User.Email != "owner@example.com" {
		t.Fatalf("status with session = %+v, want authenticated owner", signedIn)
	}

	// Logout revokes the session.
	if rec := f.do(http.MethodPost, "/api/v1/auth/logout", "", session); rec.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d", rec.Code)
	}
	if rec := f.do(http.MethodGet, "/api/v1/nodes", "", session); rec.Code != http.StatusUnauthorized {
		t.Fatalf("nodes after logout status = %d, want 401", rec.Code)
	}

	// Missing or invalid captcha is rejected before password check.
	if rec := f.do(http.MethodPost, "/api/v1/auth/login",
		`{"email":"owner@example.com","password":"correct-horse-battery"}`, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing captcha status = %d, want 400", rec.Code)
	}
	if rec := f.do(http.MethodPost, "/api/v1/auth/login",
		`{"email":"owner@example.com","password":"correct-horse-battery","captchaId":"missing","captchaCode":"bad"}`, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad captcha status = %d, want 400", rec.Code)
	}
	// Wrong password fails even with a valid captcha, right password signs in.
	cid, ccode := f.solveCaptcha(t)
	if rec := f.do(http.MethodPost, "/api/v1/auth/login",
		`{"email":"owner@example.com","password":"wrong-password","captchaId":"`+cid+`","captchaCode":"`+ccode+`"}`, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad login status = %d, want 401", rec.Code)
	}
	cid, ccode = f.solveCaptcha(t)
	login := f.do(http.MethodPost, "/api/v1/auth/login",
		`{"email":"owner@example.com","password":"correct-horse-battery","captchaId":"`+cid+`","captchaCode":"`+ccode+`"}`, nil)
	if login.Code != http.StatusOK {
		t.Fatalf("login status = %d body=%s", login.Code, login.Body.String())
	}
	if len(login.Result().Cookies()) == 0 {
		t.Fatal("login did not set a session cookie")
	}
}

func TestAuthLoginRateLimitIntegration(t *testing.T) {
	f := newAuthFlowFixture(t)
	defer f.cleanup()

	if rec := f.do(http.MethodPost, "/api/v1/auth/setup",
		`{"email":"limit@example.com","password":"correct-horse-battery"}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("setup status = %d body=%s", rec.Code, rec.Body.String())
	}
	for i := 0; i < 5; i++ {
		cid, ccode := f.solveCaptcha(t)
		if rec := f.do(http.MethodPost, "/api/v1/auth/login",
			`{"email":"limit@example.com","password":"wrong-password","captchaId":"`+cid+`","captchaCode":"`+ccode+`"}`, nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, want 401", i, rec.Code)
		}
	}
	cid, ccode := f.solveCaptcha(t)
	rec := f.do(http.MethodPost, "/api/v1/auth/login",
		`{"email":"limit@example.com","password":"correct-horse-battery","captchaId":"`+cid+`","captchaCode":"`+ccode+`"}`, nil)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status after max failures = %d, want 429", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("429 missing Retry-After")
	}
}

func TestAuthCSRFOriginIntegration(t *testing.T) {
	f := newAuthFlowFixture(t)
	defer f.cleanup()

	setup := f.do(http.MethodPost, "/api/v1/auth/setup",
		`{"email":"csrf@example.com","password":"correct-horse-battery"}`, nil)
	if setup.Code != http.StatusOK {
		t.Fatalf("setup status = %d", setup.Code)
	}
	session := setup.Result().Cookies()[0]

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sources",
		strings.NewReader(`{"name":"evil","kind":"manual"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	req.AddCookie(session)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin write status = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "csrf_origin") {
		t.Fatalf("body = %s, want csrf_origin", rec.Body.String())
	}
}
