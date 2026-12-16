package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nodehub/internal/model"
	"nodehub/internal/tenancy"
)

// TenantScope is the only way to address tenant-owned data. It is an alias of
// the neutral tenancy scope so engines and adapters do not import store just
// for the type. The ID must come from the authenticated request context, never
// from a request body.
type TenantScope = tenancy.Scope

// Tenant is the neutral DTO (see internal/model).
type Tenant = model.Tenant

type TenantRepository struct {
	store *Store
}

func NewTenantRepository(s *Store) *TenantRepository {
	return &TenantRepository{store: s}
}

func (r *TenantRepository) EnsureDefault(ctx context.Context, t Tenant) error {
	if t.Status == "" {
		t.Status = "active"
	}
	_, err := r.store.pool.Exec(ctx,
		`INSERT INTO tenants (id, name, slug, status)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (id) DO NOTHING`,
		t.ID, t.Name, t.Slug, t.Status)
	return err
}

func (r *TenantRepository) Get(ctx context.Context, scope TenantScope) (*Tenant, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	var t Tenant
	err := r.store.pool.QueryRow(ctx,
		`SELECT id::text, name, slug, status, created_at, updated_at
		 FROM tenants WHERE id = $1`, scope.TenantID).
		Scan(&t.ID, &t.Name, &t.Slug, &t.Status, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// Delete removes a tenant and all tenant-owned rows through FK cascades. It is
// used by admin tooling and integration-test cleanup.
func (r *TenantRepository) Delete(ctx context.Context, scope TenantScope) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	_, err := r.store.pool.Exec(ctx, `DELETE FROM tenants WHERE id=$1`, scope.TenantID)
	return err
}

// ListActive returns active tenants for platform workers. This is a
// platform-scoped operation, not a tenant repository query.
func (r *TenantRepository) ListActive(ctx context.Context) ([]Tenant, error) {
	rows, err := r.store.pool.Query(ctx,
		`SELECT id::text, name, slug, status, created_at, updated_at
		 FROM tenants WHERE status = 'active' ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Tenant
	for rows.Next() {
		var t Tenant
		if err := rows.Scan(&t.ID, &t.Name, &t.Slug, &t.Status, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

type Member struct {
	TenantID  string
	UserID    string
	Role      string
	Status    string
	CreatedAt time.Time
}

type MemberRepository struct {
	store *Store
}

func NewMemberRepository(s *Store) *MemberRepository {
	return &MemberRepository{store: s}
}

func (r *MemberRepository) Add(ctx context.Context, m Member) error {
	if err := (TenantScope{TenantID: m.TenantID}).Validate(); err != nil {
		return err
	}
	if _, err := uuid.Parse(m.UserID); err != nil {
		return fmt.Errorf("invalid user id: %w", err)
	}
	if m.Role == "" {
		m.Role = "member"
	}
	if m.Status == "" {
		m.Status = "active"
	}
	_, err := r.store.pool.Exec(ctx,
		`INSERT INTO tenant_members (tenant_id, user_id, role, status)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (tenant_id, user_id) DO UPDATE
		 SET role = EXCLUDED.role, status = EXCLUDED.status`,
		m.TenantID, m.UserID, m.Role, m.Status)
	return err
}

// Get scopes both tenant_id and user_id. Asking for a user that belongs to a
// different tenant returns ErrNotFound, never another tenant's row.
func (r *MemberRepository) Get(ctx context.Context, scope TenantScope, userID string) (*Member, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(userID); err != nil {
		return nil, fmt.Errorf("invalid user id: %w", err)
	}
	var m Member
	err := r.store.pool.QueryRow(ctx,
		`SELECT tenant_id::text, user_id::text, role, status, created_at
		 FROM tenant_members
		 WHERE tenant_id = $1 AND user_id = $2`,
		scope.TenantID, userID).
		Scan(&m.TenantID, &m.UserID, &m.Role, &m.Status, &m.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *MemberRepository) List(ctx context.Context, scope TenantScope) ([]Member, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT tenant_id::text, user_id::text, role, status, created_at
		 FROM tenant_members
		 WHERE tenant_id = $1
		 ORDER BY user_id`, scope.TenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Member
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.TenantID, &m.UserID, &m.Role, &m.Status, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
