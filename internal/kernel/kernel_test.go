package kernel

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMainRequiresFlags(t *testing.T) {
	if code := Main(nil); code != 2 {
		t.Fatalf("Main(nil) = %d, want 2", code)
	}
}

func TestMainValidatesConfig(t *testing.T) {
	dir := t.TempDir()
	config := `mixed-port: 0
mode: rule
log-level: warning
proxies:
  - {name: "test", type: "http", server: "127.0.0.1", port: 8080}
proxy-groups:
  - {name: PROXY, type: select, proxies: ["test"]}
rules:
  - MATCH,PROXY
`
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := Main([]string{"-t", "-d", dir, "-f", path}); code != 0 {
		t.Fatalf("Main(test) = %d, want 0", code)
	}
}
