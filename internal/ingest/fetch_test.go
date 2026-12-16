package ingest

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"haomesh/internal/store"
)

func TestValidateFetchURL(t *testing.T) {
	if err := validateFetchURL(nil, false); err == nil {
		t.Fatal("nil URL was accepted")
	}

	cases := []struct {
		name         string
		raw          string
		allowPrivate bool
		wantErr      bool
	}{
		{name: "public https", raw: "https://example.com/sub", wantErr: false},
		{name: "public http", raw: "http://example.com/sub", wantErr: false},
		{name: "public ip literal", raw: "http://8.8.8.8/sub", wantErr: false},
		{name: "wrong scheme", raw: "ftp://example.com/sub", wantErr: true},
		{name: "missing host", raw: "https:///sub", wantErr: true},
		{name: "localhost default", raw: "http://localhost:8080/sub", wantErr: true},
		{name: "localhost allow private", raw: "http://localhost:8080/sub", allowPrivate: true, wantErr: false},
		{name: "loopback default", raw: "http://127.0.0.1:8080/sub", wantErr: true},
		{name: "loopback allow private", raw: "http://127.0.0.1:8080/sub", allowPrivate: true, wantErr: false},
		{name: "ipv6 loopback default", raw: "http://[::1]:8080/sub", wantErr: true},
		{name: "ipv6 loopback allow private", raw: "http://[::1]:8080/sub", allowPrivate: true, wantErr: false},
		{name: "mapped loopback default", raw: "http://[::ffff:127.0.0.1]/sub", wantErr: true},
		{name: "mapped loopback allow private", raw: "http://[::ffff:127.0.0.1]/sub", allowPrivate: true, wantErr: false},
		{name: "private default", raw: "http://192.168.1.1/sub", wantErr: true},
		{name: "private allow private", raw: "http://192.168.1.1/sub", allowPrivate: true, wantErr: false},
		{name: "metadata default", raw: "http://169.254.169.254/latest", wantErr: true},
		{name: "metadata allow private", raw: "http://169.254.169.254/latest", allowPrivate: true, wantErr: true},
		{name: "metadata hostname", raw: "http://metadata.google.internal/latest", wantErr: true},
		{name: "metadata hostname allow private", raw: "http://metadata.google.internal/latest", allowPrivate: true, wantErr: true},
		{name: "local suffix default", raw: "http://node.local/sub", wantErr: true},
		{name: "local suffix allow private", raw: "http://node.local/sub", allowPrivate: true, wantErr: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u, err := url.Parse(tc.raw)
			if err != nil {
				t.Fatalf("parse %q: %v", tc.raw, err)
			}
			err = validateFetchURL(u, tc.allowPrivate)
			if tc.wantErr && err == nil {
				t.Fatalf("validateFetchURL(%q, allowPrivate=%t) = nil, want error", tc.raw, tc.allowPrivate)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("validateFetchURL(%q, allowPrivate=%t) = %v, want nil", tc.raw, tc.allowPrivate, err)
			}
		})
	}
}

func TestRefreshCooldownRemaining(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	if got := refreshCooldownRemaining(nil, now); got != 0 {
		t.Fatalf("nil last fetch: got %v", got)
	}
	recent := now.Add(-5 * time.Second)
	if got := refreshCooldownRemaining(&recent, now); got != 10*time.Second {
		t.Fatalf("recent last fetch: got %v, want 10s", got)
	}
	old := now.Add(-manualRefreshCooldown)
	if got := refreshCooldownRemaining(&old, now); got != 0 {
		t.Fatalf("expired cooldown: got %v", got)
	}
}

func TestParseSubscriptionUserinfo(t *testing.T) {
	quota, used, upload, download, expires := parseSubscriptionUserinfo("upload=100; download=200; total=100000000; expire=1800000000")
	if quota == nil || *quota != 100000000 {
		t.Fatalf("quota = %v", quota)
	}
	if upload == nil || *upload != 100 || download == nil || *download != 200 {
		t.Fatalf("upload=%v download=%v", upload, download)
	}
	if used == nil || *used != 300 {
		t.Fatalf("used = %v", used)
	}
	if expires == nil || !expires.Equal(time.Unix(1800000000, 0).UTC()) {
		t.Fatalf("expires = %v", expires)
	}
}

func TestFetchSourceAppliesCustomHeaders(t *testing.T) {
	var gotUA, gotToken string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		gotToken = r.Header.Get("X-Token")
		_, _ = io.WriteString(w, "vless://11111111-1111-1111-1111-111111111111@example.com:443#n")
	}))
	defer server.Close()

	svc := &Service{allowPrivate: true}
	source := &store.Source{
		URL:       server.URL,
		UserAgent: "HaoMesh-test",
		Headers:   map[string]string{"X-Token": "abc"},
	}
	if _, err := svc.fetchSource(context.Background(), source); err != nil {
		t.Fatal(err)
	}
	if gotUA != "HaoMesh-test" || gotToken != "abc" {
		t.Fatalf("headers: UA=%q X-Token=%q", gotUA, gotToken)
	}
}

type fakeNodeFetcher struct {
	used    bool
	nodeID  string
	headers map[string]string
}

func (f *fakeNodeFetcher) FetchViaNode(_ context.Context, _ store.TenantScope, nodeID, _ string, headers map[string]string, _ int64) (*http.Response, error) {
	f.used = true
	f.nodeID = nodeID
	f.headers = headers
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/plain"}},
		Body:       io.NopCloser(strings.NewReader("vless://11111111-1111-1111-1111-111111111111@example.com:443#n")),
	}, nil
}

func TestFetchSourceThroughNode(t *testing.T) {
	fetcher := &fakeNodeFetcher{}
	svc := &Service{allowPrivate: true, nodeFetcher: fetcher}
	source := &store.Source{
		TenantID:    "00000000-0000-0000-0000-0000000000bb",
		URL:         "https://example.com/sub",
		ProxyNodeID: "00000000-0000-0000-0000-0000000000cc",
		UserAgent:   "HaoMesh-test",
		Headers:     map[string]string{"X-Token": "abc"},
	}
	fetched, err := svc.fetchSource(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	if !fetcher.used || fetcher.nodeID != source.ProxyNodeID {
		t.Fatalf("node fetcher used=%v node=%q", fetcher.used, fetcher.nodeID)
	}
	if fetcher.headers["X-Token"] != "abc" || fetcher.headers["User-Agent"] != "HaoMesh-test" {
		t.Fatalf("headers = %+v", fetcher.headers)
	}
	if fetched.Content == "" || fetched.HTTPStatus != http.StatusOK {
		t.Fatalf("fetched = %+v", fetched)
	}
}

func TestFetchSourceParseUsageToggle(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Subscription-Userinfo", "total=100000000; expire=1800000000")
		_, _ = io.WriteString(w, "vless://11111111-1111-1111-1111-111111111111@example.com:443#n")
	}))
	defer server.Close()

	svc := &Service{allowPrivate: true}
	off, err := svc.fetchSource(context.Background(), &store.Source{URL: server.URL, ParseUsage: false})
	if err != nil {
		t.Fatal(err)
	}
	if off.QuotaBytes != nil || off.ExpiresAt != nil {
		t.Fatalf("usage parsed despite toggle off: %+v", off)
	}
	on, err := svc.fetchSource(context.Background(), &store.Source{URL: server.URL, ParseUsage: true})
	if err != nil {
		t.Fatal(err)
	}
	if on.QuotaBytes == nil || on.ExpiresAt == nil {
		t.Fatalf("usage toggle on did not parse: %+v", on)
	}
}

func TestFetchSourceETagAndSSRFGuard(t *testing.T) {
	etag := `"v1"`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		w.Header().Set("Subscription-Userinfo", "total=100000000; expire=1800000000")
		_, _ = io.WriteString(w, "vless://11111111-1111-1111-1111-111111111111@example.com:443#n")
	}))
	defer server.Close()

	svc := &Service{allowPrivate: true}
	source := &store.Source{URL: server.URL, ParseUsage: true}
	first, err := svc.fetchSource(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	if first.NotModified || first.Content == "" || first.ETag != etag {
		t.Fatalf("first fetch = %+v", first)
	}
	if first.QuotaBytes == nil || *first.QuotaBytes != 100000000 {
		t.Fatalf("quota = %v", first.QuotaBytes)
	}

	source.ETag = etag
	second, err := svc.fetchSource(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	if !second.NotModified {
		t.Fatalf("second fetch = %+v, want not modified", second)
	}

	svc.allowPrivate = false
	if _, err := svc.fetchSource(context.Background(), source); err == nil {
		t.Fatal("private address was not blocked")
	}
}

func TestRefreshSourceIntegration(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	tenantID := uuid.NewString()
	tenants := store.NewTenantRepository(st)
	if err := tenants.EnsureDefault(ctx, store.Tenant{ID: tenantID, Name: "Fetch Test", Slug: "fetch-" + tenantID[:8]}); err != nil {
		t.Fatal(err)
	}
	scope := store.TenantScope{TenantID: tenantID}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	etag := `"feed-v1"`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		w.Header().Set("Subscription-Userinfo", "total=5000000; expire=1800000000")
		_, _ = io.WriteString(w, "vless://11111111-1111-1111-1111-111111111111@example.com:443?security=tls#n")
	}))
	defer server.Close()

	sources := store.NewSourceRepository(st)
	source, err := sources.Create(ctx, scope, store.Source{
		Name: "url-source", Kind: "subscription_url", URL: server.URL,
		Visibility: "private", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(testStore{st}, []byte("test-key"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc.allowPrivate = true

	first, err := svc.RefreshSource(ctx, scope, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if first.Nodes != 1 || first.NotModified {
		t.Fatalf("first refresh = %+v", first)
	}
	loaded, err := sources.Get(ctx, scope, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ETag != etag || loaded.QuotaBytes == nil || *loaded.QuotaBytes != 5000000 {
		t.Fatalf("source health = %+v", loaded)
	}

	_, err = svc.RefreshSource(ctx, scope, source.ID)
	var cooldown *RefreshCooldownError
	if !errors.As(err, &cooldown) || cooldown.RetryAfter <= 0 {
		t.Fatalf("immediate refresh = %v, want cooldown", err)
	}

	// Simulate a completed cooldown without sleeping in the test.
	if err := sources.UpdateFetchState(ctx, scope, source.ID, store.FetchState{
		FetchedAt: time.Now().UTC().Add(-manualRefreshCooldown - time.Second),
		Success:   true,
	}); err != nil {
		t.Fatal(err)
	}

	second, err := svc.RefreshSource(ctx, scope, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !second.NotModified {
		t.Fatalf("second refresh = %+v", second)
	}
}

// TestRefreshSourceRawInvalidBytesIntegration covers the URL fetch path. An
// HTTP body can legitimately contain NUL and invalid UTF-8 bytes; importing it
// must still succeed for the healthy entries and store a sanitized snapshot.
func TestRefreshSourceRawInvalidBytesIntegration(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	tenantID := uuid.NewString()
	tenants := store.NewTenantRepository(st)
	if err := tenants.EnsureDefault(ctx, store.Tenant{ID: tenantID, Name: "Fetch Invalid Text", Slug: "fetch-bad-" + tenantID[:8]}); err != nil {
		t.Fatal(err)
	}
	scope := store.TenantScope{TenantID: tenantID}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	body := []byte("vless://11111111-1111-1111-1111-111111111111@good.example.com:443?security=tls#good\n" +
		"vless://22222222-2222-2222-2222-222222222222@nul.example.com:443?security=tls#bad\x00name\n" +
		"vless://33333333-3333-3333-3333-333333333333@utf.example.com:443?security=tls#bad\xffname\n")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"raw-bytes"`)
		_, _ = w.Write(body)
	}))
	defer server.Close()

	sources := store.NewSourceRepository(st)
	source, err := sources.Create(ctx, scope, store.Source{
		Name: "url-invalid-text", Kind: "subscription_url", URL: server.URL,
		Visibility: "private", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(testStore{st}, []byte("test-key"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc.allowPrivate = true

	result, err := svc.RefreshSource(ctx, scope, source.ID)
	if err != nil {
		t.Fatalf("refresh with invalid body bytes: %v", err)
	}
	if result.Nodes != 1 || result.Errors != 2 {
		t.Fatalf("refresh result = %+v, want 1 node and 2 errors", result)
	}

	var snapshotContent, contentRef string
	if err := st.Pool().QueryRow(ctx,
		`SELECT COALESCE(content,''), COALESCE(content_ref,'')
		 FROM source_snapshots
		 WHERE tenant_id=$1 AND source_id=$2 ORDER BY fetched_at DESC LIMIT 1`,
		scope.TenantID, source.ID).Scan(&snapshotContent, &contentRef); err != nil {
		t.Fatal(err)
	}
	if snapshotContent != "" {
		t.Fatalf("fetched snapshot plaintext content must be empty, got %d bytes", len(snapshotContent))
	}
	if !strings.HasPrefix(contentRef, "sealed:v1:") {
		t.Fatalf("fetched snapshot content_ref = %q, want sealed envelope", contentRef)
	}

	loaded, err := sources.Get(ctx, scope, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.LastSuccessAt == nil || loaded.ConsecutiveFailures != 0 {
		t.Fatalf("source health = %+v, want a successful fetch", loaded)
	}
	if loaded.LastError != "2 entries failed" {
		t.Fatalf("source last error = %q, want the per-entry summary", loaded.LastError)
	}
}

// TestFetchSourceSanitizesHeaderMetadata ensures header bytes that PostgreSQL
// cannot store do not abort snapshot/fetch-state writes.
func TestFetchSourceSanitizesHeaderMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; name=\xff")
		w.Header().Set("ETag", "\"etag-\xff\"")
		_, _ = io.WriteString(w, "vless://11111111-1111-1111-1111-111111111111@example.com:443#n")
	}))
	defer server.Close()

	svc := &Service{allowPrivate: true}
	fetched, err := svc.fetchSource(context.Background(), &store.Source{URL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	if !utf8.ValidString(fetched.ContentType) || !utf8.ValidString(fetched.ETag) {
		t.Fatalf("header metadata is not valid UTF-8: content-type=%q etag=%q",
			fetched.ContentType, fetched.ETag)
	}
}
