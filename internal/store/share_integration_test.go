package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func testTokenHash() string {
	return strings.ReplaceAll(uuid.NewString(), "-", "") + strings.ReplaceAll(uuid.NewString(), "-", "")
}

func insertShareNode(t *testing.T, s *Store, tenantID, protocol, server, display, visibility string, tags []string) string {
	t.Helper()
	return insertShareNodeWithCategory(t, s, tenantID, protocol, server, display, visibility, SourceCategoryPublicFree, tags)
}

func insertShareNodeWithCategory(t *testing.T, s *Store, tenantID, protocol, server, display, visibility, category string, tags []string) string {
	t.Helper()
	id := uuid.NewString()
	if tags == nil {
		tags = []string{}
	}
	_, err := s.pool.Exec(context.Background(),
		`INSERT INTO nodes
		 (id, tenant_id, identity_hash, protocol, server, port, display_name,
		  visibility, trust_class, tier, source_category, tag_keys)
		 VALUES ($1,$2,$3,$4,$5,443,$6,$7,'T1','good',$8,$9)`,
		id, tenantID, id, protocol, server, display, visibility, category, tags)
	if err != nil {
		t.Fatalf("insert node %s: %v", server, err)
	}
	return id
}

func TestShareNodesIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	tenants := NewTenantRepository(s)
	tenantA := uuid.NewString()
	tenantB := uuid.NewString()
	scopeA := TenantScope{TenantID: tenantA}
	scopeB := TenantScope{TenantID: tenantB}
	for _, id := range []string{tenantA, tenantB} {
		if err := tenants.EnsureDefault(ctx, Tenant{ID: id, Name: "Share Test", Slug: "share-" + id[:8]}); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_ = tenants.Delete(context.Background(), scopeA)
		_ = tenants.Delete(context.Background(), scopeB)
	})

	insertShareNode(t, s, tenantA, "vless", "alpha.example.com", "Alpha", "public", nil)
	insertShareNode(t, s, tenantA, "vless", "beta.example.com", "Beta", "public", nil)
	insertShareNode(t, s, tenantA, "vless", "private.example.com", "Private", "private", nil)
	insertShareNode(t, s, tenantA, "vless", "blocked.example.com", "Blocked", "public", []string{"flag:blocked"})
	insertShareNode(t, s, tenantB, "vless", "other.example.com", "Other", "public", nil)

	repo := NewShareRepository(s)
	nodes, err := repo.ShareNodes(ctx, scopeA, "proto:vless", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 {
		t.Fatalf("public nodes = %d, want 2 (private and blocked excluded)", len(nodes))
	}
	if nodes[0].DisplayName != "Alpha" || nodes[1].DisplayName != "Beta" {
		t.Fatalf("order = %q,%q; want display-name order", nodes[0].DisplayName, nodes[1].DisplayName)
	}
	for _, n := range nodes {
		if n.Visibility != "public" {
			t.Fatalf("private node leaked: %+v", n)
		}
		if n.Server == "blocked.example.com" {
			t.Fatal("blocked node leaked")
		}
	}

	// An expression that explicitly asks for private nodes must never widen the
	// ceiling; it can only match the empty set.
	nodes, err = repo.ShareNodes(ctx, scopeA, "vis:private", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 0 {
		t.Fatalf("vis:private returned %d nodes; private exclusion failed", len(nodes))
	}

	nodes, err = repo.ShareNodes(ctx, scopeB, "proto:vless", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 || nodes[0].Server != "other.example.com" {
		t.Fatalf("tenant B nodes = %+v", nodes)
	}

	nodes, err = repo.ShareNodes(ctx, scopeA, "proto:vless", 1, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 || nodes[0].DisplayName != "Alpha" {
		t.Fatalf("maxNodes cap returned %+v", nodes)
	}
}

func TestShareTokenLifecycleIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	tenants := NewTenantRepository(s)
	tenantA := uuid.NewString()
	tenantB := uuid.NewString()
	scopeA := TenantScope{TenantID: tenantA}
	scopeB := TenantScope{TenantID: tenantB}
	for _, id := range []string{tenantA, tenantB} {
		if err := tenants.EnsureDefault(ctx, Tenant{ID: id, Name: "Share Lifecycle", Slug: "share-lc-" + id[:8]}); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_ = tenants.Delete(context.Background(), scopeA)
		_ = tenants.Delete(context.Background(), scopeB)
	})

	repo := NewShareRepository(s)
	hash := testTokenHash()
	share, err := repo.Create(ctx, scopeA, CreateShareInput{
		Name:        "Public links",
		Expression:  "proto:vless",
		Format:      ShareFormatLinks,
		TokenHash:   hash,
		TokenPrefix: "abcdefgh",
		MaxNodes:    10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if share.ID == "" || share.TokenHash != hash || share.AccessCount != 0 {
		t.Fatalf("created share = %+v", share)
	}

	resolved, err := repo.ResolveToken(ctx, hash)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.ID != share.ID || resolved.TenantID != tenantA {
		t.Fatalf("resolved = %+v", resolved)
	}

	// A tenant-scoped read from another tenant never finds the share.
	if _, err := repo.Get(ctx, scopeB, share.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant get = %v, want ErrNotFound", err)
	}
	// Same for list and mutations.
	listB, err := repo.List(ctx, scopeB)
	if err != nil {
		t.Fatal(err)
	}
	if len(listB) != 0 {
		t.Fatalf("tenant B list leaked %d shares", len(listB))
	}
	if err := repo.Revoke(ctx, scopeB, share.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant revoke = %v, want ErrNotFound", err)
	}

	// Access recording updates counters and writes a log row without an IP.
	if err := repo.RecordAccess(ctx, scopeA, share.ID, ShareAccess{Status: 200, NodeCount: 3, Bytes: 1234}); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get(ctx, scopeA, share.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.AccessCount != 1 || got.LastAccessedAt == nil {
		t.Fatalf("after access = %+v", got)
	}
	var logCount int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM share_access_logs WHERE tenant_id=$1 AND share_id=$2`,
		tenantA, share.ID).Scan(&logCount); err != nil {
		t.Fatal(err)
	}
	if logCount != 1 {
		t.Fatalf("access log rows = %d", logCount)
	}
	accesses, err := repo.ListAccesses(ctx, scopeA, share.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(accesses) != 1 || accesses[0].Status != 200 || accesses[0].NodeCount != 3 || accesses[0].Bytes != 1234 {
		t.Fatalf("listed accesses = %+v", accesses)
	}

	// Revocation hides the token but keeps history until deletion.
	if err := repo.Revoke(ctx, scopeA, share.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ResolveToken(ctx, hash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked token resolved: %v", err)
	}
	if err := repo.Delete(ctx, scopeA, share.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, scopeA, share.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete = %v, want ErrNotFound", err)
	}
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM share_access_logs WHERE tenant_id=$1 AND share_id=$2`,
		tenantA, share.ID).Scan(&logCount); err != nil {
		t.Fatal(err)
	}
	if logCount != 0 {
		t.Fatalf("access log rows after delete = %d", logCount)
	}
}

func TestShareExpiryAndSavedQuerySnapshotIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	tenants := NewTenantRepository(s)
	tenantID := uuid.NewString()
	scope := TenantScope{TenantID: tenantID}
	if err := tenants.EnsureDefault(ctx, Tenant{ID: tenantID, Name: "Share Expiry", Slug: "share-exp-" + tenantID[:8]}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	repo := NewShareRepository(s)

	expired := time.Now().UTC().Add(-time.Hour)
	past := testTokenHash()
	if _, err := repo.Create(ctx, scope, CreateShareInput{
		Name: "Expired", Expression: "proto:vless", Format: ShareFormatClash,
		TokenHash: past, MaxNodes: 10, ExpiresAt: &expired,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ResolveToken(ctx, past); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired token resolved: %v", err)
	}

	saved, err := NewSavedQueryRepository(s).Create(ctx, scope, "Saved", "proto:vless")
	if err != nil {
		t.Fatal(err)
	}
	share, err := repo.Create(ctx, scope, CreateShareInput{
		Name: "Snapshot", Expression: saved.Expression, SavedQueryID: saved.ID,
		Format: ShareFormatBase64, TokenHash: testTokenHash(), MaxNodes: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if share.SavedQueryID != saved.ID {
		t.Fatalf("saved query id = %q, want %q", share.SavedQueryID, saved.ID)
	}
	// Deleting the saved query nulls the reference but keeps the expression
	// snapshot usable.
	if err := NewSavedQueryRepository(s).Delete(ctx, scope, saved.ID); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get(ctx, scope, share.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.SavedQueryID != "" {
		t.Fatalf("saved query id after delete = %q", got.SavedQueryID)
	}
	if got.Expression != "proto:vless" {
		t.Fatalf("expression snapshot lost: %q", got.Expression)
	}
}

func TestShareNodesCategoryFailClosedIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Share category")
	defer cleanup()

	insertShareNodeWithCategory(t, s, scope.TenantID, "vless", "free.example.com", "Free", "public", SourceCategoryPublicFree, nil)
	insertShareNodeWithCategory(t, s, scope.TenantID, "vless", "wild.example.com", "Wild", "public", SourceCategoryWild, nil)
	insertShareNodeWithCategory(t, s, scope.TenantID, "vless", "paid.example.com", "Paid", "public", SourceCategoryPaidSubscription, nil)
	insertShareNodeWithCategory(t, s, scope.TenantID, "vless", "unclassified.example.com", "Unclassified", "public", SourceCategoryUnclassified, nil)
	insertShareNodeWithCategory(t, s, scope.TenantID, "vless", "private.example.com", "Private", "private", SourceCategoryPublicFree, nil)
	insertShareNodeWithCategory(t, s, scope.TenantID, "vless", "blocked-paid.example.com", "BlockedPaid", "public", SourceCategoryPaidSubscription, []string{"flag:blocked"})

	repo := NewShareRepository(s)
	servers := func(nodes []ProbeNode) map[string]bool {
		out := make(map[string]bool, len(nodes))
		for _, node := range nodes {
			out[node.Server] = true
		}
		return out
	}

	// Default is fail closed: paid and unclassified never leave the platform.
	nodes, err := repo.ShareNodes(ctx, scope, "proto:vless", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	got := servers(nodes)
	if len(got) != 2 || !got["free.example.com"] || !got["wild.example.com"] {
		t.Fatalf("default share nodes = %v, want free and wild only", got)
	}
	if got["paid.example.com"] || got["unclassified.example.com"] {
		t.Fatalf("fail-closed share leaked paid/unclassified nodes: %v", got)
	}
	if got["private.example.com"] || got["blocked-paid.example.com"] {
		t.Fatalf("visibility/blocked invariants broke: %v", got)
	}

	// The explicit override includes paid and unclassified but still respects
	// visibility and the blocked flag.
	nodes, err = repo.ShareNodes(ctx, scope, "proto:vless", 10, true)
	if err != nil {
		t.Fatal(err)
	}
	got = servers(nodes)
	if len(got) != 4 || !got["free.example.com"] || !got["wild.example.com"] ||
		!got["paid.example.com"] || !got["unclassified.example.com"] {
		t.Fatalf("allow-paid share nodes = %v", got)
	}
	if got["private.example.com"] || got["blocked-paid.example.com"] {
		t.Fatalf("allow-paid widened visibility/blocked ceiling: %v", got)
	}

	// The override must not let an expression select private nodes.
	nodes, err = repo.ShareNodes(ctx, scope, "vis:private", 10, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 0 {
		t.Fatalf("vis:private with allow-paid returned %d nodes", len(nodes))
	}
}

func TestShareAllowPaidPersistenceIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Share allow paid")
	defer cleanup()
	repo := NewShareRepository(s)

	share, err := repo.Create(ctx, scope, CreateShareInput{
		Name: "default", Expression: "proto:vless", Format: ShareFormatLinks,
		TokenHash: testTokenHash(), MaxNodes: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if share.AllowPaid {
		t.Fatal("allow_paid defaulted to true")
	}

	enabled := true
	updated, err := repo.Update(ctx, scope, share.ID, UpdateShareInput{AllowPaid: &enabled})
	if err != nil {
		t.Fatal(err)
	}
	if !updated.AllowPaid {
		t.Fatal("allow_paid update was not persisted")
	}
	loaded, err := repo.Get(ctx, scope, share.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.AllowPaid {
		t.Fatal("stored share lost allow_paid")
	}

	otherScope, otherCleanup := newPoolTestTenant(t, s, "Share allow paid other")
	defer otherCleanup()
	disabled := false
	if _, err := repo.Update(ctx, otherScope, share.ID, UpdateShareInput{AllowPaid: &disabled}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant update = %v, want ErrNotFound", err)
	}
}
