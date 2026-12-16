package rules

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"nodehub/internal/store"
)

func openRuleTestDB(t *testing.T) (*store.Store, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := store.Open(ctx, url)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		s.Close()
		t.Fatalf("open fixture pool: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		s.Close()
	})
	return s, pool
}

func newRuleTestTenant(t *testing.T, s *store.Store) (store.TenantScope, func()) {
	t.Helper()
	tenantID := uuid.NewString()
	tenants := store.NewTenantRepository(s)
	if err := tenants.EnsureDefault(context.Background(), store.Tenant{
		ID: tenantID, Name: "Rules " + tenantID[:8], Slug: "rules-" + tenantID[:8],
	}); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	scope := store.TenantScope{TenantID: tenantID}
	return scope, func() { _ = tenants.Delete(context.Background(), scope) }
}

func insertRuleNode(t *testing.T, pool *pgxpool.Pool, tenantID, server string, archived bool, tagKeys []string) string {
	t.Helper()
	id := uuid.NewString()
	if tagKeys == nil {
		tagKeys = []string{}
	}
	var archivedAt any
	if archived {
		archivedAt = time.Now().UTC()
	}
	// country:jp conditions match the measured metric_country column. Mirror
	// the probe tag materializer: a fixture country tag also sets the measured
	// country so the two sources agree unless a test deliberately says
	// otherwise.
	var metricCountry any
	for _, key := range tagKeys {
		if namespace, value, ok := strings.Cut(key, ":"); ok && namespace == "country" && value != "" {
			metricCountry = strings.ToUpper(value)
		}
	}
	_, err := pool.Exec(context.Background(),
		`INSERT INTO nodes
		 (id, tenant_id, identity_hash, protocol, server, port, display_name,
		  visibility, trust_class, tier, enabled, archived_at, tag_keys, metric_country)
		 VALUES ($1,$2,$3,'vless',$4,443,$5,'private','T4','probation',true,$6,$7,$8)`,
		id, tenantID, id, server, server, archivedAt, tagKeys, metricCountry)
	if err != nil {
		t.Fatalf("insert node %s: %v", server, err)
	}
	// tag_keys is a cache derived from node_tags; materialize the fixture tags
	// so the rules engine's recalculation preserves them.
	for _, key := range tagKeys {
		namespace, value, ok := strings.Cut(key, ":")
		if !ok {
			t.Fatalf("invalid fixture tag %q", key)
		}
		addNodeTagDirect(t, pool, tenantID, id, namespace, value, "system")
	}
	return id
}

func addNodeTagDirect(t *testing.T, pool *pgxpool.Pool, tenantID, nodeID, namespace, value, origin string) {
	t.Helper()
	ctx := context.Background()
	_, err := pool.Exec(ctx,
		`INSERT INTO tags (id, tenant_id, namespace, value, system)
		 VALUES ($1,$2,$3,$4,false)
		 ON CONFLICT (tenant_id, namespace, value) DO NOTHING`,
		uuid.NewString(), tenantID, namespace, value)
	if err != nil {
		t.Fatalf("insert tag: %v", err)
	}
	var tagID string
	if err := pool.QueryRow(ctx,
		`SELECT id::text FROM tags WHERE tenant_id=$1 AND namespace=$2 AND value=$3`,
		tenantID, namespace, value).Scan(&tagID); err != nil {
		t.Fatalf("select tag: %v", err)
	}
	_, err = pool.Exec(ctx,
		`INSERT INTO node_tags (tenant_id, node_id, tag_id, origin)
		 VALUES ($1,$2,$3,$4)
		 ON CONFLICT (tenant_id, node_id, tag_id) DO UPDATE SET origin=EXCLUDED.origin`,
		tenantID, nodeID, tagID, origin)
	if err != nil {
		t.Fatalf("insert node tag: %v", err)
	}
}

func nodeRuleTags(t *testing.T, pool *pgxpool.Pool, tenantID, nodeID string) map[string]string {
	t.Helper()
	rows, err := pool.Query(context.Background(),
		`SELECT t.namespace || ':' || t.value, nt.origin
		 FROM node_tags nt
		 JOIN tags t ON t.tenant_id=nt.tenant_id AND t.id=nt.tag_id
		 WHERE nt.tenant_id=$1 AND nt.node_id=$2`,
		tenantID, nodeID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var key, origin string
		if err := rows.Scan(&key, &origin); err != nil {
			t.Fatal(err)
		}
		out[key] = origin
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func nodeTagKeys(t *testing.T, pool *pgxpool.Pool, tenantID, nodeID string) []string {
	t.Helper()
	var keys []string
	if err := pool.QueryRow(context.Background(),
		`SELECT tag_keys FROM nodes WHERE tenant_id=$1 AND id=$2`,
		tenantID, nodeID).Scan(&keys); err != nil {
		t.Fatal(err)
	}
	return keys
}

func containsString(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

func hasOrigin(tags map[string]string, origin string) bool {
	for _, got := range tags {
		if got == origin {
			return true
		}
	}
	return false
}

type testRuleRepository struct {
	repo *store.TagRuleRepository
}

func (r testRuleRepository) Create(ctx context.Context, scope store.TenantScope, in CreateRuleInput) (*Rule, error) {
	return r.repo.Create(ctx, scope, in)
}
func (r testRuleRepository) List(ctx context.Context, scope store.TenantScope) ([]Rule, error) {
	return r.repo.List(ctx, scope)
}
func (r testRuleRepository) Get(ctx context.Context, scope store.TenantScope, id string) (*Rule, error) {
	return r.repo.Get(ctx, scope, id)
}
func (r testRuleRepository) Update(ctx context.Context, scope store.TenantScope, id string, in UpdateRuleInput) (*Rule, error) {
	return r.repo.Update(ctx, scope, id, in)
}
func (r testRuleRepository) Reorder(ctx context.Context, scope store.TenantScope, items []RulePriority) ([]Rule, error) {
	return r.repo.Reorder(ctx, scope, items)
}
func (r testRuleRepository) Delete(ctx context.Context, scope store.TenantScope, id string) error {
	return r.repo.Delete(ctx, scope, id)
}
func (r testRuleRepository) ListEnabled(ctx context.Context, scope store.TenantScope) ([]Rule, error) {
	return r.repo.ListEnabled(ctx, scope)
}
func (r testRuleRepository) UpsertByName(ctx context.Context, scope store.TenantScope, in CreateRuleInput) (*Rule, bool, error) {
	return r.repo.UpsertByName(ctx, scope, in)
}

func (r testRuleRepository) WithTx(ctx context.Context, scope store.TenantScope, fn func(Transaction) error) error {
	return r.repo.WithTx(ctx, scope, func(tx *store.RuleTx) error { return fn(&testTransaction{tx: tx}) })
}

type testTransaction struct{ tx *store.RuleTx }

func (t *testTransaction) DeleteRuleOriginTags(ctx context.Context) ([]string, error) {
	return t.tx.DeleteRuleOriginTags(ctx)
}
func (t *testTransaction) MatchNodes(ctx context.Context, condition string) ([]string, error) {
	return t.tx.MatchNodes(ctx, condition)
}
func (t *testTransaction) AddRuleTags(ctx context.Context, nodeIDs []string, add []store.TagKey) (int, error) {
	return t.tx.AddRuleTags(ctx, nodeIDs, add)
}
func (t *testTransaction) RemoveRuleTags(ctx context.Context, nodeIDs []string, remove []store.TagKey) (int, error) {
	return t.tx.RemoveRuleTags(ctx, nodeIDs, remove)
}
func (t *testTransaction) RecalcTagKeys(ctx context.Context, nodeIDs []string) error {
	return t.tx.RecalcTagKeys(ctx, nodeIDs)
}

func TestApplyMatchingCountsAndTagKeys(t *testing.T) {
	s, pool := openRuleTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope, cleanup := newRuleTestTenant(t, s)
	defer cleanup()

	nJP := insertRuleNode(t, pool, scope.TenantID, "jp.example.test", false, []string{"country:jp"})
	nUS := insertRuleNode(t, pool, scope.TenantID, "us.example.test", false, []string{"country:us"})
	nArchived := insertRuleNode(t, pool, scope.TenantID, "archived.example.test", true, []string{"country:jp"})

	repo := store.NewTagRuleRepository(s)
	mustCreate := func(in store.CreateTagRuleInput) *store.TagRule {
		t.Helper()
		rule, err := repo.Create(ctx, scope, in)
		if err != nil {
			t.Fatalf("create rule %q: %v", in.Name, err)
		}
		return rule
	}
	priority := func(p int) *int { return &p }
	mustCreate(store.CreateTagRuleInput{
		Name: "Japan", Condition: "country:jp", Priority: priority(10),
		Add: []store.TagKey{{Namespace: "use", Value: "japan"}},
	})
	mustCreate(store.CreateTagRuleInput{
		Name: "All", Condition: "proto:vless", Priority: priority(20),
		Add: []store.TagKey{{Namespace: "use", Value: "all"}},
	})
	mustCreate(store.CreateTagRuleInput{
		Name: "US", Condition: "country:us", Priority: priority(30),
		Add: []store.TagKey{{Namespace: "use", Value: "us"}},
	})
	disabled := false
	mustCreate(store.CreateTagRuleInput{
		Name: "Disabled", Condition: "proto:vless", Priority: priority(5),
		Add: []store.TagKey{{Namespace: "use", Value: "disabled"}}, Enabled: &disabled,
	})

	svc := NewService(testRuleRepository{store.NewTagRuleRepository(s)})
	result, err := svc.Apply(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if result.MatchedNodes != 2 || result.Added != 4 || result.Removed != 0 {
		t.Fatalf("apply result = %+v, want matched=2 added=4 removed=0", result)
	}

	jp := nodeRuleTags(t, pool, scope.TenantID, nJP)
	if jp["use:japan"] != "rule" || jp["use:all"] != "rule" {
		t.Fatalf("japan tags = %+v", jp)
	}
	if _, ok := jp["use:disabled"]; ok {
		t.Fatal("disabled rule was applied")
	}
	us := nodeRuleTags(t, pool, scope.TenantID, nUS)
	if us["use:all"] != "rule" || us["use:us"] != "rule" {
		t.Fatalf("us tags = %+v", us)
	}
	if _, ok := us["use:japan"]; ok {
		t.Fatal("japan rule matched a US node")
	}
	if archived := nodeRuleTags(t, pool, scope.TenantID, nArchived); hasOrigin(archived, "rule") {
		t.Fatalf("archived node got rule tags %+v", archived)
	}

	jpKeys := nodeTagKeys(t, pool, scope.TenantID, nJP)
	for _, want := range []string{"country:jp", "use:all", "use:japan"} {
		if !containsString(jpKeys, want) {
			t.Fatalf("japan tag_keys = %v, missing %s", jpKeys, want)
		}
	}
	if containsString(jpKeys, "use:disabled") {
		t.Fatalf("disabled tag leaked into tag_keys: %v", jpKeys)
	}

	// A second Apply is a deterministic rebuild with the same effective rows.
	result, err = svc.Apply(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if result.MatchedNodes != 2 || result.Added != 4 || result.Removed != 0 {
		t.Fatalf("second apply result = %+v", result)
	}
	if got := nodeRuleTags(t, pool, scope.TenantID, nJP); got["use:japan"] != "rule" {
		t.Fatalf("second apply tags = %+v", got)
	}
}

func TestManualTagsSurviveRuleAddAndRemove(t *testing.T) {
	s, pool := openRuleTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope, cleanup := newRuleTestTenant(t, s)
	defer cleanup()

	n := insertRuleNode(t, pool, scope.TenantID, "manual.example.test", false, []string{"country:jp"})
	repo := store.NewTagRuleRepository(s)
	pinned := store.TagKey{Namespace: "use", Value: "pinned"}

	addRule, err := repo.Create(ctx, scope, store.CreateTagRuleInput{
		Name: "Add pinned", Condition: "country:jp",
		Add: []store.TagKey{pinned},
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(testRuleRepository{store.NewTagRuleRepository(s)})
	if _, err := svc.Apply(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if got := nodeRuleTags(t, pool, scope.TenantID, n); got["use:pinned"] != "rule" {
		t.Fatalf("rule add tags = %+v", got)
	}

	// A manual edit upgrades the same row to origin=manual.
	tags := store.NewTagRepository(s)
	if err := tags.ApplyManualTags(ctx, scope, n, []store.TagKey{pinned}, nil); err != nil {
		t.Fatal(err)
	}
	if got := nodeRuleTags(t, pool, scope.TenantID, n); got["use:pinned"] != "manual" {
		t.Fatalf("manual tag origin = %+v", got)
	}

	// Re-running the add rule must not overwrite manual.
	result, err := svc.Apply(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if result.Added != 0 {
		t.Fatalf("rule add over manual counted %d inserts", result.Added)
	}
	if got := nodeRuleTags(t, pool, scope.TenantID, n); got["use:pinned"] != "manual" {
		t.Fatalf("manual tag did not survive rule add: %+v", got)
	}

	removeRule, err := repo.Create(ctx, scope, store.CreateTagRuleInput{
		Name: "Remove pinned", Condition: "country:jp", Priority: intPtrTest(20),
		Remove: []store.TagKey{pinned},
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err = svc.Apply(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if result.Removed != 0 {
		t.Fatalf("rule remove deleted %d manual/auto rows", result.Removed)
	}
	if got := nodeRuleTags(t, pool, scope.TenantID, n); got["use:pinned"] != "manual" {
		t.Fatalf("manual tag did not survive rule remove: %+v", got)
	}

	// Deleting all rules rebuilds from scratch but still keeps manual tags.
	if err := repo.Delete(ctx, scope, addRule.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, scope, removeRule.ID); err != nil {
		t.Fatal(err)
	}
	result, err = svc.Apply(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if result.MatchedNodes != 0 {
		t.Fatalf("matched after deleting rules = %d, want 0", result.MatchedNodes)
	}
	if got := nodeRuleTags(t, pool, scope.TenantID, n); got["use:pinned"] != "manual" {
		t.Fatalf("manual tag did not survive rebuild: %+v", got)
	}
	if keys := nodeTagKeys(t, pool, scope.TenantID, n); !containsString(keys, "use:pinned") {
		t.Fatalf("manual tag missing from tag_keys: %v", keys)
	}
}

func TestRuleRemoveDeletesAutoTag(t *testing.T) {
	s, pool := openRuleTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope, cleanup := newRuleTestTenant(t, s)
	defer cleanup()

	n := insertRuleNode(t, pool, scope.TenantID, "auto.example.test", false,
		[]string{"country:jp", "use:temp"})
	addNodeTagDirect(t, pool, scope.TenantID, n, "use", "temp", "auto")
	if got := nodeRuleTags(t, pool, scope.TenantID, n); got["use:temp"] != "auto" {
		t.Fatalf("fixture auto tag = %+v", got)
	}

	repo := store.NewTagRuleRepository(s)
	if _, err := repo.Create(ctx, scope, store.CreateTagRuleInput{
		Name: "Drop temp", Condition: "country:jp",
		Remove: []store.TagKey{{Namespace: "use", Value: "temp"}},
	}); err != nil {
		t.Fatal(err)
	}

	result, err := NewService(testRuleRepository{store.NewTagRuleRepository(s)}).Apply(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if result.Removed != 1 {
		t.Fatalf("removed = %d, want 1 auto tag", result.Removed)
	}
	if got := nodeRuleTags(t, pool, scope.TenantID, n); got["use:temp"] != "" {
		t.Fatalf("auto tag still present: %+v", got)
	}
	if keys := nodeTagKeys(t, pool, scope.TenantID, n); containsString(keys, "use:temp") {
		t.Fatalf("removed auto tag still in tag_keys: %v", keys)
	}
	if keys := nodeTagKeys(t, pool, scope.TenantID, n); !containsString(keys, "country:jp") {
		t.Fatalf("unrelated tag lost from tag_keys: %v", keys)
	}
}

func TestPriorityOrderLaterRuleWins(t *testing.T) {
	s, pool := openRuleTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope, cleanup := newRuleTestTenant(t, s)
	defer cleanup()

	n := insertRuleNode(t, pool, scope.TenantID, "priority.example.test", false, []string{"country:jp"})
	repo := store.NewTagRuleRepository(s)
	svc := NewService(testRuleRepository{store.NewTagRuleRepository(s)})
	conflict := store.TagKey{Namespace: "use", Value: "conflict"}

	add, err := repo.Create(ctx, scope, store.CreateTagRuleInput{
		Name: "Add first", Condition: "country:jp", Priority: intPtrTest(10),
		Add: []store.TagKey{conflict},
	})
	if err != nil {
		t.Fatal(err)
	}
	remove, err := repo.Create(ctx, scope, store.CreateTagRuleInput{
		Name: "Remove later", Condition: "country:jp", Priority: intPtrTest(20),
		Remove: []store.TagKey{conflict},
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := svc.Apply(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if result.Added != 1 || result.Removed != 1 {
		t.Fatalf("add-then-remove result = %+v", result)
	}
	if _, ok := nodeRuleTags(t, pool, scope.TenantID, n)[conflict.String()]; ok {
		t.Fatal("later remove did not win")
	}

	// Reverse priorities: remove first, add later. Later add wins.
	if err := repo.Delete(ctx, scope, add.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, scope, remove.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Create(ctx, scope, store.CreateTagRuleInput{
		Name: "Remove first", Condition: "country:jp", Priority: intPtrTest(10),
		Remove: []store.TagKey{conflict},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Create(ctx, scope, store.CreateTagRuleInput{
		Name: "Add later", Condition: "country:jp", Priority: intPtrTest(20),
		Add: []store.TagKey{conflict},
	}); err != nil {
		t.Fatal(err)
	}
	result, err = svc.Apply(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if result.Added != 1 {
		t.Fatalf("remove-then-add added = %d, want 1", result.Added)
	}
	if got := nodeRuleTags(t, pool, scope.TenantID, n); got[conflict.String()] != "rule" {
		t.Fatalf("later add did not win: %+v", got)
	}
}

func TestRuleTenantIsolationAndDisabled(t *testing.T) {
	s, pool := openRuleTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scopeA, cleanupA := newRuleTestTenant(t, s)
	defer cleanupA()
	scopeB, cleanupB := newRuleTestTenant(t, s)
	defer cleanupB()

	nodeA := insertRuleNode(t, pool, scopeA.TenantID, "a.example.test", false, []string{"country:jp"})
	nodeB := insertRuleNode(t, pool, scopeB.TenantID, "b.example.test", false, []string{"country:jp"})

	repo := store.NewTagRuleRepository(s)
	if _, err := repo.Create(ctx, scopeA, store.CreateTagRuleInput{
		Name: "Tenant A", Condition: "country:jp",
		Add: []store.TagKey{{Namespace: "use", Value: "tenant-a"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Create(ctx, scopeB, store.CreateTagRuleInput{
		Name: "Tenant B", Condition: "country:jp",
		Add: []store.TagKey{{Namespace: "use", Value: "tenant-b"}},
	}); err != nil {
		t.Fatal(err)
	}
	disabled := false
	if _, err := repo.Create(ctx, scopeA, store.CreateTagRuleInput{
		Name: "Disabled A", Condition: "country:jp",
		Add: []store.TagKey{{Namespace: "use", Value: "off"}}, Enabled: &disabled,
	}); err != nil {
		t.Fatal(err)
	}

	svc := NewService(testRuleRepository{store.NewTagRuleRepository(s)})
	if _, err := svc.Apply(ctx, scopeA); err != nil {
		t.Fatal(err)
	}
	aTags := nodeRuleTags(t, pool, scopeA.TenantID, nodeA)
	if aTags["use:tenant-a"] != "rule" {
		t.Fatalf("tenant A tags = %+v", aTags)
	}
	if _, ok := aTags["use:off"]; ok {
		t.Fatal("disabled rule was applied")
	}
	if bTags := nodeRuleTags(t, pool, scopeB.TenantID, nodeB); hasOrigin(bTags, "rule") {
		t.Fatalf("apply(A) changed tenant B: %+v", bTags)
	}

	if _, err := svc.Apply(ctx, scopeB); err != nil {
		t.Fatal(err)
	}
	if bTags := nodeRuleTags(t, pool, scopeB.TenantID, nodeB); bTags["use:tenant-b"] != "rule" {
		t.Fatalf("tenant B tags = %+v", bTags)
	}
	if aTags := nodeRuleTags(t, pool, scopeA.TenantID, nodeA); aTags["use:tenant-a"] != "rule" {
		t.Fatalf("apply(B) changed tenant A: %+v", aTags)
	}
}

func TestApplyRemovesStaleRuleTags(t *testing.T) {
	s, pool := openRuleTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope, cleanup := newRuleTestTenant(t, s)
	defer cleanup()

	n := insertRuleNode(t, pool, scope.TenantID, "stale.example.test", false, []string{"country:jp"})
	repo := store.NewTagRuleRepository(s)
	rule, err := repo.Create(ctx, scope, store.CreateTagRuleInput{
		Name: "Stale", Condition: "country:jp",
		Add: []store.TagKey{{Namespace: "use", Value: "stale"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(testRuleRepository{store.NewTagRuleRepository(s)})
	if _, err := svc.Apply(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if got := nodeRuleTags(t, pool, scope.TenantID, n); got["use:stale"] != "rule" {
		t.Fatalf("initial rule tag = %+v", got)
	}

	if err := repo.Delete(ctx, scope, rule.ID); err != nil {
		t.Fatal(err)
	}
	result, err := svc.Apply(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if result.MatchedNodes != 0 {
		t.Fatalf("matched after rule delete = %d, want 0", result.MatchedNodes)
	}
	if got := nodeRuleTags(t, pool, scope.TenantID, n); got["use:stale"] != "" {
		t.Fatalf("stale rule tag survived rebuild: %+v", got)
	}
	if keys := nodeTagKeys(t, pool, scope.TenantID, n); containsString(keys, "use:stale") {
		t.Fatalf("stale rule tag still in tag_keys: %v", keys)
	}
	if keys := nodeTagKeys(t, pool, scope.TenantID, n); !containsString(keys, "country:jp") {
		t.Fatalf("unrelated tag lost from tag_keys: %v", keys)
	}
}

func intPtrTest(v int) *int { return &v }
