package share

import (
	"testing"

	"haomesh/internal/domain"
	"haomesh/internal/model"

	"gopkg.in/yaml.v3"
)

func TestRenderEgernWithTemplate(t *testing.T) {
	nodes := []namedNode{
		{Name: "SS Node", Node: &domain.Node{Protocol: "ss", Server: "ss.example.com", Port: 8388, Method: "aes-256-gcm", Password: "secret", Extra: map[string]string{}}},
		{Name: "AnyTLS Node", Node: &domain.Node{Protocol: "anytls", Server: "at.example.com", Port: 443, Password: "at-pw", Security: domain.Security{Type: "tls", SNI: "at.example.com"}, Extra: map[string]string{}}},
		{Name: "Unsupported", Node: &domain.Node{Protocol: "mieru", Server: "m.example.com", Port: 443, Password: "x", Extra: map[string]string{}}},
	}
	rules := []model.RouteRule{
		{Enabled: true, Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "example.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "PROXY"},
		{Enabled: true, Match: model.RouteMatch{Type: model.RouteMatchIPCIDR, Value: "10.0.0.0/8"}, TargetType: model.RouteTargetDirect},
	}
	content, contentType, err := renderEgernWithTemplate(nodes, nil, model.DefaultDeliveryTemplate(""), rules)
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "application/yaml" {
		t.Fatalf("content type = %q", contentType)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(content, &doc); err != nil {
		t.Fatalf("invalid egern yaml: %v\n%s", err, content)
	}
	proxies, _ := doc["proxies"].([]any)
	if len(proxies) != 2 {
		t.Fatalf("proxies = %d, want 2 (unsupported skipped):\n%s", len(proxies), content)
	}
	groups, _ := doc["policy_groups"].([]any)
	if len(groups) < 2 {
		t.Fatalf("policy_groups = %d", len(groups))
	}
	rulesOut, _ := doc["rules"].([]any)
	if len(rulesOut) < 3 {
		t.Fatalf("rules = %d, want at least 3", len(rulesOut))
	}
}

func TestEgernProxyFields(t *testing.T) {
	proxy, ok := egernProxy(namedNode{Name: "x", Node: &domain.Node{Protocol: "vless", Server: "v.example.com", Port: 443, UUID: "u", Security: domain.Security{SNI: "cdn.example.com"}, Extra: map[string]string{}}})
	if !ok {
		t.Fatal("vless Egern proxy rejected")
	}
	if proxy["type"] != "vless" || proxy["user_id"] != "u" || proxy["sni"] != "cdn.example.com" {
		t.Fatalf("vless proxy = %+v", proxy)
	}
}
