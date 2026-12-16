// Package storeadapter implements worker scheduling/probe ports on PostgreSQL.
package storeadapter

import (
	"context"
	"time"

	"nodehub/internal/store"
	"nodehub/internal/tenancy"
	"nodehub/internal/worker"
)

type Adapter struct{ st *store.Store }

func New(st *store.Store) *Adapter { return &Adapter{st: st} }

func (a *Adapter) ListActive(ctx context.Context) ([]store.Tenant, error) {
	return store.NewTenantRepository(a.st).ListActive(ctx)
}
func (a *Adapter) EnsureSchedules(ctx context.Context, scope tenancy.Scope, max int) (int, error) {
	return store.NewProbeRepository(a.st).EnsureSchedules(ctx, scope, max)
}
func (a *Adapter) ClaimDue(ctx context.Context, scope tenancy.Scope, limit int, lease time.Duration) ([]store.ProbeTarget, error) {
	return store.NewProbeRepository(a.st).ClaimDue(ctx, scope, limit, lease)
}
func (a *Adapter) DeleteSchedule(ctx context.Context, scope tenancy.Scope, nodeID string) error {
	return store.NewProbeRepository(a.st).DeleteSchedule(ctx, scope, nodeID)
}
func (a *Adapter) CompleteSchedule(ctx context.Context, scope tenancy.Scope, nodeID string, nextAt time.Time, state string, consecutiveFailures int) error {
	return store.NewProbeRepository(a.st).CompleteSchedule(ctx, scope, nodeID, nextAt, state, consecutiveFailures)
}
func (a *Adapter) RecordProbeResult(ctx context.Context, scope tenancy.Scope, res store.ProbeResult) error {
	return store.NewProbeRepository(a.st).RecordProbeResult(ctx, scope, res)
}
func (a *Adapter) ProbeNodes(ctx context.Context, scope tenancy.Scope, ids []string) ([]store.ProbeNode, error) {
	return store.NewProbeRepository(a.st).ProbeNodes(ctx, scope, ids)
}
func (a *Adapter) ProbeWindowStats(ctx context.Context, scope tenancy.Scope, nodeID string, now time.Time) (store.ProbeWindowStats, error) {
	return store.NewProbeRepository(a.st).ProbeWindowStats(ctx, scope, nodeID, now)
}
func (a *Adapter) UpdateNodeScore(ctx context.Context, scope tenancy.Scope, nodeID string, score float64, at time.Time) error {
	return store.NewProbeRepository(a.st).UpdateNodeScore(ctx, scope, nodeID, score, at)
}
func (a *Adapter) UpdateNodeTier(ctx context.Context, scope tenancy.Scope, nodeID, toTier, reason string, at time.Time) (bool, error) {
	return store.NewProbeRepository(a.st).UpdateNodeTier(ctx, scope, nodeID, toTier, reason, at)
}
func (a *Adapter) Reserve(ctx context.Context, scope tenancy.Scope, sourceID string, bytes, sourceLimit, globalLimit int64) (bool, error) {
	return store.NewProbeBudgetRepository(a.st).Reserve(ctx, scope, sourceID, bytes, sourceLimit, globalLimit)
}
func (a *Adapter) ApplyProbeTagsForNodes(ctx context.Context, scope tenancy.Scope, nodeIDs []string) error {
	return store.NewTagRepository(a.st).ApplyProbeTagsForNodes(ctx, scope, nodeIDs)
}

var _ worker.Store = (*Adapter)(nil)
