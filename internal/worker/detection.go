package worker

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"nodehub/internal/config"
	"nodehub/internal/detectionplans"
	"nodehub/internal/engine/detection"
	"nodehub/internal/model"
	"nodehub/internal/tenancy"
)

// DetectionScheduler executes due detection plans. It is deliberately
// single-process: an in-process mutex prevents overlapping runs, while the
// database advances next_run_at before work starts so a slow run cannot be
// picked up again on the next tick.
type DetectionScheduler struct {
	cfg      config.Config
	tenants  TenantStore
	plans    *detectionplans.Service
	runner   *detection.Runner
	resolver detection.NodeResolver
	sink     detection.ResultSink
	logger   *slog.Logger
	mu       sync.Mutex
}

func NewDetectionScheduler(cfg config.Config, tenants TenantStore, plans *detectionplans.Service,
	runner *detection.Runner, resolver detection.NodeResolver, sink detection.ResultSink, logger *slog.Logger,
) *DetectionScheduler {
	return &DetectionScheduler{
		cfg: cfg, tenants: tenants, plans: plans, runner: runner,
		resolver: resolver, sink: sink, logger: logger,
	}
}

// Run blocks until ctx is cancelled, executing due plans on each tick. Plans
// are never run by `cmd/worker -once`; that mode is for the probe runner only.
func (s *DetectionScheduler) Run(ctx context.Context) {
	interval := s.cfg.DetectionPollInterval
	if interval <= 0 {
		interval = 30 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.RunOnce(ctx)
		}
	}
}

// RunOnce executes one scheduler pass across all active tenants. The mutex is
// the single-flight guard; a second caller returns immediately.
func (s *DetectionScheduler) RunOnce(ctx context.Context) {
	if !s.mu.TryLock() {
		if s.logger != nil {
			s.logger.Debug("detection scheduler already running")
		}
		return
	}
	defer s.mu.Unlock()

	tenants, err := s.tenants.ListActive(ctx)
	if err != nil {
		s.logError("list detection tenants", err, "")
		return
	}
	for _, tenant := range tenants {
		if err := ctx.Err(); err != nil {
			return
		}
		s.runTenant(ctx, tenancy.Scope{TenantID: tenant.ID})
	}
}

func (s *DetectionScheduler) runTenant(ctx context.Context, scope tenancy.Scope) {
	plans, err := s.plans.ListDue(ctx, scope, time.Now().UTC(), 100)
	if err != nil {
		s.logError("list due detection plans", err, scope.TenantID)
		return
	}
	for i := range plans {
		if err := ctx.Err(); err != nil {
			return
		}
		plan := &plans[i]
		started, err := s.plans.CreatePlanRun(ctx, scope, plan.ID)
		if err != nil {
			if !errors.Is(err, model.ErrNotFound) {
				s.logError("start detection plan", err, scope.TenantID)
			}
			continue
		}
		observations, err := s.runner.RunPlan(ctx, scope,
			toDetectionPlan(started), s.resolver, s.sink)
		if err != nil && s.logger != nil {
			s.logger.Error("run detection plan", "tenant_id", scope.TenantID,
				"plan_id", started.ID, "error", err)
		} else if s.logger != nil {
			s.logger.Info("detection plan complete", "tenant_id", scope.TenantID,
				"plan_id", started.ID, "observations", len(observations))
		}
	}
}

func toDetectionPlan(plan *model.DetectionPlan) detection.Plan {
	if plan == nil {
		return detection.Plan{}
	}
	targets := make([]detection.Target, 0, len(plan.Targets))
	for _, target := range plan.Targets {
		targets = append(targets, detection.Target{
			Name: target.Name, URL: target.URL, ExpectMarker: target.ExpectMarker,
		})
	}
	return detection.Plan{ID: plan.ID, ScopeExpression: plan.ScopeExpression, Targets: targets}
}

func (s *DetectionScheduler) logError(message string, err error, tenantID string) {
	if s.logger == nil {
		return
	}
	s.logger.Error(message, "error", err, "tenant_id", tenantID)
}

// NextRunAt calculates the next scheduled time. It is a pure helper used by
// tests and by the repository when a plan run is started.
func NextRunAt(now time.Time, intervalSec int) time.Time {
	if intervalSec < detection.MinIntervalSec {
		intervalSec = detection.MinIntervalSec
	}
	return now.UTC().Add(time.Duration(intervalSec) * time.Second)
}
