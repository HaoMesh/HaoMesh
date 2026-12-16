package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"nodehub/internal/auth"
)

func TestRequiredScopeForRequest(t *testing.T) {
	cases := []struct {
		method string
		path   string
		want   string
	}{
		{http.MethodGet, "/api/v1/sources", auth.ScopeSourcesRead},
		{http.MethodPost, "/api/v1/sources", auth.ScopeSourcesWrite},
		{http.MethodPost, "/api/v1/sources/123/import", auth.ScopeSourcesWrite},
		{http.MethodDelete, "/api/v1/sources/123", auth.ScopeSourcesWrite},
		{http.MethodGet, "/api/v1/nodes", auth.ScopeNodesRead},
		{http.MethodPatch, "/api/v1/nodes/123", auth.ScopeNodesWrite},
		{http.MethodGet, "/api/v1/nodes/123/detection-results", auth.ScopeDetectionRead},
		{http.MethodPost, "/api/v1/nodes/123/unlock-check", auth.ScopeDetectionWrite},
		{http.MethodPost, "/api/v1/detection-targets", auth.ScopeDetectionWrite},
		{http.MethodGet, "/api/v1/detection-targets", auth.ScopeDetectionRead},
		{http.MethodPost, "/api/v1/inspection-jobs", auth.ScopeDetectionWrite},
		{http.MethodGet, "/api/v1/route-rules", auth.ScopeRoutingRead},
		{http.MethodPost, "/api/v1/hosts", auth.ScopeRoutingWrite},
		{http.MethodGet, "/api/v1/shares", auth.ScopeSharesRead},
		{http.MethodPut, "/api/v1/delivery-templates/123", auth.ScopeSharesWrite},
		{http.MethodGet, "/api/v1/pools", auth.ScopePoolsRead},
		{http.MethodPost, "/api/v1/pools/123/runtime/apply", auth.ScopePoolsWrite},
		{http.MethodGet, "/api/v1/auth/status", ""},
		{http.MethodGet, "/api/v1/unknown-future-endpoint", auth.ScopeAdminAll},
	}
	for _, tc := range cases {
		if got := requiredScopeForRequest(tc.method, tc.path); got != tc.want {
			t.Errorf("%s %s = %q, want %q", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestIsSessionOnlyPath(t *testing.T) {
	for _, path := range []string{
		"/api/v1/api-tokens",
		"/api/v1/api-tokens/abc",
		"/api/v1/api-tokens/abc/revoke",
		"/api/v1/auth/logout",
	} {
		if !isSessionOnlyPath(path) {
			t.Errorf("%s should be session-only", path)
		}
	}
	for _, path := range []string{"/api/v1/sources", "/api/v1/auth/status"} {
		if isSessionOnlyPath(path) {
			t.Errorf("%s should not be session-only", path)
		}
	}
}

func TestExtractAPIToken(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/sources", nil)
	req.Header.Set("Authorization", "Bearer nh_abc123")
	if got := extractAPIToken(req); got != "nh_abc123" {
		t.Fatalf("Bearer extract = %q", got)
	}

	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/sources", nil)
	req2.Header.Set("X-API-Key", "nh_xyz789")
	if got := extractAPIToken(req2); got != "nh_xyz789" {
		t.Fatalf("X-API-Key extract = %q", got)
	}
}

func TestWithAuthRejectsInvalidBearerToken(t *testing.T) {
	handler := withAuth(nil, nil, time.Hour, authTestHandler())
	req := authRequest(http.MethodPost, "/api/v1/sources", "203.0.113.5:1234")
	req.Header.Set("Origin", "https://agent.example")
	req.Header.Set("Authorization", "Bearer nh_badtoken")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (Bearer token should skip CSRF 403 and fail with 401 invalid_token)", rec.Code)
	}
}
