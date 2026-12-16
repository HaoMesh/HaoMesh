package storeadapter

import (
	"context"

	"nodehub/internal/probes"
	"nodehub/internal/store"
	"nodehub/internal/tenancy"
)

type ProbeAdapter struct{ st *store.Store }

func NewProbes(st *store.Store) *ProbeAdapter { return &ProbeAdapter{st: st} }

func (a *ProbeAdapter) Overview(ctx context.Context, scope tenancy.Scope) (store.ProbeOverview, error) {
	return store.NewProbeRepository(a.st).Overview(ctx, scope)
}
func (a *ProbeAdapter) ListProbeResults(ctx context.Context, scope tenancy.Scope, nodeID string, limit int) ([]store.ProbeResult, error) {
	return store.NewProbeRepository(a.st).ListProbeResults(ctx, scope, nodeID, limit)
}

type BudgetAdapter struct{ st *store.Store }

func NewBudget(st *store.Store) *BudgetAdapter { return &BudgetAdapter{st: st} }

func (a *BudgetAdapter) ListSourceUsage(ctx context.Context, scope tenancy.Scope) ([]store.SourceUsage, error) {
	return store.NewProbeBudgetRepository(a.st).ListSourceUsage(ctx, scope)
}
func (a *BudgetAdapter) Usage(ctx context.Context, scope tenancy.Scope, sourceID string) (int64, int64, error) {
	return store.NewProbeBudgetRepository(a.st).Usage(ctx, scope, sourceID)
}

var _ probes.ProbeStore = (*ProbeAdapter)(nil)
var _ probes.BudgetStore = (*BudgetAdapter)(nil)
