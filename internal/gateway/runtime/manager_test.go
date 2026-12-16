package runtime

import (
	"bytes"
	"testing"
)

func TestRefreshInstanceAfterReloadUpdatesPoolLimits(t *testing.T) {
	inst := &instance{
		bindingID: "bind-old",
		versionID: "ver-1",
		poolID:    "pool-1",
		base:      []byte("old-yaml"),
		pool: Pool{
			ID:              "pool-1",
			Name:            "Old Name",
			DailyQuotaBytes: 1024,
			RateLimitBPS:    512,
		},
	}

	updatedPool := Pool{
		ID:              "pool-1",
		Name:            "New Name",
		DailyQuotaBytes: 8192,
		RateLimitBPS:    4096,
	}
	nextYAML := []byte("new-yaml")

	refreshInstanceAfterReload(inst, "bind-new", "ver-2", updatedPool, nextYAML)
	nextYAML[0] = 'X' // ensure inst.base is an independent copy

	if inst.bindingID != "bind-new" {
		t.Fatalf("bindingID = %q, want bind-new", inst.bindingID)
	}
	if inst.versionID != "ver-2" {
		t.Fatalf("versionID = %q, want ver-2", inst.versionID)
	}
	if inst.pool.Name != "New Name" {
		t.Fatalf("pool.Name = %q, want New Name", inst.pool.Name)
	}
	if inst.pool.DailyQuotaBytes != 8192 {
		t.Fatalf("pool.DailyQuotaBytes = %d, want 8192", inst.pool.DailyQuotaBytes)
	}
	if inst.pool.RateLimitBPS != 4096 {
		t.Fatalf("pool.RateLimitBPS = %d, want 4096", inst.pool.RateLimitBPS)
	}
	if !bytes.Equal(inst.base, []byte("new-yaml")) {
		t.Fatalf("base = %q, want new-yaml", inst.base)
	}
}
