package runtime_test

import (
	"os/exec"
	"strings"
	"testing"
)

// The reconciler consumes desired state through runtime.Store. Storage and pool
// business types belong to the adapter wired by cmd/gateway.
func TestGatewayRuntimeDoesNotImportStorage(t *testing.T) {
	out, err := exec.Command("go", "list", "-f", "{{join .Imports \"\\n\"}}",
		"haomesh/internal/gateway/runtime").CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for _, line := range strings.Split(string(out), "\n") {
		switch strings.TrimSpace(line) {
		case "haomesh/internal/store", "haomesh/internal/pool":
			t.Fatalf("gateway runtime imports %s; use the runtime.Store port", line)
		}
	}
}
