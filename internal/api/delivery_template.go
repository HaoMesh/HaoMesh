package api

import (
	"errors"
	"haomesh/internal/model"
	"haomesh/internal/tenancy"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type deliveryTemplatePayload struct {
	Name                      string                  `json:"name"`
	Preset                    string                  `json:"preset"`
	ProxyGroupName            string                  `json:"proxyGroupName"`
	EnableAutoGroup           bool                    `json:"enableAutoGroup"`
	AutoGroupName             string                  `json:"autoGroupName"`
	URLTestURL                string                  `json:"urlTestUrl"`
	URLTestIntervalSec        int                     `json:"urlTestIntervalSec"`
	URLTestToleranceMs        int                     `json:"urlTestToleranceMs"`
	EnableFallbackGroup       bool                    `json:"enableFallbackGroup"`
	EnableRegionGroups        bool                    `json:"enableRegionGroups"`
	AntiDNSLeak               bool                    `json:"antiDnsLeak"`
	ExcludeRegex              string                  `json:"excludeRegex"`
	IncludeRegex              string                  `json:"includeRegex"`
	IncludeSharedRoutingRules bool                    `json:"includeSharedRoutingRules"`
	RouteRuleSetID            string                  `json:"routeRuleSetId,omitempty"`
	DefaultFinalAction        string                  `json:"defaultFinalAction"`
	DNSMode                   string                  `json:"dnsMode"`
	DNSNameservers            []string                `json:"dnsNameservers"`
	PolicyGroups              []model.PolicyGroupSpec `json:"policyGroups"`
	IsDefault                 bool                    `json:"isDefault"`
	SourceLabel               string                  `json:"sourceLabel,omitempty"`
	SourceURL                 string                  `json:"sourceUrl,omitempty"`
}

type deliveryTemplateResponse struct {
	ID string `json:"id"`
	deliveryTemplatePayload
	SourceSyncedAt   string `json:"sourceSyncedAt,omitempty"`
	CreatedAt        string `json:"createdAt,omitempty"`
	UpdatedAt        string `json:"updatedAt,omitempty"`
	Builtin          bool   `json:"builtin"`
	SharedRulesCount int    `json:"sharedRulesCount"`
}

type deliveryTemplatePreviewRequest struct {
	Format   string                   `json:"format"`
	Limit    int                      `json:"limit"`
	Template *deliveryTemplatePayload `json:"template,omitempty"`
}

func toDeliveryTemplateResponse(tpl model.DeliveryTemplate, sharedRulesCount int) deliveryTemplateResponse {
	policyGroups := tpl.PolicyGroups
	if policyGroups == nil {
		policyGroups = []model.PolicyGroupSpec{}
	}
	resp := deliveryTemplateResponse{
		ID: tpl.ID,
		deliveryTemplatePayload: deliveryTemplatePayload{
			Name:                      tpl.Name,
			Preset:                    tpl.Preset,
			ProxyGroupName:            tpl.ProxyGroupName,
			EnableAutoGroup:           tpl.EnableAutoGroup,
			AutoGroupName:             tpl.AutoGroupName,
			URLTestURL:                tpl.URLTestURL,
			URLTestIntervalSec:        tpl.URLTestIntervalSec,
			URLTestToleranceMs:        tpl.URLTestToleranceMs,
			EnableFallbackGroup:       tpl.EnableFallbackGroup,
			EnableRegionGroups:        tpl.EnableRegionGroups,
			AntiDNSLeak:               tpl.AntiDNSLeak,
			ExcludeRegex:              tpl.ExcludeRegex,
			IncludeRegex:              tpl.IncludeRegex,
			IncludeSharedRoutingRules: tpl.IncludeSharedRoutingRules,
			RouteRuleSetID:            tpl.RouteRuleSetID,
			DefaultFinalAction:        tpl.DefaultFinalAction,
			DNSMode:                   tpl.DNSMode,
			DNSNameservers:            tpl.DNSNameservers,
			PolicyGroups:              policyGroups,
			IsDefault:                 tpl.IsDefault,
			SourceLabel:               tpl.SourceLabel,
			SourceURL:                 tpl.SourceURL,
		},
		Builtin:          tpl.Builtin,
		SharedRulesCount: sharedRulesCount,
	}
	if tpl.SourceSyncedAt != nil && !tpl.SourceSyncedAt.IsZero() {
		resp.SourceSyncedAt = tpl.SourceSyncedAt.UTC().Format(time.RFC3339)
	}
	if !tpl.CreatedAt.IsZero() {
		resp.CreatedAt = tpl.CreatedAt.UTC().Format(time.RFC3339)
	}
	if !tpl.UpdatedAt.IsZero() {
		resp.UpdatedAt = tpl.UpdatedAt.UTC().Format(time.RFC3339)
	}
	return resp
}

func toTemplateInput(req deliveryTemplatePayload) model.UpsertDeliveryTemplateInput {
	return model.UpsertDeliveryTemplateInput{
		Name:                      req.Name,
		Preset:                    req.Preset,
		ProxyGroupName:            req.ProxyGroupName,
		EnableAutoGroup:           req.EnableAutoGroup,
		AutoGroupName:             req.AutoGroupName,
		URLTestURL:                req.URLTestURL,
		URLTestIntervalSec:        req.URLTestIntervalSec,
		URLTestToleranceMs:        req.URLTestToleranceMs,
		EnableFallbackGroup:       req.EnableFallbackGroup,
		EnableRegionGroups:        req.EnableRegionGroups,
		AntiDNSLeak:               req.AntiDNSLeak,
		ExcludeRegex:              req.ExcludeRegex,
		IncludeRegex:              req.IncludeRegex,
		IncludeSharedRoutingRules: req.IncludeSharedRoutingRules,
		RouteRuleSetID:            req.RouteRuleSetID,
		DefaultFinalAction:        req.DefaultFinalAction,
		DNSMode:                   req.DNSMode,
		DNSNameservers:            req.DNSNameservers,
		PolicyGroups:              req.PolicyGroups,
		IsDefault:                 req.IsDefault,
		SourceLabel:               req.SourceLabel,
		SourceURL:                 req.SourceURL,
	}
}

func (s *Server) countEnabledRouteRules(r *http.Request, scope tenancy.Scope, ruleSetID string) int {
	rules, err := s.routing.ListByRuleSet(r.Context(), scope, ruleSetID)
	if err != nil {
		return 0
	}
	count := 0
	for _, rule := range rules {
		if rule.Enabled {
			count++
		}
	}
	return count
}

func (s *Server) handleListDeliveryTemplates(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	s.ensureBuiltinDefaults(r.Context(), scope)
	list, err := s.templates.List(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	ruleCounts := make(map[string]int)
	out := make([]deliveryTemplateResponse, 0, len(list))
	for _, tpl := range list {
		ruleSetID := tpl.RouteRuleSetID
		count, found := ruleCounts[ruleSetID]
		if !found {
			count = s.countEnabledRouteRules(r, scope, ruleSetID)
			ruleCounts[ruleSetID] = count
		}
		out = append(out, toDeliveryTemplateResponse(tpl, count))
	}
	writeJSON(w, http.StatusOK, map[string]any{"templates": out})
}

func (s *Server) handleCreateDeliveryTemplate(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req deliveryTemplatePayload
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	saved, err := s.templates.Create(r.Context(), scope, toTemplateInput(req))
	if err != nil {
		switch {
		case errors.Is(err, model.ErrInvalidDeliveryTemplate):
			writeAPIError(w, r, http.StatusBadRequest, "invalid_template", err.Error())
		case errors.Is(err, model.ErrDeliveryTemplateConflict):
			writeAPIError(w, r, http.StatusConflict, "template_name_exists", err.Error())
		default:
			s.writeStoreError(w, r, err)
		}
		return
	}
	writeJSON(w, http.StatusCreated, toDeliveryTemplateResponse(saved, s.countEnabledRouteRules(r, scope, saved.RouteRuleSetID)))
}

func (s *Server) handleUpdateDeliveryTemplateByID(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req deliveryTemplatePayload
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	saved, err := s.templates.Update(r.Context(), scope, r.PathValue("id"), toTemplateInput(req))
	if err != nil {
		switch {
		case errors.Is(err, model.ErrNotFound):
			writeAPIError(w, r, http.StatusNotFound, "not_found", "delivery template not found")
		case errors.Is(err, model.ErrInvalidDeliveryTemplate):
			writeAPIError(w, r, http.StatusBadRequest, "invalid_template", err.Error())
		case errors.Is(err, model.ErrDeliveryTemplateConflict):
			writeAPIError(w, r, http.StatusConflict, "template_name_exists", err.Error())
		default:
			s.writeStoreError(w, r, err)
		}
		return
	}
	writeJSON(w, http.StatusOK, toDeliveryTemplateResponse(saved, s.countEnabledRouteRules(r, scope, saved.RouteRuleSetID)))
}

func (s *Server) handleDeleteDeliveryTemplateByID(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	err := s.templates.Delete(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		switch {
		case errors.Is(err, model.ErrNotFound):
			writeAPIError(w, r, http.StatusNotFound, "not_found", "delivery template not found")
		case errors.Is(err, model.ErrInvalidDeliveryTemplate):
			writeAPIError(w, r, http.StatusBadRequest, "invalid_template", err.Error())
		default:
			s.writeStoreError(w, r, err)
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePutDeliveryTemplate(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req deliveryTemplatePayload
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	saved, err := s.templates.Upsert(r.Context(), scope, toTemplateInput(req))
	if err != nil {
		switch {
		case errors.Is(err, model.ErrInvalidDeliveryTemplate):
			writeAPIError(w, r, http.StatusBadRequest, "invalid_template", err.Error())
		case errors.Is(err, model.ErrDeliveryTemplateConflict):
			writeAPIError(w, r, http.StatusConflict, "template_name_exists", err.Error())
		default:
			s.writeStoreError(w, r, err)
		}
		return
	}
	writeJSON(w, http.StatusOK, toDeliveryTemplateResponse(saved, s.countEnabledRouteRules(r, scope, saved.RouteRuleSetID)))
}

func (s *Server) handlePreviewDeliveryTemplate(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req deliveryTemplatePreviewRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format == "" {
		format = model.ShareFormatClash
	}
	if !model.ValidConcreteShareFormat(format) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_format", "format must be clash, singbox, surge, base64, links or v2ray")
		return
	}
	var tpl model.DeliveryTemplate
	if req.Template != nil {
		tpl = model.DeliveryTemplate{
			TenantID:                  scope.TenantID,
			Name:                      req.Template.Name,
			Preset:                    req.Template.Preset,
			ProxyGroupName:            req.Template.ProxyGroupName,
			EnableAutoGroup:           req.Template.EnableAutoGroup,
			AutoGroupName:             req.Template.AutoGroupName,
			URLTestURL:                req.Template.URLTestURL,
			URLTestIntervalSec:        req.Template.URLTestIntervalSec,
			URLTestToleranceMs:        req.Template.URLTestToleranceMs,
			EnableFallbackGroup:       req.Template.EnableFallbackGroup,
			EnableRegionGroups:        req.Template.EnableRegionGroups,
			AntiDNSLeak:               req.Template.AntiDNSLeak,
			ExcludeRegex:              req.Template.ExcludeRegex,
			IncludeRegex:              req.Template.IncludeRegex,
			IncludeSharedRoutingRules: req.Template.IncludeSharedRoutingRules,
			RouteRuleSetID:            req.Template.RouteRuleSetID,
			DefaultFinalAction:        req.Template.DefaultFinalAction,
			DNSMode:                   req.Template.DNSMode,
			DNSNameservers:            req.Template.DNSNameservers,
			PolicyGroups:              req.Template.PolicyGroups,
		}
		if tpl.ProxyGroupName == "" {
			tpl.ProxyGroupName = "PROXY"
		}
		if tpl.AutoGroupName == "" {
			tpl.AutoGroupName = "AUTO"
		}
		if tpl.URLTestURL == "" {
			tpl.URLTestURL = "https://www.gstatic.com/generate_204"
		}
		if tpl.URLTestIntervalSec <= 0 {
			tpl.URLTestIntervalSec = 300
		}
		if tpl.DNSMode == "" {
			tpl.DNSMode = model.DeliveryDNSFakeIP
		}
		if len(tpl.DNSNameservers) == 0 {
			tpl.DNSNameservers = []string{"https://1.1.1.1/dns-query"}
		}
	} else {
		loaded, err := s.templates.Get(r.Context(), scope)
		if err != nil {
			s.writeStoreError(w, r, err)
			return
		}
		tpl = loaded
	}

	doc, err := s.shares.RenderTemplatePreview(r.Context(), scope, format, tpl, req.Limit)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "render_error", err.Error())
		return
	}
	w.Header().Set("Content-Type", doc.ContentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Node-Count", strconv.Itoa(doc.NodeCount))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(doc.Content)
}
