package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func newDetectionTestTenant(t *testing.T, s *Store, name string) (TenantScope, func()) {
	t.Helper()
	scope := TenantScope{TenantID: uuid.NewString()}
	repo := NewTenantRepository(s)
	if err := repo.EnsureDefault(context.Background(), Tenant{
		ID: scope.TenantID, Name: name, Slug: "detection-" + scope.TenantID[:8],
	}); err != nil {
		t.Fatal(err)
	}
	return scope, func() { _ = repo.Delete(context.Background(), scope) }
}

func TestDetectionPlanRepositoryIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope, cleanup := newDetectionTestTenant(t, s, "Detection Store")
	defer cleanup()

	repo := NewDetectionPlanRepository(s)
	targets := []DetectionTarget{{Name: "main", URL: "https://example.com/check", ExpectMarker: "OK"}}
	plan, err := repo.Create(ctx, scope, CreateDetectionPlanInput{
		Name: "unlock-check", ScopeExpression: "trust:T1", Targets: targets, IntervalSec: 60, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.IntervalSec != MinDetectionIntervalSec {
		t.Fatalf("interval = %d, want %d", plan.IntervalSec, MinDetectionIntervalSec)
	}
	if len(plan.Targets) != 1 || plan.Targets[0].ExpectMarker != "OK" {
		t.Fatalf("targets = %+v", plan.Targets)
	}

	fetched, err := repo.Get(ctx, scope, plan.ID)
	if err != nil || fetched.Name != plan.Name {
		t.Fatalf("get = %+v, err = %v", fetched, err)
	}
	listed, err := repo.List(ctx, scope)
	if err != nil || len(listed) != 1 {
		t.Fatalf("list = %d, err = %v", len(listed), err)
	}

	// Cross-tenant reads and writes must not leak.
	other := TenantScope{TenantID: uuid.NewString()}
	localName := "x"
	if _, err := repo.Get(ctx, other, plan.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant get error = %v, want ErrNotFound", err)
	}
	if _, err := repo.Update(ctx, other, plan.ID, UpdateDetectionPlanInput{Name: &localName}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant update error = %v", err)
	}
	if err := repo.Delete(ctx, other, plan.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant delete error = %v", err)
	}

	name := "renamed"
	updated, err := repo.Update(ctx, scope, plan.ID, UpdateDetectionPlanInput{
		Name: &name, Enabled: boolPtr(false), IntervalSec: intPtr(900),
	})
	if err != nil || updated.Name != name || updated.Enabled || updated.IntervalSec != 900 {
		t.Fatalf("update = %+v, err = %v", updated, err)
	}
	enabled := true
	updated, err = repo.Update(ctx, scope, plan.ID, UpdateDetectionPlanInput{Enabled: &enabled})
	if err != nil || !updated.Enabled || updated.NextRunAt == nil {
		t.Fatalf("re-enable = %+v, err = %v", updated, err)
	}

	// Due plans are returned only after next_run_at has passed.
	due, err := repo.ListDue(ctx, scope, time.Now().UTC().Add(time.Hour), 10)
	if err != nil || len(due) != 1 || due[0].ID != plan.ID {
		t.Fatalf("due = %d, err = %v", len(due), err)
	}
	started, err := repo.CreatePlanRun(ctx, scope, plan.ID)
	if err != nil || started.LastRunAt == nil || started.NextRunAt == nil {
		t.Fatalf("start run = %+v, err = %v", started, err)
	}

	nodeID := uuid.NewString()
	status := 200
	if err := repo.CreateResult(ctx, scope, DetectionResult{
		PlanID: plan.ID, NodeID: nodeID, Target: "main", Status: "granted",
		Evidence: "expected marker present", HTTPStatus: &status, DurationMS: 12, ProbedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	results, err := repo.ListResults(ctx, scope, plan.ID, 10)
	if err != nil || len(results) != 1 || results[0].Status != "granted" || results[0].HTTPStatus == nil || *results[0].HTTPStatus != 200 {
		t.Fatalf("results = %+v, err = %v", results, err)
	}
	otherResults, err := repo.ListResults(ctx, other, plan.ID, 10)
	if err != nil || len(otherResults) != 0 {
		t.Fatalf("cross-tenant results = %+v, err = %v", otherResults, err)
	}

	if err := repo.Delete(ctx, scope, plan.ID); err != nil {
		t.Fatal(err)
	}
	after, err := repo.ListResults(ctx, scope, plan.ID, 10)
	if err != nil || len(after) != 0 {
		t.Fatalf("results after delete = %+v, err = %v", after, err)
	}
}

func TestListNodeDetectionResultsAndPlansIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope, cleanup := newDetectionTestTenant(t, s, "Node Detection Store")
	defer cleanup()

	nodeID := insertInspectionTestNode(t, s, scope)
	repo := NewDetectionPlanRepository(s)

	matchingPlan, err := repo.Create(ctx, scope, CreateDetectionPlanInput{
		Name:            "stream-all",
		ScopeExpression: "proto:http",
		Targets: []DetectionTarget{
			{Name: "Netflix", URL: "https://www.netflix.com/title/80018499", ExpectMarker: "80018499"},
			{Name: "Disney+", URL: "https://www.disneyplus.com/", ExpectMarker: "Disney+"},
		},
		IntervalSec: 300,
		Enabled:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	nonMatchingPlan, err := repo.Create(ctx, scope, CreateDetectionPlanInput{
		Name:            "jp-only",
		ScopeExpression: "country:JP",
		Targets:         []DetectionTarget{{Name: "DMM", URL: "https://www.dmm.com/", ExpectMarker: "DMM"}},
		IntervalSec:     300,
		Enabled:         true,
	})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	code200 := 200
	code403 := 403
	if err := repo.CreateResult(ctx, scope, DetectionResult{
		PlanID: matchingPlan.ID, NodeID: nodeID, Target: "Netflix", Status: "blocked",
		Evidence: "old", HTTPStatus: &code403, DurationMS: 90, ProbedAt: now.Add(-2 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateResult(ctx, scope, DetectionResult{
		PlanID: matchingPlan.ID, NodeID: nodeID, Target: "Netflix", Status: "granted",
		Evidence: "latest", HTTPStatus: &code200, DurationMS: 45, ProbedAt: now.Add(-1 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}

	results, err := repo.ListNodeResults(ctx, scope, nodeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Status != "granted" || results[0].PlanName != "stream-all" ||
		results[0].TargetURL != "https://www.netflix.com/title/80018499" {
		t.Fatalf("node detection results = %+v", results)
	}

	plans, err := repo.ListPlansForNode(ctx, scope, nodeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 2 {
		t.Fatalf("plans = %d, want 2", len(plans))
	}
	matchedByID := map[string]bool{}
	for _, entry := range plans {
		matchedByID[entry.Plan.ID] = entry.MatchesNode
	}
	if !matchedByID[matchingPlan.ID] || matchedByID[nonMatchingPlan.ID] {
		t.Fatalf("matchesNode map = %+v, want matching=true nonMatching=false", matchedByID)
	}

	other := TenantScope{TenantID: uuid.NewString()}
	otherRes, err := repo.ListNodeResults(ctx, other, nodeID)
	if err != nil || len(otherRes) != 0 {
		t.Fatalf("cross-tenant node detection results = %+v, err = %v", otherRes, err)
	}
}
