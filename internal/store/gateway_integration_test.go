package store

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func newGatewayTestVersion(t *testing.T, repo *GatewayRepository, scope TenantScope, resourceType, resourceID, engine, checksum string) *ConfigVersion {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cv, err := repo.CreateConfigVersion(ctx, scope, CreateConfigVersionInput{
		ResourceType:      resourceType,
		ResourceID:        resourceID,
		Engine:            engine,
		ContentCiphertext: []byte("ciphertext-" + checksum),
		ContentNonce:      []byte("nonce-12byte"),
		KeyVersion:        1,
		Checksum:          checksum,
	})
	if err != nil {
		t.Fatalf("create config version: %v", err)
	}
	return cv
}

func TestGatewayMigration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	for _, table := range []string{"config_versions", "runtime_bindings", "gateway_runtime_events"} {
		var name *string
		if err := s.pool.QueryRow(ctx, `SELECT to_regclass($1)::text`, table).Scan(&name); err != nil {
			t.Fatal(err)
		}
		if name == nil {
			t.Fatalf("%s is missing; run migrations", table)
		}
	}

	var activeIndex int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_indexes
		 WHERE schemaname = current_schema() AND tablename = 'config_versions' AND indexname = 'config_versions_one_active_uidx'`).Scan(&activeIndex); err != nil {
		t.Fatal(err)
	}
	if activeIndex != 1 {
		t.Fatalf("active-version partial index count = %d, want 1", activeIndex)
	}

	// runtime_bindings has a tenant FK, a composite config-version FK and two
	// unique constraints (tenant,id and tenant/resource/runtime).
	var fks, uniques int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FILTER (WHERE contype = 'f'), count(*) FILTER (WHERE contype = 'u')
		 FROM pg_constraint WHERE conrelid = 'runtime_bindings'::regclass`).Scan(&fks, &uniques); err != nil {
		t.Fatal(err)
	}
	if fks < 2 || uniques < 2 {
		t.Fatalf("runtime_bindings constraints: fks=%d uniques=%d, want >=2 each", fks, uniques)
	}
}

func TestConfigVersionRepositoryIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	scopeA, cleanupA := newPoolTestTenant(t, s, "Gateway A")
	defer cleanupA()
	scopeB, cleanupB := newPoolTestTenant(t, s, "Gateway B")
	defer cleanupB()

	repo := NewGatewayRepository(s)
	resourceID := uuid.NewString()

	v1 := newGatewayTestVersion(t, repo, scopeA, RuntimeResourcePool, resourceID, ConfigEngineMihomo, "sum-1")
	if v1.Version != 1 || v1.Status != ConfigStatusDraft {
		t.Fatalf("v1 = %+v", v1)
	}
	if v1.ContentRef != "db:"+v1.ID {
		t.Fatalf("content ref = %q, want db:<id>", v1.ContentRef)
	}
	if v1.TenantID != scopeA.TenantID || v1.ResourceID != resourceID {
		t.Fatalf("v1 ownership = %+v", v1)
	}
	v2 := newGatewayTestVersion(t, repo, scopeA, RuntimeResourcePool, resourceID, ConfigEngineMihomo, "sum-2")
	if v2.Version != 2 {
		t.Fatalf("v2 version = %d, want 2", v2.Version)
	}

	got, err := repo.GetConfigVersion(ctx, scopeA, v2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Checksum != "sum-2" || string(got.ContentCiphertext) != "ciphertext-sum-2" {
		t.Fatalf("get config version = %+v", got)
	}
	if _, err := repo.GetConfigVersion(ctx, scopeB, v2.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant get = %v, want ErrNotFound", err)
	}

	list, err := repo.ListConfigVersions(ctx, scopeA, RuntimeResourcePool, resourceID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Version != 2 || list[1].Version != 1 {
		t.Fatalf("list versions = %+v", list)
	}
	listB, err := repo.ListConfigVersions(ctx, scopeB, RuntimeResourcePool, resourceID)
	if err != nil {
		t.Fatal(err)
	}
	if len(listB) != 0 {
		t.Fatalf("tenant B list leaked %d versions", len(listB))
	}

	// Each engine has an independent sequence for the same resource.
	otherEngine := newGatewayTestVersion(t, repo, scopeA, RuntimeResourcePool, resourceID, ConfigEngineSingBox, "sum-sb")
	if otherEngine.Version != 1 {
		t.Fatalf("sing-box first version = %d, want 1", otherEngine.Version)
	}

	invalid := []CreateConfigVersionInput{
		{ResourceType: "vantage", ResourceID: resourceID, Engine: ConfigEngineMihomo, ContentCiphertext: []byte("x"), ContentNonce: []byte("n"), KeyVersion: 1, Checksum: "s"},
		{ResourceType: RuntimeResourcePool, ResourceID: "bad-id", Engine: ConfigEngineMihomo, ContentCiphertext: []byte("x"), ContentNonce: []byte("n"), KeyVersion: 1, Checksum: "s"},
		{ResourceType: RuntimeResourcePool, ResourceID: resourceID, Engine: "clash", ContentCiphertext: []byte("x"), ContentNonce: []byte("n"), KeyVersion: 1, Checksum: "s"},
		{ResourceType: RuntimeResourcePool, ResourceID: resourceID, Engine: ConfigEngineMihomo, ContentCiphertext: nil, ContentNonce: []byte("n"), KeyVersion: 1, Checksum: "s"},
		{ResourceType: RuntimeResourcePool, ResourceID: resourceID, Engine: ConfigEngineMihomo, ContentCiphertext: []byte("x"), ContentNonce: nil, KeyVersion: 1, Checksum: "s"},
		{ResourceType: RuntimeResourcePool, ResourceID: resourceID, Engine: ConfigEngineMihomo, ContentCiphertext: []byte("x"), ContentNonce: []byte("n"), KeyVersion: 0, Checksum: "s"},
		{ResourceType: RuntimeResourcePool, ResourceID: resourceID, Engine: ConfigEngineMihomo, ContentCiphertext: []byte("x"), ContentNonce: []byte("n"), KeyVersion: 1, Checksum: "  "},
	}
	for i, in := range invalid {
		if _, err := repo.CreateConfigVersion(ctx, scopeA, in); err == nil {
			t.Fatalf("invalid input %d was accepted", i)
		}
	}
	if _, err := repo.CreateConfigVersion(ctx, TenantScope{TenantID: "bad"}, CreateConfigVersionInput{
		ResourceType: RuntimeResourcePool, ResourceID: resourceID, Engine: ConfigEngineMihomo,
		ContentCiphertext: []byte("x"), ContentNonce: []byte("n"), KeyVersion: 1, Checksum: "s",
	}); err == nil {
		t.Fatal("invalid tenant scope was accepted")
	}

	// Concurrent writers must receive distinct, gap-free versions. The advisory
	// lock serializes max+1; without it this fails or violates the unique key.
	const workers = 6
	versions := make(chan int, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cv, err := repo.CreateConfigVersion(context.Background(), scopeA, CreateConfigVersionInput{
				ResourceType:      RuntimeResourcePool,
				ResourceID:        resourceID,
				Engine:            ConfigEngineMihomo,
				ContentCiphertext: []byte("parallel"),
				ContentNonce:      []byte("nonce-12byte"),
				KeyVersion:        1,
				Checksum:          "parallel-" + string(rune('a'+i)),
			})
			if err != nil {
				errs <- err
				return
			}
			versions <- cv.Version
		}(i)
	}
	wg.Wait()
	close(errs)
	close(versions)
	for err := range errs {
		t.Fatalf("concurrent create: %v", err)
	}
	seen := map[int]bool{}
	for v := range versions {
		if seen[v] {
			t.Fatalf("duplicate concurrent version %d", v)
		}
		seen[v] = true
	}
	for v := 3; v <= 2+workers; v++ {
		if !seen[v] {
			t.Fatalf("missing concurrent version %d; got %v", v, seen)
		}
	}
}

func TestConfigVersionActivationAndRollbackIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Gateway Activation")
	defer cleanup()
	scopeOther, cleanupOther := newPoolTestTenant(t, s, "Gateway Other")
	defer cleanupOther()

	repo := NewGatewayRepository(s)
	resourceID := uuid.NewString()
	v1 := newGatewayTestVersion(t, repo, scope, RuntimeResourcePool, resourceID, ConfigEngineMihomo, "sum-1")
	v2 := newGatewayTestVersion(t, repo, scope, RuntimeResourcePool, resourceID, ConfigEngineMihomo, "sum-2")
	v3 := newGatewayTestVersion(t, repo, scope, RuntimeResourcePool, resourceID, ConfigEngineMihomo, "sum-3")

	binding, err := repo.RequestRuntimeAction(ctx, scope, RuntimeResourcePool, resourceID, RuntimeActionApply, v1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if binding.Status != RuntimeStatusPending || binding.DesiredAction != RuntimeActionApply || binding.ConfigVersionID != v1.ID {
		t.Fatalf("apply binding = %+v", binding)
	}
	if err := repo.MarkRuntimeActive(ctx, binding.ID, "runtime-1", v1.ID); err != nil {
		t.Fatal(err)
	}
	versions := mustListConfigVersions(t, repo, scope, resourceID)
	if versions[v1.ID].Status != ConfigStatusActive || versions[v1.ID].ActivatedAt == nil {
		t.Fatalf("v1 after activation = %+v", versions[v1.ID])
	}

	if _, err := repo.RequestRuntimeAction(ctx, scope, RuntimeResourcePool, resourceID, RuntimeActionApply, v2.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkRuntimeActive(ctx, binding.ID, "runtime-2", v2.ID); err != nil {
		t.Fatal(err)
	}
	versions = mustListConfigVersions(t, repo, scope, resourceID)
	if versions[v2.ID].Status != ConfigStatusActive || versions[v1.ID].Status != ConfigStatusSuperseded {
		t.Fatalf("after second apply: v1=%s v2=%s", versions[v1.ID].Status, versions[v2.ID].Status)
	}

	// The partial unique index is the authority: a second active version for the
	// same resource/engine must be rejected.
	if _, err := s.pool.Exec(ctx,
		`UPDATE config_versions SET status = 'active' WHERE tenant_id = $1 AND id = $2`,
		scope.TenantID, v3.ID); err == nil {
		t.Fatal("second active config version was accepted")
	}

	candidate, err := repo.RollbackCandidate(ctx, scope, RuntimeResourcePool, resourceID, ConfigEngineMihomo)
	if err != nil {
		t.Fatal(err)
	}
	if candidate.ID != v1.ID {
		t.Fatalf("rollback candidate = %s, want v1", candidate.ID)
	}
	if _, err := repo.RequestRuntimeAction(ctx, scope, RuntimeResourcePool, resourceID, RuntimeActionRollback, candidate.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkRuntimeActive(ctx, binding.ID, "runtime-1", candidate.ID); err != nil {
		t.Fatal(err)
	}
	versions = mustListConfigVersions(t, repo, scope, resourceID)
	if versions[v1.ID].Status != ConfigStatusActive {
		t.Fatalf("v1 after rollback = %s", versions[v1.ID].Status)
	}
	if versions[v2.ID].Status != ConfigStatusRolledBack {
		t.Fatalf("v2 after rollback = %s, want rolled_back", versions[v2.ID].Status)
	}

	// A second rollback candidate is now v2, then v1 becomes the only candidate
	// after v2 is activated in a new apply.
	candidate, err = repo.RollbackCandidate(ctx, scope, RuntimeResourcePool, resourceID, ConfigEngineMihomo)
	if err != nil {
		t.Fatal(err)
	}
	if candidate.ID != v2.ID {
		t.Fatalf("second rollback candidate = %s, want v2", candidate.ID)
	}

	// Cross-tenant and wrong-resource version ids are not accepted.
	otherVersion := newGatewayTestVersion(t, repo, scopeOther, RuntimeResourcePool, resourceID, ConfigEngineMihomo, "other")
	if _, err := repo.RequestRuntimeAction(ctx, scope, RuntimeResourcePool, resourceID, RuntimeActionApply, otherVersion.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant version = %v, want ErrNotFound", err)
	}
	if err := repo.MarkRuntimeActive(ctx, binding.ID, "runtime-x", otherVersion.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("activate cross-tenant version = %v, want ErrNotFound", err)
	}
	if err := repo.MarkRuntimeActive(ctx, uuid.NewString(), "runtime-x", v1.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("activate unknown binding = %v, want ErrNotFound", err)
	}

	// No candidate for a fresh resource.
	emptyScope, emptyCleanup := newPoolTestTenant(t, s, "Gateway Empty")
	defer emptyCleanup()
	if _, err := repo.RollbackCandidate(ctx, emptyScope, RuntimeResourcePool, uuid.NewString(), ConfigEngineMihomo); !errors.Is(err, ErrNoRollbackVersion) {
		t.Fatalf("empty rollback candidate = %v, want ErrNoRollbackVersion", err)
	}
}

func TestRuntimeBindingRepositoryIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Gateway Binding")
	defer cleanup()
	scopeOther, cleanupOther := newPoolTestTenant(t, s, "Gateway Binding Other")
	defer cleanupOther()

	repo := NewGatewayRepository(s)
	resourceID := uuid.NewString()
	if _, err := repo.GetRuntimeBinding(ctx, scope, RuntimeResourcePool, resourceID, DefaultRuntimeType); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing binding = %v, want ErrNotFound", err)
	}
	if _, err := repo.RequestRuntimeAction(ctx, scope, RuntimeResourcePool, resourceID, RuntimeActionApply, ""); err == nil {
		t.Fatal("apply without a version was accepted")
	}

	v1 := newGatewayTestVersion(t, repo, scope, RuntimeResourcePool, resourceID, ConfigEngineMihomo, "sum-1")
	v2 := newGatewayTestVersion(t, repo, scope, RuntimeResourcePool, resourceID, ConfigEngineMihomo, "sum-2")

	binding, err := repo.RequestRuntimeAction(ctx, scope, RuntimeResourcePool, resourceID, RuntimeActionApply, v1.ID)
	if err != nil {
		t.Fatal(err)
	}
	firstID := binding.ID
	if binding.Status != RuntimeStatusPending || binding.ConfigVersionID != v1.ID || binding.LastError != "" {
		t.Fatalf("apply binding = %+v", binding)
	}
	// Re-requesting an action upserts the same row.
	again, err := repo.RequestRuntimeAction(ctx, scope, RuntimeResourcePool, resourceID, RuntimeActionApply, v2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != firstID || again.ConfigVersionID != v2.ID || again.Status != RuntimeStatusPending {
		t.Fatalf("upsert binding = %+v, want same id %s targeting v2", again, firstID)
	}
	if _, err := repo.GetRuntimeBinding(ctx, scopeOther, RuntimeResourcePool, resourceID, DefaultRuntimeType); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant binding = %v, want ErrNotFound", err)
	}

	// Stop keeps the version reference; an empty version keeps the existing one.
	stopped, err := repo.RequestRuntimeAction(ctx, scope, RuntimeResourcePool, resourceID, RuntimeActionStop, "")
	if err != nil {
		t.Fatal(err)
	}
	if stopped.DesiredAction != RuntimeActionStop || stopped.ConfigVersionID != v2.ID {
		t.Fatalf("stop binding = %+v", stopped)
	}

	if err := repo.MarkRuntimeError(ctx, binding.ID, "engine rejected config"); err != nil {
		t.Fatal(err)
	}
	errBinding, err := repo.GetRuntimeBinding(ctx, scope, RuntimeResourcePool, resourceID, DefaultRuntimeType)
	if err != nil {
		t.Fatal(err)
	}
	if errBinding.Status != RuntimeStatusError || errBinding.LastError != "engine rejected config" {
		t.Fatalf("error binding = %+v", errBinding)
	}
	if err := repo.MarkRuntimeHealth(ctx, binding.ID); err != nil {
		t.Fatal(err)
	}
	errBinding, _ = repo.GetRuntimeBinding(ctx, scope, RuntimeResourcePool, resourceID, DefaultRuntimeType)
	if errBinding.LastHealthAt == nil {
		t.Fatal("health timestamp was not recorded")
	}
	if err := repo.MarkRuntimeStopped(ctx, binding.ID); err != nil {
		t.Fatal(err)
	}
	stoppedBinding, err := repo.GetRuntimeBinding(ctx, scope, RuntimeResourcePool, resourceID, DefaultRuntimeType)
	if err != nil {
		t.Fatal(err)
	}
	if stoppedBinding.Status != RuntimeStatusStopped || stoppedBinding.LastError != "" || stoppedBinding.ConfigVersionID != v2.ID {
		t.Fatalf("stopped binding = %+v", stoppedBinding)
	}

	// Reconcile returns pending/active work only. Filter to this resource so
	// other tests sharing the database cannot interfere.
	if _, err := repo.RequestRuntimeAction(ctx, scope, RuntimeResourcePool, resourceID, RuntimeActionApply, v2.ID); err != nil {
		t.Fatal(err)
	}
	all, err := repo.ListRuntimeBindingsForReconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	foundPending := false
	for _, b := range all {
		if b.TenantID == scope.TenantID && b.ResourceID == resourceID {
			foundPending = true
			if b.Status != RuntimeStatusPending {
				t.Fatalf("reconcile returned status %s", b.Status)
			}
		}
		if b.Status != RuntimeStatusPending && b.Status != RuntimeStatusActive {
			t.Fatalf("reconcile returned non-actionable status %s", b.Status)
		}
	}
	if !foundPending {
		t.Fatal("pending binding was not returned for reconcile")
	}
	if err := repo.MarkRuntimeStopped(ctx, binding.ID); err != nil {
		t.Fatal(err)
	}
	all, err = repo.ListRuntimeBindingsForReconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range all {
		if b.TenantID == scope.TenantID && b.ResourceID == resourceID {
			t.Fatalf("stopped binding was returned for reconcile: %+v", b)
		}
	}

	// Deleting a version clears the binding reference through the composite
	// FK, it does not delete the binding.
	if _, err := s.pool.Exec(ctx, `DELETE FROM config_versions WHERE tenant_id=$1 AND id=$2`, scope.TenantID, v2.ID); err != nil {
		t.Fatal(err)
	}
	afterDelete, err := repo.GetRuntimeBinding(ctx, scope, RuntimeResourcePool, resourceID, DefaultRuntimeType)
	if err != nil {
		t.Fatal(err)
	}
	if afterDelete.ConfigVersionID != "" {
		t.Fatalf("config version reference after delete = %q, want empty", afterDelete.ConfigVersionID)
	}

	// Deleting the tenant cascades both tables.
	if _, err := s.pool.Exec(ctx, `DELETE FROM tenants WHERE id=$1`, scope.TenantID); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM runtime_bindings WHERE tenant_id=$1`, scope.TenantID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("runtime bindings after tenant delete = %d", remaining)
	}
}

func mustListConfigVersions(t *testing.T, repo *GatewayRepository, scope TenantScope, resourceID string) map[string]ConfigVersion {
	t.Helper()
	list, err := repo.ListConfigVersions(context.Background(), scope, RuntimeResourcePool, resourceID)
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]ConfigVersion, len(list))
	for _, cv := range list {
		out[cv.ID] = cv
	}
	return out
}

func testRuntimePlan(poolID, versionID, checksum string) RuntimePlanInput {
	return RuntimePlanInput{
		PoolID:            poolID,
		ConfigVersionID:   versionID,
		Engine:            ConfigEngineMihomo,
		ContentCiphertext: []byte("sealed-" + checksum),
		ContentNonce:      []byte("nonce-12byte"),
		KeyVersion:        1,
		Checksum:          checksum,
	}
}

func TestApplyRuntimePlanIsAtomic(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope, cleanup := newPoolTestTenant(t, s, "Gateway Batch")
	defer cleanup()

	repo := NewGatewayRepository(s)
	poolA, poolB := uuid.NewString(), uuid.NewString()
	versionA, versionB := uuid.NewString(), uuid.NewString()

	results, err := repo.ApplyRuntimePlan(ctx, scope, []RuntimePlanInput{
		testRuntimePlan(poolA, versionA, "batch-a"),
		testRuntimePlan(poolB, versionB, "batch-b"),
	})
	if err != nil {
		t.Fatalf("apply runtime plan: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2", len(results))
	}
	for i, want := range []struct{ poolID, versionID string }{{poolA, versionA}, {poolB, versionB}} {
		r := results[i]
		if r.ConfigVersion == nil || r.Binding == nil {
			t.Fatalf("result %d = %+v", i, r)
		}
		if r.ConfigVersion.ID != want.versionID || r.ConfigVersion.Version != 1 || r.ConfigVersion.Status != ConfigStatusDraft {
			t.Fatalf("result %d version = %+v", i, r.ConfigVersion)
		}
		if r.Binding.ResourceID != want.poolID || r.Binding.Status != RuntimeStatusPending || r.Binding.ConfigVersionID != want.versionID {
			t.Fatalf("result %d binding = %+v", i, r.Binding)
		}
		stored, err := repo.GetRuntimeBinding(ctx, scope, RuntimeResourcePool, want.poolID, DefaultRuntimeType)
		if err != nil || stored.ConfigVersionID != want.versionID || stored.Status != RuntimeStatusPending {
			t.Fatalf("stored binding %d = %+v, err = %v", i, stored, err)
		}
	}

	// Force a failure after the first pool has already been written inside the
	// batch: reusing a config version id violates the primary key. Sorted lock
	// order must put firstPool before secondPool.
	firstPool, secondPool := uuid.NewString(), uuid.NewString()
	if firstPool > secondPool {
		firstPool, secondPool = secondPool, firstPool
	}
	dupID := uuid.NewString()
	if _, err := repo.ApplyRuntimePlan(ctx, scope, []RuntimePlanInput{
		testRuntimePlan(firstPool, dupID, "rollback-first"),
		testRuntimePlan(secondPool, dupID, "rollback-second"),
	}); err == nil {
		t.Fatal("duplicate config version id in batch was accepted")
	}
	if _, err := repo.GetConfigVersion(ctx, scope, dupID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rolled-back config version = %v, want ErrNotFound", err)
	}
	if list := mustListConfigVersions(t, repo, scope, firstPool); len(list) != 0 {
		t.Fatalf("first pool kept %d config versions after rollback", len(list))
	}
	if _, err := repo.GetRuntimeBinding(ctx, scope, RuntimeResourcePool, firstPool, DefaultRuntimeType); !errors.Is(err, ErrNotFound) {
		t.Fatalf("first pool binding after rollback = %v, want ErrNotFound", err)
	}
	// Existing commits from the earlier successful batch must remain intact.
	if b, err := repo.GetRuntimeBinding(ctx, scope, RuntimeResourcePool, poolA, DefaultRuntimeType); err != nil || b.ConfigVersionID != versionA {
		t.Fatalf("committed binding changed = %+v, err = %v", b, err)
	}

	if _, err := repo.ApplyRuntimePlan(ctx, TenantScope{TenantID: "bad"}, []RuntimePlanInput{
		testRuntimePlan(uuid.NewString(), uuid.NewString(), "bad-scope"),
	}); err == nil {
		t.Fatal("invalid tenant scope was accepted")
	}
}

func TestGatewayRuntimeEventsIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	scopeA, cleanupA := newPoolTestTenant(t, s, "Gateway Events A")
	defer cleanupA()
	scopeB, cleanupB := newPoolTestTenant(t, s, "Gateway Events B")
	defer cleanupB()

	repo := NewGatewayRepository(s)
	poolA := uuid.NewString()
	poolB := uuid.NewString()

	v1 := newGatewayTestVersion(t, repo, scopeA, RuntimeResourcePool, poolA, ConfigEngineMihomo, "ev-v1")
	b1, err := repo.RequestRuntimeAction(ctx, scopeA, RuntimeResourcePool, poolA, RuntimeActionApply, v1.ID)
	if err != nil {
		t.Fatalf("request apply v1: %v", err)
	}
	if err := repo.MarkRuntimeActive(ctx, b1.ID, "rt-1", v1.ID); err != nil {
		t.Fatalf("mark active v1: %v", err)
	}
	v2 := newGatewayTestVersion(t, repo, scopeA, RuntimeResourcePool, poolA, ConfigEngineMihomo, "ev-v2")
	b2, err := repo.RequestRuntimeAction(ctx, scopeA, RuntimeResourcePool, poolA, RuntimeActionApply, v2.ID)
	if err != nil {
		t.Fatalf("request apply v2: %v", err)
	}
	if err := repo.MarkRuntimeError(ctx, b2.ID, "bind failed"); err != nil {
		t.Fatalf("mark error v2: %v", err)
	}
	if _, err := repo.RequestRuntimeAction(ctx, scopeA, RuntimeResourcePool, poolA, RuntimeActionRollback, v1.ID); err != nil {
		t.Fatalf("request rollback v1: %v", err)
	}
	if err := repo.MarkRuntimeActive(ctx, b1.ID, "rt-1", v1.ID); err != nil {
		t.Fatalf("mark rollback active: %v", err)
	}
	if _, err := repo.RequestRuntimeAction(ctx, scopeA, RuntimeResourcePool, poolA, RuntimeActionStop, ""); err != nil {
		t.Fatalf("request stop: %v", err)
	}
	if err := repo.MarkRuntimeStopped(ctx, b1.ID); err != nil {
		t.Fatalf("mark stopped: %v", err)
	}

	// Second pool ensures resource_id filtering works cleanly.
	vB := newGatewayTestVersion(t, repo, scopeA, RuntimeResourcePool, poolB, ConfigEngineMihomo, "ev-b1")
	if _, err := repo.RequestRuntimeAction(ctx, scopeA, RuntimeResourcePool, poolB, RuntimeActionApply, vB.ID); err != nil {
		t.Fatalf("request poolB apply: %v", err)
	}

	allEvents, err := repo.ListRuntimeEvents(ctx, scopeA, RuntimeResourcePool, "", 20)
	if err != nil {
		t.Fatalf("list tenant runtime events: %v", err)
	}
	if len(allEvents) != 9 {
		t.Fatalf("len(allEvents) = %d, want 9", len(allEvents))
	}

	poolAEvents, err := repo.ListRuntimeEvents(ctx, scopeA, RuntimeResourcePool, poolA, 20)
	if err != nil {
		t.Fatalf("list poolA runtime events: %v", err)
	}
	if len(poolAEvents) != 8 {
		t.Fatalf("len(poolAEvents) = %d, want 8", len(poolAEvents))
	}
	// Verify chronological transitions newest -> oldest (monotonic timestamps can
	// share the same microsecond inside fast tests; check the full ordered sequence).
	wantPairs := []struct {
		action  string
		status  string
		version int
		message string
	}{
		{RuntimeActionStop, RuntimeStatusStopped, 1, ""},
		{RuntimeActionStop, RuntimeStatusPending, 1, ""},
		{RuntimeActionRollback, RuntimeStatusActive, 1, ""},
		{RuntimeActionRollback, RuntimeStatusPending, 1, ""},
		{RuntimeActionApply, RuntimeStatusError, 2, "bind failed"},
		{RuntimeActionApply, RuntimeStatusPending, 2, ""},
		{RuntimeActionApply, RuntimeStatusActive, 1, ""},
		{RuntimeActionApply, RuntimeStatusPending, 1, ""},
	}
	for i, w := range wantPairs {
		got := poolAEvents[i]
		if got.Action != w.action || got.Status != w.status || got.Version != w.version || got.Message != w.message {
			t.Fatalf("event[%d] = (%s/%s v%d msg=%q), want (%s/%s v%d msg=%q)",
				i, got.Action, got.Status, got.Version, got.Message, w.action, w.status, w.version, w.message)
		}
	}

	// Tenant isolation: scopeB must see zero events for scopeA's pools.
	otherEvents, err := repo.ListRuntimeEvents(ctx, scopeB, RuntimeResourcePool, "", 20)
	if err != nil {
		t.Fatalf("list scopeB runtime events: %v", err)
	}
	if len(otherEvents) != 0 {
		t.Fatalf("scopeB saw %d events from scopeA", len(otherEvents))
	}

	// DeleteResourceState removes poolA's events while leaving poolB untouched.
	if err := repo.DeleteResourceState(ctx, scopeA, RuntimeResourcePool, poolA); err != nil {
		t.Fatalf("delete poolA runtime state: %v", err)
	}
	remaining, err := repo.ListRuntimeEvents(ctx, scopeA, RuntimeResourcePool, "", 20)
	if err != nil {
		t.Fatalf("list remaining events: %v", err)
	}
	if len(remaining) != 1 || remaining[0].ResourceID != poolB {
		t.Fatalf("remaining events after poolA delete = %+v", remaining)
	}
}
