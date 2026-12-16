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

func TestUpdateSourceHTTPIntegration(t *testing.T) {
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
	otherTenantID := uuid.NewString()
	scope := store.TenantScope{TenantID: tenantID}
	tenants := store.NewTenantRepository(st)
	for _, id := range []string{tenantID, otherTenantID} {
		if err := tenants.EnsureDefault(ctx, store.Tenant{
			ID: id, Name: "Source API " + id[:8], Slug: "source-api-" + id[:8],
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = tenants.Delete(context.Background(), store.TenantScope{TenantID: id})
		})
	}

	source, err := store.NewSourceRepository(st).Create(ctx, scope, store.Source{
		Name: "before", Kind: "subscription_url", URL: "https://example.com/sub",
		Visibility: "private", TrustClass: "T4", RefreshIntervalSec: 3600, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	otherSource, err := store.NewSourceRepository(st).Create(ctx, store.TenantScope{TenantID: otherTenantID}, store.Source{
		Name: "other", Kind: "manual", Visibility: "private", TrustClass: "T4", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = otherSource

	cfg := config.Config{
		AppEnv:            "test",
		HTTPAddr:          ":0",
		TenantIdentityKey: "source-api-identity",
		NodeSecretKey:     "source-api-secret",
		DefaultTenantID:   tenantID,
	}
	handler := newServer(cfg, st, testLogger()).handler()

	patch := func(body string, tenant string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/sources/"+source.ID, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if tenant == "" {
			tenant = tenantID
		}
		if cookie := testSessionFor(t, st, tenant); cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	rec := patch(`{"name":"after","refreshIntervalSec":600,"enabled":false,"noSpeedtest":true,"visibility":"public","trustClass":"T2","userAgent":"NodeHub-test"}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got sourceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != "after" || got.RefreshIntervalSec != 600 || got.Enabled || !got.NoSpeedtest ||
		got.Visibility != "public" || got.TrustClass != "T2" || got.UserAgent != "NodeHub-test" {
		t.Fatalf("updated source = %+v", got)
	}
	loaded, err := store.NewSourceRepository(st).Get(ctx, scope, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Name != "after" || loaded.RefreshIntervalSec != 600 || loaded.Enabled || !loaded.NoSpeedtest {
		t.Fatalf("stored source = %+v", loaded)
	}

	if rec := patch(`{"refreshIntervalSec":10}`, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("short interval status = %d, want 400", rec.Code)
	}
	if rec := patch(`{"trustClass":"T9"}`, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid trust status = %d, want 400", rec.Code)
	}
	if rec := patch(`{"url":""}`, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty subscription URL status = %d, want 400", rec.Code)
	}
	if rec := patch(`{"name":"cross-tenant"}`, otherTenantID); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant status = %d, want 404", rec.Code)
	}

	rec = patch(`{"enabled":true,"archived":true}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("archive status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got = sourceResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ArchivedAt == nil {
		t.Fatal("archived source response missing archivedAt")
	}
	refreshReq := httptest.NewRequest(http.MethodPost, "/api/v1/sources/"+source.ID+"/refresh", nil)
	if cookie := testSessionFor(t, st, tenantID); cookie != nil {
		refreshReq.AddCookie(cookie)
	}
	refreshRec := httptest.NewRecorder()
	handler.ServeHTTP(refreshRec, refreshReq)
	if refreshRec.Code != http.StatusConflict {
		t.Fatalf("archived refresh status = %d, want 409", refreshRec.Code)
	}
	rec = patch(`{"archived":false}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("restore status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got = sourceResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ArchivedAt != nil {
		t.Fatalf("restored source still archived: %+v body=%s", got, rec.Body.String())
	}
}

func TestSourceCategoryHTTPIntegration(t *testing.T) {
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
	otherTenantID := uuid.NewString()
	tenants := store.NewTenantRepository(st)
	for _, id := range []string{tenantID, otherTenantID} {
		if err := tenants.EnsureDefault(ctx, store.Tenant{
			ID: id, Name: "Source category API " + id[:8], Slug: "source-cat-" + id[:8],
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = tenants.Delete(context.Background(), store.TenantScope{TenantID: id})
		})
	}

	cfg := config.Config{
		AppEnv:            "test",
		HTTPAddr:          ":0",
		TenantIdentityKey: "source-cat-identity",
		NodeSecretKey:     "source-cat-secret",
		DefaultTenantID:   tenantID,
	}
	handler := newServer(cfg, st, testLogger()).handler()
	do := func(method, path, tenant, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if tenant == "" {
			tenant = tenantID
		}
		if cookie := testSessionFor(t, st, tenant); cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	rec := do(http.MethodPost, "/api/v1/sources", "",
		`{"name":"paid","kind":"manual","category":"paid_subscription"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create paid source = %d: %s", rec.Code, rec.Body.String())
	}
	var paid sourceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &paid); err != nil {
		t.Fatal(err)
	}
	if paid.Category != store.SourceCategoryPaidSubscription {
		t.Fatalf("created category = %q", paid.Category)
	}

	rec = do(http.MethodPost, "/api/v1/sources", "",
		`{"name":"default","kind":"manual"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create default source = %d: %s", rec.Code, rec.Body.String())
	}
	var defaulted sourceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &defaulted); err != nil {
		t.Fatal(err)
	}
	if defaulted.Category != store.SourceCategoryUnclassified {
		t.Fatalf("default category = %q, want unclassified", defaulted.Category)
	}

	rec = do(http.MethodPost, "/api/v1/sources", "", `{"name":"bad","kind":"manual","category":"paid"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_category") {
		t.Fatalf("invalid create = %d: %s", rec.Code, rec.Body.String())
	}

	rec = do(http.MethodPatch, "/api/v1/sources/"+paid.ID, "", `{"category":"wild"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update category = %d: %s", rec.Code, rec.Body.String())
	}
	var updated sourceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Category != store.SourceCategoryWild {
		t.Fatalf("updated category = %q", updated.Category)
	}

	rec = do(http.MethodPatch, "/api/v1/sources/"+paid.ID, "", `{"category":"free"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_category") {
		t.Fatalf("invalid update = %d: %s", rec.Code, rec.Body.String())
	}

	rec = do(http.MethodPatch, "/api/v1/sources/"+paid.ID, otherTenantID, `{"category":"public_free"}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant category update = %d, want 404", rec.Code)
	}

	// Probe traffic budget on create/update (positive, 0 -> unlimited, negative -> 400).
	rec = do(http.MethodPost, "/api/v1/sources", "", `{"name":"bad-budget","kind":"manual","probeTrafficBudgetBytes":-1}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_probe_budget") {
		t.Fatalf("negative budget create = %d: %s", rec.Code, rec.Body.String())
	}

	rec = do(http.MethodPost, "/api/v1/sources", "", `{"name":"capped","kind":"manual","probeTrafficBudgetBytes":104857600}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create with probe budget = %d: %s", rec.Code, rec.Body.String())
	}
	var capped sourceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &capped); err != nil {
		t.Fatal(err)
	}
	if capped.ProbeTrafficBudget == nil || *capped.ProbeTrafficBudget != 104857600 {
		t.Fatalf("created probe budget = %v, want 104857600", capped.ProbeTrafficBudget)
	}

	// Updating another field keeps existing probe budget untouched.
	rec = do(http.MethodPatch, "/api/v1/sources/"+capped.ID, "", `{"name":"capped-renamed"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("rename capped = %d: %s", rec.Code, rec.Body.String())
	}
	var renamed sourceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &renamed); err != nil {
		t.Fatal(err)
	}
	if renamed.ProbeTrafficBudget == nil || *renamed.ProbeTrafficBudget != 104857600 {
		t.Fatalf("omitted probe budget changed to %v, want 104857600", renamed.ProbeTrafficBudget)
	}

	// Reject negative budget on patch.
	rec = do(http.MethodPatch, "/api/v1/sources/"+capped.ID, "", `{"probeTrafficBudgetBytes":-5}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_probe_budget") {
		t.Fatalf("negative budget patch = %d: %s", rec.Code, rec.Body.String())
	}

	// Setting 0 clears the limit back to unlimited (nil/omitted).
	rec = do(http.MethodPatch, "/api/v1/sources/"+capped.ID, "", `{"probeTrafficBudgetBytes":0}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear budget patch = %d: %s", rec.Code, rec.Body.String())
	}
	var unlimited sourceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &unlimited); err != nil {
		t.Fatal(err)
	}
	if unlimited.ProbeTrafficBudget != nil {
		t.Fatalf("cleared probe budget = %v, want nil", *unlimited.ProbeTrafficBudget)
	}

	// Reject manual import on subscription_url sources.
	subRec := do(http.MethodPost, "/api/v1/sources", "", `{"name":"sub-only","kind":"subscription_url","url":"https://example.com/sub","refreshIntervalSec":3600}`)
	if subRec.Code != http.StatusCreated {
		t.Fatalf("create sub = %d: %s", subRec.Code, subRec.Body.String())
	}
	var sub sourceResponse
	if err := json.Unmarshal(subRec.Body.Bytes(), &sub); err != nil {
		t.Fatal(err)
	}
	impRec := do(http.MethodPost, "/api/v1/sources/"+sub.ID+"/import", "", `{"content":"ss://YWVzLTEyOC1nY206cGFzcw@203.0.113.10:8388#n1"}`)
	if impRec.Code != http.StatusConflict || !strings.Contains(impRec.Body.String(), "subscription_import_disabled") {
		t.Fatalf("import on subscription_url = %d: %s", impRec.Code, impRec.Body.String())
	}
}
