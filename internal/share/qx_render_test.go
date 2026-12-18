package share

import (
	"strings"
	"testing"

	"haomesh/internal/domain"
	"haomesh/internal/model"
)

func TestRenderQuantumultXWithTemplate(t *testing.T) {
	nodes := []namedNode{
		{Name: "SS Node", Node: &domain.Node{Protocol: "ss", Server: "ss.example.com", Port: 8388, Method: "aes-256-gcm", Password: "secret", Extra: map[string]string{}}},
		{Name: "VMess Node", Node: &domain.Node{Protocol: "vmess", Server: "vm.example.com", Port: 443, UUID: "u-1", Method: "chacha20-poly1305", Security: domain.Security{Type: "tls", SNI: "cdn.example.com"}, Transport: domain.Transport{Type: "ws", Path: "/ws", Host: "cdn.example.com"}, Extra: map[string]string{}}},
		{Name: "Trojan Node", Node: &domain.Node{Protocol: "trojan", Server: "tj.example.com", Port: 443, Password: "pw", Security: domain.Security{Type: "tls", SNI: "tj.example.com"}, Extra: map[string]string{}}},
		{Name: "AnyTLS Node", Node: &domain.Node{Protocol: "anytls", Server: "at.example.com", Port: 443, Password: "at-pw", Security: domain.Security{Type: "tls", SNI: "at.example.com"}, Extra: map[string]string{}}},
		{Name: "Unsupported", Node: &domain.Node{Protocol: "mieru", Server: "m.example.com", Port: 443, Password: "x", Extra: map[string]string{}}},
	}
	rules := []model.RouteRule{
		{Enabled: true, Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "example.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "PROXY"},
		{Enabled: true, Match: model.RouteMatch{Type: model.RouteMatchIPCIDR, Value: "10.0.0.0/8"}, TargetType: model.RouteTargetDirect},
	}
	content, _, err := renderQuantumultXWithTemplate(nodes, nil, nil, model.DefaultDeliveryTemplate(""), rules)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	for _, want := range []string{
		"[server_local]", "shadowsocks=ss.example.com:8388, method=aes-256-gcm",
		"vmess=vm.example.com:443", "obfs=wss", "obfs-host=cdn.example.com",
		"trojan=tj.example.com:443", "over-tls=true", "anytls=at.example.com:443", "password=at-pw",
		"[policy]", "static=PROXY, AUTO, SS Node, VMess Node, Trojan Node, AnyTLS Node",
		"url-latency-benchmark=AUTO", "[filter_local]", "host-suffix, example.com, PROXY",
		"ip-cidr, 10.0.0.0/8, direct, no-resolve", "final, PROXY",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("QX output missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "mieru") {
		t.Fatalf("unsupported node leaked into QX output:\n%s", text)
	}
}
