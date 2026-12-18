package protocol

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestSSRRoundTrip(t *testing.T) {
	payload := "example.com:443:auth_sha1_v4:aes-256-cfb:plain:" +
		base64.RawURLEncoding.EncodeToString([]byte("secret"))
	raw := "ssr://" + base64.RawURLEncoding.EncodeToString([]byte(payload+"/?remarks="+base64.RawURLEncoding.EncodeToString([]byte("node"))))
	n, name, err := parseSSR(raw, "")
	if err != nil {
		t.Fatal(err)
	}
	if n.Protocol != "ssr" || n.Server != "example.com" || n.Port != 443 || n.Method != "aes-256-cfb" || n.Password != "secret" {
		t.Fatalf("parsed SSR = %+v", n)
	}
	if n.Extra["ssr-protocol"] != "auth_sha1_v4" || n.Extra["ssr-obfs"] != "plain" {
		t.Fatalf("extra = %+v", n.Extra)
	}
	if name != "node" {
		t.Fatalf("name = %q", name)
	}
	rendered, err := renderSSR(n)
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := parseSSR(rendered, "")
	if err != nil {
		t.Fatal(err)
	}
	if back.Server != n.Server || back.Port != n.Port || back.Method != n.Method || back.Password != n.Password {
		t.Fatalf("round trip = %+v", back)
	}
}

func TestSSRClashRoundTrip(t *testing.T) {
	n := &Node{Protocol: "ssr", Server: "ssr.example.com", Port: 8443, Method: "aes-256-cfb", Password: "pass", Extra: map[string]string{"ssr-protocol": "origin", "ssr-obfs": "plain"}}
	m := map[string]any{"name": "x", "server": n.Server, "port": n.Port}
	if err := renderClashSSR(m, n); err != nil {
		t.Fatal(err)
	}
	if m["type"] != "ssr" || m["cipher"] != "aes-256-cfb" {
		t.Fatalf("render = %+v", m)
	}
	back := &Node{Extra: map[string]string{}}
	if err := parseClashSSR(back, m); err != nil {
		t.Fatal(err)
	}
	if back.Method != n.Method || back.Password != n.Password || back.Extra["ssr-protocol"] != "origin" {
		t.Fatalf("parse = %+v extra = %+v", back, back.Extra)
	}
	if !strings.Contains(m["type"].(string), "ssr") {
		t.Fatalf("unexpected type %v", m["type"])
	}
}
