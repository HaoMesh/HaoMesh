package api

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"nodehub/internal/model"
	"nodehub/internal/tenancy"
)

type policyGroupHealthStat struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Category         string   `json:"category,omitempty"`
	Type             string   `json:"type"`
	Strategy         string   `json:"strategy,omitempty"`
	NodeMode         string   `json:"nodeMode"`
	PinNodeID        string   `json:"pinNodeId,omitempty"`
	PinChainID       string   `json:"pinChainId,omitempty"`
	BoundAccount     string   `json:"boundAccount,omitempty"`
	FailClosed       bool     `json:"failClosed"`
	Status           string   `json:"status"` // "ok" | "degraded" | "fail_closed_reject" | "empty" | "direct" | "reject"
	RuleCount        int      `json:"ruleCount"`
	TotalMatched     int      `json:"totalMatched"`
	HealthyCount     int      `json:"healthyCount"`
	RiskBlockedCount int      `json:"riskBlockedCount"`
	SampleNodes      []string `json:"sampleNodes"`
}

type routingAnalyticsResponse struct {
	TemplateID               string                  `json:"templateId,omitempty"`
	TemplateName             string                  `json:"templateName,omitempty"`
	TotalGroups              int                     `json:"totalGroups"`
	HealthyGroups            int                     `json:"healthyGroups"`
	DegradedGroups           int                     `json:"degradedGroups"`
	FailClosedTriggeredCount int                     `json:"failClosedTriggeredCount"`
	TotalEnabledNodes        int                     `json:"totalEnabledNodes"`
	RiskBlockedNodes         int                     `json:"riskBlockedNodes"`
	TotalRules               int                     `json:"totalRules"`
	EnabledRules             int                     `json:"enabledRules"`
	TotalPools               int                     `json:"totalPools"`
	ActivePools              int                     `json:"activePools"`
	TotalShareAccesses       int64                   `json:"totalShareAccesses"`
	Groups                   []policyGroupHealthStat `json:"groups"`
	GeneratedAt              string                  `json:"generatedAt"`
}

func (s *Server) handleRoutingAnalytics(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	templateID := strings.TrimSpace(r.URL.Query().Get("templateId"))
	resp, err := s.buildRoutingAnalytics(r.Context(), scope, templateID)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) buildRoutingAnalytics(ctx context.Context, scope tenancy.Scope, templateID string) (routingAnalyticsResponse, error) {
	templates, err := s.templates.List(ctx, scope)
	if err != nil {
		return routingAnalyticsResponse{}, err
	}
	var activeTpl *model.DeliveryTemplate
	for i := range templates {
		if templateID != "" && templates[i].ID == templateID {
			activeTpl = &templates[i]
			break
		}
		if templateID == "" && templates[i].IsDefault {
			activeTpl = &templates[i]
			break
		}
	}
	if activeTpl == nil && len(templates) > 0 {
		activeTpl = &templates[0]
	}

	rules, err := s.routing.List(ctx, scope)
	if err != nil {
		return routingAnalyticsResponse{}, err
	}
	nodesRes, err := s.catalog.SearchNodes(ctx, scope, model.NodeSearchInput{Limit: 1000})
	if err != nil {
		return routingAnalyticsResponse{}, err
	}

	allNodes := nodesRes.Nodes
	enabledNodes := make([]model.Node, 0, len(allNodes))
	riskBlockedTotal := 0
	for _, n := range allNodes {
		if !n.Enabled {
			continue
		}
		if hasNodeTag(n.Tags, "flag:blocked") {
			continue
		}
		if hasNodeTag(n.Tags, "flag:risk_blocked") {
			riskBlockedTotal++
		}
		enabledNodes = append(enabledNodes, n)
	}

	enabledRuleCount := 0
	rulesByGroup := make(map[string]int)
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		enabledRuleCount++
		if r.TargetGroup != "" {
			rulesByGroup[strings.ToLower(strings.TrimSpace(r.TargetGroup))]++
		}
		if r.TargetTag != "" {
			// Match rules pointing directly via tag slug too
			rulesByGroup[strings.ToLower(strings.TrimSpace(r.TargetTag))]++
		}
	}

	var totalPools, activePools int
	if pools, poolErr := s.pools.List(ctx, scope); poolErr == nil {
		totalPools = len(pools)
		for _, p := range pools {
			if p.Enabled {
				activePools++
			}
		}
	}

	var totalShareAccesses int64
	if shares, shareErr := s.shares.List(ctx, scope); shareErr == nil {
		for _, sh := range shares {
			totalShareAccesses += sh.AccessCount
		}
	}

	resp := routingAnalyticsResponse{
		TotalEnabledNodes:  len(enabledNodes),
		RiskBlockedNodes:   riskBlockedTotal,
		TotalRules:         len(rules),
		EnabledRules:       enabledRuleCount,
		TotalPools:         totalPools,
		ActivePools:        activePools,
		TotalShareAccesses: totalShareAccesses,
		Groups:             make([]policyGroupHealthStat, 0),
		GeneratedAt:        time.Now().UTC().Format(time.RFC3339),
	}

	var pgList []model.PolicyGroupSpec
	if activeTpl != nil {
		resp.TemplateID = activeTpl.ID
		resp.TemplateName = activeTpl.Name
		pgList = activeTpl.PolicyGroups
	}

	var chainMap map[string]model.Chain
	if s.chains != nil {
		if list, chErr := s.chains.List(ctx, scope); chErr == nil {
			chainMap = make(map[string]model.Chain, len(list))
			for _, ch := range list {
				chainMap[ch.ID] = ch
			}
		}
	}

	for _, pg := range pgList {
		stat := evaluatePolicyGroupStat(pg, enabledNodes, chainMap, rulesByGroup)
		resp.Groups = append(resp.Groups, stat)
		resp.TotalGroups++
		switch stat.Status {
		case "ok", "direct", "reject":
			resp.HealthyGroups++
		case "degraded":
			resp.DegradedGroups++
		case "fail_closed_reject":
			resp.FailClosedTriggeredCount++
			resp.DegradedGroups++
		case "empty":
			resp.DegradedGroups++
		}
	}

	return resp, nil
}

func evaluatePolicyGroupStat(pg model.PolicyGroupSpec, nodes []model.Node, chains map[string]model.Chain, rulesByGroup map[string]int) policyGroupHealthStat {
	stat := policyGroupHealthStat{
		ID:           pg.ID,
		Name:         pg.Name,
		Category:     pg.Category,
		Type:         pg.Type,
		Strategy:     pg.Strategy,
		NodeMode:     pg.NodeMode,
		PinNodeID:    pg.PinNodeID,
		PinChainID:   pg.PinChainID,
		BoundAccount: pg.BoundAccount,
		FailClosed:   pg.IsFailClosed(),
		RuleCount:    rulesByGroup[strings.ToLower(strings.TrimSpace(pg.Name))],
		SampleNodes:  []string{},
	}

	if pinnedChain := strings.TrimSpace(pg.PinChainID); pinnedChain != "" {
		if ch, ok := chains[pinnedChain]; ok {
			stat.TotalMatched = 1
			stat.HealthyCount = 1
			stat.Status = "ok"
			stat.SampleNodes = []string{"Chain · " + ch.Name}
		} else {
			stat.Status = "fail_closed_reject"
		}
		return stat
	}

	if pg.NodeMode == model.PolicyNodeModeGroups && len(pg.GroupRefs) > 0 {
		first := strings.ToUpper(strings.TrimSpace(pg.GroupRefs[0]))
		if first == "DIRECT" {
			stat.Status = "direct"
			return stat
		}
		if first == "REJECT" {
			stat.Status = "reject"
			return stat
		}
	}

	var matched []model.Node
	if pinned := strings.TrimSpace(pg.PinNodeID); pinned != "" {
		for _, n := range nodes {
			if n.ID == pinned {
				matched = append(matched, n)
				break
			}
		}
	} else {
		switch pg.NodeMode {
		case model.PolicyNodeModeTag:
			want := make([]string, 0, len(pg.MatchTags))
			for _, t := range pg.MatchTags {
				if trimmed := strings.ToLower(strings.TrimSpace(t)); trimmed != "" {
					want = append(want, trimmed)
				}
			}
			for _, n := range nodes {
				if len(want) == 0 {
					continue
				}
				if pg.MatchAllTags {
					all := true
					for _, w := range want {
						if !hasNodeTag(n.Tags, w) {
							all = false
							break
						}
					}
					if all {
						matched = append(matched, n)
					}
				} else {
					for _, w := range want {
						if hasNodeTag(n.Tags, w) {
							matched = append(matched, n)
							break
						}
					}
				}
			}
		case model.PolicyNodeModeRegex:
			var incRe, excRe *regexp.Regexp
			if s := strings.TrimSpace(pg.FilterRegex); s != "" {
				incRe, _ = regexp.Compile("(?i)" + s)
			}
			if s := strings.TrimSpace(pg.ExcludeRegex); s != "" {
				excRe, _ = regexp.Compile("(?i)" + s)
			}
			for _, n := range nodes {
				label := nodeStatDisplayName(n) + " " + n.LastCountry
				if excRe != nil && excRe.MatchString(label) {
					continue
				}
				if incRe != nil && !incRe.MatchString(label) {
					continue
				}
				matched = append(matched, n)
			}
		case model.PolicyNodeModeManual:
			idSet := make(map[string]bool, len(pg.NodeIDs))
			for _, id := range pg.NodeIDs {
				idSet[strings.TrimSpace(id)] = true
			}
			for _, n := range nodes {
				if idSet[n.ID] {
					matched = append(matched, n)
				}
			}
		default:
			// groups / chain dynamic references
			matched = nodes
		}
	}

	stat.TotalMatched = len(matched)
	for _, n := range matched {
		if hasNodeTag(n.Tags, "flag:risk_blocked") {
			stat.RiskBlockedCount++
			continue
		}
		if n.LastProbeOK != nil && !*n.LastProbeOK {
			continue
		}
		stat.HealthyCount++
		if len(stat.SampleNodes) < 3 {
			stat.SampleNodes = append(stat.SampleNodes, nodeStatDisplayName(n))
		}
	}

	switch {
	case stat.HealthyCount == 0 && stat.FailClosed:
		stat.Status = "fail_closed_reject"
	case stat.HealthyCount == 0:
		stat.Status = "empty"
	case stat.RiskBlockedCount > 0 || stat.HealthyCount*2 < stat.TotalMatched:
		stat.Status = "degraded"
	default:
		stat.Status = "ok"
	}
	return stat
}

func hasNodeTag(tags []string, target string) bool {
	target = strings.ToLower(strings.TrimSpace(target))
	for _, t := range tags {
		if strings.ToLower(strings.TrimSpace(t)) == target {
			return true
		}
	}
	return false
}

func nodeStatDisplayName(n model.Node) string {
	if n.Note != nil && strings.TrimSpace(*n.Note) != "" {
		return strings.TrimSpace(*n.Note)
	}
	if n.Alias != nil && strings.TrimSpace(*n.Alias) != "" {
		return strings.TrimSpace(*n.Alias)
	}
	if strings.TrimSpace(n.DisplayName) != "" {
		return strings.TrimSpace(n.DisplayName)
	}
	return n.ID
}
