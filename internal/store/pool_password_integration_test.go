package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nodehub/internal/secret"
)

func TestPoolPasswordEncryptionIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	box, err := secret.New([]byte("pool-password-test-key"))
	if err != nil {
		t.Fatal(err)
	}
	s.SetSecretBox(box)

	scope, cleanup := newPoolTestTenant(t, s, "Pool Password")
	defer cleanup()
	repo := NewPoolRepository(s)

	created, err := repo.Create(ctx, scope, CreatePoolInput{
		Name: "Encrypted pool", Strategy: PoolStrategySelect,
		MinTrustClass: "T1", ListenPort: 19321, Enabled: true,
		Username: "custom-user", Password: "custom-password",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !created.HasCustomPassword || created.Password != "custom-password" {
		t.Fatalf("created pool = %+v", created)
	}

	var legacy string
	var ciphertext, nonce []byte
	var keyVersion int
	if err := s.pool.QueryRow(ctx,
		`SELECT password, password_ciphertext, password_nonce, password_key_version
		 FROM pools WHERE tenant_id=$1 AND id=$2`, scope.TenantID, created.ID).
		Scan(&legacy, &ciphertext, &nonce, &keyVersion); err != nil {
		t.Fatal(err)
	}
	if legacy != "" {
		t.Fatalf("legacy password column = %q, want empty", legacy)
	}
	if len(ciphertext) == 0 || len(nonce) == 0 || keyVersion <= 0 {
		t.Fatalf("missing envelope: cipher=%d nonce=%d version=%d", len(ciphertext), len(nonce), keyVersion)
	}
	if strings.Contains(string(ciphertext), "custom-password") {
		t.Fatal("ciphertext contains the plaintext password")
	}
	if _, err := box.Open(ciphertext, nonce,
		secret.PoolPasswordAssociatedData(scope.TenantID, uuid.NewString()), keyVersion); err == nil {
		t.Fatal("associated data bound to another pool should fail to open")
	}

	got, err := repo.Get(ctx, scope, created.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if !got.HasCustomPassword || got.Password != "custom-password" {
		t.Fatalf("get pool = %+v", got)
	}

	rotated := "rotated-password"
	updated, err := repo.UpdateSettings(ctx, scope, created.ID, UpdatePoolSettingsInput{Password: &rotated})
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if !updated.HasCustomPassword || updated.Password != rotated {
		t.Fatalf("rotated pool = %+v", updated)
	}

	empty := ""
	cleared, err := repo.UpdateSettings(ctx, scope, created.ID, UpdatePoolSettingsInput{Password: &empty})
	if err != nil {
		t.Fatalf("clear: %v", err)
	}
	if cleared.HasCustomPassword || cleared.Password != "" {
		t.Fatalf("cleared pool = %+v", cleared)
	}
	var clearedCipher []byte
	var clearedVersion *int
	if err := s.pool.QueryRow(ctx,
		`SELECT password_ciphertext, password_key_version
		 FROM pools WHERE tenant_id=$1 AND id=$2`, scope.TenantID, created.ID).
		Scan(&clearedCipher, &clearedVersion); err != nil {
		t.Fatal(err)
	}
	if len(clearedCipher) != 0 || clearedVersion != nil {
		t.Fatalf("cleared envelope: cipher=%d version=%v", len(clearedCipher), clearedVersion)
	}

	// A store without the secret box must fail closed on sealed values.
	sealedID := uuid.NewString()
	sealedCipher, sealedNonce, sealedVersion, err := box.Seal([]byte("sealed-password"),
		secret.PoolPasswordAssociatedData(scope.TenantID, sealedID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO pools
		 (id, tenant_id, name, expression, strategy, min_trust_class, max_nodes,
		  listen_addr, listen_port, enabled, username, password,
		  password_ciphertext, password_nonce, password_key_version)
		 VALUES ($1,$2,'Sealed pool','', 'select','T1',100,'0.0.0.0',19322,true,
		         'sealed-user','',$3,$4,$5)`,
		sealedID, scope.TenantID, sealedCipher, sealedNonce, sealedVersion); err != nil {
		t.Fatal(err)
	}
	s.SetSecretBox(nil)
	if _, err := repo.Get(ctx, scope, sealedID); !errors.Is(err, ErrPoolSecretNotConfigured) {
		t.Fatalf("get without box = %v, want ErrPoolSecretNotConfigured", err)
	}
	s.SetSecretBox(box)

	// Legacy plaintext rows are sealed by the startup backfill.
	legacyID := uuid.NewString()
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO pools
		 (id, tenant_id, name, expression, strategy, min_trust_class, max_nodes,
		  listen_addr, listen_port, enabled, username, password)
		 VALUES ($1,$2,'Legacy pool','', 'select','T1',100,'0.0.0.0',19323,true,
		         'legacy-user','legacy-password')`,
		legacyID, scope.TenantID); err != nil {
		t.Fatal(err)
	}
	sealed, err := repo.SealLegacyPoolPasswords(ctx)
	if err != nil {
		t.Fatalf("seal legacy: %v", err)
	}
	if sealed < 1 {
		t.Fatalf("sealed = %d, want at least 1", sealed)
	}
	legacyPool, err := repo.Get(ctx, scope, legacyID)
	if err != nil {
		t.Fatalf("get legacy: %v", err)
	}
	if !legacyPool.HasCustomPassword || legacyPool.Password != "legacy-password" {
		t.Fatalf("legacy pool = %+v", legacyPool)
	}
	var legacyAfter string
	if err := s.pool.QueryRow(ctx,
		`SELECT password FROM pools WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, legacyID).Scan(&legacyAfter); err != nil {
		t.Fatal(err)
	}
	if legacyAfter != "" {
		t.Fatalf("legacy password column after backfill = %q", legacyAfter)
	}
}
