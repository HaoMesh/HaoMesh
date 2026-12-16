package gateway

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"haomesh/internal/domain"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite gateway golden files")

func goldenNodes() []*domain.Node {
	return []*domain.Node{
		{
			Protocol: "ss",
			Server:   "entry.example.com",
			Port:     8388,
			Method:   "aes-256-gcm",
			Password: "entry-pass",
		},
		{
			Protocol: "trojan",
			Server:   "exit.example.com",
			Port:     443,
			Password: "exit-pass",
			Security: domain.Security{Type: "tls", SNI: "exit.example.com"},
		},
	}
}

func assertGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v (run go test ./internal/gateway -update-golden)", path, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("rendered config differs from %s\n--- got ---\n%s\n--- want ---\n%s", path, got, want)
	}
}

func TestRenderMihomoGolden(t *testing.T) {
	got, err := RenderMihomo(Spec{
		PoolName:   "Golden Pool",
		ListenAddr: "127.0.0.1",
		ListenPort: 17890,
		Username:   "golden-user",
		Password:   "golden-password",
		Nodes:      goldenNodes(),
		Strategy:   StrategyURLTest,
	})
	if err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "mihomo-pool.golden.yaml", got)
}

func TestRenderChainGolden(t *testing.T) {
	got, err := RenderChain(ChainSpec{
		ChainID: "11111111-2222-3333-4444-555555555555",
		Nodes:   goldenNodes(),
	})
	if err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "mihomo-chain.golden.yaml", got)
}

func TestRenderMihomoHostsGolden(t *testing.T) {
	got, err := RenderMihomo(Spec{
		PoolName:   "Golden Hosts",
		ListenAddr: "127.0.0.1",
		ListenPort: 17891,
		Username:   "golden-user",
		Password:   "golden-password",
		Nodes:      goldenNodes(),
		Strategy:   StrategySelect,
		Hosts: map[string]string{
			"api.example.com": "192.0.2.10",
			"cdn.example.com": "2001:db8::10",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "mihomo-hosts.golden.yaml", got)
}
