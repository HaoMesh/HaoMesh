package store

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"haomesh/internal/domain"
	"haomesh/internal/secret"

	"github.com/google/uuid"
)

func TestNodeEndpointEditIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	identityKey := []byte("0123456789abcdef0123456789abcdef")
	secretKey := []byte("abcdef0123456789abcdef0123456789")
	s.SetIdentityKey(identityKey)
	box, err := secret.New(secretKey)
	if err != nil {
		t.Fatal(err)
	}
	s.SetSecretBox(box)
	scope, cleanup := newPoolTestTenant(t, s, "Node edit")
	defer cleanup()

	node := &domain.Node{
		Protocol:  "vless",
		Server:    "old.example.com",
		Port:      443,
		UUID:      "11111111-1111-1111-1111-111111111111",
		Transport: domain.Transport{Type: "tcp"},
		Security:  domain.Security{Type: "tls", SNI: "old.example.com"},
	}
	node.Normalize()
	if err := node.Validate(); err != nil {
		t.Fatal(err)
	}
	identity, err := domain.ComputeIdentity(scope.TenantID, node, identityKey)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint, err := domain.CredentialFingerprint(scope.TenantID, node, identityKey)
	if err != nil {
		t.Fatal(err)
	}
	transportJSON, _ := json.Marshal(node.Transport)
	securityJSON, _ := json.Marshal(node.Security)
	muxJSON, _ := json.Marshal(node.Mux)
	extraJSON, _ := json.Marshal(map[string]string{})
	credsJSON, _ := json.Marshal(nodeCredentials{UUID: node.UUID})
	ciphertext, nonce, keyVersion, err := box.Seal(credsJSON, secret.CredentialAssociatedData(scope.TenantID, fingerprint))
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO nodes (id, tenant_id, identity_hash, protocol, server, port, transport, security, mux, extra, display_name, visibility, trust_class)
		 VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8::jsonb,$9::jsonb,$10::jsonb,$11,'private','T1')`,
		id, scope.TenantID, identity, node.Protocol, node.Server, node.Port,
		string(transportJSON), string(securityJSON), string(muxJSON), string(extraJSON), "Edit test"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO node_secrets (id, tenant_id, node_id, ciphertext, nonce, key_version, credential_fingerprint)
		 VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		uuid.NewString(), scope.TenantID, id, ciphertext, nonce, keyVersion, fingerprint); err != nil {
		t.Fatal(err)
	}

	repo := NewNodeRepository(s)
	newServer := "new.example.com"
	newUUID := "22222222-2222-2222-2222-222222222222"
	newSecurity := domain.Security{Type: "reality", SNI: "new.example.com", PublicKey: "pubkey", ShortID: "abcd"}
	prependID := insertPoolTestNode(t, s, scope.TenantID, "prepend.example.com", "Prepend", "private", "T1", "good", true, false, nil)
	updated, err := repo.Update(ctx, scope, id, UpdateNodeInput{
		Server:            &newServer,
		UUID:              &newUUID,
		Security:          &newSecurity,
		DialerProxyNodeID: &prependID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Server != newServer {
		t.Fatalf("server = %q, want %q", updated.Server, newServer)
	}
	if updated.Security.Type != "reality" || updated.Security.PublicKey != "pubkey" {
		if updated.DialerProxyNodeID != prependID {
			t.Fatalf("dialer proxy = %q, want %q", updated.DialerProxyNodeID, prependID)
		}
		t.Fatalf("security = %+v", updated.Security)
	}
	var identityVersion int
	if err := s.pool.QueryRow(ctx, `SELECT identity_version FROM nodes WHERE tenant_id=$1 AND id=$2`, scope.TenantID, id).Scan(&identityVersion); err != nil {
		t.Fatal(err)
	}
	if identityVersion < 2 {
		t.Fatalf("identity_version = %d, want >= 2", identityVersion)
	}
	env, err := NewNodeSecretRepository(s).Get(ctx, scope, id)
	if err != nil {
		t.Fatal(err)
	}
	plaintext, err := box.Open(env.Ciphertext, env.Nonce, secret.CredentialAssociatedData(scope.TenantID, env.CredentialFingerprint), env.KeyVersion)
	if err != nil {
		t.Fatal(err)
	}
	var creds nodeCredentials
	if err := json.Unmarshal(plaintext, &creds); err != nil {
		t.Fatal(err)
	}
	if creds.UUID != newUUID {
		t.Fatalf("stored uuid = %q, want %q", creds.UUID, newUUID)
	}
}
