package storeadapter

import (
	"context"

	"nodehub/internal/model"
	"nodehub/internal/pool"
	"nodehub/internal/store"
	"nodehub/internal/tenancy"
)

// PoolAdapter implements the pool record and node-source ports.
type PoolAdapter struct {
	st *store.Store
}

func NewPool(st *store.Store) *PoolAdapter {
	return &PoolAdapter{st: st}
}

func (a *PoolAdapter) PoolNodes(ctx context.Context, scope tenancy.Scope, expression string, maxNodes int, minTrust string) ([]model.ProbeNode, error) {
	return store.NewPoolRepository(a.st).PoolNodes(ctx, scope, expression, maxNodes, minTrust)
}

func (a *PoolAdapter) List(ctx context.Context, scope tenancy.Scope) ([]model.Pool, error) {
	return store.NewPoolRepository(a.st).List(ctx, scope)
}

func (a *PoolAdapter) Create(ctx context.Context, scope tenancy.Scope, in model.CreatePoolInput) (*model.Pool, error) {
	return store.NewPoolRepository(a.st).Create(ctx, scope, in)
}

func (a *PoolAdapter) Get(ctx context.Context, scope tenancy.Scope, id string) (*model.Pool, error) {
	return store.NewPoolRepository(a.st).Get(ctx, scope, id)
}

func (a *PoolAdapter) UpdateSettings(ctx context.Context, scope tenancy.Scope, id string, in model.UpdatePoolSettingsInput) (*model.Pool, error) {
	return store.NewPoolRepository(a.st).UpdateSettings(ctx, scope, id, in)
}

func (a *PoolAdapter) UpdateLimits(ctx context.Context, scope tenancy.Scope, id string, dailyQuotaBytes, rateLimitBPS int64) (*model.Pool, error) {
	return store.NewPoolRepository(a.st).UpdateLimits(ctx, scope, id, dailyQuotaBytes, rateLimitBPS)
}

func (a *PoolAdapter) Delete(ctx context.Context, scope tenancy.Scope, id string) error {
	return store.NewPoolRepository(a.st).Delete(ctx, scope, id)
}

var _ pool.NodeSource = (*PoolAdapter)(nil)
var _ pool.RecordStore = (*PoolAdapter)(nil)
