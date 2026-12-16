package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestPoolLimitsUpdateIntegration(t *testing.T) {
	f := newPoolHTTPFixture(t)
	rec := f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
		`{"name":"Limits","expression":"proto:vless","strategy":"select","listenPort":18430}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create pool = %d: %s", rec.Code, rec.Body.String())
	}
	var created poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodPatch, "/api/v1/pools/"+created.ID+"/limits", f.tenantID,
		`{"dailyQuotaBytes":1073741824,"rateLimitBps":8000}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update limits = %d: %s", rec.Code, rec.Body.String())
	}
	var updated poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.DailyQuotaBytes != 1<<30 || updated.RateLimitBPS != 8000 {
		t.Fatalf("updated limits = %+v", updated)
	}
	rec = f.do(t, http.MethodPatch, "/api/v1/pools/"+created.ID+"/limits", f.tenantID,
		`{"dailyQuotaBytes":-1,"rateLimitBps":0}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("negative limits = %d, want 400", rec.Code)
	}
	rec = f.do(t, http.MethodPatch, "/api/v1/pools/00000000-0000-0000-0000-000000000000/limits", f.tenantID,
		`{"dailyQuotaBytes":0,"rateLimitBps":0}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing pool limits = %d, want 404", rec.Code)
	}
}
