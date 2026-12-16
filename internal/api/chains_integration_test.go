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

	"haomesh/internal/config"
	"haomesh/internal/ingest"
	ingeststore "haomesh/internal/ingest/storeadapter"
	"haomesh/internal/store"
)

type chainHTTPFixture struct {
	server   *http.Server
	store    *store.Store
	tenantID string
}

func newChainHTTPFixture(t *testing.T) *chainHTTPFixture {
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
		ID: tenantID, Name: "Chain API", Slug: "chain-api-" + tenantID[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	source, err := store.NewSourceRepository(st).Create(ctx, scope, store.Source{
		Name: "chain-api", Kind: "manual", Visibility: "private", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		AppEnv:            "test",
		HTTPAddr:          ":0",
		TenantIdentityKey: "chain-api-identity",
		NodeSecretKey:     "chain-api-secret",
		DefaultTenantID:   tenantID,
	}
	ing := ingest.NewServiceWithSecretKey(ingeststore.New(st), []byte(cfg.TenantIdentityKey), []byte(cfg.NodeSecretKey), testLogger())
	if _, err := ing.ImportContent(ctx, scope, source.ID, strings.Join([]string{
		"vless://11111111-1111-1111-1111-111111111111@entry.example.com:443?security=tls&type=tcp&sni=entry.example.com#EntryNode",
		"vless://22222222-2222-2222-2222-222222222222@relay.example.com:443?security=tls&type=tcp&sni=relay.example.com#RelayNode",
		"vless://33333333-3333-3333-3333-333333333333@exit.example.com:443?security=tls&type=tcp&sni=exit.example.com#ExitNode",
	}, "\n")); err != nil {
		t.Fatal(err)
	}
	return &chainHTTPFixture{server: NewServer(cfg, st, testLogger()), store: st, tenantID: tenantID}
}

func (f *chainHTTPFixture) do(t *testing.T, method, path, tenant, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if cookie := testSessionFor(t, f.store, tenant); cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	f.server.Handler.ServeHTTP(rec, req)
	return rec
}

func TestChainEndpointsIntegration(t *testing.T) {
	f := newChainHTTPFixture(t)

	body := `{"name":"Tokyo Chain","hops":[{"expression":"entry.example.com"},{"expression":"relay.example.com"},{"expression":"exit.example.com"}]}`
	rec := f.do(t, http.MethodPost, "/api/v1/chains", f.tenantID, body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create chain = %d: %s", rec.Code, rec.Body.String())
	}
	var created chainResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.Name != "Tokyo Chain" || !created.Enabled {
		t.Fatalf("created chain = %+v", created)
	}
	if len(created.Hops) != 3 {
		t.Fatalf("created hops = %+v", created.Hops)
	}
	wantRoles := []string{store.ChainRoleEntry, store.ChainRoleRelay, store.ChainRoleExit}
	for i, hop := range created.Hops {
		if hop.Position != i+1 || hop.Role != wantRoles[i] {
			t.Fatalf("hop %d = %+v", i, hop)
		}
		if hop.ID == "" || hop.Expression == "" {
			t.Fatalf("hop %d identity = %+v", i, hop)
		}
	}

	rec = f.do(t, http.MethodGet, "/api/v1/chains", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list chains = %d", rec.Code)
	}
	var listed struct {
		Chains []chainResponse `json:"chains"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Chains) != 1 || listed.Chains[0].ID != created.ID {
		t.Fatalf("listed chains = %+v", listed.Chains)
	}

	rec = f.do(t, http.MethodGet, "/api/v1/chains/"+created.ID+"/preview", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("preview chain = %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("preview Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	var preview chainPreviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.NodeCount != 3 || len(preview.Hops) != 3 {
		t.Fatalf("preview = %+v", preview)
	}
	if preview.TrustClass == "" || preview.CreatedAt == "" {
		t.Fatalf("preview metadata = %+v", preview)
	}
	ids := map[string]bool{}
	for _, hop := range preview.Hops {
		ids[hop.NodeID] = true
		if hop.Server == "" || hop.NodeName == "" || hop.Port == 0 || hop.Tier == "" {
			t.Fatalf("preview hop metadata incomplete: %+v", hop)
		}
	}
	if len(ids) != 3 {
		t.Fatalf("preview selected duplicate nodes: %+v", preview.Hops)
	}
	if got := strings.Count(preview.Content, "dialer-proxy:"); got != 2 {
		t.Fatalf("dialer-proxy count = %d, want 2\n%s", got, preview.Content)
	}
	if !strings.Contains(preview.Content, "MATCH,chain-") {
		t.Fatalf("MATCH rule missing:\n%s", preview.Content)
	}
	for _, want := range []string{"entry.example.com", "relay.example.com", "exit.example.com"} {
		if !strings.Contains(preview.Content, want) {
			t.Fatalf("preview YAML missing %q:\n%s", want, preview.Content)
		}
	}

	// Repeated previews are identical.
	rec = f.do(t, http.MethodGet, "/api/v1/chains/"+created.ID+"/preview", f.tenantID, "")
	var again chainPreviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &again); err != nil {
		t.Fatal(err)
	}
	if again.Content != preview.Content {
		t.Fatal("chain preview is not deterministic")
	}

	rec = f.do(t, http.MethodDelete, "/api/v1/chains/"+created.ID, f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete chain = %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodGet, "/api/v1/chains/"+created.ID+"/preview", f.tenantID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("preview deleted chain = %d, want 404", rec.Code)
	}
}

func TestChainEndpointsValidationIntegration(t *testing.T) {
	f := newChainHTTPFixture(t)

	cases := []struct {
		name string
		body string
		want int
	}{
		{"missing name", `{"hops":[{"expression":"entry.example.com"},{"expression":"exit.example.com"}]}`, http.StatusBadRequest},
		{"comma name", `{"name":"a,b","hops":[{"expression":"entry.example.com"},{"expression":"exit.example.com"}]}`, http.StatusBadRequest},
		{"whitespace name", `{"name":" a ","hops":[{"expression":"entry.example.com"},{"expression":"exit.example.com"}]}`, http.StatusBadRequest},
		{"one hop", `{"name":"x","hops":[{"expression":"entry.example.com"}]}`, http.StatusBadRequest},
		{"nine hops", `{"name":"x","hops":[` + strings.Repeat(`{"expression":"entry.example.com"},`, 8) + `{"expression":"exit.example.com"}]}`, http.StatusBadRequest},
		{"empty expression", `{"name":"x","hops":[{"expression":"entry.example.com"},{"expression":"  "}]}`, http.StatusBadRequest},
		{"bad expression", `{"name":"x","hops":[{"expression":"entry.example.com"},{"expression":"proto:"}]}`, http.StatusBadRequest},
		{"first role relay", `{"name":"x","hops":[{"expression":"entry.example.com","role":"relay"},{"expression":"exit.example.com"}]}`, http.StatusBadRequest},
		{"last role relay", `{"name":"x","hops":[{"expression":"entry.example.com"},{"expression":"exit.example.com","role":"relay"}]}`, http.StatusBadRequest},
		{"middle role entry", `{"name":"x","hops":[{"expression":"entry.example.com"},{"expression":"relay.example.com","role":"entry"},{"expression":"exit.example.com"}]}`, http.StatusBadRequest},
		{"unknown role", `{"name":"x","hops":[{"expression":"entry.example.com","role":"middle"},{"expression":"exit.example.com"}]}`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		rec := f.do(t, http.MethodPost, "/api/v1/chains", f.tenantID, tc.body)
		if rec.Code != tc.want {
			t.Fatalf("%s: status = %d, want %d: %s", tc.name, rec.Code, tc.want, rec.Body.String())
		}
	}

	// Explicit correct roles are accepted.
	rec := f.do(t, http.MethodPost, "/api/v1/chains", f.tenantID,
		`{"name":"Explicit","hops":[{"expression":"entry.example.com","role":"entry"},{"expression":"relay.example.com","role":"relay"},{"expression":"exit.example.com","role":"exit"}]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("explicit roles = %d: %s", rec.Code, rec.Body.String())
	}

	// Duplicate name is a per-tenant 409.
	rec = f.do(t, http.MethodPost, "/api/v1/chains", f.tenantID,
		`{"name":"Explicit","hops":[{"expression":"entry.example.com"},{"expression":"exit.example.com"}]}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate name = %d, want 409: %s", rec.Code, rec.Body.String())
	}

	// Empty and loop are 422s.
	rec = f.do(t, http.MethodPost, "/api/v1/chains", f.tenantID,
		`{"name":"Empty","hops":[{"expression":"NoSuchNode"},{"expression":"exit.example.com"}]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create empty chain = %d: %s", rec.Code, rec.Body.String())
	}
	var empty chainResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &empty); err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodGet, "/api/v1/chains/"+empty.ID+"/preview", f.tenantID, "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty preview = %d, want 422: %s", rec.Code, rec.Body.String())
	}
	var apiErr struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &apiErr)
	if apiErr.Code != "chain_empty" {
		t.Fatalf("empty error code = %q", apiErr.Code)
	}

	rec = f.do(t, http.MethodPost, "/api/v1/chains", f.tenantID,
		`{"name":"Loop","hops":[{"expression":"entry.example.com"},{"expression":"entry.example.com"}]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create loop chain = %d: %s", rec.Code, rec.Body.String())
	}
	var loop chainResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &loop); err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodGet, "/api/v1/chains/"+loop.ID+"/preview", f.tenantID, "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("loop preview = %d, want 422: %s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &apiErr)
	if apiErr.Code != "chain_loop" {
		t.Fatalf("loop error code = %q", apiErr.Code)
	}
}

func TestChainEndpointsTenantIsolationIntegration(t *testing.T) {
	f := newChainHTTPFixture(t)

	rec := f.do(t, http.MethodPost, "/api/v1/chains", f.tenantID,
		`{"name":"Isolated","hops":[{"expression":"entry.example.com"},{"expression":"exit.example.com"}]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create chain = %d: %s", rec.Code, rec.Body.String())
	}
	var created chainResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	otherTenant := uuid.NewString()
	otherScope := store.TenantScope{TenantID: otherTenant}
	tenants := store.NewTenantRepository(f.store)
	if err := tenants.EnsureDefault(context.Background(), store.Tenant{
		ID: otherTenant, Name: "Other Chain", Slug: "chain-other-" + otherTenant[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), otherScope) })

	rec = f.do(t, http.MethodGet, "/api/v1/chains", otherTenant, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("other tenant list = %d", rec.Code)
	}
	var listed struct {
		Chains []chainResponse `json:"chains"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Chains) != 0 {
		t.Fatalf("tenant B saw %d chains", len(listed.Chains))
	}
	rec = f.do(t, http.MethodGet, "/api/v1/chains/"+created.ID+"/preview", otherTenant, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant preview = %d, want 404", rec.Code)
	}
	rec = f.do(t, http.MethodDelete, "/api/v1/chains/"+created.ID, otherTenant, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant delete = %d, want 404", rec.Code)
	}
}

func TestChainHealthIntegration(t *testing.T) {
	f := newChainHTTPFixture(t)
	rec := f.do(t, http.MethodPost, "/api/v1/chains", f.tenantID,
		`{"name":"Health Chain","hops":[{"expression":"entry.example.com"},{"expression":"exit.example.com"}]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create chain = %d: %s", rec.Code, rec.Body.String())
	}
	var created chainResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodGet, "/api/v1/chains/"+created.ID+"/health", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("chain health = %d: %s", rec.Code, rec.Body.String())
	}
	var health chainHealthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
		t.Fatal(err)
	}
	if health.ChainID != created.ID || health.TrustClass == "" || len(health.Hops) != 2 {
		t.Fatalf("health = %+v", health)
	}
	if health.Hops[0].NodeID == "" || health.Hops[1].NodeID == "" || health.Hops[0].Status == "" {
		t.Fatalf("health hops = %+v", health.Hops)
	}
}

func TestChainProbeIntegration(t *testing.T) {
	f := newChainHTTPFixture(t)
	rec := f.do(t, http.MethodPost, "/api/v1/chains", f.tenantID,
		`{"name":"Probe Chain","hops":[{"expression":"entry.example.com"},{"expression":"exit.example.com"}]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create chain = %d: %s", rec.Code, rec.Body.String())
	}
	var created chainResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	rec = f.do(t, http.MethodPost, "/api/v1/chains/"+created.ID+"/probe", f.tenantID, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("create probe = %d: %s", rec.Code, rec.Body.String())
	}
	var probe chainProbeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &probe); err != nil {
		t.Fatal(err)
	}
	if probe.ID == "" || probe.Status != "pending" || probe.TestURL == "" {
		t.Fatalf("probe = %+v", probe)
	}

	rec = f.do(t, http.MethodGet, "/api/v1/chains/"+created.ID+"/health", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("health = %d: %s", rec.Code, rec.Body.String())
	}
	var health chainHealthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
		t.Fatal(err)
	}
	if health.ActiveProbe == nil || health.ActiveProbe.ID != probe.ID {
		t.Fatalf("health active probe = %+v", health.ActiveProbe)
	}

	repo := store.NewChainProbeRepository(f.store)
	claimed, err := repo.ClaimPending(context.Background(), f.tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if claimed == nil || claimed.ID != probe.ID || claimed.Status != "running" {
		t.Fatalf("claimed = %+v", claimed)
	}
	if err := repo.Complete(context.Background(), claimed.ID, 123, "", ""); err != nil {
		t.Fatal(err)
	}

	rec = f.do(t, http.MethodGet, "/api/v1/chains/"+created.ID+"/health", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("health after complete = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
		t.Fatal(err)
	}
	if health.ActiveProbe == nil || health.ActiveProbe.Status != "success" ||
		health.ActiveProbe.LatencyMS == nil || *health.ActiveProbe.LatencyMS != 123 {
		t.Fatalf("completed active probe = %+v", health.ActiveProbe)
	}

	otherTenant := uuid.NewString()
	otherScope := store.TenantScope{TenantID: otherTenant}
	tenants := store.NewTenantRepository(f.store)
	if err := tenants.EnsureDefault(context.Background(), store.Tenant{
		ID: otherTenant, Name: "Other Probe", Slug: "probe-other-" + otherTenant[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), otherScope) })
	rec = f.do(t, http.MethodPost, "/api/v1/chains/"+created.ID+"/probe", otherTenant, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant probe = %d, want 404", rec.Code)
	}
}
