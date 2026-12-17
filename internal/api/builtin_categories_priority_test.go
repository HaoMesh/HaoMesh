package api

import (
	"strings"
	"testing"

	"haomesh/internal/model"
)

// ruleFor reports the winning rule for a domain, mirroring the gateway's
// first-match-wins evaluation: lowest priority number first.
func winningGroup(rules []model.CreateRouteRuleInput, domain string) (string, int, bool) {
	best := -1
	var group string
	var priority int
	for _, rule := range rules {
		if rule.Enabled == nil || !*rule.Enabled {
			continue
		}
		if rule.Match.Type != model.RouteMatchDomainSuffix && rule.Match.Type != model.RouteMatchDomain {
			continue
		}
		if !strings.HasSuffix(domain, rule.Match.Value) {
			continue
		}
		if best == -1 || *rule.Priority < priority {
			best = 0
			priority = *rule.Priority
			group = rule.TargetGroup
		}
	}
	return group, priority, best != -1
}

func TestDomesticMediaRoutesDirect(t *testing.T) {
	rules := builtinCategoryRules()
	for _, domain := range []string{
		"v.qq.com", "y.qq.com", "iqiyi.com", "youku.com",
		"mgtv.com", "music.163.com", "bilibili.com",
	} {
		group, priority, ok := winningGroup(rules, domain)
		if ok {
			t.Errorf("%s is matched by an explicit rule (%q, priority %d); geosite:cn already routes it direct",
				domain, group, priority)
		}
	}
}

func TestDomesticCatalogueHasNoPerBrandDuplicates(t *testing.T) {
	for _, rule := range builtinCategoryRules() {
		if rule.TargetGroup != "国内直连" {
			continue
		}
		if rule.Match.Type != model.RouteMatchGeoSite {
			continue
		}
		// Broad geosite categories carry their own meaning: cn and private are
		// the catch-alls, and category-* names a whole class (banks, schools,
		// speed tests) that geosite:cn does not distinguish.
		if strings.HasPrefix(rule.Match.Value, "category-") {
			continue
		}
		switch rule.Match.Value {
		case "cn", "private", "apple-cn", "microsoft":
		default:
			t.Errorf("rule %q duplicates geosite:cn for a single brand (%s)", rule.Name, rule.Match.Value)
		}
	}
}

func TestStreamingDoesNotCaptureShopping(t *testing.T) {
	rules := builtinCategoryRules()
	if group, _, ok := winningGroup(rules, "www.amazon.com"); ok && group == "流媒体" {
		t.Errorf("amazon.com routed to streaming; it is a shopping site")
	}
}

// TestPrioritiesAreUnique keeps two rules from sharing a priority: evaluation
// is first-match-wins, so a collision makes the winner depend on row order.
func TestPrioritiesAreUnique(t *testing.T) {
	seen := make(map[int]string)
	for _, rule := range builtinCategoryRules() {
		if rule.Enabled == nil || !*rule.Enabled {
			continue
		}
		p := *rule.Priority
		if prev, ok := seen[p]; ok {
			t.Errorf("priority %d shared by %q and %q", p, prev, rule.Name)
		}
		seen[p] = rule.Name
	}
}

// TestCatalogueNamesAreUnique keeps CreateBatch from silently dropping a rule
// on the name conflict it tolerates.
func TestCatalogueNamesAreUnique(t *testing.T) {
	seen := make(map[string]bool)
	for _, rule := range builtinCategoryRules() {
		if seen[rule.Name] {
			t.Errorf("duplicate rule name %q", rule.Name)
		}
		seen[rule.Name] = true
	}
}
