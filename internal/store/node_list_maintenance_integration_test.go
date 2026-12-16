package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestNodeListMaintainedColumnsIntegration covers the two D-049 P1 follow-up
// maintenance paths: sort_name (alias -> primary sighting name -> display_name)
// and last_checked_at (GREATEST of probe time and inspection created_at).
func TestNodeListMaintainedColumnsIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Node list maintained columns")
	defer cleanup()

	sourceID := insertAliasTestSource(t, s, scope.TenantID, "Primary Source", "subscription_url", SourceCategoryPaidSubscription)
	snapshotID := insertTestSourceSnapshot(t, s, scope.TenantID, sourceID)
	nodeID := uuid.NewString()
	if _, err := NewIngestRepository(s).Apply(ctx, scope, sourceID, snapshotID,
		[]NodeInput{{
			ID: nodeID, IdentityHash: "maintained:1", Protocol: "vless",
			Server: "maint.example.com", Port: 443, DisplayName: "Display name",
			Visibility: "private", TrustClass: "T1",
		}},
		[]SightingInput{{NodeIndex: 0, Name: "Sighting name", TrustClass: "T1", Visibility: "private"}},
		nil); err != nil {
		t.Fatalf("ingest node: %v", err)
	}

	var sortName string
	var lastChecked *time.Time
	read := func() {
		t.Helper()
		if err := s.pool.QueryRow(ctx,
			`SELECT sort_name, last_checked_at FROM nodes WHERE tenant_id=$1 AND id=$2`,
			scope.TenantID, nodeID).Scan(&sortName, &lastChecked); err != nil {
			t.Fatalf("read maintained columns: %v", err)
		}
	}

	read()
	if sortName != "Sighting name" {
		t.Fatalf("sort_name = %q, want primary sighting name", sortName)
	}
	if lastChecked != nil {
		t.Fatalf("last_checked_at = %v, want NULL before any check", lastChecked)
	}

	// An alias wins over the sighting name.
	alias := "Alias name"
	if _, err := NewNodeRepository(s).Update(ctx, scope, nodeID, UpdateNodeInput{Alias: &alias}); err != nil {
		t.Fatalf("set alias: %v", err)
	}
	read()
	if sortName != alias {
		t.Fatalf("sort_name after alias = %q, want %q", sortName, alias)
	}

	// Clearing the alias falls back to the sighting name, not to display_name.
	empty := ""
	if _, err := NewNodeRepository(s).Update(ctx, scope, nodeID, UpdateNodeInput{Alias: &empty}); err != nil {
		t.Fatalf("clear alias: %v", err)
	}
	read()
	if sortName != "Sighting name" {
		t.Fatalf("sort_name after clearing alias = %q, want sighting name", sortName)
	}

	// A probe result stamps last_checked_at.
	probeAt := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Microsecond)
	if err := NewProbeRepository(s).RecordProbeResult(ctx, scope, ProbeResult{
		NodeID: nodeID, Level: 1, OK: true, ProbedAt: probeAt,
	}); err != nil {
		t.Fatalf("record probe: %v", err)
	}
	read()
	if lastChecked == nil || !lastChecked.Equal(probeAt) {
		t.Fatalf("last_checked_at after probe = %v, want %v", lastChecked, probeAt)
	}

	// An inspection created later advances last_checked_at to max(probe,
	// inspection). Complete stamps the row's created_at, not completed_at.
	inspections := NewInspectionRepository(s)
	inspection, err := inspections.Create(ctx, scope, nodeID, []string{"ip"}, time.Minute)
	if err != nil {
		t.Fatalf("create inspection: %v", err)
	}
	inspectAt := probeAt.Add(time.Hour)
	if _, err := s.pool.Exec(ctx,
		`UPDATE node_inspections SET created_at=$3 WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, inspection.ID, inspectAt); err != nil {
		t.Fatalf("set inspection time: %v", err)
	}
	if _, err := inspections.Complete(ctx, scope, inspection.ID, inspection.RunID,
		InspectionStatusCompleted, map[string]json.RawMessage{"ip": json.RawMessage(`{"ok":true}`)}); err != nil {
		t.Fatalf("complete inspection: %v", err)
	}
	read()
	if lastChecked == nil || !lastChecked.Equal(inspectAt) {
		t.Fatalf("last_checked_at after inspection = %v, want %v", lastChecked, inspectAt)
	}
}

// TestSourceCategoryChangeRecomputesSortNameIntegration covers the cross-table
// dependency between sources.category and nodes.sort_name: the primary-sighting
// rule prefers paid_subscription, so re-categorising a source must rewrite the
// list key of every node it sighted, not only its derived category.
func TestSourceCategoryChangeRecomputesSortNameIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Source category sort name")
	defer cleanup()

	// Fresh ids keep the stable source-id tiebreak observable without colliding
	// with fixtures in other packages: the paid source gets the higher id, so
	// after it is demoted the lower-id free source becomes primary.
	lowID, highID := uuid.NewString(), uuid.NewString()
	if lowID > highID {
		lowID, highID = highID, lowID
	}
	paidID := insertAliasTestSourceWithID(t, s, scope.TenantID,
		highID, "Paid source", "subscription_url", SourceCategoryPaidSubscription)
	freeID := insertAliasTestSourceWithID(t, s, scope.TenantID,
		lowID, "Free source", "subscription_url", SourceCategoryPublicFree)

	ingest := func(sourceID, name string) {
		t.Helper()
		snapshotID := insertTestSourceSnapshot(t, s, scope.TenantID, sourceID)
		if _, err := NewIngestRepository(s).Apply(ctx, scope, sourceID, snapshotID,
			[]NodeInput{{
				ID: uuid.NewString(), IdentityHash: "sort-name:shared", Protocol: "vless",
				Server: "shared.example.com", Port: 443, DisplayName: "Display name",
				Visibility: "private", TrustClass: "T1",
			}},
			[]SightingInput{{NodeIndex: 0, Name: name, TrustClass: "T1", Visibility: "private"}},
			nil); err != nil {
			t.Fatalf("ingest %s: %v", name, err)
		}
	}
	ingest(paidID, "Paid name")
	ingest(freeID, "Free name")

	// The paid sighting is older; it still wins the name key while its source
	// keeps the paid category.
	if _, err := s.pool.Exec(ctx,
		`UPDATE sightings SET last_seen_at = now() - interval '1 hour'
		 WHERE tenant_id=$1 AND source_id=$2`, scope.TenantID, paidID); err != nil {
		t.Fatalf("age paid sighting: %v", err)
	}

	var nodeID, sortName string
	read := func() {
		t.Helper()
		if err := s.pool.QueryRow(ctx,
			`SELECT id::text, sort_name FROM nodes
			 WHERE tenant_id=$1 AND server='shared.example.com'`,
			scope.TenantID).Scan(&nodeID, &sortName); err != nil {
			t.Fatalf("read node: %v", err)
		}
	}
	read()
	if sortName != "Paid name" {
		t.Fatalf("sort_name before category change = %q, want Paid name", sortName)
	}

	// Dropping the paid priority makes the lower-id free source primary. The
	// source update must rewrite sort_name in the same transaction.
	freeCategory := SourceCategoryPublicFree
	if _, err := NewSourceRepository(s).Update(ctx, scope, paidID, SourceUpdate{Category: &freeCategory}); err != nil {
		t.Fatalf("update source category: %v", err)
	}
	read()
	if sortName != "Free name" {
		t.Fatalf("sort_name after category change = %q, want Free name", sortName)
	}

	// The API's primary source agrees with the maintained sort key.
	node, err := NewNodeRepository(s).GetByID(ctx, scope, nodeID)
	if err != nil {
		t.Fatalf("get node: %v", err)
	}
	if node.SourceName != "Free name" {
		t.Fatalf("sourceName = %q, want Free name", node.SourceName)
	}
}

// TestNodeListIngestControlCharacterNameCursorIntegration reproduces the
// end-to-end path: ingest stores name_in_source verbatim (a newline is valid
// PostgreSQL text), sort_name carries that newline, and the cursor SearchPage
// issues for the name ordering must be accepted on the next page.
func TestNodeListIngestControlCharacterNameCursorIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Node list control name cursor")
	defer cleanup()

	sourceID := insertAliasTestSource(t, s, scope.TenantID, "Control names", "subscription_url", SourceCategoryPublicFree)
	snapshotID := insertTestSourceSnapshot(t, s, scope.TenantID, sourceID)
	if _, err := NewIngestRepository(s).Apply(ctx, scope, sourceID, snapshotID,
		[]NodeInput{
			{ID: uuid.NewString(), IdentityHash: "ctrl:1", Protocol: "vless",
				Server: "ctrl1.example.com", Port: 443, DisplayName: "Ctrl 1",
				Visibility: "private", TrustClass: "T1"},
			{ID: uuid.NewString(), IdentityHash: "ctrl:2", Protocol: "vless",
				Server: "ctrl2.example.com", Port: 443, DisplayName: "Ctrl 2",
				Visibility: "private", TrustClass: "T1"},
		},
		[]SightingInput{
			{NodeIndex: 0, Name: "a\nb", TrustClass: "T1", Visibility: "private"},
			{NodeIndex: 1, Name: "zzz", TrustClass: "T1", Visibility: "private"},
		}, nil); err != nil {
		t.Fatalf("ingest control names: %v", err)
	}

	repo := NewNodeRepository(s)
	first, err := repo.SearchPage(ctx, scope, NodeSearchInput{
		Limit: 1, Sort: NodeSortName, Dir: NodeSortAsc,
	})
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	if len(first.Nodes) != 1 || first.Nodes[0].SortName != "a\nb" {
		t.Fatalf("page 1 = %+v", first.Nodes)
	}
	if first.NextCursor == "" {
		t.Fatal("page 1 cursor missing")
	}
	second, err := repo.SearchPage(ctx, scope, NodeSearchInput{
		Limit: 1, Sort: NodeSortName, Dir: NodeSortAsc, Cursor: first.NextCursor,
	})
	if err != nil {
		t.Fatalf("page 2 with server-issued cursor: %v", err)
	}
	if len(second.Nodes) != 1 || second.Nodes[0].SortName != "zzz" {
		t.Fatalf("page 2 = %+v", second.Nodes)
	}
}

func TestNodeDisplayNameLengthConstraintIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	scope, cleanup := newPoolTestTenant(t, s, "Node display name length")
	defer cleanup()

	_, err := s.pool.Exec(ctx,
		`INSERT INTO nodes (id, tenant_id, identity_hash, protocol, server, port, display_name)
		 VALUES ($1,$2,$3,'vless','long.example.com',443,$4)`,
		uuid.NewString(), scope.TenantID, uuid.NewString(), strings.Repeat("x", 201))
	if err == nil {
		t.Fatal("201-character display_name accepted")
	}
	if !strings.Contains(err.Error(), "nodes_display_name_len_check") {
		t.Fatalf("display_name error = %v, want nodes_display_name_len_check", err)
	}
}

// TestNodeServerLengthConstraintIntegration proves migration 000029 bounds the
// raw server that feeds nodes_tenant_endpoint_id_idx. 255 characters pass, 256
// are rejected by the database backstop even when a caller bypasses ingest.
func TestNodeServerLengthConstraintIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	scope, cleanup := newPoolTestTenant(t, s, "Node server length")
	defer cleanup()

	insert := func(server string) error {
		_, err := s.pool.Exec(ctx,
			`INSERT INTO nodes (id, tenant_id, identity_hash, protocol, server, port)
			 VALUES ($1,$2,$3,'vless',$4,443)`,
			uuid.NewString(), scope.TenantID, uuid.NewString(), server)
		return err
	}
	err := insert(strings.Repeat("x", 256))
	if err == nil {
		t.Fatal("256-character server accepted")
	}
	if !strings.Contains(err.Error(), "nodes_server_len_check") {
		t.Fatalf("server error = %v, want nodes_server_len_check", err)
	}
	if err := insert(strings.Repeat("x", 255)); err != nil {
		t.Fatalf("255-character server rejected: %v", err)
	}
}

// TestIngestSortNameSkipsUnchangedRowsIntegration proves the ingest-side
// sort_name maintenance only writes rows whose key actually changes. Without
// the IS DISTINCT FROM guard a repeated import rewrites every node the source
// has ever touched. It also checks the name/alias precedence against the
// migration 000028 definition.
func TestIngestSortNameSkipsUnchangedRowsIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Ingest sort name writes")
	defer cleanup()

	sourceID := insertAliasTestSource(t, s, scope.TenantID, "Sort writes", "subscription_url", SourceCategoryPublicFree)
	nodeID := uuid.NewString()
	apply := func(snapshotID, name string) IngestResult {
		t.Helper()
		res, err := NewIngestRepository(s).Apply(ctx, scope, sourceID, snapshotID,
			[]NodeInput{{
				ID: nodeID, IdentityHash: "sort-writes:1", Protocol: "vless",
				Server: "writes.example.com", Port: 443, DisplayName: "Display name",
				Visibility: "private", TrustClass: "T1",
			}},
			[]SightingInput{{NodeIndex: 0, Name: name, TrustClass: "T1", Visibility: "private"}},
			nil)
		if err != nil {
			t.Fatalf("apply %q: %v", name, err)
		}
		return res
	}
	read := func() string {
		t.Helper()
		var sortName string
		if err := s.pool.QueryRow(ctx,
			`SELECT sort_name FROM nodes WHERE tenant_id=$1 AND id=$2`,
			scope.TenantID, nodeID).Scan(&sortName); err != nil {
			t.Fatalf("read sort_name: %v", err)
		}
		return sortName
	}

	snapshotID := insertTestSourceSnapshot(t, s, scope.TenantID, sourceID)
	first := apply(snapshotID, "Original name")
	if first.SortNamesUpdated != 1 {
		t.Fatalf("first ingest updated %d sort names, want 1", first.SortNamesUpdated)
	}
	if got := read(); got != "Original name" {
		t.Fatalf("sort_name = %q, want the sighting name", got)
	}

	second := apply(snapshotID, "Original name")
	if second.SortNamesUpdated != 0 {
		t.Fatalf("repeated ingest updated %d sort names, want 0", second.SortNamesUpdated)
	}
	if got := read(); got != "Original name" {
		t.Fatalf("sort_name after repeated ingest = %q, want unchanged", got)
	}

	renamedSnapshot := insertTestSourceSnapshot(t, s, scope.TenantID, sourceID)
	third := apply(renamedSnapshot, "Renamed")
	if third.SortNamesUpdated != 1 {
		t.Fatalf("renamed ingest updated %d sort names, want 1", third.SortNamesUpdated)
	}
	if got := read(); got != "Renamed" {
		t.Fatalf("sort_name after rename = %q, want Renamed", got)
	}

	// The alias wins over the sighting name and a repeated ingest must not
	// rewrite the row.
	alias := "Alias name"
	if _, err := NewNodeRepository(s).Update(ctx, scope, nodeID, UpdateNodeInput{Alias: &alias}); err != nil {
		t.Fatalf("set alias: %v", err)
	}
	if got := read(); got != alias {
		t.Fatalf("sort_name after alias = %q, want %q", got, alias)
	}
	fourth := apply(renamedSnapshot, "Renamed")
	if fourth.SortNamesUpdated != 0 {
		t.Fatalf("alias ingest updated %d sort names, want 0", fourth.SortNamesUpdated)
	}
	latestSnapshot := insertTestSourceSnapshot(t, s, scope.TenantID, sourceID)
	fifth := apply(latestSnapshot, "Renamed again")
	if fifth.SortNamesUpdated != 0 {
		t.Fatalf("alias hide changed name updated %d sort names, want 0", fifth.SortNamesUpdated)
	}
	if got := read(); got != alias {
		t.Fatalf("sort_name with alias after rename = %q, want %q", got, alias)
	}

	// Clearing the alias falls back to the latest sighting name.
	empty := ""
	if _, err := NewNodeRepository(s).Update(ctx, scope, nodeID, UpdateNodeInput{Alias: &empty}); err != nil {
		t.Fatalf("clear alias: %v", err)
	}
	if got := read(); got != "Renamed again" {
		t.Fatalf("sort_name after clearing alias = %q, want Renamed again", got)
	}
}

func TestNodeListSortIndexesIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	rows, err := s.pool.Query(ctx,
		`SELECT indexname FROM pg_indexes WHERE schemaname='public' AND tablename='nodes'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		got[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"nodes_tenant_sort_name_id_idx",
		"nodes_tenant_last_checked_id_idx",
		"nodes_tenant_endpoint_id_idx",
		"nodes_tenant_tier_rank_id_idx",
		"nodes_tenant_reachability_rank_id_idx",
	} {
		if !got[name] {
			t.Fatalf("index %s missing (have %v)", name, got)
		}
	}
	for _, name := range []string{
		"nodes_tenant_last_seen_idx",
		"nodes_tenant_tier_id_idx",
		"nodes_tenant_last_probe_ok_id_asc_idx",
		"nodes_tenant_last_probe_ok_id_desc_idx",
		"nodes_tenant_last_probe_at_id_asc_idx",
		"nodes_tenant_last_probe_at_id_desc_idx",
		"nodes_tenant_display_name_id_idx",
	} {
		if got[name] {
			t.Fatalf("redundant index %s still present", name)
		}
	}
}

// TestNodeListPagePlansIntegration proves that page 2 of every sort key uses
// an index condition rather than scanning and discarding all rows ahead of the
// cursor. It seeds 10k nodes inside the test tenant, obtains a real cursor from
// SearchPage, and EXPLAINs the exact SQL buildNodePageQuery produces.
func TestNodeListPagePlansIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Node list page plans")
	defer cleanup()

	if _, err := s.pool.Exec(ctx, `
		INSERT INTO nodes
		  (id, tenant_id, identity_hash, protocol, server, port, display_name, visibility,
		   trust_class, tier, score, enabled, last_seen_at, last_probe_ok, last_probe_at,
		   last_checked_at, tag_keys, source_category,
		   metric_latency_ms, metric_probe_level, metric_throughput_bps, metric_country,
		   metric_exit_ip, metric_unlock_granted, metric_unlock_rank)
		SELECT md5($2 || '-' || i)::uuid, $1::uuid, $2 || '-' || i,
		       (ARRAY['vless','vmess','trojan','ss'])[1+(i%4)],
		       'srv-'||lpad(i::text,5,'0'), 443, 'node-'||lpad(i::text,5,'0'),
		       'private', (ARRAY['T0','T1','T2','T3','T4'])[1+(i%5)],
		       (ARRAY['core','good','probation','flaky','dead','archived'])[1+(i%6)],
		       (i%100)::numeric, i%2=0,
		       timestamptz '2026-01-01 00:00:00+00' + make_interval(secs=>i),
		       CASE i%3 WHEN 0 THEN true WHEN 1 THEN false ELSE NULL END,
		       timestamptz '2026-01-01 00:00:00+00' + make_interval(secs=>i),
		       CASE WHEN i%5=0 THEN NULL
		            ELSE timestamptz '2026-01-01 00:00:00+00' + make_interval(secs=>i) END,
		       ARRAY['country:jp'],
		       (ARRAY['paid_subscription','public_free','wild','unclassified'])[1+(i%4)],
		       CASE WHEN i%5=0 THEN NULL ELSE (i%200)::int END,
		       CASE WHEN i%5=0 THEN NULL ELSE (i%3)::int END,
		       CASE WHEN i%4=0 THEN NULL ELSE (i*1000)::bigint END,
		       CASE WHEN i%7=0 THEN NULL
		            ELSE (ARRAY['JP','US','SG','DE'])[1+(i%4)] END,
		       CASE WHEN i%5=0 THEN NULL ELSE '203.0.113.7' END,
		       CASE WHEN i%6=0 THEN NULL ELSE (i%9)::int END,
		       CASE WHEN i%6=0 THEN NULL ELSE (i%3)::smallint END
		FROM generate_series(0,9999) i`,
		scope.TenantID, "plan"); err != nil {
		t.Fatalf("seed plan nodes: %v", err)
	}
	if _, err := s.pool.Exec(ctx, `ANALYZE nodes`); err != nil {
		t.Fatalf("analyze nodes: %v", err)
	}
	t.Cleanup(func() {
		cleanup()
		_, _ = s.pool.Exec(context.Background(), `ANALYZE nodes`)
	})

	repo := NewNodeRepository(s)
	keys := []NodeSortKey{
		NodeSortLastSeen, NodeSortScore, NodeSortTier, NodeSortTrust,
		NodeSortProtocol, NodeSortName, NodeSortEnabled, NodeSortReachability,
		NodeSortLastChecked, NodeSortSourceCategory, NodeSortEndpoint,
		NodeSortLatency, NodeSortThroughput, NodeSortCountry, NodeSortUnlock,
		NodeSortUnlockCount,
	}
	for _, key := range keys {
		for _, dir := range []NodeSortDir{NodeSortAsc, NodeSortDesc} {
			t.Run(fmt.Sprintf("%s_%s", key, dir), func(t *testing.T) {
				first, err := repo.SearchPage(ctx, scope, NodeSearchInput{Limit: 10, Sort: key, Dir: dir})
				if err != nil {
					t.Fatalf("page 1: %v", err)
				}
				if first.NextCursor == "" {
					t.Fatal("page 1 cursor missing")
				}
				cursor, err := decodeNodeCursor(first.NextCursor, key, dir)
				if err != nil {
					t.Fatalf("decode cursor: %v", err)
				}
				spec, _ := nodeSortSpecFor(key)
				where, qArgs, err := buildNodeWhere("", "", "")
				if err != nil {
					t.Fatal(err)
				}
				baseArgs := []any{scope.TenantID}
				baseArgs = append(baseArgs, qArgs...)
				sql, sqlArgs, err := buildNodePageQuery(where, spec, dir, &cursor, baseArgs, 11)
				if err != nil {
					t.Fatalf("build page SQL: %v", err)
				}

				rows, err := s.pool.Query(ctx, "EXPLAIN "+sql, sqlArgs...)
				if err != nil {
					t.Fatalf("explain: %v", err)
				}
				defer rows.Close()
				var plan strings.Builder
				for rows.Next() {
					var line string
					if err := rows.Scan(&line); err != nil {
						t.Fatalf("scan plan: %v", err)
					}
					plan.WriteString(line)
					plan.WriteByte('\n')
				}
				if err := rows.Err(); err != nil {
					t.Fatalf("plan rows: %v", err)
				}
				text := plan.String()
				if !strings.Contains(text, "Index Cond") {
					t.Fatalf("page 2 plan has no Index Cond:\n%s", text)
				}
				if strings.Contains(text, "Seq Scan on nodes") {
					t.Fatalf("page 2 plan scans nodes sequentially:\n%s", text)
				}
			})
		}
	}
}

// TestIngestSharedSourcesStableSortNameIntegration reproduces the shared-node
// write amplification: two same-category sources sight the same nodes and are
// refreshed alternately. The primary source and sort_name must stay stable, so
// only the first import can change the name key.
func TestIngestSharedSourcesStableSortNameIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Shared sources stable sort name")
	defer cleanup()

	// Fresh ids avoid fixtures in other packages; the lower id is source A, so
	// A is the deterministic primary.
	lowID, highID := uuid.NewString(), uuid.NewString()
	if lowID > highID {
		lowID, highID = highID, lowID
	}
	sourceA := insertAliasTestSourceWithID(t, s, scope.TenantID,
		lowID, "Source A", "subscription_url", SourceCategoryPublicFree)
	sourceB := insertAliasTestSourceWithID(t, s, scope.TenantID,
		highID, "Source B", "subscription_url", SourceCategoryPublicFree)

	const shared = 4
	servers := make([]string, shared)
	for i := range servers {
		servers[i] = fmt.Sprintf("shared-%d.example.com", i)
	}
	ingest := func(sourceID, prefix string) IngestResult {
		t.Helper()
		snapshotID := insertTestSourceSnapshot(t, s, scope.TenantID, sourceID)
		nodes := make([]NodeInput, 0, shared)
		sightings := make([]SightingInput, 0, shared)
		for i, server := range servers {
			nodes = append(nodes, NodeInput{
				ID: uuid.NewString(), IdentityHash: "shared-sort:" + server, Protocol: "vless",
				Server: server, Port: 443, DisplayName: "Shared display",
				Visibility: "private", TrustClass: "T1",
			})
			sightings = append(sightings, SightingInput{
				NodeIndex: i, Name: fmt.Sprintf("%s-%d", prefix, i), TrustClass: "T1", Visibility: "private",
			})
		}
		res, err := NewIngestRepository(s).Apply(ctx, scope, sourceID, snapshotID, nodes, sightings, nil)
		if err != nil {
			t.Fatalf("ingest %s: %v", sourceID, err)
		}
		return res
	}

	first := ingest(sourceA, "A")
	if first.SortNamesUpdated != int64(shared) {
		t.Fatalf("first ingest updated %d sort names, want %d", first.SortNamesUpdated, shared)
	}
	// Source B joins later but cannot steal the stable primary slot.
	if second := ingest(sourceB, "B"); second.SortNamesUpdated != 0 {
		t.Fatalf("second source ingest updated %d sort names, want 0", second.SortNamesUpdated)
	}
	// Alternating refreshes must not rewrite any shared node.
	if again := ingest(sourceB, "B"); again.SortNamesUpdated != 0 {
		t.Fatalf("repeated B ingest updated %d sort names, want 0", again.SortNamesUpdated)
	}
	if again := ingest(sourceA, "A"); again.SortNamesUpdated != 0 {
		t.Fatalf("repeated A ingest updated %d sort names, want 0", again.SortNamesUpdated)
	}

	rows, err := s.pool.Query(ctx,
		`SELECT sort_name FROM nodes WHERE tenant_id=$1 ORDER BY server`, scope.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	i := 0
	for rows.Next() {
		var sortName string
		if err := rows.Scan(&sortName); err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf("A-%d", i)
		if sortName != want {
			t.Fatalf("sort_name[%d] = %q, want stable primary %q", i, sortName, want)
		}
		i++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if i != shared {
		t.Fatalf("shared nodes = %d, want %d", i, shared)
	}

	// The API's primary source must keep agreeing with the maintained key.
	ids, err := s.pool.Query(ctx,
		`SELECT id::text FROM nodes WHERE tenant_id=$1 ORDER BY server`, scope.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	defer ids.Close()
	nodeRepo := NewNodeRepository(s)
	i = 0
	for ids.Next() {
		var id string
		if err := ids.Scan(&id); err != nil {
			t.Fatal(err)
		}
		node, err := nodeRepo.GetByID(ctx, scope, id)
		if err != nil {
			t.Fatalf("get node %d: %v", i, err)
		}
		want := fmt.Sprintf("A-%d", i)
		if node.SourceName != want || node.SortName != want {
			t.Fatalf("node %d sourceName=%q sortName=%q, want %q", i, node.SourceName, node.SortName, want)
		}
		i++
	}
	if err := ids.Err(); err != nil {
		t.Fatal(err)
	}
}
