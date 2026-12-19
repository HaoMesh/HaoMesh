package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"haomesh/internal/model"
	"haomesh/internal/secret"

	"github.com/google/uuid"
)

func TestAPITokenRecoveryIntegration(t *testing.T) {
	s := openTestStore(t)
	box, err := secret.New([]byte("api-token-recovery-test-key"))
	if err != nil {
		t.Fatal(err)
	}
	s.SetSecretBox(box)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	scope, cleanup := newPoolTestTenant(t, s, "API token recovery")
	defer cleanup()
	userID := uuid.NewString()
	users := NewUserRepository(s)
	if err := users.Ensure(ctx, User{ID: userID, Email: "token-" + userID[:8] + "@example.test", DisplayName: "Token Owner"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = users.Delete(context.Background(), userID) })
	repo := NewAPITokenRepository(s)

	tok := model.APIToken{
		ID: uuid.NewString(), UserID: userID, Name: "recoverable", TokenPrefix: "nh_rec0",
		TokenHash: "hash-one", Scopes: []string{"sources:read"}, Plaintext: "nh_plain_original",
	}
	created, err := repo.Create(ctx, scope, tok)
	if err != nil {
		t.Fatal(err)
	}
	if !created.Recoverable {
		t.Fatal("new token should be recoverable")
	}
	got, err := repo.Reveal(ctx, scope, created.ID)
	if err != nil || got != "nh_plain_original" {
		t.Fatalf("reveal = %q err=%v", got, err)
	}
	name := "renamed"
	expires := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second)
	updated, err := repo.Update(ctx, scope, created.ID, &name, []string{"nodes:read", "shares:write"}, &expires, false)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != name || updated.ExpiresAt == nil || len(updated.Scopes) != 2 {
		t.Fatalf("updated = %+v", updated)
	}
	updated, err = repo.Update(ctx, scope, created.ID, nil, nil, nil, true)
	if err != nil || updated.ExpiresAt != nil {
		t.Fatalf("clear expiry: %+v err=%v", updated, err)
	}
	rotated, err := repo.Rotate(ctx, scope, created.ID, "nh_rot1", "hash-two", "nh_plain_new")
	if err != nil {
		t.Fatal(err)
	}
	if rotated.TokenPrefix != "nh_rot1" || !rotated.Recoverable {
		t.Fatalf("rotated = %+v", rotated)
	}
	got, err = repo.Reveal(ctx, scope, created.ID)
	if err != nil || got != "nh_plain_new" {
		t.Fatalf("reveal after rotate = %q err=%v", got, err)
	}

	legacy := model.APIToken{
		ID: uuid.NewString(), UserID: userID, Name: "legacy", TokenPrefix: "nh_leg0",
		TokenHash: "hash-three", Scopes: []string{"nodes:read"},
	}
	createdLegacy, err := repo.Create(ctx, scope, legacy)
	if err != nil {
		t.Fatal(err)
	}
	if createdLegacy.Recoverable {
		t.Fatal("legacy token without plaintext must not be recoverable")
	}
	if _, err := repo.Reveal(ctx, scope, createdLegacy.ID); !errors.Is(err, ErrTokenNotRecoverable) {
		t.Fatalf("legacy reveal err = %v", err)
	}
}
