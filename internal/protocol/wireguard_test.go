package protocol

import "testing"

func TestWireGuardRoundTrip(t *testing.T) {
	n, _, err := parseWireGuard("wireguard://privatekey@example.com:51820?publickey=publickey&address=10.0.0.2/32&mtu=1420", "")
	if err != nil {
		t.Fatal(err)
	}
	if n.Protocol != "wireguard" || n.Extra["wireguard-private-key"] != "privatekey" || n.Extra["wireguard-public-key"] != "publickey" {
		t.Fatalf("parsed = %+v", n)
	}
	link, err := renderWireGuard(n)
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := parseWireGuard(link, "")
	if err != nil {
		t.Fatal(err)
	}
	if back.Extra["wireguard-address"] != "10.0.0.2/32" || back.Server != "example.com" {
		t.Fatalf("round trip = %+v", back)
	}
}

func TestWireGuardClashRoundTrip(t *testing.T) {
	n := &Node{Protocol: "wireguard", Server: "example.com", Port: 51820, Extra: map[string]string{"wireguard-private-key": "priv", "wireguard-public-key": "pub"}}
	m := map[string]any{"name": "x", "server": n.Server, "port": n.Port}
	if err := renderClashWireGuard(m, n); err != nil {
		t.Fatal(err)
	}
	back := &Node{Extra: map[string]string{}}
	if err := parseClashWireGuard(back, m); err != nil {
		t.Fatal(err)
	}
	if back.Extra["wireguard-private-key"] != "priv" || back.Extra["wireguard-public-key"] != "pub" {
		t.Fatalf("round trip = %+v", back)
	}
}
