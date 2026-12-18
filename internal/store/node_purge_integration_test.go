package store

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestPurgeUnreachableFromJobIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	scope, cleanup := newInspectionCenterTenant(t, s, "Inspection Purge")
	defer cleanup()

	nodes := make([]string, 3)
	for i := range nodes {
		nodes[i] = insertInspectionCenterNode(t, s, scope, "purge.example.com")
	}
	jrepo := NewInspectionJobRepository(s)
	irepo := NewInspectionRepository(s)
	job, err := jrepo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
		Name: "purge", NodeIDs: nodes, Checks: []string{"connectivity"}, Concurrency: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := jrepo.ClaimInspectionJobItems(ctx, scope, 10)
	if err != nil || len(claimed) != 3 {
		t.Fatalf("claim = %d, %v", len(claimed), err)
	}
	payloads := []string{
		`{"status":"unknown","data":{"reachable":0,"total":3,"usable":false},"evidence":"unknown: 0/3 reachable"}`,
		`{"status":"unknown","data":{"reachable":0,"total":3,"usable":false},"evidence":"unknown: 0/3 reachable"}`,
		`{"status":"ok","data":{"reachable":3,"total":3,"usable":true},"evidence":"ok: 3/3 reachable"}`,
	}
	for i, item := range claimed {
		insp, err := irepo.Create(ctx, scope, item.NodeID, []string{"connectivity"}, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := irepo.MarkRunning(ctx, scope, insp.ID, insp.RunID); err != nil {
			t.Fatal(err)
		}
		if _, err := irepo.Complete(ctx, scope, insp.ID, insp.RunID, InspectionStatusCompleted,
			map[string]json.RawMessage{"connectivity": json.RawMessage(payloads[i])}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := jrepo.FinishInspectionJobItem(ctx, scope, item.ID, InspectionItemStatusCompleted, insp.ID, insp.RunID, "", ""); err != nil {
			t.Fatal(err)
		}
	}

	deleted, err := irepo.PurgeUnreachableFromJob(ctx, scope, job.ID)
	if err != nil || deleted != 2 {
		t.Fatalf("PurgeUnreachableFromJob = %d, %v; want 2", deleted, err)
	}
	var left int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM nodes WHERE tenant_id=$1`, scope.TenantID).Scan(&left); err != nil || left != 1 {
		t.Fatalf("nodes left = %d, err=%v", left, err)
	}
	var audited int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM node_deletion_audit WHERE tenant_id=$1 AND job_id=$2`, scope.TenantID, job.ID).Scan(&audited); err != nil || audited != 2 {
		t.Fatalf("audited = %d, err=%v", audited, err)
	}
	var snapshot string
	if err := s.pool.QueryRow(ctx, `SELECT snapshot->>'server' FROM node_deletion_audit WHERE job_id=$1 LIMIT 1`, job.ID).Scan(&snapshot); err != nil || snapshot == "" {
		t.Fatalf("snapshot server = %q err=%v", snapshot, err)
	}
}
