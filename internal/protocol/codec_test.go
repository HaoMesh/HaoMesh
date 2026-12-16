package protocol

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"testing"

	"haomesh/internal/domain"
)

const testTenantID = "00000000-0000-0000-0000-000000000001"

var testIdentityKey = []byte("test-identity-key")

func identityHash(t *testing.T, n *Node) string {
	t.Helper()
	h, err := domain.ComputeIdentity(testTenantID, n, testIdentityKey)
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	return h
}

func b64url(s string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(s))
}

func b64std(s string) string {
	return base64.StdEncoding.EncodeToString([]byte(s))
}

func vmessLink(m map[string]any) string {
	b, _ := json.Marshal(m)
	return "vmess://" + base64.StdEncoding.EncodeToString(b)
}

func TestRoundTrip(t *testing.T) {
	samples := []struct {
		name string
		link string
	}{
		{"http", "http://user:pass@Example.COM:8080#n"},
		{"https", "https://user:pass@example.com:443#n"},
		{"https-query", "https://user:pass@example.com:443?sni=example.com&allowInsecure=1#n"},
		{"socks5", "socks5://user:pass@example.com:1080#n"},
		{"socks5h", "socks5h://user:pass@example.com:1080#n"},
		{"ss-sip002", "ss://" + b64url("aes-256-gcm:secret") + "@example.com:8388?plugin=" + url.QueryEscape("obfs-local;obfs=http;obfs-host=bing.com") + "#n"},
		{"ss-legacy", "ss://" + b64std("aes-128-gcm:secret@example.com:8389") + "#n"},
		{"vmess", vmessLink(map[string]any{
			"v": "2", "ps": "vmess-node", "add": "vmess.example.com", "port": "443",
			"id": "11111111-1111-1111-1111-111111111111", "aid": "0", "scy": "auto",
			"net": "ws", "type": "none", "host": "cdn.example.com", "path": "/ws",
			"tls": "tls", "sni": "vmess.example.com", "alpn": "h2,http/1.1", "fp": "chrome",
		})},
		{"vless", "vless://11111111-1111-1111-1111-111111111111@example.com:443?encryption=none&security=reality&sni=example.com&fp=chrome&pbk=abc&sid=def&type=grpc&serviceName=svc&flow=xtls-rprx-vision#n"},
		{"trojan", "trojan://pass@example.com:443?security=tls&sni=example.com&type=ws&path=%2Fws&host=cdn.example.com#n"},
		{"hysteria2", "hysteria2://pass@example.com:443?sni=example.com&insecure=1&obfs=salamander&obfs-password=secret&alpn=h3#n"},
		{"tuic", "tuic://11111111-1111-1111-1111-111111111111:pass@example.com:443?congestion_control=bbr&alpn=h3&sni=example.com#n"},
		{"anytls", "anytls://pass@example.com:443?sni=example.com&insecure=1&alpn=h2#n"},
	}

	for _, s := range samples {
		t.Run(s.name, func(t *testing.T) {
			n1, _, err := Parse(s.link)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			rendered, err := Render(n1)
			if err != nil {
				t.Fatalf("render: %v", err)
			}
			n2, _, err := Parse(rendered)
			if err != nil {
				t.Fatalf("reparse %q: %v", rendered, err)
			}
			if identityHash(t, n1) != identityHash(t, n2) {
				t.Fatalf("identity mismatch\nlink: %s\nrendered: %s\nn1: %+v\nn2: %+v", s.link, rendered, n1, n2)
			}
		})
	}
}

func TestEquivalentVariants(t *testing.T) {
	a := "vless://11111111-1111-1111-1111-111111111111@Example.COM:443?security=tls&type=ws&path=%2Fws&host=CDN.Example.com&sni=Example.com&alpn=h2,http%2F1.1#a"
	b := "vless://11111111-1111-1111-1111-111111111111@example.com:443?alpn=http%2F1.1,h2&sni=example.com&host=cdn.example.com&path=%2Fws&type=ws&security=tls#b"
	na, _, err := Parse(a)
	if err != nil {
		t.Fatal(err)
	}
	nb, _, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if identityHash(t, na) != identityHash(t, nb) {
		t.Fatalf("equivalent links differ\n%+v\n%+v", na, nb)
	}
}

func TestMalformed(t *testing.T) {
	cases := []string{
		"", "http://", "vless://", "ss://!!!", "vmess://!!!",
		"tuic://host:443", "unknown://x", "trojan://",
		"vmess://" + b64std("not-json"),
	}
	for _, s := range cases {
		if _, _, err := Parse(s); err == nil {
			t.Errorf("expected error for %q", s)
		}
	}
}

func FuzzParse(f *testing.F) {
	seeds := []string{
		"http://user:pass@example.com:8080#n",
		"socks5://user:pass@example.com:1080#n",
		"ss://" + b64url("aes-256-gcm:secret") + "@example.com:8388#n",
		"vless://11111111-1111-1111-1111-111111111111@example.com:443?security=tls&type=ws#n",
		"trojan://pass@example.com:443?security=tls#n",
		"hysteria2://pass@example.com:443?sni=example.com#n",
		"tuic://11111111-1111-1111-1111-111111111111:pass@example.com:443#n",
		"anytls://pass@example.com:443#n",
		vmessLink(map[string]any{"add": "example.com", "port": "443", "id": "11111111-1111-1111-1111-111111111111"}),
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		_, _, _ = Parse(s)
	})
}
