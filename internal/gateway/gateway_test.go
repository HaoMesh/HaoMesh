package gateway

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"haomesh/internal/domain"
)

func gatewayGroupNodes(prefix string) []*domain.Node {
	return []*domain.Node{{
		Protocol: "vless",
		Server:   prefix + ".example.com",
		Port:     443,
		UUID:     "11111111-1111-1111-1111-111111111111",
		Security: domain.Security{Type: "tls", SNI: prefix + ".example.com"},
	}}
}

func TestRenderGatewayRoutes(t *testing.T) {
	data, err := RenderGateway(GatewaySpec{
		DefaultGroup: "Pool A",
		ListenAddr:   "127.0.0.1",
		ListenPort:   17890,
		Username:     "pool-user",
		Password:     "pool-password",
		Groups: []GroupSpec{
			{Name: "Pool A", Nodes: gatewayGroupNodes("a"), Strategy: StrategySelect, MinTrustClass: "T1"},
			{Name: "Pool B", Nodes: gatewayGroupNodes("b"), Strategy: StrategyURLTest, MinTrustClass: "T0"},
		},
		Routes: []RouteSpec{
			{MatchType: "domain_suffix", Value: "bank.example", TargetType: "pool", TargetGroup: "Pool B", MinTrustClass: "T1"},
			{MatchType: "ip_cidr", Value: "10.0.0.0/8", TargetType: "reject"},
			{MatchType: "port", Value: "25", TargetType: "direct"},
			{MatchType: "geoip", Value: "CN", TargetType: "direct"},
			{MatchType: "geosite", Value: "category-ads", TargetType: "reject"},
			{MatchType: "source", Value: "192.0.2.0/24", TargetType: "direct"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Authentication []string           `yaml:"authentication"`
		Groups         []mihomoProxyGroup `yaml:"proxy-groups"`
		Rules          []string           `yaml:"rules"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Authentication) != 1 || doc.Authentication[0] != "pool-user:pool-password" {
		t.Fatalf("authentication = %v", doc.Authentication)
	}
	if len(doc.Groups) != 2 {
		t.Fatalf("groups = %d", len(doc.Groups))
	}
	wantRules := []string{
		"DOMAIN-SUFFIX,bank.example,Pool B",
		"IP-CIDR,10.0.0.0/8,REJECT,no-resolve",
		"DST-PORT,25,DIRECT",
		"GEOIP,CN,DIRECT",
		"GEOSITE,category-ads,REJECT",
		"SRC-IP-CIDR,192.0.2.0/24,DIRECT",
		"MATCH,Pool A",
	}
	if strings.Join(doc.Rules, "|") != strings.Join(wantRules, "|") {
		t.Fatalf("rules = %v, want %v", doc.Rules, wantRules)
	}
}

func TestRenderGatewayTrustMismatch(t *testing.T) {
	_, err := RenderGateway(GatewaySpec{
		DefaultGroup: "Pool A",
		ListenAddr:   "127.0.0.1",
		ListenPort:   17890,
		Username:     "u",
		Password:     "p",
		Groups: []GroupSpec{
			{Name: "Pool A", Nodes: gatewayGroupNodes("a"), Strategy: StrategySelect, MinTrustClass: "T4"},
		},
		Routes: []RouteSpec{{
			MatchType: "domain", Value: "bank.example", TargetType: "pool",
			TargetGroup: "Pool A", MinTrustClass: "T1",
		}},
	})
	if err == nil {
		t.Fatal("weaker target group was accepted for a sensitive route")
	}
}

func TestRenderGatewayRejectsMissingTarget(t *testing.T) {
	_, err := RenderGateway(GatewaySpec{
		DefaultGroup: "Pool A",
		ListenAddr:   "127.0.0.1",
		ListenPort:   17890,
		Username:     "u",
		Password:     "p",
		Groups: []GroupSpec{
			{Name: "Pool A", Nodes: gatewayGroupNodes("a"), Strategy: StrategySelect, MinTrustClass: "T1"},
		},
		Routes: []RouteSpec{{
			MatchType: "domain", Value: "bank.example", TargetType: "pool",
			TargetGroup: "Missing", MinTrustClass: "T1",
		}},
	})
	if err == nil {
		t.Fatal("missing target group was accepted")
	}
}

func TestRenderGatewayChainGroup(t *testing.T) {
	data, err := RenderGateway(GatewaySpec{
		DefaultGroup: "Pool A",
		ListenAddr:   "127.0.0.1",
		ListenPort:   17890,
		Username:     "u",
		Password:     "p",
		Groups: []GroupSpec{
			{Name: "Pool A", Nodes: gatewayGroupNodes("a"), Strategy: StrategySelect, MinTrustClass: "T1"},
		},
		Chains: []ChainGroupSpec{{
			ID: "11111111-2222-3333-4444-555555555555", Name: "Chain X",
			Nodes:         []*domain.Node{gatewayGroupNodes("c1")[0], gatewayGroupNodes("c2")[0]},
			MinTrustClass: "T1",
		}},
		Routes: []RouteSpec{{
			MatchType: "domain", Value: "bank.example", TargetType: "chain",
			TargetGroup: "Chain X", MinTrustClass: "T1",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Proxies     []map[string]any   `yaml:"proxies"`
		ProxyGroups []mihomoProxyGroup `yaml:"proxy-groups"`
		Rules       []string           `yaml:"rules"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	var chainProxies []map[string]any
	for _, proxy := range doc.Proxies {
		if name, _ := proxy["name"].(string); name == "chain-11111111-hop-1" || name == "chain-11111111-hop-2" {
			chainProxies = append(chainProxies, proxy)
		}
	}
	if len(chainProxies) != 2 {
		t.Fatalf("chain proxies = %d, want 2", len(chainProxies))
	}
	if _, ok := chainProxies[0]["dialer-proxy"]; ok {
		t.Fatal("chain entry must not have dialer-proxy")
	}
	if got, _ := chainProxies[1]["dialer-proxy"].(string); got != "chain-11111111-hop-1" {
		t.Fatalf("chain exit dialer-proxy = %q", got)
	}
	wantRule := "DOMAIN,bank.example,Chain X"
	if len(doc.Rules) != 2 || doc.Rules[0] != wantRule || doc.Rules[1] != "MATCH,Pool A" {
		t.Fatalf("rules = %v", doc.Rules)
	}
}

func TestRenderGatewayStickyAndTagNodesTargets(t *testing.T) {
	grokNodes := append(gatewayGroupNodes("grok-us"), gatewayGroupNodes("grok-jp")...)
	data, err := RenderGateway(GatewaySpec{
		DefaultGroup: "Pool A",
		ListenAddr:   "127.0.0.1",
		ListenPort:   17890,
		Username:     "u",
		Password:     "p",
		Groups: []GroupSpec{
			{Name: "Pool A", Nodes: gatewayGroupNodes("a"), Strategy: StrategySelect, MinTrustClass: "T4"},
			{Name: "TAG · cap:grok", Nodes: grokNodes, Strategy: StrategyLoadBalance, LBStrategy: "sticky-sessions", MinTrustClass: "T4"},
		},
		Routes: []RouteSpec{
			{MatchType: "domain_suffix", Value: "x.ai", TargetType: "tag", TargetGroup: "TAG · cap:grok", MinTrustClass: "T4"},
			{MatchType: "domain", Value: "api.example.com", TargetType: "nodes", TargetGroup: "Pool A", MinTrustClass: "T4"},
		},
	})
	if err != nil {
		t.Fatalf("RenderGateway: %v", err)
	}
	out := string(data)
	for _, want := range []string{
		"type: load-balance",
		"strategy: sticky-sessions",
		"DOMAIN-SUFFIX,x.ai,TAG · cap:grok",
		"DOMAIN,api.example.com,Pool A",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("gateway output missing %q:\n%s", want, out)
		}
	}
}
