// Package poolusage is the application service for pool usage and connections.
package poolusage

import (
	"context"

	"haomesh/internal/model"
	"haomesh/internal/tenancy"
)

type UsageStore interface {
	GetUsageToday(ctx context.Context, scope tenancy.Scope, poolID string) ([]model.UsageRow, error)
	UsageTodayByPool(ctx context.Context, scope tenancy.Scope) (map[string][]model.UsageRow, error)
}

type ConnectionStore interface {
	ActiveCount(ctx context.Context, scope tenancy.Scope, poolID string) (int64, error)
	ActiveCountByPool(ctx context.Context, scope tenancy.Scope) (map[string]int64, error)
	ListRecent(ctx context.Context, scope tenancy.Scope, poolID string, limit int) ([]model.ConnectionLog, error)
}

type Service struct {
	usage       UsageStore
	connections ConnectionStore
}

func NewService(usage UsageStore, connections ConnectionStore) *Service {
	return &Service{usage: usage, connections: connections}
}

func (s *Service) UsageToday(ctx context.Context, scope tenancy.Scope, poolID string) ([]model.UsageRow, error) {
	return s.usage.GetUsageToday(ctx, scope, poolID)
}
func (s *Service) ActiveConnections(ctx context.Context, scope tenancy.Scope, poolID string) (int64, error) {
	return s.connections.ActiveCount(ctx, scope, poolID)
}

// UsageTodayByPool returns today's ledger rows for every pool in one query.
func (s *Service) UsageTodayByPool(ctx context.Context, scope tenancy.Scope) (map[string][]model.UsageRow, error) {
	return s.usage.UsageTodayByPool(ctx, scope)
}

// ActiveConnectionsByPool returns open-connection counts for every pool in one query.
func (s *Service) ActiveConnectionsByPool(ctx context.Context, scope tenancy.Scope) (map[string]int64, error) {
	return s.connections.ActiveCountByPool(ctx, scope)
}
func (s *Service) RecentConnections(ctx context.Context, scope tenancy.Scope, poolID string, limit int) ([]model.ConnectionLog, error) {
	return s.connections.ListRecent(ctx, scope, poolID, limit)
}
