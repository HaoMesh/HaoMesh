package gateway

import (
	"bytes"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"haomesh/internal/domain"
)

const testChainID = "11111111-2222-3333-4444-555555555555"

func chainSampleNodes() []*domain.Node {
	return []*domain.Node{
		{
			Protocol: "ss",
			Server:   "entry.example.com",
			Port:     8388,
			Method:   "aes-256-gcm",
			Password: "entry-pass",
		},
		{
			Protocol: "trojan",
			Server:   "relay.example.com",
			Port:     443,
			Password: "relay-pass",
			Security: domain.Security{Type: "tls", SNI: "relay.example.com"},
		},
		{
			Protocol: "vless",
			Server:   "exit.example.com",
			Port:     443,
			UUID:     "33333333-3333-3333-3333-333333333333",
			Security: domain.Security{Type: "tls", SNI: "exit.example.com"},
		},
	}
}

type parsedChainConfig struct {
	AllowLan    *bool              `yaml:"allow-lan"`
	Mode        string             `yaml:"mode"`
	LogLevel    string             `yaml:"log-level"`
	Proxies     []map[string]any   `yaml:"proxies"`
	ProxyGroups []mihomoProxyGroup `yaml:"proxy-groups"`
	Rules       []string           `yaml:"rules"`
}

func renderChainAndParse(t *testing.T) ([]byte, parsedChainConfig, map[string]any) {
	t.Helper()
	data, err := RenderChain(ChainSpec{ChainID: testChainID, Nodes: chainSampleNodes()})
	if err != nil {
		t.Fatalf("RenderChain: %v", err)
	}
	var doc parsedChainConfig
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse rendered chain YAML: %v\n%s", err, data)
	}
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		t.Fatalf("parse rendered chain YAML map: %v", err)
	}
	return data, doc, raw
}

func TestRenderChainDocument(t *testing.T) {
	data, doc, raw := renderChainAndParse(t)

	if doc.AllowLan == nil || *doc.AllowLan {
		t.Errorf("allow-lan must be present and false")
	}
	if doc.Mode != "rule" || doc.LogLevel != "warning" {
		t.Errorf("mode/log-level = %q/%q", doc.Mode, doc.LogLevel)
	}
	// P4 renders topology only; no listener or inbound auth is emitted.
	for _, key := range []string{"mixed-port", "port", "bind-address", "authentication"} {
		if _, ok := raw[key]; ok {
			t.Errorf("chain config must not contain %q", key)
		}
	}
	if len(doc.Proxies) != 3 {
		t.Fatalf("proxies = %d, want 3", len(doc.Proxies))
	}

	names := make([]string, len(doc.Proxies))
	for i, proxy := range doc.Proxies {
		name, _ := proxy["name"].(string)
		names[i] = name
	}
	wantNames := []string{
		"chain-11111111-hop-1",
		"chain-11111111-hop-2",
		"chain-11111111-hop-3",
	}
	for i, want := range wantNames {
		if names[i] != want {
			t.Errorf("proxy %d name = %q, want %q", i, names[i], want)
		}
	}
	if names[0] == names[1] || names[1] == names[2] {
		t.Errorf("proxy names are not unique: %v", names)
	}

	if _, ok := doc.Proxies[0]["dialer-proxy"]; ok {
		t.Error("entry hop must not have dialer-proxy")
	}
	if got, _ := doc.Proxies[1]["dialer-proxy"].(string); got != names[0] {
		t.Errorf("relay dialer-proxy = %q, want %q", got, names[0])
	}
	if got, _ := doc.Proxies[2]["dialer-proxy"].(string); got != names[1] {
		t.Errorf("exit dialer-proxy = %q, want %q", got, names[1])
	}

	if len(doc.ProxyGroups) != 1 {
		t.Fatalf("proxy-groups = %d, want 1", len(doc.ProxyGroups))
	}
	group := doc.ProxyGroups[0]
	if group.Name != "chain-11111111" || group.Type != "select" {
		t.Errorf("group = %+v", group)
	}
	if len(group.Proxies) != 1 || group.Proxies[0] != names[2] {
		t.Errorf("group members = %v, want only exit %q", group.Proxies, names[2])
	}
	if len(doc.Rules) != 1 || doc.Rules[0] != "MATCH,chain-11111111" {
		t.Errorf("rules = %v", doc.Rules)
	}

	// Hop order is entry -> exit, so YAML order must be preserved rather than
	// sorted by proxy name.
	if !strings.Contains(string(data), "server: entry.example.com") {
		t.Errorf("entry server missing from YAML:\n%s", data)
	}

	// Repeated renders must be byte-identical.
	again, err := RenderChain(ChainSpec{ChainID: testChainID, Nodes: chainSampleNodes()})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, again) {
		t.Fatal("chain rendering is not deterministic")
	}
}

func TestRenderChainRejectsInvalidSpecs(t *testing.T) {
	nodes := chainSampleNodes()
	cases := []struct {
		name string
		spec ChainSpec
	}{
		{"missing chain id", ChainSpec{Nodes: nodes}},
		{"one hop", ChainSpec{ChainID: testChainID, Nodes: nodes[:1]}},
		{"nine hops", ChainSpec{ChainID: testChainID, Nodes: append(nodes, make([]*domain.Node, 6)...)}},
		{"nil hop", ChainSpec{ChainID: testChainID, Nodes: []*domain.Node{nodes[0], nil}}},
		{"empty server", ChainSpec{ChainID: testChainID, Nodes: []*domain.Node{nodes[0], {Protocol: "http", Port: 8080}}}},
		{"bad port", ChainSpec{ChainID: testChainID, Nodes: []*domain.Node{nodes[0], {Protocol: "http", Server: "x.example.com", Port: 0}}}},
		{"empty protocol", ChainSpec{ChainID: testChainID, Nodes: []*domain.Node{nodes[0], {Server: "x.example.com", Port: 8080}}}},
	}
	for _, tc := range cases {
		if _, err := RenderChain(tc.spec); err == nil {
			t.Fatalf("%s: invalid chain spec was accepted", tc.name)
		}
	}
}
