package protocol

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"nodehub/internal/domain"
)

func TestMihomoAcceptsRenderedConfigs(t *testing.T) {
	bin := os.Getenv("MIHOMO_BIN")
	if bin == "" {
		t.Skip("MIHOMO_BIN is not set")
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("MIHOMO_BIN: %v", err)
	}
	for _, node := range sampleNodes(t) {
		t.Run(node.Protocol, func(t *testing.T) {
			data, err := RenderClashConfig([]*domain.Node{node})
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			path := filepath.Join(dir, "config.yaml")
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command(bin, "-t", "-d", dir, "-f", path).CombinedOutput()
			if err != nil {
				t.Fatalf("mihomo -t failed: %v\nconfig:\n%s\noutput:\n%s", err, data, out)
			}
		})
	}
}

func TestSingBoxAcceptsRenderedConfigs(t *testing.T) {
	bin := os.Getenv("SING_BOX_BIN")
	if bin == "" {
		t.Skip("SING_BOX_BIN is not set")
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("SING_BOX_BIN: %v", err)
	}
	for _, node := range sampleNodes(t) {
		t.Run(node.Protocol, func(t *testing.T) {
			data, err := RenderSingBoxConfig([]*domain.Node{node})
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			path := filepath.Join(dir, "config.json")
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command(bin, "check", "-c", path).CombinedOutput()
			if err != nil {
				t.Fatalf("sing-box check failed: %v\nconfig:\n%s\noutput:\n%s", err, data, out)
			}
		})
	}
}
