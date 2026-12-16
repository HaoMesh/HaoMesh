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
		"nodehub/internal/share",
		"nodehub/internal/pool",
		"nodehub/internal/chain",
	}
	args := append([]string{"list", "-f", "{{join .Imports \"\\n\"}}"}, packages...)
	out, err := exec.Command("go", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for _, line := range strings.Split(string(out), "\n") {
		switch strings.TrimSpace(line) {
		case "nodehub/internal/delivery/storeadapter",
			"nodehub/internal/credential/storeadapter":
			t.Fatalf("delivery service imports adapter %s", line)
		}
	}
}
