package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"haomesh/internal/auth"
	"haomesh/internal/model"
)

type apiTokenResponse struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	TokenPrefix string     `json:"tokenPrefix"`
	Scopes      []string   `json:"scopes"`
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
	LastUsedAt  *time.Time `json:"lastUsedAt,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
	RevokedAt   *time.Time `json:"revokedAt,omitempty"`
	Recoverable bool       `json:"recoverable"`
}

func toAPITokenResponse(tok model.APIToken) apiTokenResponse {
	scopes := tok.Scopes
	if scopes == nil {
		scopes = []string{}
	}
	return apiTokenResponse{
		ID:          tok.ID,
		Name:        tok.Name,
		TokenPrefix: tok.TokenPrefix,
		Scopes:      scopes,
		ExpiresAt:   tok.ExpiresAt,
		LastUsedAt:  tok.LastUsedAt,
		CreatedAt:   tok.CreatedAt,
		RevokedAt:   tok.RevokedAt,
		Recoverable: tok.Recoverable,
	}
}

type createAPITokenRequest struct {
	Name          string   `json:"name"`
	Scopes        []string `json:"scopes"`
	ExpiresInDays *int     `json:"expiresInDays,omitempty"`
}

func (s *Server) handleListAPITokens(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	if s.apiTokens == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "tokens_unavailable", "API token store not configured")
		return
	}
	tokens, err := s.apiTokens.List(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	out := make([]apiTokenResponse, 0, len(tokens))
	for _, tok := range tokens {
		out = append(out, toAPITokenResponse(tok))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"tokens":          out,
		"availableScopes": auth.AllAPIScopes(),
	})
}

func (s *Server) handleCreateAPIToken(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	principal, ok := principalFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "unauthenticated", "sign-in required")
		return
	}
	if s.apiTokens == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "tokens_unavailable", "API token store not configured")
		return
	}
	var req createAPITokenRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_name", "token name is required")
		return
	}
	if len(name) > 80 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_name", "token name must be 80 characters or fewer")
		return
	}
	normalizedScopes, err := auth.NormalizeAPIScopes(req.Scopes)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_scopes", err.Error())
		return
	}
	var expiresAt *time.Time
	if req.ExpiresInDays != nil {
		if *req.ExpiresInDays <= 0 || *req.ExpiresInDays > 3650 {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_expiry", "expiresInDays must be between 1 and 3650")
			return
		}
		exp := time.Now().UTC().Add(time.Duration(*req.ExpiresInDays) * 24 * time.Hour)
		expiresAt = &exp
	}

	plaintext, prefix, hash, err := auth.NewAPIToken()
	if err != nil {
		s.logger.Error("generate api token", "error", err)
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "could not generate token")
		return
	}
	created, err := s.apiTokens.Create(r.Context(), scope, model.APIToken{
		UserID:      principal.User.ID,
		Name:        name,
		TokenPrefix: prefix,
		TokenHash:   hash,
		Scopes:      normalizedScopes,
		ExpiresAt:   expiresAt,
		Plaintext:   plaintext,
	})
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":     toAPITokenResponse(*created),
		"plaintext": plaintext,
	})
}

func (s *Server) handleRevokeAPIToken(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	if s.apiTokens == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "tokens_unavailable", "API token store not configured")
		return
	}
	revoked, err := s.apiTokens.Revoke(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAPITokenResponse(*revoked))
}

func (s *Server) handleDeleteAPIToken(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	if s.apiTokens == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "tokens_unavailable", "API token store not configured")
		return
	}
	if err := s.apiTokens.Delete(r.Context(), scope, r.PathValue("id")); err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

type updateAPITokenRequest struct {
	Name           *string    `json:"name"`
	Scopes         []string   `json:"scopes"`
	ExpiresAt      *time.Time `json:"expiresAt"`
	ClearExpiresAt bool       `json:"clearExpiresAt"`
}

// apiTokenAdminAllowed returns true for owner/admin browser sessions. Reveal is
// a GET so the generic session-role write gate does not cover it.
func (s *Server) apiTokenAdminAllowed(r *http.Request) bool {
	principal, ok := principalFrom(r.Context())
	if !ok {
		return false
	}
	return principal.Role == model.MemberRoleOwner || principal.Role == model.MemberRoleAdmin
}

func (s *Server) handleRevealAPIToken(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	if !s.apiTokenAdminAllowed(r) {
		writeAPIError(w, r, http.StatusForbidden, "forbidden", "only owners or admins can reveal API tokens")
		return
	}
	if s.apiTokens == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "tokens_unavailable", "API token store not configured")
		return
	}
	plaintext, err := s.apiTokens.Reveal(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, model.ErrTokenNotRecoverable) {
			writeAPIError(w, r, http.StatusConflict, "token_not_recoverable", "token was created before recoverable storage; rotate it to obtain a new token")
			return
		}
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plaintext": plaintext})
}

func (s *Server) handleUpdateAPIToken(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	if s.apiTokens == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "tokens_unavailable", "API token store not configured")
		return
	}
	var req updateAPITokenRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	var name *string
	if req.Name != nil {
		trimmed := strings.TrimSpace(*req.Name)
		if trimmed == "" || len(trimmed) > 80 {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_name", "token name must be 1 to 80 characters")
			return
		}
		name = &trimmed
	}
	var normalized []string
	if req.Scopes != nil {
		var err error
		normalized, err = auth.NormalizeAPIScopes(req.Scopes)
		if err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_scopes", err.Error())
			return
		}
	}
	if req.ClearExpiresAt && req.ExpiresAt != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_expiry", "expiresAt and clearExpiresAt cannot be combined")
		return
	}
	updated, err := s.apiTokens.Update(r.Context(), scope, r.PathValue("id"), name, normalized, req.ExpiresAt, req.ClearExpiresAt)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": toAPITokenResponse(*updated)})
}

func (s *Server) handleRotateAPIToken(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	if s.apiTokens == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "tokens_unavailable", "API token store not configured")
		return
	}
	plaintext, prefix, hash, err := auth.NewAPIToken()
	if err != nil {
		s.logger.Error("generate api token", "error", err)
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "could not generate token")
		return
	}
	rotated, err := s.apiTokens.Rotate(r.Context(), scope, r.PathValue("id"), prefix, hash, plaintext)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":     toAPITokenResponse(*rotated),
		"plaintext": plaintext,
	})
}

// isSessionOnlyPath reports endpoints reserved strictly for interactive browser
// sessions (preventing scoped external agents from creating/deleting tokens or
// manipulating login sessions).
func isSessionOnlyPath(path string) bool {
	if path == "/api/v1/auth/logout" {
		return true
	}
	return path == "/api/v1/api-tokens" || strings.HasPrefix(path, "/api/v1/api-tokens/")
}

// requiredScopeForRequest maps an authenticated API route and HTTP method to
// its required API token permission scope. Returns "" for routes open to any
// authenticated token (such as GET /api/v1/auth/status).
func requiredScopeForRequest(method, path string) string {
	isWrite := isMutating(method)

	switch {
	case path == "/api/v1/auth/status" || path == "/api/v1/mcp" || path == "/healthz" || path == "/readyz" || path == "/metrics":
		return ""
	case isPublicSharePath(path):
		return ""
	case path == "/api/v1/sources" || strings.HasPrefix(path, "/api/v1/sources/"):
		if isWrite {
			return auth.ScopeSourcesWrite
		}
		return auth.ScopeSourcesRead
	case path == "/api/v1/ingest-errors" || path == "/api/v1/saved-queries":
		return auth.ScopeSourcesRead
	case strings.HasPrefix(path, "/api/v1/nodes/") && (strings.HasSuffix(path, "/inspections") ||
		strings.HasSuffix(path, "/unlock-check") ||
		strings.HasSuffix(path, "/inspection-runs")):
		if isWrite {
			return auth.ScopeDetectionWrite
		}
		return auth.ScopeDetectionRead
	case path == "/api/v1/nodes" || strings.HasPrefix(path, "/api/v1/nodes/") ||
		path == "/api/v1/tags" ||
		path == "/api/v1/tag-rules" || strings.HasPrefix(path, "/api/v1/tag-rules/") ||
		path == "/api/v1/chains" || strings.HasPrefix(path, "/api/v1/chains/"):
		if isWrite {
			return auth.ScopeNodesWrite
		}
		return auth.ScopeNodesRead
	case path == "/api/v1/events" ||
		path == "/api/v1/inspection-jobs" || strings.HasPrefix(path, "/api/v1/inspection-jobs/") ||
		path == "/api/v1/inspection-schedules" || strings.HasPrefix(path, "/api/v1/inspection-schedules/") ||
		path == "/api/v1/probes" || strings.HasPrefix(path, "/api/v1/probes/") ||
		path == "/api/v1/detection-targets" || strings.HasPrefix(path, "/api/v1/detection-targets/"):
		if isWrite {
			return auth.ScopeDetectionWrite
		}
		return auth.ScopeDetectionRead
	case path == "/api/v1/route-rules" || strings.HasPrefix(path, "/api/v1/route-rules/") ||
		path == "/api/v1/route-rule-sets" || strings.HasPrefix(path, "/api/v1/route-rule-sets/") ||
		path == "/api/v1/hosts" || strings.HasPrefix(path, "/api/v1/hosts/") ||
		path == "/api/v1/upstream-presets" || strings.HasPrefix(path, "/api/v1/upstream-presets/"):
		if isWrite {
			return auth.ScopeRoutingWrite
		}
		return auth.ScopeRoutingRead
	case path == "/api/v1/shares" || strings.HasPrefix(path, "/api/v1/shares/") ||
		path == "/api/v1/delivery-templates" || strings.HasPrefix(path, "/api/v1/delivery-templates/") ||
		path == "/api/v1/delivery-template" || strings.HasPrefix(path, "/api/v1/delivery-template/"):
		if isWrite {
			return auth.ScopeSharesWrite
		}
		return auth.ScopeSharesRead
	case path == "/api/v1/pools" || strings.HasPrefix(path, "/api/v1/pools/"):
		if isWrite {
			return auth.ScopePoolsWrite
		}
		return auth.ScopePoolsRead
	default:
		// Fail closed on any newly added route so future endpoints require explicit permission mapping.
		return auth.ScopeAdminAll
	}
}

func writeInsufficientScopeError(w http.ResponseWriter, r *http.Request, required string) {
	writeJSON(w, http.StatusForbidden, map[string]any{
		"code":          "insufficient_scope",
		"error":         "insufficient_scope",
		"requiredScope": required,
		"message":       fmt.Sprintf("API token lacks required scope: %s", required),
		"requestId":     requestIDFrom(r.Context()),
	})
}
