package protocol

import "testing"

func TestHysteriaRoundTrip(t *testing.T) {
	n, _, err := parseHysteria("hysteria://example.com:443?auth=secret&protocol=udp&upmbps=100&downmbps=200&peer=cdn.example.com&insecure=1&alpn=h3", "")
	if err != nil {
		t.Fatal(err)
	}
	if n.Protocol != "hysteria" || n.Password != "secret" || n.Security.SNI != "cdn.example.com" || !n.Security.Insecure {
		t.Fatalf("parsed = %+v", n)
	}
	link, err := renderHysteria(n)
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := parseHysteria(link, "")
	if err != nil {
		t.Fatal(err)
	}
	if back.Password != "secret" || back.Extra["hysteria-up"] != "100" || back.Extra["hysteria-down"] != "200" {
		t.Fatalf("round trip = %+v", back)
	}
}

func TestHysteriaClashRoundTrip(t *testing.T) {
	n := &Node{Protocol: "hysteria", Server: "example.com", Port: 443, Password: "secret", Extra: map[string]string{"hysteria-up": "100", "hysteria-down": "200"}}
	m := map[string]any{"name": "x", "server": n.Server, "port": n.Port}
	if err := renderClashHysteria(m, n); err != nil {
		t.Fatal(err)
	}
	back := &Node{Extra: map[string]string{}}
	if err := parseClashHysteria(back, m); err != nil {
		t.Fatal(err)
	}
	if back.Password != "secret" || back.Extra["hysteria-up"] != "100" {
		t.Fatalf("round trip = %+v", back)
	}
}
