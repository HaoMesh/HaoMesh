package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"haomesh/internal/config"
	"haomesh/internal/store"
)

type probeBudgetSourceHTTPResponse struct {
	SourceID    string `json:"sourceId"`
	Name        string `json:"name"`
	NoSpeedtest bool   `json:"noSpeedtest"`
	LimitBytes  *int64 `json:"limitBytes"`
	UsedBytes   int64  `json:"usedBytes"`
}

type probeBudgetHTTPResponse struct {
	GlobalBytes      int64                           `json:"globalBytes"`
	GlobalLimitBytes int64                           `json:"globalLimitBytes"`
	Sources          []probeBudgetSourceHTTPResponse `json:"sources"`
}

// TestProbeBudgetEndpointIntegration exercises GET /api/v1/probes/budget against
// a real store. It is skipped unless TEST_DATABASE_URL is set.
func TestProbeBudgetEndpointIntegration(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)

	tenants := store.NewTenantRepository(st)
	tenantA := uuid.NewString()
	tenantB := uuid.NewString()
	scopeA := store.TenantScope{TenantID: tenantA}
	scopeB := store.TenantScope{TenantID: tenantB}
	if err := tenants.EnsureDefault(ctx, store.Tenant{ID: tenantA, Name: "Budget API A", Slug: "budget-api-a-" + tenantA[:8]}); err != nil {
		t.Fatalf("ensure tenant A: %v", err)
	}
	if err := tenants.EnsureDefault(ctx, store.Tenant{ID: tenantB, Name: "Budget API B", Slug: "budget-api-b-" + tenantB[:8]}); err != nil {
		t.Fatalf("ensure tenant B: %v", err)
	}
	t.Cleanup(func() {
		_ = tenants.Delete(context.Background(), scopeA)
		_ = tenants.Delete(context.Background(), scopeB)
	})

	sources := store.NewSourceRepository(st)
	alphaLimit := int64(1000)
	alpha, err := sources.Create(ctx, scopeA, store.Source{
		Name: "budget-alpha", Kind: "manual", Visibility: "private", TrustClass: "T1", Enabled: true,
		NoSpeedtest: true, ProbeTrafficBudgetBytes: &alphaLimit,
	})
	if err != nil {
		t.Fatalf("create alpha source: %v", err)
	}
	beta, err := sources.Create(ctx, scopeA, store.Source{
		Name: "budget-beta", Kind: "manual", Visibility: "private", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatalf("create beta source: %v", err)
	}
	other, err := sources.Create(ctx, scopeB, store.Source{
		Name: "budget-other", Kind: "manual", Visibility: "private", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatalf("create other-tenant source: %v", err)
	}

	const globalBudget int64 = 1_000_000
	budget := store.NewProbeBudgetRepository(st)
	reserve := func(scope store.TenantScope, sourceID string, bytes, sourceLimit int64) {
		t.Helper()
		ok, err := budget.Reserve(ctx, scope, sourceID, bytes, sourceLimit, globalBudget)
		if err != nil {
			t.Fatalf("reserve %d bytes: %v", bytes, err)
		}
		if !ok {
			t.Fatalf("reserve %d bytes was rejected", bytes)
		}
	}
	reserve(scopeA, alpha.ID, 600, alphaLimit)
	reserve(scopeA, beta.ID, 1234, 0)
	reserve(scopeB, other.ID, 77, 0)

	cfg := config.Config{
		AppEnv:                 "test",
		HTTPAddr:               ":0",
		TenantIdentityKey:      "test-tenant-identity-key",
		NodeSecretKey:          "test-node-secret-key",
		DefaultTenantID:        tenantA,
		ProbeGlobalBudgetBytes: globalBudget,
	}
	server := NewServer(cfg, st, testLogger())

	fetch := func(tenantID string) (probeBudgetHTTPResponse, *httptest.ResponseRecorder) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/probes/budget", nil)
		if cookie := testSessionFor(t, st, tenantID); cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		server.Handler.ServeHTTP(rec, req)
		var body probeBudgetHTTPResponse
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode budget response: %v (body=%s)", err, rec.Body.String())
			}
		}
		return body, rec
	}

	gotA, recA := fetch(tenantA)
	if recA.Code != http.StatusOK {
		t.Fatalf("tenant A status = %d, body = %s", recA.Code, recA.Body.String())
	}
	if gotA.GlobalBytes != 1834 {
		t.Fatalf("tenant A globalBytes = %d, want 1834", gotA.GlobalBytes)
	}
	if gotA.GlobalLimitBytes != globalBudget {
		t.Fatalf("tenant A globalLimitBytes = %d, want %d", gotA.GlobalLimitBytes, globalBudget)
	}
	if len(gotA.Sources) != 2 {
		t.Fatalf("tenant A sources = %+v, want 2", gotA.Sources)
	}

	byID := make(map[string]probeBudgetSourceHTTPResponse, len(gotA.Sources))
	for _, source := range gotA.Sources {
		byID[source.SourceID] = source
	}

	gotAlpha, ok := byID[alpha.ID]
	if !ok {
		t.Fatalf("tenant A budget missing alpha source: %+v", gotA.Sources)
	}
	if gotAlpha.Name != "budget-alpha" || !gotAlpha.NoSpeedtest {
		t.Fatalf("alpha = %+v, want name budget-alpha with noSpeedtest", gotAlpha)
	}
	if gotAlpha.LimitBytes == nil || *gotAlpha.LimitBytes != alphaLimit {
		t.Fatalf("alpha limitBytes = %v, want %d", gotAlpha.LimitBytes, alphaLimit)
	}
	if gotAlpha.UsedBytes != 600 {
		t.Fatalf("alpha usedBytes = %d, want 600", gotAlpha.UsedBytes)
	}

	gotBeta, ok := byID[beta.ID]
	if !ok {
		t.Fatalf("tenant A budget missing beta source: %+v", gotA.Sources)
	}
	if gotBeta.Name != "budget-beta" || gotBeta.NoSpeedtest {
		t.Fatalf("beta = %+v, want name budget-beta without noSpeedtest", gotBeta)
	}
	if gotBeta.LimitBytes != nil {
		t.Fatalf("beta limitBytes = %d, want nil", *gotBeta.LimitBytes)
	}
	if gotBeta.UsedBytes != 1234 {
		t.Fatalf("beta usedBytes = %d, want 1234", gotBeta.UsedBytes)
	}

	if _, leaked := byID[other.ID]; leaked {
		t.Fatalf("tenant A budget leaked tenant B source %s", other.ID)
	}

	gotB, recB := fetch(tenantB)
	if recB.Code != http.StatusOK {
		t.Fatalf("tenant B status = %d, body = %s", recB.Code, recB.Body.String())
	}
	if gotB.GlobalBytes != 77 {
		t.Fatalf("tenant B globalBytes = %d, want 77", gotB.GlobalBytes)
	}
	if gotB.GlobalLimitBytes != globalBudget {
		t.Fatalf("tenant B globalLimitBytes = %d, want %d", gotB.GlobalLimitBytes, globalBudget)
	}
	if len(gotB.Sources) != 1 || gotB.Sources[0].SourceID != other.ID {
		t.Fatalf("tenant B sources = %+v, want only %s", gotB.Sources, other.ID)
	}
	if gotB.Sources[0].UsedBytes != 77 {
		t.Fatalf("tenant B usedBytes = %d, want 77", gotB.Sources[0].UsedBytes)
	}
}
