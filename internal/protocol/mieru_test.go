package protocol

import "testing"

func TestMieruLinkRoundTrip(t *testing.T) {
	n, _, err := parseMieru("mierus://alice:secret@example.com?profile=default&port=8443&protocol=TCP&multiplexing=MULTIPLEXING_LOW&handshake-mode=HANDSHAKE_STANDARD", "")
	if err != nil {
		t.Fatal(err)
	}
	if n.Protocol != "mieru" || n.Username != "alice" || n.Password != "secret" || n.Server != "example.com" || n.Port != 8443 {
		t.Fatalf("parsed = %+v", n)
	}
	if n.Extra["mieru-transport"] != "TCP" || n.Extra["mieru-multiplexing"] != "MULTIPLEXING_LOW" {
		t.Fatalf("extras = %+v", n.Extra)
	}
	link, err := renderMieru(n)
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := parseMieru(link, "")
	if err != nil {
		t.Fatal(err)
	}
	if back.Username != "alice" || back.Password != "secret" || back.Port != 8443 || back.Extra["mieru-multiplexing"] != "MULTIPLEXING_LOW" {
		t.Fatalf("round trip = %+v", back)
	}
}

func TestMieruClashRoundTrip(t *testing.T) {
	n := &Node{Protocol: "mieru", Server: "example.com", Port: 443, Username: "alice", Password: "secret", Extra: map[string]string{"mieru-transport": "TCP", "mieru-multiplexing": "MULTIPLEXING_LOW"}}
	m := map[string]any{"name": "x", "server": n.Server, "port": n.Port}
	if err := renderClashMieru(m, n); err != nil {
		t.Fatal(err)
	}
	if m["type"] != "mieru" || m["username"] != "alice" || m["transport"] != "TCP" || m["port-range"] != nil {
		t.Fatalf("clash render = %+v", m)
	}
	back := &Node{Extra: map[string]string{}}
	if err := parseClashMieru(back, m); err != nil {
		t.Fatal(err)
	}
	if back.Username != "alice" || back.Password != "secret" || back.Extra["mieru-multiplexing"] != "MULTIPLEXING_LOW" {
		t.Fatalf("clash round trip = %+v", back)
	}
}
