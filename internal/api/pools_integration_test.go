package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nodehub/internal/config"
	"nodehub/internal/ingest"
	ingeststore "nodehub/internal/ingest/storeadapter"
	"nodehub/internal/store"
)

type poolHTTPFixture struct {
	server   *http.Server
	store    *store.Store
	tenantID string
	scope    store.TenantScope
}

func newPoolHTTPFixture(t *testing.T) *poolHTTPFixture {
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
		ID: tenantID, Name: "Pool API", Slug: "pool-api-" + tenantID[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	publicSource, err := store.NewSourceRepository(st).Create(ctx, scope, store.Source{
		Name: "public", Kind: "manual", Visibility: "public", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	privateSource, err := store.NewSourceRepository(st).Create(ctx, scope, store.Source{
		Name: "private", Kind: "manual", Visibility: "private", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		AppEnv:            "test",
		HTTPAddr:          ":0",
		TenantIdentityKey: "pool-api-identity",
		NodeSecretKey:     "pool-api-secret",
		DefaultTenantID:   tenantID,
	}
	ing := ingest.NewServiceWithSecretKey(ingeststore.New(st), []byte(cfg.TenantIdentityKey), []byte(cfg.NodeSecretKey), testLogger())
	if _, err := ing.ImportContent(ctx, scope, publicSource.ID, strings.Join([]string{
		"vless://11111111-1111-1111-1111-111111111111@api-a.example.com:443?security=tls&type=tcp&sni=a.example.com#A",
		"vless://22222222-2222-2222-2222-222222222222@api-b.example.com:443?security=tls&type=tcp&sni=b.example.com#B",
	}, "\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := ing.ImportContent(ctx, scope, privateSource.ID,
		"vless://33333333-3333-3333-3333-333333333333@private-api.example.com:443?security=tls&type=tcp#P"); err != nil {
		t.Fatal(err)
	}

	server := NewServer(cfg, st, testLogger())
	return &poolHTTPFixture{server: server, store: st, tenantID: tenantID, scope: scope}
}

func (f *poolHTTPFixture) do(t *testing.T, method, path, tenant, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if cookie := testSessionFor(t, f.store, tenant); cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	f.server.Handler.ServeHTTP(rec, req)
	return rec
}

func TestPoolEndpointsIntegration(t *testing.T) {
	f := newPoolHTTPFixture(t)

	rec := f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
		`{"name":"Pool API","expression":"proto:vless","strategy":"url-test","minTrustClass":"T1","maxNodes":100,"listenAddr":"127.0.0.1","listenPort":18300}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create pool = %d: %s", rec.Code, rec.Body.String())
	}
	var created poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.Name != "Pool API" || created.Expression != "proto:vless" {
		t.Fatalf("created pool = %+v", created)
	}
	if created.Strategy != "url-test" || created.MinTrustClass != "T1" || created.MaxNodes != 100 {
		t.Fatalf("created pool fields = %+v", created)
	}
	if created.ListenAddr != "127.0.0.1" || created.ListenPort != 18300 || !created.Enabled {
		t.Fatalf("created listen fields = %+v", created)
	}

	rec = f.do(t, http.MethodGet, "/api/v1/pools", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list pools = %d", rec.Code)
	}
	var listed struct {
		Pools []poolResponse `json:"pools"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Pools) != 1 || listed.Pools[0].ID != created.ID {
		t.Fatalf("listed pools = %+v", listed.Pools)
	}

	// Preview resolves private nodes too (pools are authenticated resources).
	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+created.ID+"/preview", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("preview pool = %d: %s", rec.Code, rec.Body.String())
	}
	var preview poolPreviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.NodeCount != 3 {
		t.Fatalf("preview node count = %d, want 3", preview.NodeCount)
	}
	if preview.Username == "" || preview.Password == "" {
		t.Fatalf("preview credentials = %+v", preview)
	}
	if preview.Strategy != "url-test" || preview.ListenAddr != "127.0.0.1" || preview.ListenPort != 18300 {
		t.Fatalf("preview metadata = %+v", preview)
	}
	for _, want := range []string{"api-a.example.com", "api-b.example.com", "private-api.example.com", "mixed-port: 18300", "authentication:"} {
		if !strings.Contains(preview.Content, want) {
			t.Fatalf("preview YAML missing %q:\n%s", want, preview.Content)
		}
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("preview Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}

	// Rendering twice must return identical bytes and credentials.
	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+created.ID+"/preview", f.tenantID, "")
	var again poolPreviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &again); err != nil {
		t.Fatal(err)
	}
	if again.Content != preview.Content || again.Username != preview.Username || again.Password != preview.Password {
		t.Fatal("pool preview is not deterministic")
	}

	// Saved query snapshot.
	saved, err := store.NewSavedQueryRepository(f.store).Create(context.Background(), f.scope, "pool-saved", "proto:vless")
	if err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
		`{"name":"Saved Pool","savedQueryId":"`+saved.ID+`","strategy":"select","minTrustClass":"T1","listenPort":18301}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create saved pool = %d: %s", rec.Code, rec.Body.String())
	}
	var savedPool poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &savedPool); err != nil {
		t.Fatal(err)
	}
	if savedPool.Expression != "proto:vless" || savedPool.SavedQueryID != saved.ID {
		t.Fatalf("saved pool snapshot = %+v", savedPool)
	}

	rec = f.do(t, http.MethodDelete, "/api/v1/pools/"+created.ID, f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete pool = %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+created.ID+"/preview", f.tenantID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("preview deleted pool = %d, want 404", rec.Code)
	}
}

func TestPoolEndpointsValidationIntegration(t *testing.T) {
	f := newPoolHTTPFixture(t)

	cases := []struct {
		name string
		body string
		want int
	}{
		{"missing name", `{"strategy":"select","listenPort":18400}`, http.StatusBadRequest},
		{"bad name", `{"name":"a,b","strategy":"select","listenPort":18400}`, http.StatusBadRequest},
		{"bad strategy", `{"name":"x","strategy":"random","listenPort":18400}`, http.StatusBadRequest},
		{"bad trust", `{"name":"x","strategy":"select","minTrustClass":"T9","listenPort":18400}`, http.StatusBadRequest},
		{"bad max", `{"name":"x","strategy":"select","maxNodes":20001,"listenPort":18400}`, http.StatusBadRequest},
		{"bad addr", `{"name":"x","strategy":"select","listenAddr":"localhost","listenPort":18400}`, http.StatusBadRequest},
		{"bad port", `{"name":"x","strategy":"select","listenPort":0}`, http.StatusBadRequest},
		{"both selectors", `{"name":"x","expression":"proto:vless","savedQueryId":"` + uuid.NewString() + `","strategy":"select","listenPort":18400}`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		rec := f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID, tc.body)
		if rec.Code != tc.want {
			t.Fatalf("%s: status = %d, want %d: %s", tc.name, rec.Code, tc.want, rec.Body.String())
		}
	}

	// Port collision is a 409.
	rec := f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
		`{"name":"First","strategy":"select","minTrustClass":"T1","listenPort":18401}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create first pool = %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
		`{"name":"Second","strategy":"select","minTrustClass":"T1","listenPort":18401}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate port = %d, want 409: %s", rec.Code, rec.Body.String())
	}

	// A saved query owned by another tenant is not found.
	otherTenant := uuid.NewString()
	otherScope := store.TenantScope{TenantID: otherTenant}
	tenants := store.NewTenantRepository(f.store)
	if err := tenants.EnsureDefault(context.Background(), store.Tenant{
		ID: otherTenant, Name: "Other", Slug: "pool-other-" + otherTenant[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), otherScope) })
	otherSaved, err := store.NewSavedQueryRepository(f.store).Create(context.Background(), otherScope, "other", "proto:vless")
	if err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
		`{"name":"Cross","savedQueryId":"`+otherSaved.ID+`","strategy":"select","listenPort":18402}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant saved query = %d, want 404: %s", rec.Code, rec.Body.String())
	}

	// An empty selector renders as 422 rather than invalid YAML.
	rec = f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
		`{"name":"Empty","expression":"proto:no-such-protocol","strategy":"select","minTrustClass":"T1","listenPort":18403}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create empty pool = %d: %s", rec.Code, rec.Body.String())
	}
	var empty poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &empty); err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+empty.ID+"/preview", f.tenantID, "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty preview = %d, want 422: %s", rec.Code, rec.Body.String())
	}
}

func TestPoolEndpointsTenantIsolationIntegration(t *testing.T) {
	f := newPoolHTTPFixture(t)

	rec := f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
		`{"name":"Isolated","expression":"proto:vless","strategy":"select","minTrustClass":"T1","listenPort":18410}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create pool = %d: %s", rec.Code, rec.Body.String())
	}
	var created poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	otherTenant := uuid.NewString()
	otherScope := store.TenantScope{TenantID: otherTenant}
	tenants := store.NewTenantRepository(f.store)
	if err := tenants.EnsureDefault(context.Background(), store.Tenant{
		ID: otherTenant, Name: "Other", Slug: "pool-iso-" + otherTenant[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), otherScope) })

	rec = f.do(t, http.MethodGet, "/api/v1/pools", otherTenant, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("other tenant list = %d", rec.Code)
	}
	var listed struct {
		Pools []poolResponse `json:"pools"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Pools) != 0 {
		t.Fatalf("tenant B saw %d pools", len(listed.Pools))
	}
	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+created.ID+"/preview", otherTenant, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant preview = %d, want 404", rec.Code)
	}
	rec = f.do(t, http.MethodDelete, "/api/v1/pools/"+created.ID, otherTenant, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant delete = %d, want 404", rec.Code)
	}
}

func TestPoolUpdateQueryAndListenerIntegration(t *testing.T) {
	f := newPoolHTTPFixture(t)

	// Create two saved queries and two pools to verify expression, savedQueryId
	// snapshot/detach, listenAddr/listenPort updates, and 400/404/409 errors.
	qRepo := store.NewSavedQueryRepository(f.store)
	sq, err := qRepo.Create(context.Background(), f.scope, "vless-only", "proto:vless")
	if err != nil {
		t.Fatal(err)
	}

	rec := f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
		`{"name":"Primary","expression":"proto:trojan","strategy":"select","minTrustClass":"T1","listenPort":18420}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create pool A = %d: %s", rec.Code, rec.Body.String())
	}
	var poolA poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &poolA); err != nil {
		t.Fatal(err)
	}

	rec = f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
		`{"name":"Secondary","expression":"proto:vless","strategy":"select","minTrustClass":"T1","listenPort":18421}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create pool B = %d: %s", rec.Code, rec.Body.String())
	}

	// Switch Primary to savedQueryId + updated listenAddr/listenPort.
	rec = f.do(t, http.MethodPatch, "/api/v1/pools/"+poolA.ID, f.tenantID,
		`{"savedQueryId":"`+sq.ID+`","listenAddr":"127.0.0.1","listenPort":18422}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch savedQueryId + listener = %d: %s", rec.Code, rec.Body.String())
	}
	var updated poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.SavedQueryID != sq.ID || updated.Expression != "proto:vless" {
		t.Fatalf("savedQuery update = %+v, want savedQueryId=%s expr=proto:vless", updated, sq.ID)
	}
	if updated.ListenAddr != "127.0.0.1" || updated.ListenPort != 18422 {
		t.Fatalf("listener update = %s:%d, want 127.0.0.1:18422", updated.ListenAddr, updated.ListenPort)
	}

	// Editing expression detaches savedQueryId cleanly.
	rec = f.do(t, http.MethodPatch, "/api/v1/pools/"+poolA.ID, f.tenantID,
		`{"expression":"proto:trojan AND trust:T1"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch expression = %d: %s", rec.Code, rec.Body.String())
	}
	var updatedExpr poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &updatedExpr); err != nil {
		t.Fatal(err)
	}
	if updatedExpr.SavedQueryID != "" || updatedExpr.Expression != "proto:trojan AND trust:T1" {
		t.Fatalf("expression update = %+v, want detached savedQueryId", updatedExpr)
	}

	// Clearing expression to "" resets selector to match all eligible nodes.
	rec = f.do(t, http.MethodPatch, "/api/v1/pools/"+poolA.ID, f.tenantID, `{"expression":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear expression = %d: %s", rec.Code, rec.Body.String())
	}
	var cleared poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &cleared); err != nil {
		t.Fatal(err)
	}
	if cleared.Expression != "" || cleared.SavedQueryID != "" {
		t.Fatalf("cleared selector = %+v, want empty expression & savedQueryId", cleared)
	}

	// Validation & conflict checks: mutually exclusive selector, invalid query, invalid addr/port, 404 savedQueryId, 409 port_in_use.
	for _, tc := range []struct {
		name string
		body string
		want int
		code string
	}{
		{"both expression and savedQueryId", `{"expression":"proto:vless","savedQueryId":"` + sq.ID + `"}`, http.StatusBadRequest, "invalid_query"},
		{"invalid expression syntax", `{"expression":"(proto:vless"}`, http.StatusBadRequest, "invalid_query"},
		{"invalid listenAddr", `{"listenAddr":"not-an-ip.example"}`, http.StatusBadRequest, "invalid_listen_addr"},
		{"invalid listenPort", `{"listenPort":70000}`, http.StatusBadRequest, "invalid_listen_port"},
		{"missing savedQueryId", `{"savedQueryId":"` + uuid.NewString() + `"}`, http.StatusNotFound, "not_found"},
		{"duplicate listenPort", `{"listenPort":18421}`, http.StatusConflict, "port_in_use"},
	} {
		rec = f.do(t, http.MethodPatch, "/api/v1/pools/"+poolA.ID, f.tenantID, tc.body)
		if rec.Code != tc.want {
			t.Fatalf("%s = %d, want %d: %s", tc.name, rec.Code, tc.want, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), tc.code) {
			t.Fatalf("%s body = %s, want code %q", tc.name, rec.Body.String(), tc.code)
		}
	}
}
