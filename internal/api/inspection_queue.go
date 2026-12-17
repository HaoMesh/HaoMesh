package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"haomesh/internal/config"
	"haomesh/internal/inspectioncenter"
	"haomesh/internal/model"
	"haomesh/internal/rules"
	rulesstore "haomesh/internal/rules/storeadapter"
	"haomesh/internal/store"
	"haomesh/internal/tenancy"
)

// InspectionQueue runs the durable inspection_job_items queue inside the API
// process. It is the only executor for node inspections.
//
// Two loops share one process context:
//   - items every 2s: reclaim stale running items, then claim queued items up
//     to the global INSPECTION_CONCURRENCY semaphore;
//   - schedules every 30s: create a job for each due schedule and advance it.
type InspectionQueue struct {
	cfg      config.Config
	store    *store.Store
	center   *inspectioncenter.Service
	ruleSvc  *rules.Service
	logger   *slog.Logger
	exec     *inspectionExecutor
	sem      chan struct{}
	itemTick time.Duration
	dueTick  time.Duration
	// tenantID restricts both loops to one tenant. It is empty in production;
	// integration tests set it so parallel package test runs cannot claim each
	// other's jobs.
	tenantID string
	// disableCooldown skips the inter-node sleep on paid sources in unit tests.
	disableCooldown bool
	paidMu          sync.Mutex
	paidSourceSems  map[string]chan struct{}
	freeMu          sync.Mutex
	freeTenantSems  map[string]chan struct{}
	wg              sync.WaitGroup
	taggedMu        sync.Mutex
	taggedJobs      map[string]time.Time
}

// StartInspectionQueue builds and starts the queue. The caller owns ctx (the
// API's signal context); cancelling it stops both loops.
func StartInspectionQueue(ctx context.Context, cfg config.Config, st *store.Store, logger *slog.Logger) *InspectionQueue {
	q := newInspectionQueue(cfg, st, logger)
	q.start(ctx)
	return q
}

func newInspectionQueue(cfg config.Config, st *store.Store, logger *slog.Logger) *InspectionQueue {
	if cfg.InspectionConcurrency <= 0 {
		cfg.InspectionConcurrency = 32
	}
	if cfg.InspectionStale <= 0 {
		cfg.InspectionStale = model.DefaultInspectionStaleAfter
	}
	if cfg.InspectionExecTimeout <= 0 {
		cfg.InspectionExecTimeout = 10 * time.Minute
	}
	if logger == nil {
		logger = slog.Default()
	}
	q := &InspectionQueue{
		cfg:            cfg,
		store:          st,
		center:         newInspectionCenterService(st),
		logger:         logger,
		exec:           newInspectionExecutor(cfg, st, logger),
		sem:            make(chan struct{}, cfg.InspectionConcurrency),
		itemTick:       2 * time.Second,
		dueTick:        30 * time.Second,
		paidSourceSems: make(map[string]chan struct{}),
		freeTenantSems: make(map[string]chan struct{}),
	}
	if st != nil {
		q.ruleSvc = rules.NewService(rulesstore.New(st))
		q.taggedJobs = make(map[string]time.Time)
	}
	return q
}

// tenantSem returns the per-tenant concurrency gate. Nodes are not classified
// by source any more, so a single gate covers the whole tenant.
func (q *InspectionQueue) tenantSem(tenantID string, limit int) chan struct{} {
	if limit <= 0 {
		limit = model.DefaultConcurrency
	}
	q.freeMu.Lock()
	defer q.freeMu.Unlock()
	if q.freeTenantSems == nil {
		q.freeTenantSems = make(map[string]chan struct{})
	}
	sem, ok := q.freeTenantSems[tenantID]
	if !ok || cap(sem) != limit {
		// Resize only when idle; a live semaphore keeps its holders.
		if ok && len(sem) > 0 {
			return sem
		}
		sem = make(chan struct{}, limit)
		q.freeTenantSems[tenantID] = sem
	}
	return sem
}

func (q *InspectionQueue) start(ctx context.Context) {
	q.wg.Add(1)
	go func() {
		defer q.wg.Done()
		ticker := time.NewTicker(q.itemTick)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				q.runItemsOnce(ctx)
			}
		}
	}()
	q.wg.Add(1)
	go func() {
		defer q.wg.Done()
		ticker := time.NewTicker(q.dueTick)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				q.runSchedulesOnce(ctx)
			}
		}
	}()
}

func (q *InspectionQueue) wait() {
	q.wg.Wait()
}

// runItemsOnce reclaims stale runs and claims queued items for every active
// tenant. Tests call it directly; production calls it from the 2s loop.
func (q *InspectionQueue) runItemsOnce(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	tenants, err := q.center.ListActiveTenants(ctx)
	if err != nil {
		q.logger.Error("inspection queue list tenants", "error", err)
		return
	}
	cutoff := time.Now().UTC().Add(-(q.cfg.InspectionExecTimeout + q.cfg.InspectionStale))
	for _, tenant := range tenants {
		if ctx.Err() != nil {
			return
		}
		if q.tenantID != "" && tenant.ID != q.tenantID {
			continue
		}
		scope := tenancy.Scope{TenantID: tenant.ID}
		if n, err := q.center.ReclaimStaleItems(ctx, scope, cutoff); err != nil {
			q.logger.Error("inspection queue reclaim stale", "tenant_id", tenant.ID, "error", err)
		} else if n > 0 {
			q.logger.Warn("inspection queue reclaimed stale items", "tenant_id", tenant.ID, "count", n)
			publishInspectionEvent(tenant.ID, inspectionEvent{Type: "inspection.cleanup"})
		}
		available := cap(q.sem) - len(q.sem)
		if available <= 0 {
			continue
		}
		policy := model.DefaultInspectionPolicy(tenant.ID)
		if loaded, err := q.center.GetPolicy(ctx, scope); err == nil {
			policy = loaded
		}
		// Claim only as many rows as the tenant budget and the process
		// semaphore allow; the store additionally caps each batch at its own
		// concurrency so a queued item is never marked running before it can
		// start.
		claimLimit := available
		if policy.Concurrency > 0 && policy.Concurrency < claimLimit {
			claimLimit = policy.Concurrency
		}
		items, err := q.center.ClaimItems(ctx, scope, claimLimit)
		if err != nil {
			q.logger.Error("inspection queue claim", "tenant_id", tenant.ID, "error", err)
			continue
		}
		for _, item := range items {
			select {
			case q.sem <- struct{}{}:
			case <-ctx.Done():
				// The item is already running in the database. Fail it with a
				// fresh context so shutdown does not leave it running until the
				// stale reclaim window elapses.
				q.finishItem(scope, item, model.InspectionItemStatusFailed, "", "",
					"queue_stopped", "inspection queue stopped before execution")
				continue
			}
			q.wg.Add(1)
			go func(scope tenancy.Scope, item model.ClaimedInspectionItem, policy model.InspectionPolicy) {
				defer q.wg.Done()
				defer func() { <-q.sem }()
				// One limit for every node. A batch may raise or lower it for
				// its own run without touching the tenant default.
				limit := policy.Concurrency
				if item.JobConcurrency > 0 {
					limit = item.JobConcurrency
				}
				tenantSem := q.tenantSem(scope.TenantID, limit)
				select {
				case tenantSem <- struct{}{}:
				case <-ctx.Done():
					q.finishItem(scope, item, model.InspectionItemStatusFailed, "", "",
						"queue_stopped", "inspection queue stopped before execution")
					return
				}
				defer func() {
					if !q.disableCooldown && policy.NodeIntervalMs > 0 {
						timer := time.NewTimer(time.Duration(policy.NodeIntervalMs) * time.Millisecond)
						select {
						case <-timer.C:
						case <-ctx.Done():
							timer.Stop()
						}
					}
					<-tenantSem
				}()
				isPaid := item.SourceCategory == model.SourceCategoryPaidSubscription
				q.executeItem(ctx, scope, item, policy, isPaid)
			}(scope, item, policy)
		}
	}
}

// runSchedulesOnce creates one job per due schedule. The repository claims
// each due row with FOR UPDATE SKIP LOCKED and creates the job plus advances
// next_run_at in the same transaction, so overlapping queue runners (or a
// restart between the two steps) cannot duplicate a scheduled job. A
// job-limit failure is logged but the schedule still advances, so a busy
// tenant does not retry the same plan every 30 seconds.
func (q *InspectionQueue) runSchedulesOnce(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	tenants, err := q.center.ListActiveTenants(ctx)
	if err != nil {
		q.logger.Error("inspection schedule list tenants", "error", err)
		return
	}
	now := time.Now().UTC()
	for _, tenant := range tenants {
		if ctx.Err() != nil {
			return
		}
		if q.tenantID != "" && tenant.ID != q.tenantID {
			continue
		}
		scope := tenancy.Scope{TenantID: tenant.ID}
		runs, runErr := q.center.RunDueSchedules(ctx, scope, now, 100)
		for _, run := range runs {
			if run.Err != nil {
				q.logger.Error("inspection schedule create job",
					"tenant_id", tenant.ID, "schedule_id", run.Schedule.ID, "error", run.Err)
				continue
			}
			q.logger.Info("inspection schedule created job",
				"tenant_id", tenant.ID, "schedule_id", run.Schedule.ID,
				"job_id", run.Job.ID, "total", run.Job.Total)
			publishInspectionEvent(tenant.ID, inspectionEvent{
				Type:       "inspection.job",
				JobID:      run.Job.ID,
				Status:     run.Job.Status,
				ScheduleID: run.Schedule.ID,
			})
		}
		if runErr != nil {
			q.logger.Error("inspection schedule due run", "tenant_id", tenant.ID, "error", runErr)
		}
	}
}

// executeItem runs one claimed item through the inspector. Every path stores a
// terminal item state; node_inspections is marked failed whenever the run
// created a pending row but could not complete it.
func (q *InspectionQueue) executeItem(ctx context.Context, scope tenancy.Scope, item model.ClaimedInspectionItem, policy model.InspectionPolicy, isPaid bool) {
	execCtx, cancel := context.WithTimeout(ctx, q.cfg.InspectionExecTimeout)
	defer cancel()

	created, err := q.center.CreateInspection(execCtx, scope, item.NodeID, item.Checks, q.cfg.InspectionStale)
	if err != nil {
		var inProgress *store.InspectionInProgressError
		switch {
		case errors.As(err, &inProgress):
			q.finishItem(scope, item, model.InspectionItemStatusSkipped, "", "",
				"inspection_in_progress", "another inspection is already pending or running for this node")
		case errors.Is(err, model.ErrNotFound):
			q.finishItem(scope, item, model.InspectionItemStatusFailed, "", "",
				"node_not_found", "the node no longer exists in this tenant")
		default:
			q.finishItem(scope, item, model.InspectionItemStatusFailed, "", "",
				"create_failed", err.Error())
		}
		return
	}

	running, err := q.center.MarkInspectionRunning(execCtx, scope, created.ID, created.RunID)
	if err != nil {
		q.failNodeInspection(scope, created, "mark_running_failed", err)
		q.finishItem(scope, item, model.InspectionItemStatusFailed, created.ID, created.RunID,
			"mark_running_failed", err.Error())
		return
	}
	if !running {
		q.finishItem(scope, item, model.InspectionItemStatusSkipped, created.ID, created.RunID,
			"superseded", "the inspection run was replaced before it started")
		return
	}

	engine, err := q.exec.forScopeWithPolicy(execCtx, scope, policy, isPaid)
	if err != nil {
		q.failNodeInspection(scope, created, "engine_unavailable", err)
		q.finishItem(scope, item, model.InspectionItemStatusFailed, created.ID, created.RunID,
			"engine_unavailable", err.Error())
		return
	}
	results, err := engine.Run(execCtx, scope, item.NodeID, item.Checks)
	if err != nil {
		q.failNodeInspection(scope, created, "run_failed", err)
		q.finishItem(scope, item, model.InspectionItemStatusFailed, created.ID, created.RunID,
			"run_failed", err.Error())
		return
	}
	encoded := make(map[string]json.RawMessage, len(results))
	for id, response := range results {
		data, err := json.Marshal(response)
		if err != nil {
			q.failNodeInspection(scope, created, "encode_failed", err)
			q.finishItem(scope, item, model.InspectionItemStatusFailed, created.ID, created.RunID,
				"encode_failed", err.Error())
			return
		}
		encoded[id] = data
	}

	finishCtx, finishCancel := context.WithTimeout(context.Background(), 10*time.Second)
	_, completeErr := q.center.CompleteInspection(finishCtx, scope, created.ID, created.RunID, model.InspectionStatusCompleted, encoded)
	finishCancel()
	switch {
	case errors.Is(completeErr, store.ErrInspectionSuperseded):
		q.finishItem(scope, item, model.InspectionItemStatusSkipped, created.ID, created.RunID,
			"superseded", "the inspection run was replaced before completion")
		return
	case completeErr != nil:
		q.logger.Error("inspection queue complete",
			"tenant_id", scope.TenantID, "job_id", item.JobID, "item_id", item.ID,
			"node_id", item.NodeID, "inspection_id", created.ID, "error", completeErr)
		q.finishItem(scope, item, model.InspectionItemStatusFailed, created.ID, created.RunID,
			"complete_failed", completeErr.Error())
		return
	}
	q.finishItem(scope, item, model.InspectionItemStatusCompleted, created.ID, created.RunID, "", "")
}

// failNodeInspection releases the node's singleton inspection row after a
// failure so the UI does not keep a stale "running" status until the stale
// takeover window. The item finish path is separate.
func (q *InspectionQueue) failNodeInspection(scope tenancy.Scope, created *model.Inspection, code string, cause error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := q.center.CompleteInspection(ctx, scope,
		created.ID, created.RunID, model.InspectionStatusFailed, nil); err != nil &&
		!errors.Is(err, store.ErrInspectionSuperseded) {
		q.logger.Error("inspection queue mark node inspection failed",
			"tenant_id", scope.TenantID, "inspection_id", created.ID, "error", err)
	}
	q.logger.Warn("inspection queue item failed",
		"tenant_id", scope.TenantID, "inspection_id", created.ID,
		"node_id", created.NodeID, "error_code", code, "error", cause)
}

func (q *InspectionQueue) finishItem(scope tenancy.Scope, item model.ClaimedInspectionItem, status, inspectionID, runID, code, message string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, job, err := q.center.FinishItem(ctx, scope,
		item.ID, status, inspectionID, runID, code, message)
	if err != nil {
		q.logger.Error("inspection queue finish item",
			"tenant_id", scope.TenantID, "job_id", item.JobID, "item_id", item.ID,
			"node_id", item.NodeID, "status", status, "error_code", code, "error", err)
		return
	}
	q.logger.Info("inspection queue item finished",
		"tenant_id", scope.TenantID, "job_id", item.JobID, "item_id", item.ID,
		"node_id", item.NodeID, "status", status, "error_code", code)
	publishInspectionEvent(scope.TenantID, inspectionEvent{
		Type:   "inspection.item",
		JobID:  item.JobID,
		ItemID: item.ID,
		Status: status,
	})
	// A batch reaching a terminal state is what the operator wants to hear
	// about; item events alone never say the run is over.
	if job != nil && isTerminalInspectionJobStatus(job.Status) {
		publishInspectionEvent(scope.TenantID, inspectionEvent{
			Type:   "inspection.job",
			JobID:  job.ID,
			Status: job.Status,
		})
	}
	if q.ruleSvc != nil && job != nil && job.Completed > 0 &&
		(job.Status == model.InspectionJobStatusCompleted || job.Status == model.InspectionJobStatusPartial) &&
		q.markJobAutoTagged(job.ID) {
		q.wg.Add(1)
		go func(jobID string) {
			defer q.wg.Done()
			q.autoApplyTagRules(scope, jobID)
		}(job.ID)
	}
}

// isTerminalInspectionJobStatus reports whether a batch will not change state
// again, which is when its outcome is worth announcing.
func isTerminalInspectionJobStatus(status string) bool {
	switch status {
	case model.InspectionJobStatusCompleted, model.InspectionJobStatusPartial,
		model.InspectionJobStatusFailed, model.InspectionJobStatusCancelled:
		return true
	default:
		return false
	}
}

func (q *InspectionQueue) markJobAutoTagged(jobID string) bool {
	q.taggedMu.Lock()
	defer q.taggedMu.Unlock()
	if q.taggedJobs == nil {
		q.taggedJobs = make(map[string]time.Time)
	}
	now := time.Now()
	for id, ts := range q.taggedJobs {
		if now.Sub(ts) > time.Hour {
			delete(q.taggedJobs, id)
		}
	}
	if _, ok := q.taggedJobs[jobID]; ok {
		return false
	}
	q.taggedJobs[jobID] = now
	return true
}

func (q *InspectionQueue) autoApplyTagRules(scope tenancy.Scope, jobID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	existing, err := q.ruleSvc.List(ctx, scope)
	if err == nil && len(existing) == 0 {
		for _, in := range append(builtinRegionTagRules(), builtinCapabilityTagRules()...) {
			if _, _, err := q.ruleSvc.UpsertByName(ctx, scope, in); err != nil {
				q.logger.Warn("inspection auto tag init rule",
					"tenant_id", scope.TenantID, "job_id", jobID, "error", err)
			}
		}
	}

	res, err := q.ruleSvc.Apply(ctx, scope)
	if err != nil {
		q.logger.Error("inspection auto tag apply",
			"tenant_id", scope.TenantID, "job_id", jobID, "error", err)
		return
	}
	q.logger.Info("inspection auto tag applied",
		"tenant_id", scope.TenantID, "job_id", jobID,
		"matched", res.MatchedNodes, "added", res.Added, "removed", res.Removed)
	publishInspectionEvent(scope.TenantID, inspectionEvent{
		Type:   "inspection.job",
		JobID:  jobID,
		Status: "tagged",
	})
}
