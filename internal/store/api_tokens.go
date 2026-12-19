package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"haomesh/internal/model"
	"haomesh/internal/secret"
)

// ErrTokenNotRecoverable is returned for legacy API tokens that were created
// before sealed plaintext storage existed and therefore cannot be revealed.
var ErrTokenNotRecoverable = model.ErrTokenNotRecoverable

// APITokenRepository manages scoped external API tokens.
type APITokenRepository struct {
	store *Store
}

func NewAPITokenRepository(s *Store) *APITokenRepository {
	return &APITokenRepository{store: s}
}

func (r *APITokenRepository) Create(ctx context.Context, scope TenantScope, tok model.APIToken) (*model.APIToken, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(tok.UserID); err != nil {
		return nil, fmt.Errorf("invalid user id: %w", err)
	}
	if tok.ID == "" {
		tok.ID = uuid.NewString()
	}
	tok.Name = strings.TrimSpace(tok.Name)
	if tok.Name == "" {
		return nil, fmt.Errorf("token name is required")
	}
	tok.TenantID = scope.TenantID
	var ciphertext, nonce []byte
	keyVersion := 0
	if tok.Plaintext != "" {
		box := r.store.secretBoxOrNil()
		if box == nil {
			return nil, fmt.Errorf("api token encryption box is not configured")
		}
		var err error
		ciphertext, nonce, keyVersion, err = box.Seal([]byte(tok.Plaintext), secret.APITokenAssociatedData(tok.TenantID, tok.ID))
		if err != nil {
			return nil, fmt.Errorf("seal api token: %w", err)
		}
	}
	var out model.APIToken
	err := r.store.pool.QueryRow(ctx,
		`INSERT INTO api_tokens (id, tenant_id, user_id, name, token_prefix, token_hash, scopes, expires_at, token_ciphertext, token_nonce, token_key_version)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		 RETURNING id::text, tenant_id::text, user_id::text, name, token_prefix, scopes, expires_at, last_used_at, created_at, revoked_at, (token_ciphertext IS NOT NULL)`,
		tok.ID, tok.TenantID, tok.UserID, tok.Name, tok.TokenPrefix, tok.TokenHash, stringSliceArg(tok.Scopes), tok.ExpiresAt, ciphertext, nonce, keyVersion).
		Scan(&out.ID, &out.TenantID, &out.UserID, &out.Name, &out.TokenPrefix, &out.Scopes, &out.ExpiresAt, &out.LastUsedAt, &out.CreatedAt, &out.RevokedAt, &out.Recoverable)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (r *APITokenRepository) List(ctx context.Context, scope TenantScope) ([]model.APIToken, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT id::text, tenant_id::text, user_id::text, name, token_prefix, scopes, expires_at, last_used_at, created_at, revoked_at, (token_ciphertext IS NOT NULL)
		 FROM api_tokens
		 WHERE tenant_id = $1
		 ORDER BY created_at DESC`,
		scope.TenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tokens []model.APIToken
	for rows.Next() {
		var tok model.APIToken
		if err := rows.Scan(&tok.ID, &tok.TenantID, &tok.UserID, &tok.Name, &tok.TokenPrefix, &tok.Scopes, &tok.ExpiresAt, &tok.LastUsedAt, &tok.CreatedAt, &tok.RevokedAt, &tok.Recoverable); err != nil {
			return nil, err
		}
		if tok.Scopes == nil {
			tok.Scopes = []string{}
		}
		tokens = append(tokens, tok)
	}
	return tokens, rows.Err()
}

func (r *APITokenRepository) Revoke(ctx context.Context, scope TenantScope, id string) (*model.APIToken, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, fmt.Errorf("invalid token id: %w", err)
	}
	var out model.APIToken
	err := r.store.pool.QueryRow(ctx,
		`UPDATE api_tokens
		 SET revoked_at = COALESCE(revoked_at, now())
		 WHERE tenant_id = $1 AND id = $2
		 RETURNING id::text, tenant_id::text, user_id::text, name, token_prefix, scopes, expires_at, last_used_at, created_at, revoked_at, (token_ciphertext IS NOT NULL)`,
		scope.TenantID, id).
		Scan(&out.ID, &out.TenantID, &out.UserID, &out.Name, &out.TokenPrefix, &out.Scopes, &out.ExpiresAt, &out.LastUsedAt, &out.CreatedAt, &out.RevokedAt, &out.Recoverable)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (r *APITokenRepository) Delete(ctx context.Context, scope TenantScope, id string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if _, err := uuid.Parse(id); err != nil {
		return fmt.Errorf("invalid token id: %w", err)
	}
	tag, err := r.store.pool.Exec(ctx,
		`DELETE FROM api_tokens WHERE tenant_id = $1 AND id = $2`,
		scope.TenantID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// PrincipalByTokenHash resolves a live, non-revoked, non-expired API token to a Principal.
func (r *APITokenRepository) PrincipalByTokenHash(ctx context.Context, tokenHash string) (model.Principal, error) {
	var p model.Principal
	var scopes []string
	err := r.store.pool.QueryRow(ctx,
		`SELECT a.id::text, a.scopes,
		        u.id::text, u.email, u.display_name, u.status, u.password_hash, u.last_login_at, u.created_at, u.updated_at,
		        t.id::text, t.name, t.slug, t.status, t.created_at, t.updated_at
		 FROM api_tokens a
		 JOIN users u ON u.id = a.user_id
		 JOIN tenants t ON t.id = a.tenant_id
		 JOIN tenant_members m ON m.tenant_id = a.tenant_id AND m.user_id = a.user_id AND m.status = 'active'
		 WHERE a.token_hash = $1
		   AND a.revoked_at IS NULL
		   AND (a.expires_at IS NULL OR a.expires_at > now())
		   AND u.status = 'active'
		   AND t.status = 'active'`,
		tokenHash).
		Scan(&p.APITokenID, &scopes,
			&p.User.ID, &p.User.Email, &p.User.DisplayName, &p.User.Status, &p.User.PasswordHash, &p.User.LastLoginAt, &p.User.CreatedAt, &p.User.UpdatedAt,
			&p.Tenant.ID, &p.Tenant.Name, &p.Tenant.Slug, &p.Tenant.Status, &p.Tenant.CreatedAt, &p.Tenant.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Principal{}, ErrNotFound
	}
	if err != nil {
		return model.Principal{}, err
	}
	p.AuthMethod = "api_token"
	p.Role = "api_agent"
	p.Scopes = scopes
	return p, nil
}

// Touch updates last_used_at when older than staleAfter to avoid excessive writes.
func (r *APITokenRepository) Touch(ctx context.Context, tokenID string, now time.Time, staleAfter time.Duration) error {
	if _, err := uuid.Parse(tokenID); err != nil {
		return fmt.Errorf("invalid token id: %w", err)
	}
	_, err := r.store.pool.Exec(ctx,
		`UPDATE api_tokens
		 SET last_used_at = $2
		 WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < $3)`,
		tokenID, now, now.Add(-staleAfter))
	return err
}

// Reveal decrypts the sealed plaintext of one token. Legacy rows created before
// sealed storage return ErrTokenNotRecoverable.
func (r *APITokenRepository) Reveal(ctx context.Context, scope TenantScope, id string) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", err
	}
	if _, err := uuid.Parse(id); err != nil {
		return "", ErrNotFound
	}
	var ciphertext, nonce []byte
	var keyVersion int
	err := r.store.pool.QueryRow(ctx,
		`SELECT token_ciphertext, token_nonce, COALESCE(token_key_version, 0) FROM api_tokens WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, id).Scan(&ciphertext, &nonce, &keyVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if len(ciphertext) == 0 {
		return "", ErrTokenNotRecoverable
	}
	box := r.store.secretBoxOrNil()
	if box == nil {
		return "", fmt.Errorf("api token encryption box is not configured")
	}
	plain, err := box.Open(ciphertext, nonce, secret.APITokenAssociatedData(scope.TenantID, id), keyVersion)
	if err != nil {
		return "", fmt.Errorf("open api token: %w", err)
	}
	return string(plain), nil
}

// Update changes a token's name, scopes and/or expiry. Nil fields keep their
// current value; clearExpiry removes an expiry when true.
func (r *APITokenRepository) Update(ctx context.Context, scope TenantScope, id string, name *string, scopes []string, expiresAt *time.Time, clearExpiry bool) (*model.APIToken, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrNotFound
	}
	var out model.APIToken
	err := r.store.pool.QueryRow(ctx,
		`UPDATE api_tokens SET
		   name = COALESCE($3::text, name),
		   scopes = CASE WHEN $4::boolean THEN $5::text[] ELSE scopes END,
		   expires_at = CASE WHEN $6::boolean THEN NULL WHEN $7::boolean THEN $8::timestamptz ELSE expires_at END
		 WHERE tenant_id=$1 AND id=$2
		 RETURNING id::text, tenant_id::text, user_id::text, name, token_prefix, scopes, expires_at, last_used_at, created_at, revoked_at, (token_ciphertext IS NOT NULL)`,
		scope.TenantID, id, name, scopes != nil, stringSliceArg(scopes), clearExpiry, expiresAt != nil, expiresAt).
		Scan(&out.ID, &out.TenantID, &out.UserID, &out.Name, &out.TokenPrefix, &out.Scopes, &out.ExpiresAt, &out.LastUsedAt, &out.CreatedAt, &out.RevokedAt, &out.Recoverable)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if out.Scopes == nil {
		out.Scopes = []string{}
	}
	return &out, nil
}

// Rotate replaces a token's secret with a newly generated one and stores its
// sealed plaintext so it can be revealed again. Revocation and expiry state are
// left untouched.
func (r *APITokenRepository) Rotate(ctx context.Context, scope TenantScope, id, prefix, hash, plaintext string) (*model.APIToken, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrNotFound
	}
	box := r.store.secretBoxOrNil()
	if box == nil {
		return nil, fmt.Errorf("api token encryption box is not configured")
	}
	ciphertext, nonce, keyVersion, err := box.Seal([]byte(plaintext), secret.APITokenAssociatedData(scope.TenantID, id))
	if err != nil {
		return nil, fmt.Errorf("seal api token: %w", err)
	}
	var out model.APIToken
	err = r.store.pool.QueryRow(ctx,
		`UPDATE api_tokens SET
		   token_prefix=$3, token_hash=$4, token_ciphertext=$5, token_nonce=$6, token_key_version=$7
		 WHERE tenant_id=$1 AND id=$2
		 RETURNING id::text, tenant_id::text, user_id::text, name, token_prefix, scopes, expires_at, last_used_at, created_at, revoked_at, (token_ciphertext IS NOT NULL)`,
		scope.TenantID, id, prefix, hash, ciphertext, nonce, keyVersion).
		Scan(&out.ID, &out.TenantID, &out.UserID, &out.Name, &out.TokenPrefix, &out.Scopes, &out.ExpiresAt, &out.LastUsedAt, &out.CreatedAt, &out.RevokedAt, &out.Recoverable)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if out.Scopes == nil {
		out.Scopes = []string{}
	}
	return &out, nil
}
