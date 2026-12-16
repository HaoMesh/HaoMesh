package detectionplans

import (
	"context"
	"sync"
	"testing"
	"time"

	"haomesh/internal/model"
	"haomesh/internal/tenancy"
)

type countingTargetStore struct {
	mu    sync.Mutex
	calls int
}

func (c *countingTargetStore) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

func (c *countingTargetStore) EffectiveByCategory(context.Context, tenancy.Scope) (map[string][]model.DetectionTargetConfig, map[string]bool, error) {
	c.mu.Lock()
	c.calls++
	c.mu.Unlock()
	return map[string][]model.DetectionTargetConfig{}, map[string]bool{}, nil
}

func (c *countingTargetStore) Create(context.Context, tenancy.Scope, model.CreateDetectionTargetInput) (model.DetectionTargetConfig, error) {
	return model.DetectionTargetConfig{}, nil
}

func (c *countingTargetStore) Update(context.Context, tenancy.Scope, string, model.UpdateDetectionTargetInput) (model.DetectionTargetConfig, error) {
	return model.DetectionTargetConfig{}, nil
}

func (c *countingTargetStore) Delete(context.Context, tenancy.Scope, string) error { return nil }

func (c *countingTargetStore) ResetCategory(context.Context, tenancy.Scope, string) error {
	return nil
}

func (c *countingTargetStore) UpsertByCategoryName(context.Context, tenancy.Scope, model.CreateDetectionTargetInput) (model.DetectionTargetConfig, bool, error) {
	return model.DetectionTargetConfig{}, false, nil
}

func (c *countingTargetStore) ListCustom(context.Context, tenancy.Scope) ([]model.DetectionTargetConfig, error) {
	return nil, nil
}

func TestEffectiveTargetsIsCachedPerTenant(t *testing.T) {
	store := &countingTargetStore{}
	svc := NewServiceWithTTL(store, time.Minute)
	scope := tenancy.Scope{TenantID: "tenant-a"}

	for range 5 {
		if _, _, err := svc.EffectiveTargets(context.Background(), scope); err != nil {
			t.Fatal(err)
		}
	}
	if got := store.count(); got != 1 {
		t.Fatalf("EffectiveByCategory calls = %d, want 1", got)
	}

	// A mutation in the same process must drop the entry.
	if _, err := svc.CreateTarget(context.Background(), scope, model.CreateDetectionTargetInput{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.EffectiveTargets(context.Background(), scope); err != nil {
		t.Fatal(err)
	}
	if got := store.count(); got != 2 {
		t.Fatalf("after invalidation calls = %d, want 2", got)
	}

	// A different tenant has its own entry.
	other := tenancy.Scope{TenantID: "tenant-b"}
	if _, _, err := svc.EffectiveTargets(context.Background(), other); err != nil {
		t.Fatal(err)
	}
	if got := store.count(); got != 3 {
		t.Fatalf("second tenant calls = %d, want 3", got)
	}
}

func TestEffectiveTargetsTTLExpires(t *testing.T) {
	store := &countingTargetStore{}
	svc := NewServiceWithTTL(store, time.Millisecond)
	scope := tenancy.Scope{TenantID: "tenant-a"}
	if _, _, err := svc.EffectiveTargets(context.Background(), scope); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	if _, _, err := svc.EffectiveTargets(context.Background(), scope); err != nil {
		t.Fatal(err)
	}
	if got := store.count(); got != 2 {
		t.Fatalf("after TTL calls = %d, want 2", got)
	}
}
