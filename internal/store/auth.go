package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"haomesh/internal/model"
)

// User and Session are neutral DTO aliases (see internal/model).
type User = model.User

// Session is the neutral session DTO.
type Session = model.Session

// ErrSetupComplete mirrors model.ErrSetupComplete for store callers.
var ErrSetupComplete = model.ErrSetupComplete

// UserRepository covers account lookups and first-run creation. Tenant-scoped
// operations still live in MemberRepository.
type UserRepository struct {
	store *Store
}

func NewUserRepository(s *Store) *UserRepository {
	return &UserRepository{store: s}
}

// Ensure inserts a user without a password (test seeding and migrations only).
func (r *UserRepository) Ensure(ctx context.Context, u User) error {
	if _, err := uuid.Parse(u.ID); err != nil {
		return fmt.Errorf("invalid user id: %w", err)
	}
	if u.Status == "" {
		u.Status = "active"
	}
	_, err := r.store.pool.Exec(ctx,
		`INSERT INTO users (id, email, display_name, status, password_hash)
		 VALUES ($1, lower($2), $3, $4, $5)
		 ON CONFLICT (id) DO NOTHING`,
		u.ID, u.Email, u.DisplayName, u.Status, u.PasswordHash)
	return err
}

// CreateFirst creates the first account and its tenant membership. It returns
// model.ErrSetupComplete when any user already exists. A transaction-scoped
// advisory lock serializes concurrent first-run requests so exactly one can
// win; the loser sees the committed row and gets ErrSetupComplete.
func (r *UserRepository) CreateFirst(ctx context.Context, tenantID, email, displayName, passwordHash string) (User, error) {
	if _, err := uuid.Parse(tenantID); err != nil {
		return User{}, fmt.Errorf("invalid tenant id: %w", err)
	}
	email = strings.ToLower(strings.TrimSpace(email))

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('haomesh:auth:setup'))`); err != nil {
		return User{}, fmt.Errorf("lock setup: %w", err)
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&exists); err != nil {
		return User{}, fmt.Errorf("check users: %w", err)
	}
	if exists {
		return User{}, model.ErrSetupComplete
	}

	id := uuid.NewString()
	var u User
	err = tx.QueryRow(ctx,
		`INSERT INTO users (id, email, display_name, status, password_hash, last_login_at)
		 VALUES ($1, $2, $3, 'active', $4, now())
		 RETURNING id::text, email, display_name, status, password_hash, last_login_at, created_at, updated_at`,
		id, email, displayName, passwordHash).
		Scan(&u.ID, &u.Email, &u.DisplayName, &u.Status, &u.PasswordHash, &u.LastLoginAt, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		return User{}, fmt.Errorf("create first user: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO tenant_members (tenant_id, user_id, role, status)
		 VALUES ($1, $2, 'owner', 'active')`,
		tenantID, u.ID); err != nil {
		return User{}, fmt.Errorf("add tenant owner: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return User{}, err
	}
	return u, nil
}

// DeleteAllUsersForTest removes every account in the current schema. It exists
// for integration-test isolation of the first-run setup gate; no API path calls
// it. Auth tests run in a dedicated schema (see internal/store/storetest) so
// this never touches a real deployment's accounts.
func (r *UserRepository) DeleteAllUsersForTest(ctx context.Context) (int64, error) {
	tag, err := r.store.pool.Exec(ctx, `DELETE FROM users`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// Delete removes a user. Sessions and memberships cascade. Intended for test
// cleanup and admin tooling, not exposed through the API.
func (r *UserRepository) Delete(ctx context.Context, userID string) error {
	if _, err := uuid.Parse(userID); err != nil {
		return fmt.Errorf("invalid user id: %w", err)
	}
	_, err := r.store.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
	return err
}

// AnyExists reports whether at least one account exists. It gates the public
// first-run setup endpoint.
func (r *UserRepository) AnyExists(ctx context.Context) (bool, error) {
	var exists bool
	if err := r.store.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&exists); err != nil {
		return false, err
	}
	return exists, nil
}

// PrimaryTenant returns the tenant a signed-in user should land in: the first
// active membership ordered by role privilege. MVP users have exactly one
// membership; the ordering keeps multi-membership deterministic later.
func (r *UserRepository) PrimaryTenant(ctx context.Context, userID string) (model.Tenant, string, error) {
	if _, err := uuid.Parse(userID); err != nil {
		return model.Tenant{}, "", fmt.Errorf("invalid user id: %w", err)
	}
	var t model.Tenant
	var role string
	err := r.store.pool.QueryRow(ctx,
		`SELECT t.id::text, t.name, t.slug, t.status, t.created_at, t.updated_at, m.role
		 FROM tenant_members m
		 JOIN tenants t ON t.id = m.tenant_id
		 WHERE m.user_id = $1 AND m.status = 'active' AND t.status = 'active'
		 ORDER BY CASE m.role
		            WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 WHEN 'member' THEN 2 ELSE 3
		          END, m.created_at
		 LIMIT 1`, userID).
		Scan(&t.ID, &t.Name, &t.Slug, &t.Status, &t.CreatedAt, &t.UpdatedAt, &role)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Tenant{}, "", ErrNotFound
	}
	if err != nil {
		return model.Tenant{}, "", err
	}
	return t, role, nil
}

// ByEmail returns the account with the given email (case-insensitive) or
// ErrNotFound.
func (r *UserRepository) ByEmail(ctx context.Context, email string) (User, error) {
	var u User
	err := r.store.pool.QueryRow(ctx,
		`SELECT id::text, email, display_name, status, password_hash, last_login_at, created_at, updated_at
		 FROM users WHERE email = lower($1)`,
		strings.TrimSpace(email)).
		Scan(&u.ID, &u.Email, &u.DisplayName, &u.Status, &u.PasswordHash, &u.LastLoginAt, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	return u, nil
}

// ByID returns the account with the given ID or ErrNotFound.
func (r *UserRepository) ByID(ctx context.Context, userID string) (User, error) {
	if _, err := uuid.Parse(userID); err != nil {
		return User{}, fmt.Errorf("invalid user id: %w", err)
	}
	var u User
	err := r.store.pool.QueryRow(ctx,
		`SELECT id::text, email, display_name, status, password_hash, last_login_at, created_at, updated_at
		 FROM users WHERE id = $1`, userID).
		Scan(&u.ID, &u.Email, &u.DisplayName, &u.Status, &u.PasswordHash, &u.LastLoginAt, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	return u, nil
}

// FirstActiveOwner returns the primary active administrator account for
// single-admin secret-key login.
func (r *UserRepository) FirstActiveOwner(ctx context.Context) (User, error) {
	var u User
	err := r.store.pool.QueryRow(ctx,
		`SELECT id::text, email, display_name, status, password_hash, last_login_at, created_at, updated_at
		 FROM users WHERE status = 'active'
		 ORDER BY created_at ASC
		 LIMIT 1`).
		Scan(&u.ID, &u.Email, &u.DisplayName, &u.Status, &u.PasswordHash, &u.LastLoginAt, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	return u, nil
}

// SetLastLogin records a successful login.
func (r *UserRepository) SetLastLogin(ctx context.Context, userID string, at time.Time) error {
	if _, err := uuid.Parse(userID); err != nil {
		return fmt.Errorf("invalid user id: %w", err)
	}
	_, err := r.store.pool.Exec(ctx, `UPDATE users SET last_login_at = $2, updated_at = now() WHERE id = $1`, userID, at)
	return err
}

// UpdateProfile updates email and display name for a user.
func (r *UserRepository) UpdateProfile(ctx context.Context, userID, email, displayName string) error {
	if _, err := uuid.Parse(userID); err != nil {
		return fmt.Errorf("invalid user id: %w", err)
	}
	tag, err := r.store.pool.Exec(ctx,
		`UPDATE users SET email = lower($2), display_name = $3, updated_at = now() WHERE id = $1`,
		userID, strings.TrimSpace(email), strings.TrimSpace(displayName))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return fmt.Errorf("email already in use: %s", email)
		}
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdatePassword replaces the password hash. The caller is responsible for
// verifying the current password first.
func (r *UserRepository) UpdatePassword(ctx context.Context, userID, passwordHash string) error {
	if _, err := uuid.Parse(userID); err != nil {
		return fmt.Errorf("invalid user id: %w", err)
	}
	tag, err := r.store.pool.Exec(ctx,
		`UPDATE users SET password_hash = $2, updated_at = now() WHERE id = $1`, userID, passwordHash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SessionRepository stores opaque login sessions.
type SessionRepository struct {
	store *Store
}

func NewSessionRepository(s *Store) *SessionRepository {
	return &SessionRepository{store: s}
}

// Create inserts a session row.
func (r *SessionRepository) Create(ctx context.Context, s Session) error {
	if _, err := uuid.Parse(s.ID); err != nil {
		return fmt.Errorf("invalid session id: %w", err)
	}
	if _, err := uuid.Parse(s.UserID); err != nil {
		return fmt.Errorf("invalid user id: %w", err)
	}
	if _, err := uuid.Parse(s.TenantID); err != nil {
		return fmt.Errorf("invalid tenant id: %w", err)
	}
	_, err := r.store.pool.Exec(ctx,
		`INSERT INTO auth_sessions (id, user_id, tenant_id, token_hash, user_agent, created_at, last_seen_at, expires_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $6, $7)`,
		s.ID, s.UserID, s.TenantID, s.TokenHash, s.UserAgent, s.CreatedAt, s.ExpiresAt)
	return err
}

// PrincipalByTokenHash resolves a live session to its user, tenant and role.
// Expired, revoked and disabled-user sessions return ErrNotFound.
func (r *SessionRepository) PrincipalByTokenHash(ctx context.Context, tokenHash string) (model.Principal, error) {
	var p model.Principal
	err := r.store.pool.QueryRow(ctx,
		`SELECT s.id::text, s.user_id::text, s.tenant_id::text, m.role,
		        u.id::text, u.email, u.display_name, u.status, u.password_hash, u.last_login_at, u.created_at, u.updated_at,
		        t.id::text, t.name, t.slug, t.status, t.created_at, t.updated_at
		 FROM auth_sessions s
		 JOIN users u ON u.id = s.user_id
		 JOIN tenants t ON t.id = s.tenant_id
		 JOIN tenant_members m ON m.tenant_id = s.tenant_id AND m.user_id = s.user_id AND m.status = 'active'
		 WHERE s.token_hash = $1
		   AND s.revoked_at IS NULL
		   AND s.expires_at > now()
		   AND u.status = 'active'
		   AND t.status = 'active'`,
		tokenHash).
		Scan(&p.SessionID, &p.User.ID, &p.Tenant.ID, &p.Role,
			&p.User.ID, &p.User.Email, &p.User.DisplayName, &p.User.Status, &p.User.PasswordHash, &p.User.LastLoginAt, &p.User.CreatedAt, &p.User.UpdatedAt,
			&p.Tenant.ID, &p.Tenant.Name, &p.Tenant.Slug, &p.Tenant.Status, &p.Tenant.CreatedAt, &p.Tenant.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Principal{}, ErrNotFound
	}
	if err != nil {
		return model.Principal{}, err
	}
	return p, nil
}

// Touch updates last_seen_at when it is older than staleAfter, so an active
// browser does not write on every request. The session expiry is fixed at
// creation; touch does not extend it.
func (r *SessionRepository) Touch(ctx context.Context, sessionID string, now time.Time, staleAfter time.Duration) error {
	if _, err := uuid.Parse(sessionID); err != nil {
		return fmt.Errorf("invalid session id: %w", err)
	}
	_, err := r.store.pool.Exec(ctx,
		`UPDATE auth_sessions SET last_seen_at = $2
		 WHERE id = $1 AND last_seen_at < $3`,
		sessionID, now, now.Add(-staleAfter))
	return err
}

// Revoke marks one session as revoked.
func (r *SessionRepository) Revoke(ctx context.Context, sessionID string) error {
	if _, err := uuid.Parse(sessionID); err != nil {
		return fmt.Errorf("invalid session id: %w", err)
	}
	_, err := r.store.pool.Exec(ctx,
		`UPDATE auth_sessions SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL`, sessionID)
	return err
}

// RevokeUserSessions revokes all live sessions of a user except keepID (pass ""
// to revoke every session). Used after a password change.
func (r *SessionRepository) RevokeUserSessions(ctx context.Context, userID, keepID string) error {
	if _, err := uuid.Parse(userID); err != nil {
		return fmt.Errorf("invalid user id: %w", err)
	}
	if keepID != "" {
		if _, err := uuid.Parse(keepID); err != nil {
			return fmt.Errorf("invalid session id: %w", err)
		}
		_, err := r.store.pool.Exec(ctx,
			`UPDATE auth_sessions SET revoked_at = now()
			 WHERE user_id = $1 AND id <> $2 AND revoked_at IS NULL`, userID, keepID)
		return err
	}
	_, err := r.store.pool.Exec(ctx,
		`UPDATE auth_sessions SET revoked_at = now()
		 WHERE user_id = $1 AND revoked_at IS NULL`, userID)
	return err
}

// DeleteExpired removes sessions that expired or were revoked more than a day
// ago, bounding table growth.
func (r *SessionRepository) DeleteExpired(ctx context.Context) (int64, error) {
	tag, err := r.store.pool.Exec(ctx,
		`DELETE FROM auth_sessions
		 WHERE expires_at < now() - interval '1 day'
		    OR (revoked_at IS NOT NULL AND revoked_at < now() - interval '1 day')`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
