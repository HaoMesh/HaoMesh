package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"nodehub/internal/chain"
	"nodehub/internal/model"
	"nodehub/internal/query"
)

type createChainHopRequest struct {
	Expression string `json:"expression"`
	Role       string `json:"role"`
}

type createChainRequest struct {
	Name    string                  `json:"name"`
	Enabled *bool                   `json:"enabled"`
	Hops    []createChainHopRequest `json:"hops"`
}

type updateChainRequest struct {
	Name    *string                  `json:"name"`
	Enabled *bool                    `json:"enabled"`
	Hops    *[]createChainHopRequest `json:"hops"`
}

type chainHopResponse struct {
	ID         string `json:"id"`
	Position   int    `json:"position"`
	Role       string `json:"role"`
	Expression string `json:"expression"`
}

type chainResponse struct {
	ID        string             `json:"id"`
	Name      string             `json:"name"`
	Enabled   bool               `json:"enabled"`
	Hops      []chainHopResponse `json:"hops"`
	CreatedAt string             `json:"createdAt"`
	UpdatedAt string             `json:"updatedAt"`
}

type chainPreviewHopResponse struct {
	Position   int    `json:"position"`
	Role       string `json:"role"`
	Expression string `json:"expression"`
	NodeID     string `json:"nodeId"`
	NodeName   string `json:"nodeName"`
	Server     string `json:"server"`
	Port       int    `json:"port"`
	TrustClass string `json:"trustClass"`
	Tier       string `json:"tier"`
}

type chainPreviewResponse struct {
	Content    string                    `json:"content"`
	NodeCount  int                       `json:"nodeCount"`
	TrustClass string                    `json:"trustClass"`
	Hops       []chainPreviewHopResponse `json:"hops"`
	CreatedAt  string                    `json:"createdAt"`
}

type chainHealthHopResponse struct {
	Position    int    `json:"position"`
	Role        string `json:"role"`
	Expression  string `json:"expression"`
	NodeID      string `json:"nodeId"`
	NodeName    string `json:"nodeName"`
	Server      string `json:"server"`
	Port        int    `json:"port"`
	TrustClass  string `json:"trustClass"`
	Tier        string `json:"tier"`
	Status      string `json:"status"`
	ProbeOK     *bool  `json:"probeOk,omitempty"`
	LastProbeAt string `json:"lastProbeAt,omitempty"`
	LatencyMS   *int   `json:"latencyMs,omitempty"`
	ErrorCode   string `json:"errorCode,omitempty"`
}

type chainHealthResponse struct {
	ChainID     string                   `json:"chainId"`
	Name        string                   `json:"name"`
	Status      string                   `json:"status"`
	TrustClass  string                   `json:"trustClass"`
	Hops        []chainHealthHopResponse `json:"hops"`
	ActiveProbe *chainProbeResponse      `json:"activeProbe,omitempty"`
}

type chainProbeResponse struct {
	ID           string `json:"id"`
	Status       string `json:"status"`
	TestURL      string `json:"testUrl"`
	RequestedAt  string `json:"requestedAt"`
	StartedAt    string `json:"startedAt,omitempty"`
	FinishedAt   string `json:"finishedAt,omitempty"`
	LatencyMS    *int   `json:"latencyMs,omitempty"`
	ErrorCode    string `json:"errorCode,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`
}

func (s *Server) handleListChains(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	chains, err := s.chains.List(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	out := make([]chainResponse, 0, len(chains))
	for _, ch := range chains {
		out = append(out, toChainResponse(ch))
	}
	writeJSON(w, http.StatusOK, map[string]any{"chains": out})
}

func (s *Server) handleCreateChain(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req createChainRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	name := req.Name
	if err := model.ValidateChainName(name); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_name", err.Error())
		return
	}
	if len(req.Hops) < model.MinChainHops || len(req.Hops) > model.MaxChainHops {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_hops",
			"chain must have between 2 and 8 hops")
		return
	}
	hops := make([]model.CreateChainHopInput, 0, len(req.Hops))
	for i, hop := range req.Hops {
		expression := strings.TrimSpace(hop.Expression)
		if expression == "" {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_expression",
				"chain hop expressions must be non-empty")
			return
		}
		if _, _, err := query.Build(expression, 2); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_expression", err.Error())
			return
		}
		expected := expectedChainRole(i, len(req.Hops))
		role := strings.ToLower(strings.TrimSpace(hop.Role))
		if role != "" {
			if !model.ValidChainRole(role) {
				writeAPIError(w, r, http.StatusBadRequest, "invalid_role",
					"hop role must be entry, relay or exit")
				return
			}
			if role != expected {
				writeAPIError(w, r, http.StatusBadRequest, "invalid_role",
					"hop "+strconv.Itoa(i+1)+" role must be "+expected)
				return
			}
		}
		hops = append(hops, model.CreateChainHopInput{Expression: expression, Role: role})
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	created, err := s.chains.Create(r.Context(), scope, model.CreateChainInput{
		Name:    name,
		Enabled: enabled,
		Hops:    hops,
	})
	if err != nil {
		if errors.Is(err, model.ErrChainNameTaken) {
			writeAPIError(w, r, http.StatusConflict, "name_taken",
				"another chain in this tenant already uses that name")
			return
		}
		s.logger.Error("create chain", "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		return
	}
	writeJSON(w, http.StatusCreated, toChainResponse(*created))
}

func (s *Server) handleUpdateChain(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req updateChainRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Name == nil && req.Enabled == nil && req.Hops == nil {
		writeAPIError(w, r, http.StatusBadRequest, "empty_update", "at least one editable field is required")
		return
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if err := model.ValidateChainName(name); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_name", err.Error())
			return
		}
		req.Name = &name
	}
	var hops []model.CreateChainHopInput
	if req.Hops != nil {
		if len(*req.Hops) < model.MinChainHops || len(*req.Hops) > model.MaxChainHops {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_hops", "chain must have between 2 and 8 hops")
			return
		}
		hops = make([]model.CreateChainHopInput, 0, len(*req.Hops))
		for i, hop := range *req.Hops {
			expression := strings.TrimSpace(hop.Expression)
			if expression == "" {
				writeAPIError(w, r, http.StatusBadRequest, "invalid_expression", "chain hop expressions must be non-empty")
				return
			}
			if _, _, err := query.Build(expression, 2); err != nil {
				writeAPIError(w, r, http.StatusBadRequest, "invalid_expression", err.Error())
				return
			}
			expected := expectedChainRole(i, len(*req.Hops))
			role := strings.ToLower(strings.TrimSpace(hop.Role))
			if role != "" {
				if !model.ValidChainRole(role) {
					writeAPIError(w, r, http.StatusBadRequest, "invalid_role", "hop role must be entry, relay or exit")
					return
				}
				if role != expected {
					writeAPIError(w, r, http.StatusBadRequest, "invalid_role", "hop "+strconv.Itoa(i+1)+" role must be "+expected)
					return
				}
			}
			hops = append(hops, model.CreateChainHopInput{Expression: expression, Role: role})
		}
	}
	updated, err := s.chains.Update(r.Context(), scope, r.PathValue("id"), model.UpdateChainInput{
		Name: req.Name, Enabled: req.Enabled, Hops: hops, ReplaceHops: req.Hops != nil,
	})
	if err != nil {
		switch {
		case errors.Is(err, model.ErrNotFound):
			writeAPIError(w, r, http.StatusNotFound, "not_found", "chain not found")
		case errors.Is(err, model.ErrChainNameTaken):
			writeAPIError(w, r, http.StatusConflict, "name_taken", "another chain in this tenant already uses that name")
		default:
			writeAPIError(w, r, http.StatusBadRequest, "invalid_chain", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, toChainResponse(*updated))
}

func (s *Server) handleDeleteChain(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	if err := s.chains.Delete(r.Context(), scope, r.PathValue("id")); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "chain not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_chain", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handlePreviewChain resolves each hop to one node and renders the chain as a
// Mihomo config. It is admin-only (tenant middleware); no credentials appear in
// the hop metadata. The rendered YAML itself is sensitive and no-store.
func (s *Server) handlePreviewChain(w http.ResponseWriter, r *http.Request) {
	// The rendered config embeds credentials, so no response from this
	// endpoint (including errors) may be cached.
	w.Header().Set("Cache-Control", "no-store")
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	ch, err := s.chains.Get(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "chain not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_chain", err.Error())
		return
	}

	preview, err := s.chainService().Preview(r.Context(), ch)
	if err != nil {
		switch {
		case errors.Is(err, chain.ErrEmptyHop):
			writeAPIError(w, r, http.StatusUnprocessableEntity, "chain_empty", err.Error())
			return
		case errors.Is(err, chain.ErrLoop):
			writeAPIError(w, r, http.StatusUnprocessableEntity, "chain_loop", err.Error())
			return
		case errors.Is(err, chain.ErrUnresolvable):
			writeAPIError(w, r, http.StatusUnprocessableEntity, "chain_unresolvable", err.Error())
			return
		case errors.Is(err, chain.ErrNotConfigured):
			s.logger.Error("render chain preview", "chain_id", ch.ID, "error", err, "request_id", requestIDFrom(r.Context()))
			writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "node secret key is not configured")
			return
		default:
			s.logger.Error("render chain preview", "chain_id", ch.ID, "error", err, "request_id", requestIDFrom(r.Context()))
			writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
			return
		}
	}

	hops := make([]chainPreviewHopResponse, 0, len(preview.Hops))
	for _, hop := range preview.Hops {
		hops = append(hops, chainPreviewHopResponse{
			Position:   hop.Position,
			Role:       hop.Role,
			Expression: hop.Expression,
			NodeID:     hop.NodeID,
			NodeName:   hop.NodeName,
			Server:     hop.Server,
			Port:       hop.Port,
			TrustClass: hop.TrustClass,
			Tier:       hop.Tier,
		})
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusOK, chainPreviewResponse{
		Content:    string(preview.Content),
		NodeCount:  preview.NodeCount,
		TrustClass: preview.TrustClass,
		Hops:       hops,
		CreatedAt:  preview.CreatedAt.UTC().Format(time.RFC3339),
	})
}

// handleChainHealth returns the latest probe/tier view for each resolved hop.
// It is a control-plane view, not an active end-to-end chain traversal.
func (s *Server) handleChainHealth(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	ch, err := s.chains.Get(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "chain not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_chain", err.Error())
		return
	}
	health, err := s.chainService().Health(r.Context(), ch)
	if err != nil {
		switch {
		case errors.Is(err, chain.ErrEmptyHop):
			writeAPIError(w, r, http.StatusUnprocessableEntity, "chain_empty", err.Error())
		case errors.Is(err, chain.ErrLoop):
			writeAPIError(w, r, http.StatusUnprocessableEntity, "chain_loop", err.Error())
		default:
			s.logger.Error("chain health", "chain_id", ch.ID, "error", err, "request_id", requestIDFrom(r.Context()))
			writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		}
		return
	}
	hops := make([]chainHealthHopResponse, 0, len(health.Hops))
	for _, hop := range health.Hops {
		out := chainHealthHopResponse{
			Position: hop.Position, Role: hop.Role, Expression: hop.Expression,
			NodeID: hop.NodeID, NodeName: hop.NodeName, Server: hop.Server, Port: hop.Port,
			TrustClass: hop.TrustClass, Tier: hop.Tier, Status: hop.Status,
			ProbeOK: hop.ProbeOK, LatencyMS: hop.LatencyMS, ErrorCode: hop.ErrorCode,
		}
		if hop.LastProbeAt != nil {
			out.LastProbeAt = hop.LastProbeAt.UTC().Format(time.RFC3339)
		}
		hops = append(hops, out)
	}
	latest, err := s.chains.LatestProbe(r.Context(), scope, ch.ID)
	if err != nil {
		s.logger.Warn("latest chain probe", "chain_id", ch.ID, "error", err, "request_id", requestIDFrom(r.Context()))
	}
	out := chainHealthResponse{
		ChainID: health.ChainID, Name: health.Name, Status: health.Status,
		TrustClass: health.TrustClass, Hops: hops,
	}
	if latest != nil {
		probe := toChainProbeResponse(latest)
		out.ActiveProbe = &probe
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// handleCreateChainProbe records a pending active chain probe for the gateway
// daemon. The daemon starts a short-lived Mihomo process; the API never starts
// an engine.
func (s *Server) handleCreateChainProbe(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	chainID := r.PathValue("id")
	testURL := strings.TrimSpace(s.cfg.GatewayChainProbeURL)
	if testURL == "" {
		testURL = "https://www.gstatic.com/generate_204"
	}
	req, err := s.chains.CreateProbe(r.Context(), scope, chainID, testURL)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "chain not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_chain_probe", err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, toChainProbeResponse(req))
}

func toChainProbeResponse(req *model.ChainProbeRequest) chainProbeResponse {
	out := chainProbeResponse{
		ID: req.ID, Status: req.Status, TestURL: req.TestURL,
		RequestedAt: req.RequestedAt.UTC().Format(time.RFC3339),
		LatencyMS:   req.LatencyMS, ErrorCode: req.ErrorCode, ErrorMessage: req.ErrorMessage,
	}
	if req.StartedAt != nil {
		out.StartedAt = req.StartedAt.UTC().Format(time.RFC3339)
	}
	if req.FinishedAt != nil {
		out.FinishedAt = req.FinishedAt.UTC().Format(time.RFC3339)
	}
	return out
}

func (s *Server) chainService() *chain.Service {
	return s.chains
}

func toChainResponse(ch model.Chain) chainResponse {
	hops := make([]chainHopResponse, 0, len(ch.Hops))
	for _, hop := range ch.Hops {
		hops = append(hops, chainHopResponse{
			ID:         hop.ID,
			Position:   hop.Position,
			Role:       hop.Role,
			Expression: hop.SelectorExpression,
		})
	}
	return chainResponse{
		ID:        ch.ID,
		Name:      ch.Name,
		Enabled:   ch.Enabled,
		Hops:      hops,
		CreatedAt: ch.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt: ch.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func expectedChainRole(index, total int) string {
	switch {
	case index == 0:
		return model.ChainRoleEntry
	case index == total-1:
		return model.ChainRoleExit
	default:
		return model.ChainRoleRelay
	}
}
