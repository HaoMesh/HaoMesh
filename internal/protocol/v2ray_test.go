package protocol

import (
	"reflect"
	"testing"
)

const v2rayTestConfig = `{
  "outbounds": [
    {"tag": "direct", "protocol": "freedom", "settings": {}},
    {"tag": "block", "protocol": "blackhole", "settings": {}},
    {"tag": "dns-out", "protocol": "dns", "settings": {"servers": ["1.1.1.1"]}},
    {"tag": "no-settings", "protocol": "vmess"},
    {
      "tag": "vmess-ws",
      "protocol": "vmess",
      "settings": {
        "domainStrategy": "UseIP",
        "vnext": [{
          "address": "vmess.example.com",
          "port": "443",
          "users": [{"id": "11111111-1111-1111-1111-111111111111", "alterId": 0, "security": "auto"}]
        }]
      },
      "streamSettings": {
        "network": "ws",
        "security": "tls",
        "wsSettings": {"path": "/ws", "headers": {"Host": "cdn.example.com"}},
        "tlsSettings": {
          "serverName": "vmess.example.com",
          "alpn": ["h2", "http/1.1"],
          "allowInsecure": true,
          "fingerprint": "chrome"
        }
      }
    },
    {
      "tag": "vless-reality",
      "protocol": "vless",
      "settings": {
        "vnext": [{
          "address": "vless.example.com",
          "port": 443,
          "users": [{
            "id": "22222222-2222-2222-2222-222222222222",
            "flow": "xtls-rprx-vision",
            "encryption": "none"
          }]
        }]
      },
      "streamSettings": {
        "network": "tcp",
        "security": "reality",
        "realitySettings": {
          "serverName": "www.microsoft.com",
          "fingerprint": "chrome",
          "publicKey": "pubkey123",
          "shortId": "abcd"
        }
      }
    },
    {
      "tag": "trojan-grpc",
      "protocol": "trojan",
      "settings": {
        "servers": [{"address": "trojan.example.com", "port": 443, "password": "trojan-pass"}]
      },
      "streamSettings": {
        "network": "grpc",
        "security": "tls",
        "grpcSettings": {"serviceName": "trojan-svc"},
        "tlsSettings": {"serverName": "trojan.example.com"}
      }
    },
    {
      "tag": "ss-node",
      "protocol": "shadowsocks",
      "settings": {
        "servers": [{
          "address": "ss.example.com",
          "port": 8388,
          "method": "aes-256-gcm",
          "password": "ss-pass"
        }]
      }
    },
    {
      "tag": "socks-node",
      "protocol": "socks",
      "settings": {
        "servers": [{
          "address": "socks.example.com",
          "port": 1080,
          "users": [{"user": "socks-user", "pass": "socks-pass"}]
        }]
      }
    },
    {
      "tag": "http-node",
      "protocol": "http",
      "settings": {
        "servers": [{
          "address": "http.example.com",
          "port": 8080,
          "users": [{"user": "http-user", "pass": "http-pass"}]
        }]
      }
    }
  ]
}`

func v2rayEntryByName(t *testing.T, entries []ParsedEntry, name string) ParsedEntry {
	t.Helper()
	for _, e := range entries {
		if e.Name == name {
			return e
		}
	}
	t.Fatalf("entry %q not found", name)
	return ParsedEntry{}
}

func TestParseV2RayEntries(t *testing.T) {
	entries := ParseV2RayEntries([]byte(v2rayTestConfig))
	if len(entries) != 6 {
		t.Fatalf("got %d entries, want 6", len(entries))
	}
	for _, e := range entries {
		if e.Err != nil {
			t.Errorf("entry %q: unexpected error: %v", e.Name, e.Err)
		}
		if e.Node == nil {
			t.Errorf("entry %q: nil node", e.Name)
		}
	}

	seen := make(map[string]bool, len(entries))
	for _, e := range entries {
		seen[e.Name] = true
	}
	for _, name := range []string{"direct", "block", "dns-out", "no-settings"} {
		if seen[name] {
			t.Errorf("outbound %q should have been skipped", name)
		}
	}

	t.Run("vmess ws+tls", func(t *testing.T) {
		e := v2rayEntryByName(t, entries, "vmess-ws")
		n := e.Node
		if n.Protocol != "vmess" || n.Server != "vmess.example.com" || n.Port != 443 {
			t.Fatalf("endpoint = %s %s:%d", n.Protocol, n.Server, n.Port)
		}
		if n.UUID != "11111111-1111-1111-1111-111111111111" {
			t.Errorf("uuid = %q", n.UUID)
		}
		if n.Extra["alterId"] != "0" || n.Extra["cipher"] != "auto" {
			t.Errorf("vmess extras = %+v", n.Extra)
		}
		if n.Extra["v2ray:domainStrategy"] != "UseIP" {
			t.Errorf("unknown settings not preserved: %+v", n.Extra)
		}
		if n.Transport.Type != "ws" || n.Transport.Path != "/ws" || n.Transport.Host != "cdn.example.com" {
			t.Errorf("transport = %+v", n.Transport)
		}
		if n.Security.Type != "tls" || n.Security.SNI != "vmess.example.com" {
			t.Errorf("security = %+v", n.Security)
		}
		if !n.Security.Insecure || n.Security.Fingerprint != "chrome" {
			t.Errorf("security flags = %+v", n.Security)
		}
		if want := []string{"h2", "http/1.1"}; !reflect.DeepEqual(n.Security.ALPN, want) {
			t.Errorf("alpn = %v, want %v", n.Security.ALPN, want)
		}
		raw, ok := e.Raw.(map[string]any)
		if !ok || asString(raw["protocol"]) != "vmess" || asString(raw["tag"]) != "vmess-ws" {
			t.Errorf("raw = %#v", e.Raw)
		}
	})

	t.Run("vless tcp+reality", func(t *testing.T) {
		e := v2rayEntryByName(t, entries, "vless-reality")
		n := e.Node
		if n.Protocol != "vless" || n.Server != "vless.example.com" || n.Port != 443 {
			t.Fatalf("endpoint = %s %s:%d", n.Protocol, n.Server, n.Port)
		}
		if n.UUID != "22222222-2222-2222-2222-222222222222" || n.Flow != "xtls-rprx-vision" {
			t.Errorf("uuid/flow = %q/%q", n.UUID, n.Flow)
		}
		if n.Extra["encryption"] != "none" {
			t.Errorf("encryption = %q", n.Extra["encryption"])
		}
		if n.Transport.Type != "tcp" {
			t.Errorf("transport = %+v", n.Transport)
		}
		if n.Security.Type != "reality" || n.Security.SNI != "www.microsoft.com" {
			t.Errorf("security = %+v", n.Security)
		}
		if n.Security.PublicKey != "pubkey123" || n.Security.ShortID != "abcd" || n.Security.Fingerprint != "chrome" {
			t.Errorf("reality security = %+v", n.Security)
		}
		raw, ok := e.Raw.(map[string]any)
		if !ok || asString(raw["protocol"]) != "vless" {
			t.Errorf("raw = %#v", e.Raw)
		}
	})

	t.Run("trojan grpc", func(t *testing.T) {
		e := v2rayEntryByName(t, entries, "trojan-grpc")
		n := e.Node
		if n.Protocol != "trojan" || n.Server != "trojan.example.com" || n.Port != 443 {
			t.Fatalf("endpoint = %s %s:%d", n.Protocol, n.Server, n.Port)
		}
		if n.Password != "trojan-pass" {
			t.Errorf("password = %q", n.Password)
		}
		if n.Transport.Type != "grpc" || n.Transport.ServiceName != "trojan-svc" {
			t.Errorf("transport = %+v", n.Transport)
		}
		if n.Security.Type != "tls" || n.Security.SNI != "trojan.example.com" {
			t.Errorf("security = %+v", n.Security)
		}
		raw, ok := e.Raw.(map[string]any)
		if !ok || asString(raw["protocol"]) != "trojan" {
			t.Errorf("raw = %#v", e.Raw)
		}
	})

	t.Run("shadowsocks", func(t *testing.T) {
		e := v2rayEntryByName(t, entries, "ss-node")
		n := e.Node
		if n.Protocol != "ss" || n.Server != "ss.example.com" || n.Port != 8388 {
			t.Fatalf("endpoint = %s %s:%d", n.Protocol, n.Server, n.Port)
		}
		if n.Method != "aes-256-gcm" || n.Password != "ss-pass" {
			t.Errorf("method/password = %q/%q", n.Method, n.Password)
		}
		raw, ok := e.Raw.(map[string]any)
		if !ok || asString(raw["protocol"]) != "shadowsocks" {
			t.Errorf("raw = %#v", e.Raw)
		}
	})

	t.Run("socks", func(t *testing.T) {
		e := v2rayEntryByName(t, entries, "socks-node")
		n := e.Node
		if n.Protocol != "socks5" || n.Server != "socks.example.com" || n.Port != 1080 {
			t.Fatalf("endpoint = %s %s:%d", n.Protocol, n.Server, n.Port)
		}
		if n.Username != "socks-user" || n.Password != "socks-pass" {
			t.Errorf("credentials = %q/%q", n.Username, n.Password)
		}
	})

	t.Run("http", func(t *testing.T) {
		e := v2rayEntryByName(t, entries, "http-node")
		n := e.Node
		if n.Protocol != "http" || n.Server != "http.example.com" || n.Port != 8080 {
			t.Fatalf("endpoint = %s %s:%d", n.Protocol, n.Server, n.Port)
		}
		if n.Username != "http-user" || n.Password != "http-pass" {
			t.Errorf("credentials = %q/%q", n.Username, n.Password)
		}
	})
}

func TestParseV2RayMalformedJSON(t *testing.T) {
	cases := [][]byte{
		[]byte(`{"outbounds": [`),
		[]byte(`[]`),
		[]byte(``),
	}
	for _, data := range cases {
		entries := ParseV2RayEntries(data)
		if len(entries) != 1 {
			t.Errorf("input %q: got %d entries, want 1", data, len(entries))
			continue
		}
		if entries[0].Err == nil {
			t.Errorf("input %q: expected error, got none", data)
		}
		if entries[0].Node != nil {
			t.Errorf("input %q: unexpected node %+v", data, entries[0].Node)
		}
	}
}

func TestParseV2RayOutboundErrors(t *testing.T) {
	data := []byte(`{
	  "outbounds": [
	    {"tag": "bad-vmess", "protocol": "vmess", "settings": {"vnext": []}},
	    {"tag": "unknown", "protocol": "wireguard", "settings": {"secretKey": "x"}},
	    {"tag": "good-ss", "protocol": "shadowsocks",
	     "settings": {"servers": [{"address": "ok.example.com", "port": 8388, "method": "aes-128-gcm", "password": "p"}]}}
	  ]
	}`)
	entries := ParseV2RayEntries(data)
	if len(entries) != 3 {
		t.Fatalf("got %d entries, want 3", len(entries))
	}

	for _, i := range []int{0, 1} {
		if entries[i].Err == nil {
			t.Errorf("entry %q: expected error", entries[i].Name)
		}
		if entries[i].Node != nil {
			t.Errorf("entry %q: unexpected node", entries[i].Name)
		}
		if entries[i].Raw == nil {
			t.Errorf("entry %q: raw payload was dropped", entries[i].Name)
		}
	}
	if entries[0].Name != "bad-vmess" || entries[1].Name != "unknown" {
		t.Errorf("names = %q, %q", entries[0].Name, entries[1].Name)
	}
	if entries[2].Err != nil {
		t.Fatalf("good entry failed: %v", entries[2].Err)
	}
	if entries[2].Node == nil || entries[2].Node.Server != "ok.example.com" {
		t.Fatalf("good entry node = %+v", entries[2].Node)
	}
}
