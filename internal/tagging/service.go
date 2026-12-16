// Package tagging is the application service for the tag catalog and for
// data-driven tag rule suggestions.
//
// Suggestions are deterministic and explainable: every candidate comes from a
// condition over the tenant's own nodes and carries the number of nodes it
// currently matches. The service never writes; the caller decides whether to
// create the suggested rule and apply it.
package tagging

import (
	"context"
	"sort"
	"strings"

	"nodehub/internal/model"
	"nodehub/internal/tenancy"
)

// Repository is the persistence port for the tag catalog and node counts.
type Repository interface {
	ListUsage(ctx context.Context, scope tenancy.Scope) ([]model.TagUsage, error)
	CountryCounts(ctx context.Context, scope tenancy.Scope) (map[string]int, error)
	CountMatching(ctx context.Context, scope tenancy.Scope, condition string) (int, error)
	ListEnabledRules(ctx context.Context, scope tenancy.Scope) ([]model.TagRule, error)
}

// Service serves tag usage and suggestions.
type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service { return &Service{repo: repo} }

// Usage returns the tenant tag catalog with live node counts.
func (s *Service) Usage(ctx context.Context, scope tenancy.Scope) ([]model.TagUsage, error) {
	return s.repo.ListUsage(ctx, scope)
}

// maxSuggestions bounds the response; the UI shows the best candidates first.
const maxSuggestions = 40

// iptypeGroup maps an IP type (from probes or the IP-profile inspection) to
// the line tag it implies.
type iptypeGroup struct {
	key    model.TagKey
	ipType string
	name   string
}

var iptypeGroups = []iptypeGroup{
	{model.TagKey{Namespace: "line", Value: "residential"}, "residential", "线路识别 · 住宅 IP"},
	{model.TagKey{Namespace: "line", Value: "datacenter"}, "datacenter", "线路识别 · 机房 IP"},
	{model.TagKey{Namespace: "line", Value: "mobile"}, "mobile", "线路识别 · 移动 IP"},
}

// fraudGroup maps a fraud-score segment to a risk tag. Scores come from the
// IP-profile inspection (0..100); a missing score matches nothing.
type fraudGroup struct {
	key       model.TagKey
	condition string
	name      string
}

var fraudGroups = []fraudGroup{
	{model.TagKey{Namespace: "risk", Value: "low"}, "fraud_score:<=20", "风险分段 · 低风险 (≤20)"},
	{model.TagKey{Namespace: "risk", Value: "mid"}, "fraud_score:>20 AND fraud_score:<=60", "风险分段 · 中风险 (21-60)"},
	{model.TagKey{Namespace: "risk", Value: "high"}, "fraud_score:>60", "风险分段 · 高风险 (>60)"},
}

// Suggest returns tag rules that the current node catalog supports but the
// enabled rule set does not produce yet.
func (s *Service) Suggest(ctx context.Context, scope tenancy.Scope) ([]model.TagRuleSuggestion, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	enabled, err := s.repo.ListEnabledRules(ctx, scope)
	if err != nil {
		return nil, err
	}
	covered := make(map[string]struct{})
	for _, rule := range enabled {
		for _, key := range rule.Add {
			covered[key.String()] = struct{}{}
		}
	}

	var out []model.TagRuleSuggestion
	seen := make(map[string]struct{})
	addSuggestion := func(suggestion model.TagRuleSuggestion) {
		key := suggestion.Add[0].String()
		if _, ok := covered[key]; ok {
			return
		}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, suggestion)
	}

	countries, err := s.repo.CountryCounts(ctx, scope)
	if err != nil {
		return nil, err
	}
	for country, count := range countries {
		value := strings.ToLower(country)
		if len(value) != 2 {
			continue // only ISO-3166 alpha-2 codes become region tags
		}
		addSuggestion(model.TagRuleSuggestion{
			Name:         "地区归类 · " + country,
			Condition:    "country:" + country,
			Add:          []model.TagKey{{Namespace: "region", Value: value}},
			MatchedNodes: count,
			Reason:       "country",
		})
	}

	for _, group := range iptypeGroups {
		count, err := s.repo.CountMatching(ctx, scope, "iptype:"+group.ipType)
		if err != nil {
			return nil, err
		}
		if count == 0 {
			continue
		}
		addSuggestion(model.TagRuleSuggestion{
			Name:         group.name,
			Condition:    "iptype:" + group.ipType,
			Add:          []model.TagKey{group.key},
			MatchedNodes: count,
			Reason:       "iptype",
		})
	}

	for _, group := range fraudGroups {
		count, err := s.repo.CountMatching(ctx, scope, group.condition)
		if err != nil {
			return nil, err
		}
		if count == 0 {
			continue
		}
		addSuggestion(model.TagRuleSuggestion{
			Name:         group.name,
			Condition:    group.condition,
			Add:          []model.TagKey{group.key},
			MatchedNodes: count,
			Reason:       "fraud",
		})
	}

	// A fast-line rule is worth proposing when enough nodes already measure
	// under 150 ms and no rule classifies them.
	fast, err := s.repo.CountMatching(ctx, scope, "latency:<150")
	if err != nil {
		return nil, err
	}
	if fast > 0 {
		addSuggestion(model.TagRuleSuggestion{
			Name:         "线路识别 · 低延迟 (<150ms)",
			Condition:    "latency:<150",
			Add:          []model.TagKey{{Namespace: "line", Value: "fast"}},
			MatchedNodes: fast,
			Reason:       "latency",
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].MatchedNodes != out[j].MatchedNodes {
			return out[i].MatchedNodes > out[j].MatchedNodes
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > maxSuggestions {
		out = out[:maxSuggestions]
	}
	return out, nil
}
