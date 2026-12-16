package delivery_test

import (
	"os/exec"
	"strings"
	"testing"
)

// Delivery services consume ports defined in their own packages. Only
// composition roots may import a store adapter.
func TestDeliveryServicesDoNotImportAdapters(t *testing.T) {
	packages := []string{
		"haomesh/internal/share",
		"haomesh/internal/pool",
		"haomesh/internal/chain",
	}
	args := append([]string{"list", "-f", "{{join .Imports \"\\n\"}}"}, packages...)
	out, err := exec.Command("go", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for _, line := range strings.Split(string(out), "\n") {
		switch strings.TrimSpace(line) {
		case "haomesh/internal/delivery/storeadapter",
			"haomesh/internal/credential/storeadapter":
			t.Fatalf("delivery service imports adapter %s", line)
		}
	}
}
