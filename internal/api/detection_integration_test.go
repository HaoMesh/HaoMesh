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
	"nodehub/internal/store"
)

type detectionHTTPFixture struct {
	server   *http.Server
	store    *store.Store
	tenantID string
	otherID  string
}

func newDetectionHTTPFixture(t *testing.T) *detectionHTTPFixture {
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
	otherID := uuid.NewString()
	tenants := store.NewTenantRepository(st)
	for _, id := range []string{tenantID, otherID} {
		if err := tenants.EnsureDefault(ctx, store.Tenant{
			ID: id, Name: "Detection API", Slug: "detection-api-" + id[:8],
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tenants.Delete(context.Background(), store.TenantScope{TenantID: id}) })
	}
	cfg := config.Config{
		AppEnv: "test", HTTPAddr: ":0", TenantIdentityKey: "detection-identity",
		NodeSecretKey: "detection-secret", DefaultTenantID: tenantID,
	}
	return &detectionHTTPFixture{server: NewServer(cfg, st, testLogger()), store: st, tenantID: tenantID, otherID: otherID}
}

func (f *detectionHTTPFixture) do(t *testing.T, method, path, tenant, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if cookie := testSessionFor(t, f.store, tenant); cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	f.server.Handler.ServeHTTP(rec, req)
	return rec
}

func TestNodeDetectionResultsEndpointIntegration(t *testing.T) {
	f := newDetectionHTTPFixture(t)
	ctx := context.Background()

	// Create a manual source and import one HTTP node via API.
	srcRec := f.do(t, http.MethodPost, "/api/v1/sources", f.tenantID, `{"name":"node-detect-src","kind":"manual","visibility":"private","trustClass":"T1"}`)
	if srcRec.Code != http.StatusCreated {
		t.Fatalf("create source = %d: %s", srcRec.Code, srcRec.Body.String())
	}
	var src struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(srcRec.Body.Bytes(), &src); err != nil {
		t.Fatal(err)
	}
	impRec := f.do(t, http.MethodPost, "/api/v1/sources/"+src.ID+"/import", f.tenantID,
		`{"content":"ss://YWVzLTEyOC1nY206cGFzc3dvcmQ@203.0.113.10:8388#unlock-test-node"}`)
	if impRec.Code != http.StatusOK {
		t.Fatalf("import = %d: %s", impRec.Code, impRec.Body.String())
	}
	nodesRec := f.do(t, http.MethodGet, "/api/v1/nodes?limit=5", f.tenantID, "")
	if nodesRec.Code != http.StatusOK {
		t.Fatalf("list nodes = %d: %s", nodesRec.Code, nodesRec.Body.String())
	}
	var nodesPayload struct {
		Nodes []struct {
			ID string `json:"id"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(nodesRec.Body.Bytes(), &nodesPayload); err != nil || len(nodesPayload.Nodes) != 1 {
		t.Fatalf("nodes = %+v, err = %v", nodesPayload, err)
	}
	nodeID := nodesPayload.Nodes[0].ID

	plan, err := store.NewDetectionPlanRepository(f.store).Create(ctx, store.TenantScope{TenantID: f.tenantID}, store.CreateDetectionPlanInput{
		Name:            "media-unlock",
		ScopeExpression: "proto:ss",
		IntervalSec:     300,
		Enabled:         true,
		Targets: []store.DetectionTarget{{
			Name: "Netflix", URL: "https://www.netflix.com/title/80018499", ExpectMarker: "80018499",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	statusCode := 200
	if err := store.NewDetectionPlanRepository(f.store).CreateResult(ctx, store.TenantScope{TenantID: f.tenantID}, store.DetectionResult{
		PlanID: plan.ID, NodeID: nodeID, Target: "Netflix", Status: "granted",
		Evidence: "marker ok", HTTPStatus: &statusCode, DurationMS: 33, ProbedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	rec := f.do(t, http.MethodGet, "/api/v1/nodes/"+nodeID+"/detection-results", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("node detection results = %d: %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Results []detectionResultResponse   `json:"results"`
		Plans   []nodeDetectionPlanResponse `json:"plans"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Results) != 1 || payload.Results[0].Target != "Netflix" || payload.Results[0].PlanName != "media-unlock" ||
		payload.Results[0].URL != "https://www.netflix.com/title/80018499" || payload.Results[0].Status != "granted" {
		t.Fatalf("unexpected node detection results: %+v", payload.Results)
	}
	if len(payload.Plans) != 1 || !payload.Plans[0].MatchesNode {
		t.Fatalf("unexpected node detection plans: %+v", payload.Plans)
	}

	// Cross-tenant and unknown node must return 404.
	cross := f.do(t, http.MethodGet, "/api/v1/nodes/"+nodeID+"/detection-results", f.otherID, "")
	if cross.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant node detection results = %d, want 404", cross.Code)
	}
}
