package store

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestArchivedNodesAreNotClaimed(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	tenantID := uuid.NewString()
	tenants := NewTenantRepository(s)
	if err := tenants.EnsureDefault(ctx, Tenant{ID: tenantID, Name: "Archived Probe Test", Slug: "archived-probe-" + tenantID[:8]}); err != nil {
		t.Fatal(err)
	}
	scope := TenantScope{TenantID: tenantID}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	nodeID := uuid.NewString()
	insertProbeNode(t, ctx, s, tenantID, nodeID, "vless", true)
	if _, err := s.pool.Exec(ctx,
		`UPDATE nodes SET tier='archived', archived_at=now() WHERE tenant_id=$1 AND id=$2`,
		tenantID, nodeID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO probe_schedule (tenant_id,node_id,next_probe_at,state)
		 VALUES ($1,$2,now()-interval '1 minute','pending')`, tenantID, nodeID); err != nil {
		t.Fatal(err)
	}

	repo := NewProbeRepository(s)
	targets, err := repo.ClaimDue(ctx, scope, 10, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 0 {
		t.Fatalf("claimed %d archived targets, want 0", len(targets))
	}
	if err := repo.DeleteSchedule(ctx, scope, nodeID); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := s.pool.QueryRow(ctx,
		`SELECT state FROM probe_schedule WHERE tenant_id=$1 AND node_id=$2`,
		tenantID, nodeID).Scan(&state); err == nil {
		t.Fatalf("schedule row still exists in state %q", state)
	}
}
