package protocol

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"testing"

	"haomesh/internal/domain"
)

func sampleNodes(t *testing.T) []*domain.Node {
	t.Helper()
	realityKey, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub := base64.RawURLEncoding.EncodeToString(realityKey.PublicKey().Bytes())

	return []*domain.Node{
		{
			Protocol: "http", Server: "http.example.com", Port: 8080,
			Username: "user", Password: "pass", Extra: map[string]string{},
		},
		{
			Protocol: "https", Server: "https.example.com", Port: 443,
			Username: "user", Password: "pass",
			Security: domain.Security{Type: "tls", SNI: "https.example.com", ALPN: []string{"h2"}},
			Extra:    map[string]string{},
		},
		{
			Protocol: "socks5", Server: "socks.example.com", Port: 1080,
			Username: "user", Password: "pass", Extra: map[string]string{},
		},
		{
			Protocol: "ss", Server: "ss.example.com", Port: 8388,
			Method: "aes-256-gcm", Password: "secret", Extra: map[string]string{},
		},
		{
			Protocol: "vmess", Server: "vmess.example.com", Port: 443,
			UUID:      "11111111-1111-1111-1111-111111111111",
			Transport: domain.Transport{Type: "ws", Path: "/ws", Host: "cdn.example.com"},
			Security:  domain.Security{Type: "tls", SNI: "vmess.example.com", Fingerprint: "chrome", ALPN: []string{"h2", "http/1.1"}},
			Extra:     map[string]string{"alterId": "0", "cipher": "auto"},
		},
		{
			Protocol: "vless", Server: "vless.example.com", Port: 443,
			UUID: "22222222-2222-2222-2222-222222222222", Flow: "xtls-rprx-vision",
			Transport: domain.Transport{Type: "grpc", ServiceName: "svc"},
			Security:  domain.Security{Type: "reality", SNI: "example.com", Fingerprint: "chrome", PublicKey: pub, ShortID: "0123456789abcdef", ALPN: []string{"h2"}},
			Extra:     map[string]string{"encryption": "none"},
		},
		{
			Protocol: "trojan", Server: "trojan.example.com", Port: 443,
			Password:  "secret",
			Transport: domain.Transport{Type: "ws", Path: "/ws", Host: "cdn.example.com"},
			Security:  domain.Security{Type: "tls", SNI: "trojan.example.com", ALPN: []string{"h2"}},
			Extra:     map[string]string{},
		},
		{
			Protocol: "hysteria2", Server: "hy2.example.com", Port: 443,
			Password: "secret",
			Security: domain.Security{Type: "tls", SNI: "hy2.example.com", ALPN: []string{"h3"}},
			Extra:    map[string]string{"obfs": "salamander", "obfs-password": "obfs-secret", "up": "10", "down": "10"},
		},
		{
			Protocol: "tuic", Server: "tuic.example.com", Port: 443,
			UUID: "33333333-3333-3333-3333-333333333333", Password: "secret",
			Security: domain.Security{Type: "tls", SNI: "tuic.example.com", ALPN: []string{"h3"}},
			Extra:    map[string]string{"congestion_control": "bbr", "udp_relay_mode": "native"},
		},
		{
			Protocol: "anytls", Server: "anytls.example.com", Port: 443,
			Password: "secret",
			Security: domain.Security{Type: "tls", SNI: "anytls.example.com", ALPN: []string{"h2"}},
			Extra:    map[string]string{"idle-session-check-interval": "30", "idle-session-timeout": "30", "min-idle-session": "0"},
		},
	}
}

func stableIdentity(t *testing.T, n *domain.Node) string {
	t.Helper()
	h, err := domain.ComputeIdentity("00000000-0000-0000-0000-000000000001", n, []byte("test-key"))
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	return h
}

func TestClashRoundTrip(t *testing.T) {
	for _, node := range sampleNodes(t) {
		t.Run(node.Protocol, func(t *testing.T) {
			data, err := RenderClashConfig([]*domain.Node{node})
			if err != nil {
				t.Fatalf("render: %v", err)
			}
			nodes, names, err := ParseClashConfig(data)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if len(nodes) != 1 {
				t.Fatalf("nodes = %d", len(nodes))
			}
			if names[0] != "node-1" {
				t.Fatalf("name = %q", names[0])
			}
			if before, after := stableIdentity(t, node), stableIdentity(t, nodes[0]); before != after {
				t.Fatalf("identity mismatch\nrendered:\n%s\nbefore: %+v\nafter: %+v", data, node, nodes[0])
			}
		})
	}
}

func TestSingBoxRoundTrip(t *testing.T) {
	for _, node := range sampleNodes(t) {
		t.Run(node.Protocol, func(t *testing.T) {
			data, err := RenderSingBoxConfig([]*domain.Node{node})
			if err != nil {
				t.Fatalf("render: %v", err)
			}
			nodes, tags, err := ParseSingBoxConfig(data)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if len(nodes) != 1 {
				t.Fatalf("nodes = %d", len(nodes))
			}
			if tags[0] != "node-1" {
				t.Fatalf("tag = %q", tags[0])
			}
			if before, after := stableIdentity(t, node), stableIdentity(t, nodes[0]); before != after {
				t.Fatalf("identity mismatch\nrendered:\n%s\nbefore: %+v\nafter: %+v", data, node, nodes[0])
			}
		})
	}
}

func TestClashAndSingBoxProduceSameIdentity(t *testing.T) {
	for _, node := range sampleNodes(t) {
		t.Run(node.Protocol, func(t *testing.T) {
			clashData, err := RenderClashConfig([]*domain.Node{node})
			if err != nil {
				t.Fatal(err)
			}
			clashNodes, _, err := ParseClashConfig(clashData)
			if err != nil {
				t.Fatal(err)
			}
			sbData, err := RenderSingBoxConfig([]*domain.Node{node})
			if err != nil {
				t.Fatal(err)
			}
			sbNodes, _, err := ParseSingBoxConfig(sbData)
			if err != nil {
				t.Fatal(err)
			}
			if a, b := stableIdentity(t, clashNodes[0]), stableIdentity(t, sbNodes[0]); a != b {
				t.Fatalf("cross-format identity mismatch for %s\nclash: %+v\nsing-box: %+v", node.Protocol, clashNodes[0], sbNodes[0])
			}
		})
	}
}
