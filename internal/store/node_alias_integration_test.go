package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func insertAliasTestSource(t *testing.T, s *Store, tenantID, name, kind, category string) string {
	t.Helper()
	return insertAliasTestSourceWithID(t, s, tenantID, uuid.NewString(), name, kind, category)
}

func insertAliasTestSourceWithID(t *testing.T, s *Store, tenantID, id, name, kind, category string) string {
	t.Helper()
	_, err := s.pool.Exec(context.Background(),
		`INSERT INTO sources (id, tenant_id, name, kind, visibility, trust_class, category)
		 VALUES ($1,$2,$3,$4,'private','T1',$5)`,
		id, tenantID, name, kind, category)
	if err != nil {
		t.Fatalf("insert source %s: %v", name, err)
	}
	return id
}

func insertAliasTestSighting(t *testing.T, s *Store, tenantID, sourceID, nodeID, nameInSource string, active bool, lastSeen time.Time) {
	t.Helper()
	_, err := s.pool.Exec(context.Background(),
		`INSERT INTO sightings (tenant_id, source_id, node_id, name_in_source, trust_class, visibility, active, last_seen_at)
		 VALUES ($1,$2,$3,$4,'T1','private',$5,$6)`,
		tenantID, sourceID, nodeID, nameInSource, active, lastSeen)
	if err != nil {
		t.Fatalf("insert sighting %s: %v", nameInSource, err)
	}
}

// TestNodeAliasNoteMigration asserts the 000026 columns and database backstop
// constraints. The API validates the same rules first; these checks prove an
// out-of-band writer cannot bypass them.
func TestNodeAliasNoteMigration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	rows, err := s.pool.Query(ctx,
		`SELECT column_name, data_type, is_nullable
		 FROM information_schema.columns
		 WHERE table_schema='public' AND table_name='nodes' AND column_name IN ('alias','note')
		 ORDER BY column_name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var name, dataType, nullable string
		if err := rows.Scan(&name, &dataType, &nullable); err != nil {
			t.Fatal(err)
		}
		seen[name] = true
		if dataType != "text" || nullable != "YES" {
			t.Fatalf("%s = %s nullable=%s, want text YES", name, dataType, nullable)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !seen["alias"] || !seen["note"] {
		t.Fatalf("alias/note columns missing: %v", seen)
	}

	var constraints int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_constraint
		 WHERE conrelid='nodes'::regclass AND conname IN ('nodes_alias_check','nodes_note_check')`).
		Scan(&constraints); err != nil {
		t.Fatal(err)
	}
	if constraints != 2 {
		t.Fatalf("alias/note constraints = %d, want 2", constraints)
	}

	scope, cleanup := newPoolTestTenant(t, s, "Node alias migration")
	defer cleanup()
	nodeID := insertPoolTestNode(t, s, scope.TenantID, "alias-migration.example.com", "Alias migration",
		"private", "T2", "good", true, false, nil)

	// 128 characters is the inclusive limit, measured in characters, not bytes.
	longest := strings.Repeat("中", 128)
	if _, err := s.pool.Exec(ctx,
		`UPDATE nodes SET alias=$3 WHERE tenant_id=$1 AND id=$2`, scope.TenantID, nodeID, longest); err != nil {
		t.Fatalf("128-character alias rejected: %v", err)
	}
	var storedLen int
	if err := s.pool.QueryRow(ctx,
		`SELECT char_length(alias) FROM nodes WHERE tenant_id=$1 AND id=$2`, scope.TenantID, nodeID).
		Scan(&storedLen); err != nil {
		t.Fatal(err)
	}
	if storedLen != 128 {
		t.Fatalf("stored alias length = %d, want 128", storedLen)
	}

	if _, err := s.pool.Exec(ctx,
		`UPDATE nodes SET alias=$3 WHERE tenant_id=$1 AND id=$2`, scope.TenantID, nodeID, strings.Repeat("x", 129)); err == nil {
		t.Fatal("129-character alias accepted")
	}
	for _, bad := range []string{"line\nbreak", "tab\tname", "del" + string(rune(127)), "c1" + string(rune(0x85))} {
		if _, err := s.pool.Exec(ctx,
			`UPDATE nodes SET note=$3 WHERE tenant_id=$1 AND id=$2`, scope.TenantID, nodeID, bad); err == nil {
			t.Fatalf("control-character note %q accepted", bad)
		}
	}

	// The database permits NULL, and the migration leaves existing rows NULL.
	if _, err := s.pool.Exec(ctx,
		`UPDATE nodes SET alias=NULL, note=NULL WHERE tenant_id=$1 AND id=$2`, scope.TenantID, nodeID); err != nil {
		t.Fatalf("clear alias/note: %v", err)
	}
}

func TestNodeUpdateAliasNoteIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Node alias update")
	defer cleanup()
	nodeID := insertPoolTestNode(t, s, scope.TenantID, "alias-update.example.com", "Alias update",
		"private", "T2", "good", true, false, nil)
	repo := NewNodeRepository(s)

	type canonicalRow struct {
		identityHash, protocol, server, transport, security, mux, extra string
		displayName, visibility, trustClass                             string
		port                                                            int
	}
	readCanonical := func() canonicalRow {
		var row canonicalRow
		if err := s.pool.QueryRow(ctx,
			`SELECT identity_hash, protocol, server, port, transport::text, security::text, mux::text, extra::text,
			        display_name, visibility, trust_class
			 FROM nodes WHERE tenant_id=$1 AND id=$2`, scope.TenantID, nodeID).
			Scan(&row.identityHash, &row.protocol, &row.server, &row.port, &row.transport, &row.security,
				&row.mux, &row.extra, &row.displayName, &row.visibility, &row.trustClass); err != nil {
			t.Fatalf("read canonical row: %v", err)
		}
		return row
	}
	before := readCanonical()

	alias := "香港 HK-01"
	note := "主力出口，勿删"
	node, err := repo.Update(ctx, scope, nodeID, UpdateNodeInput{Alias: &alias, Note: &note})
	if err != nil {
		t.Fatal(err)
	}
	if node.Alias == nil || *node.Alias != alias || node.Note == nil || *node.Note != note {
		t.Fatalf("updated alias/note = %v/%v", node.Alias, node.Note)
	}

	// One field at a time leaves the other untouched.
	newNote := "备用出口"
	node, err = repo.Update(ctx, scope, nodeID, UpdateNodeInput{Note: &newNote})
	if err != nil {
		t.Fatal(err)
	}
	if node.Alias == nil || *node.Alias != alias || node.Note == nil || *node.Note != newNote {
		t.Fatalf("note-only update = %v/%v", node.Alias, node.Note)
	}
	newAlias := "香港 HK-02"
	node, err = repo.Update(ctx, scope, nodeID, UpdateNodeInput{Alias: &newAlias})
	if err != nil {
		t.Fatal(err)
	}
	if node.Alias == nil || *node.Alias != newAlias || node.Note == nil || *node.Note != newNote {
		t.Fatalf("alias-only update = %v/%v", node.Alias, node.Note)
	}

	// Combined enabled + alias is one statement.
	disabled := false
	node, err = repo.Update(ctx, scope, nodeID, UpdateNodeInput{Enabled: &disabled, Alias: &alias})
	if err != nil {
		t.Fatal(err)
	}
	if node.Enabled || node.Alias == nil || *node.Alias != alias {
		t.Fatalf("combined update = enabled %t alias %v", node.Enabled, node.Alias)
	}

	// Empty string clears to NULL; the other field is preserved.
	empty := ""
	node, err = repo.Update(ctx, scope, nodeID, UpdateNodeInput{Alias: &empty})
	if err != nil {
		t.Fatal(err)
	}
	if node.Alias != nil || node.Note == nil || *node.Note != newNote {
		t.Fatalf("clear alias = %v/%v", node.Alias, node.Note)
	}
	node, err = repo.Update(ctx, scope, nodeID, UpdateNodeInput{Note: &empty})
	if err != nil {
		t.Fatal(err)
	}
	if node.Alias != nil || node.Note != nil {
		t.Fatalf("clear note = %v/%v", node.Alias, node.Note)
	}

	loaded, err := repo.GetByID(ctx, scope, nodeID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Alias != nil || loaded.Note != nil {
		t.Fatalf("stored alias/note = %v/%v, want NULL", loaded.Alias, loaded.Note)
	}
	if after := readCanonical(); after != before {
		t.Fatalf("canonical fields changed:\nbefore=%+v\nafter=%+v", before, after)
	}

	// flag:blocked nodes are still editable; the public read path hides them.
	blockedID := insertPoolTestNode(t, s, scope.TenantID, "alias-blocked.example.com", "Blocked",
		"private", "T2", "good", true, false, []string{"flag:blocked"})
	blockedAlias := "blocked alias"
	blocked, err := repo.Update(ctx, scope, blockedID, UpdateNodeInput{Alias: &blockedAlias})
	if err != nil {
		t.Fatal(err)
	}
	if blocked.Alias == nil || *blocked.Alias != blockedAlias {
		t.Fatalf("blocked alias = %v", blocked.Alias)
	}
	if _, err := repo.GetByID(ctx, scope, blockedID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("blocked GetByID error = %v, want ErrNotFound", err)
	}

	// Cross-tenant updates are indistinguishable from a missing id.
	otherScope, otherCleanup := newPoolTestTenant(t, s, "Node alias other")
	defer otherCleanup()
	if _, err := repo.Update(ctx, otherScope, nodeID, UpdateNodeInput{Alias: &alias}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant error = %v, want ErrNotFound", err)
	}
	var crossAlias *string
	if err := s.pool.QueryRow(ctx,
		`SELECT alias FROM nodes WHERE tenant_id=$1 AND id=$2`, scope.TenantID, nodeID).Scan(&crossAlias); err != nil {
		t.Fatal(err)
	}
	if crossAlias != nil {
		t.Fatalf("cross-tenant update wrote alias %q", *crossAlias)
	}
}

func TestNodeSourceNameIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Node source name")
	defer cleanup()

	now := time.Now().UTC().Truncate(time.Second)
	paidID := insertAliasTestSource(t, s, scope.TenantID, "Paid", "subscription_url", SourceCategoryPaidSubscription)
	wildID := insertAliasTestSource(t, s, scope.TenantID, "Wild", "manual", SourceCategoryWild)
	freeID := insertAliasTestSource(t, s, scope.TenantID, "Free", "api", SourceCategoryPublicFree)

	multiID := insertPoolTestNode(t, s, scope.TenantID, "source-name.example.com", "Source name",
		"private", "T1", "good", true, false, nil)
	insertAliasTestSighting(t, s, scope.TenantID, wildID, multiID, "打野原始名", true, now.Add(-time.Hour))
	insertAliasTestSighting(t, s, scope.TenantID, paidID, multiID, "付费原始名", true, now.Add(-2*time.Hour))
	insertAliasTestSighting(t, s, scope.TenantID, freeID, multiID, "免费原始名", false, now)

	repo := NewNodeRepository(s)
	node, err := repo.GetByID(ctx, scope, multiID)
	if err != nil {
		t.Fatal(err)
	}
	if node.PrimarySource == nil || node.PrimarySource.ID != paidID {
		t.Fatalf("primary source = %+v, want paid", node.PrimarySource)
	}
	if node.SourceName != "付费原始名" {
		t.Fatalf("sourceName = %q, want paid sighting name", node.SourceName)
	}
	if len(node.Sources) != 3 {
		t.Fatalf("sources = %+v", node.Sources)
	}
	for _, source := range node.Sources {
		if source.NameInSource == "" {
			t.Fatalf("source %s missing nameInSource: %+v", source.ID, source)
		}
	}

	page, _, err := repo.Search(ctx, scope, "", 50, "")
	if err != nil {
		t.Fatal(err)
	}
	var listed *Node
	for i := range page {
		if page[i].ID == multiID {
			listed = &page[i]
			break
		}
	}
	if listed == nil || listed.SourceName != "付费原始名" {
		t.Fatalf("list sourceName = %+v", listed)
	}

	// Active wild beats inactive paid; the source name follows the same rule.
	inactivePaidID := insertPoolTestNode(t, s, scope.TenantID, "source-name-inactive.example.com", "Inactive paid",
		"private", "T1", "good", true, false, nil)
	insertAliasTestSighting(t, s, scope.TenantID, paidID, inactivePaidID, "停止的付费名", false, now)
	insertAliasTestSighting(t, s, scope.TenantID, wildID, inactivePaidID, "活跃打野名", true, now.Add(-time.Hour))
	node, err = repo.GetByID(ctx, scope, inactivePaidID)
	if err != nil {
		t.Fatal(err)
	}
	if node.PrimarySource == nil || node.PrimarySource.ID != wildID || node.SourceName != "活跃打野名" {
		t.Fatalf("active primary sourceName = %+v / %q", node.PrimarySource, node.SourceName)
	}

	// No sightings means no fallback name.
	emptyID := insertPoolTestNode(t, s, scope.TenantID, "source-name-empty.example.com", "Empty",
		"private", "T1", "good", true, false, nil)
	empty, err := repo.GetByID(ctx, scope, emptyID)
	if err != nil {
		t.Fatal(err)
	}
	if empty.PrimarySource != nil || empty.SourceName != "" {
		t.Fatalf("empty sourceName = %q primary=%+v", empty.SourceName, empty.PrimarySource)
	}
}
