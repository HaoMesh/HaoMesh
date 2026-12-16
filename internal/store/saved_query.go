package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nodehub/internal/model"

	"nodehub/internal/query"
)

// SavedQuery is the neutral DTO (see internal/model).
type SavedQuery = model.SavedQuery

type SavedQueryRepository struct {
	store *Store
}

func NewSavedQueryRepository(s *Store) *SavedQueryRepository {
	return &SavedQueryRepository{store: s}
}

func (r *SavedQueryRepository) Create(ctx context.Context, scope TenantScope, name, expression string) (*SavedQuery, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	expression = strings.TrimSpace(expression)
	if name == "" {
		return nil, fmt.Errorf("saved query name is required")
	}
	if expression == "" {
		return nil, fmt.Errorf("saved query expression is required")
	}
	if _, _, err := query.Build(expression, 2); err != nil {
		return nil, fmt.Errorf("invalid query expression: %w", err)
	}
	q := SavedQuery{
		ID:         uuid.NewString(),
		TenantID:   scope.TenantID,
		Name:       name,
		Expression: expression,
	}
	err := r.store.pool.QueryRow(ctx,
		`INSERT INTO saved_queries (id, tenant_id, name, expression)
		 VALUES ($1,$2,$3,$4) RETURNING created_at, updated_at`,
		q.ID, q.TenantID, q.Name, q.Expression).Scan(&q.CreatedAt, &q.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &q, nil
}

func (r *SavedQueryRepository) List(ctx context.Context, scope TenantScope) ([]SavedQuery, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT id::text, tenant_id::text, name, expression, created_at, updated_at
		 FROM saved_queries WHERE tenant_id=$1 ORDER BY created_at DESC`, scope.TenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []SavedQuery
	for rows.Next() {
		var q SavedQuery
		if err := rows.Scan(&q.ID, &q.TenantID, &q.Name, &q.Expression, &q.CreatedAt, &q.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

func (r *SavedQueryRepository) Delete(ctx context.Context, scope TenantScope, id string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if _, err := uuid.Parse(id); err != nil {
		return fmt.Errorf("invalid saved query id: %w", err)
	}
	tag, err := r.store.pool.Exec(ctx,
		`DELETE FROM saved_queries WHERE tenant_id=$1 AND id=$2`, scope.TenantID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *SavedQueryRepository) Get(ctx context.Context, scope TenantScope, id string) (*SavedQuery, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, fmt.Errorf("invalid saved query id: %w", err)
	}
	var q SavedQuery
	err := r.store.pool.QueryRow(ctx,
		`SELECT id::text, tenant_id::text, name, expression, created_at, updated_at
		 FROM saved_queries WHERE tenant_id=$1 AND id=$2`, scope.TenantID, id).
		Scan(&q.ID, &q.TenantID, &q.Name, &q.Expression, &q.CreatedAt, &q.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &q, nil
}
