package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"haomesh/internal/model"
	"haomesh/internal/notify"
	"haomesh/internal/query"
	"haomesh/internal/share"
	"haomesh/internal/tenancy"
)

const maxShareExpiryDays = 3650

type createShareRequest struct {
	Name            string            `json:"name"`
	Expression      string            `json:"expression"`
	SavedQueryID    string            `json:"savedQueryId"`
	Format          string            `json:"format"`
	ExpiresInDays   int               `json:"expiresInDays"`
	MaxNodes        int               `json:"maxNodes"`
	MaxDevices      int               `json:"maxDevices"`
	AllowPaid       bool              `json:"allowPaid"`
	TemplateID      string            `json:"templateId"`
	FormatTemplates map[string]string `json:"formatTemplates"`
	SelectionMode   string            `json:"selectionMode"`
	SelectedNodeIDs []string          `json:"selectedNodeIds"`
	ExcludeRegex    string            `json:"excludeRegex"`
	IncludeRegex    string            `json:"includeRegex"`
	Deduplicate     *bool             `json:"deduplicate"`
	OnlyHealthy     bool              `json:"onlyHealthy"`
	MaxLatencyMs    int               `json:"maxLatencyMs"`
	NameTemplate    string            `json:"nameTemplate"`
	NodeScript      string            `json:"nodeScript"`
	ChainIDs        []string          `json:"chainIds"`
}

type shareResponse struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Expression       string            `json:"expression"`
	SavedQueryID     string            `json:"savedQueryId,omitempty"`
	Format           string            `json:"format"`
	TokenPrefix      string            `json:"tokenPrefix"`
	ExpiresAt        string            `json:"expiresAt,omitempty"`
	RevokedAt        string            `json:"revokedAt,omitempty"`
	LastAccessedAt   string            `json:"lastAccessedAt,omitempty"`
	AccessCount      int64             `json:"accessCount"`
	MaxNodes         int               `json:"maxNodes"`
	MaxDevices       int               `json:"maxDevices"`
	AllowPaid        bool              `json:"allowPaid"`
	ActiveDevices24h int               `json:"activeDevices24h"`
	TemplateID       string            `json:"templateId,omitempty"`
	FormatTemplates  map[string]string `json:"formatTemplates,omitempty"`
	SelectionMode    string            `json:"selectionMode"`
	SelectedNodeIDs  []string          `json:"selectedNodeIds"`
	ExcludeRegex     string            `json:"excludeRegex,omitempty"`
	IncludeRegex     string            `json:"includeRegex,omitempty"`
	Deduplicate      bool              `json:"deduplicate"`
	OnlyHealthy      bool              `json:"onlyHealthy"`
	MaxLatencyMs     int               `json:"maxLatencyMs"`
	NameTemplate     string            `json:"nameTemplate"`
	NodeScript       string            `json:"nodeScript"`
	ChainIDs         []string          `json:"chainIds"`
	CreatedAt        string            `json:"createdAt"`
	UpdatedAt        string            `json:"updatedAt"`
}

type shareAccessResponse struct {
	ID         int64    `json:"id"`
	AccessedAt string   `json:"accessedAt"`
	RemoteHash string   `json:"remoteHash,omitempty"`
	Status     int      `json:"status"`
	NodeCount  int      `json:"nodeCount"`
	Bytes      int64    `json:"bytes"`
	ClientKind string   `json:"clientKind,omitempty"`
	DocETag    string   `json:"docEtag,omitempty"`
	Format     string   `json:"format,omitempty"`
	NodeNames  []string `json:"nodeNames,omitempty"`
}

type createShareResponse struct {
	shareResponse
	// Token is returned exactly once, at creation. It is never persisted in
	// plaintext and never appears in list/get/preview responses.
	Token string `json:"token"`
	Path  string `json:"path"`
}

type rotateShareTokenResponse struct {
	shareResponse
	// Token is returned exactly once, after rotation. The old token stops
	// resolving immediately and is never recoverable from the API.
	Token string `json:"token"`
	Path  string `json:"path"`
}

type updateShareRequest struct {
	Name            *string            `json:"name"`
	Format          *string            `json:"format"`
	ExpiresAt       json.RawMessage    `json:"expiresAt"`
	SavedQueryID    *string            `json:"savedQueryId"`
	Expression      *string            `json:"expression"`
	MaxNodes        *int               `json:"maxNodes"`
	MaxDevices      *int               `json:"maxDevices"`
	AllowPaid       *bool              `json:"allowPaid"`
	TemplateID      *string            `json:"templateId"`
	FormatTemplates *map[string]string `json:"formatTemplates"`
	SelectionMode   *string            `json:"selectionMode"`
	SelectedNodeIDs *[]string          `json:"selectedNodeIds"`
	ExcludeRegex    *string            `json:"excludeRegex"`
	IncludeRegex    *string            `json:"includeRegex"`
	Deduplicate     *bool              `json:"deduplicate"`
	OnlyHealthy     *bool              `json:"onlyHealthy"`
	MaxLatencyMs    *int               `json:"maxLatencyMs"`
	NameTemplate    *string            `json:"nameTemplate"`
	NodeScript      *string            `json:"nodeScript"`
	ChainIDs        *[]string          `json:"chainIds"`
}

func (s *Server) handleCreateShare(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req createShareRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_name", "name is required")
		return
	}
	if !model.ValidShareFormat(req.Format) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_format", "format must be auto, clash, singbox, surge, base64, links, v2ray, stash, surfboard or loon")
		return
	}
	selectionMode := strings.ToLower(strings.TrimSpace(req.SelectionMode))
	if selectionMode == "" {
		selectionMode = model.ShareSelectionDynamic
	}
	if selectionMode != model.ShareSelectionManual && selectionMode != model.ShareSelectionDynamic && selectionMode != model.ShareSelectionHybrid {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_selection_mode", "selectionMode must be manual, dynamic or hybrid")
		return
	}
	hasExpression := strings.TrimSpace(req.Expression) != ""
	hasSavedQuery := strings.TrimSpace(req.SavedQueryID) != ""
	if hasExpression && hasSavedQuery {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_query", "expression and savedQueryId cannot both be set")
		return
	}
	switch selectionMode {
	case model.ShareSelectionDynamic:
		if !hasExpression && !hasSavedQuery {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_query", "exactly one of expression or savedQueryId is required in dynamic mode")
			return
		}
	case model.ShareSelectionManual:
		if len(req.SelectedNodeIDs) == 0 && len(req.ChainIDs) == 0 {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_nodes", "manual mode requires at least one selectedNodeId or chainId")
			return
		}
	case model.ShareSelectionHybrid:
		if len(req.SelectedNodeIDs) == 0 && !hasExpression && !hasSavedQuery && len(req.ChainIDs) == 0 {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_query", "hybrid mode requires selected nodes, a dynamic expression/saved query, or chains")
			return
		}
	}
	if req.TemplateID != "" {
		if _, err := uuid.Parse(req.TemplateID); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_template_id", "templateId must be a UUID")
			return
		}
	}
	if req.ExpiresInDays < 0 || req.ExpiresInDays > maxShareExpiryDays {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_expiry", "expiresInDays must be between 0 and 3650")
		return
	}
	if req.MaxNodes < 0 || req.MaxNodes > model.MaxShareNodes {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_max_nodes", "maxNodes must be 0 (default) or between 1 and 20000")
		return
	}
	if req.MaxDevices < 0 || req.MaxDevices > model.MaxShareDevices {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_max_devices", "maxDevices must be 0 (unlimited) or between 1 and 10000")
		return
	}
	if req.MaxLatencyMs < 0 || req.MaxLatencyMs > model.MaxShareLatencyMs {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_max_latency", "maxLatencyMs must be 0 (no cap) or between 1 and 600000")
		return
	}
	maxNodes := req.MaxNodes
	if maxNodes == 0 {
		maxNodes = model.DefaultShareMaxNodes
	}

	expression := strings.TrimSpace(req.Expression)
	savedQueryID := ""
	if hasSavedQuery {
		q, err := s.workspace.GetQuery(r.Context(), scope, req.SavedQueryID)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				writeAPIError(w, r, http.StatusNotFound, "not_found", "saved query not found")
				return
			}
			writeAPIError(w, r, http.StatusBadRequest, "invalid_saved_query", err.Error())
			return
		}
		expression = q.Expression
		savedQueryID = q.ID
	}
	if expression != "" {
		if _, _, err := query.Build(expression, 2); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_query", err.Error())
			return
		}
	}

	var expiresAt *time.Time
	if req.ExpiresInDays > 0 {
		t := time.Now().UTC().Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour)
		expiresAt = &t
	}

	token, tokenHash, tokenPrefix, err := share.NewToken()
	if err != nil {
		s.logger.Error("generate share token", "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		return
	}
	created, err := s.shares.Create(r.Context(), scope, model.CreateShareInput{
		Name:            req.Name,
		Expression:      expression,
		SavedQueryID:    savedQueryID,
		Format:          req.Format,
		TokenHash:       tokenHash,
		TokenPrefix:     tokenPrefix,
		ExpiresAt:       expiresAt,
		MaxNodes:        maxNodes,
		MaxDevices:      req.MaxDevices,
		AllowPaid:       req.AllowPaid,
		TemplateID:      strings.TrimSpace(req.TemplateID),
		FormatTemplates: req.FormatTemplates,
		SelectionMode:   selectionMode,
		SelectedNodeIDs: req.SelectedNodeIDs,
		ExcludeRegex:    req.ExcludeRegex,
		IncludeRegex:    req.IncludeRegex,
		Deduplicate:     req.Deduplicate,
		OnlyHealthy:     req.OnlyHealthy,
		MaxLatencyMs:    req.MaxLatencyMs,
		NameTemplate:    req.NameTemplate,
		NodeScript:      req.NodeScript,
		ChainIDs:        req.ChainIDs,
	})
	if err != nil {
		if errors.Is(err, model.ErrInvalidShare) {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_input", err.Error())
			return
		}
		s.logger.Error("create share", "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		return
	}
	s.auditSharePaidOverride(r, created, "api_create")
	resp := createShareResponse{
		shareResponse: toShareResponse(*created),
		Token:         token,
		Path:          "/api/v1/share/" + token,
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleUpdateShare(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_id", "share id must be a UUID")
		return
	}
	var req updateShareRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	expiresAt, clearExpiry, err := parseShareExpiry(req.ExpiresAt)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_expiry", err.Error())
		return
	}
	updated, err := s.shares.Update(r.Context(), scope, id, model.UpdateShareInput{
		Name:            req.Name,
		Format:          req.Format,
		ExpiresAt:       expiresAt,
		ClearExpiresAt:  clearExpiry,
		SavedQueryID:    req.SavedQueryID,
		Expression:      req.Expression,
		MaxNodes:        req.MaxNodes,
		MaxDevices:      req.MaxDevices,
		AllowPaid:       req.AllowPaid,
		TemplateID:      req.TemplateID,
		FormatTemplates: req.FormatTemplates,
		SelectionMode:   req.SelectionMode,
		SelectedNodeIDs: req.SelectedNodeIDs,
		ExcludeRegex:    req.ExcludeRegex,
		IncludeRegex:    req.IncludeRegex,
		Deduplicate:     req.Deduplicate,
		OnlyHealthy:     req.OnlyHealthy,
		MaxLatencyMs:    req.MaxLatencyMs,
		NameTemplate:    req.NameTemplate,
		NodeScript:      req.NodeScript,
		ChainIDs:        req.ChainIDs,
	})
	if err != nil {
		s.writeShareMutationError(w, r, "update share", err, false)
		return
	}
	s.auditSharePaidOverride(r, updated, "api_update")
	writeJSON(w, http.StatusOK, toShareResponse(*updated))
}

func (s *Server) handleRotateShareToken(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_id", "share id must be a UUID")
		return
	}
	rotated, token, err := s.shares.RotateToken(r.Context(), scope, id)
	if err != nil {
		s.writeShareMutationError(w, r, "rotate share token", err, true)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, rotateShareTokenResponse{
		shareResponse: toShareResponse(*rotated),
		Token:         token,
		Path:          "/api/v1/share/" + token,
	})
}

func parseShareExpiry(raw json.RawMessage) (*time.Time, bool, error) {
	if len(raw) == 0 {
		return nil, false, nil
	}
	if strings.TrimSpace(string(raw)) == "null" {
		return nil, true, nil
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, false, fmt.Errorf("expiresAt must be an RFC3339 string or null")
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil, false, fmt.Errorf("expiresAt must be an RFC3339 timestamp: %w", err)
	}
	return &parsed, false, nil
}

func (s *Server) writeShareMutationError(w http.ResponseWriter, r *http.Request, action string, err error, rotating bool) {
	switch {
	case errors.Is(err, model.ErrNotFound):
		writeAPIError(w, r, http.StatusNotFound, "not_found", "share not found")
	case errors.Is(err, model.ErrInvalidShare):
		writeAPIError(w, r, http.StatusBadRequest, "invalid_share", err.Error())
	case errors.Is(err, model.ErrShareRevoked):
		if rotating {
			writeAPIError(w, r, http.StatusConflict, "share_inactive", "share is revoked or expired")
			return
		}
		writeAPIError(w, r, http.StatusConflict, "share_revoked", "revoked share cannot be edited")
	case errors.Is(err, model.ErrShareExpired):
		writeAPIError(w, r, http.StatusConflict, "share_inactive", "share is revoked or expired")
	default:
		s.logger.Error(action, "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}

func (s *Server) handleListShares(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	shares, err := s.shares.List(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	ids := make([]string, 0, len(shares))
	for _, sh := range shares {
		ids = append(ids, sh.ID)
	}
	counts, err := s.shares.CountDistinctDevicesByShare(r.Context(), scope, ids, model.DeviceLimitWindow)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	out := make([]shareResponse, 0, len(shares))
	for _, sh := range shares {
		resp := toShareResponse(sh)
		resp.ActiveDevices24h = counts[sh.ID]
		out = append(out, resp)
	}
	writeJSON(w, http.StatusOK, map[string]any{"shares": out})
}

func (s *Server) handleListShareAccesses(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	sh, err := s.shares.Get(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "share not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_share", err.Error())
		return
	}
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		parsed, err := strconv.Atoi(v)
		if err != nil || parsed < 1 || parsed > 500 {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_limit", "limit must be between 1 and 500")
			return
		}
		limit = parsed
	}
	accesses, err := s.shares.ListAccesses(r.Context(), scope, sh.ID, limit)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	out := make([]shareAccessResponse, 0, len(accesses))
	for _, access := range accesses {
		out = append(out, shareAccessResponse{
			ID:         access.ID,
			AccessedAt: access.AccessedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
			RemoteHash: access.RemoteHash,
			Status:     access.Status,
			NodeCount:  access.NodeCount,
			Bytes:      access.Bytes,
			ClientKind: access.ClientKind,
			DocETag:    access.DocETag,
			Format:     access.Format,
			NodeNames:  access.NodeNames,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"accesses": out})
}

func (s *Server) handleDeleteShare(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	if err := s.shares.Delete(r.Context(), scope, r.PathValue("id")); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "share not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_share", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRevokeShare(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	if err := s.shares.Revoke(r.Context(), scope, r.PathValue("id")); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "share not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_share", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handlePreviewShare renders an authenticated preview. It does not count as a
// subscriber access and never returns the token.
func (s *Server) handlePreviewShare(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	sh, err := s.shares.Get(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "share not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_share", err.Error())
		return
	}
	formatOverride := strings.TrimSpace(r.URL.Query().Get("format"))
	if formatOverride != "" && !model.ValidConcreteShareFormat(strings.ToLower(formatOverride)) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_format", "format must be clash, singbox, surge, base64, links, v2ray, stash, surfboard or loon")
		return
	}
	doc, err := s.shares.RenderWithOptions(r.Context(), sh, share.RenderOptions{
		FormatOverride: formatOverride,
		UserAgent:      r.Header.Get("User-Agent"),
	})
	if err != nil {
		s.writeShareRenderError(w, r, sh, err)
		return
	}
	s.auditSharePaidOverride(r, sh, "admin_preview")
	w.Header().Set("Content-Type", doc.ContentType)
	w.Header().Set("ETag", doc.ETag)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Node-Count", strconv.Itoa(doc.NodeCount))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(doc.Content)
}

// handlePublicShare serves a tokenized subscription. It is deliberately outside
// tenant middleware: the token is the capability and the share's stored
// TenantID scopes every node query.
func (s *Server) handlePublicShare(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if !share.ValidToken(token) {
		writeAPIError(w, r, http.StatusNotFound, "not_found", "share not found")
		return
	}
	sh, err := s.shares.ResolveToken(r.Context(), share.HashToken(token))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "share not found")
			return
		}
		s.logger.Error("resolve share token", "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		return
	}

	// Device limits are checked before rendering and before recording any
	// access: a rejected request must neither leak content nor create a device.
	deviceHash := s.shareDeviceHash(r)
	if allowed, err := s.appSvc.ShareDeviceAllowed(r.Context(), tenancy.Scope{TenantID: sh.TenantID}, sh.ID, deviceHash); err != nil {
		s.logger.Error("check share device allowlist", "share_id", sh.ID, "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		return
	} else if !allowed {
		if s.notifier != nil {
			s.notifier.Publish(r.Context(), notify.EventShareDeviceBlocked, sh.ID, "subscription fetch rejected by device allowlist")
		}
		writeAPIError(w, r, http.StatusForbidden, "device_not_allowed", "this device is not on the share allowlist")
		return
	}
	if sh.MaxDevices > 0 {
		count, err := s.shares.CountDistinctDevices(r.Context(), tenancy.Scope{TenantID: sh.TenantID}, sh.ID, model.DeviceLimitWindow, deviceHash)
		if err != nil {
			s.logger.Error("count share devices", "share_id", sh.ID, "error", err, "request_id", requestIDFrom(r.Context()))
			writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
			return
		}
		if model.ShareDeviceAtLimit(count, sh.MaxDevices) {
			writeAPIError(w, r, http.StatusTooManyRequests, "device_limit",
				fmt.Sprintf("share device limit exceeded (%d devices)", sh.MaxDevices))
			return
		}
	}

	formatOverride := strings.TrimSpace(r.URL.Query().Get("format"))
	if formatOverride != "" && !model.ValidConcreteShareFormat(strings.ToLower(formatOverride)) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_format", "format must be clash, singbox, surge, base64, links, v2ray, stash, surfboard or loon")
		return
	}
	doc, err := s.shares.RenderWithOptions(r.Context(), sh, share.RenderOptions{
		FormatOverride: formatOverride,
		UserAgent:      r.Header.Get("User-Agent"),
	})
	if err != nil {
		s.writeShareRenderError(w, r, sh, err)
		return
	}
	s.auditSharePaidOverride(r, sh, "public_token")

	clientKind := detectShareClientKind(r.Header.Get("User-Agent"))
	w.Header().Set("ETag", doc.ETag)
	w.Header().Set("X-HaoMesh-Client", clientKind)
	w.Header().Set("Content-Type", doc.ContentType)
	w.Header().Set("Cache-Control", "private, max-age=0, must-revalidate")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if etagMatches(r.Header.Get("If-None-Match"), doc.ETag) {
		w.WriteHeader(http.StatusNotModified)
		s.recordShareAccess(r, sh, http.StatusNotModified, doc.NodeCount, 0, deviceHash, clientKind, doc.ETag, doc.Format, doc.NodeNames)
		return
	}

	w.Header().Set("X-Node-Count", strconv.Itoa(doc.NodeCount))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(doc.Content)
	s.recordShareAccess(r, sh, http.StatusOK, doc.NodeCount, int64(len(doc.Content)), deviceHash, clientKind, doc.ETag, doc.Format, doc.NodeNames)
}

func (s *Server) writeShareRenderError(w http.ResponseWriter, r *http.Request, sh *model.Share, err error) {
	if errors.Is(err, share.ErrDocumentTooLarge) {
		writeAPIError(w, r, http.StatusRequestEntityTooLarge, "share_too_large", "rendered share exceeds the size limit")
		return
	}
	s.logger.Error("render share", "share_id", sh.ID, "error", err, "request_id", requestIDFrom(r.Context()))
	writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
}

// shareDeviceHash derives a stable, salted device fingerprint from the request
// transport metadata. Neither the raw IP nor the User-Agent is ever persisted;
// only this HMAC-SHA256 digest reaches share_access_logs.remote_hash. Non-
// production test environments may set X-Device-Fingerprint to simulate
// distinct devices; production always derives from the connection address.
func (s *Server) shareDeviceHash(r *http.Request) string {
	identity := ""
	if s.cfg.AppEnv != "production" {
		identity = r.Header.Get("X-Device-Fingerprint")
	}
	if identity == "" {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		identity = host + "|" + r.Header.Get("User-Agent")
	}
	mac := hmac.New(sha256.New, []byte(s.cfg.NodeSecretKey))
	_, _ = mac.Write([]byte(identity))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) recordShareAccess(r *http.Request, sh *model.Share, status, nodeCount int, bytes int64, deviceHash, clientKind, docETag, format string, nodeNames []string) {
	err := s.shares.RecordAccess(r.Context(),
		tenancy.Scope{TenantID: sh.TenantID}, sh.ID,
		model.ShareAccess{
			Status:     status,
			NodeCount:  nodeCount,
			Bytes:      bytes,
			RemoteHash: deviceHash,
			ClientKind: clientKind,
			DocETag:    docETag,
			Format:     format,
			NodeNames:  nodeNames,
		})
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		// Never log the token or credentials; the share id is enough to trace.
		s.logger.Warn("record share access", "share_id", sh.ID, "error", err, "request_id", requestIDFrom(r.Context()))
	}
}

func toShareResponse(sh model.Share) shareResponse {
	mode := sh.SelectionMode
	if mode == "" {
		mode = model.ShareSelectionDynamic
	}
	selectedIDs := sh.SelectedNodeIDs
	if selectedIDs == nil {
		selectedIDs = []string{}
	}
	chainIDs := sh.ChainIDs
	if chainIDs == nil {
		chainIDs = []string{}
	}
	out := shareResponse{
		ID:              sh.ID,
		Name:            sh.Name,
		Expression:      sh.Expression,
		SavedQueryID:    sh.SavedQueryID,
		Format:          sh.Format,
		TokenPrefix:     sh.TokenPrefix,
		AccessCount:     sh.AccessCount,
		MaxNodes:        sh.MaxNodes,
		MaxDevices:      sh.MaxDevices,
		AllowPaid:       sh.AllowPaid,
		TemplateID:      sh.TemplateID,
		FormatTemplates: sh.FormatTemplates,
		SelectionMode:   mode,
		SelectedNodeIDs: selectedIDs,
		ExcludeRegex:    sh.ExcludeRegex,
		IncludeRegex:    sh.IncludeRegex,
		Deduplicate:     sh.Deduplicate,
		OnlyHealthy:     sh.OnlyHealthy,
		MaxLatencyMs:    sh.MaxLatencyMs,
		NameTemplate:    sh.NameTemplate,
		NodeScript:      sh.NodeScript,
		ChainIDs:        chainIDs,
		CreatedAt:       sh.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:       sh.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if sh.ExpiresAt != nil {
		out.ExpiresAt = sh.ExpiresAt.UTC().Format(time.RFC3339)
	}
	if sh.RevokedAt != nil {
		out.RevokedAt = sh.RevokedAt.UTC().Format(time.RFC3339)
	}
	if sh.LastAccessedAt != nil {
		out.LastAccessedAt = sh.LastAccessedAt.UTC().Format(time.RFC3339)
	}
	return out
}

// auditSharePaidOverride records every use of the fail-closed override so a
// share that exports paid or unclassified nodes leaves an audit trail. The
// token, expression and rendered body are never logged.
func (s *Server) auditSharePaidOverride(r *http.Request, sh *model.Share, actor string) {
	if sh == nil || !sh.AllowPaid {
		return
	}
	s.logger.Info("share allow_paid override",
		"tenant_id", sh.TenantID,
		"share_id", sh.ID,
		"actor", actor,
		"device_hash", s.shareDeviceHash(r),
		"request_id", requestIDFrom(r.Context()))
}

// etagMatches implements the If-None-Match comparison for our strong, quoted
// validators. Weak validators are accepted because the body is byte-stable for
// the same node set.
func etagMatches(header, etag string) bool {
	if header == "" || etag == "" {
		return false
	}
	for _, part := range strings.Split(header, ",") {
		candidate := strings.TrimSpace(part)
		if candidate == "*" {
			return true
		}
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == etag {
			return true
		}
	}
	return false
}

func detectShareClientKind(ua string) string {
	lower := strings.ToLower(strings.TrimSpace(ua))
	switch {
	case lower == "":
		return "Unknown"
	case strings.Contains(lower, "clash-verge"):
		return "Clash Verge"
	case strings.Contains(lower, "mihomo-party"), strings.Contains(lower, "clash-party"):
		return "Mihomo Party"
	case strings.Contains(lower, "nyanpasu"):
		return "Clash Nyanpasu"
	case strings.Contains(lower, "stash"):
		return "Stash"
	case strings.Contains(lower, "mihomo"), strings.Contains(lower, "clash.meta"):
		return "Mihomo / Clash.Meta"
	case strings.Contains(lower, "clash"):
		return "Clash"
	case strings.Contains(lower, "shadowrocket"):
		return "Shadowrocket"
	case strings.Contains(lower, "surge"):
		return "Surge"
	case strings.Contains(lower, "sing-box"), strings.Contains(lower, "sfa/"), strings.Contains(lower, "sfi/"), strings.Contains(lower, "sfm/"):
		return "sing-box"
	case strings.Contains(lower, "quantumult"):
		return "Quantumult X"
	case strings.Contains(lower, "loon"):
		return "Loon"
	case strings.Contains(lower, "v2ray"):
		return "v2rayN / V2Ray"
	case strings.Contains(lower, "curl"):
		return "curl"
	case strings.Contains(lower, "mozilla"), strings.Contains(lower, "chrome"), strings.Contains(lower, "safari"):
		return "Browser"
	default:
		return "Client / API"
	}
}

type shareDiffResponse struct {
	HasSnapshot        bool     `json:"hasSnapshot"`
	UpToDate           bool     `json:"upToDate"`
	CurrentETag        string   `json:"currentEtag"`
	CurrentNodeCount   int      `json:"currentNodeCount"`
	SnapshotID         int64    `json:"snapshotId,omitempty"`
	SnapshotETag       string   `json:"snapshotEtag,omitempty"`
	SnapshotNodeCount  int      `json:"snapshotNodeCount,omitempty"`
	SnapshotClientKind string   `json:"snapshotClientKind,omitempty"`
	SnapshotFormat     string   `json:"snapshotFormat,omitempty"`
	SnapshotAt         string   `json:"snapshotAt,omitempty"`
	AddedNodes         []string `json:"addedNodes"`
	RemovedNodes       []string `json:"removedNodes"`
	UnchangedCount     int      `json:"unchangedCount"`
}

func (s *Server) handleShareDiff(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	sh, err := s.shares.Get(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "share not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_share", err.Error())
		return
	}
	doc, err := s.shares.RenderWithOptions(r.Context(), sh, share.RenderOptions{})
	if err != nil {
		s.writeShareRenderError(w, r, sh, err)
		return
	}
	accesses, err := s.shares.ListAccesses(r.Context(), scope, sh.ID, 50)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}

	var targetID int64
	if raw := strings.TrimSpace(r.URL.Query().Get("accessLogId")); raw != "" {
		if parsed, parseErr := strconv.ParseInt(raw, 10, 64); parseErr == nil && parsed > 0 {
			targetID = parsed
		}
	}
	var snap *model.ShareAccess
	for i := range accesses {
		if targetID > 0 {
			if accesses[i].ID == targetID {
				snap = &accesses[i]
				break
			}
		} else if accesses[i].DocETag != "" || len(accesses[i].NodeNames) > 0 {
			snap = &accesses[i]
			break
		}
	}
	if snap == nil && len(accesses) > 0 && targetID == 0 {
		snap = &accesses[0]
	}

	resp := shareDiffResponse{
		CurrentETag:      doc.ETag,
		CurrentNodeCount: doc.NodeCount,
		AddedNodes:       []string{},
		RemovedNodes:     []string{},
	}
	if snap == nil {
		writeJSON(w, http.StatusOK, resp)
		return
	}

	resp.HasSnapshot = true
	resp.SnapshotID = snap.ID
	resp.SnapshotETag = snap.DocETag
	resp.SnapshotNodeCount = snap.NodeCount
	resp.SnapshotClientKind = snap.ClientKind
	resp.SnapshotFormat = snap.Format
	resp.SnapshotAt = snap.AccessedAt.UTC().Format(time.RFC3339)

	prevSet := make(map[string]bool, len(snap.NodeNames))
	for _, n := range snap.NodeNames {
		prevSet[n] = true
	}
	currSet := make(map[string]bool, len(doc.NodeNames))
	for _, n := range doc.NodeNames {
		currSet[n] = true
		if !prevSet[n] {
			resp.AddedNodes = append(resp.AddedNodes, n)
		} else {
			resp.UnchangedCount++
		}
	}
	for _, n := range snap.NodeNames {
		if !currSet[n] {
			resp.RemovedNodes = append(resp.RemovedNodes, n)
		}
	}
	if snap.DocETag != "" {
		resp.UpToDate = snap.DocETag == doc.ETag && len(resp.AddedNodes) == 0 && len(resp.RemovedNodes) == 0
	} else {
		resp.UpToDate = len(resp.AddedNodes) == 0 && len(resp.RemovedNodes) == 0 && snap.NodeCount == doc.NodeCount
	}
	writeJSON(w, http.StatusOK, resp)
}
