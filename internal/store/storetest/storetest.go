// Package storetest provides an isolated, fully migrated database for
// integration tests that need to manipulate global state (accounts, the
// first-run setup gate). Each call creates its own Postgres schema, applies
// every migration there and drops it afterwards, so a test never touches the
// developer's data in the shared schema.
package storetest

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"

	"haomesh/internal/store"
)

// OpenIsolated returns a store bound to a fresh schema with all migrations
// applied. It skips the test when TEST_DATABASE_URL is not set.
func OpenIsolated(t *testing.T) *store.Store {
	t.Helper()
	raw := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if raw == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	base, err := store.Open(ctx, raw)
	if err != nil {
		t.Fatalf("open base store: %v", err)
	}
	t.Cleanup(base.Close)

	schema := "nh_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := base.Pool().Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = base.Pool().Exec(context.Background(), `DROP SCHEMA `+schema+` CASCADE`)
	})

	scoped, err := store.Open(ctx, scopedURL(t, raw, schema))
	if err != nil {
		t.Fatalf("open scoped store: %v", err)
	}
	t.Cleanup(scoped.Close)

	for _, file := range migrationFiles(t) {
		migration, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", filepath.Base(file), err)
		}
		if _, err := scoped.Pool().Exec(ctx, string(migration)); err != nil {
			t.Fatalf("apply %s: %v", filepath.Base(file), err)
		}
	}
	return scoped
}

// scopedURL adds search_path=<schema> to a Postgres URL.
func scopedURL(t *testing.T, raw, schema string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse TEST_DATABASE_URL: %v", err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

// migrationFiles finds the repository's migrations directory by walking up
// from the test package's working directory.
func migrationFiles(t *testing.T) []string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		candidate := filepath.Join(dir, "migrations")
		if files, err := filepath.Glob(filepath.Join(candidate, "*.up.sql")); err == nil && len(files) > 0 {
			sort.Strings(files)
			return files
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("no migrations directory found above %s", mustGetwd(t))
		}
		dir = parent
	}
}

func mustGetwd(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		return "unknown"
	}
	return wd
}
