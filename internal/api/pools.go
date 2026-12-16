package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"haomesh/internal/model"
	"haomesh/internal/pool"
	"haomesh/internal/query"
)

type createPoolRequest struct {
	Name           string `json:"name"`
	Expression     string `json:"expression"`
	SavedQueryID   string `json:"savedQueryId"`
	Strategy       string `json:"strategy"`
	LBStrategy     string `json:"lbStrategy"`
	RouteRuleSetID string `json:"routeRuleSetId"`
	MinTrustClass  string `json:"minTrustClass"`
	MaxNodes       int    `json:"maxNodes"`
	ListenAddr     string `json:"listenAddr"`
	ListenPort     int    `json:"listenPort"`
	Enabled        *bool  `json:"enabled"`
	// DailyQuotaBytes and RateLimitBPS are non-negative; 0 means unlimited.
	DailyQuotaBytes int64  `json:"dailyQuotaBytes"`
	RateLimitBPS    int64  `json:"rateLimitBps"`
	Username        string `json:"username"`
	Password        string `json:"password"`
}

type updatePoolRequest struct {
	Name           *string `json:"name"`
	Expression     *string `json:"expression"`
	SavedQueryID   *string `json:"savedQueryId"`
	Strategy       *string `json:"strategy"`
	LBStrategy     *string `json:"lbStrategy"`
	RouteRuleSetID *string `json:"routeRuleSetId"`
	MinTrustClass  *string `json:"minTrustClass"`
	MaxNodes       *int    `json:"maxNodes"`
	ListenAddr     *string `json:"listenAddr"`
	ListenPort     *int    `json:"listenPort"`
	Enabled        *bool   `json:"enabled"`
	Username       *string `json:"username"`
	Password       *string `json:"password"`
}

type poolResponse struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Expression     string `json:"expression"`
	SavedQueryID   string `json:"savedQueryId,omitempty"`
	Strategy       string `json:"strategy"`
	LBStrategy     string `json:"lbStrategy,omitempty"`
	RouteRuleSetID string `json:"routeRuleSetId,omitempty"`
	MinTrustClass  string `json:"minTrustClass"`
	MaxNodes       int    `json:"maxNodes"`
	ListenAddr     string `json:"listenAddr"`
	ListenPort     int    `json:"listenPort"`
	Enabled        bool   `json:"enabled"`
	CreatedAt      string `json:"createdAt"`
	UpdatedAt      string `json:"updatedAt"`
	// DailyQuotaBytes and RateLimitBPS are 0 when unlimited.
	DailyQuotaBytes   int64  `json:"dailyQuotaBytes"`
	RateLimitBPS      int64  `json:"rateLimitBps"`
	Username          string `json:"username,omitempty"`
	HasCustomPassword bool   `json:"hasCustomPassword"`
}

type poolPreviewResponse struct {
	Content    string `json:"content"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	NodeCount  int    `json:"nodeCount"`
	Strategy   string `json:"strategy"`
	ListenAddr string `json:"listenAddr"`
	ListenPort int    `json:"listenPort"`
}

func (s *Server) handleListPools(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	pools, err := s.pools.List(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	out := make([]poolResponse, 0, len(pools))
	for _, p := range pools {
		out = append(out, toPoolResponse(p))
	}
	writeJSON(w, http.StatusOK, map[string]any{"pools": out})
}

func (s *Server) handleCreatePool(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req createPoolRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	name := strings.TrimSpace(req.Name)
	if err := model.ValidatePoolName(name); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_name", err.Error())
		return
	}
	if !model.ValidPoolStrategy(req.Strategy) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_strategy", "strategy must be select, url-test, fallback or load-balance")
		return
	}
	lbStrategy := strings.TrimSpace(req.LBStrategy)
	if !model.ValidPoolLBStrategy(lbStrategy) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_lb_strategy", "lbStrategy must be consistent-hashing, round-robin or sticky-sessions")
		return
	}
	routeRuleSetID := strings.TrimSpace(req.RouteRuleSetID)
	if routeRuleSetID != "" {
		if _, err := s.routing.GetRuleSet(r.Context(), scope, routeRuleSetID); err != nil {
			if errors.Is(err, model.ErrNotFound) {
				writeAPIError(w, r, http.StatusNotFound, "route_rule_set_not_found", "route rule set not found")
				return
			}
			writeAPIError(w, r, http.StatusBadRequest, "invalid_route_rule_set", err.Error())
			return
		}
	}
	trust := strings.TrimSpace(req.MinTrustClass)
	if trust == "" {
		trust = model.DefaultPoolMinTrust
	}
	if !model.ValidPoolTrustClass(trust) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_trust", "minTrustClass must be T0..T4")
		return
	}
	maxNodes := req.MaxNodes
	if maxNodes == 0 {
		maxNodes = model.DefaultPoolMaxNodes
	}
	if maxNodes < 1 || maxNodes > model.MaxPoolNodes {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_max_nodes", "maxNodes must be between 1 and 20000")
		return
	}
	addr := strings.TrimSpace(req.ListenAddr)
	if addr == "" {
		addr = model.DefaultPoolListenAddr
	}
	if err := model.ValidatePoolListenAddr(addr); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_listen_addr", err.Error())
		return
	}
	if req.ListenPort < 1 || req.ListenPort > 65535 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_listen_port", "listenPort must be between 1 and 65535")
		return
	}
	if req.DailyQuotaBytes < 0 || req.DailyQuotaBytes > model.MaxPoolDailyQuotaBytes {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_daily_quota",
			"dailyQuotaBytes must be between 0 (unlimited) and 1125899906842624")
		return
	}
	if req.RateLimitBPS < 0 || req.RateLimitBPS > model.MaxPoolRateLimitBPS {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_rate_limit",
			"rateLimitBps must be between 0 (unlimited) and 10000000000")
		return
	}

	hasExpression := strings.TrimSpace(req.Expression) != ""
	hasSavedQuery := strings.TrimSpace(req.SavedQueryID) != ""
	if hasExpression && hasSavedQuery {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_query", "provide at most one of expression or savedQueryId; omit both to match all eligible nodes")
		return
	}
	expression := strings.TrimSpace(req.Expression)
	savedQueryID := ""
	if hasSavedQuery {
		q, err := s.workspace.GetQuery(r.Context(), scope, strings.TrimSpace(req.SavedQueryID))
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				writeAPIError(w, r, http.StatusNotFound, "not_found", "saved query not found")
				return
			}
			writeAPIError(w, r, http.StatusBadRequest, "invalid_saved_query", err.Error())
			return
		}
		// Snapshot the expression so later edits to the saved query do not
		// silently change an existing pool.
		expression = q.Expression
		savedQueryID = q.ID
	}
	if expression != "" {
		if _, _, err := query.Build(expression, 2); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_query", err.Error())
			return
		}
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	created, err := s.pools.Create(r.Context(), scope, model.CreatePoolInput{
		Name:            name,
		Expression:      expression,
		SavedQueryID:    savedQueryID,
		Strategy:        req.Strategy,
		LBStrategy:      lbStrategy,
		RouteRuleSetID:  routeRuleSetID,
		MinTrustClass:   trust,
		MaxNodes:        maxNodes,
		ListenAddr:      addr,
		ListenPort:      req.ListenPort,
		Enabled:         enabled,
		DailyQuotaBytes: req.DailyQuotaBytes,
		RateLimitBPS:    req.RateLimitBPS,
		Username:        req.Username,
		Password:        req.Password,
	})
	if err != nil {
		if errors.Is(err, model.ErrPoolPortInUse) {
			writeAPIError(w, r, http.StatusConflict, "port_in_use", "another pool in this tenant already uses that listen port")
			return
		}
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "saved query not found")
			return
		}
		s.logger.Error("create pool", "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		return
	}
	writeJSON(w, http.StatusCreated, toPoolResponse(*created))
}

type updatePoolLimitsRequest struct {
	DailyQuotaBytes int64 `json:"dailyQuotaBytes"`
	RateLimitBPS    int64 `json:"rateLimitBps"`
}

func (s *Server) handleUpdatePool(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req updatePoolRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Name == nil && req.Expression == nil && req.SavedQueryID == nil &&
		req.Strategy == nil && req.LBStrategy == nil && req.RouteRuleSetID == nil &&
		req.MinTrustClass == nil && req.MaxNodes == nil &&
		req.ListenAddr == nil && req.ListenPort == nil && req.Enabled == nil &&
		req.Username == nil && req.Password == nil {
		writeAPIError(w, r, http.StatusBadRequest, "empty_update", "at least one editable field is required")
		return
	}
	if req.LBStrategy != nil && !model.ValidPoolLBStrategy(strings.TrimSpace(*req.LBStrategy)) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_lb_strategy", "lbStrategy must be consistent-hashing, round-robin or sticky-sessions")
		return
	}
	pool, err := s.pools.UpdateSettings(r.Context(), scope, r.PathValue("id"), model.UpdatePoolSettingsInput{
		Name:           req.Name,
		Expression:     req.Expression,
		SavedQueryID:   req.SavedQueryID,
		Strategy:       req.Strategy,
		LBStrategy:     req.LBStrategy,
		RouteRuleSetID: req.RouteRuleSetID,
		MinTrustClass:  req.MinTrustClass,
		MaxNodes:       req.MaxNodes,
		ListenAddr:     req.ListenAddr,
		ListenPort:     req.ListenPort,
		Enabled:        req.Enabled,
		Username:       req.Username,
		Password:       req.Password,
	})
	if err != nil {
		switch {
		case errors.Is(err, model.ErrSavedQueryNotFound):
			writeAPIError(w, r, http.StatusNotFound, "not_found", "saved query not found")
		case errors.Is(err, model.ErrNotFound):
			writeAPIError(w, r, http.StatusNotFound, "not_found", "pool not found")
		case errors.Is(err, model.ErrPoolPortInUse):
			writeAPIError(w, r, http.StatusConflict, "port_in_use", "another pool in this tenant already uses that listen port")
		case errors.Is(err, model.ErrInvalidPoolQuery):
			writeAPIError(w, r, http.StatusBadRequest, "invalid_query", err.Error())
		case errors.Is(err, model.ErrInvalidPoolListenAddr):
			writeAPIError(w, r, http.StatusBadRequest, "invalid_listen_addr", err.Error())
		case errors.Is(err, model.ErrInvalidPoolListenPort):
			writeAPIError(w, r, http.StatusBadRequest, "invalid_listen_port", err.Error())
		default:
			writeAPIError(w, r, http.StatusBadRequest, "invalid_pool", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, toPoolResponse(*pool))
}

func (s *Server) handleUpdatePoolLimits(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req updatePoolLimitsRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.DailyQuotaBytes < 0 || req.DailyQuotaBytes > model.MaxPoolDailyQuotaBytes {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_daily_quota",
			"dailyQuotaBytes must be between 0 (unlimited) and 1125899906842624")
		return
	}
	if req.RateLimitBPS < 0 || req.RateLimitBPS > model.MaxPoolRateLimitBPS {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_rate_limit",
			"rateLimitBps must be between 0 (unlimited) and 10000000000")
		return
	}
	updated, err := s.pools.UpdateLimits(r.Context(), scope, r.PathValue("id"), req.DailyQuotaBytes, req.RateLimitBPS)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "pool not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_pool", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toPoolResponse(*updated))
}

func (s *Server) handleDeletePool(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	if err := s.pools.Delete(r.Context(), scope, r.PathValue("id")); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "pool not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_pool", err.Error())
		return
	}
	if err := s.gatewayAdmin.DeleteResourceState(r.Context(), scope,
		model.RuntimeResourcePool, r.PathValue("id")); err != nil {
		s.logger.Error("delete pool runtime state", "pool_id", r.PathValue("id"), "error", err,
			"request_id", requestIDFrom(r.Context()))
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handlePreviewPool renders the pool's current membership as an authenticated
// Mihomo gateway config. It is admin-only (tenant middleware) and returns the
// derived credentials because the admin must configure clients with them.
func (s *Server) handlePreviewPool(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	p, err := s.pools.Get(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "pool not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_pool", err.Error())
		return
	}
	preview, err := s.renderPoolRuntime(r.Context(), scope, p)
	if err != nil {
		if errors.Is(err, pool.ErrEmptyPool) {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "pool_empty", "pool has no eligible nodes; import or enable nodes first")
			return
		}
		if errors.Is(err, pool.ErrRouteTargetEmpty) {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "route_target_empty", err.Error())
			return
		}
		s.logger.Error("render pool preview", "pool_id", p.ID, "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		return
	}
	// The preview is the explicit, audited credential reveal path. The pool
	// list/detail responses only expose hasCustomPassword.
	s.logger.Info("pool gateway credentials revealed",
		"pool_id", p.ID,
		"tenant_id", scope.TenantID,
		"request_id", requestIDFrom(r.Context()))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusOK, poolPreviewResponse{
		Content:    string(preview.Content),
		Username:   preview.Username,
		Password:   preview.Password,
		NodeCount:  preview.NodeCount,
		Strategy:   preview.Strategy,
		ListenAddr: preview.ListenAddr,
		ListenPort: preview.ListenPort,
	})
}

type poolCredentialsResponse struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// handleGetPoolCredentials is the lightweight, audited reveal path used by the
// pool row copy buttons. Unlike the preview it does not render the full engine
// config, so it also works for pools that currently match no nodes.
func (s *Server) handleGetPoolCredentials(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	p, err := s.pools.Get(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "pool not found")
			return
		}
		s.writeStoreError(w, r, err)
		return
	}
	username, password, err := s.poolService().EffectiveCredentials(p)
	if err != nil {
		s.logger.Error("resolve pool credentials", "pool_id", p.ID, "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		return
	}
	s.logger.Info("pool gateway credentials revealed",
		"pool_id", p.ID,
		"tenant_id", scope.TenantID,
		"request_id", requestIDFrom(r.Context()))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusOK, poolCredentialsResponse{Username: username, Password: password})
}

func (s *Server) poolService() *pool.Service {
	return s.pools
}

func toPoolResponse(p model.Pool) poolResponse {
	return poolResponse{
		ID:                p.ID,
		Name:              p.Name,
		Expression:        p.Expression,
		SavedQueryID:      p.SavedQueryID,
		Strategy:          p.Strategy,
		LBStrategy:        p.LBStrategy,
		RouteRuleSetID:    p.RouteRuleSetID,
		MinTrustClass:     p.MinTrustClass,
		MaxNodes:          p.MaxNodes,
		ListenAddr:        p.ListenAddr,
		ListenPort:        p.ListenPort,
		Enabled:           p.Enabled,
		CreatedAt:         p.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:         p.UpdatedAt.UTC().Format(time.RFC3339),
		DailyQuotaBytes:   p.DailyQuotaBytes,
		RateLimitBPS:      p.RateLimitBPS,
		Username:          p.Username,
		HasCustomPassword: p.HasCustomPassword,
	}
}
