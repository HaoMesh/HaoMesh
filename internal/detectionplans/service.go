// Package detectionplans is the application service for the detection target
// catalog (unlock, region, ip_profile and latency targets). The legacy
// detection_plans table and plan runner are no longer exposed; the node
// inspection center is the supported inspection workflow.
package detectionplans

import (
	"context"

	"haomesh/internal/model"
	"haomesh/internal/tenancy"
)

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
	targets TargetStore
}

func NewService(targets TargetStore) *Service {
	return &Service{targets: targets}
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
