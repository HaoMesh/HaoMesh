package storeadapter

import (
	"context"

	"haomesh/internal/detectionplans"
	"haomesh/internal/store"
	"haomesh/internal/tenancy"
)

type TargetAdapter struct{ st *store.Store }

func NewTargets(st *store.Store) *TargetAdapter { return &TargetAdapter{st: st} }

func (a *TargetAdapter) EffectiveByCategory(ctx context.Context, scope tenancy.Scope) (map[string][]store.DetectionTargetConfig, map[string]bool, error) {
	return store.NewDetectionTargetRepository(a.st).EffectiveByCategory(ctx, scope)
}
func (a *TargetAdapter) Create(ctx context.Context, scope tenancy.Scope, in store.CreateDetectionTargetInput) (store.DetectionTargetConfig, error) {
	return store.NewDetectionTargetRepository(a.st).Create(ctx, scope, in)
}
func (a *TargetAdapter) Update(ctx context.Context, scope tenancy.Scope, id string, in store.UpdateDetectionTargetInput) (store.DetectionTargetConfig, error) {
	return store.NewDetectionTargetRepository(a.st).Update(ctx, scope, id, in)
}
func (a *TargetAdapter) Delete(ctx context.Context, scope tenancy.Scope, id string) error {
	return store.NewDetectionTargetRepository(a.st).Delete(ctx, scope, id)
}
func (a *TargetAdapter) ResetCategory(ctx context.Context, scope tenancy.Scope, category string) error {
	return store.NewDetectionTargetRepository(a.st).ResetCategory(ctx, scope, category)
}
func (a *TargetAdapter) UpsertByCategoryName(ctx context.Context, scope tenancy.Scope, in store.CreateDetectionTargetInput) (store.DetectionTargetConfig, bool, error) {
	return store.NewDetectionTargetRepository(a.st).UpsertByCategoryName(ctx, scope, in)
}
func (a *TargetAdapter) ListCustom(ctx context.Context, scope tenancy.Scope) ([]store.DetectionTargetConfig, error) {
	return store.NewDetectionTargetRepository(a.st).ListCustom(ctx, scope)
}

var _ detectionplans.TargetStore = (*TargetAdapter)(nil)
