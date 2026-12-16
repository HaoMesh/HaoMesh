package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func insertInspectionTestNode(t *testing.T, s *Store, scope TenantScope) string {
	t.Helper()
	nodeID := uuid.NewString()
	if _, err := s.pool.Exec(context.Background(),
		`INSERT INTO nodes (id, tenant_id, protocol, server, port, identity_hash) VALUES ($1,$2,$3,$4,$5,$6)`,
		nodeID, scope.TenantID, "http", "example.com", 443, uuid.NewString()); err != nil {
		t.Fatalf("insert inspection node: %v", err)
	}
	return nodeID
}

func TestInspectionRepositoryIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	scope, cleanup := newDetectionTestTenant(t, s, "Inspection Store")
	defer cleanup()

	nodeID := insertInspectionTestNode(t, s, scope)
	repo := NewInspectionRepository(s)
	exists, err := repo.ExistsNode(ctx, scope, nodeID)
	if err != nil || !exists {
		t.Fatalf("exists = %t, err = %v", exists, err)
	}

	checks := []string{"ip_properties", "geolocation"}
	first, err := repo.Create(ctx, scope, nodeID, checks, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != InspectionStatusPending || len(first.Checks) != 2 ||
		first.RunID == "" || len(first.Results) != 0 || first.CompletedAt != nil {
		t.Fatalf("first create = %+v", first)
	}

	// A pending run blocks a second start and reports the active row.
	_, err = repo.Create(ctx, scope, nodeID, checks, time.Minute)
	var inProgress *InspectionInProgressError
	if !errors.As(err, &inProgress) || !errors.Is(err, ErrInspectionInProgress) {
		t.Fatalf("second create = %v, want ErrInspectionInProgress", err)
	}
	if inProgress.InspectionID != first.ID || inProgress.Status != InspectionStatusPending {
		t.Fatalf("in-progress detail = %+v", inProgress)
	}

	running, err := repo.MarkRunning(ctx, scope, first.ID, first.RunID)
	if err != nil || !running {
		t.Fatalf("mark running = %t, err = %v", running, err)
	}
	if running, err := repo.MarkRunning(ctx, scope, first.ID, first.RunID); err != nil || running {
		t.Fatalf("second mark running = %t, err = %v", running, err)
	}

	firstResults := map[string]json.RawMessage{
		"ip_properties": json.RawMessage(`{"status":"ok","data":{"ip":"203.0.113.7"},"evidence":"HTTP 200"}`),
		"geolocation":   json.RawMessage(`{"status":"ok","data":{"city":"Tokyo","region":"Tokyo"},"evidence":"HTTP 200"}`),
	}
	completed, err := repo.Complete(ctx, scope, first.ID, first.RunID, InspectionStatusCompleted, firstResults)
	if err != nil || completed.Status != InspectionStatusCompleted ||
		len(completed.Results) != 2 || completed.CompletedAt == nil {
		t.Fatalf("complete = %+v, err = %v", completed, err)
	}
	firstCompletedAt := *completed.CompletedAt

	// The next run updates the same row in place and keeps the previous report
	// visible until it finishes.
	second, err := repo.Create(ctx, scope, nodeID, []string{"ip_properties"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID {
		t.Fatalf("singleton id = %s, want %s", second.ID, first.ID)
	}
	if second.Status != InspectionStatusPending || second.RunID == first.RunID ||
		len(second.Results) != 2 || second.CompletedAt == nil || !second.CompletedAt.Equal(firstCompletedAt) {
		t.Fatalf("second create = %+v", second)
	}

	// A completion from the superseded run must not change the row.
	if _, err := repo.Complete(ctx, scope, first.ID, first.RunID, InspectionStatusFailed, nil); !errors.Is(err, ErrInspectionSuperseded) {
		t.Fatalf("old run complete = %v, want ErrInspectionSuperseded", err)
	}
	unchanged, err := repo.Get(ctx, scope, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.Status != InspectionStatusPending || len(unchanged.Results) != 2 ||
		unchanged.CompletedAt == nil || !unchanged.CompletedAt.Equal(firstCompletedAt) {
		t.Fatalf("superseded complete mutated row = %+v", unchanged)
	}

	// Failure keeps the previous results and completion time.
	if running, err := repo.MarkRunning(ctx, scope, second.ID, second.RunID); err != nil || !running {
		t.Fatalf("mark second running = %t, err = %v", running, err)
	}
	failed, err := repo.Complete(ctx, scope, second.ID, second.RunID, InspectionStatusFailed, nil)
	if err != nil || failed.Status != InspectionStatusFailed ||
		len(failed.Results) != 2 || failed.CompletedAt == nil || !failed.CompletedAt.Equal(firstCompletedAt) {
		t.Fatalf("failed complete = %+v, err = %v", failed, err)
	}

	// A later successful run replaces the whole report, not per-check merge.
	third, err := repo.Create(ctx, scope, nodeID, []string{"geolocation", "ai_unlock"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if third.ID != first.ID {
		t.Fatalf("third id = %s, want %s", third.ID, first.ID)
	}
	if running, err := repo.MarkRunning(ctx, scope, third.ID, third.RunID); err != nil || !running {
		t.Fatalf("mark third running = %t, err = %v", running, err)
	}
	thirdResults := map[string]json.RawMessage{
		"geolocation": json.RawMessage(`{"status":"ok","data":{"city":"Osaka","region":"Osaka"},"evidence":"HTTP 200"}`),
	}
	replaced, err := repo.Complete(ctx, scope, third.ID, third.RunID, InspectionStatusCompleted, thirdResults)
	if err != nil {
		t.Fatal(err)
	}
	if len(replaced.Results) != 1 || replaced.Results["geolocation"] == nil || replaced.Results["ip_properties"] != nil {
		t.Fatalf("replaced results = %+v", replaced.Results)
	}
	if replaced.CompletedAt == nil || !replaced.CompletedAt.After(firstCompletedAt) {
		t.Fatalf("replaced completedAt = %v, want after %v", replaced.CompletedAt, firstCompletedAt)
	}

	// List returns the singleton row and ignores the 14-day window.
	old := time.Now().UTC().Add(-20 * 24 * time.Hour)
	if _, err := s.pool.Exec(ctx,
		`UPDATE node_inspections SET created_at=$3, completed_at=$3 WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, first.ID, old); err != nil {
		t.Fatal(err)
	}
	listed, err := repo.List(ctx, scope, nodeID, 10)
	if err != nil || len(listed) != 1 || listed[0].ID != first.ID || listed[0].CompletedAt == nil {
		t.Fatalf("list = %+v, err = %v", listed, err)
	}
	fetched, err := repo.Get(ctx, scope, first.ID)
	if err != nil || fetched.ID != first.ID {
		t.Fatalf("get old inspection = %+v, err = %v", fetched, err)
	}

	// A run whose created_at is older than the stale threshold can be taken
	// over by a new run without first completing.
	fourth, err := repo.Create(ctx, scope, nodeID, checks, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx,
		`UPDATE node_inspections SET created_at=now() - interval '1 hour' WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, fourth.ID); err != nil {
		t.Fatal(err)
	}
	takeover, err := repo.Create(ctx, scope, nodeID, []string{"connectivity"}, time.Minute)
	if err != nil {
		t.Fatalf("stale takeover = %v", err)
	}
	if takeover.ID != first.ID || takeover.RunID == fourth.RunID ||
		takeover.Status != InspectionStatusPending || len(takeover.Checks) != 1 || takeover.Checks[0] != "connectivity" {
		t.Fatalf("takeover = %+v", takeover)
	}

	// Cross-tenant access is indistinguishable from a missing inspection.
	other := TenantScope{TenantID: uuid.NewString()}
	if _, err := repo.Get(ctx, other, first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant get = %v", err)
	}
	if _, err := repo.Complete(ctx, other, first.ID, takeover.RunID, InspectionStatusCompleted, firstResults); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant complete = %v", err)
	}
	if _, err := repo.Create(ctx, other, nodeID, checks, time.Minute); err == nil {
		t.Fatal("cross-tenant node accepted")
	}
	if exists, err := repo.ExistsNode(ctx, other, nodeID); err != nil || exists {
		t.Fatalf("cross-tenant node exists = %t, err = %v", exists, err)
	}
}

// TestInspectionNodeProjectionRetentionIntegration proves the node read model
// projects the singleton inspection even when it is older than 14 days or when
// the latest run failed while retaining the previous report.
func TestInspectionNodeProjectionRetentionIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope, cleanup := newDetectionTestTenant(t, s, "Inspection Projection")
	defer cleanup()

	nodeID := insertInspectionTestNode(t, s, scope)
	repo := NewInspectionRepository(s)
	created, err := repo.Create(ctx, scope, nodeID, []string{"ai_unlock", "geolocation"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if running, err := repo.MarkRunning(ctx, scope, created.ID, created.RunID); err != nil || !running {
		t.Fatalf("mark running = %t, err = %v", running, err)
	}
	if _, err := repo.Complete(ctx, scope, created.ID, created.RunID, InspectionStatusCompleted, map[string]json.RawMessage{
		"ai_unlock":   json.RawMessage(`{"status":"ok","data":{"granted":3,"total":8},"evidence":"3/8"}`),
		"geolocation": json.RawMessage(`{"status":"ok","data":{"city":"Tokyo","region":"Tokyo"},"evidence":"HTTP 200"}`),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx,
		`UPDATE node_inspections SET created_at=now() - interval '20 days', completed_at=now() - interval '20 days' WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, created.ID); err != nil {
		t.Fatal(err)
	}

	assertProjection := func(label string) {
		t.Helper()
		nodes, _, err := NewNodeRepository(s).Search(ctx, scope, "", 10, "")
		if err != nil {
			t.Fatal(err)
		}
		var projected *Node
		for i := range nodes {
			if nodes[i].ID == nodeID {
				projected = &nodes[i]
				break
			}
		}
		if projected == nil {
			t.Fatalf("%s: projected node missing", label)
		}
		if projected.LastInspectionID != created.ID || projected.LastInspectionStatus != InspectionStatusCompleted ||
			projected.City != "Tokyo" || projected.Region != "Tokyo" ||
			projected.LastInspectionGranted != 3 || projected.LastInspectionTotal != 8 ||
			projected.InspectionUnlockStatus != "partial" {
			t.Fatalf("%s: projection = %+v", label, projected)
		}
	}
	assertProjection("old completed")

	// A failed rerun keeps the report visible on the node projection even
	// though the row status is failed.
	failedRun, err := repo.Create(ctx, scope, nodeID, []string{"ip_properties"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if running, err := repo.MarkRunning(ctx, scope, failedRun.ID, failedRun.RunID); err != nil || !running {
		t.Fatalf("mark failed run running = %t, err = %v", running, err)
	}
	if _, err := repo.Complete(ctx, scope, failedRun.ID, failedRun.RunID, InspectionStatusFailed, nil); err != nil {
		t.Fatal(err)
	}
	nodes, _, err := NewNodeRepository(s).Search(ctx, scope, "", 10, "")
	if err != nil {
		t.Fatal(err)
	}
	for i := range nodes {
		if nodes[i].ID != nodeID {
			continue
		}
		if nodes[i].LastInspectionStatus != InspectionStatusFailed ||
			nodes[i].City != "Tokyo" || nodes[i].LastInspectionGranted != 3 ||
			nodes[i].InspectionUnlockStatus != "partial" {
			t.Fatalf("failed-run projection = %+v", nodes[i])
		}
	}
}

// TestInspectionCompleteAtomicIntegration proves the inspection status update
// and the node's last_checked_at stamp commit or roll back together. A failing
// node update must leave the run retryable instead of completing the inspection
// and losing the timestamp. The failure is injected with a trigger scoped to
// this test's node.
func TestInspectionCompleteAtomicIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope, cleanup := newDetectionTestTenant(t, s, "Inspection Complete Atomic")
	defer cleanup()

	nodeID := insertInspectionTestNode(t, s, scope)
	repo := NewInspectionRepository(s)
	created, err := repo.Create(ctx, scope, nodeID, []string{"ip_properties"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if running, err := repo.MarkRunning(ctx, scope, created.ID, created.RunID); err != nil || !running {
		t.Fatalf("mark running = %t, err = %v", running, err)
	}

	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")
	funcName := "fail_node_update_" + suffix
	triggerName := "fail_node_update_" + suffix
	if _, err := s.pool.Exec(ctx, fmt.Sprintf(`
		CREATE FUNCTION %s() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
		  IF NEW.tenant_id = '%s'::uuid AND NEW.id = '%s'::uuid THEN
		    RAISE EXCEPTION 'simulated node update failure';
		  END IF;
		  RETURN NEW;
		END $$`, funcName, scope.TenantID, nodeID)); err != nil {
		t.Fatalf("create failure function: %v", err)
	}
	if _, err := s.pool.Exec(ctx, fmt.Sprintf(
		`CREATE TRIGGER %s BEFORE UPDATE ON nodes FOR EACH ROW EXECUTE FUNCTION %s()`,
		triggerName, funcName)); err != nil {
		t.Fatalf("create failure trigger: %v", err)
	}
	t.Cleanup(func() {
		_, _ = s.pool.Exec(context.Background(), `DROP TRIGGER IF EXISTS `+triggerName+` ON nodes`)
		_, _ = s.pool.Exec(context.Background(), `DROP FUNCTION IF EXISTS `+funcName+`()`)
	})

	results := map[string]json.RawMessage{
		"ip_properties": json.RawMessage(`{"status":"ok","data":{},"evidence":"test"}`),
	}
	if _, err := repo.Complete(ctx, scope, created.ID, created.RunID, InspectionStatusCompleted, results); !errors.Is(err, ErrInspectionNodeStamp) {
		t.Fatalf("complete with failing node update = %v, want ErrInspectionNodeStamp", err)
	}
	unchanged, err := repo.Get(ctx, scope, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.Status != InspectionStatusRunning || unchanged.CompletedAt != nil || len(unchanged.Results) != 0 {
		t.Fatalf("inspection after rollback = %+v, want running with no completed_at or results", unchanged)
	}
	var lastChecked *time.Time
	if err := s.pool.QueryRow(ctx,
		`SELECT last_checked_at FROM nodes WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, nodeID).Scan(&lastChecked); err != nil {
		t.Fatal(err)
	}
	if lastChecked != nil {
		t.Fatalf("last_checked_at after rollback = %v, want NULL", lastChecked)
	}

	// Drop the failure hook; the same run id must still be allowed to retry.
	if _, err := s.pool.Exec(ctx, `DROP TRIGGER IF EXISTS `+triggerName+` ON nodes`); err != nil {
		t.Fatal(err)
	}
	completed, err := repo.Complete(ctx, scope, created.ID, created.RunID, InspectionStatusCompleted, results)
	if err != nil {
		t.Fatalf("retry complete: %v", err)
	}
	if completed.Status != InspectionStatusCompleted || completed.CompletedAt == nil {
		t.Fatalf("completed = %+v", completed)
	}
	if err := s.pool.QueryRow(ctx,
		`SELECT last_checked_at FROM nodes WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, nodeID).Scan(&lastChecked); err != nil {
		t.Fatal(err)
	}
	if lastChecked == nil || !lastChecked.Equal(completed.CreatedAt) {
		t.Fatalf("last_checked_at = %v, want inspection created_at %v", lastChecked, completed.CreatedAt)
	}
}

func TestInspectionRunHistoryIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope, cleanup := newDetectionTestTenant(t, s, "Inspection Runs")
	defer cleanup()
	other, otherCleanup := newDetectionTestTenant(t, s, "Inspection Runs Other")
	defer otherCleanup()

	nodeID := insertInspectionTestNode(t, s, scope)
	repo := NewInspectionRepository(s)

	r1, err := repo.Create(ctx, scope, nodeID, []string{"ip_properties", "geolocation"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.MarkRunning(ctx, scope, r1.ID, r1.RunID); err != nil || !ok {
		t.Fatalf("mark r1 running = %t, err = %v", ok, err)
	}
	res1 := map[string]json.RawMessage{
		"ip_properties": json.RawMessage(`{"status":"ok","data":{"ip":"203.0.113.10"},"evidence":"HTTP 200"}`),
		"geolocation":   json.RawMessage(`{"status":"ok","data":{"city":"Tokyo"},"evidence":"HTTP 200"}`),
	}
	if _, err := repo.Complete(ctx, scope, r1.ID, r1.RunID, InspectionStatusCompleted, res1); err != nil {
		t.Fatal(err)
	}

	r2, err := repo.Create(ctx, scope, nodeID, []string{"connectivity"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.MarkRunning(ctx, scope, r2.ID, r2.RunID); err != nil || !ok {
		t.Fatalf("mark r2 running = %t, err = %v", ok, err)
	}
	if _, err := repo.Complete(ctx, scope, r2.ID, r2.RunID, InspectionStatusFailed, nil); err != nil {
		t.Fatal(err)
	}

	r3, err := repo.Create(ctx, scope, nodeID, []string{"geolocation"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.MarkRunning(ctx, scope, r3.ID, r3.RunID); err != nil || !ok {
		t.Fatalf("mark r3 running = %t, err = %v", ok, err)
	}
	res3 := map[string]json.RawMessage{
		"geolocation": json.RawMessage(`{"status":"ok","data":{"city":"Osaka"},"evidence":"HTTP 200"}`),
	}
	if _, err := repo.Complete(ctx, scope, r3.ID, r3.RunID, InspectionStatusCompleted, res3); err != nil {
		t.Fatal(err)
	}

	// Singleton List keeps D-047 single-row behavior.
	singleton, err := repo.List(ctx, scope, nodeID, 10)
	if err != nil || len(singleton) != 1 {
		t.Fatalf("singleton list = %+v, err = %v", singleton, err)
	}

	// ListRuns returns all 3 historical runs newest first, keeping each run's
	// own checks, status, and report intact.
	runs, err := repo.ListRuns(ctx, scope, nodeID, 10)
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	if len(runs) != 3 {
		t.Fatalf("len(runs) = %d, want 3", len(runs))
	}
	if runs[0].RunID != r3.RunID || runs[0].Status != InspectionStatusCompleted || len(runs[0].Results) != 1 || runs[0].CompletedAt == nil {
		t.Fatalf("runs[0] = %+v", runs[0])
	}
	if runs[1].RunID != r2.RunID || runs[1].Status != InspectionStatusFailed || len(runs[1].Results) != 0 || runs[1].CompletedAt != nil {
		t.Fatalf("runs[1] = %+v", runs[1])
	}
	if runs[2].RunID != r1.RunID || runs[2].Status != InspectionStatusCompleted || len(runs[2].Results) != 2 || runs[2].CompletedAt == nil {
		t.Fatalf("runs[2] = %+v", runs[2])
	}

	otherRuns, err := repo.ListRuns(ctx, other, nodeID, 10)
	if err != nil || len(otherRuns) != 0 {
		t.Fatalf("cross-tenant runs = %+v, err = %v", otherRuns, err)
	}
}

// TestInspectionMetricProjectionIntegration locks the list projection: a
// completed inspection feeds latency, country and exit IP into the maintained
// node metric columns so the node list reflects the latest measurement even
// before any probe runs. A failed run must not touch those columns.
func TestInspectionMetricProjectionIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	scope, cleanup := newDetectionTestTenant(t, s, "Inspection Metrics")
	defer cleanup()

	nodeID := insertInspectionTestNode(t, s, scope)
	repo := NewInspectionRepository(s)
	created, err := repo.Create(ctx, scope, nodeID, []string{"connectivity", "multi_geo", "geolocation", "ip_properties"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	results := map[string]json.RawMessage{
		"connectivity":  json.RawMessage(`{"status":"ok","data":{"avgLatencyMs":232,"usable":true}}`),
		"multi_geo":     json.RawMessage(`{"status":"ok","data":{"countries":{"ipinfo.io":"HK"}}}`),
		"geolocation":   json.RawMessage(`{"status":"ok","data":{"country":"Hong Kong SAR China"}}`),
		"ip_properties": json.RawMessage(`{"status":"ok","data":{"ip":"209.9.201.38"}}`),
	}
	if _, err := repo.Complete(ctx, scope, created.ID, created.RunID, InspectionStatusCompleted, results); err != nil {
		t.Fatal(err)
	}

	var latency int
	var country, exitIP string
	if err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(metric_latency_ms, -1), COALESCE(metric_country, ''), COALESCE(metric_exit_ip, '')
		 FROM nodes WHERE tenant_id=$1 AND id=$2`, scope.TenantID, nodeID).
		Scan(&latency, &country, &exitIP); err != nil {
		t.Fatal(err)
	}
	if latency != 232 || country != "HK" || exitIP != "209.9.201.38" {
		t.Fatalf("projected metrics = latency %d, country %q, exit %q", latency, country, exitIP)
	}

	failedRun, err := repo.Create(ctx, scope, nodeID, []string{"connectivity"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Complete(ctx, scope, failedRun.ID, failedRun.RunID, InspectionStatusFailed, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(metric_latency_ms, -1), COALESCE(metric_country, ''), COALESCE(metric_exit_ip, '')
		 FROM nodes WHERE tenant_id=$1 AND id=$2`, scope.TenantID, nodeID).
		Scan(&latency, &country, &exitIP); err != nil {
		t.Fatal(err)
	}
	if latency != 232 || country != "HK" || exitIP != "209.9.201.38" {
		t.Fatalf("failed run changed metrics = latency %d, country %q, exit %q", latency, country, exitIP)
	}
}
