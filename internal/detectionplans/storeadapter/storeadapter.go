package storeadapter

import (
	"context"
	"time"

	"nodehub/internal/detectionplans"
	"nodehub/internal/store"
	"nodehub/internal/tenancy"
)

type PlanAdapter struct{ st *store.Store }

func NewPlans(st *store.Store) *PlanAdapter { return &PlanAdapter{st: st} }

func (a *PlanAdapter) List(ctx context.Context, scope tenancy.Scope) ([]store.DetectionPlan, error) {
	return store.NewDetectionPlanRepository(a.st).List(ctx, scope)
}
func (a *PlanAdapter) CreatePlanRun(ctx context.Context, scope tenancy.Scope, id string) (*store.DetectionPlan, error) {
	return store.NewDetectionPlanRepository(a.st).CreatePlanRun(ctx, scope, id)
}
func (a *PlanAdapter) ListNodeResults(ctx context.Context, scope tenancy.Scope, nodeID string) ([]store.NodeDetectionResult, error) {
	return store.NewDetectionPlanRepository(a.st).ListNodeResults(ctx, scope, nodeID)
}
func (a *PlanAdapter) ListPlansForNode(ctx context.Context, scope tenancy.Scope, nodeID string) ([]store.NodeDetectionPlanStatus, error) {
	return store.NewDetectionPlanRepository(a.st).ListPlansForNode(ctx, scope, nodeID)
}
func (a *PlanAdapter) ListDue(ctx context.Context, scope tenancy.Scope, now time.Time, limit int) ([]store.DetectionPlan, error) {
	return store.NewDetectionPlanRepository(a.st).ListDue(ctx, scope, now, limit)
}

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

var _ detectionplans.PlanStore = (*PlanAdapter)(nil)
var _ detectionplans.TargetStore = (*TargetAdapter)(nil)
