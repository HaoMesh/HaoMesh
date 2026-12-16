package storeadapter

import (
	"context"

	"haomesh/internal/chain"
	"haomesh/internal/model"
	"haomesh/internal/store"
	"haomesh/internal/tenancy"
)

// ChainAdapter implements chain records and node/probe resolution ports.
type ChainAdapter struct {
	st *store.Store
}

func NewChain(st *store.Store) *ChainAdapter {
	return &ChainAdapter{st: st}
}

func (a *ChainAdapter) ResolveNode(ctx context.Context, scope tenancy.Scope, expression string) (*model.ProbeNode, error) {
	return store.NewChainRepository(a.st).ResolveNode(ctx, scope, expression)
}

func (a *ChainAdapter) ListProbeResults(ctx context.Context, scope tenancy.Scope, nodeID string, limit int) ([]model.ProbeResult, error) {
	return store.NewProbeRepository(a.st).ListProbeResults(ctx, scope, nodeID, limit)
}

func (a *ChainAdapter) List(ctx context.Context, scope tenancy.Scope) ([]model.Chain, error) {
	return store.NewChainRepository(a.st).List(ctx, scope)
}

func (a *ChainAdapter) Create(ctx context.Context, scope tenancy.Scope, in model.CreateChainInput) (*model.Chain, error) {
	return store.NewChainRepository(a.st).Create(ctx, scope, in)
}

func (a *ChainAdapter) Get(ctx context.Context, scope tenancy.Scope, id string) (*model.Chain, error) {
	return store.NewChainRepository(a.st).Get(ctx, scope, id)
}

func (a *ChainAdapter) Update(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateChainInput) (*model.Chain, error) {
	return store.NewChainRepository(a.st).Update(ctx, scope, id, in)
}

func (a *ChainAdapter) Delete(ctx context.Context, scope tenancy.Scope, id string) error {
	return store.NewChainRepository(a.st).Delete(ctx, scope, id)
}

func (a *ChainAdapter) LatestProbe(ctx context.Context, scope tenancy.Scope, chainID string) (*model.ChainProbeRequest, error) {
	return store.NewChainProbeRepository(a.st).LatestForChain(ctx, scope, chainID)
}

func (a *ChainAdapter) CreateProbe(ctx context.Context, scope tenancy.Scope, chainID, testURL string) (*model.ChainProbeRequest, error) {
	return store.NewChainProbeRepository(a.st).Create(ctx, scope, chainID, testURL)
}

var _ chain.NodeResolver = (*ChainAdapter)(nil)
var _ chain.RecordStore = (*ChainAdapter)(nil)
