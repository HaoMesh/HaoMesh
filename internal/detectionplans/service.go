// Package detectionplans is the application service for detection plans and targets.
package detectionplans

import (
	"context"
	"time"

	"nodehub/internal/model"
	"nodehub/internal/tenancy"
)

type PlanStore interface {
	List(ctx context.Context, scope tenancy.Scope) ([]model.DetectionPlan, error)
	CreatePlanRun(ctx context.Context, scope tenancy.Scope, id string) (*model.DetectionPlan, error)
	ListNodeResults(ctx context.Context, scope tenancy.Scope, nodeID string) ([]model.NodeDetectionResult, error)
	ListPlansForNode(ctx context.Context, scope tenancy.Scope, nodeID string) ([]model.NodeDetectionPlanStatus, error)
	ListDue(ctx context.Context, scope tenancy.Scope, now time.Time, limit int) ([]model.DetectionPlan, error)
}

type TargetStore interface {
	EffectiveByCategory(ctx context.Context, scope tenancy.Scope) (map[string][]model.DetectionTargetConfig, map[string]bool, error)
	Create(ctx context.Context, scope tenancy.Scope, in model.CreateDetectionTargetInput) (model.DetectionTargetConfig, error)
	Update(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateDetectionTargetInput) (model.DetectionTargetConfig, error)
	Delete(ctx context.Context, scope tenancy.Scope, id string) error
	ResetCategory(ctx context.Context, scope tenancy.Scope, category string) error
	UpsertByCategoryName(ctx context.Context, scope tenancy.Scope, in model.CreateDetectionTargetInput) (model.DetectionTargetConfig, bool, error)
	ListCustom(ctx context.Context, scope tenancy.Scope) ([]model.DetectionTargetConfig, error)
}

type Service struct {
	plans   PlanStore
	targets TargetStore
}

func NewService(plans PlanStore, targets TargetStore) *Service {
	return &Service{plans: plans, targets: targets}
}

func (s *Service) ListPlans(ctx context.Context, scope tenancy.Scope) ([]model.DetectionPlan, error) {
	return s.plans.List(ctx, scope)
}
func (s *Service) CreatePlanRun(ctx context.Context, scope tenancy.Scope, id string) (*model.DetectionPlan, error) {
	return s.plans.CreatePlanRun(ctx, scope, id)
}
func (s *Service) ListNodeResults(ctx context.Context, scope tenancy.Scope, nodeID string) ([]model.NodeDetectionResult, error) {
	return s.plans.ListNodeResults(ctx, scope, nodeID)
}
func (s *Service) ListPlansForNode(ctx context.Context, scope tenancy.Scope, nodeID string) ([]model.NodeDetectionPlanStatus, error) {
	return s.plans.ListPlansForNode(ctx, scope, nodeID)
}
func (s *Service) ListDue(ctx context.Context, scope tenancy.Scope, now time.Time, limit int) ([]model.DetectionPlan, error) {
	return s.plans.ListDue(ctx, scope, now, limit)
}

func (s *Service) EffectiveTargets(ctx context.Context, scope tenancy.Scope) (map[string][]model.DetectionTargetConfig, map[string]bool, error) {
	return s.targets.EffectiveByCategory(ctx, scope)
}
func (s *Service) CreateTarget(ctx context.Context, scope tenancy.Scope, in model.CreateDetectionTargetInput) (model.DetectionTargetConfig, error) {
	return s.targets.Create(ctx, scope, in)
}
func (s *Service) UpdateTarget(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateDetectionTargetInput) (model.DetectionTargetConfig, error) {
	return s.targets.Update(ctx, scope, id, in)
}
func (s *Service) DeleteTarget(ctx context.Context, scope tenancy.Scope, id string) error {
	return s.targets.Delete(ctx, scope, id)
}
func (s *Service) ResetTargetCategory(ctx context.Context, scope tenancy.Scope, category string) error {
	return s.targets.ResetCategory(ctx, scope, category)
}
func (s *Service) UpsertTargetByCategoryName(ctx context.Context, scope tenancy.Scope, in model.CreateDetectionTargetInput) (model.DetectionTargetConfig, bool, error) {
	return s.targets.UpsertByCategoryName(ctx, scope, in)
}
func (s *Service) ListCustomTargets(ctx context.Context, scope tenancy.Scope) ([]model.DetectionTargetConfig, error) {
	return s.targets.ListCustom(ctx, scope)
}
