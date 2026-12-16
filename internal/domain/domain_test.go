package domain

import "testing"

func sampleNode() *Node {
	return &Node{
		Protocol: "vless",
		Server:   "Example.COM",
		Port:     443,
		UUID:     "11111111-1111-1111-1111-111111111111",
		Transport: Transport{
			Type:        "WS",
			Path:        "/ws",
			Host:        "CDN.Example.com",
			ServiceName: "",
		},
		Security: Security{
			Type:        "TLS",
			SNI:         "Example.com",
			Fingerprint: "Chrome",
			ALPN:        []string{"h2", "http/1.1"},
		},
		Extra: map[string]string{"encryption": "none"},
	}
}

func TestComputeIdentityStable(t *testing.T) {
	n := sampleNode()
	key := []byte("test-key")
	h1, err := ComputeIdentity("tenant-a", n, key)
	if err != nil {
		t.Fatal(err)
	}
	h2, err := ComputeIdentity("tenant-a", n, key)
	if err != nil {
		t.Fatal(err)
	}
	if h1 != h2 {
		t.Fatalf("identity is not stable: %s != %s", h1, h2)
	}
}

func TestComputeIdentityTenantScoped(t *testing.T) {
	n := sampleNode()
	key := []byte("test-key")
	a, err := ComputeIdentity("tenant-a", n, key)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ComputeIdentity("tenant-b", n, key)
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("different tenants must not share an identity hash")
	}
}

func TestComputeIdentityCredentialChange(t *testing.T) {
	key := []byte("test-key")
	n1 := sampleNode()
	n2 := sampleNode()
	n2.Password = "different-secret"
	// TUIC/VLESS-style UUID change is the credential; use a password-bearing
	// protocol to make the intent explicit.
	n1.Protocol = "trojan"
	n2.Protocol = "trojan"
	n1.Password = "secret-a"
	n2.Password = "secret-b"
	a, err := ComputeIdentity("tenant-a", n1, key)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ComputeIdentity("tenant-a", n2, key)
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("credential changes must change the identity")
	}
}

func TestNormalizeDefaults(t *testing.T) {
	n := &Node{Protocol: "VLESS", Server: "Example.COM."}
	n.Normalize()
	if n.Server != "example.com" {
		t.Fatalf("server = %q", n.Server)
	}
	if n.Port != 443 {
		t.Fatalf("port = %d", n.Port)
	}
	if n.Transport.Type != "tcp" {
		t.Fatalf("transport = %q", n.Transport.Type)
	}
	if n.Security.Type != "none" {
		t.Fatalf("security = %q", n.Security.Type)
	}
	if n.Transport.Host != "" {
		t.Fatalf("empty transport host normalized to %q", n.Transport.Host)
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name string
		node *Node
		ok   bool
	}{
		{"http", &Node{Protocol: "http", Server: "example.com", Port: 8080}, true},
		{"ss-missing-method", &Node{Protocol: "ss", Server: "example.com", Port: 8388, Password: "p"}, false},
		{"vless-missing-uuid", &Node{Protocol: "vless", Server: "example.com", Port: 443}, false},
		{"trojan-missing-password", &Node{Protocol: "trojan", Server: "example.com", Port: 443}, false},
		{"unknown", &Node{Protocol: "made-up", Server: "example.com", Port: 443}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.node.Validate()
			if tc.ok && err != nil {
				t.Fatalf("expected valid, got %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("expected invalid, got nil")
			}
		})
	}
}

func TestMVPDescriptors(t *testing.T) {
	mvp := MVPDescriptors()
	families := map[string]bool{}
	for _, d := range mvp {
		families[d.Family] = true
	}
	// HTTP and HTTPS are two descriptors in the same family.
	if len(mvp) != 10 {
		t.Fatalf("MVP descriptors = %d, want 10 (9 families, HTTP/HTTPS split)", len(mvp))
	}
	if len(families) != 9 {
		t.Fatalf("MVP families = %d, want 9", len(families))
	}
}
