package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"haomesh/internal/model"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// MemberAdminRepository manages tenant memberships and their user accounts.
type MemberAdminRepository struct {
	store *Store
}

func NewMemberAdminRepository(s *Store) *MemberAdminRepository {
	return &MemberAdminRepository{store: s}
}

func (r *MemberAdminRepository) List(ctx context.Context, scope TenantScope) ([]model.Member, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT u.id::text, u.email, u.display_name, tm.role, tm.status, tm.created_at, u.last_login_at
		 FROM tenant_members tm
		 JOIN users u ON u.id = tm.user_id
		 WHERE tm.tenant_id = $1
		 ORDER BY tm.created_at ASC, u.email ASC`, scope.TenantID)
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	defer rows.Close()
	out := make([]model.Member, 0)
	for rows.Next() {
		var m model.Member
		var lastLogin pgtype.Timestamptz
		if err := rows.Scan(&m.UserID, &m.Email, &m.DisplayName, &m.Role, &m.Status, &m.CreatedAt, &lastLogin); err != nil {
			return nil, err
		}
		if lastLogin.Valid {
			t := lastLogin.Time
			m.LastLoginAt = &t
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *MemberAdminRepository) Create(ctx context.Context, scope TenantScope, email, displayName, role, passwordHash string) (*model.Member, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	email = strings.ToLower(strings.TrimSpace(email))
	displayName = strings.TrimSpace(displayName)
	role = strings.ToLower(strings.TrimSpace(role))
	if role == "" {
		role = model.MemberRoleMember
	}
	if !model.ValidMemberRole(role) {
		return nil, fmt.Errorf("invalid member role %q", role)
	}
	if email == "" {
		return nil, errors.New("email is required")
	}
	if passwordHash == "" {
		return nil, errors.New("password hash is required")
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	userID := uuid.NewString()
	if _, err := tx.Exec(ctx,
		`INSERT INTO users (id, email, display_name, status, password_hash) VALUES ($1,$2,$3,'active',$4)`,
		userID, email, displayName, passwordHash); err != nil {
		if isUniqueViolation(err) {
			return nil, fmt.Errorf("email already registered")
		}
		return nil, fmt.Errorf("create member user: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO tenant_members (tenant_id, user_id, role, status) VALUES ($1,$2,$3,'active')`,
		scope.TenantID, userID, role); err != nil {
		if isUniqueViolation(err) {
			return nil, fmt.Errorf("user is already a tenant member")
		}
		return nil, fmt.Errorf("create tenant member: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return r.Get(ctx, scope, userID)
}

func (r *MemberAdminRepository) Get(ctx context.Context, scope TenantScope, userID string) (*model.Member, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	id, err := parseUUID("user id", userID)
	if err != nil {
		return nil, ErrNotFound
	}
	var m model.Member
	var lastLogin pgtype.Timestamptz
	err = r.store.pool.QueryRow(ctx,
		`SELECT u.id::text, u.email, u.display_name, tm.role, tm.status, tm.created_at, u.last_login_at
		 FROM tenant_members tm JOIN users u ON u.id = tm.user_id
		 WHERE tm.tenant_id = $1 AND tm.user_id = $2`, scope.TenantID, id).
		Scan(&m.UserID, &m.Email, &m.DisplayName, &m.Role, &m.Status, &m.CreatedAt, &lastLogin)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if lastLogin.Valid {
		t := lastLogin.Time
		m.LastLoginAt = &t
	}
	return &m, nil
}

// Update changes role and/or status for one membership. At least one field is
// required; the caller is responsible for authorization.
func (r *MemberAdminRepository) Update(ctx context.Context, scope TenantScope, userID string, role, status *string) (*model.Member, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	id, err := parseUUID("user id", userID)
	if err != nil {
		return nil, ErrNotFound
	}
	var normalizedRole, normalizedStatus any
	if role != nil {
		value := strings.ToLower(strings.TrimSpace(*role))
		if !model.ValidMemberRole(value) {
			return nil, fmt.Errorf("invalid member role %q", value)
		}
		normalizedRole = value
	}
	if status != nil {
		value := strings.ToLower(strings.TrimSpace(*status))
		if !model.ValidMemberStatus(value) {
			return nil, fmt.Errorf("invalid member status %q", value)
		}
		normalizedStatus = value
	}
	if normalizedRole == nil && normalizedStatus == nil {
		return nil, errors.New("at least one of role or status is required")
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var currentRole string
	if err := tx.QueryRow(ctx,
		`SELECT role FROM tenant_members WHERE tenant_id=$1 AND user_id=$2 FOR UPDATE`,
		scope.TenantID, id).Scan(&currentRole); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	leavesOwner := currentRole == model.MemberRoleOwner &&
		((role != nil && strings.ToLower(strings.TrimSpace(*role)) != model.MemberRoleOwner) ||
			(status != nil && strings.ToLower(strings.TrimSpace(*status)) != model.MemberStatusActive))
	if leavesOwner {
		var owners int
		if err := tx.QueryRow(ctx,
			`SELECT count(*) FROM tenant_members WHERE tenant_id=$1 AND role='owner'`,
			scope.TenantID).Scan(&owners); err != nil {
			return nil, err
		}
		if owners <= 1 {
			return nil, fmt.Errorf("cannot demote or disable the last owner")
		}
	}
	if _, err := tx.Exec(ctx,
		`UPDATE tenant_members SET
		   role = COALESCE($3::text, role),
		   status = COALESCE($4::text, status)
		 WHERE tenant_id = $1 AND user_id = $2`,
		scope.TenantID, id, normalizedRole, normalizedStatus); err != nil {
		return nil, fmt.Errorf("update member: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return r.Get(ctx, scope, id)
}

// Delete removes one tenant membership. Removing the last owner and
// self-removal are rejected by the API layer; the store additionally refuses
// to delete the last owner defensively. If the user has no memberships left
// the account row is removed as well.
func (r *MemberAdminRepository) Delete(ctx context.Context, scope TenantScope, userID string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	id, err := parseUUID("user id", userID)
	if err != nil {
		return ErrNotFound
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var role string
	if err := tx.QueryRow(ctx, `SELECT role FROM tenant_members WHERE tenant_id=$1 AND user_id=$2 FOR UPDATE`, scope.TenantID, id).Scan(&role); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if role == model.MemberRoleOwner {
		var owners int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM tenant_members WHERE tenant_id=$1 AND role='owner'`, scope.TenantID).Scan(&owners); err != nil {
			return err
		}
		if owners <= 1 {
			return fmt.Errorf("cannot remove the last owner")
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM tenant_members WHERE tenant_id=$1 AND user_id=$2`, scope.TenantID, id); err != nil {
		return fmt.Errorf("delete member: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM users u WHERE u.id=$1 AND NOT EXISTS (SELECT 1 FROM tenant_members tm WHERE tm.user_id=u.id)`, id); err != nil {
		return fmt.Errorf("delete orphan user: %w", err)
	}
	return tx.Commit(ctx)
}
