package api

import (
	"testing"

	"haomesh/internal/model"
)

func TestBuiltinCategoryRulesAreUsable(t *testing.T) {
	rules := builtinCategoryRules()
	if len(rules) < 250 {
		t.Fatalf("expected a full catalogue, got %d rules", len(rules))
	}

	seen := make(map[string]string, len(rules))
	enabled := 0
	for _, rule := range rules {
		key := rule.Match.Type + "|" + rule.Match.Value
		if prev, ok := seen[key]; ok {
			t.Errorf("duplicate match %s: %q and %q", key, prev, rule.Name)
		}
		seen[key] = rule.Name

		if rule.Match.Value == "" {
			t.Errorf("rule %q has an empty match value", rule.Name)
		}
		if rule.TargetGroup == "" {
			t.Errorf("rule %q has no target group", rule.Name)
		}
		if rule.Priority == nil {
			t.Errorf("rule %q has no priority", rule.Name)
		}
		if rule.Enabled == nil {
			t.Errorf("rule %q has no enabled flag", rule.Name)
		} else if *rule.Enabled {
			enabled++
		}
	}

	if enabled < 200 {
		t.Fatalf("expected most rules enabled, got %d of %d", enabled, len(rules))
	}
}

func TestBuiltinCategoryRulesCoverKeyScenarios(t *testing.T) {
	groups := make(map[string]int)
	for _, rule := range builtinCategoryRules() {
		if rule.Enabled != nil && *rule.Enabled {
			groups[rule.TargetGroup]++
		}
	}
	for _, want := range []string{
		"广告拦截", "ChatGPT / OpenAI", "Claude", "Gemini", "Grok / xAI",
		"AI 服务", "流媒体", "电报消息", "GitHub 与开发", "金融与支付",
		"游戏低延迟", "海外购物", "Apple 服务", "国际资讯", "国内直连",
	} {
		if groups[want] == 0 {
			t.Errorf("policy group %q has no enabled rule", want)
		}
	}
}

func TestBuiltinCategoryRulesPrioritiseBlockingAndDirect(t *testing.T) {
	var adsPriority, openAIPriority, directPriority int
	for _, rule := range builtinCategoryRules() {
		if rule.Enabled == nil || !*rule.Enabled {
			continue
		}
		switch rule.TargetGroup {
		case "广告拦截":
			if adsPriority == 0 || *rule.Priority < adsPriority {
				adsPriority = *rule.Priority
			}
		case "ChatGPT / OpenAI":
			if openAIPriority == 0 || *rule.Priority < openAIPriority {
				openAIPriority = *rule.Priority
			}
		case "国内直连":
			if *rule.Priority > directPriority {
				directPriority = *rule.Priority
			}
		}
	}
	if adsPriority >= openAIPriority {
		t.Errorf("ads (%d) must be matched before AI services (%d)", adsPriority, openAIPriority)
	}
	if directPriority <= openAIPriority {
		t.Errorf("domestic direct (%d) must be matched after proxied services (%d)", directPriority, openAIPriority)
	}
}

// TestDirectExceptionsPrecedeProxyRules guards the band that must never be
// proxied: a speed test through a tunnel measures the tunnel, and a Chinese
// bank or school portal reached from abroad trips risk control.
func TestDirectExceptionsPrecedeProxyRules(t *testing.T) {
	rules := builtinCategoryRules()
	for _, name := range []string{
		"测速站点 (category-speedtest)",
		"时间同步 (category-ntp)",
		"国内银行 (category-bank-cn)",
		"国内教育 (category-education-cn)",
	} {
		rule := findByName(t, rules, name)
		if rule.TargetGroup != "国内直连" {
			t.Errorf("%s targets group %q, want 国内直连", name, rule.TargetGroup)
		}
		if got := *rule.Priority; got >= 20 {
			t.Errorf("%s priority %d, want below the 20 ad band", name, got)
		}
	}
}

// TestDomesticAIServicesStayDirect keeps providers that refuse foreign
// addresses out of the proxy groups.
func TestDomesticAIServicesStayDirect(t *testing.T) {
	rules := builtinCategoryRules()
	for _, value := range []string{"deepseek.com", "moonshot.cn", "bigmodel.cn"} {
		for _, rule := range rules {
			if rule.Match.Value != value {
				continue
			}
			if rule.TargetGroup != "国内直连" {
				t.Errorf("%s targets group %q, want 国内直连", value, rule.TargetGroup)
			}
		}
	}
}

// TestHTTPDNSIsBlocked keeps the resolver bypass from leaking the exit address.
func TestHTTPDNSIsBlocked(t *testing.T) {
	rules := builtinCategoryRules()
	rule := findByName(t, rules, "哔哩哔哩 HTTPDNS")
	if rule.TargetGroup != "广告拦截" {
		t.Errorf("HTTPDNS targets group %q, want 广告拦截", rule.TargetGroup)
	}
}

func findByName(t *testing.T, rules []model.CreateRouteRuleInput, name string) model.CreateRouteRuleInput {
	t.Helper()
	for _, rule := range rules {
		if rule.Name == name {
			return rule
		}
	}
	t.Fatalf("rule %q not found", name)
	return model.CreateRouteRuleInput{}
}
