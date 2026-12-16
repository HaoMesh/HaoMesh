package store

import (
	"context"
	"testing"
	"time"
)

func TestChainProbeRepositoryIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scope, cleanup := newChainTestTenant(t, s, "Chain Probe")
	defer cleanup()

	ch, err := NewChainRepository(s).Create(ctx, scope, CreateChainInput{
		Name: "Probe",
		Hops: []CreateChainHopInput{
			{Expression: "entry.example.com"},
			{Expression: "exit.example.com"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	repo := NewChainProbeRepository(s)
	created, err := repo.Create(ctx, scope, ch.ID, "https://example.com/generate_204")
	if err != nil {
		t.Fatal(err)
	}
	if created.Status != "pending" || created.ChainID != ch.ID {
		t.Fatalf("created = %+v", created)
	}
	latest, err := repo.LatestForChain(ctx, scope, ch.ID)
	if err != nil || latest == nil || latest.ID != created.ID {
		t.Fatalf("latest = %+v, err = %v", latest, err)
	}

	claimed, err := repo.ClaimPending(ctx, scope.TenantID)
	if err != nil || claimed == nil || claimed.ID != created.ID {
		t.Fatalf("claimed = %+v, err = %v", claimed, err)
	}
	if claimed.Status != "running" || claimed.StartedAt == nil {
		t.Fatalf("claimed state = %+v", claimed)
	}
	if err := repo.Complete(ctx, claimed.ID, 87, "", ""); err != nil {
		t.Fatal(err)
	}
	latest, err = repo.LatestForChain(ctx, scope, ch.ID)
	if err != nil || latest.Status != "success" || latest.LatencyMS == nil || *latest.LatencyMS != 87 {
		t.Fatalf("completed = %+v, err = %v", latest, err)
	}

	// A stale running probe is failed when the gateway restarts.
	stale, err := repo.Create(ctx, scope, ch.ID, "https://example.com/generate_204")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx,
		`UPDATE chain_probe_requests SET status='running', started_at=now()-interval '1 hour' WHERE id=$1`,
		stale.ID); err != nil {
		t.Fatal(err)
	}
	n, err := repo.FailStaleRunning(ctx, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("stale count = %d, want 1", n)
	}
	latest, err = repo.LatestForChain(ctx, scope, ch.ID)
	if err != nil || latest.Status != "failed" || latest.ErrorCode != "probe_interrupted" {
		t.Fatalf("stale result = %+v, err = %v", latest, err)
	}
}
