package model_test

import (
	"os/exec"
	"strings"
	"testing"
)

func importsOf(t *testing.T, pkg string) []string {
	t.Helper()
	out, err := exec.Command("go", "list", "-f", "{{join .Imports \"\\n\"}}", pkg).CombinedOutput()
	if err != nil {
		t.Fatalf("go list %s: %v\n%s", pkg, err, out)
	}
	return strings.Split(string(out), "\n")
}

// TestDeliveryServicesDoNotImportStorageOrSecret locks the P4 boundary: delivery
// and application services operate entirely on neutral model DTOs and tenancy
// scopes; storage and envelope secrets stay behind adapters.
func TestDeliveryServicesDoNotImportStorageOrSecret(t *testing.T) {
	packages := []string{
		"haomesh/internal/chain",
		"haomesh/internal/pool",
		"haomesh/internal/share",
		"haomesh/internal/routing",
		"haomesh/internal/host",
		"haomesh/internal/rules",
		"haomesh/internal/catalog",
		"haomesh/internal/templates",
		"haomesh/internal/workspace",
		"haomesh/internal/detectionplans",
		"haomesh/internal/inspectioncenter",
		"haomesh/internal/gatewayadmin",
		"haomesh/internal/poolusage",
		"haomesh/internal/probes",
	}
	for _, pkg := range packages {
		for _, line := range importsOf(t, pkg) {
			switch strings.TrimSpace(line) {
			case "haomesh/internal/store", "haomesh/internal/secret":
				t.Fatalf("%s imports %s", pkg, line)
			}
		}
	}
}

// TestIngestAndWorkerDoNotImportStorage keeps the ingest pipeline and probe
// worker on their consumer-defined ports. Ingest may own credential sealing
// (internal/secret) because that is its job, but it must not reach into the
// store package.
func TestIngestAndWorkerDoNotImportStorage(t *testing.T) {
	for _, pkg := range []string{"haomesh/internal/ingest", "haomesh/internal/worker"} {
		for _, line := range importsOf(t, pkg) {
			if strings.TrimSpace(line) == "haomesh/internal/store" {
				t.Fatalf("%s imports internal/store", pkg)
			}
		}
	}
}
