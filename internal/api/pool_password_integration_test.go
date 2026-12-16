package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestPoolPasswordMaskingIntegration(t *testing.T) {
	f := newPoolHTTPFixture(t)

	rec := f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
		`{"name":"Masked pool","expression":"proto:vless","strategy":"url-test","minTrustClass":"T1","maxNodes":100,"listenAddr":"127.0.0.1","listenPort":18310,"username":"custom-user","password":"custom-password"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create pool = %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"password"`) {
		t.Fatalf("create response leaked the password: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"hasCustomPassword":true`) {
		t.Fatalf("create response missing hasCustomPassword: %s", rec.Body.String())
	}
	var created poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Username != "custom-user" || !created.HasCustomPassword {
		t.Fatalf("created pool = %+v", created)
	}

	rec = f.do(t, http.MethodGet, "/api/v1/pools", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list pools = %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"password"`) {
		t.Fatalf("list response leaked the password: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"hasCustomPassword":true`) {
		t.Fatalf("list response missing hasCustomPassword: %s", rec.Body.String())
	}

	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+created.ID+"/preview", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("preview pool = %d: %s", rec.Code, rec.Body.String())
	}
	var preview poolPreviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Username != "custom-user" || preview.Password != "custom-password" {
		t.Fatalf("preview credentials = %q / %q", preview.Username, preview.Password)
	}

	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+created.ID+"/credentials", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("reveal credentials = %d: %s", rec.Code, rec.Body.String())
	}
	var credentials poolCredentialsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &credentials); err != nil {
		t.Fatal(err)
	}
	if credentials.Username != "custom-user" || credentials.Password != "custom-password" {
		t.Fatalf("revealed credentials = %q / %q", credentials.Username, credentials.Password)
	}

	// Omitting the password keeps the stored custom password.
	rec = f.do(t, http.MethodPatch, "/api/v1/pools/"+created.ID, f.tenantID, `{"name":"Masked pool 2"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch pool = %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"hasCustomPassword":true`) {
		t.Fatalf("patch without password cleared it: %s", rec.Body.String())
	}

	// An empty password clears the custom value and falls back to the
	// deterministic gateway credentials.
	rec = f.do(t, http.MethodPatch, "/api/v1/pools/"+created.ID, f.tenantID, `{"password":"","username":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear password = %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"hasCustomPassword":true`) {
		t.Fatalf("clear password left hasCustomPassword true: %s", rec.Body.String())
	}
	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+created.ID+"/preview", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("preview after clear = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Password == "custom-password" {
		t.Fatal("preview still returns the cleared custom password")
	}
	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+created.ID+"/credentials", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("reveal credentials after clear = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &credentials); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(credentials.Username, "pool-") {
		t.Fatalf("deterministic username = %q, want pool- prefix", credentials.Username)
	}
	if credentials.Password == "" || credentials.Password == "custom-password" {
		t.Fatalf("deterministic password = %q, want a non-custom value", credentials.Password)
	}
}
