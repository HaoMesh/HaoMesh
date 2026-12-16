package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"nodehub/internal/store"
)

func TestPoolUsageEndpointIntegration(t *testing.T) {
	f := newPoolHTTPFixture(t)

	rec := f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
		`{"name":"Metered","expression":"proto:vless","strategy":"select","minTrustClass":"T1","listenPort":18600,"dailyQuotaBytes":1000,"rateLimitBps":5000}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create metered pool = %d: %s", rec.Code, rec.Body.String())
	}
	var created poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.DailyQuotaBytes != 1000 || created.RateLimitBPS != 5000 {
		t.Fatalf("created limits = %+v", created)
	}

	// A pool with no traffic reports zeros and a null remaining value only when
	// unlimited; a quota of 1000 reports the full remainder.
	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+created.ID+"/usage", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("empty usage = %d: %s", rec.Code, rec.Body.String())
	}
	var empty poolUsageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &empty); err != nil {
		t.Fatal(err)
	}
	if empty.PoolID != created.ID || empty.Date != time.Now().UTC().Format("2006-01-02") {
		t.Fatalf("empty usage metadata = %+v", empty)
	}
	if empty.UploadBytes != 0 || empty.DownloadBytes != 0 || empty.TotalBytes != 0 || empty.Connections != 0 {
		t.Fatalf("empty usage totals = %+v", empty)
	}
	if empty.DailyQuotaBytes != 1000 || empty.RateLimitBPS != 5000 {
		t.Fatalf("empty usage limits = %+v", empty)
	}
	if empty.RemainingBytes == nil || *empty.RemainingBytes != 1000 || empty.Exhausted {
		t.Fatalf("empty usage remaining/exhausted = %+v", empty)
	}
	if empty.Users == nil || len(empty.Users) != 0 {
		t.Fatalf("empty usage users = %+v, want empty array", empty.Users)
	}

	usage := store.NewUsageRepository(f.store)
	if err := usage.AddUsage(context.Background(), f.scope, created.ID, "alice", 300, 200, 2); err != nil {
		t.Fatal(err)
	}
	if err := usage.AddUsage(context.Background(), f.scope, created.ID, "bob", 100, 100, 1); err != nil {
		t.Fatal(err)
	}

	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+created.ID+"/usage", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("usage = %d: %s", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("usage Cache-Control = %q", cc)
	}
	var got poolUsageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.UploadBytes != 400 || got.DownloadBytes != 300 || got.TotalBytes != 700 || got.Connections != 3 {
		t.Fatalf("usage totals = %+v", got)
	}
	if got.RemainingBytes == nil || *got.RemainingBytes != 300 || got.Exhausted {
		t.Fatalf("usage remaining/exhausted = %+v", got)
	}
	if len(got.Users) != 2 || got.Users[0].Username != "alice" || got.Users[1].Username != "bob" {
		t.Fatalf("usage users = %+v", got.Users)
	}
	if got.Users[0].TotalBytes != 500 || got.Users[1].TotalBytes != 200 {
		t.Fatalf("per-user totals = %+v", got.Users)
	}

	// Crossing the quota clamps remaining to zero and flags exhaustion.
	if err := usage.AddUsage(context.Background(), f.scope, created.ID, "alice", 400, 0, 0); err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+created.ID+"/usage", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("over-quota usage = %d: %s", rec.Code, rec.Body.String())
	}
	var over poolUsageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &over); err != nil {
		t.Fatal(err)
	}
	if over.TotalBytes != 1100 || over.RemainingBytes == nil || *over.RemainingBytes != 0 || !over.Exhausted {
		t.Fatalf("over-quota usage = %+v", over)
	}

	// Unlimited pools return null remaining and never exhaust.
	rec = f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
		`{"name":"Unmetered","expression":"proto:vless","strategy":"select","minTrustClass":"T1","listenPort":18601}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create unmetered pool = %d: %s", rec.Code, rec.Body.String())
	}
	var unmetered poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &unmetered); err != nil {
		t.Fatal(err)
	}
	if err := usage.AddUsage(context.Background(), f.scope, unmetered.ID, "carol", 10, 10, 1); err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+unmetered.ID+"/usage", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("unmetered usage = %d: %s", rec.Code, rec.Body.String())
	}
	var free poolUsageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &free); err != nil {
		t.Fatal(err)
	}
	if free.TotalBytes != 20 || free.RemainingBytes != nil || free.Exhausted {
		t.Fatalf("unmetered usage = %+v", free)
	}

	// Cross-tenant and invalid ids are opaque 404s.
	otherTenant := uuid.NewString()
	tenants := store.NewTenantRepository(f.store)
	if err := tenants.EnsureDefault(context.Background(), store.Tenant{
		ID: otherTenant, Name: "Usage Other", Slug: "usage-other-" + otherTenant[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = tenants.Delete(context.Background(), store.TenantScope{TenantID: otherTenant})
	})
	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+created.ID+"/usage", otherTenant, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant usage = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodGet, "/api/v1/pools/not-a-uuid/usage", f.tenantID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("invalid id usage = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+uuid.NewString()+"/usage", f.tenantID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown pool usage = %d, want 404: %s", rec.Code, rec.Body.String())
	}
}

func TestPoolCreationLimitsValidationIntegration(t *testing.T) {
	f := newPoolHTTPFixture(t)

	cases := []struct {
		name string
		body string
	}{
		{"negative daily quota", `{"name":"x","strategy":"select","listenPort":18610,"dailyQuotaBytes":-1}`},
		{"oversized daily quota", `{"name":"x","strategy":"select","listenPort":18610,"dailyQuotaBytes":1125899906842625}`},
		{"negative rate limit", `{"name":"x","strategy":"select","listenPort":18610,"rateLimitBps":-1}`},
		{"oversized rate limit", `{"name":"x","strategy":"select","listenPort":18610,"rateLimitBps":10000000001}`},
	}
	for _, tc := range cases {
		rec := f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID, tc.body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400: %s", tc.name, rec.Code, rec.Body.String())
		}
	}

	// Zero values mean unlimited and are accepted.
	rec := f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
		`{"name":"Zero Limits","strategy":"select","minTrustClass":"T1","listenPort":18611,"dailyQuotaBytes":0,"rateLimitBps":0}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("zero limits pool = %d: %s", rec.Code, rec.Body.String())
	}
	var created poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.DailyQuotaBytes != 0 || created.RateLimitBPS != 0 {
		t.Fatalf("zero limits = %+v", created)
	}

	// List returns the persisted limits.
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
	if len(listed.Pools) != 1 || listed.Pools[0].DailyQuotaBytes != 0 || listed.Pools[0].RateLimitBPS != 0 {
		t.Fatalf("listed pools = %+v", listed.Pools)
	}
}
