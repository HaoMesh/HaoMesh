// Package probes is the application service for probe results and budgets.
package probes

import (
	"context"

	"nodehub/internal/model"
	"nodehub/internal/tenancy"
)

type ProbeStore interface {
	Overview(ctx context.Context, scope tenancy.Scope) (model.ProbeOverview, error)
	ListProbeResults(ctx context.Context, scope tenancy.Scope, nodeID string, limit int) ([]model.ProbeResult, error)
}

type BudgetStore interface {
	ListSourceUsage(ctx context.Context, scope tenancy.Scope) ([]model.SourceUsage, error)
	Usage(ctx context.Context, scope tenancy.Scope, sourceID string) (sourceBytes, globalBytes int64, err error)
}

type Service struct {
	probes ProbeStore
	budget BudgetStore
}

func NewService(probes ProbeStore, budget BudgetStore) *Service {
	return &Service{probes: probes, budget: budget}
}

func (s *Service) Overview(ctx context.Context, scope tenancy.Scope) (model.ProbeOverview, error) {
	return s.probes.Overview(ctx, scope)
}
func (s *Service) ListResults(ctx context.Context, scope tenancy.Scope, nodeID string, limit int) ([]model.ProbeResult, error) {
	return s.probes.ListProbeResults(ctx, scope, nodeID, limit)
}
func (s *Service) SourceUsage(ctx context.Context, scope tenancy.Scope) ([]model.SourceUsage, error) {
	return s.budget.ListSourceUsage(ctx, scope)
}
func (s *Service) Usage(ctx context.Context, scope tenancy.Scope, sourceID string) (int64, int64, error) {
	return s.budget.Usage(ctx, scope, sourceID)
}
