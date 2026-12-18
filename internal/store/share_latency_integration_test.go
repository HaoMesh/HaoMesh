package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestShareMaxLatencyFilterIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tenantID := uuid.NewString()
	if err := NewTenantRepository(s).EnsureDefault(ctx, Tenant{ID: tenantID, Name: "Share Latency", Slug: "share-lat-" + tenantID[:8]}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = NewTenantRepository(s).Delete(context.Background(), TenantScope{TenantID: tenantID}) })
	scope := TenantScope{TenantID: tenantID}

	fast := insertShareNode(t, s, tenantID, "vless", "fast.example.com", "Fast", "public", nil)
	slow := insertShareNode(t, s, tenantID, "vless", "slow.example.com", "Slow", "public", nil)
	unknown := insertShareNode(t, s, tenantID, "vless", "unknown.example.com", "Unknown", "public", nil)
	if _, err := s.pool.Exec(ctx, `UPDATE nodes SET metric_latency_ms=120 WHERE id=$1`, fast); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE nodes SET metric_latency_ms=800 WHERE id=$1`, slow); err != nil {
		t.Fatal(err)
	}
	_ = unknown // left without metric_latency_ms

	repo := NewShareRepository(s)
	sh, err := repo.Create(ctx, scope, CreateShareInput{
		Name: "latency", Expression: "enabled:true", Format: "clash", TokenHash: testTokenHash(),
		MaxNodes: 100, MaxLatencyMs: 300, AllowPaid: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if sh.MaxLatencyMs != 300 {
		t.Fatalf("created share MaxLatencyMs = %d, want 300", sh.MaxLatencyMs)
	}

	nodes, err := repo.ShareNodesForShare(ctx, scope, sh)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 || nodes[0].ID != fast {
		t.Fatalf("capped share nodes = %d (want only fast 120ms); ids=%v", len(nodes), ids(nodes))
	}

	// 0 clears the cap: every public enabled node comes back (unknown latency included).
	zero := 0
	updated, err := repo.Update(ctx, scope, sh.ID, UpdateShareInput{MaxLatencyMs: &zero})
	if err != nil {
		t.Fatal(err)
	}
	if updated.MaxLatencyMs != 0 {
		t.Fatalf("updated MaxLatencyMs = %d", updated.MaxLatencyMs)
	}
	nodes, err = repo.ShareNodesForShare(ctx, scope, updated)
	if err != nil || len(nodes) != 3 {
		t.Fatalf("uncapped share nodes = %d (want 3), err=%v", len(nodes), err)
	}

	// A negative cap is invalid at the repository boundary.
	neg := -1
	if _, err := repo.Update(ctx, scope, sh.ID, UpdateShareInput{MaxLatencyMs: &neg}); !errors.Is(err, ErrInvalidShare) {
		t.Fatalf("negative cap err = %v, want ErrInvalidShare", err)
	}
	if _, err := repo.Create(ctx, scope, CreateShareInput{
		Name: "bad", Expression: "enabled:true", Format: "clash", TokenHash: testTokenHash(), MaxNodes: 10, MaxLatencyMs: -5,
	}); err == nil {
		t.Fatal("negative MaxLatencyMs create succeeded")
	}
}

func ids(nodes []ProbeNode) []string {
	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, n.ID)
	}
	return out
}
