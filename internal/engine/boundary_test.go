package engine_test

import (
	"os/exec"
	"strings"
	"testing"
)

// The engine core may depend on domain, protocol, netguard and tenancy, but
// never on storage or secret. Storage/secret belong to adapter packages wired
// by the composition roots.
func TestEngineCoreDoesNotDependOnStorage(t *testing.T) {
	packages := []string{
		"nodehub/internal/engine/runtime",
		"nodehub/internal/engine/mihomo",
		"nodehub/internal/engine/detection",
		"nodehub/internal/engine/inspection",
	}
	args := append([]string{"list", "-deps", "-f", "{{.ImportPath}}"}, packages...)
	out, err := exec.Command("go", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for _, line := range strings.Split(string(out), "\n") {
		switch strings.TrimSpace(line) {
		case "nodehub/internal/store", "nodehub/internal/secret":
			t.Fatalf("engine core imports %s; move the adapter to the composition root", line)
		}
	}
}
