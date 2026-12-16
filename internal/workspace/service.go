// Package workspace manages saved queries and node-list views.
package workspace

import (
	"context"

	"haomesh/internal/model"
	"haomesh/internal/tenancy"
)

type SavedQueryStore interface {
	List(ctx context.Context, scope tenancy.Scope) ([]model.SavedQuery, error)
	Get(ctx context.Context, scope tenancy.Scope, id string) (*model.SavedQuery, error)
}

type Service struct {
	queries SavedQueryStore
}

func NewService(queries SavedQueryStore) *Service {
	return &Service{queries: queries}
}

func (s *Service) ListQueries(ctx context.Context, scope tenancy.Scope) ([]model.SavedQuery, error) {
	return s.queries.List(ctx, scope)
}
func (s *Service) GetQuery(ctx context.Context, scope tenancy.Scope, id string) (*model.SavedQuery, error) {
	return s.queries.Get(ctx, scope, id)
}
