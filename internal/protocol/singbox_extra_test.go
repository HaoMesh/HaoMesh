package protocol

import "testing"

func TestNaiveCodec(t *testing.T) {
	n, _, err := parseNaive("naive+https://alice:secret@example.com:443?sni=cdn.example.com", "")
	if err != nil {
		t.Fatal(err)
	}
	if n.Protocol != "naive" || n.Username != "alice" || n.Password != "secret" || n.Security.SNI != "cdn.example.com" {
		t.Fatalf("parsed = %+v", n)
	}
	link, err := renderNaive(n)
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := parseNaive(link, "")
	if err != nil || back.Username != "alice" || back.Password != "secret" {
		t.Fatalf("round trip = %+v err=%v", back, err)
	}
	out, err := RenderSingBoxOutbound(n, "naive-out")
	if err != nil {
		t.Fatal(err)
	}
	if out["type"] != "naive" || out["username"] != "alice" || out["password"] != "secret" {
		t.Fatalf("sing-box outbound = %+v", out)
	}
}

func TestShadowTLSCodec(t *testing.T) {
	n, _, err := parseShadowTLS("shadowtls://secret@example.com:443?version=3&sni=cdn.example.com", "")
	if err != nil {
		t.Fatal(err)
	}
	if n.Protocol != "shadowtls" || n.Password != "secret" || n.Extra["shadowtls-version"] != "3" || n.Security.SNI != "cdn.example.com" {
		t.Fatalf("parsed = %+v", n)
	}
	link, err := renderShadowTLS(n)
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := parseShadowTLS(link, "")
	if err != nil || back.Password != "secret" {
		t.Fatalf("round trip = %+v err=%v", back, err)
	}
	out, err := RenderSingBoxOutbound(n, "stls-out")
	if err != nil {
		t.Fatal(err)
	}
	if out["type"] != "shadowtls" || out["password"] != "secret" || out["version"] != 3 {
		t.Fatalf("sing-box outbound = %+v", out)
	}
}
