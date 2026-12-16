package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"haomesh/internal/config"
	"haomesh/internal/ingest"
	ingeststore "haomesh/internal/ingest/storeadapter"
	"haomesh/internal/share"
	"haomesh/internal/store"
)

type shareHTTPFixture struct {
	server   *http.Server
	store    *store.Store
	tenantID string
	scope    store.TenantScope
	source   *store.Source
}

func newShareHTTPFixture(t *testing.T) *shareHTTPFixture {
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
		ID: tenantID, Name: "Share API", Slug: "share-api-" + tenantID[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	source, err := store.NewSourceRepository(st).Create(ctx, scope, store.Source{
		Name: "public", Kind: "manual", Visibility: "public", TrustClass: "T1",
		Category: store.SourceCategoryPublicFree, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		AppEnv:            "test",
		HTTPAddr:          ":0",
		TenantIdentityKey: "share-api-identity",
		NodeSecretKey:     "share-api-secret",
		DefaultTenantID:   tenantID,
	}
	ing := ingest.NewServiceWithSecretKey(ingeststore.New(st), []byte(cfg.TenantIdentityKey), []byte(cfg.NodeSecretKey), testLogger())
	content := strings.Join([]string{
		"vless://11111111-1111-1111-1111-111111111111@api-a.example.com:443?security=tls&type=tcp#A",
		"vless://22222222-2222-2222-2222-222222222222@api-b.example.com:443?security=tls&type=tcp#B",
	}, "\n")
	if _, err := ing.ImportContent(ctx, scope, source.ID, content); err != nil {
		t.Fatal(err)
	}

	server := NewServer(cfg, st, testLogger())
	return &shareHTTPFixture{server: server, store: st, tenantID: tenantID, scope: scope, source: source}
}

func (f *shareHTTPFixture) do(t *testing.T, method, path, tenant string, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if cookie := testSessionFor(t, f.store, tenant); cookie != nil {
		req.AddCookie(cookie)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	f.server.Handler.ServeHTTP(rec, req)
	return rec
}

func TestShareEndpointsIntegration(t *testing.T) {
	f := newShareHTTPFixture(t)

	rec := f.do(t, http.MethodPost, "/api/v1/shares", f.tenantID,
		`{"name":"public","expression":"proto:vless","format":"clash"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create share = %d: %s", rec.Code, rec.Body.String())
	}
	var created createShareResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if !share.ValidToken(created.Token) {
		t.Fatalf("create returned an invalid token: %q", created.Token)
	}
	if created.Path != "/api/v1/share/"+created.Token {
		t.Fatalf("path = %q", created.Path)
	}
	if created.AccessCount != 0 || created.Format != store.ShareFormatClash {
		t.Fatalf("created share = %+v", created)
	}

	// Public fetch requires no tenant header.
	rec = f.do(t, http.MethodGet, created.Path, "", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("public share = %d: %s", rec.Code, rec.Body.String())
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("public share did not set ETag")
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "yaml") {
		t.Fatalf("content type = %q", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "api-a.example.com") || !strings.Contains(body, "api-b.example.com") {
		t.Fatalf("share body missing nodes:\n%s", body)
	}

	// A matching If-None-Match must return 304 with no body.
	rec = f.do(t, http.MethodGet, created.Path, "", "", map[string]string{"If-None-Match": etag})
	if rec.Code != http.StatusNotModified {
		t.Fatalf("conditional get = %d, want 304", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("304 body length = %d", rec.Body.Len())
	}

	// List shows the access counter but never the token.
	rec = f.do(t, http.MethodGet, "/api/v1/shares", f.tenantID, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list shares = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), created.Token) {
		t.Fatal("list response leaked the plaintext token")
	}
	var listed struct {
		Shares []shareResponse `json:"shares"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Shares) != 1 {
		t.Fatalf("listed shares = %d", len(listed.Shares))
	}
	if listed.Shares[0].AccessCount < 2 {
		t.Fatalf("access count = %d, want >= 2 (200 and 304 recorded)", listed.Shares[0].AccessCount)
	}

	// Unknown token is indistinguishable from revoked/expired.
	unused, _, _, err := share.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodGet, "/api/v1/share/"+unused, "", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown token = %d, want 404", rec.Code)
	}

	// Revocation is immediate.
	rec = f.do(t, http.MethodPost, "/api/v1/shares/"+created.ID+"/revoke", f.tenantID, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke = %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodGet, created.Path, "", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("revoked share = %d, want 404", rec.Code)
	}
}

func TestShareEndpointsTenantIsolationIntegration(t *testing.T) {
	f := newShareHTTPFixture(t)

	rec := f.do(t, http.MethodPost, "/api/v1/shares", f.tenantID,
		`{"name":"public","expression":"proto:vless","format":"links"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create share = %d: %s", rec.Code, rec.Body.String())
	}
	var created createShareResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	otherTenant := uuid.NewString()
	otherScope := store.TenantScope{TenantID: otherTenant}
	tenants := store.NewTenantRepository(f.store)
	if err := tenants.EnsureDefault(context.Background(), store.Tenant{
		ID: otherTenant, Name: "Other", Slug: "share-other-" + otherTenant[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), otherScope) })

	rec = f.do(t, http.MethodGet, "/api/v1/shares", otherTenant, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("other tenant list = %d", rec.Code)
	}
	var listed struct {
		Shares []shareResponse `json:"shares"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Shares) != 0 {
		t.Fatalf("tenant B saw %d shares from tenant A", len(listed.Shares))
	}

	rec = f.do(t, http.MethodGet, "/api/v1/shares/"+created.ID+"/preview", otherTenant, "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant preview = %d, want 404", rec.Code)
	}

	// maxNodes is applied by the public endpoint.
	rec = f.do(t, http.MethodPost, "/api/v1/shares", f.tenantID,
		`{"name":"limited","expression":"proto:vless","format":"links","maxNodes":1}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create limited share = %d: %s", rec.Code, rec.Body.String())
	}
	var limited createShareResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &limited); err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodGet, limited.Path, "", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("limited fetch = %d", rec.Code)
	}
	lines := strings.Split(strings.TrimSpace(rec.Body.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("limited share lines = %d, want 1", len(lines))
	}
	if rec.Header().Get("X-Node-Count") != "1" {
		t.Fatalf("X-Node-Count = %q", rec.Header().Get("X-Node-Count"))
	}
}

func TestShareEditAndRotateIntegration(t *testing.T) {
	f := newShareHTTPFixture(t)

	rec := f.do(t, http.MethodPost, "/api/v1/shares", f.tenantID,
		`{"name":"original","expression":"proto:vless","format":"links"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create share = %d: %s", rec.Code, rec.Body.String())
	}
	var created createShareResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	oldPath := created.Path
	if got := f.do(t, http.MethodGet, oldPath, "", "", nil); got.Code != http.StatusOK {
		t.Fatalf("initial public fetch = %d: %s", got.Code, got.Body.String())
	}

	// A patch that supplies only the name keeps query, format and expiry.
	rec = f.do(t, http.MethodPatch, "/api/v1/shares/"+created.ID, f.tenantID,
		`{"name":"renamed"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("partial patch = %d: %s", rec.Code, rec.Body.String())
	}
	var patched shareResponse
	patched = shareResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &patched); err != nil {
		t.Fatal(err)
	}
	if patched.Name != "renamed" || patched.Expression != "proto:vless" ||
		patched.Format != store.ShareFormatLinks || patched.ExpiresAt != "" ||
		patched.TokenPrefix != created.TokenPrefix {
		t.Fatalf("partial patch result = %+v", patched)
	}

	// Saved query snapshots are accepted and a later expression clears the link.
	saved, err := store.NewSavedQueryRepository(f.store).Create(context.Background(), f.scope, "saved", "proto:vless AND trust:T1")
	if err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodPatch, "/api/v1/shares/"+created.ID, f.tenantID,
		`{"savedQueryId":"`+saved.ID+`"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("saved query patch = %d: %s", rec.Code, rec.Body.String())
	}
	patched = shareResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &patched); err != nil {
		t.Fatal(err)
	}
	if patched.SavedQueryID != saved.ID || patched.Expression != "proto:vless AND trust:T1" {
		t.Fatalf("saved query snapshot = %+v", patched)
	}
	rec = f.do(t, http.MethodPatch, "/api/v1/shares/"+created.ID, f.tenantID,
		`{"expression":"proto:vless"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expression patch = %d: %s", rec.Code, rec.Body.String())
	}
	patched = shareResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &patched); err != nil {
		t.Fatal(err)
	}
	if patched.SavedQueryID != "" || patched.Expression != "proto:vless" {
		t.Fatalf("expression patch result = %+v", patched)
	}

	// Expiry validation rejects a past timestamp and accepts a future one.
	past := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	rec = f.do(t, http.MethodPatch, "/api/v1/shares/"+created.ID, f.tenantID,
		`{"expiresAt":"`+past+`"}`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("past expiry patch = %d: %s", rec.Code, rec.Body.String())
	}
	future := time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)
	rec = f.do(t, http.MethodPatch, "/api/v1/shares/"+created.ID, f.tenantID,
		`{"expiresAt":"`+future+`","format":"base64","maxNodes":1}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("future expiry patch = %d: %s", rec.Code, rec.Body.String())
	}
	patched = shareResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &patched); err != nil {
		t.Fatal(err)
	}
	if patched.ExpiresAt == "" || patched.Format != store.ShareFormatBase64 || patched.MaxNodes != 1 {
		t.Fatalf("multi-field patch result = %+v", patched)
	}
	rec = f.do(t, http.MethodPatch, "/api/v1/shares/"+created.ID, f.tenantID,
		`{"expiresAt":null}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear expiry patch = %d: %s", rec.Code, rec.Body.String())
	}
	patched = shareResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &patched); err != nil {
		t.Fatal(err)
	}
	if patched.ExpiresAt != "" {
		t.Fatalf("cleared expiry = %q", patched.ExpiresAt)
	}

	// Rotation keeps the share id but hands out a fresh capability.
	rec = f.do(t, http.MethodPost, "/api/v1/shares/"+created.ID+"/rotate-token", f.tenantID, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("rotate token = %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("rotate Cache-Control = %q", got)
	}
	var rotated rotateShareTokenResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &rotated); err != nil {
		t.Fatal(err)
	}
	if !share.ValidToken(rotated.Token) || rotated.Token == created.Token {
		t.Fatalf("rotated token is invalid or unchanged: %q", rotated.Token)
	}
	if rotated.ID != created.ID || rotated.Path != "/api/v1/share/"+rotated.Token {
		t.Fatalf("rotation changed share identity or path: %+v", rotated)
	}
	if got := f.do(t, http.MethodGet, oldPath, "", "", nil); got.Code != http.StatusNotFound {
		t.Fatalf("old token after rotation = %d, want 404", got.Code)
	}
	newFetch := f.do(t, http.MethodGet, rotated.Path, "", "", nil)
	if newFetch.Code != http.StatusOK {
		t.Fatalf("new token fetch = %d: %s", newFetch.Code, newFetch.Body.String())
	}
	if newFetch.Header().Get("X-Node-Count") != "1" {
		t.Fatalf("new token X-Node-Count = %q", newFetch.Header().Get("X-Node-Count"))
	}

	// Revoked shares reject both mutation paths with 409.
	rec = f.do(t, http.MethodPost, "/api/v1/shares/"+created.ID+"/revoke", f.tenantID, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke = %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodPatch, "/api/v1/shares/"+created.ID, f.tenantID, `{"name":"x"}`, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("patch revoked share = %d, want 409", rec.Code)
	}
	rec = f.do(t, http.MethodPost, "/api/v1/shares/"+created.ID+"/rotate-token", f.tenantID, "", nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("rotate revoked share = %d, want 409", rec.Code)
	}
}

func TestShareEditAndRotateTenantIsolationIntegration(t *testing.T) {
	f := newShareHTTPFixture(t)

	rec := f.do(t, http.MethodPost, "/api/v1/shares", f.tenantID,
		`{"name":"tenant-a","expression":"proto:vless","format":"links"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create share = %d: %s", rec.Code, rec.Body.String())
	}
	var created createShareResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	otherTenant := uuid.NewString()
	otherScope := store.TenantScope{TenantID: otherTenant}
	tenants := store.NewTenantRepository(f.store)
	if err := tenants.EnsureDefault(context.Background(), store.Tenant{
		ID: otherTenant, Name: "Other edit", Slug: "share-edit-other-" + otherTenant[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), otherScope) })

	// A saved query owned by tenant B must not be usable by tenant A.
	otherSaved, err := store.NewSavedQueryRepository(f.store).Create(context.Background(), otherScope, "other", "trust:T1")
	if err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodPatch, "/api/v1/shares/"+created.ID, f.tenantID,
		`{"savedQueryId":"`+otherSaved.ID+`"}`, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant saved query patch = %d, want 404", rec.Code)
	}

	rec = f.do(t, http.MethodPatch, "/api/v1/shares/"+created.ID, otherTenant,
		`{"name":"stolen"}`, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant patch = %d, want 404", rec.Code)
	}
	rec = f.do(t, http.MethodPost, "/api/v1/shares/"+created.ID+"/rotate-token", otherTenant, "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant rotate = %d, want 404", rec.Code)
	}
	if got := f.do(t, http.MethodGet, created.Path, "", "", nil); got.Code != http.StatusOK {
		t.Fatalf("original token still works after rejected rotation: %d", got.Code)
	}
}

func TestShareDeviceLimitDecision(t *testing.T) {
	cases := []struct {
		name       string
		distinct   int
		maxDevices int
		blocked    bool
	}{
		{name: "unlimited", distinct: 100, maxDevices: 0, blocked: false},
		{name: "below cap", distinct: 1, maxDevices: 2, blocked: false},
		{name: "at cap", distinct: 2, maxDevices: 2, blocked: false},
		{name: "above cap", distinct: 3, maxDevices: 2, blocked: true},
		{name: "zero devices", distinct: 0, maxDevices: 1, blocked: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := store.ShareDeviceAtLimit(tc.distinct, tc.maxDevices); got != tc.blocked {
				t.Fatalf("ShareDeviceAtLimit(%d, %d) = %v, want %v", tc.distinct, tc.maxDevices, got, tc.blocked)
			}
		})
	}
}

// TestShareDeviceLimitIntegration exercises the full path: distinct device
// hashes from request headers, 24h sliding window, 304 counting, rejected
// requests not counting, and 429 device_limit on the N+1-th device.
func TestShareDeviceLimitIntegration(t *testing.T) {
	f := newShareHTTPFixture(t)

	rec := f.do(t, http.MethodPost, "/api/v1/shares", f.tenantID,
		`{"name":"device-limited","expression":"proto:vless","format":"links","maxDevices":2}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create share = %d: %s", rec.Code, rec.Body.String())
	}
	var created createShareResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.MaxDevices != 2 {
		t.Fatalf("MaxDevices = %d, want 2", created.MaxDevices)
	}

	fetch := func(device string, headers map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		h := map[string]string{"X-Device-Fingerprint": device}
		for k, v := range headers {
			h[k] = v
		}
		return f.do(t, http.MethodGet, created.Path, "", "", h)
	}

	// Device A: 200 then 304; both are counted but remain one distinct device.
	first := fetch("device-a", nil)
	if first.Code != http.StatusOK {
		t.Fatalf("device A first fetch = %d: %s", first.Code, first.Body.String())
	}
	second := fetch("device-a", map[string]string{"If-None-Match": first.Header().Get("ETag")})
	if second.Code != http.StatusNotModified {
		t.Fatalf("device A conditional fetch = %d, want 304", second.Code)
	}

	// Device B: at the cap, still allowed.
	if got := fetch("device-b", nil); got.Code != http.StatusOK {
		t.Fatalf("device B fetch = %d: %s", got.Code, got.Body.String())
	}

	// Device C: N+1-th distinct device gets 429 and must not render or record.
	blocked := fetch("device-c", nil)
	if blocked.Code != http.StatusTooManyRequests {
		t.Fatalf("device C fetch = %d, want 429: %s", blocked.Code, blocked.Body.String())
	}
	if blocked.Body.Len() != 0 && strings.Contains(blocked.Body.String(), "api-a.example.com") {
		t.Fatal("device-limit response leaked rendered content")
	}
	var apiErr struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(blocked.Body.Bytes(), &apiErr); err != nil {
		t.Fatal(err)
	}
	if apiErr.Code != "device_limit" {
		t.Fatalf("429 code = %q, want device_limit", apiErr.Code)
	}

	// A known device at the cap can still refresh.
	if got := fetch("device-a", nil); got.Code != http.StatusOK {
		t.Fatalf("known device after cap = %d, want 200", got.Code)
	}

	// List reports maxDevices and the distinct device count (2 in 24h).
	list := f.do(t, http.MethodGet, "/api/v1/shares", f.tenantID, "", nil)
	if list.Code != http.StatusOK {
		t.Fatalf("list shares = %d", list.Code)
	}
	var listed struct {
		Shares []shareResponse `json:"shares"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Shares) != 1 || listed.Shares[0].MaxDevices != 2 || listed.Shares[0].ActiveDevices24h != 2 {
		t.Fatalf("share counters = %+v", listed.Shares)
	}

	// Rejected requests do not increment the access counter: only A(200),
	// A(304), B(200) and A(200) were recorded.
	if listed.Shares[0].AccessCount != 4 {
		t.Fatalf("access count = %d, want 4", listed.Shares[0].AccessCount)
	}

	// maxDevices=0 means unlimited even with many distinct devices.
	rec = f.do(t, http.MethodPost, "/api/v1/shares", f.tenantID,
		`{"name":"unlimited","expression":"proto:vless","format":"links","maxDevices":0}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create unlimited share = %d: %s", rec.Code, rec.Body.String())
	}
	var unlimited createShareResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &unlimited); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		got := f.do(t, http.MethodGet, unlimited.Path, "", "",
			map[string]string{"X-Device-Fingerprint": fmt.Sprintf("extra-device-%d", i)})
		if got.Code != http.StatusOK {
			t.Fatalf("unlimited device %d = %d, want 200", i, got.Code)
		}
	}
}

// TestShareDeviceLimitDistinctAndRejected asserts SQL-level semantics directly:
// failed statuses are excluded and repeated hashes count once. It also checks
// the cross-tenant PATCH for maxDevices returns 404.
func TestShareDeviceLimitStoreAndTenantIntegration(t *testing.T) {
	f := newShareHTTPFixture(t)
	repo := store.NewShareRepository(f.store)

	rec := f.do(t, http.MethodPost, "/api/v1/shares", f.tenantID,
		`{"name":"counted","expression":"proto:vless","format":"links","maxDevices":1}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create share = %d: %s", rec.Code, rec.Body.String())
	}
	var created createShareResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UTC()
	record := func(hash string, status int, at time.Time) {
		t.Helper()
		if err := repo.RecordAccess(ctx, f.scope, created.ID, store.ShareAccess{
			RemoteHash: hash, Status: status, AccessedAt: at,
		}); err != nil {
			t.Fatal(err)
		}
	}
	record("h1", 200, now.Add(-time.Hour))
	record("h1", 304, now.Add(-30*time.Minute))
	record("h2", 500, now.Add(-10*time.Minute)) // rejected, excluded
	record("h3", 200, now.Add(-25*time.Hour))   // outside window
	record("", 200, now.Add(-2*time.Minute))    // NULL hash, excluded
	count, err := repo.CountDistinctDevices(ctx, f.scope, created.ID, store.DeviceLimitWindow)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("distinct devices = %d, want 1", count)
	}

	// Cross-tenant PATCH of maxDevices must be 404, not 200 or 400.
	otherTenant := uuid.NewString()
	otherScope := store.TenantScope{TenantID: otherTenant}
	tenants := store.NewTenantRepository(f.store)
	if err := tenants.EnsureDefault(ctx, store.Tenant{
		ID: otherTenant, Name: "Other devices", Slug: "share-devices-other-" + otherTenant[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), otherScope) })
	rec = f.do(t, http.MethodPatch, "/api/v1/shares/"+created.ID, otherTenant,
		`{"maxDevices":9}`, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant maxDevices patch = %d, want 404: %s", rec.Code, rec.Body.String())
	}
}

func TestSharePaidOverrideHTTPIntegration(t *testing.T) {
	f := newShareHTTPFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	paidSource, err := store.NewSourceRepository(f.store).Create(ctx, f.scope, store.Source{
		Name: "paid", Kind: "manual", Visibility: "public", TrustClass: "T1",
		Category: store.SourceCategoryPaidSubscription, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ing := ingest.NewServiceWithSecretKey(ingeststore.New(f.store), []byte("share-api-identity"), []byte("share-api-secret"), testLogger())
	if _, err := ing.ImportContent(ctx, f.scope, paidSource.ID,
		"vless://33333333-3333-3333-3333-333333333333@paid-api.example.com:443?security=tls&type=tcp#Paid"); err != nil {
		t.Fatal(err)
	}

	create := func(body string) createShareResponse {
		t.Helper()
		rec := f.do(t, http.MethodPost, "/api/v1/shares", f.tenantID, body, nil)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create share = %d: %s", rec.Code, rec.Body.String())
		}
		var created createShareResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
			t.Fatal(err)
		}
		return created
	}

	defaultShare := create(`{"name":"default","expression":"proto:vless","format":"links"}`)
	if defaultShare.AllowPaid {
		t.Fatal("create response defaulted allowPaid to true")
	}

	// Preview and public rendering must agree: both exclude paid sources.
	preview := f.do(t, http.MethodGet, "/api/v1/shares/"+defaultShare.ID+"/preview", f.tenantID, "", nil)
	if preview.Code != http.StatusOK {
		t.Fatalf("default preview = %d: %s", preview.Code, preview.Body.String())
	}
	if preview.Header().Get("X-Node-Count") != "2" {
		t.Fatalf("default preview X-Node-Count = %q", preview.Header().Get("X-Node-Count"))
	}
	if strings.Contains(preview.Body.String(), "paid-api.example.com") {
		t.Fatal("paid node leaked into default preview")
	}
	public := f.do(t, http.MethodGet, defaultShare.Path, "", "", nil)
	if public.Code != http.StatusOK || public.Body.String() != preview.Body.String() {
		t.Fatalf("public body differs from preview:\npreview=%s\npublic=%s", preview.Body.String(), public.Body.String())
	}

	override := create(`{"name":"override","expression":"proto:vless","format":"links","allowPaid":true}`)
	if !override.AllowPaid {
		t.Fatal("create response lost allowPaid")
	}
	preview = f.do(t, http.MethodGet, "/api/v1/shares/"+override.ID+"/preview", f.tenantID, "", nil)
	if preview.Code != http.StatusOK {
		t.Fatalf("override preview = %d: %s", preview.Code, preview.Body.String())
	}
	if preview.Header().Get("X-Node-Count") != "3" {
		t.Fatalf("override preview X-Node-Count = %q", preview.Header().Get("X-Node-Count"))
	}
	if !strings.Contains(preview.Body.String(), "paid-api.example.com") {
		t.Fatalf("override preview missing paid node:\n%s", preview.Body.String())
	}
	public = f.do(t, http.MethodGet, override.Path, "", "", nil)
	if public.Code != http.StatusOK || public.Body.String() != preview.Body.String() {
		t.Fatalf("override public body differs from preview:\npreview=%s\npublic=%s", preview.Body.String(), public.Body.String())
	}

	// Turning the override off restores fail-closed rendering.
	rec := f.do(t, http.MethodPatch, "/api/v1/shares/"+override.ID, f.tenantID, `{"allowPaid":false}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable allowPaid = %d: %s", rec.Code, rec.Body.String())
	}
	var patched shareResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &patched); err != nil {
		t.Fatal(err)
	}
	if patched.AllowPaid {
		t.Fatal("allowPaid remained true after patch")
	}
	public = f.do(t, http.MethodGet, override.Path, "", "", nil)
	if public.Code != http.StatusOK || strings.Contains(public.Body.String(), "paid-api.example.com") {
		t.Fatalf("disabled override still exported paid nodes: %d %s", public.Code, public.Body.String())
	}
}
