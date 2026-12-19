package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSessionRoleAllowsWrite(t *testing.T) {
	cases := []struct {
		method string
		path   string
		role   string
		want   bool
	}{
		{http.MethodGet, "/api/v1/nodes", "viewer", true},
		{http.MethodPost, "/api/v1/nodes", "viewer", false},
		{http.MethodPatch, "/api/v1/nodes/abc", "member", false},
		{http.MethodDelete, "/api/v1/shares/abc", "member", false},
		{http.MethodPost, "/api/v1/nodes", "admin", true},
		{http.MethodPatch, "/api/v1/routing-rules/abc", "owner", true},
		{http.MethodPost, "/api/v1/auth/totp/disable", "viewer", true},
		{http.MethodPost, "/api/v1/mcp", "member", false},
		{http.MethodPost, "/api/v1/auth/login-key/rotate", "viewer", false},
		{http.MethodDelete, "/api/v1/auth/login-key", "member", false},
		{http.MethodPost, "/api/v1/auth/account", "viewer", true},
		{http.MethodPut, "/api/v1/settings", "", false},
	}
	for _, tc := range cases {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		if got := sessionRoleAllowsWrite(r, tc.role); got != tc.want {
			t.Errorf("%s %s role=%q = %v, want %v", tc.method, tc.path, tc.role, got, tc.want)
		}
	}
}
