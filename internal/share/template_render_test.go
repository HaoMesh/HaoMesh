package share

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"haomesh/internal/domain"
	"haomesh/internal/store"
)

func TestDetectClientFormat(t *testing.T) {
	cases := []struct {
		ua   string
		want string
	}{
		{"Surge/5.8.0 CFNetwork/1410.0.3", store.ShareFormatSurge},
		{"Surge Mac/2450", store.ShareFormatSurge},
		{"clash-verge/v1.7.7", store.ShareFormatClash},
		{"Mihomo/1.18.0", store.ShareFormatClash},
		{"Stash/2.6.0", store.ShareFormatClash},
		{"SFA/1.9.0 (sing-box)", store.ShareFormatSingBox},
		{"sing-box 1.10.0", store.ShareFormatSingBox},
		{"HiddifyNext/2.0.5", store.ShareFormatSingBox},
		{"Loon/3.2.1", store.ShareFormatLoon},
		{"Quantumult X/1.0", store.ShareFormatQuantumultX},
		{"Egern/1.0", store.ShareFormatEgern},
		{"Shadowrocket/2100", store.ShareFormatV2ray},
		{"v2rayN/6.50", store.ShareFormatV2ray},
		{"curl/8.7.1", store.ShareFormatClash},
		{"", store.ShareFormatClash},
	}
	for _, tc := range cases {
		if got := DetectClientFormat(tc.ua); got != tc.want {
			t.Errorf("DetectClientFormat(%q) = %q, want %q", tc.ua, got, tc.want)
		}
	}
}

func TestResolveEffectiveFormat(t *testing.T) {
	got, err := ResolveEffectiveFormat(store.ShareFormatAuto, "surge", "Clash/1.0")
	if err != nil || got != store.ShareFormatSurge {
		t.Fatalf("explicit override got (%q, %v), want (surge, nil)", got, err)
	}
	got, err = ResolveEffectiveFormat(store.ShareFormatAuto, "", "Surge/5.8")
	if err != nil || got != store.ShareFormatSurge {
		t.Fatalf("auto UA got (%q, %v), want (surge, nil)", got, err)
	}
	got, err = ResolveEffectiveFormat(store.ShareFormatSingBox, "", "Surge/5.8")
	if err != nil || got != store.ShareFormatSingBox {
		t.Fatalf("fixed format got (%q, %v), want (singbox, nil)", got, err)
	}
	if _, err := ResolveEffectiveFormat(store.ShareFormatAuto, "invalid-fmt", ""); err == nil {
		t.Fatalf("expected error for invalid format override")
	}
}

func TestRenderNodesWithTemplate_SharedRoutingRulesAcrossClients(t *testing.T) {
	svc := &Service{}
	nodes := []RenderNode{
		{
			ID:          "n1",
			DisplayName: "HK-Edge-01",
			Node: &domain.Node{
				Protocol: "ss",
				Server:   "hk.example.com",
				Port:     8388,
				Method:   "aes-256-gcm",
				Password: "secret",
			},
		},
		{
			ID:          "n2",
			DisplayName: "JP-Tokyo-01",
			Node: &domain.Node{
				Protocol: "trojan",
				Server:   "jp.example.com",
				Port:     443,
				Password: "trojan-pass",
				Security: domain.Security{Type: "tls", SNI: "jp.example.com"},
			},
		},
		{
			ID:          "n3",
			DisplayName: "剩余流量: 99GB",
			Node: &domain.Node{
				Protocol: "ss",
				Server:   "info.example.com",
				Port:     8388,
				Method:   "aes-256-gcm",
				Password: "info",
			},
		},
	}

	tmpl := store.DefaultDeliveryTemplate("tenant-1")
	tmpl.ProxyGroupName = "MyProxy"
	tmpl.AutoGroupName = "FastAuto"
	tmpl.IncludeSharedRoutingRules = true
	tmpl.EnableRegionGroups = true
	tmpl.AntiDNSLeak = true
	tmpl.ExcludeRegex = store.DefaultExcludeRegex

	rules := []store.RouteRule{
		{
			Name:       "OpenAI",
			Enabled:    true,
			Match:      store.RouteMatch{Type: store.RouteMatchDomainSuffix, Value: "openai.com"},
			TargetType: store.RouteTargetPool,
		},
		{
			Name:       "China Direct",
			Enabled:    true,
			Match:      store.RouteMatch{Type: store.RouteMatchGeoIP, Value: "CN"},
			TargetType: store.RouteTargetDirect,
		},
		{
			Name:       "Block Ads",
			Enabled:    true,
			Match:      store.RouteMatch{Type: store.RouteMatchDomain, Value: "ads.example.com"},
			TargetType: store.RouteTargetReject,
		},
	}

	filtered := filterNodesByRegex(nodes, tmpl.ExcludeRegex, tmpl.IncludeRegex)
	scope := store.TenantScope{TenantID: "tenant-1"}

	t.Run("clash", func(t *testing.T) {
		doc, err := svc.renderNodesWithTemplate(context.Background(), scope, store.ShareFormatClash, filtered, nil, 100, nil, &tmpl, rules)
		if err != nil {
			t.Fatalf("clash render failed: %v", err)
		}
		text := string(doc.Content)
		for _, want := range []string{
			"MyProxy",
			"FastAuto",
			"name: HK",
			"name: JP",
			"respect-rules: true",
			"DOMAIN-SUFFIX,openai.com,MyProxy",
			"GEOIP,CN,DIRECT",
			"DOMAIN,ads.example.com,REJECT",
			"MATCH,MyProxy",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("clash output missing %q:\n%s", want, text)
			}
		}
		if strings.Contains(text, "剩余流量") {
			t.Errorf("clash output should have excluded airport info node via excludeRegex")
		}
	})

	t.Run("surge", func(t *testing.T) {
		doc, err := svc.renderNodesWithTemplate(context.Background(), scope, store.ShareFormatSurge, filtered, nil, 100, nil, &tmpl, rules)
		if err != nil {
			t.Fatalf("surge render failed: %v", err)
		}
		text := string(doc.Content)
		for _, want := range []string{
			"[General]",
			"encrypted-dns-server =",
			"[Proxy]",
			"[Proxy Group]",
			"MyProxy = select",
			"FastAuto = url-test",
			"HK = url-test",
			"JP = url-test",
			"[Rule]",
			"DOMAIN-SUFFIX,openai.com,MyProxy",
			"GEOIP,CN,DIRECT",
			"DOMAIN,ads.example.com,REJECT",
			"FINAL,MyProxy",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("surge output missing %q:\n%s", want, text)
			}
		}
		if strings.Contains(text, "剩余流量") {
			t.Errorf("surge output should have excluded airport info node via excludeRegex")
		}
	})

	t.Run("singbox", func(t *testing.T) {
		doc, err := svc.renderNodesWithTemplate(context.Background(), scope, store.ShareFormatSingBox, filtered, nil, 100, nil, &tmpl, rules)
		if err != nil {
			t.Fatalf("singbox render failed: %v", err)
		}
		var parsed map[string]any
		if err := json.Unmarshal(doc.Content, &parsed); err != nil {
			t.Fatalf("singbox output invalid json: %v\n%s", err, string(doc.Content))
		}
		text := string(doc.Content)
		for _, want := range []string{
			`"tag": "MyProxy"`,
			`"tag": "FastAuto"`,
			`"tag": "HK"`,
			`"tag": "JP"`,
			`"detour": "MyProxy"`,
			`"openai.com"`,
			`"ads.example.com"`,
			`"final": "MyProxy"`,
		} {
			if !strings.Contains(text, want) {
				t.Errorf("singbox output missing %q:\n%s", want, text)
			}
		}
		if strings.Contains(text, "剩余流量") {
			t.Errorf("singbox output should have excluded airport info node via excludeRegex")
		}
	})
}

func TestRenderNodesWithTemplate_PolicyGroupsAndGroupRouteTargets(t *testing.T) {
	svc := &Service{}
	nodes := []RenderNode{
		{
			ID:          "n-hk",
			DisplayName: "HK-IPLC-01",
			Country:     "HK",
			Tags:        []string{"region:hk", "line:iplc", "role:relay", "cap:streaming"},
			Node: &domain.Node{
				Protocol: "ss",
				Server:   "hk.example.com",
				Port:     8388,
				Method:   "aes-256-gcm",
				Password: "secret",
			},
		},
		{
			ID:          "n-us",
			DisplayName: "US-Home-01",
			Country:     "US",
			Tags:        []string{"region:us", "line:residential", "role:landing", "cap:ai", "cap:streaming"},
			Node: &domain.Node{
				Protocol: "trojan",
				Server:   "us.example.com",
				Port:     443,
				Password: "pass",
				Security: domain.Security{Type: "tls", SNI: "us.example.com"},
			},
		},
	}

	tmpl := store.DefaultDeliveryTemplate("tenant-1")
	tmpl.PolicyGroups = []store.PolicyGroupSpec{
		{
			ID:             "ai",
			Name:           "AI 服务",
			Category:       "ai",
			Type:           store.PolicyGroupTypeSelect,
			NodeMode:       store.PolicyNodeModeTag,
			GroupRefs:      []string{"US"},
			MatchTags:      []string{"cap:ai"},
			FallbackTarget: "PROXY",
		},
		{
			ID:             "lb",
			Name:           "均衡池",
			Category:       "custom",
			Type:           store.PolicyGroupTypeLoadBalance,
			Strategy:       store.PolicyLBStrategyConsistentHashing,
			NodeMode:       store.PolicyNodeModeRegex,
			FilterRegex:    "US|HK",
			FallbackTarget: "PROXY",
		},
		{
			ID:             "empty-safe",
			Name:           "空匹配兜底",
			Category:       "custom",
			Type:           store.PolicyGroupTypeURLTest,
			NodeMode:       store.PolicyNodeModeTag,
			MatchTags:      []string{"nonexistent:tag"},
			FallbackTarget: "PROXY",
		},
	}

	rules := []store.RouteRule{
		{
			Name:        "ChatGPT -> AI Group",
			Enabled:     true,
			Match:       store.RouteMatch{Type: store.RouteMatchDomainSuffix, Value: "chatgpt.com"},
			TargetType:  store.RouteTargetGroup,
			TargetGroup: "AI 服务",
		},
		{
			Name:        "Ads fallback when group absent",
			Enabled:     true,
			Match:       store.RouteMatch{Type: store.RouteMatchGeoSite, Value: "category-ads-all"},
			TargetType:  store.RouteTargetGroup,
			TargetGroup: "广告拦截",
		},
	}

	scope := store.TenantScope{TenantID: "tenant-1"}

	clashDoc, err := svc.renderNodesWithTemplate(context.Background(), scope, store.ShareFormatClash, nodes, nil, 100, nil, &tmpl, rules)
	if err != nil {
		t.Fatalf("clash render failed: %v", err)
	}
	clashText := string(clashDoc.Content)
	for _, want := range []string{
		"name: AI 服务",
		"US-Home-01",
		"name: 均衡池",
		"type: load-balance",
		"strategy: consistent-hashing",
		"name: 空匹配兜底",
		"DOMAIN-SUFFIX,chatgpt.com,AI 服务",
		"GEOSITE,category-ads-all,REJECT",
	} {
		if !strings.Contains(clashText, want) {
			t.Errorf("clash policy group output missing %q:\n%s", want, clashText)
		}
	}
	if strings.Contains(clashText, "name: 空匹配兜底\n    proxies:\n      - DIRECT") {
		t.Errorf("empty policy group leaked to DIRECT:\n%s", clashText)
	}

	sbDoc, err := svc.renderNodesWithTemplate(context.Background(), scope, store.ShareFormatSingBox, nodes, nil, 100, nil, &tmpl, rules)
	if err != nil {
		t.Fatalf("singbox render failed: %v", err)
	}
	sbText := string(sbDoc.Content)
	for _, want := range []string{
		`"tag": "AI 服务"`,
		`"outbound": "AI 服务"`,
		`"outbound": "block"`,
	} {
		if !strings.Contains(sbText, want) {
			t.Errorf("singbox policy group output missing %q:\n%s", want, sbText)
		}
	}

	surgeDoc, err := svc.renderNodesWithTemplate(context.Background(), scope, store.ShareFormatSurge, nodes, nil, 100, nil, &tmpl, rules)
	if err != nil {
		t.Fatalf("surge render failed: %v", err)
	}
	surgeText := string(surgeDoc.Content)
	for _, want := range []string{
		"AI 服务 = select, US, US-Home-01",
		"均衡池 = load-balance",
		"DOMAIN-SUFFIX,chatgpt.com,AI 服务",
	} {
		if !strings.Contains(surgeText, want) {
			t.Errorf("surge policy group output missing %q:\n%s", want, surgeText)
		}
	}
}

func TestRenderRouteTargetTagStickyStrategy(t *testing.T) {
	svc := NewService(Deps{})
	nodes := []RenderNode{
		{
			ID:          "n-grok-1",
			DisplayName: "US-Grok-1",
			Country:     "US",
			Tags:        []string{"cap:grok"},
			Node: &domain.Node{
				Protocol: "trojan",
				Server:   "grok1.example.com",
				Port:     443,
				Password: "pass",
				Security: domain.Security{Type: "tls", SNI: "grok1.example.com"},
			},
		},
		{
			ID:          "n-grok-2",
			DisplayName: "JP-Grok-2",
			Country:     "JP",
			Tags:        []string{"cap:grok"},
			Node: &domain.Node{
				Protocol: "trojan",
				Server:   "grok2.example.com",
				Port:     443,
				Password: "pass",
				Security: domain.Security{Type: "tls", SNI: "grok2.example.com"},
			},
		},
	}
	tmpl := store.DefaultDeliveryTemplate("tenant-1")
	rules := []store.RouteRule{
		{
			ID:             "r-grok-sticky",
			Name:           "Grok Sticky",
			Enabled:        true,
			Match:          store.RouteMatch{Type: store.RouteMatchDomainSuffix, Value: "x.ai"},
			TargetType:     store.RouteTargetTag,
			TargetTag:      "cap:grok",
			TargetStrategy: "sticky-sessions",
		},
		{
			ID:             "r-grok-urltest",
			Name:           "Grok URLTest",
			Enabled:        true,
			Match:          store.RouteMatch{Type: store.RouteMatchDomainSuffix, Value: "grok.com"},
			TargetType:     store.RouteTargetTag,
			TargetTag:      "cap:grok",
			TargetStrategy: "url-test",
		},
	}
	scope := store.TenantScope{TenantID: "tenant-1"}

	clashDoc, err := svc.renderNodesWithTemplate(context.Background(), scope, store.ShareFormatClash, nodes, nil, 100, nil, &tmpl, rules)
	if err != nil {
		t.Fatalf("clash render failed: %v", err)
	}
	clashText := string(clashDoc.Content)
	for _, want := range []string{
		"name: TAG · cap:grok",
		"type: load-balance",
		"strategy: sticky-sessions",
		"DOMAIN-SUFFIX,x.ai,TAG · cap:grok",
		"name: TAG · cap:grok-2",
		"type: url-test",
		"DOMAIN-SUFFIX,grok.com,TAG · cap:grok-2",
	} {
		if !strings.Contains(clashText, want) {
			t.Errorf("clash sticky tag output missing %q:\n%s", want, clashText)
		}
	}

	surgeDoc, err := svc.renderNodesWithTemplate(context.Background(), scope, store.ShareFormatSurge, nodes, nil, 100, nil, &tmpl, rules)
	if err != nil {
		t.Fatalf("surge render failed: %v", err)
	}
	surgeText := string(surgeDoc.Content)
	for _, want := range []string{
		"TAG · cap:grok = load-balance, JP-Grok-2, US-Grok-1",
		"persistent=true",
		"TAG · cap:grok-2 = url-test, JP-Grok-2, US-Grok-1",
		"DOMAIN-SUFFIX,x.ai,TAG · cap:grok",
		"DOMAIN-SUFFIX,grok.com,TAG · cap:grok-2",
	} {
		if !strings.Contains(surgeText, want) {
			t.Errorf("surge sticky tag output missing %q:\n%s", want, surgeText)
		}
	}
}

func TestRenderFailClosedStrictReject(t *testing.T) {
	svc := NewService(Deps{})
	// Only a generic HK node is present; none support cap:claude or cap:grok.
	nodes := []RenderNode{
		{
			ID:          "n-hk-1",
			DisplayName: "HK-Generic-01",
			Country:     "HK",
			Tags:        []string{"region:hk"},
			Node: &domain.Node{
				Protocol: "trojan",
				Server:   "hk1.example.com",
				Port:     443,
				Password: "pass",
				Security: domain.Security{Type: "tls", SNI: "hk1.example.com"},
			},
		},
	}

	tmpl := store.DefaultDeliveryTemplate("tenant-1")
	rules := []store.RouteRule{
		{
			ID:          "r-claude",
			Name:        "Claude Strict Group",
			Enabled:     true,
			Match:       store.RouteMatch{Type: store.RouteMatchDomainSuffix, Value: "claude.ai"},
			TargetType:  store.RouteTargetGroup,
			TargetGroup: "Claude",
		},
		{
			ID:         "r-grok-tag",
			Name:       "Grok Strict Tag",
			Enabled:    true,
			Match:      store.RouteMatch{Type: store.RouteMatchDomainSuffix, Value: "x.ai"},
			TargetType: store.RouteTargetTag,
			TargetTag:  "cap:grok",
		},
	}
	scope := store.TenantScope{TenantID: "tenant-1"}

	clashDoc, err := svc.renderNodesWithTemplate(context.Background(), scope, store.ShareFormatClash, nodes, nil, 100, nil, &tmpl, rules)
	if err != nil {
		t.Fatalf("clash render failed: %v", err)
	}
	clashText := string(clashDoc.Content)
	for _, want := range []string{
		"DOMAIN-SUFFIX,claude.ai,REJECT",
		"DOMAIN-SUFFIX,x.ai,REJECT",
	} {
		if !strings.Contains(clashText, want) {
			t.Errorf("clash fail-closed output missing %q:\n%s", want, clashText)
		}
	}
	if strings.Contains(clashText, "DOMAIN-SUFFIX,claude.ai,PROXY") || strings.Contains(clashText, "DOMAIN-SUFFIX,x.ai,PROXY") {
		t.Errorf("fail-closed rules leaked to PROXY:\n%s", clashText)
	}

	sbDoc, err := svc.renderNodesWithTemplate(context.Background(), scope, store.ShareFormatSingBox, nodes, nil, 100, nil, &tmpl, rules)
	if err != nil {
		t.Fatalf("singbox render failed: %v", err)
	}
	sbText := string(sbDoc.Content)
	if strings.Count(sbText, `"outbound": "block"`) < 2 {
		t.Errorf("singbox fail-closed output did not map both strict rules to block:\n%s", sbText)
	}

	surgeDoc, err := svc.renderNodesWithTemplate(context.Background(), scope, store.ShareFormatSurge, nodes, nil, 100, nil, &tmpl, rules)
	if err != nil {
		t.Fatalf("surge render failed: %v", err)
	}
	surgeText := string(surgeDoc.Content)
	for _, want := range []string{
		"Claude = select, REJECT",
		"DOMAIN-SUFFIX,claude.ai,REJECT",
		"DOMAIN-SUFFIX,x.ai,REJECT",
	} {
		if !strings.Contains(surgeText, want) {
			t.Errorf("surge fail-closed output missing %q:\n%s", want, surgeText)
		}
	}
}

func TestRenderPinnedAccountExitKillSwitch(t *testing.T) {
	svc := &Service{}
	nodes := []RenderNode{
		{
			ID:          "node-us-clean",
			DisplayName: "US Clean Dedicated",
			Country:     "US",
			Tags:        []string{"cap:claude"},
			Node: &domain.Node{
				Protocol: "trojan",
				Server:   "us-clean.example.com",
				Port:     443,
				Password: "pass",
				Security: domain.Security{Type: "tls", SNI: "us-clean.example.com"},
			},
		},
		{
			ID:          "node-hk-backup",
			DisplayName: "HK Fallback",
			Country:     "HK",
			Node: &domain.Node{
				Protocol: "trojan",
				Server:   "hk.example.com",
				Port:     443,
				Password: "pass",
				Security: domain.Security{Type: "tls", SNI: "hk.example.com"},
			},
		},
	}

	tmpl := store.DefaultDeliveryTemplate("tenant-1")
	tmpl.PolicyGroups = []store.PolicyGroupSpec{
		{
			ID:           "claude-pinned",
			Name:         "Claude Dedicated",
			Category:     "ai",
			Type:         store.PolicyGroupTypeLoadBalance,
			NodeMode:     store.PolicyNodeModeTag,
			MatchTags:    []string{"cap:claude"},
			PinNodeID:    "node-us-clean",
			BoundAccount: "claude-ent-01",
		},
	}
	rules := []store.RouteRule{
		{
			Name:        "Claude Rule",
			Enabled:     true,
			Match:       store.RouteMatch{Type: store.RouteMatchDomainSuffix, Value: "claude.ai"},
			TargetType:  store.RouteTargetGroup,
			TargetGroup: "Claude Dedicated",
		},
	}
	scope := store.TenantScope{TenantID: "tenant-1"}

	// Case 1: Pinned node is online -> locked exclusively to US Clean Dedicated (never HK Fallback)
	clashOnline, err := svc.renderNodesWithTemplate(context.Background(), scope, store.ShareFormatClash, nodes, nil, 100, nil, &tmpl, rules)
	if err != nil {
		t.Fatalf("render online failed: %v", err)
	}
	if !strings.Contains(string(clashOnline.Content), "US Clean Dedicated") {
		t.Fatalf("expected pinned node in Clash output:\n%s", string(clashOnline.Content))
	}

	// Case 2: Pinned node disappears (offline/disabled) -> strict REJECT Kill-Switch
	tmpl.PolicyGroups[0].PinNodeID = "node-offline-missing"
	clashOffline, err := svc.renderNodesWithTemplate(context.Background(), scope, store.ShareFormatClash, nodes, nil, 100, nil, &tmpl, rules)
	if err != nil {
		t.Fatalf("render offline failed: %v", err)
	}
	offlineText := string(clashOffline.Content)
	if !strings.Contains(offlineText, "DOMAIN-SUFFIX,claude.ai,REJECT") {
		t.Errorf("expected missing pinned node to kill-switch to REJECT:\n%s", offlineText)
	}
	if strings.Contains(offlineText, "HK Fallback\n") && strings.Contains(offlineText, "Claude Dedicated") {
		if strings.Contains(offlineText, "DOMAIN-SUFFIX,claude.ai,Claude Dedicated") {
			t.Errorf("pinned kill-switch leaked rule to non-REJECT group:\n%s", offlineText)
		}
	}

	// Case 3: PinChainID offline -> strict REJECT Kill-Switch
	tmpl.PolicyGroups[0].PinNodeID = ""
	tmpl.PolicyGroups[0].PinChainID = "chain-missing"
	clashChainOffline, err := svc.renderNodesWithTemplate(context.Background(), scope, store.ShareFormatClash, nodes, nil, 100, nil, &tmpl, rules)
	if err != nil {
		t.Fatalf("render offline chain failed: %v", err)
	}
	if !strings.Contains(string(clashChainOffline.Content), "DOMAIN-SUFFIX,claude.ai,REJECT") {
		t.Errorf("expected missing pinned chain to kill-switch to REJECT:\n%s", string(clashChainOffline.Content))
	}
}

func TestRenderCustomDomainDoHPolicy(t *testing.T) {
	svc := &Service{}
	nodes := []RenderNode{
		{
			ID:          "n-jp",
			DisplayName: "JP Node 01",
			Country:     "JP",
			Node: &domain.Node{
				Protocol: "trojan",
				Server:   "jp.example.com",
				Port:     443,
				Password: "pass",
				Security: domain.Security{Type: "tls", SNI: "jp.example.com"},
			},
		},
	}
	tpl := store.DefaultDeliveryTemplate("tenant-1")
	scope := store.TenantScope{TenantID: "tenant-1"}
	hosts := map[string]string{"api.example.com": "192.0.2.50"}
	resolvers := map[string]string{
		"+.linux.do": "https://edge.1molchuan.top/linuxdo",
	}

	clashDoc, err := svc.renderNodesWithTemplateAndResolvers(context.Background(), scope, store.ShareFormatClash, nodes, nil, 100, hosts, resolvers, &tpl, nil)
	if err != nil {
		t.Fatalf("clash render failed: %v", err)
	}
	clashText := string(clashDoc.Content)
	for _, want := range []string{"+.linux.do", "https://edge.1molchuan.top/linuxdo", "192.0.2.50"} {
		if !strings.Contains(clashText, want) {
			t.Errorf("clash custom DoH output missing %q:\n%s", want, clashText)
		}
	}

	sbDoc, err := svc.renderNodesWithTemplateAndResolvers(context.Background(), scope, store.ShareFormatSingBox, nodes, nil, 100, hosts, resolvers, &tpl, nil)
	if err != nil {
		t.Fatalf("singbox render failed: %v", err)
	}
	sbText := string(sbDoc.Content)
	for _, want := range []string{`"custom-doh-1"`, `"https://edge.1molchuan.top/linuxdo"`, `"linux.do"`} {
		if !strings.Contains(sbText, want) {
			t.Errorf("singbox custom DoH output missing %q:\n%s", want, sbText)
		}
	}
	if strings.Contains(sbText, `"+.linux.do"`) {
		t.Errorf("singbox domain_suffix should strip +. wildcard prefix:\n%s", sbText)
	}

	surgeDoc, err := svc.renderNodesWithTemplateAndResolvers(context.Background(), scope, store.ShareFormatSurge, nodes, nil, 100, hosts, resolvers, &tpl, nil)
	if err != nil {
		t.Fatalf("surge render failed: %v", err)
	}
	surgeText := string(surgeDoc.Content)
	for _, want := range []string{
		"linux.do = server:https://edge.1molchuan.top/linuxdo",
		"*.linux.do = server:https://edge.1molchuan.top/linuxdo",
	} {
		if !strings.Contains(surgeText, want) {
			t.Errorf("surge custom DoH output missing %q:\n%s", want, surgeText)
		}
	}
}
