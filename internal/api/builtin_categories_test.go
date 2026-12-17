package api

import "testing"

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
