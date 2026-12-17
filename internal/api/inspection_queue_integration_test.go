package api

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"haomesh/internal/engine/inspection"
	"haomesh/internal/store"
)

func (f *inspectionFixture) newTestQueue(engine *inspection.Engine) *InspectionQueue {
	q := newInspectionQueue(f.server.cfg, f.st, testLogger())
	q.exec.testEngine = engine
	q.tenantID = f.tenantID
	return q
}

func TestInspectionQueueRunsBatchIntegration(t *testing.T) {
	f := newInspectionFixture(t)
	defer f.cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope := store.TenantScope{TenantID: f.tenantID}
	nodeIDs := make([]string, 5)
	for i := range nodeIDs {
		nodeIDs[i] = f.insertNode(t, f.tenantID, "queue.example.com")
	}
	repo := store.NewInspectionJobRepository(f.st)
	job, err := repo.CreateInspectionJob(ctx, scope, store.CreateInspectionJobInput{
		Name: "batch", NodeIDs: nodeIDs, Checks: []string{"ip_properties"},
	})
	if err != nil {
		t.Fatal(err)
	}
	q := f.newTestQueue(f.server.inspectionExec.testEngine)
	deadline := time.Now().Add(10 * time.Second)
	var finished *store.InspectionJob
	for {
		q.runItemsOnce(ctx)
		q.wait()
		finished, _, err = repo.GetInspectionJob(ctx, scope, job.ID, 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		switch finished.Status {
		case store.InspectionJobStatusCompleted, store.InspectionJobStatusPartial,
			store.InspectionJobStatusFailed, store.InspectionJobStatusCancelled:
		default:
			if time.Now().After(deadline) {
				t.Fatalf("job did not finish: %+v", finished)
			}
			time.Sleep(10 * time.Millisecond)
			continue
		}
		break
	}
	if finished.Status != store.InspectionJobStatusCompleted || finished.Completed != 5 ||
		finished.Total != 5 || finished.FinishedAt == nil || finished.StartedAt == nil {
		t.Fatalf("finished job = %+v", finished)
	}
	var inspections int
	if err := f.st.Pool().QueryRow(ctx,
		`SELECT count(*) FROM node_inspections WHERE tenant_id=$1`, f.tenantID).Scan(&inspections); err != nil {
		t.Fatal(err)
	}
	if inspections != 5 {
		t.Fatalf("node_inspections rows = %d, want 5", inspections)
	}
	_, items, err := repo.GetInspectionJob(ctx, scope, job.ID, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Status != store.InspectionItemStatusCompleted || item.InspectionID == nil || item.RunID == nil {
			t.Fatalf("item = %+v", item)
		}
	}
}

func TestInspectionQueueSkipsInProgressIntegration(t *testing.T) {
	f := newInspectionFixture(t)
	defer f.cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope := store.TenantScope{TenantID: f.tenantID}
	freeNode := f.insertNode(t, f.tenantID, "free.example.com")
	busyNode := f.insertNode(t, f.tenantID, "busy.example.com")
	active, err := store.NewInspectionRepository(f.st).Create(ctx, scope, busyNode, []string{"ip_properties"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	repo := store.NewInspectionJobRepository(f.st)
	job, err := repo.CreateInspectionJob(ctx, scope, store.CreateInspectionJobInput{
		Name: "mixed", NodeIDs: []string{freeNode, busyNode}, Checks: []string{"ip_properties"},
	})
	if err != nil {
		t.Fatal(err)
	}
	q := f.newTestQueue(f.server.inspectionExec.testEngine)
	deadline := time.Now().Add(10 * time.Second)
	var finished *store.InspectionJob
	for {
		q.runItemsOnce(ctx)
		q.wait()
		finished, _, err = repo.GetInspectionJob(ctx, scope, job.ID, 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		if finished.Status == store.InspectionJobStatusPartial || finished.Status == store.InspectionJobStatusFailed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job did not finish: %+v", finished)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if finished.Status != store.InspectionJobStatusPartial || finished.Completed != 1 || finished.Skipped != 1 {
		t.Fatalf("mixed job = %+v", finished)
	}
	_, items, err := repo.GetInspectionJob(ctx, scope, job.ID, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.NodeID != busyNode {
			continue
		}
		if item.Status != store.InspectionItemStatusSkipped || item.ErrorCode == nil ||
			*item.ErrorCode != "inspection_in_progress" {
			t.Fatalf("busy item = %+v", item)
		}
	}
	// The pre-existing pending inspection was not replaced or completed by
	// the skipped queue item.
	current, err := store.NewInspectionRepository(f.st).Get(ctx, scope, active.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != store.InspectionStatusPending || current.RunID != active.RunID {
		t.Fatalf("pre-existing inspection = %+v", current)
	}
}

type blockingInspectionProvider struct {
	gate    <-chan struct{}
	active  *int32
	maxSeen *int32
}

func (p blockingInspectionProvider) Fetch(ctx context.Context, rawURL string, limit int64) (*http.Response, error) {
	value := atomic.AddInt32(p.active, 1)
	for {
		max := atomic.LoadInt32(p.maxSeen)
		if value <= max || atomic.CompareAndSwapInt32(p.maxSeen, max, value) {
			break
		}
	}
	defer atomic.AddInt32(p.active, -1)
	select {
	case <-p.gate:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	body := `{"ip":"203.0.113.7","country":"US","org":"Example","asn":"AS64500","type":"hosting"}`
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

func (p blockingInspectionProvider) Close() {}

func TestInspectionQueueConcurrencyIntegration(t *testing.T) {
	f := newInspectionFixture(t)
	defer f.cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope := store.TenantScope{TenantID: f.tenantID}
	nodeIDs := make([]string, 5)
	for i := range nodeIDs {
		nodeIDs[i] = f.insertNode(t, f.tenantID, "concurrency.example.com")
	}
	repo := store.NewInspectionJobRepository(f.st)
	job, err := repo.CreateInspectionJob(ctx, scope, store.CreateInspectionJobInput{
		Name: "concurrency", NodeIDs: nodeIDs, Checks: []string{"ip_properties"},
	})
	if err != nil {
		t.Fatal(err)
	}

	gate := make(chan struct{})
	var active, maxSeen int32
	engine := inspection.New(inspection.Config{
		Targets:     map[string][]string{"ip_properties": {"https://example.invalid/json"}},
		Concurrency: 1,
	}, func(context.Context, store.TenantScope, string) (inspection.Provider, error) {
		return blockingInspectionProvider{gate: gate, active: &active, maxSeen: &maxSeen}, nil
	})
	f.server.cfg.InspectionConcurrency = 2
	q := f.newTestQueue(engine)

	deadline := time.Now().Add(5 * time.Second)
	for atomic.LoadInt32(&active) < 2 && time.Now().Before(deadline) {
		q.runItemsOnce(ctx)
		time.Sleep(10 * time.Millisecond)
	}
	if got := atomic.LoadInt32(&active); got != 2 {
		t.Fatalf("active sessions = %d, want 2", got)
	}
	// A second poll must not claim more work while both slots are occupied.
	q.runItemsOnce(ctx)
	time.Sleep(100 * time.Millisecond)
	if got := atomic.LoadInt32(&active); got > 2 {
		t.Fatalf("active sessions exceeded concurrency: %d", got)
	}
	close(gate)

	deadline = time.Now().Add(10 * time.Second)
	var finished *store.InspectionJob
	for {
		q.runItemsOnce(ctx)
		q.wait()
		finished, _, err = repo.GetInspectionJob(ctx, scope, job.ID, 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		if finished.Status == store.InspectionJobStatusCompleted {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job did not finish: %+v", finished)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if finished.Completed != 5 {
		t.Fatalf("finished job = %+v", finished)
	}
	if got := atomic.LoadInt32(&maxSeen); got > 2 {
		t.Fatalf("max concurrent sessions = %d, want <= 2", got)
	}
}

// Two queue runners (two API processes sharing one database) must claim a due
// schedule exactly once. Before the schedule was locked with SKIP LOCKED and
// advanced in the same transaction, both runners created a job for it.
func TestInspectionQueueSchedulesSingleFlightIntegration(t *testing.T) {
	f := newInspectionFixture(t)
	defer f.cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope := store.TenantScope{TenantID: f.tenantID}
	f.insertNode(t, f.tenantID, "due-race.example.com")
	repo := store.NewInspectionScheduleRepository(f.st)
	schedule, err := repo.CreateInspectionSchedule(ctx, scope, store.CreateInspectionScheduleInput{
		Name: "due-race-lock", ScopeExpression: "due-race.example.com",
		Checks: []string{"ip_properties"}, IntervalSec: 300, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.Pool().Exec(ctx,
		`UPDATE inspection_schedules SET next_run_at=now() - interval '1 minute' WHERE tenant_id=$1 AND id=$2`,
		f.tenantID, schedule.ID); err != nil {
		t.Fatal(err)
	}

	queues := []*InspectionQueue{f.newTestQueue(nil), f.newTestQueue(nil)}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for _, q := range queues {
		wg.Add(1)
		go func(q *InspectionQueue) {
			defer wg.Done()
			<-start
			q.runSchedulesOnce(ctx)
		}(q)
	}
	close(start)
	wg.Wait()

	var jobs int
	if err := f.st.Pool().QueryRow(ctx,
		`SELECT count(*)::int FROM inspection_jobs WHERE tenant_id=$1 AND name=$2`,
		f.tenantID, "due-race-lock").Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if jobs != 1 {
		t.Fatalf("overlapping queue runners created %d jobs, want 1", jobs)
	}
	advanced, err := repo.GetInspectionSchedule(ctx, scope, schedule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if advanced.LastRunAt == nil || advanced.NextRunAt == nil ||
		!advanced.NextRunAt.After(time.Now().UTC()) {
		t.Fatalf("schedule after overlap = %+v", advanced)
	}
}

func TestInspectionQueueRunsNodesConcurrentlyIntegration(t *testing.T) {
	f := newInspectionFixture(t)
	defer f.cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope := store.TenantScope{TenantID: f.tenantID}

	// Every node is treated alike: three nodes on a batch whose concurrency is
	// 3 must actually run three sessions at the same time.
	nodes := make([]string, 3)
	for i := range nodes {
		nodes[i] = f.insertNode(t, f.tenantID, "parallel.example.com")
	}

	var active, maxSeen int32
	engine := inspection.New(inspection.Config{
		Targets:     map[string][]string{"ip_properties": {"https://example.invalid/json"}},
		Concurrency: 1,
	}, func(context.Context, store.TenantScope, string) (inspection.Provider, error) {
		return slowTrackingProvider{delay: 120 * time.Millisecond, active: &active, maxSeen: &maxSeen}, nil
	})

	repo := store.NewInspectionJobRepository(f.st)
	job, err := repo.CreateInspectionJob(ctx, scope, store.CreateInspectionJobInput{
		Name: "parallel", NodeIDs: nodes, Checks: []string{"ip_properties"},
		Concurrency: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.server.cfg.InspectionConcurrency = 8
	q := f.newTestQueue(engine)

	deadline := time.Now().Add(10 * time.Second)
	for {
		q.runItemsOnce(ctx)
		q.wait()
		cur, _, err := repo.GetInspectionJob(ctx, scope, job.ID, 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		if cur.Status == store.InspectionJobStatusCompleted {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job did not finish: %+v", cur)
		}
	}
	if got := atomic.LoadInt32(&maxSeen); got != 3 {
		t.Fatalf("max concurrent sessions = %d, want 3 (the batch concurrency)", got)
	}
}

type slowTrackingProvider struct {
	delay   time.Duration
	active  *int32
	maxSeen *int32
}

func (p slowTrackingProvider) Fetch(ctx context.Context, _ string, _ int64) (*http.Response, error) {
	val := atomic.AddInt32(p.active, 1)
	for {
		m := atomic.LoadInt32(p.maxSeen)
		if val <= m || atomic.CompareAndSwapInt32(p.maxSeen, m, val) {
			break
		}
	}
	defer atomic.AddInt32(p.active, -1)
	select {
	case <-time.After(p.delay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`{"ip":"203.0.113.7","country":"US","org":"Example","asn":"AS64500"}`)),
	}, nil
}
func (p slowTrackingProvider) Close() {}
