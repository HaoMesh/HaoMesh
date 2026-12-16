package ingest

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"haomesh/internal/store"
)

type testStore struct {
	st *store.Store
}

func (s testStore) GetSource(ctx context.Context, scope store.TenantScope, id string) (*store.Source, error) {
	return store.NewSourceRepository(s.st).Get(ctx, scope, id)
}
func (s testStore) UpdateFetchState(ctx context.Context, scope store.TenantScope, id string, st store.FetchState) error {
	return store.NewSourceRepository(s.st).UpdateFetchState(ctx, scope, id, st)
}
func (s testStore) CreateSnapshot(ctx context.Context, scope store.TenantScope, snap store.Snapshot) (*store.Snapshot, error) {
	return store.NewSnapshotRepository(s.st).Create(ctx, scope, snap)
}
func (s testStore) UpdateSnapshotResult(ctx context.Context, scope store.TenantScope, id, status string, entryCount, errorCount int) error {
	return store.NewSnapshotRepository(s.st).UpdateResult(ctx, scope, id, status, entryCount, errorCount)
}
func (s testStore) Apply(ctx context.Context, scope store.TenantScope, sourceID, snapshotID string, nodes []store.NodeInput, sightings []store.SightingInput, ingestErrors []store.IngestErrorInput) (store.IngestResult, error) {
	return store.NewIngestRepository(s.st).Apply(ctx, scope, sourceID, snapshotID, nodes, sightings, ingestErrors)
}
func (s testStore) ApplySystemTagsForNodes(ctx context.Context, scope store.TenantScope, sourceID string, nodeIDs []string) error {
	return store.NewTagRepository(s.st).ApplySystemTagsForNodes(ctx, scope, sourceID, nodeIDs)
}
func (s testStore) SetNodeCountriesIfEmpty(ctx context.Context, scope store.TenantScope, updates []store.NodeCountry) (int, error) {
	return store.NewSourceRepository(s.st).SetNodeCountriesIfEmpty(ctx, scope, updates)
}
func (s testStore) ListNodesMissingCountry(ctx context.Context, scope store.TenantScope, sourceID string, limit int) ([]store.NodeName, error) {
	return store.NewSourceRepository(s.st).ListNodesMissingCountry(ctx, scope, sourceID, limit)
}
func (s testStore) RequeueProbeSchedules(ctx context.Context, scope store.TenantScope, nodeIDs []string) (int, error) {
	return store.NewProbeRepository(s.st).RequeueProbeSchedules(ctx, scope, nodeIDs)
}

func TestImportContentIntegration(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	tenantID := uuid.NewString()
	tenants := store.NewTenantRepository(st)
	if err := tenants.EnsureDefault(ctx, store.Tenant{ID: tenantID, Name: "Ingest Test", Slug: "ingest-" + tenantID[:8]}); err != nil {
		t.Fatal(err)
	}
	scope := store.TenantScope{TenantID: tenantID}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	sources := store.NewSourceRepository(st)
	source, err := sources.Create(ctx, scope, store.Source{
		Name: "test-source", Kind: "manual", Visibility: "private", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(testStore{st}, []byte("test-key"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	content := "vless://11111111-1111-1111-1111-111111111111@example.com:443?security=tls&type=ws#v\n" +
		"trojan://pass@example.com:443?security=tls#t\n" +
		"ss://YWVzLTI1Ni1nY206c2VjcmV0@example.com:8388#s\n" +
		"not-a-link"

	first, err := svc.ImportContent(ctx, scope, source.ID, content)
	if err != nil {
		t.Fatal(err)
	}
	if first.Nodes != 3 || first.Errors != 1 {
		t.Fatalf("first import = %+v", first)
	}

	nodes := store.NewNodeRepository(st)
	got, _, err := nodes.Search(ctx, scope, "proto:vless", 50, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("vless nodes = %d", len(got))
	}
	got, _, err = nodes.Search(ctx, scope, "vis:public", 50, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("public nodes = %d, want 0 (private taint)", len(got))
	}
	got, _, err = nodes.Search(ctx, scope, "vis:private", 50, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("private nodes = %d", len(got))
	}
	got, _, err = nodes.Search(ctx, scope, "src:"+source.ID, 50, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("source nodes = %d", len(got))
	}

	second, err := svc.ImportContent(ctx, scope, source.ID, content)
	if err != nil {
		t.Fatal(err)
	}
	if second.Nodes != 3 {
		t.Fatalf("second import = %+v", second)
	}
	got, _, err = nodes.Search(ctx, scope, "vis:private", 50, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("nodes after re-import = %d, want 3", len(got))
	}

	page1, cursor1, err := nodes.Search(ctx, scope, "vis:private", 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page1) != 1 || cursor1 == "" {
		t.Fatalf("page1 = %d, cursor=%q", len(page1), cursor1)
	}
	page2, cursor2, err := nodes.Search(ctx, scope, "vis:private", 1, cursor1)
	if err != nil {
		t.Fatal(err)
	}
	if len(page2) != 1 || cursor2 == "" {
		t.Fatalf("page2 = %d, cursor=%q", len(page2), cursor2)
	}
	if page1[0].ID == page2[0].ID {
		t.Fatal("cursor returned the same node twice")
	}
	page3, cursor3, err := nodes.Search(ctx, scope, "vis:private", 1, cursor2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page3) != 1 || cursor3 != "" {
		t.Fatalf("page3 = %d, cursor=%q", len(page3), cursor3)
	}

	tags := store.NewTagRepository(st)
	vless, _, err := nodes.Search(ctx, scope, "proto:vless", 1, "")
	if err != nil || len(vless) != 1 {
		t.Fatalf("vless lookup: %v, %d", err, len(vless))
	}
	if err := tags.ApplyManualTags(ctx, scope, vless[0].ID, []store.TagKey{{Namespace: "use", Value: "work"}}, nil); err != nil {
		t.Fatal(err)
	}
	useWork, _, err := nodes.Search(ctx, scope, "use:work", 10, "")
	if err != nil || len(useWork) != 1 {
		t.Fatalf("use:work = %d, %v", len(useWork), err)
	}
	if err := tags.ApplyManualTags(ctx, scope, vless[0].ID, []store.TagKey{{Namespace: "flag", Value: "blocked"}}, nil); err != nil {
		t.Fatal(err)
	}
	visible, _, err := nodes.Search(ctx, scope, "vis:private", 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(visible) != 2 {
		t.Fatalf("blocked node still visible: %d", len(visible))
	}
	if err := tags.ApplyManualTags(ctx, scope, vless[0].ID, nil, []store.TagKey{{Namespace: "flag", Value: "blocked"}}); err != nil {
		t.Fatal(err)
	}
	visible, _, err = nodes.Search(ctx, scope, "vis:private", 10, "")
	if err != nil || len(visible) != 3 {
		t.Fatalf("unblocked nodes = %d, %v", len(visible), err)
	}
	if err := tags.ApplyManualTags(ctx, scope, vless[0].ID, []store.TagKey{{Namespace: "proto", Value: "vmess"}}, nil); err == nil {
		t.Fatal("reserved namespace was accepted")
	}
	if err := tags.ApplyManualTags(ctx, scope, vless[0].ID, nil, []store.TagKey{{Namespace: "use", Value: "work"}}); err != nil {
		t.Fatal(err)
	}
	useWork, _, err = nodes.Search(ctx, scope, "use:work", 10, "")
	if err != nil || len(useWork) != 0 {
		t.Fatalf("use:work after removal = %d, %v", len(useWork), err)
	}

	bulkIDs := []string{visible[0].ID, visible[1].ID}
	if err := tags.ApplyManualTagsBulk(ctx, scope, bulkIDs, []store.TagKey{{Namespace: "use", Value: "bulk"}}, nil); err != nil {
		t.Fatal(err)
	}
	bulk, _, err := nodes.Search(ctx, scope, "use:bulk", 10, "")
	if err != nil || len(bulk) != 2 {
		t.Fatalf("use:bulk = %d, %v", len(bulk), err)
	}
	if err := tags.ApplyManualTagsBulk(ctx, scope, bulkIDs, nil, []store.TagKey{{Namespace: "use", Value: "bulk"}}); err != nil {
		t.Fatal(err)
	}
	bulk, _, err = nodes.Search(ctx, scope, "use:bulk", 10, "")
	if err != nil || len(bulk) != 0 {
		t.Fatalf("use:bulk after removal = %d, %v", len(bulk), err)
	}

	errs, err := store.NewIngestErrorRepository(st).List(ctx, scope, source.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) != 2 {
		t.Fatalf("ingest errors = %d, want 2 (one per import)", len(errs))
	}
}

// TestImportContentLongDisplayNameIntegration proves a long source name cannot
// abort ingest on the nodes_display_name_len_check / index row limit. The
// generated display_name is truncated by rune to 200 before the insert.
func TestImportContentLongDisplayNameIntegration(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	tenantID := uuid.NewString()
	tenants := store.NewTenantRepository(st)
	if err := tenants.EnsureDefault(ctx, store.Tenant{ID: tenantID, Name: "Ingest Long Name", Slug: "ingest-long-" + tenantID[:8]}); err != nil {
		t.Fatal(err)
	}
	scope := store.TenantScope{TenantID: tenantID}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	source, err := store.NewSourceRepository(st).Create(ctx, scope, store.Source{
		Name: strings.Repeat("源", 300), Kind: "manual", Visibility: "private", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(testStore{st}, []byte("test-key"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	longSightingName := strings.Repeat("名", 300)
	// No fragment name on the first link so sort_name falls back to
	// display_name; the second link's 300-rune sighting name must be capped at
	// the same 200-rune btree-key limit.
	content := "vless://11111111-1111-1111-1111-111111111111@example.com:443?security=tls&type=ws\n" +
		"vless://22222222-2222-2222-2222-222222222222@example.org:443?security=tls&type=ws#" + longSightingName
	result, err := svc.ImportContent(ctx, scope, source.ID, content)
	if err != nil {
		t.Fatalf("import with long source name: %v", err)
	}
	if result.Nodes != 2 {
		t.Fatalf("imported nodes = %d, want 2", result.Nodes)
	}
	type nameRow struct {
		display, sortName string
	}
	readNames := func(server string) nameRow {
		t.Helper()
		var row nameRow
		if err := st.Pool().QueryRow(ctx,
			`SELECT display_name, sort_name FROM nodes WHERE tenant_id=$1 AND server=$2`,
			scope.TenantID, server).Scan(&row.display, &row.sortName); err != nil {
			t.Fatal(err)
		}
		return row
	}
	fallback := readNames("example.com")
	if n := len([]rune(fallback.display)); n != maxDisplayNameRunes {
		t.Fatalf("display_name runes = %d, want %d", n, maxDisplayNameRunes)
	}
	if fallback.sortName != fallback.display {
		t.Fatalf("sort_name = %q, want display_name fallback %q", fallback.sortName, fallback.display)
	}
	named := readNames("example.org")
	if n := len([]rune(named.display)); n != maxDisplayNameRunes {
		t.Fatalf("named display_name runes = %d, want %d", n, maxDisplayNameRunes)
	}
	wantSortName := string([]rune(longSightingName)[:maxDisplayNameRunes])
	if named.sortName != wantSortName {
		t.Fatalf("sort_name runes = %d, want the first %d runes of the sighting name",
			len([]rune(named.sortName)), maxDisplayNameRunes)
	}
}

// TestImportContentOverlongServerIntegration proves an over-long server is
// recorded as one per-entry ingest error and skipped, while the rest of the
// source imports normally. The 255-rune boundary itself must still pass, so a
// malformed subscription cannot abort the source transaction through the
// nodes_tenant_endpoint_id_idx btree entry.
func TestImportContentOverlongServerIntegration(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	tenantID := uuid.NewString()
	tenants := store.NewTenantRepository(st)
	if err := tenants.EnsureDefault(ctx, store.Tenant{ID: tenantID, Name: "Ingest Server Length", Slug: "ingest-server-" + tenantID[:8]}); err != nil {
		t.Fatal(err)
	}
	scope := store.TenantScope{TenantID: tenantID}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	source, err := store.NewSourceRepository(st).Create(ctx, scope, store.Source{
		Name: "server-length", Kind: "manual", Visibility: "private", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(testStore{st}, []byte("test-key"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	okHost := strings.Repeat("a", maxServerRunes)
	overlongHost := strings.Repeat("b", maxServerRunes+1)
	content := "vless://11111111-1111-1111-1111-111111111111@" + okHost + ":443?security=tls#ok\n" +
		"vless://22222222-2222-2222-2222-222222222222@" + overlongHost + ":443?security=tls#too-long"
	result, err := svc.ImportContent(ctx, scope, source.ID, content)
	if err != nil {
		t.Fatalf("import with over-long server: %v", err)
	}
	if result.Nodes != 1 || result.Errors != 1 {
		t.Fatalf("result = %+v, want 1 node and 1 error", result)
	}
	errs, err := store.NewIngestErrorRepository(st).List(ctx, scope, source.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) != 1 || errs[0].ErrorCode != "invalid_server" ||
		!strings.Contains(errs[0].ErrorMessage, "255") {
		t.Fatalf("ingest errors = %+v, want one invalid_server with the 255 limit", errs)
	}
	var total, overlong int
	if err := st.Pool().QueryRow(ctx,
		`SELECT count(*), count(*) FILTER (WHERE char_length(server) > 255)
		 FROM nodes WHERE tenant_id=$1`, scope.TenantID).Scan(&total, &overlong); err != nil {
		t.Fatal(err)
	}
	if total != 1 || overlong != 0 {
		t.Fatalf("nodes total=%d overlong=%d, want 1 and 0", total, overlong)
	}
}

// TestImportContentRawInvalidBytesIntegration reproduces the whole-source
// rollback: the payload itself (not a percent-encoded link) contains a literal
// NUL byte and invalid UTF-8. source_snapshots.content is a PostgreSQL text
// column, so before the fix the snapshot insert failed with SQLSTATE 22021 and
// rolled back nodes, sightings and ingest_errors alike. The raw bytes must be
// sanitized only at the DB boundary, while the per-entry checks still classify
// the bad name as invalid_name and import the healthy entry.
func TestImportContentRawInvalidBytesIntegration(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	tenantID := uuid.NewString()
	tenants := store.NewTenantRepository(st)
	if err := tenants.EnsureDefault(ctx, store.Tenant{ID: tenantID, Name: "Ingest Raw Invalid Text", Slug: "ingest-raw-" + tenantID[:8]}); err != nil {
		t.Fatal(err)
	}
	scope := store.TenantScope{TenantID: tenantID}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	source, err := store.NewSourceRepository(st).Create(ctx, scope, store.Source{
		Name: "raw-invalid-text", Kind: "manual", Visibility: "private", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(testStore{st}, []byte("test-key"), slog.New(slog.NewTextHandler(io.Discard, nil)))

	content := "vless://11111111-1111-1111-1111-111111111111@good.example.com:443?security=tls#good\n" +
		"vless://22222222-2222-2222-2222-222222222222@nul.example.com:443?security=tls#bad\x00name\n" +
		"vless://33333333-3333-3333-3333-333333333333@utf.example.com:443?security=tls#bad\xffname\n"
	result, err := svc.ImportContent(ctx, scope, source.ID, content)
	if err != nil {
		t.Fatalf("raw invalid bytes aborted the whole source: %v", err)
	}
	if result.Nodes != 1 || result.Errors != 2 {
		t.Fatalf("result = %+v, want 1 node and 2 errors", result)
	}

	errs, err := store.NewIngestErrorRepository(st).List(ctx, scope, source.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]int{}
	for _, e := range errs {
		codes[e.ErrorCode]++
		if !utf8.ValidString(e.RawEntry) || strings.ContainsRune(e.RawEntry, '\x00') {
			t.Fatalf("ingest error raw entry is not DB-safe: %q", e.RawEntry)
		}
		if strings.Contains(e.RawEntry, "11111111-1111-1111-1111-111111111111") {
			t.Fatalf("ingest error raw entry leaked node credential: %q", e.RawEntry)
		}
	}
	if codes["invalid_name"] != 2 {
		t.Fatalf("ingest error codes = %+v, want 2 invalid_name", codes)
	}

	var snapshotContent, contentRef string
	var snapshots int
	if err := st.Pool().QueryRow(ctx,
		`SELECT count(*) FROM source_snapshots WHERE tenant_id=$1 AND source_id=$2`,
		scope.TenantID, source.ID).Scan(&snapshots); err != nil {
		t.Fatal(err)
	}
	if snapshots != 1 {
		t.Fatalf("source_snapshots = %d, want 1", snapshots)
	}
	if err := st.Pool().QueryRow(ctx,
		`SELECT COALESCE(content,''), COALESCE(content_ref,'')
		 FROM source_snapshots WHERE tenant_id=$1 AND source_id=$2`,
		scope.TenantID, source.ID).Scan(&snapshotContent, &contentRef); err != nil {
		t.Fatal(err)
	}
	if snapshotContent != "" {
		t.Fatalf("snapshot plaintext content must be empty, got %d bytes", len(snapshotContent))
	}
	if !strings.HasPrefix(contentRef, "sealed:v1:") {
		t.Fatalf("snapshot content_ref = %q, want sealed envelope", contentRef)
	}
	if strings.Contains(contentRef, "good.example.com") || strings.Contains(contentRef, "11111111-1111") {
		t.Fatal("sealed snapshot ref leaked raw subscription content")
	}

	var nodes int
	if err := st.Pool().QueryRow(ctx,
		`SELECT count(*) FROM nodes WHERE tenant_id=$1`, scope.TenantID).Scan(&nodes); err != nil {
		t.Fatal(err)
	}
	if nodes != 1 {
		t.Fatalf("nodes = %d, want the single healthy entry", nodes)
	}
}

// TestImportContentRawInvalidBytesKeepsLaterEntriesIntegration proves the
// malformed entry only skips itself: a healthy entry after the bad one still
// imports, and the source is not marked failed.
func TestImportContentRawInvalidBytesKeepsLaterEntriesIntegration(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	tenantID := uuid.NewString()
	tenants := store.NewTenantRepository(st)
	if err := tenants.EnsureDefault(ctx, store.Tenant{ID: tenantID, Name: "Ingest Raw Order", Slug: "ingest-order-" + tenantID[:8]}); err != nil {
		t.Fatal(err)
	}
	scope := store.TenantScope{TenantID: tenantID}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	source, err := store.NewSourceRepository(st).Create(ctx, scope, store.Source{
		Name: "raw-order", Kind: "manual", Visibility: "private", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(testStore{st}, []byte("test-key"), slog.New(slog.NewTextHandler(io.Discard, nil)))

	content := "vless://44444444-4444-4444-4444-444444444444@first.example.com:443?security=tls#first\n" +
		"vless://55555555-5555-5555-5555-555555555555@bad.example.com:443?security=tls#bad\x00name\n" +
		"vless://66666666-6666-6666-6666-666666666666@last.example.com:443?security=tls#last\n"
	result, err := svc.ImportContent(ctx, scope, source.ID, content)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if result.Nodes != 2 || result.Errors != 1 {
		t.Fatalf("result = %+v, want 2 nodes and 1 error", result)
	}
	var servers []string
	rows, err := st.Pool().Query(ctx,
		`SELECT server FROM nodes WHERE tenant_id=$1 ORDER BY server`, scope.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var server string
		if err := rows.Scan(&server); err != nil {
			t.Fatal(err)
		}
		servers = append(servers, server)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(servers) != 2 || servers[0] != "first.example.com" || servers[1] != "last.example.com" {
		t.Fatalf("servers = %v, want first and last", servers)
	}
}

// TestImportContentInvalidTextIntegration proves NUL bytes and invalid UTF-8
// in values that reach PostgreSQL text/jsonb columns are recorded as per-entry
// ingest errors. Before the guard, one malformed entry rolled back the whole
// source transaction (SQLSTATE 22021/22P05) and left zero ingest_errors.
func TestImportContentInvalidTextIntegration(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	tenantID := uuid.NewString()
	tenants := store.NewTenantRepository(st)
	if err := tenants.EnsureDefault(ctx, store.Tenant{ID: tenantID, Name: "Ingest Invalid Text", Slug: "ingest-bad-" + tenantID[:8]}); err != nil {
		t.Fatal(err)
	}
	scope := store.TenantScope{TenantID: tenantID}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	source, err := store.NewSourceRepository(st).Create(ctx, scope, store.Source{
		Name: "invalid-text", Kind: "manual", Visibility: "private", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(testStore{st}, []byte("test-key"), slog.New(slog.NewTextHandler(io.Discard, nil)))

	// The NUL and invalid UTF-8 bytes arrive via percent-decoded fragment and
	// query values, which is how links carry them.
	content := "vless://11111111-1111-1111-1111-111111111111@good.example.com:443?security=tls#good\n" +
		"vless://22222222-2222-2222-2222-222222222222@name.example.com:443?security=tls#bad%00name\n" +
		"vless://33333333-3333-3333-3333-333333333333@utf.example.com:443?security=tls#bad%FFname\n" +
		"vless://44444444-4444-4444-4444-444444444444@sni.example.com:443?security=tls&sni=bad%00sni#sni\n"
	result, err := svc.ImportContent(ctx, scope, source.ID, content)
	if err != nil {
		t.Fatalf("import with invalid text fields: %v", err)
	}
	if result.Nodes != 1 || result.Errors != 3 {
		t.Fatalf("result = %+v, want 1 node and 3 errors", result)
	}
	errs, err := store.NewIngestErrorRepository(st).List(ctx, scope, source.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]int{}
	for _, e := range errs {
		codes[e.ErrorCode]++
	}
	if codes["invalid_name"] != 2 || codes["invalid_security"] != 1 {
		t.Fatalf("ingest error codes = %+v, want 2 invalid_name and 1 invalid_security", codes)
	}

	// Clash YAML can carry NUL in the server and the display name. Both are
	// text columns; the raw payload is also marshaled into jsonb.
	clash := `proxies:
  - name: good-clash
    type: vless
    server: good.example.net
    port: 443
    uuid: 55555555-5555-5555-5555-555555555555
  - name: "bad\0name"
    type: vless
    server: name.example.net
    port: 443
    uuid: 66666666-6666-6666-6666-666666666666
  - name: bad-server
    type: vless
    server: "bad\0server"
    port: 443
    uuid: 77777777-7777-7777-7777-777777777777
`
	clashResult, err := svc.ImportContent(ctx, scope, source.ID, clash)
	if err != nil {
		t.Fatalf("import clash with NUL fields: %v", err)
	}
	if clashResult.Nodes != 1 || clashResult.Errors != 2 {
		t.Fatalf("clash result = %+v, want 1 node and 2 errors", clashResult)
	}
	errs, err = store.NewIngestErrorRepository(st).List(ctx, scope, source.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	codes = map[string]int{}
	for _, e := range errs {
		codes[e.ErrorCode]++
	}
	if codes["invalid_name"] != 3 || codes["invalid_security"] != 1 || codes["invalid_server"] != 1 {
		t.Fatalf("ingest error codes after clash = %+v", codes)
	}

	var total int
	if err := st.Pool().QueryRow(ctx,
		`SELECT count(*) FROM nodes WHERE tenant_id=$1`, scope.TenantID).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != 2 {
		t.Fatalf("nodes total = %d, want 2", total)
	}
}

// TestImportContentNonFiniteFloatRawEntryIntegration reproduces the whole-source
// rollback caused by a Clash proxy carrying a non-finite float (.nan/.inf).
// yaml.v3 decodes that into float64 NaN/Inf, json.Marshal rejects it, and the
// old rawJSON fell back to fmt.Sprintf("%v", map) — a non-JSON string that made
// the sightings raw_entry jsonb insert fail with SQLSTATE 22P02 and rolled back
// the healthy entries too. The bad entry must become invalid_raw_entry while the
// normal entry still imports.
func TestImportContentNonFiniteFloatRawEntryIntegration(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	for _, marker := range []string{".nan", ".inf", "-.inf"} {
		marker := marker
		t.Run(strings.TrimPrefix(marker, "."), func(t *testing.T) {
			tenantID := uuid.NewString()
			tenants := store.NewTenantRepository(st)
			if err := tenants.EnsureDefault(ctx, store.Tenant{ID: tenantID, Name: "Ingest Non-Finite Raw", Slug: "ingest-nan-" + tenantID[:8]}); err != nil {
				t.Fatal(err)
			}
			scope := store.TenantScope{TenantID: tenantID}
			t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

			source, err := store.NewSourceRepository(st).Create(ctx, scope, store.Source{
				Name: "non-finite-raw", Kind: "manual", Visibility: "private", TrustClass: "T1", Enabled: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			svc := NewService(testStore{st}, []byte("test-key"), slog.New(slog.NewTextHandler(io.Discard, nil)))

			content := `proxies:
  - name: normal
    type: vless
    server: normal.example.com
    port: 443
    uuid: 11111111-1111-1111-1111-111111111111
  - name: non-finite
    type: vless
    server: nan.example.com
    port: 443
    uuid: 22222222-2222-2222-2222-222222222222
    weird: ` + marker + `
`
			result, err := svc.ImportContent(ctx, scope, source.ID, content)
			if err != nil {
				t.Fatalf("non-finite raw entry (%s) aborted the whole source: %v", marker, err)
			}
			if result.Nodes != 1 || result.Errors != 1 {
				t.Fatalf("result = %+v, want 1 node and 1 error", result)
			}

			errs, err := store.NewIngestErrorRepository(st).List(ctx, scope, source.ID, 10)
			if err != nil {
				t.Fatal(err)
			}
			codes := map[string]int{}
			for _, e := range errs {
				codes[e.ErrorCode]++
			}
			if codes["invalid_raw_entry"] != 1 {
				t.Fatalf("ingest error codes = %+v, want 1 invalid_raw_entry", codes)
			}

			var nodes int
			if err := st.Pool().QueryRow(ctx,
				`SELECT count(*) FROM nodes WHERE tenant_id=$1`, scope.TenantID).Scan(&nodes); err != nil {
				t.Fatal(err)
			}
			if nodes != 1 {
				t.Fatalf("nodes = %d, want the single healthy entry", nodes)
			}
			var sightings int
			if err := st.Pool().QueryRow(ctx,
				`SELECT count(*) FROM sightings WHERE tenant_id=$1`, scope.TenantID).Scan(&sightings); err != nil {
				t.Fatal(err)
			}
			if sightings != 1 {
				t.Fatalf("sightings = %d, want 1 for the healthy entry", sightings)
			}
		})
	}
}
