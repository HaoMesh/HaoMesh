package api

import (
	"errors"
	"fmt"
	"hash/fnv"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"haomesh/internal/model"
)

type detectionTargetResponse struct {
	ID             string   `json:"id"`
	Category       string   `json:"category"`
	Name           string   `json:"name"`
	Endpoint       string   `json:"endpoint"`
	TagSlug        string   `json:"tagSlug,omitempty"`
	MatchDomains   []string `json:"matchDomains,omitempty"`
	ExpectMarker   string   `json:"expectMarker,omitempty"`
	Enabled        bool     `json:"enabled"`
	SortOrder      int      `json:"sortOrder"`
	Builtin        bool     `json:"builtin"`
	SourceLabel    string   `json:"sourceLabel,omitempty"`
	SourceURL      string   `json:"sourceUrl,omitempty"`
	SourceSyncedAt string   `json:"sourceSyncedAt,omitempty"`
	UpdatedAt      string   `json:"updatedAt,omitempty"`
}

type createDetectionTargetRequest struct {
	Category     string   `json:"category"`
	Name         string   `json:"name"`
	Endpoint     string   `json:"endpoint"`
	TagSlug      string   `json:"tagSlug"`
	MatchDomains []string `json:"matchDomains"`
	ExpectMarker string   `json:"expectMarker"`
	Enabled      *bool    `json:"enabled"`
	SortOrder    int      `json:"sortOrder"`
	SourceLabel  string   `json:"sourceLabel"`
	SourceURL    string   `json:"sourceUrl"`
}

type updateDetectionTargetRequest struct {
	Name         *string   `json:"name"`
	Endpoint     *string   `json:"endpoint"`
	TagSlug      *string   `json:"tagSlug"`
	MatchDomains *[]string `json:"matchDomains"`
	ExpectMarker *string   `json:"expectMarker"`
	Enabled      *bool     `json:"enabled"`
	SortOrder    *int      `json:"sortOrder"`
	SourceLabel  *string   `json:"sourceLabel"`
	SourceURL    *string   `json:"sourceUrl"`
}

type resetDetectionTargetsRequest struct {
	Category string `json:"category"`
}

func toDetectionTargetResponse(item model.DetectionTargetConfig) detectionTargetResponse {
	resp := detectionTargetResponse{
		ID:           item.ID,
		Category:     item.Category,
		Name:         item.Name,
		Endpoint:     item.Endpoint,
		TagSlug:      item.TagSlug,
		MatchDomains: item.MatchDomains,
		ExpectMarker: item.ExpectMarker,
		Enabled:      item.Enabled,
		SortOrder:    item.SortOrder,
		Builtin:      item.Builtin,
		SourceLabel:  item.SourceLabel,
		SourceURL:    item.SourceURL,
	}
	if item.SourceSyncedAt != nil && !item.SourceSyncedAt.IsZero() {
		resp.SourceSyncedAt = item.SourceSyncedAt.UTC().Format(time.RFC3339)
	}
	if !item.UpdatedAt.IsZero() {
		resp.UpdatedAt = item.UpdatedAt.UTC().Format(time.RFC3339)
	}
	return resp
}

func (s *Server) handleListDetectionTargets(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	grouped, usingBuiltin, err := s.detectionplans.EffectiveTargets(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	categories := map[string][]detectionTargetResponse{}
	for cat, items := range grouped {
		list := make([]detectionTargetResponse, 0, len(items))
		for _, item := range items {
			list = append(list, toDetectionTargetResponse(item))
		}
		categories[cat] = list
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"categories":   categories,
		"usingBuiltin": usingBuiltin,
	})
}

func (s *Server) handleCreateDetectionTarget(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req createDetectionTargetRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	created, err := s.detectionplans.CreateTarget(r.Context(), scope, model.CreateDetectionTargetInput{
		Category:     req.Category,
		Name:         req.Name,
		Endpoint:     req.Endpoint,
		TagSlug:      req.TagSlug,
		MatchDomains: req.MatchDomains,
		ExpectMarker: req.ExpectMarker,
		Enabled:      req.Enabled,
		SortOrder:    req.SortOrder,
		SourceLabel:  req.SourceLabel,
		SourceURL:    req.SourceURL,
	})
	if err != nil {
		if errors.Is(err, model.ErrInvalidDetectionTarget) {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_target", err.Error())
			return
		}
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toDetectionTargetResponse(created))
}

func (s *Server) handleUpdateDetectionTarget(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req updateDetectionTargetRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	updated, err := s.detectionplans.UpdateTarget(r.Context(), scope, r.PathValue("id"), model.UpdateDetectionTargetInput{
		Name:         req.Name,
		Endpoint:     req.Endpoint,
		TagSlug:      req.TagSlug,
		MatchDomains: req.MatchDomains,
		ExpectMarker: req.ExpectMarker,
		Enabled:      req.Enabled,
		SortOrder:    req.SortOrder,
		SourceLabel:  req.SourceLabel,
		SourceURL:    req.SourceURL,
	})
	if err != nil {
		switch {
		case errors.Is(err, model.ErrNotFound):
			writeAPIError(w, r, http.StatusNotFound, "not_found", "detection target not found")
		case errors.Is(err, model.ErrInvalidDetectionTarget):
			writeAPIError(w, r, http.StatusBadRequest, "invalid_target", err.Error())
		default:
			s.writeStoreError(w, r, err)
		}
		return
	}
	writeJSON(w, http.StatusOK, toDetectionTargetResponse(updated))
}

func (s *Server) handleDeleteDetectionTarget(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	err := s.detectionplans.DeleteTarget(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "detection target not found")
			return
		}
		s.writeStoreError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleResetDetectionTargets(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req resetDetectionTargetsRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := s.detectionplans.ResetTargetCategory(r.Context(), scope, req.Category); err != nil {
		if errors.Is(err, model.ErrInvalidDetectionTarget) {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_target", err.Error())
			return
		}
		s.writeStoreError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type generateDetectionTargetRouteRequest struct {
	Name              string   `json:"name"`
	Endpoint          string   `json:"endpoint"`
	TagSlug           string   `json:"tagSlug"`
	MatchDomains      []string `json:"matchDomains"`
	RuleSetID         string   `json:"ruleSetId"`
	TargetStrategy    string   `json:"targetStrategy"`
	Priority          *int     `json:"priority"`
	CreatePolicyGroup *bool    `json:"createPolicyGroup"`
	PolicyGroupName   string   `json:"policyGroupName"`
	FailClosed        *bool    `json:"failClosed"`
}

func normalizeDetectionTagSlug(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	prevDash := false
	for _, r := range raw {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-':
			b.WriteRune(r)
			prevDash = r == '-'
		default:
			if !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

func sanitizeDetectionMatchDomain(raw string) string {
	d := strings.ToLower(strings.TrimSpace(raw))
	d = strings.TrimPrefix(d, "*.")
	d = strings.TrimPrefix(d, ".")
	d = strings.TrimSuffix(d, ".")
	if d == "" {
		return ""
	}
	if strings.ContainsAny(d, " \t\r\n/\\:@?=#*") {
		return ""
	}
	if net.ParseIP(d) != nil {
		return ""
	}
	return d
}

func buildDetectionRouteRuleName(displayName, domain string, multi bool) string {
	name := fmt.Sprintf("%s (%s)", displayName, domain)
	if multi {
		name = fmt.Sprintf("%s · %s", displayName, domain)
	}
	const limit = 128
	if len(name) <= limit {
		return name
	}
	runes := []rune(name)
	for len(runes) > 0 && len(string(runes)) > limit {
		runes = runes[:len(runes)-1]
	}
	return string(runes)
}

func (s *Server) handleGenerateDetectionTargetRoute(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req generateDetectionTargetRouteRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	displayName := strings.TrimSpace(req.Name)
	slug := normalizeDetectionTagSlug(req.TagSlug)
	if slug == "" {
		slug = normalizeDetectionTagSlug(displayName)
	}
	if slug == "" && displayName != "" {
		h := fnv.New32a()
		_, _ = h.Write([]byte(displayName))
		slug = fmt.Sprintf("custom-%08x", h.Sum32())
	}
	if slug == "" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_target", "name or tagSlug is required")
		return
	}
	if displayName == "" {
		displayName = slug
	}

	domains := make([]string, 0, len(req.MatchDomains))
	seen := make(map[string]struct{}, len(req.MatchDomains))
	for _, raw := range req.MatchDomains {
		d := sanitizeDetectionMatchDomain(raw)
		if d == "" {
			continue
		}
		if _, exists := seen[d]; exists {
			continue
		}
		seen[d] = struct{}{}
		domains = append(domains, d)
	}
	if len(domains) == 0 {
		if u, err := url.Parse(strings.TrimSpace(req.Endpoint)); err == nil {
			host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
			if d := sanitizeDetectionMatchDomain(host); d != "" && strings.Contains(d, ".") {
				domains = append(domains, d)
			}
		}
	}
	if len(domains) == 0 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_domains", "at least one matchDomain or valid endpoint host is required")
		return
	}

	targetStrategy := strings.TrimSpace(req.TargetStrategy)
	if !model.ValidRouteTargetStrategy(targetStrategy) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_target_strategy", "unsupported targetStrategy: "+targetStrategy)
		return
	}

	priority := 35
	if req.Priority != nil {
		priority = *req.Priority
	}
	targetTag := "cap:" + slug
	ruleSetID := strings.TrimSpace(req.RuleSetID)
	enabledTrue := true
	multi := len(domains) > 1

	createGroup := true
	if req.CreatePolicyGroup != nil {
		createGroup = *req.CreatePolicyGroup
	}
	failClosed := true
	if req.FailClosed != nil {
		failClosed = *req.FailClosed
	}

	resolvedGroupName := ""
	policyGroupCreated := false
	if createGroup && s.templates != nil {
		groupName := strings.TrimSpace(req.PolicyGroupName)
		if groupName == "" {
			groupName = displayName
		}
		groupID := "cap-" + slug
		tpl, err := s.templates.Get(r.Context(), scope)
		if err == nil {
			existingName := ""
			for _, pg := range tpl.PolicyGroups {
				if pg.ID == groupID || strings.EqualFold(pg.Name, groupName) {
					existingName = pg.Name
					break
				}
				for _, tag := range pg.MatchTags {
					if strings.EqualFold(strings.TrimSpace(tag), targetTag) {
						existingName = pg.Name
						break
					}
				}
				if existingName != "" {
					break
				}
			}
			if existingName != "" {
				resolvedGroupName = existingName
			} else {
				fallbackTarget := "PROXY"
				if failClosed {
					fallbackTarget = "REJECT"
				}
				spec := model.PolicyGroupSpec{
					ID:             groupID,
					Name:           groupName,
					Category:       "ai",
					NodeMode:       model.PolicyNodeModeTag,
					MatchTags:      []string{targetTag},
					MatchAllTags:   true,
					FailClosed:     failClosed,
					FallbackTarget: fallbackTarget,
					SourceLabel:    "Detection Center",
				}
				switch targetStrategy {
				case "sticky-sessions", "consistent-hashing", "round-robin":
					spec.Type = model.PolicyGroupTypeLoadBalance
					spec.Strategy = targetStrategy
				case "fallback":
					spec.Type = model.PolicyGroupTypeFallback
				case "select":
					spec.Type = model.PolicyGroupTypeSelect
				default:
					spec.Type = model.PolicyGroupTypeURLTest
				}
				insertIdx := len(tpl.PolicyGroups)
				for i, existing := range tpl.PolicyGroups {
					idLower := strings.ToLower(strings.TrimSpace(existing.ID))
					catLower := strings.ToLower(strings.TrimSpace(existing.Category))
					if idLower == "ai" || idLower == "apple" || idLower == "direct" || idLower == "reject" ||
						strings.TrimSpace(existing.Name) == "AI 服务" ||
						catLower == "direct" || catLower == "reject" {
						insertIdx = i
						break
					}
				}
				updatedGroups := make([]model.PolicyGroupSpec, 0, len(tpl.PolicyGroups)+1)
				updatedGroups = append(updatedGroups, tpl.PolicyGroups[:insertIdx]...)
				updatedGroups = append(updatedGroups, spec)
				updatedGroups = append(updatedGroups, tpl.PolicyGroups[insertIdx:]...)
				tpl.PolicyGroups = updatedGroups
				input := model.UpsertDeliveryTemplateInput{
					Name:                      tpl.Name,
					RouteRuleSetID:            tpl.RouteRuleSetID,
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
					DefaultFinalAction:        tpl.DefaultFinalAction,
					DNSMode:                   tpl.DNSMode,
					DNSNameservers:            tpl.DNSNameservers,
					PolicyGroups:              tpl.PolicyGroups,
					IsDefault:                 tpl.IsDefault,
					SourceLabel:               tpl.SourceLabel,
					SourceURL:                 tpl.SourceURL,
					SourceSyncedAt:            tpl.SourceSyncedAt,
				}
				if tpl.ID != "" {
					_, err = s.templates.Update(r.Context(), scope, tpl.ID, input)
				} else {
					_, err = s.templates.Upsert(r.Context(), scope, input)
				}
				if err != nil {
					s.writeStoreError(w, r, err)
					return
				}
				policyGroupCreated = true
				resolvedGroupName = groupName
			}
		}
	}

	createdCount := 0
	updatedCount := 0
	rules := make([]routeRuleResponse, 0, len(domains))
	for _, d := range domains {
		ruleInput := model.CreateRouteRuleInput{
			Name:           buildDetectionRouteRuleName(displayName, d, multi),
			Priority:       &priority,
			RuleSetID:      ruleSetID,
			Match:          model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: d},
			TargetStrategy: targetStrategy,
			MinTrustClass:  "T4",
			Enabled:        &enabledTrue,
			SourceLabel:    "Detection Center",
		}
		if createGroup && resolvedGroupName != "" {
			ruleInput.TargetType = model.RouteTargetGroup
			ruleInput.TargetGroup = resolvedGroupName
		} else {
			ruleInput.TargetType = model.RouteTargetTag
			ruleInput.TargetTag = targetTag
		}
		rule, created, err := s.routing.UpsertByName(r.Context(), scope, ruleInput)
		if err != nil {
			switch {
			case errors.Is(err, model.ErrNotFound):
				writeAPIError(w, r, http.StatusNotFound, "not_found", "rule set not found")
			case errors.Is(err, model.ErrInvalidRouteRule):
				writeAPIError(w, r, http.StatusBadRequest, "invalid_route_rule", err.Error())
			default:
				s.writeStoreError(w, r, err)
			}
			return
		}
		if created {
			createdCount++
		} else {
			updatedCount++
		}
		rules = append(rules, toRouteRuleResponse(*rule))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"tagKey":             targetTag,
		"created":            createdCount,
		"updated":            updatedCount,
		"rules":              rules,
		"policyGroupCreated": policyGroupCreated,
		"policyGroupName":    resolvedGroupName,
	})
}
