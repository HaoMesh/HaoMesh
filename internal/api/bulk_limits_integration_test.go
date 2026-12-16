package api

import (
	"bytes"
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
	"haomesh/internal/store"
)

func TestBulkNodeLimitHTTPIntegration(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	tenantID := uuid.NewString()
	tenants := store.NewTenantRepository(st)
	if err := tenants.EnsureDefault(ctx, store.Tenant{
		ID: tenantID, Name: "Bulk limit", Slug: "bulk-limit-" + tenantID[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = tenants.Delete(context.Background(), store.TenantScope{TenantID: tenantID})
	})

	cfg := config.Config{
		AppEnv:            "test",
		HTTPAddr:          ":0",
		TenantIdentityKey: "bulk-limit-identity",
		NodeSecretKey:     "bulk-limit-secret",
		DefaultTenantID:   tenantID,
	}
	handler := newServer(cfg, st, testLogger()).handler()

	ids := make([]string, 1001)
	for i := range ids {
		ids[i] = uuid.NewString()
	}
	post := func(path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		if cookie := testSessionFor(t, st, tenantID); cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	rec := post("/api/v1/nodes/enabled", map[string]any{"nodeIds": ids, "enabled": false})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("enabled bulk over limit = %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "too_many_nodes") || !strings.Contains(body, "1000") || !strings.Contains(body, "batches") {
		t.Fatalf("enabled bulk error is not actionable: %s", body)
	}

	rec = post("/api/v1/nodes/tags", map[string]any{"nodeIds": ids, "add": []string{"custom:x"}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("tag bulk over limit = %d: %s", rec.Code, rec.Body.String())
	}
	body = rec.Body.String()
	if !strings.Contains(body, "invalid_nodes") || !strings.Contains(body, "1000") || !strings.Contains(body, "batches") {
		t.Fatalf("tag bulk error is not actionable: %s", body)
	}
}
