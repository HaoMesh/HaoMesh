package protocol

import "testing"

func TestSnellRoundTrip(t *testing.T) {
	n, _, err := parseSnell("snell://secret@example.com:443?version=4&obfs=http&obfs-host=cdn.example.com", "")
	if err != nil {
		t.Fatal(err)
	}
	if n.Protocol != "snell" || n.Password != "secret" || n.Extra["snell-version"] != "4" || n.Extra["snell-obfs"] != "http" {
		t.Fatalf("parsed = %+v", n)
	}
	link, err := renderSnell(n)
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := parseSnell(link, "")
	if err != nil {
		t.Fatal(err)
	}
	if back.Password != "secret" || back.Extra["snell-obfs-host"] != "cdn.example.com" {
		t.Fatalf("round trip = %+v", back)
	}
}

func TestSnellClashRoundTrip(t *testing.T) {
	n := &Node{Protocol: "snell", Server: "example.com", Port: 443, Password: "secret", Extra: map[string]string{"snell-version": "4"}}
	m := map[string]any{"name": "x", "server": n.Server, "port": n.Port}
	if err := renderClashSnell(m, n); err != nil {
		t.Fatal(err)
	}
	back := &Node{Extra: map[string]string{}}
	if err := parseClashSnell(back, m); err != nil {
		t.Fatal(err)
	}
	if back.Password != "secret" || back.Extra["snell-version"] != "4" {
		t.Fatalf("round trip = %+v", back)
	}
}
