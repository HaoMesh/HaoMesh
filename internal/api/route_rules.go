package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"haomesh/internal/chain"
	"haomesh/internal/model"
	"haomesh/internal/pool"
	"haomesh/internal/routing"
	"haomesh/internal/secret"
	"haomesh/internal/tenancy"
)

type createRouteRuleRequest struct {
	Name           string           `json:"name"`
	Priority       *int             `json:"priority"`
	Match          model.RouteMatch `json:"match"`
	TargetType     string           `json:"targetType"`
	TargetID       string           `json:"targetId"`
	TargetGroup    string           `json:"targetGroup"`
	TargetNodeIDs  []string         `json:"targetNodeIds"`
	TargetTag      string           `json:"targetTag"`
	TargetStrategy string           `json:"targetStrategy"`
	RuleSetID      string           `json:"ruleSetId"`
	MinTrustClass  string           `json:"minTrustClass"`
	Enabled        *bool            `json:"enabled"`
	SourceLabel    string           `json:"sourceLabel"`
	SourceURL      string           `json:"sourceUrl"`
}

type updateRouteRuleRequest struct {
	Name           *string           `json:"name"`
	Priority       *int              `json:"priority"`
	Match          *model.RouteMatch `json:"match"`
	TargetType     *string           `json:"targetType"`
	TargetID       *string           `json:"targetId"`
	TargetGroup    *string           `json:"targetGroup"`
	TargetNodeIDs  *[]string         `json:"targetNodeIds"`
	TargetTag      *string           `json:"targetTag"`
	TargetStrategy *string           `json:"targetStrategy"`
	RuleSetID      *string           `json:"ruleSetId"`
	MinTrustClass  *string           `json:"minTrustClass"`
	Enabled        *bool             `json:"enabled"`
	SourceLabel    *string           `json:"sourceLabel"`
	SourceURL      *string           `json:"sourceUrl"`
}

type routeRulePriorityRequest struct {
	ID       string `json:"id"`
	Priority int    `json:"priority"`
}

type routeRuleResponse struct {
	ID             string           `json:"id"`
	Name           string           `json:"name"`
	Priority       int              `json:"priority"`
	RuleSetID      string           `json:"ruleSetId"`
	Match          model.RouteMatch `json:"match"`
	TargetType     string           `json:"targetType"`
	TargetID       string           `json:"targetId,omitempty"`
	TargetGroup    string           `json:"targetGroup,omitempty"`
	TargetNodeIDs  []string         `json:"targetNodeIds,omitempty"`
	TargetTag      string           `json:"targetTag,omitempty"`
	TargetStrategy string           `json:"targetStrategy,omitempty"`
	TargetName     string           `json:"targetName"`
	MinTrustClass  string           `json:"minTrustClass"`
	Enabled        bool             `json:"enabled"`
	Version        int              `json:"version"`
	SourceLabel    string           `json:"sourceLabel,omitempty"`
	SourceURL      string           `json:"sourceUrl,omitempty"`
	SourceSyncedAt string           `json:"sourceSyncedAt,omitempty"`
	CreatedAt      string           `json:"createdAt"`
	UpdatedAt      string           `json:"updatedAt"`
}

type routeTestRequest struct {
	Domain    string   `json:"domain"`
	IP        string   `json:"ip"`
	Port      *int     `json:"port"`
	Country   string   `json:"country"`
	Geosite   []string `json:"geosite"`
	SourceIP  string   `json:"sourceIp"`
	RuleSetID string   `json:"ruleSetId"`
}

type routeTestRuleResponse struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Priority int    `json:"priority"`
}

type routeTestResponse struct {
	Matched          bool                   `json:"matched"`
	Rule             *routeTestRuleResponse `json:"rule,omitempty"`
	TargetType       string                 `json:"targetType"`
	TargetID         string                 `json:"targetId,omitempty"`
	TargetNodeIDs    []string               `json:"targetNodeIds,omitempty"`
	TargetTag        string                 `json:"targetTag,omitempty"`
	TargetName       string                 `json:"targetName"`
	MinTrustClass    string                 `json:"minTrustClass"`
	Reason           string                 `json:"reason"`
	TargetTrustClass string                 `json:"targetTrustClass,omitempty"`
}

type routeRuleSetResponse struct {
	ID          string `json:"id"`
	TenantID    string `json:"tenantId,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	IsDefault   bool   `json:"isDefault"`
	RuleCount   int    `json:"ruleCount"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

type createRouteRuleSetRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	IsDefault   bool   `json:"isDefault"`
	CopyFromID  string `json:"copyFromId"`
}

type updateRouteRuleSetRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	IsDefault   *bool   `json:"isDefault"`
}

func (s *Server) handleListRouteRules(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	s.ensureBuiltinDefaults(r.Context(), scope)
	ruleSetID := strings.TrimSpace(r.URL.Query().Get("ruleSetId"))
	rules, err := s.routing.ListByRuleSet(r.Context(), scope, ruleSetID)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	out := make([]routeRuleResponse, 0, len(rules))
	for _, rule := range rules {
		out = append(out, toRouteRuleResponse(rule))
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": out})
}

func (s *Server) handleCreateRouteRule(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req createRouteRuleRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	targetTrust := ""
	if strings.EqualFold(strings.TrimSpace(req.TargetType), model.RouteTargetChain) {
		targetID := strings.TrimSpace(req.TargetID)
		if targetID == "" {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_route_rule", "targetId is required for a chain target")
			return
		}
		ch, err := s.chains.Get(r.Context(), scope, targetID)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				writeAPIError(w, r, http.StatusNotFound, "target_not_found", "target chain not found in this tenant")
				return
			}
			writeAPIError(w, r, http.StatusBadRequest, "invalid_chain", err.Error())
			return
		}
		resolved, err := s.chainService().Resolve(r.Context(), ch)
		if err != nil {
			switch {
			case errors.Is(err, chain.ErrEmptyHop):
				writeAPIError(w, r, http.StatusUnprocessableEntity, "chain_empty", err.Error())
			case errors.Is(err, chain.ErrLoop):
				writeAPIError(w, r, http.StatusUnprocessableEntity, "chain_loop", err.Error())
			case errors.Is(err, chain.ErrUnresolvable):
				writeAPIError(w, r, http.StatusUnprocessableEntity, "chain_unresolvable", err.Error())
			default:
				s.logger.Error("resolve chain target", "chain_id", ch.ID, "error", err,
					"request_id", requestIDFrom(r.Context()))
				writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
			}
			return
		}
		targetTrust = resolved.TrustClass
	}

	created, err := s.routing.Create(r.Context(), scope, model.CreateRouteRuleInput{
		Name:             req.Name,
		Priority:         req.Priority,
		RuleSetID:        req.RuleSetID,
		Match:            req.Match,
		TargetType:       req.TargetType,
		TargetID:         req.TargetID,
		TargetGroup:      req.TargetGroup,
		TargetNodeIDs:    req.TargetNodeIDs,
		TargetTag:        req.TargetTag,
		TargetStrategy:   req.TargetStrategy,
		TargetTrustClass: targetTrust,
		MinTrustClass:    req.MinTrustClass,
		Enabled:          req.Enabled,
		SourceLabel:      req.SourceLabel,
		SourceURL:        req.SourceURL,
	})
	if err != nil {
		switch {
		case errors.Is(err, model.ErrRouteRuleNameExists):
			writeAPIError(w, r, http.StatusConflict, "duplicate_name", "another route rule in this tenant already uses that name")
		case errors.Is(err, model.ErrUnsupportedRouteTarget):
			writeAPIError(w, r, http.StatusBadRequest, "unsupported_target", err.Error())
		case errors.Is(err, model.ErrRouteTrustMismatch):
			writeAPIError(w, r, http.StatusUnprocessableEntity, "trust_mismatch", err.Error())
		case errors.Is(err, model.ErrNotFound):
			writeAPIError(w, r, http.StatusNotFound, "target_not_found", "target pool not found in this tenant")
		case errors.Is(err, model.ErrInvalidRouteRule):
			writeAPIError(w, r, http.StatusBadRequest, "invalid_route_rule", err.Error())
		default:
			s.logger.Error("create route rule", "error", err, "request_id", requestIDFrom(r.Context()))
			writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		}
		return
	}
	writeJSON(w, http.StatusCreated, toRouteRuleResponse(*created))
}

// handleUpdateRouteRule applies a partial change. The current rule is loaded
// first so an edited chain target can be re-resolved for its trust class before
// the store validates the merged rule.
func (s *Server) handleUpdateRouteRule(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req updateRouteRuleRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Name == nil && req.Priority == nil && req.Match == nil && req.TargetType == nil &&
		req.TargetID == nil && req.TargetGroup == nil && req.TargetNodeIDs == nil && req.TargetTag == nil &&
		req.TargetStrategy == nil && req.RuleSetID == nil && req.MinTrustClass == nil && req.Enabled == nil &&
		req.SourceLabel == nil && req.SourceURL == nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_update", "at least one field is required")
		return
	}

	current, err := s.routing.Get(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "route rule not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_id", err.Error())
		return
	}

	// The chain trust is derived, not stored, so resolve it for the merged
	// target whenever the rule ends up targeting a chain.
	effectiveType := current.TargetType
	if req.TargetType != nil {
		effectiveType = strings.TrimSpace(*req.TargetType)
	}
	effectiveID := current.TargetID
	if req.TargetID != nil {
		effectiveID = strings.TrimSpace(*req.TargetID)
	}
	targetTrust := ""
	if strings.EqualFold(effectiveType, model.RouteTargetChain) && effectiveID != "" {
		ch, err := s.chains.Get(r.Context(), scope, effectiveID)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				writeAPIError(w, r, http.StatusNotFound, "target_not_found", "target chain not found in this tenant")
				return
			}
			writeAPIError(w, r, http.StatusBadRequest, "invalid_chain", err.Error())
			return
		}
		resolved, err := s.chainService().Resolve(r.Context(), ch)
		if err != nil {
			switch {
			case errors.Is(err, chain.ErrEmptyHop):
				writeAPIError(w, r, http.StatusUnprocessableEntity, "chain_empty", err.Error())
			case errors.Is(err, chain.ErrLoop):
				writeAPIError(w, r, http.StatusUnprocessableEntity, "chain_loop", err.Error())
			case errors.Is(err, chain.ErrUnresolvable):
				writeAPIError(w, r, http.StatusUnprocessableEntity, "chain_unresolvable", err.Error())
			default:
				s.logger.Error("resolve chain target", "chain_id", ch.ID, "error", err,
					"request_id", requestIDFrom(r.Context()))
				writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
			}
			return
		}
		targetTrust = resolved.TrustClass
	}

	updated, err := s.routing.Update(r.Context(), scope, current.ID, model.UpdateRouteRuleInput{
		Name:             req.Name,
		Priority:         req.Priority,
		RuleSetID:        req.RuleSetID,
		Match:            req.Match,
		TargetType:       req.TargetType,
		TargetID:         req.TargetID,
		TargetGroup:      req.TargetGroup,
		TargetNodeIDs:    req.TargetNodeIDs,
		TargetTag:        req.TargetTag,
		TargetStrategy:   req.TargetStrategy,
		TargetTrustClass: targetTrust,
		MinTrustClass:    req.MinTrustClass,
		Enabled:          req.Enabled,
		SourceLabel:      req.SourceLabel,
		SourceURL:        req.SourceURL,
	})
	if err != nil {
		switch {
		case errors.Is(err, model.ErrNotFound):
			writeAPIError(w, r, http.StatusNotFound, "not_found", "route rule or target not found in this tenant")
		case errors.Is(err, model.ErrRouteRuleNameExists):
			writeAPIError(w, r, http.StatusConflict, "duplicate_name", "another route rule in this tenant already uses that name")
		case errors.Is(err, model.ErrUnsupportedRouteTarget):
			writeAPIError(w, r, http.StatusBadRequest, "unsupported_target", err.Error())
		case errors.Is(err, model.ErrRouteTrustMismatch):
			writeAPIError(w, r, http.StatusUnprocessableEntity, "trust_mismatch", err.Error())
		case errors.Is(err, model.ErrInvalidRouteRule):
			writeAPIError(w, r, http.StatusBadRequest, "invalid_route_rule", err.Error())
		default:
			s.logger.Error("update route rule", "error", err, "request_id", requestIDFrom(r.Context()))
			writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		}
		return
	}
	writeJSON(w, http.StatusOK, toRouteRuleResponse(*updated))
}

// handleReorderRouteRules applies priority changes as one transaction. It is a
// partial update: rules absent from the body keep their priority.
func (s *Server) handleReorderRouteRules(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req []routeRulePriorityRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if len(req) == 0 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_order", "at least one route rule priority is required")
		return
	}
	items := make([]model.RouteRulePriority, 0, len(req))
	for _, item := range req {
		items = append(items, model.RouteRulePriority{ID: item.ID, Priority: item.Priority})
	}
	listed, err := s.routing.Reorder(r.Context(), scope, items)
	if err != nil {
		switch {
		case errors.Is(err, model.ErrNotFound):
			writeAPIError(w, r, http.StatusNotFound, "not_found", "one or more route rules were not found in this tenant")
		case errors.Is(err, model.ErrInvalidRouteRule):
			writeAPIError(w, r, http.StatusBadRequest, "invalid_order", err.Error())
		default:
			s.logger.Error("reorder route rules", "error", err, "request_id", requestIDFrom(r.Context()))
			writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		}
		return
	}
	out := make([]routeRuleResponse, 0, len(listed))
	for _, rule := range listed {
		out = append(out, toRouteRuleResponse(rule))
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": out})
}

func (s *Server) handleDeleteRouteRule(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	if err := s.routing.Delete(r.Context(), scope, r.PathValue("id")); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "route rule not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_id", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleTestRouteRules answers "where would this destination go?" using only
// enabled rules in priority order. It never writes.
func (s *Server) handleTestRouteRules(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req routeTestRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	result, err := s.routing.TestInRuleSet(r.Context(), scope, strings.TrimSpace(req.RuleSetID), routing.Input{
		Domain:   req.Domain,
		IP:       req.IP,
		Port:     req.Port,
		Country:  req.Country,
		Geosite:  req.Geosite,
		SourceIP: req.SourceIP,
	})
	if err != nil {
		if errors.Is(err, routing.ErrInvalidInput) {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_test_input", err.Error())
			return
		}
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "route rule set not found")
			return
		}
		s.logger.Error("test route rules", "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		return
	}

	out := routeTestResponse{
		Matched:          result.Matched,
		TargetType:       result.TargetType,
		TargetID:         result.TargetID,
		TargetNodeIDs:    result.TargetNodeIDs,
		TargetTag:        result.TargetTag,
		TargetName:       result.TargetName,
		MinTrustClass:    result.MinTrustClass,
		Reason:           result.Reason,
		TargetTrustClass: result.TargetTrustClass,
	}
	if result.Rule != nil {
		out.Rule = &routeTestRuleResponse{
			ID:       result.Rule.ID,
			Name:     result.Rule.Name,
			Priority: result.Rule.Priority,
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type routeApplyPoolResponse struct {
	PoolID          string `json:"poolId"`
	Status          string `json:"status"`
	ConfigVersionID string `json:"configVersionId,omitempty"`
	Version         int    `json:"version"`
}

type routeApplyResponse struct {
	Pools []routeApplyPoolResponse `json:"pools"`
}

// handleApplyRouteRules recompiles every enabled pool with the current route
// rules and writes pending runtime bindings. It never starts engines.
func (s *Server) handleApplyRouteRules(w http.ResponseWriter, r *http.Request) {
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
	enabled := make([]model.Pool, 0, len(pools))
	for _, p := range pools {
		if p.Enabled {
			enabled = append(enabled, p)
		}
	}
	if len(enabled) == 0 {
		writeJSON(w, http.StatusAccepted, routeApplyResponse{Pools: []routeApplyPoolResponse{}})
		return
	}

	// Render and seal everything before writing desired state so a bad route
	// target does not leave a partial fan-out behind. Sealing is side-effect
	// free; all writes happen in one transactional batch below.
	type planned struct {
		pool  model.Pool
		input model.RuntimePlanInput
	}
	plans := make([]planned, 0, len(enabled))
	for i := range enabled {
		preview, err := s.renderPoolRuntime(r.Context(), scope, &enabled[i])
		if err != nil {
			switch {
			case errors.Is(err, pool.ErrRouteTargetEmpty):
				writeAPIError(w, r, http.StatusUnprocessableEntity, "route_target_empty", err.Error())
			case errors.Is(err, pool.ErrEmptyPool):
				writeAPIError(w, r, http.StatusUnprocessableEntity, "pool_empty", err.Error())
			default:
				s.logger.Error("render route apply", "pool_id", enabled[i].ID, "error", err,
					"request_id", requestIDFrom(r.Context()))
				writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
			}
			return
		}
		input, err := sealRouteApplyPlan(scope, s.cfg.NodeSecretKey, enabled[i].ID, preview.Content)
		if err != nil {
			s.logger.Error("seal route apply", "pool_id", enabled[i].ID, "error", err,
				"request_id", requestIDFrom(r.Context()))
			writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
			return
		}
		plans = append(plans, planned{pool: enabled[i], input: input})
	}

	inputs := make([]model.RuntimePlanInput, 0, len(plans))
	for _, plan := range plans {
		inputs = append(inputs, plan.input)
	}
	results, err := s.gatewayAdmin.ApplyRuntimePlan(r.Context(), scope, inputs)
	if err != nil {
		s.writeRuntimeUnavailable(w, r, "", "store runtime plan", err)
		return
	}
	out := make([]routeApplyPoolResponse, 0, len(results))
	for i, result := range results {
		out = append(out, routeApplyPoolResponse{
			PoolID:          plans[i].pool.ID,
			Status:          result.Binding.Status,
			ConfigVersionID: result.ConfigVersion.ID,
			Version:         result.ConfigVersion.Version,
		})
	}
	writeJSON(w, http.StatusAccepted, routeApplyResponse{Pools: out})
}

// sealRouteApplyPlan encrypts a rendered pool config into the input expected
// by the transactional store batch. The version id is generated here because
// it is part of the sealed associated data.
func sealRouteApplyPlan(scope tenancy.Scope, nodeSecretKey, poolID string, content []byte) (model.RuntimePlanInput, error) {
	box, err := secret.New([]byte(nodeSecretKey))
	if err != nil {
		return model.RuntimePlanInput{}, err
	}
	versionID := uuid.NewString()
	ciphertext, nonce, keyVersion, err := box.Seal(content,
		secret.ConfigVersionAssociatedData(scope.TenantID, versionID))
	if err != nil {
		return model.RuntimePlanInput{}, err
	}
	sum := sha256.Sum256(content)
	return model.RuntimePlanInput{
		PoolID:            poolID,
		ConfigVersionID:   versionID,
		Engine:            model.ConfigEngineMihomo,
		ContentCiphertext: ciphertext,
		ContentNonce:      nonce,
		KeyVersion:        keyVersion,
		Checksum:          hex.EncodeToString(sum[:]),
	}, nil
}

func toRouteRuleResponse(rule model.RouteRule) routeRuleResponse {
	resp := routeRuleResponse{
		ID:             rule.ID,
		Name:           rule.Name,
		Priority:       rule.Priority,
		RuleSetID:      rule.RuleSetID,
		Match:          rule.Match,
		TargetType:     rule.TargetType,
		TargetID:       rule.TargetID,
		TargetGroup:    rule.TargetGroup,
		TargetNodeIDs:  rule.TargetNodeIDs,
		TargetTag:      rule.TargetTag,
		TargetStrategy: rule.TargetStrategy,
		TargetName:     routeRuleTargetName(rule),
		MinTrustClass:  rule.MinTrustClass,
		Enabled:        rule.Enabled,
		Version:        rule.Version,
		SourceLabel:    rule.SourceLabel,
		SourceURL:      rule.SourceURL,
		CreatedAt:      rule.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:      rule.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if rule.SourceSyncedAt != nil && !rule.SourceSyncedAt.IsZero() {
		resp.SourceSyncedAt = rule.SourceSyncedAt.UTC().Format(time.RFC3339)
	}
	return resp
}

// routeRuleTargetName renders the display name for built-in targets and the
// joined pool name for pool targets. A pool deleted after rule creation leaves
// a dangling target id (there is no polymorphic FK), so fall back to the id.
func routeRuleTargetName(rule model.RouteRule) string {
	switch rule.TargetType {
	case model.RouteTargetDirect:
		return routing.DirectName
	case model.RouteTargetReject:
		return routing.RejectName
	case model.RouteTargetProxy:
		return routing.ProxyName
	case model.RouteTargetGroup:
		if rule.TargetGroup != "" {
			return rule.TargetGroup
		}
		if rule.TargetName != "" {
			return rule.TargetName
		}
		return routing.ProxyName
	case model.RouteTargetTag:
		if rule.TargetTag != "" {
			return rule.TargetTag
		}
		if rule.TargetName != "" {
			return rule.TargetName
		}
		return routing.ProxyName
	case model.RouteTargetNodes:
		if rule.TargetName != "" {
			return rule.TargetName
		}
		return fmt.Sprintf("%d nodes", len(rule.TargetNodeIDs))
	default:
		if rule.TargetName != "" {
			return rule.TargetName
		}
		return rule.TargetID
	}
}

func toRouteRuleSetResponse(ruleSet model.RouteRuleSet) routeRuleSetResponse {
	return routeRuleSetResponse{
		ID:          ruleSet.ID,
		TenantID:    ruleSet.TenantID,
		Name:        ruleSet.Name,
		Description: ruleSet.Description,
		IsDefault:   ruleSet.IsDefault,
		RuleCount:   ruleSet.RuleCount,
		CreatedAt:   ruleSet.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:   ruleSet.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func (s *Server) handleListRouteRuleSets(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	ruleSets, err := s.routing.ListRuleSets(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	out := make([]routeRuleSetResponse, 0, len(ruleSets))
	for _, rs := range ruleSets {
		out = append(out, toRouteRuleSetResponse(rs))
	}
	writeJSON(w, http.StatusOK, map[string]any{"ruleSets": out})
}

func (s *Server) handleCreateRouteRuleSet(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req createRouteRuleSetRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	created, err := s.routing.CreateRuleSet(r.Context(), scope, model.CreateRouteRuleSetInput{
		Name:        req.Name,
		Description: req.Description,
		IsDefault:   req.IsDefault,
		CopyFromID:  strings.TrimSpace(req.CopyFromID),
	})
	if err != nil {
		switch {
		case errors.Is(err, model.ErrRouteRuleNameExists):
			writeAPIError(w, r, http.StatusConflict, "duplicate_name", "another rule set in this tenant already uses that name")
		case errors.Is(err, model.ErrNotFound):
			writeAPIError(w, r, http.StatusNotFound, "not_found", "source rule set not found in this tenant")
		case errors.Is(err, model.ErrInvalidRouteRule):
			writeAPIError(w, r, http.StatusBadRequest, "invalid_rule_set", err.Error())
		default:
			s.logger.Error("create route rule set", "error", err, "request_id", requestIDFrom(r.Context()))
			writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		}
		return
	}
	writeJSON(w, http.StatusCreated, toRouteRuleSetResponse(*created))
}

func (s *Server) handleUpdateRouteRuleSet(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req updateRouteRuleSetRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Name == nil && req.Description == nil && req.IsDefault == nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_update", "at least one field is required")
		return
	}
	updated, err := s.routing.UpdateRuleSet(r.Context(), scope, r.PathValue("id"), model.UpdateRouteRuleSetInput{
		Name:        req.Name,
		Description: req.Description,
		IsDefault:   req.IsDefault,
	})
	if err != nil {
		switch {
		case errors.Is(err, model.ErrNotFound):
			writeAPIError(w, r, http.StatusNotFound, "not_found", "route rule set not found")
		case errors.Is(err, model.ErrRouteRuleNameExists):
			writeAPIError(w, r, http.StatusConflict, "duplicate_name", "another rule set in this tenant already uses that name")
		case errors.Is(err, model.ErrInvalidRouteRule):
			writeAPIError(w, r, http.StatusBadRequest, "invalid_rule_set", err.Error())
		default:
			s.logger.Error("update route rule set", "error", err, "request_id", requestIDFrom(r.Context()))
			writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		}
		return
	}
	writeJSON(w, http.StatusOK, toRouteRuleSetResponse(*updated))
}

func (s *Server) handleDeleteRouteRuleSet(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	if err := s.routing.DeleteRuleSet(r.Context(), scope, r.PathValue("id")); err != nil {
		switch {
		case errors.Is(err, model.ErrNotFound):
			writeAPIError(w, r, http.StatusNotFound, "not_found", "route rule set not found")
		case errors.Is(err, model.ErrInvalidRouteRule):
			writeAPIError(w, r, http.StatusBadRequest, "invalid_rule_set", err.Error())
		default:
			s.logger.Error("delete route rule set", "error", err, "request_id", requestIDFrom(r.Context()))
			writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
