package ingest

import (
	"encoding/base64"
	"testing"
)

func TestDetectEntriesFormats(t *testing.T) {
	link := "vless://11111111-1111-1111-1111-111111111111@example.com:443?security=tls&type=ws#n"
	links := link + "\n" + "trojan://pass@example.com:443?security=tls#t"
	b64 := base64.StdEncoding.EncodeToString([]byte(links))

	cases := []struct {
		name     string
		content  string
		format   string
		entries  int
		errCount int
	}{
		{"plain-links", links, "links", 2, 0},
		{"base64-links", b64, "base64-links", 2, 0},
		{"clash", "proxies:\n  - {name: ss1, type: ss, server: example.com, port: 8388, cipher: aes-256-gcm, password: secret}\n", "clash-yaml", 1, 0},
		{"clash-json", `{"proxies":[{"name":"ss1","type":"ss","server":"example.com","port":8388,"cipher":"aes-256-gcm","password":"secret"}]}`, "clash-json", 1, 0},
		{"singbox", `{"outbounds":[{"type":"direct","tag":"direct"},{"type":"vless","tag":"v1","server":"example.com","server_port":443,"uuid":"11111111-1111-1111-1111-111111111111"}]}`, "singbox-json", 1, 0},
		{"v2ray", `{"outbounds":[{"tag":"v1","protocol":"vmess","settings":{"vnext":[{"address":"example.com","port":443,"users":[{"id":"11111111-1111-1111-1111-111111111111","alterId":0,"security":"auto"}]}]},"streamSettings":{"network":"ws","security":"tls","tlsSettings":{"serverName":"example.com"},"wsSettings":{"path":"/ws"}}}]}`, "v2ray-json", 1, 0},
		{"singbox-array", `[{"type":"direct","tag":"direct"},{"type":"vless","tag":"v1","server":"example.com","server_port":443,"uuid":"11111111-1111-1111-1111-111111111111"}]`, "singbox-json-array", 1, 0},
		{"sip008", `{"servers":[{"server":"example.com","server_port":8388,"method":"aes-256-gcm","password":"secret","remarks":"ss1"}]}`, "sip008", 1, 0},
		{"plain-http", "example.com:8080:user:pass\n1.2.3.4:3128", "links", 2, 0},
		{"bad", "not-a-link", "links", 1, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entries, format := detectEntries(tc.content)
			if format != tc.format {
				t.Fatalf("format = %q, want %q", format, tc.format)
			}
			if len(entries) != tc.entries {
				t.Fatalf("entries = %d, want %d", len(entries), tc.entries)
			}
			errs := 0
			for _, e := range entries {
				if e.Err != nil {
					errs++
				}
			}
			if errs != tc.errCount {
				t.Fatalf("errors = %d, want %d", errs, tc.errCount)
			}
		})
	}
}
