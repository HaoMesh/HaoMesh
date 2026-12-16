package model_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// apiCompositionFiles are the only API files allowed to build store
// repositories and engines. They live in the API package as its composition
// root; every other handler file must use the application services.
var apiCompositionFiles = map[string]bool{
	"server.go":           true,
	"detection.go":        true,
	"inspection.go":       true,
	"inspection_queue.go": true,
	// auth.go and auth_handlers.go resolve sessions and accounts directly:
	// authentication runs before any tenant scope exists, so it cannot go
	// through the tenant-scoped application services.
	"auth.go":          true,
	"auth_handlers.go": true,
}

// TestAPIHandlersDoNotConstructStoreRepositories keeps new store constructors
// out of handler files, and keeps every non-composition handler on neutral
// model/tenancy DTOs instead of store aliases.
func TestAPIHandlersDoNotConstructStoreRepositories(t *testing.T) {
	pattern := regexp.MustCompile(`\bstore\.New`)
	dir := filepath.Join("..", "api")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if pattern.Match(body) && !apiCompositionFiles[name] {
			t.Fatalf("api/%s constructs a store repository directly; use internal/app", name)
		}
		if !apiCompositionFiles[name] && strings.Contains(string(body), `"haomesh/internal/store"`) {
			t.Fatalf("api/%s imports internal/store; handler files must use model/tenancy DTOs", name)
		}
	}
}
