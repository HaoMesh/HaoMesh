package credential_test

import (
	"os/exec"
	"strings"
	"testing"
)

// Delivery services receive node credentials through credential.Resolver.
// Only the adapter package may depend on the envelope secret implementation.
func TestDeliveryServicesDoNotImportSecret(t *testing.T) {
	packages := []string{
		"nodehub/internal/credential",
		"nodehub/internal/share",
		"nodehub/internal/chain",
		"nodehub/internal/pool",
	}
	args := append([]string{"list", "-f", "{{join .Imports \"\\n\"}}"}, packages...)
	out, err := exec.Command("go", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.TrimSpace(line) == "nodehub/internal/secret" {
			t.Fatalf("delivery service imports secret directly; use credential.Resolver instead")
		}
	}
}
