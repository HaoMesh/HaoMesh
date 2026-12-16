package ingest

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"haomesh/internal/domain"
	"haomesh/internal/secret"
	"haomesh/internal/store"
)

func TestImportContentEncryptsNodeSecrets(t *testing.T) {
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
	if err := tenants.EnsureDefault(ctx, store.Tenant{ID: tenantID, Name: "Secret Ingest", Slug: "secret-ingest-" + tenantID[:8]}); err != nil {
		t.Fatal(err)
	}
	scope := store.TenantScope{TenantID: tenantID}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	sources := store.NewSourceRepository(st)
	source, err := sources.Create(ctx, scope, store.Source{
		Name: "secret-source", Kind: "manual", Visibility: "private", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	identityKey := []byte("test-identity-key")
	secretKey := []byte("test-node-secret-key")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewServiceWithSecretKey(testStore{st}, identityKey, secretKey, logger)

	content := "vless://11111111-1111-1111-1111-111111111111@example.com:443?security=tls#v\n" +
		"trojan://pass@example.com:443?security=tls#t\n" +
		"ss://YWVzLTI1Ni1nY206c2VjcmV0@example.com:8388#s"
	result, err := svc.ImportContent(ctx, scope, source.ID, content)
	if err != nil {
		t.Fatal(err)
	}
	if result.Nodes != 3 {
		t.Fatalf("imported nodes = %d, want 3", result.Nodes)
	}

	box, err := secret.New(secretKey)
	if err != nil {
		t.Fatal(err)
	}
	repo := store.NewNodeSecretRepository(st)
	stored, err := repo.GetByNodeIDs(ctx, scope, result.NodeIDs)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 3 {
		t.Fatalf("stored secrets = %d, want 3", len(stored))
	}
	byNode := make(map[string]store.NodeSecret, len(stored))
	for _, s := range stored {
		byNode[s.NodeID] = s
	}

	expected := []nodeCredentials{
		{UUID: "11111111-1111-1111-1111-111111111111"},
		{Password: "pass"},
		{Method: "aes-256-gcm", Password: "secret"},
	}
	for i, nodeID := range result.NodeIDs {
		s, ok := byNode[nodeID]
		if !ok {
			t.Fatalf("node %s has no secret", nodeID)
		}
		if s.KeyVersion != 1 {
			t.Fatalf("node %s key version = %d", nodeID, s.KeyVersion)
		}
		if s.RotatedAt != nil {
			t.Fatalf("node %s rotated_at = %v on first import", nodeID, s.RotatedAt)
		}
		plaintext, err := box.Open(s.Ciphertext, s.Nonce, secret.CredentialAssociatedData(scope.TenantID, s.CredentialFingerprint), s.KeyVersion)
		if err != nil {
			t.Fatalf("open node %s: %v", nodeID, err)
		}
		var got nodeCredentials
		if err := json.Unmarshal(plaintext, &got); err != nil {
			t.Fatalf("decode node %s credentials: %v", nodeID, err)
		}
		if got != expected[i] {
			t.Fatalf("node %s credentials = %+v, want %+v", nodeID, got, expected[i])
		}
		fingerprint, err := domain.CredentialFingerprint(scope.TenantID, &domain.Node{
			Method: got.Method, UUID: got.UUID, Password: got.Password,
		}, identityKey)
		if err != nil {
			t.Fatal(err)
		}
		if s.CredentialFingerprint != fingerprint {
			t.Fatalf("node %s fingerprint = %q, want %q", nodeID, s.CredentialFingerprint, fingerprint)
		}

		// The envelope must not open under another credential's associated data.
		other := stored[(i+1)%len(stored)]
		if other.NodeID == nodeID {
			other = stored[(i+2)%len(stored)]
		}
		if _, err := box.Open(s.Ciphertext, s.Nonce, secret.CredentialAssociatedData(scope.TenantID, other.CredentialFingerprint), s.KeyVersion); err == nil {
			t.Fatalf("node %s ciphertext opened with another credential's associated data", nodeID)
		}
	}

	// Re-importing the same source refreshes ciphertext/nonce but must not
	// count as credential rotation.
	second, err := svc.ImportContent(ctx, scope, source.ID, content)
	if err != nil {
		t.Fatal(err)
	}
	if second.Nodes != 3 {
		t.Fatalf("re-import nodes = %d, want 3", second.Nodes)
	}
	stored, err = repo.GetByNodeIDs(ctx, scope, result.NodeIDs)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 3 {
		t.Fatalf("secrets after re-import = %d, want 3", len(stored))
	}
	for _, s := range stored {
		if s.RotatedAt != nil {
			t.Fatalf("node %s rotated_at = %v after identical re-import", s.NodeID, s.RotatedAt)
		}
		plaintext, err := box.Open(s.Ciphertext, s.Nonce, secret.CredentialAssociatedData(scope.TenantID, s.CredentialFingerprint), s.KeyVersion)
		if err != nil {
			t.Fatalf("open re-imported node %s: %v", s.NodeID, err)
		}
		var got nodeCredentials
		if err := json.Unmarshal(plaintext, &got); err != nil {
			t.Fatalf("decode re-imported node %s: %v", s.NodeID, err)
		}
		if got == (nodeCredentials{}) {
			t.Fatalf("re-imported node %s has empty credentials", s.NodeID)
		}
	}
}
