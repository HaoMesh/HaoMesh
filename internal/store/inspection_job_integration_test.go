package store

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"haomesh/internal/model"
)

func insertInspectionCenterNode(t *testing.T, s *Store, scope TenantScope, server string) string {
	t.Helper()
	nodeID := uuid.NewString()
	if _, err := s.pool.Exec(context.Background(),
		`INSERT INTO nodes (id, tenant_id, protocol, server, port, identity_hash, display_name)
		 VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		nodeID, scope.TenantID, "http", server, 443, uuid.NewString(), server); err != nil {
		t.Fatalf("insert inspection center node: %v", err)
	}
	return nodeID
}

func newInspectionCenterTenant(t *testing.T, s *Store, name string) (TenantScope, func()) {
	t.Helper()
	scope, cleanup := newDetectionTestTenant(t, s, name)
	return scope, cleanup
}

func TestInspectionJobRepositoryIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	scope, cleanup := newInspectionCenterTenant(t, s, "Inspection Job Store")
	defer cleanup()

	first := insertInspectionCenterNode(t, s, scope, "scope-a.example.com")
	second := insertInspectionCenterNode(t, s, scope, "scope-b.example.com")
	blocked := insertInspectionCenterNode(t, s, scope, "scope-blocked.example.com")
	if _, err := s.pool.Exec(ctx,
		`UPDATE nodes SET tag_keys='{flag:blocked}' WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, blocked); err != nil {
		t.Fatal(err)
	}

	repo := NewInspectionJobRepository(s)
	job, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
		Name: "scope batch", Scope: "scope", Checks: []string{"ip_properties"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if job.Total != 2 || job.Queued != 2 || job.Status != InspectionJobStatusQueued ||
		job.ScopeExpression != "scope" || len(job.Checks) != 1 {
		t.Fatalf("scope job = %+v", job)
	}
	got, items, err := repo.GetInspectionJob(ctx, scope, job.ID, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != job.ID || len(items) != 2 {
		t.Fatalf("get job = %+v items=%d", got, len(items))
	}
	seen := map[string]bool{}
	for _, item := range items {
		if item.Status != InspectionItemStatusQueued || item.NodeName == "" || item.NodeServer == "" {
			t.Fatalf("item = %+v", item)
		}
		if item.NodeID == blocked {
			t.Fatalf("flag:blocked node was enqueued: %+v", item)
		}
		seen[item.NodeID] = true
	}
	if !seen[first] || !seen[second] {
		t.Fatalf("scope items = %+v", items)
	}

	// Explicit node ids are de-duplicated and preserve request order.
	deduped, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
		Name: "explicit", NodeIDs: []string{second, first, second}, Checks: []string{"ip_properties"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, explicitItems, err := repo.GetInspectionJob(ctx, scope, deduped.ID, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	if deduped.Total != 2 || len(explicitItems) != 2 ||
		explicitItems[0].NodeID != second || explicitItems[1].NodeID != first {
		t.Fatalf("deduped = %+v items=%+v", deduped, explicitItems)
	}

	// Exactly one of scope and nodeIds is required.
	if _, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
		Name: "neither", Checks: []string{"ip_properties"},
	}); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("neither scope nor nodes = %v", err)
	}
	if _, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
		Name: "both", Scope: "scope", NodeIDs: []string{first}, Checks: []string{"ip_properties"},
	}); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("both scope and nodes = %v", err)
	}

	// Missing, cross-tenant and malformed node ids are invalid_nodes.
	otherScope, otherCleanup := newInspectionCenterTenant(t, s, "Inspection Job Other")
	defer otherCleanup()
	otherNode := insertInspectionCenterNode(t, s, otherScope, "other.example.com")
	for _, ids := range [][]string{{uuid.NewString()}, {otherNode}, {"not-a-uuid"}} {
		if _, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
			Name: "bad node", NodeIDs: ids, Checks: []string{"ip_properties"},
		}); !errors.Is(err, ErrInvalidNodes) {
			t.Fatalf("node ids %v = %v, want ErrInvalidNodes", ids, err)
		}
	}
	tooMany := make([]string, MaxInspectionJobNodes+1)
	for i := range tooMany {
		tooMany[i] = uuid.NewString()
	}
	if _, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
		Name: "too many", NodeIDs: tooMany, Checks: []string{"ip_properties"},
	}); !errors.Is(err, ErrTooManyNodes) {
		t.Fatalf("too many node ids = %v", err)
	}

	// A scope with no matches still creates an observable completed job.
	empty, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
		Name: "empty", Scope: "no-such-node", Checks: []string{"ip_properties"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if empty.Total != 0 || empty.Status != InspectionJobStatusCompleted ||
		empty.FinishedAt == nil || empty.StartedAt == nil || empty.Queued != 0 {
		t.Fatalf("empty job = %+v", empty)
	}

	// List is tenant-scoped, filters status and exposes the counts.
	jobs, err := repo.ListInspectionJobs(ctx, scope, 50, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 3 {
		t.Fatalf("list jobs = %+v", jobs)
	}
	for _, listed := range jobs {
		if listed.ID == job.ID && (listed.Queued != 2 || listed.Total != 2) {
			t.Fatalf("listed counts = %+v", listed)
		}
	}
	completedJobs, err := repo.ListInspectionJobs(ctx, scope, 50, 0, InspectionJobStatusCompleted)
	if err != nil {
		t.Fatal(err)
	}
	for _, listed := range completedJobs {
		if listed.Status != InspectionJobStatusCompleted {
			t.Fatalf("status filter = %+v", listed)
		}
	}
	otherJobs, err := repo.ListInspectionJobs(ctx, otherScope, 50, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(otherJobs) != 0 {
		t.Fatalf("cross-tenant list = %+v", otherJobs)
	}

	// Cross-tenant access is indistinguishable from a missing job.
	if _, _, err := repo.GetInspectionJob(ctx, otherScope, job.ID, 100, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant get = %v", err)
	}
	if _, err := repo.CancelInspectionJob(ctx, otherScope, job.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant cancel = %v", err)
	}
}

func TestInspectionJobClaimFinishIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	scope, cleanup := newInspectionCenterTenant(t, s, "Inspection Claim Store")
	defer cleanup()

	nodes := make([]string, 4)
	for i := range nodes {
		nodes[i] = insertInspectionCenterNode(t, s, scope, "claim.example.com")
	}
	repo := NewInspectionJobRepository(s)
	job, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
		Name: "claim", NodeIDs: nodes, Checks: []string{"ip_properties"},
	})
	if err != nil {
		t.Fatal(err)
	}

	claimed, err := repo.ClaimInspectionJobItems(ctx, scope, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 2 || claimed[0].ID == claimed[1].ID || len(claimed[0].Checks) != 1 {
		t.Fatalf("first claim = %+v", claimed)
	}
	running, _, err := repo.GetInspectionJob(ctx, scope, job.ID, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	if running.Status != InspectionJobStatusRunning || running.Running != 2 || running.Queued != 2 ||
		running.StartedAt == nil {
		t.Fatalf("running job = %+v", running)
	}
	// The batch concurrency (default 2) is already saturated: claiming again
	// must not mark queued items running before a slot frees up.
	if blocked, err := repo.ClaimInspectionJobItems(ctx, scope, 10); err != nil || len(blocked) != 0 {
		t.Fatalf("claim beyond concurrency = %+v, %v", blocked, err)
	}

	// completed, failed -> frees both slots, so the remaining two are claimed.
	if _, _, err := repo.FinishInspectionJobItem(ctx, scope, claimed[0].ID, InspectionItemStatusCompleted,
		uuid.NewString(), uuid.NewString(), "", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.FinishInspectionJobItem(ctx, scope, claimed[1].ID, InspectionItemStatusFailed,
		"", "", "run_failed", "boom"); err != nil {
		t.Fatal(err)
	}
	secondClaim, err := repo.ClaimInspectionJobItems(ctx, scope, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(secondClaim) != 2 {
		t.Fatalf("second claim = %+v", secondClaim)
	}
	if none, err := repo.ClaimInspectionJobItems(ctx, scope, 10); err != nil || len(none) != 0 {
		t.Fatalf("third claim = %+v, %v", none, err)
	}

	// skipped, failed -> partial (completed 1, failed 2, skipped 1).
	if _, _, err := repo.FinishInspectionJobItem(ctx, scope, secondClaim[0].ID, InspectionItemStatusSkipped,
		"", "", "inspection_in_progress", "busy"); err != nil {
		t.Fatal(err)
	}
	_, partial, err := repo.FinishInspectionJobItem(ctx, scope, secondClaim[1].ID, InspectionItemStatusFailed,
		"", "", "run_failed", "boom")
	if err != nil {
		t.Fatal(err)
	}
	if partial.Status != InspectionJobStatusPartial || partial.Completed != 1 ||
		partial.Failed != 2 || partial.Skipped != 1 || partial.FinishedAt == nil {
		t.Fatalf("partial job = %+v", partial)
	}
	// Finishing an already terminal item is idempotent.
	again, _, err := repo.FinishInspectionJobItem(ctx, scope, claimed[0].ID, InspectionItemStatusFailed,
		"", "", "ignored", "")
	if err != nil || again.Status != InspectionItemStatusCompleted {
		t.Fatalf("idempotent finish = %+v, %v", again, err)
	}

	// All failed -> failed.
	failedJob, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
		Name: "all failed", NodeIDs: []string{nodes[0]}, Checks: []string{"ip_properties"},
	})
	if err != nil {
		t.Fatal(err)
	}
	failedClaim, err := repo.ClaimInspectionJobItems(ctx, scope, 10)
	if err != nil {
		t.Fatal(err)
	}
	_, allFailed, err := repo.FinishInspectionJobItem(ctx, scope, failedClaim[0].ID,
		InspectionItemStatusFailed, "", "", "run_failed", "boom")
	if err != nil {
		t.Fatal(err)
	}
	if allFailed.ID != failedJob.ID || allFailed.Status != InspectionJobStatusFailed || allFailed.Failed != 1 {
		t.Fatalf("all failed job = %+v", allFailed)
	}

	// All completed -> completed.
	okJob, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
		Name: "all completed", NodeIDs: []string{nodes[0]}, Checks: []string{"ip_properties"},
	})
	if err != nil {
		t.Fatal(err)
	}
	okClaim, err := repo.ClaimInspectionJobItems(ctx, scope, 10)
	if err != nil {
		t.Fatal(err)
	}
	_, allOK, err := repo.FinishInspectionJobItem(ctx, scope, okClaim[0].ID,
		InspectionItemStatusCompleted, "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if allOK.ID != okJob.ID || allOK.Status != InspectionJobStatusCompleted || allOK.Completed != 1 {
		t.Fatalf("all completed job = %+v", allOK)
	}
}

func TestInspectionJobCancelAndReclaimIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	scope, cleanup := newInspectionCenterTenant(t, s, "Inspection Cancel Store")
	defer cleanup()

	nodes := make([]string, 3)
	for i := range nodes {
		nodes[i] = insertInspectionCenterNode(t, s, scope, "cancel.example.com")
	}
	repo := NewInspectionJobRepository(s)
	job, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
		Name: "cancel", NodeIDs: nodes, Checks: []string{"ip_properties"},
	})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := repo.ClaimInspectionJobItems(ctx, scope, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim = %+v, %v", claimed, err)
	}
	cancelled, err := repo.CancelInspectionJob(ctx, scope, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Status != InspectionJobStatusRunning || cancelled.Running != 1 ||
		cancelled.Cancelled != 2 || cancelled.Queued != 0 {
		t.Fatalf("cancel with running item = %+v", cancelled)
	}
	_, finished, err := repo.FinishInspectionJobItem(ctx, scope, claimed[0].ID,
		InspectionItemStatusCompleted, "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if finished.Status != InspectionJobStatusPartial || finished.Completed != 1 ||
		finished.Cancelled != 2 || finished.FinishedAt == nil {
		t.Fatalf("finished after cancel = %+v", finished)
	}

	// A cancelled job with no running items ends as cancelled.
	cancelJob, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
		Name: "cancel all", NodeIDs: nodes, Checks: []string{"ip_properties"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cancelledJob, err := repo.CancelInspectionJob(ctx, scope, cancelJob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cancelledJob.Status != InspectionJobStatusCancelled || cancelledJob.Cancelled != 3 ||
		cancelledJob.FinishedAt == nil {
		t.Fatalf("cancelled job = %+v", cancelledJob)
	}

	// Stale running items become failed(stale) and re-aggregate the job.
	staleJob, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
		Name: "stale", NodeIDs: []string{nodes[0]}, Checks: []string{"ip_properties"},
	})
	if err != nil {
		t.Fatal(err)
	}
	staleClaim, err := repo.ClaimInspectionJobItems(ctx, scope, 10)
	if err != nil || len(staleClaim) != 1 {
		t.Fatalf("stale claim = %+v, %v", staleClaim, err)
	}
	if _, err := s.pool.Exec(ctx,
		`UPDATE inspection_job_items SET started_at=now() - interval '2 hours' WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, staleClaim[0].ID); err != nil {
		t.Fatal(err)
	}
	reclaimed, err := repo.ReclaimStaleInspectionItems(ctx, scope, time.Now().UTC().Add(-time.Hour))
	if err != nil || reclaimed != 1 {
		t.Fatalf("reclaim = %d, %v", reclaimed, err)
	}
	stale, _, err := repo.GetInspectionJob(ctx, scope, staleJob.ID, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	if stale.Status != InspectionJobStatusFailed || stale.Failed != 1 {
		t.Fatalf("stale job = %+v", stale)
	}
	_, staleItems, err := repo.GetInspectionJob(ctx, scope, staleJob.ID, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	if staleItems[0].ErrorCode == nil || *staleItems[0].ErrorCode != "stale" {
		t.Fatalf("stale item = %+v", staleItems[0])
	}
}

func TestInspectionJobConcurrentClaimIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	scope, cleanup := newInspectionCenterTenant(t, s, "Inspection Concurrent Claim")
	defer cleanup()

	nodes := make([]string, 10)
	for i := range nodes {
		nodes[i] = insertInspectionCenterNode(t, s, scope, "concurrent.example.com")
	}
	repo := NewInspectionJobRepository(s)
	job, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
		Name: "concurrent", NodeIDs: nodes, Checks: []string{"ip_properties"},
		Concurrency: len(nodes),
	})
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	claimedIDs := map[int64]struct{}{}
	errCh := make(chan error, 5)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			items, err := repo.ClaimInspectionJobItems(ctx, scope, 2)
			if err != nil {
				errCh <- err
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, item := range items {
				claimedIDs[item.ID] = struct{}{}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	if len(claimedIDs) != 10 {
		t.Fatalf("claimed %d unique items, want 10", len(claimedIDs))
	}
	if rest, err := repo.ClaimInspectionJobItems(ctx, scope, 10); err != nil || len(rest) != 0 {
		t.Fatalf("post-concurrency claim = %+v, %v", rest, err)
	}
	got, _, err := repo.GetInspectionJob(ctx, scope, job.ID, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.Running != 10 || got.Status != InspectionJobStatusRunning {
		t.Fatalf("concurrent job = %+v", got)
	}
}

func TestInspectionJobConcurrentFinishIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	scope, cleanup := newInspectionCenterTenant(t, s, "Inspection Concurrent Finish")
	defer cleanup()

	const itemsPerJob = 8
	const rounds = 20
	nodes := make([]string, itemsPerJob)
	for i := range nodes {
		nodes[i] = insertInspectionCenterNode(t, s, scope, "finish.example.com")
	}
	repo := NewInspectionJobRepository(s)
	for round := 0; round < rounds; round++ {
		job, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
			Name: "concurrent finish", NodeIDs: nodes, Checks: []string{"ip_properties"},
			Concurrency: itemsPerJob,
		})
		if err != nil {
			t.Fatalf("round %d create: %v", round, err)
		}
		claimed, err := repo.ClaimInspectionJobItems(ctx, scope, len(nodes))
		if err != nil || len(claimed) != len(nodes) {
			t.Fatalf("round %d claim = %d, %v", round, len(claimed), err)
		}
		var wg sync.WaitGroup
		errCh := make(chan error, len(claimed))
		start := make(chan struct{})
		for _, item := range claimed {
			item := item
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if _, _, err := repo.FinishInspectionJobItem(ctx, scope, item.ID,
					InspectionItemStatusCompleted, "", "", "", ""); err != nil {
					errCh <- err
				}
			}()
		}
		close(start)
		wg.Wait()
		close(errCh)
		for err := range errCh {
			t.Fatal(err)
		}
		got, _, err := repo.GetInspectionJob(ctx, scope, job.ID, 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != InspectionJobStatusCompleted || got.Completed != itemsPerJob ||
			got.Running != 0 || got.Queued != 0 || got.FinishedAt == nil {
			t.Fatalf("round %d: job = %+v", round, got)
		}
	}
}

func TestInspectionJobFinishRepairsStaleStatusIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	scope, cleanup := newInspectionCenterTenant(t, s, "Inspection Finish Repair")
	defer cleanup()

	nodeID := insertInspectionCenterNode(t, s, scope, "repair.example.com")
	repo := NewInspectionJobRepository(s)
	job, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
		Name: "repair", NodeIDs: []string{nodeID}, Checks: []string{"ip_properties"},
	})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := repo.ClaimInspectionJobItems(ctx, scope, 10)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim = %+v, %v", claimed, err)
	}
	if _, _, err := repo.FinishInspectionJobItem(ctx, scope, claimed[0].ID,
		InspectionItemStatusCompleted, "", "", "", ""); err != nil {
		t.Fatal(err)
	}

	// Simulate the pre-fix lost update: every item is terminal but the job row
	// still says running with no finished_at.
	if _, err := s.pool.Exec(ctx,
		`UPDATE inspection_jobs SET status='running', finished_at=NULL WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, job.ID); err != nil {
		t.Fatal(err)
	}

	// A retried (idempotent) finish must recompute and repair the job.
	item, repaired, err := repo.FinishInspectionJobItem(ctx, scope, claimed[0].ID,
		InspectionItemStatusCompleted, "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if item.Status != InspectionItemStatusCompleted {
		t.Fatalf("item = %+v", item)
	}
	if repaired.Status != InspectionJobStatusCompleted || repaired.Completed != 1 || repaired.FinishedAt == nil {
		t.Fatalf("repaired job = %+v", repaired)
	}
}

func TestInspectionJobLimitIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	scope, cleanup := newInspectionCenterTenant(t, s, "Inspection Limit Store")
	defer cleanup()

	nodeID := insertInspectionCenterNode(t, s, scope, "limit.example.com")
	repo := NewInspectionJobRepository(s)
	var first *InspectionJob
	for i := 0; i < MaxActiveInspectionJobs; i++ {
		job, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
			Name: "limit", NodeIDs: []string{nodeID}, Checks: []string{"ip_properties"},
		})
		if err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
		if first == nil {
			first = job
		}
	}
	if _, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
		Name: "over limit", NodeIDs: []string{nodeID}, Checks: []string{"ip_properties"},
	}); !errors.Is(err, ErrJobLimit) {
		t.Fatalf("over limit = %v, want ErrJobLimit", err)
	}
	if _, err := repo.CancelInspectionJob(ctx, scope, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
		Name: "after cancel", NodeIDs: []string{nodeID}, Checks: []string{"ip_properties"},
	}); err != nil {
		t.Fatalf("create after cancel: %v", err)
	}
}

func TestInspectionScheduleRepositoryIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	scope, cleanup := newInspectionCenterTenant(t, s, "Inspection Schedule Store")
	defer cleanup()

	nodeA := insertInspectionCenterNode(t, s, scope, "sched-a.example.com")
	nodeB := insertInspectionCenterNode(t, s, scope, "sched-b.example.com")
	_ = nodeB
	repo := NewInspectionScheduleRepository(s)
	schedule, err := repo.CreateInspectionSchedule(ctx, scope, CreateInspectionScheduleInput{
		Name: "nightly", ScopeExpression: "sched-", Checks: []string{"ip_properties"},
		IntervalSec: 300, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if schedule.NextRunAt == nil || schedule.LastRunAt != nil || schedule.IntervalSec != 300 {
		t.Fatalf("created schedule = %+v", schedule)
	}
	if _, err := repo.CreateInspectionSchedule(ctx, scope, CreateInspectionScheduleInput{
		Name: "NIGHTLY", ScopeExpression: "sched-", Checks: []string{"ip_properties"},
		IntervalSec: 300, Enabled: true,
	}); !errors.Is(err, model.ErrNameConflict) {
		t.Fatalf("duplicate name = %v", err)
	}
	if _, err := repo.CreateInspectionSchedule(ctx, scope, CreateInspectionScheduleInput{
		Name: "fast", ScopeExpression: "sched-", Checks: []string{"ip_properties"},
		IntervalSec: 60, Enabled: true,
	}); !errors.Is(err, ErrInvalidSchedule) {
		t.Fatalf("short interval = %v", err)
	}

	listed, err := repo.ListInspectionSchedules(ctx, scope)
	if err != nil || len(listed) != 1 || listed[0].ID != schedule.ID {
		t.Fatalf("list schedules = %+v, %v", listed, err)
	}
	updated, err := repo.UpdateInspectionSchedule(ctx, scope, schedule.ID, UpdateInspectionScheduleInput{
		Name:        ptrString("nightly-v2"),
		IntervalSec: ptrInt(600),
		Enabled:     ptrBool(false),
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "nightly-v2" || updated.IntervalSec != 600 || updated.Enabled || updated.NextRunAt != nil {
		t.Fatalf("updated schedule = %+v", updated)
	}
	updated, err = repo.UpdateInspectionSchedule(ctx, scope, schedule.ID, UpdateInspectionScheduleInput{
		Enabled: ptrBool(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !updated.Enabled || updated.NextRunAt == nil {
		t.Fatalf("re-enabled schedule = %+v", updated)
	}

	// Force the schedule due and let the atomic due runner claim it.
	if _, err := s.pool.Exec(ctx,
		`UPDATE inspection_schedules SET next_run_at=now() - interval '1 minute' WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, schedule.ID); err != nil {
		t.Fatal(err)
	}
	runs, err := repo.RunDueInspectionSchedules(ctx, scope, time.Now().UTC(), 10)
	if err != nil || len(runs) != 1 || runs[0].Schedule.ID != schedule.ID || runs[0].Job == nil {
		t.Fatalf("due runs = %+v, %v", runs, err)
	}
	if runs[0].Job.Total != 2 || runs[0].Schedule.LastRunAt == nil || runs[0].Schedule.NextRunAt == nil ||
		!runs[0].Schedule.NextRunAt.After(*runs[0].Schedule.LastRunAt) {
		t.Fatalf("due run schedule=%+v job=%+v", runs[0].Schedule, runs[0].Job)
	}
	// next_run_at moved past now, so a second runner finds nothing due.
	if again, err := repo.RunDueInspectionSchedules(ctx, scope, time.Now().UTC(), 10); err != nil || len(again) != 0 {
		t.Fatalf("second due run = %+v, %v", again, err)
	}

	job, advanced, err := repo.RunInspectionScheduleNow(ctx, scope, schedule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.Total != 2 || job.Status != InspectionJobStatusQueued || len(job.Checks) != 1 {
		t.Fatalf("run-now job = %+v", job)
	}
	if advanced.LastRunAt == nil || advanced.NextRunAt == nil {
		t.Fatalf("run-now schedule = %+v", advanced)
	}

	// A zero-node schedule still produces an observable completed job.
	emptySchedule, err := repo.CreateInspectionSchedule(ctx, scope, CreateInspectionScheduleInput{
		Name: "empty", ScopeExpression: "no-such-node", Checks: []string{"ip_properties"},
		IntervalSec: 300, Enabled: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	emptyJob, _, err := repo.RunInspectionScheduleNow(ctx, scope, emptySchedule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if emptyJob.Total != 0 || emptyJob.Status != InspectionJobStatusCompleted {
		t.Fatalf("empty schedule job = %+v", emptyJob)
	}

	// Cross-tenant access is 404-equivalent for every schedule operation.
	otherScope, otherCleanup := newInspectionCenterTenant(t, s, "Inspection Schedule Other")
	defer otherCleanup()
	if _, err := repo.GetInspectionSchedule(ctx, otherScope, schedule.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant get = %v", err)
	}
	if _, err := repo.UpdateInspectionSchedule(ctx, otherScope, schedule.ID, UpdateInspectionScheduleInput{
		Name: ptrString("stolen"),
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant update = %v", err)
	}
	if err := repo.DeleteInspectionSchedule(ctx, otherScope, schedule.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant delete = %v", err)
	}
	if err := repo.DeleteInspectionSchedule(ctx, scope, schedule.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteInspectionSchedule(ctx, scope, schedule.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete = %v", err)
	}
	_ = nodeA
}

func TestInspectionScheduleSingleFlightIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	scope, cleanup := newInspectionCenterTenant(t, s, "Inspection Schedule Single Flight")
	defer cleanup()

	insertInspectionCenterNode(t, s, scope, "single-flight.example.com")
	repo := NewInspectionScheduleRepository(s)
	schedule, err := repo.CreateInspectionSchedule(ctx, scope, CreateInspectionScheduleInput{
		Name: "due-race", ScopeExpression: "single-flight", Checks: []string{"ip_properties"},
		IntervalSec: 300, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx,
		`UPDATE inspection_schedules SET next_run_at=now() - interval '1 minute' WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, schedule.ID); err != nil {
		t.Fatal(err)
	}

	const runners = 4
	var wg sync.WaitGroup
	errCh := make(chan error, runners)
	start := make(chan struct{})
	for i := 0; i < runners; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := repo.RunDueInspectionSchedules(ctx, scope, time.Now().UTC(), 10); err != nil {
				errCh <- err
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}

	var jobs int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*)::int FROM inspection_jobs WHERE tenant_id=$1 AND name=$2`,
		scope.TenantID, "due-race").Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if jobs != 1 {
		t.Fatalf("concurrent due runners created %d jobs, want 1", jobs)
	}
	got, err := repo.GetInspectionSchedule(ctx, scope, schedule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.LastRunAt == nil || got.NextRunAt == nil || !got.NextRunAt.After(time.Now().UTC()) {
		t.Fatalf("schedule after concurrent run = %+v", got)
	}
}

func TestInspectionScopeExpansionLimitIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	scope, cleanup := newInspectionCenterTenant(t, s, "Inspection Scope Limit")
	defer cleanup()

	if _, err := s.pool.Exec(ctx,
		`INSERT INTO nodes (id, tenant_id, protocol, server, port, identity_hash)
		 SELECT gen_random_uuid(), $1, 'http', 'bulk.example.com', 443, gen_random_uuid()::text
		 FROM generate_series(1, $2)`, scope.TenantID, MaxInspectionJobNodes+1); err != nil {
		t.Fatal(err)
	}
	repo := NewInspectionJobRepository(s)
	if _, err := repo.CreateInspectionJob(ctx, scope, CreateInspectionJobInput{
		Name: "bulk", Scope: "bulk.example.com", Checks: []string{"ip_properties"},
	}); !errors.Is(err, ErrTooManyNodes) {
		t.Fatalf("scope over limit = %v, want ErrTooManyNodes", err)
	}
}

func TestInspectionJobValidationIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope, cleanup := newInspectionCenterTenant(t, s, "Inspection Validation")
	defer cleanup()
	nodeID := insertInspectionCenterNode(t, s, scope, "validate.example.com")
	repo := NewInspectionJobRepository(s)

	for _, in := range []CreateInspectionJobInput{
		{Name: "", NodeIDs: []string{nodeID}, Checks: []string{"ip_properties"}},
		{Name: strings128(), NodeIDs: []string{nodeID}, Checks: []string{"ip_properties"}},
		{Name: "bad\x01name", NodeIDs: []string{nodeID}, Checks: []string{"ip_properties"}},
		{Name: "checks", NodeIDs: []string{nodeID}},
		{Name: "bad scope", Scope: "(", Checks: []string{"ip_properties"}},
	} {
		if _, err := repo.CreateInspectionJob(ctx, scope, in); err == nil {
			t.Fatalf("invalid input accepted: %+v", in)
		}
	}
}

func ptrString(v string) *string { return &v }
func ptrInt(v int) *int          { return &v }
func ptrBool(v bool) *bool       { return &v }

func strings128() string {
	out := make([]byte, 129)
	for i := range out {
		out[i] = 'a'
	}
	return string(out)
}
