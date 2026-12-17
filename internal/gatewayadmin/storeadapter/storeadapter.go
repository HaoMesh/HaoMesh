package storeadapter

import (
	"context"

	"haomesh/internal/gatewayadmin"
	"haomesh/internal/store"
	"haomesh/internal/tenancy"
)

type Adapter struct{ st *store.Store }

func New(st *store.Store) *Adapter { return &Adapter{st: st} }

func (a *Adapter) CreateConfigVersion(ctx context.Context, scope tenancy.Scope, in store.CreateConfigVersionInput) (*store.ConfigVersion, error) {
	return store.NewGatewayRepository(a.st).CreateConfigVersion(ctx, scope, in)
}
func (a *Adapter) GetConfigVersion(ctx context.Context, scope tenancy.Scope, id string) (*store.ConfigVersion, error) {
	return store.NewGatewayRepository(a.st).GetConfigVersion(ctx, scope, id)
}
func (a *Adapter) RollbackCandidate(ctx context.Context, scope tenancy.Scope, resourceType, resourceID, engine string) (*store.ConfigVersion, error) {
	return store.NewGatewayRepository(a.st).RollbackCandidate(ctx, scope, resourceType, resourceID, engine)
}
func (a *Adapter) GetRuntimeBinding(ctx context.Context, scope tenancy.Scope, resourceType, resourceID, runtimeType string) (*store.RuntimeBinding, error) {
	return store.NewGatewayRepository(a.st).GetRuntimeBinding(ctx, scope, resourceType, resourceID, runtimeType)
}
func (a *Adapter) RequestRuntimeAction(ctx context.Context, scope tenancy.Scope, resourceType, resourceID, action, versionID string) (*store.RuntimeBinding, error) {
	return store.NewGatewayRepository(a.st).RequestRuntimeAction(ctx, scope, resourceType, resourceID, action, versionID)
}
func (a *Adapter) ListRuntimeBindingsByResource(ctx context.Context, scope tenancy.Scope, resourceType, runtimeType string) (map[string]store.RuntimeBinding, error) {
	return store.NewGatewayRepository(a.st).ListRuntimeBindingsByResource(ctx, scope, resourceType, runtimeType)
}
func (a *Adapter) ApplyRuntimePlan(ctx context.Context, scope tenancy.Scope, inputs []store.RuntimePlanInput) ([]store.RuntimePlanResult, error) {
	return store.NewGatewayRepository(a.st).ApplyRuntimePlan(ctx, scope, inputs)
}
func (a *Adapter) DeleteResourceState(ctx context.Context, scope tenancy.Scope, resourceType, resourceID string) error {
	return store.NewGatewayRepository(a.st).DeleteResourceState(ctx, scope, resourceType, resourceID)
}
func (a *Adapter) ListRuntimeEvents(ctx context.Context, scope tenancy.Scope, resourceType, resourceID string, limit int) ([]store.RuntimeEvent, error) {
	return store.NewGatewayRepository(a.st).ListRuntimeEvents(ctx, scope, resourceType, resourceID, limit)
}

var _ gatewayadmin.Repository = (*Adapter)(nil)
