package store

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func insertSecretTestNode(t *testing.T, s *Store, tenantID string) string {
	t.Helper()
	id := uuid.NewString()
	_, err := s.pool.Exec(context.Background(),
		`INSERT INTO nodes (id, tenant_id, identity_hash, protocol, server, port, visibility, trust_class)
		 VALUES ($1,$2,$3,'http','example.test',8080,'private','T4')`,
		id, tenantID, "identity-"+id)
	if err != nil {
		t.Fatalf("insert node: %v", err)
	}
	return id
}

func newSecretTestTenant(t *testing.T, s *Store) (TenantScope, func()) {
	t.Helper()
	tenantID := uuid.NewString()
	tenants := NewTenantRepository(s)
	if err := tenants.EnsureDefault(context.Background(), Tenant{
		ID: tenantID, Name: "Secret Test", Slug: "secret-" + tenantID[:8],
	}); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	scope := TenantScope{TenantID: tenantID}
	return scope, func() { _ = tenants.Delete(context.Background(), scope) }
}

func TestNodeSecretsMigration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var table *string
	if err := s.pool.QueryRow(ctx, `SELECT to_regclass('node_secrets')::text`).Scan(&table); err != nil {
		t.Fatal(err)
	}
	if table == nil {
		t.Fatal("node_secrets table is missing; run migrations")
	}

	// The composite FK and unique constraint are what prevent cross-tenant
	// envelopes; assert they exist in the live schema.
	var constraints int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_constraint
		 WHERE conrelid = 'node_secrets'::regclass AND contype IN ('u','f')`).Scan(&constraints); err != nil {
		t.Fatal(err)
	}
	if constraints < 2 {
		t.Fatalf("node_secrets constraints = %d, want unique and foreign key", constraints)
	}
}

func TestIngestRepositoryPersistsNodeSecrets(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	scope, cleanup := newSecretTestTenant(t, s)
	defer cleanup()

	withSecret := NodeInput{
		ID:                    uuid.NewString(),
		IdentityHash:          "identity-with-secret",
		Protocol:              "http",
		Server:                "example.test",
		Port:                  8080,
		TransportJSON:         "{}",
		SecurityJSON:          "{}",
		MuxJSON:               "{}",
		ExtraJSON:             "{}",
		Visibility:            "private",
		TrustClass:            "T4",
		SecretCiphertext:      []byte("ciphertext-1"),
		SecretNonce:           bytes.Repeat([]byte{1}, 12),
		SecretKeyVersion:      1,
		CredentialFingerprint: "fingerprint-1",
	}
	withoutSecret := NodeInput{
		ID:           uuid.NewString(),
		IdentityHash: "identity-without-secret",
		Protocol:     "http",
		Server:       "example.test",
		Port:         8081,
		Visibility:   "private",
		TrustClass:   "T4",
	}

	result, err := NewIngestRepository(s).Apply(ctx, scope, uuid.NewString(), uuid.NewString(),
		[]NodeInput{withSecret, withoutSecret}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Nodes != 2 {
		t.Fatalf("applied nodes = %d", result.Nodes)
	}

	secrets := NewNodeSecretRepository(s)
	got, err := secrets.Get(ctx, scope, withSecret.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Ciphertext, withSecret.SecretCiphertext) ||
		!bytes.Equal(got.Nonce, withSecret.SecretNonce) ||
		got.KeyVersion != 1 || got.CredentialFingerprint != "fingerprint-1" {
		t.Fatalf("stored secret = %+v", got)
	}
	if got.TenantID != scope.TenantID {
		t.Fatalf("tenant = %q, want %q", got.TenantID, scope.TenantID)
	}

	if _, err := secrets.Get(ctx, scope, withoutSecret.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("node without credentials: %v, want ErrNotFound", err)
	}
}

func TestNodeSecretUpsertRotateAndTenantIsolation(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	scopeA, cleanupA := newSecretTestTenant(t, s)
	defer cleanupA()
	scopeB, cleanupB := newSecretTestTenant(t, s)
	defer cleanupB()

	nodeA := insertSecretTestNode(t, s, scopeA.TenantID)
	nodeB := insertSecretTestNode(t, s, scopeB.TenantID)
	repo := NewNodeSecretRepository(s)

	first := NodeSecret{
		NodeID:                nodeA,
		Ciphertext:            []byte("ciphertext-1"),
		Nonce:                 bytes.Repeat([]byte{2}, 12),
		KeyVersion:            1,
		CredentialFingerprint: "fingerprint-1",
	}
	if err := repo.Upsert(ctx, scopeA, first); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get(ctx, scopeA, nodeA)
	if err != nil {
		t.Fatal(err)
	}
	if got.RotatedAt != nil {
		t.Fatalf("initial rotated_at = %v, want nil", got.RotatedAt)
	}

	// Re-sealing the same credentials produces a different random
	// ciphertext but is not a rotation.
	second := first
	second.Ciphertext = []byte("ciphertext-2")
	second.Nonce = bytes.Repeat([]byte{3}, 12)
	if err := repo.Upsert(ctx, scopeA, second); err != nil {
		t.Fatal(err)
	}
	got, err = repo.Get(ctx, scopeA, nodeA)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Ciphertext, second.Ciphertext) {
		t.Fatalf("ciphertext = %q, want %q", got.Ciphertext, second.Ciphertext)
	}
	if got.RotatedAt != nil {
		t.Fatalf("unchanged credentials rotated_at = %v, want nil", got.RotatedAt)
	}

	// A changed fingerprint records a rotation.
	third := first
	third.Ciphertext = []byte("ciphertext-3")
	third.CredentialFingerprint = "fingerprint-2"
	if err := repo.Upsert(ctx, scopeA, third); err != nil {
		t.Fatal(err)
	}
	got, err = repo.Get(ctx, scopeA, nodeA)
	if err != nil {
		t.Fatal(err)
	}
	if got.RotatedAt == nil {
		t.Fatal("changed credentials did not set rotated_at")
	}

	// A key version change also records a rotation.
	fourth := third
	fourth.Ciphertext = []byte("ciphertext-4")
	fourth.KeyVersion = 2
	if err := repo.Upsert(ctx, scopeA, fourth); err != nil {
		t.Fatal(err)
	}
	got, err = repo.Get(ctx, scopeA, nodeA)
	if err != nil {
		t.Fatal(err)
	}
	if got.KeyVersion != 2 {
		t.Fatalf("key version = %d, want 2", got.KeyVersion)
	}

	// Tenant B cannot read tenant A's envelope, even with the node id.
	if _, err := repo.Get(ctx, scopeB, nodeA); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant get = %v, want ErrNotFound", err)
	}
	list, err := repo.GetByNodeIDs(ctx, scopeB, []string{nodeA, nodeB})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("cross-tenant list = %+v, want empty", list)
	}

	// Tenant A sees only its own row, deduplicates ids, and skips unknown ids.
	if err := repo.Upsert(ctx, scopeA, NodeSecret{
		NodeID:                nodeB,
		Ciphertext:            []byte("ciphertext-b"),
		Nonce:                 bytes.Repeat([]byte{4}, 12),
		KeyVersion:            1,
		CredentialFingerprint: "fingerprint-b",
	}); err == nil {
		t.Fatal("cross-tenant node id was accepted by Upsert")
	}
	list, err = repo.GetByNodeIDs(ctx, scopeA, []string{nodeA, nodeA, uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].NodeID != nodeA {
		t.Fatalf("GetByNodeIDs = %+v, want only node A", list)
	}
}

func TestNodeSecretRepositoryValidation(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	scope, cleanup := newSecretTestTenant(t, s)
	defer cleanup()
	repo := NewNodeSecretRepository(s)

	if _, err := repo.Get(ctx, TenantScope{TenantID: "not-a-uuid"}, uuid.NewString()); err == nil {
		t.Fatal("invalid tenant scope was accepted")
	}
	if _, err := repo.Get(ctx, scope, "not-a-uuid"); err == nil {
		t.Fatal("invalid node id was accepted")
	}
	if _, err := repo.GetByNodeIDs(ctx, scope, []string{uuid.NewString(), "bad"}); err == nil {
		t.Fatal("invalid node id in batch was accepted")
	}
	ids := make([]string, maxNodeSecretIDs+1)
	for i := range ids {
		ids[i] = uuid.NewString()
	}
	if _, err := repo.GetByNodeIDs(ctx, scope, ids); err == nil {
		t.Fatal("oversized id list was accepted")
	}
	if err := repo.Upsert(ctx, scope, NodeSecret{
		NodeID: uuid.NewString(), Ciphertext: []byte("ct"), Nonce: []byte("n"),
		KeyVersion: 1, CredentialFingerprint: "fp", TenantID: uuid.NewString(),
	}); err == nil {
		t.Fatal("tenant mismatch was accepted")
	}
	if err := repo.Upsert(ctx, scope, NodeSecret{
		NodeID: uuid.NewString(), Ciphertext: []byte("ct"), Nonce: []byte("n"),
		KeyVersion: 0, CredentialFingerprint: "fp",
	}); err == nil {
		t.Fatal("zero key version was accepted")
	}
}
