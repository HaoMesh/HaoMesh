package storeadapter

import (
	"context"

	"haomesh/internal/poolusage"
	"haomesh/internal/store"
	"haomesh/internal/tenancy"
)

type UsageAdapter struct{ st *store.Store }

func NewUsage(st *store.Store) *UsageAdapter { return &UsageAdapter{st: st} }

func (a *UsageAdapter) GetUsageToday(ctx context.Context, scope tenancy.Scope, poolID string) ([]store.UsageRow, error) {
	return store.NewUsageRepository(a.st).GetUsageToday(ctx, scope, poolID)
}
func (a *UsageAdapter) UsageTodayByPool(ctx context.Context, scope tenancy.Scope) (map[string][]store.UsageRow, error) {
	return store.NewUsageRepository(a.st).UsageTodayByPool(ctx, scope)
}

type ConnectionAdapter struct{ st *store.Store }

func NewConnections(st *store.Store) *ConnectionAdapter { return &ConnectionAdapter{st: st} }

func (a *ConnectionAdapter) ActiveCount(ctx context.Context, scope tenancy.Scope, poolID string) (int64, error) {
	return store.NewConnectionLogRepository(a.st).ActiveCount(ctx, scope, poolID)
}
func (a *ConnectionAdapter) ActiveCountByPool(ctx context.Context, scope tenancy.Scope) (map[string]int64, error) {
	return store.NewConnectionLogRepository(a.st).ActiveCountByPool(ctx, scope)
}
func (a *ConnectionAdapter) ListRecent(ctx context.Context, scope tenancy.Scope, poolID string, limit int) ([]store.ConnectionLog, error) {
	return store.NewConnectionLogRepository(a.st).ListRecent(ctx, scope, poolID, limit)
}

var _ poolusage.UsageStore = (*UsageAdapter)(nil)
var _ poolusage.ConnectionStore = (*ConnectionAdapter)(nil)
