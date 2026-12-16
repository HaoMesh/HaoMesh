package storeadapter

import (
	"context"

	"haomesh/internal/model"
	"haomesh/internal/store"
	"haomesh/internal/tenancy"
	"haomesh/internal/workspace"
)

type SavedQueryAdapter struct{ st *store.Store }

func NewSavedQuery(st *store.Store) *SavedQueryAdapter { return &SavedQueryAdapter{st: st} }

func (a *SavedQueryAdapter) List(ctx context.Context, scope tenancy.Scope) ([]model.SavedQuery, error) {
	return store.NewSavedQueryRepository(a.st).List(ctx, scope)
}
func (a *SavedQueryAdapter) Get(ctx context.Context, scope tenancy.Scope, id string) (*model.SavedQuery, error) {
	return store.NewSavedQueryRepository(a.st).Get(ctx, scope, id)
}

var _ workspace.SavedQueryStore = (*SavedQueryAdapter)(nil)
