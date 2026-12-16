package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestNodeSetEnabledIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Node enabled")
	defer cleanup()
	nodeID := insertPoolTestNode(t, s, scope.TenantID, "toggle.example.com", "Toggle", "private", "T2", "good", true, false, nil)

	repo := NewNodeRepository(s)
	node, err := repo.SetEnabled(ctx, scope, nodeID, false)
	if err != nil {
		t.Fatal(err)
	}
	if node.Enabled {
		t.Fatal("node remained enabled")
	}
	loaded, err := repo.GetByID(ctx, scope, nodeID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Enabled {
		t.Fatal("stored node remained enabled")
	}

	otherScope, otherCleanup := newPoolTestTenant(t, s, "Node enabled other")
	defer otherCleanup()
	if _, err := repo.SetEnabled(ctx, otherScope, nodeID, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant error = %v, want ErrNotFound", err)
	}
}

func TestNodeSetEnabledBulkIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Node enabled bulk")
	defer cleanup()
	first := insertPoolTestNode(t, s, scope.TenantID, "bulk-a.example.com", "A", "private", "T2", "good", true, false, nil)
	second := insertPoolTestNode(t, s, scope.TenantID, "bulk-b.example.com", "B", "private", "T2", "good", true, false, nil)

	repo := NewNodeRepository(s)
	count, err := repo.SetEnabledBulk(ctx, scope, []string{first, second}, false)
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("updated = %d, want 2", count)
	}
	for _, id := range []string{first, second} {
		node, err := repo.GetByID(ctx, scope, id)
		if err != nil {
			t.Fatal(err)
		}
		if node.Enabled {
			t.Fatalf("node %s remained enabled", id)
		}
	}

	otherScope, otherCleanup := newPoolTestTenant(t, s, "Node enabled bulk other")
	defer otherCleanup()
	if _, err := repo.SetEnabledBulk(ctx, otherScope, []string{first}, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant bulk error = %v, want ErrNotFound", err)
	}
	loaded, err := repo.GetByID(ctx, scope, first)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Enabled {
		t.Fatal("cross-tenant rollback did not preserve state")
	}
}
