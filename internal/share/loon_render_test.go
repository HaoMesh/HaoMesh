package share

import (
	"strings"
	"testing"

	"haomesh/internal/domain"
	"haomesh/internal/model"
)

func TestRenderLoonWithTemplate(t *testing.T) {
	nodes := []namedNode{
		{Name: "SS Node", Node: &domain.Node{Protocol: "ss", Server: "ss.example.com", Port: 8388, Method: "aes-256-gcm", Password: "secret", Extra: map[string]string{}}},
		{Name: "Trojan Node", Node: &domain.Node{Protocol: "trojan", Server: "trojan.example.com", Port: 443, Password: "pw", Security: domain.Security{Type: "tls", SNI: "cdn.example.com"}, Extra: map[string]string{}}},
		{Name: "AnyTLS Node", Node: &domain.Node{Protocol: "anytls", Server: "at.example.com", Port: 443, Password: "at-pw", Security: domain.Security{Type: "tls", SNI: "at.example.com"}, Extra: map[string]string{}}},
		{Name: "Unsupported", Node: &domain.Node{Protocol: "mieru", Server: "m.example.com", Port: 443, Password: "x", Extra: map[string]string{}}},
	}
	rules := []model.RouteRule{
		{Enabled: true, Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "example.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "PROXY"},
		{Enabled: true, Match: model.RouteMatch{Type: model.RouteMatchIPCIDR, Value: "10.0.0.0/8"}, TargetType: model.RouteTargetDirect},
	}
	content, contentType, err := renderLoonWithTemplate(nodes, nil, nil, nil, model.DefaultDeliveryTemplate(""), rules)
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "text/plain; charset=utf-8" {
		t.Fatalf("content type = %q", contentType)
	}
	text := string(content)
	for _, want := range []string{
		"[Proxy]", "SS Node = Shadowsocks,ss.example.com,8388,aes-256-gcm", "Trojan Node = trojan,trojan.example.com,443", "AnyTLS Node = AnyTLS,at.example.com,443",
		"[Proxy Group]", "PROXY = select,AUTO", "AUTO = url-test", "[Rule]", "DOMAIN-SUFFIX,example.com,PROXY",
		"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve", "FINAL,PROXY",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("Loon output missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "mieru") {
		t.Fatalf("unsupported node leaked into Loon output:\n%s", text)
	}
}
