package worker

import (
	"context"
	"time"

	"nodehub/internal/model"
	"nodehub/internal/tenancy"
)

type TenantStore interface {
	ListActive(ctx context.Context) ([]model.Tenant, error)
}

type ProbeStore interface {
	EnsureSchedules(ctx context.Context, scope tenancy.Scope, max int) (int, error)
	ClaimDue(ctx context.Context, scope tenancy.Scope, limit int, lease time.Duration) ([]model.ProbeTarget, error)
	DeleteSchedule(ctx context.Context, scope tenancy.Scope, nodeID string) error
	CompleteSchedule(ctx context.Context, scope tenancy.Scope, nodeID string, nextAt time.Time, state string, consecutiveFailures int) error
	RecordProbeResult(ctx context.Context, scope tenancy.Scope, res model.ProbeResult) error
	ProbeNodes(ctx context.Context, scope tenancy.Scope, ids []string) ([]model.ProbeNode, error)
	ProbeWindowStats(ctx context.Context, scope tenancy.Scope, nodeID string, now time.Time) (model.ProbeWindowStats, error)
	UpdateNodeScore(ctx context.Context, scope tenancy.Scope, nodeID string, score float64, at time.Time) error
	UpdateNodeTier(ctx context.Context, scope tenancy.Scope, nodeID, toTier, reason string, at time.Time) (bool, error)
}

type BudgetStore interface {
	Reserve(ctx context.Context, scope tenancy.Scope, sourceID string, bytes, sourceLimit, globalLimit int64) (bool, error)
}

type TagStore interface {
	ApplyProbeTagsForNodes(ctx context.Context, scope tenancy.Scope, nodeIDs []string) error
}

type Store interface {
	TenantStore
	ProbeStore
	BudgetStore
	TagStore
}
