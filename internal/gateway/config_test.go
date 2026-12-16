package gateway

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"haomesh/internal/domain"
)

type parsedConfig struct {
	MixedPort      int               `yaml:"mixed-port"`
	BindAddress    string            `yaml:"bind-address"`
	AllowLan       *bool             `yaml:"allow-lan"`
	Mode           string            `yaml:"mode"`
	LogLevel       string            `yaml:"log-level"`
	Authentication []string          `yaml:"authentication"`
	Hosts          map[string]string `yaml:"hosts"`
	Proxies        []map[string]any  `yaml:"proxies"`
	ProxyGroups    []struct {
		Name     string   `yaml:"name"`
		Type     string   `yaml:"type"`
		URL      string   `yaml:"url"`
		Interval int      `yaml:"interval"`
		Proxies  []string `yaml:"proxies"`
	} `yaml:"proxy-groups"`
	Rules []string `yaml:"rules"`
}

func sampleNodes() []*domain.Node {
	return []*domain.Node{
		{
			Protocol: "ss",
			Server:   "ss.example.com",
			Port:     8388,
			Method:   "aes-256-gcm",
			Password: "ss-pass",
		},
		{
			Protocol: "trojan",
			Server:   "tj.example.com",
			Port:     443,
			Password: "tj-pass",
			Security: domain.Security{Type: "tls", SNI: "tj.example.com"},
		},
		{
			Protocol: "http",
			Server:   "10.0.0.5",
			Port:     8080,
		},
	}
}

func sampleSpec() Spec {
	spec := Spec{
		PoolName:      "gateway-pool",
		ListenAddr:    "127.0.0.1",
		ListenPort:    17890,
		Username:      "gw-user",
		Password:      "gw-pass",
		Nodes:         sampleNodes(),
		Strategy:      StrategySelect,
		MinTrustClass: "T1",
	}
	return spec
}

func renderAndParse(t *testing.T, spec Spec) ([]byte, parsedConfig) {
	t.Helper()
	data, err := RenderMihomo(spec)
	if err != nil {
		t.Fatalf("RenderMihomo: %v", err)
	}
	var doc parsedConfig
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse rendered YAML: %v", err)
	}
	return data, doc
}

func proxyNames(doc parsedConfig) []string {
	names := make([]string, 0, len(doc.Proxies))
	for _, p := range doc.Proxies {
		name, _ := p["name"].(string)
		names = append(names, name)
	}
	return names
}

func TestRenderMihomoDocument(t *testing.T) {
	_, doc := renderAndParse(t, sampleSpec())

	if doc.MixedPort != 17890 {
		t.Errorf("mixed-port = %d, want 17890", doc.MixedPort)
	}
	if doc.BindAddress != "127.0.0.1" {
		t.Errorf("bind-address = %q, want 127.0.0.1", doc.BindAddress)
	}
	if doc.AllowLan == nil {
		t.Fatal("allow-lan is missing from rendered YAML")
	}
	if *doc.AllowLan {
		t.Error("allow-lan must be false")
	}
	if doc.Mode != "rule" {
		t.Errorf("mode = %q, want rule", doc.Mode)
	}
	if doc.LogLevel != "warning" {
		t.Errorf("log-level = %q, want warning", doc.LogLevel)
	}
	if len(doc.Authentication) != 1 || doc.Authentication[0] != "gw-user:gw-pass" {
		t.Errorf("authentication = %v, want [gw-user:gw-pass]", doc.Authentication)
	}
	if len(doc.Proxies) != len(sampleNodes()) {
		t.Fatalf("proxies = %d, want %d", len(doc.Proxies), len(sampleNodes()))
	}

	names := proxyNames(doc)
	seen := map[string]bool{}
	for _, name := range names {
		if name == "" {
			t.Error("proxy name is empty")
		}
		if seen[name] {
			t.Errorf("duplicate proxy name %q", name)
		}
		seen[name] = true
	}

	if len(doc.ProxyGroups) != 1 {
		t.Fatalf("proxy-groups = %d, want 1", len(doc.ProxyGroups))
	}
	group := doc.ProxyGroups[0]
	if group.Name != "gateway-pool" {
		t.Errorf("group name = %q, want gateway-pool", group.Name)
	}
	if group.Type != "select" {
		t.Errorf("group type = %q, want select", group.Type)
	}
	if !equalStrings(group.Proxies, names) {
		t.Errorf("group proxies = %v, want %v", group.Proxies, names)
	}
	if got, want := doc.Rules[len(doc.Rules)-1], "MATCH,gateway-pool"; got != want {
		t.Errorf("last rule = %q, want %q", got, want)
	}
}

func TestRenderMihomoHosts(t *testing.T) {
	spec := sampleSpec()
	defaultData, defaultDoc := renderAndParse(t, spec)
	if defaultDoc.Hosts != nil {
		t.Fatalf("hosts = %v, want omitted when empty", defaultDoc.Hosts)
	}
	if strings.Contains(string(defaultData), "hosts:") {
		t.Fatalf("empty hosts key was emitted:\n%s", defaultData)
	}

	spec.Hosts = map[string]string{
		"zzz.example.com": "2001:db8::1",
		"api.example.com": "192.0.2.10",
	}
	firstData, firstDoc := renderAndParse(t, spec)
	if firstDoc.Hosts["api.example.com"] != "192.0.2.10" {
		t.Fatalf("api host = %q", firstDoc.Hosts["api.example.com"])
	}
	if firstDoc.Hosts["zzz.example.com"] != "2001:db8::1" {
		t.Fatalf("ipv6 host = %q", firstDoc.Hosts["zzz.example.com"])
	}

	// Go map iteration is randomized; hosts keys must still render sorted.
	secondData, _ := renderAndParse(t, spec)
	if !bytes.Equal(firstData, secondData) {
		t.Fatalf("hosts output changed between identical renders:\n%s\n---\n%s", firstData, secondData)
	}
	apiIdx := strings.Index(string(firstData), "api.example.com")
	zzzIdx := strings.Index(string(firstData), "zzz.example.com")
	if apiIdx < 0 || zzzIdx < 0 || apiIdx > zzzIdx {
		t.Fatalf("hosts keys are not sorted:\n%s", firstData)
	}
}

func TestRenderMihomoHostValidation(t *testing.T) {
	tests := []struct {
		name  string
		hosts map[string]string
		want  string
	}{
		{"uppercase key", map[string]string{"API.example.com": "192.0.2.1"}, "must be lowercase"},
		{"wildcard key", map[string]string{"*.example.com": "192.0.2.1"}, "must not use a trailing dot or wildcard"},
		{"empty label", map[string]string{"api..example.com": "192.0.2.1"}, "invalid label"},
		{"empty key", map[string]string{"": "192.0.2.1"}, "hostname is required"},
		{"bad ip", map[string]string{"api.example.com": "not-an-ip"}, "invalid IP"},
		{"cidr ip", map[string]string{"api.example.com": "192.0.2.1/32"}, "invalid IP"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			spec := sampleSpec()
			spec.Hosts = tc.hosts
			if _, err := RenderMihomo(spec); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want to contain %q", err, tc.want)
			}
		})
	}
}

func TestRenderMihomoGroupTypes(t *testing.T) {
	for _, strategy := range []Strategy{
		StrategySelect,
		StrategyURLTest,
		StrategyFallback,
		StrategyLoadBalance,
	} {
		t.Run(string(strategy), func(t *testing.T) {
			spec := sampleSpec()
			spec.Strategy = strategy
			_, doc := renderAndParse(t, spec)

			group := doc.ProxyGroups[0]
			if group.Type != string(strategy) {
				t.Fatalf("group type = %q, want %q", group.Type, strategy)
			}
			if strategy == StrategySelect {
				if group.URL != "" || group.Interval != 0 {
					t.Errorf("select group must not set url/interval, got %q/%d", group.URL, group.Interval)
				}
				return
			}
			if group.URL != DefaultHealthCheckURL {
				t.Errorf("group url = %q, want %q", group.URL, DefaultHealthCheckURL)
			}
			if group.Interval != DefaultHealthCheckIntervalSeconds {
				t.Errorf("group interval = %d, want %d", group.Interval, DefaultHealthCheckIntervalSeconds)
			}
		})
	}
}

func TestRenderMihomoStableOrdering(t *testing.T) {
	spec := sampleSpec()
	firstData, firstDoc := renderAndParse(t, spec)
	firstNames := proxyNames(firstDoc)

	reversed := sampleNodes()
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	spec.Nodes = reversed
	secondData, secondDoc := renderAndParse(t, spec)
	secondNames := proxyNames(secondDoc)

	if !equalStrings(firstNames, secondNames) {
		t.Fatalf("proxy order changed with input order: %v vs %v", firstNames, secondNames)
	}
	if !bytes.Equal(firstData, secondData) {
		t.Fatal("rendered YAML changed when node input order changed")
	}
}

func TestRenderMihomoCredentialOnlyDifferenceGetsUniqueNames(t *testing.T) {
	spec := sampleSpec()
	spec.Nodes = []*domain.Node{
		{Protocol: "ss", Server: "same.example.com", Port: 8388, Method: "aes-256-gcm", Password: "pass-1"},
		{Protocol: "ss", Server: "same.example.com", Port: 8388, Method: "aes-256-gcm", Password: "pass-2"},
	}
	_, doc := renderAndParse(t, spec)
	names := proxyNames(doc)
	if len(names) != 2 {
		t.Fatalf("proxies = %d, want 2", len(names))
	}
	if names[0] == names[1] {
		t.Fatalf("proxy names collided: %q", names[0])
	}
	for _, name := range names {
		if strings.Contains(name, "pass-1") || strings.Contains(name, "pass-2") {
			t.Fatalf("proxy name contains credential material: %q", name)
		}
	}
}

func TestRenderMihomoRules(t *testing.T) {
	spec := sampleSpec()
	spec.Rules = []string{
		"DOMAIN-SUFFIX,internal.example,DIRECT",
		"IP-CIDR,10.0.0.0/8,REJECT",
	}
	_, doc := renderAndParse(t, spec)

	want := []string{
		"DOMAIN-SUFFIX,internal.example,DIRECT",
		"IP-CIDR,10.0.0.0/8,REJECT",
		"MATCH,gateway-pool",
	}
	if !equalStrings(doc.Rules, want) {
		t.Fatalf("rules = %v, want %v", doc.Rules, want)
	}
}

func TestRenderMihomoMinTrustIsMetadataOnly(t *testing.T) {
	for _, trust := range []string{"", "T0", "T1", "T2", "T3", "T4"} {
		spec := sampleSpec()
		spec.MinTrustClass = trust
		data, _ := renderAndParse(t, spec)
		if strings.Contains(string(data), "min-trust") || strings.Contains(string(data), "MinTrust") {
			t.Errorf("min trust class %q leaked into Mihomo YAML", trust)
		}
	}
}

func TestRenderMihomoPinsUntrustedExtras(t *testing.T) {
	spec := sampleSpec()
	spec.Nodes = []*domain.Node{{
		Protocol: "http",
		Server:   "10.0.0.9",
		Port:     8080,
		Extra: map[string]string{
			"clash:name":   "injected-name",
			"clash:server": "evil.example.com",
			"clash:port":   "1",
			"clash:type":   "socks5",
		},
	}}
	_, doc := renderAndParse(t, spec)
	if len(doc.Proxies) != 1 {
		t.Fatalf("proxies = %d, want 1", len(doc.Proxies))
	}
	proxy := doc.Proxies[0]
	if proxy["name"] == "injected-name" {
		t.Error("clash:name extra overrode the generated proxy name")
	}
	if proxy["server"] != "10.0.0.9" {
		t.Errorf("server = %v, want 10.0.0.9", proxy["server"])
	}
	if proxy["port"] != 8080 {
		t.Errorf("port = %v, want 8080", proxy["port"])
	}
	if proxy["type"] != "http" {
		t.Errorf("type = %v, want http", proxy["type"])
	}
}

func TestRenderMihomoValidationErrors(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Spec)
		want   string
	}{
		{
			name:   "empty nodes",
			mutate: func(s *Spec) { s.Nodes = nil },
			want:   "at least one node",
		},
		{
			name:   "nil node",
			mutate: func(s *Spec) { s.Nodes = []*domain.Node{nil} },
			want:   "node 0 is nil",
		},
		{
			name:   "empty protocol",
			mutate: func(s *Spec) { s.Nodes = []*domain.Node{{Server: "x", Port: 80}} },
			want:   "empty protocol",
		},
		{
			name:   "empty server",
			mutate: func(s *Spec) { s.Nodes = []*domain.Node{{Protocol: "http", Port: 80}} },
			want:   "empty server",
		},
		{
			name:   "node port out of range",
			mutate: func(s *Spec) { s.Nodes = []*domain.Node{{Protocol: "http", Server: "x", Port: 0}} },
			want:   "out of range",
		},
		{
			name:   "unsupported protocol",
			mutate: func(s *Spec) { s.Nodes = []*domain.Node{{Protocol: "bogus", Server: "x", Port: 1}} },
			want:   "unsupported protocol",
		},
		{
			name:   "missing pool name",
			mutate: func(s *Spec) { s.PoolName = "" },
			want:   "pool name is required",
		},
		{
			name:   "pool name comma",
			mutate: func(s *Spec) { s.PoolName = "a,b" },
			want:   "pool name must not contain",
		},
		{
			name:   "pool name whitespace",
			mutate: func(s *Spec) { s.PoolName = " pool" },
			want:   "pool name must not have",
		},
		{
			name:   "missing strategy",
			mutate: func(s *Spec) { s.Strategy = "" },
			want:   "strategy is required",
		},
		{
			name:   "invalid strategy",
			mutate: func(s *Spec) { s.Strategy = "random" },
			want:   "invalid strategy",
		},
		{
			name:   "missing listen address",
			mutate: func(s *Spec) { s.ListenAddr = "" },
			want:   "listen address is required",
		},
		{
			name:   "invalid listen address",
			mutate: func(s *Spec) { s.ListenAddr = "localhost" },
			want:   "must be an IP address",
		},
		{
			name:   "listen port zero",
			mutate: func(s *Spec) { s.ListenPort = 0 },
			want:   "out of range",
		},
		{
			name:   "listen port too high",
			mutate: func(s *Spec) { s.ListenPort = 65536 },
			want:   "out of range",
		},
		{
			name:   "missing username",
			mutate: func(s *Spec) { s.Username = "" },
			want:   "authentication username is required",
		},
		{
			name:   "missing password",
			mutate: func(s *Spec) { s.Password = "" },
			want:   "authentication password is required",
		},
		{
			name:   "colon in username",
			mutate: func(s *Spec) { s.Username = "user:name" },
			want:   "authentication username must not contain ':'",
		},
		{
			name:   "colon in password",
			mutate: func(s *Spec) { s.Password = "pa:ss" },
			want:   "authentication password must not contain ':'",
		},
		{
			name:   "newline in password",
			mutate: func(s *Spec) { s.Password = "pa\nss" },
			want:   "authentication password must not contain control characters",
		},
		{
			name:   "leading whitespace in username",
			mutate: func(s *Spec) { s.Username = " user" },
			want:   "authentication username must not have leading or trailing whitespace",
		},
		{
			name:   "trailing whitespace in password",
			mutate: func(s *Spec) { s.Password = "pass " },
			want:   "authentication password must not have leading or trailing whitespace",
		},
		{
			name:   "invalid min trust",
			mutate: func(s *Spec) { s.MinTrustClass = "T5" },
			want:   "invalid min trust class",
		},
		{
			name:   "rule is MATCH",
			mutate: func(s *Spec) { s.Rules = []string{"MATCH,DIRECT"} },
			want:   "must not be MATCH",
		},
		{
			name:   "rule without payload",
			mutate: func(s *Spec) { s.Rules = []string{"DOMAIN-SUFFIX"} },
			want:   "type and a payload",
		},
		{
			name:   "rule with empty field",
			mutate: func(s *Spec) { s.Rules = []string{"DOMAIN-SUFFIX,,DIRECT"} },
			want:   "empty field",
		},
		{
			name:   "rule with newline",
			mutate: func(s *Spec) { s.Rules = []string{"DOMAIN-SUFFIX,a,DIRECT\nIP-CIDR,10.0.0.0/8,DIRECT"} },
			want:   "single line",
		},
		{
			name:   "rule with surrounding whitespace",
			mutate: func(s *Spec) { s.Rules = []string{" DOMAIN-SUFFIX,a,DIRECT"} },
			want:   "surrounding whitespace",
		},
		{
			name: "duplicate node",
			mutate: func(s *Spec) {
				s.Nodes = append(s.Nodes, s.Nodes[0])
			},
			want: "duplicate proxy name",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := sampleSpec()
			tt.mutate(&spec)
			_, err := RenderMihomo(spec)
			if err == nil {
				t.Fatalf("RenderMihomo succeeded, want error containing %q", tt.want)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %q, want substring %q", err, tt.want)
			}
		})
	}
}

func TestRenderMihomoPoolNameCollision(t *testing.T) {
	data, err := RenderMihomo(sampleSpec())
	if err != nil {
		t.Fatal(err)
	}
	var doc parsedConfig
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	spec := sampleSpec()
	spec.PoolName = proxyNames(doc)[0]
	_, err = RenderMihomo(spec)
	if err == nil || !strings.Contains(err.Error(), "collides with a generated proxy name") {
		t.Fatalf("error = %v, want pool/proxy name collision", err)
	}
}

func TestRenderMihomoDoesNotLeakCredentials(t *testing.T) {
	spec := sampleSpec()
	spec.Username = "leak:user"
	spec.Password = "leak:password"
	_, err := RenderMihomo(spec)
	if err == nil {
		t.Fatal("RenderMihomo succeeded, want validation error")
	}
	for _, secret := range []string{"leak:user", "leak:password", "leak"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error leaked credential material: %q", err)
		}
	}

	spec = sampleSpec()
	spec.Nodes = []*domain.Node{{
		Protocol: "bogus",
		Server:   "node.example.com",
		Port:     443,
		Password: "node-secret-xyz",
	}}
	_, err = RenderMihomo(spec)
	if err == nil {
		t.Fatal("RenderMihomo succeeded, want protocol error")
	}
	if strings.Contains(err.Error(), "node-secret-xyz") {
		t.Fatalf("error leaked node credential: %q", err)
	}
}

// TestMihomoAcceptsRenderedConfig validates the rendered document with a real
// Mihomo binary when MIHOMO_BIN is set. The project pins v1.19.34; v1.19.27 is
// known to return controller 503 in earlier spike runs, so it is skipped.
func TestMihomoAcceptsRenderedConfig(t *testing.T) {
	bin := os.Getenv("MIHOMO_BIN")
	if bin == "" {
		t.Skip("MIHOMO_BIN is not set")
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("MIHOMO_BIN: %v", err)
	}
	if out, err := exec.Command(bin, "-v").CombinedOutput(); err == nil && strings.Contains(string(out), "v1.19.27") {
		t.Skip("Mihomo v1.19.27 is known to fail controller checks; use v1.19.34")
	}

	for _, strategy := range []Strategy{
		StrategySelect,
		StrategyURLTest,
		StrategyFallback,
		StrategyLoadBalance,
	} {
		t.Run(string(strategy), func(t *testing.T) {
			spec := sampleSpec()
			spec.Strategy = strategy
			spec.Rules = []string{
				"DOMAIN-SUFFIX,internal.example,DIRECT",
				"IP-CIDR,10.0.0.0/8,REJECT",
			}
			data, err := RenderMihomo(spec)
			if err != nil {
				t.Fatalf("RenderMihomo: %v", err)
			}
			dir := t.TempDir()
			path := filepath.Join(dir, "config.yaml")
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command(bin, "-t", "-d", dir, "-f", path).CombinedOutput()
			if err != nil {
				t.Fatalf("mihomo -t failed: %v\noutput:\n%s", err, out)
			}
		})
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
