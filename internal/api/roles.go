package api

import (
	"net/http"
	"strings"

	"haomesh/internal/model"
)

// sessionRoleAllowsWrite enforces the tenant role model for browser sessions.
//
// owner/admin: all tenant writes
// member/viewer: read-only tenant access; self-service auth endpoints and MCP
//
//	read/mutation tools are delegated to their own scope checks.
//
// API token callers are handled separately by requiredScopeForRequest.
func sessionRoleAllowsWrite(r *http.Request, role string) bool {
	if !isMutating(r.Method) {
		return true
	}
	path := r.URL.Path
	// Self-service account endpoints (password, TOTP, logout, session cleanup).
	// Sensitive site-wide auth management (login-key rotate/disable, setup) is
	// deliberately not included.
	switch path {
	case "/api/v1/auth/account",
		"/api/v1/auth/sessions/revoke-others",
		"/api/v1/auth/totp/setup",
		"/api/v1/auth/totp/enable",
		"/api/v1/auth/totp/disable",
		"/api/v1/auth/logout":
		return true
	case "/api/v1/auth/login-key":
		// POST is login with the one-time key; DELETE disables it (admin only).
		return r.Method == http.MethodPost
	}
	switch strings.ToLower(strings.TrimSpace(role)) {
	case model.MemberRoleOwner, model.MemberRoleAdmin:
		return true
	default:
		return false
	}
}

func writeRoleForbidden(w http.ResponseWriter, r *http.Request) {
	writeAPIError(w, r, http.StatusForbidden, "insufficient_role", "this action requires an owner or admin role")
}
