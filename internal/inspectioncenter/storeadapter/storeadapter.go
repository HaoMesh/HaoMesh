package storeadapter

import (
	"context"
	"encoding/json"
	"time"

	"nodehub/internal/inspectioncenter"
	"nodehub/internal/store"
	"nodehub/internal/tenancy"
)

type JobAdapter struct{ st *store.Store }

func NewJobs(st *store.Store) *JobAdapter { return &JobAdapter{st: st} }

func (a *JobAdapter) ListInspectionJobs(ctx context.Context, scope tenancy.Scope, limit, offset int, status string) ([]store.InspectionJob, error) {
	return store.NewInspectionJobRepository(a.st).ListInspectionJobs(ctx, scope, limit, offset, status)
}
func (a *JobAdapter) CreateInspectionJob(ctx context.Context, scope tenancy.Scope, in store.CreateInspectionJobInput) (*store.InspectionJob, error) {
	return store.NewInspectionJobRepository(a.st).CreateInspectionJob(ctx, scope, in)
}
func (a *JobAdapter) GetInspectionJob(ctx context.Context, scope tenancy.Scope, id string, itemLimit, itemOffset int) (*store.InspectionJob, []store.InspectionJobItem, error) {
	return store.NewInspectionJobRepository(a.st).GetInspectionJob(ctx, scope, id, itemLimit, itemOffset)
}
func (a *JobAdapter) CancelInspectionJob(ctx context.Context, scope tenancy.Scope, id string) (*store.InspectionJob, error) {
	return store.NewInspectionJobRepository(a.st).CancelInspectionJob(ctx, scope, id)
}
func (a *JobAdapter) DeleteInspectionJob(ctx context.Context, scope tenancy.Scope, id string) error {
	return store.NewInspectionJobRepository(a.st).DeleteInspectionJob(ctx, scope, id)
}
func (a *JobAdapter) CleanupInspectionJobs(ctx context.Context, scope tenancy.Scope, mode string) (int64, error) {
	return store.NewInspectionJobRepository(a.st).CleanupInspectionJobs(ctx, scope, mode)
}
func (a *JobAdapter) ReclaimStaleInspectionItems(ctx context.Context, scope tenancy.Scope, olderThan time.Time) (int, error) {
	return store.NewInspectionJobRepository(a.st).ReclaimStaleInspectionItems(ctx, scope, olderThan)
}
func (a *JobAdapter) ClaimInspectionJobItems(ctx context.Context, scope tenancy.Scope, limit int) ([]store.ClaimedInspectionItem, error) {
	return store.NewInspectionJobRepository(a.st).ClaimInspectionJobItems(ctx, scope, limit)
}
func (a *JobAdapter) FinishInspectionJobItem(ctx context.Context, scope tenancy.Scope, itemID int64, status, inspectionID, runID, errorCode, message string) (*store.InspectionJobItem, *store.InspectionJob, error) {
	return store.NewInspectionJobRepository(a.st).FinishInspectionJobItem(ctx, scope, itemID, status, inspectionID, runID, errorCode, message)
}

type ScheduleAdapter struct{ st *store.Store }

func NewSchedules(st *store.Store) *ScheduleAdapter { return &ScheduleAdapter{st: st} }

func (a *ScheduleAdapter) ListInspectionSchedules(ctx context.Context, scope tenancy.Scope) ([]store.InspectionSchedule, error) {
	return store.NewInspectionScheduleRepository(a.st).ListInspectionSchedules(ctx, scope)
}
func (a *ScheduleAdapter) CreateInspectionSchedule(ctx context.Context, scope tenancy.Scope, in store.CreateInspectionScheduleInput) (*store.InspectionSchedule, error) {
	return store.NewInspectionScheduleRepository(a.st).CreateInspectionSchedule(ctx, scope, in)
}
func (a *ScheduleAdapter) UpdateInspectionSchedule(ctx context.Context, scope tenancy.Scope, id string, in store.UpdateInspectionScheduleInput) (*store.InspectionSchedule, error) {
	return store.NewInspectionScheduleRepository(a.st).UpdateInspectionSchedule(ctx, scope, id, in)
}
func (a *ScheduleAdapter) DeleteInspectionSchedule(ctx context.Context, scope tenancy.Scope, id string) error {
	return store.NewInspectionScheduleRepository(a.st).DeleteInspectionSchedule(ctx, scope, id)
}
func (a *ScheduleAdapter) RunInspectionScheduleNow(ctx context.Context, scope tenancy.Scope, id string) (*store.InspectionJob, *store.InspectionSchedule, error) {
	return store.NewInspectionScheduleRepository(a.st).RunInspectionScheduleNow(ctx, scope, id)
}
func (a *ScheduleAdapter) RunDueInspectionSchedules(ctx context.Context, scope tenancy.Scope, now time.Time, limit int) ([]store.DueInspectionScheduleRun, error) {
	return store.NewInspectionScheduleRepository(a.st).RunDueInspectionSchedules(ctx, scope, now, limit)
}

type PolicyAdapter struct{ st *store.Store }

func NewPolicies(st *store.Store) *PolicyAdapter { return &PolicyAdapter{st: st} }

func (a *PolicyAdapter) Get(ctx context.Context, scope tenancy.Scope) (store.InspectionPolicy, error) {
	return store.NewInspectionPolicyRepository(a.st).Get(ctx, scope)
}
func (a *PolicyAdapter) Upsert(ctx context.Context, scope tenancy.Scope, in store.UpsertInspectionPolicyInput) (store.InspectionPolicy, error) {
	return store.NewInspectionPolicyRepository(a.st).Upsert(ctx, scope, in)
}

var _ inspectioncenter.JobStore = (*JobAdapter)(nil)
var _ inspectioncenter.ScheduleStore = (*ScheduleAdapter)(nil)
var _ inspectioncenter.PolicyStore = (*PolicyAdapter)(nil)

type InspectionAdapter struct{ st *store.Store }

func NewInspections(st *store.Store) *InspectionAdapter { return &InspectionAdapter{st: st} }

func (a *InspectionAdapter) Create(ctx context.Context, scope tenancy.Scope, nodeID string, checks []string, staleAfter time.Duration) (*store.Inspection, error) {
	return store.NewInspectionRepository(a.st).Create(ctx, scope, nodeID, checks, staleAfter)
}
func (a *InspectionAdapter) List(ctx context.Context, scope tenancy.Scope, nodeID string, limit int) ([]store.Inspection, error) {
	return store.NewInspectionRepository(a.st).List(ctx, scope, nodeID, limit)
}
func (a *InspectionAdapter) ListRuns(ctx context.Context, scope tenancy.Scope, nodeID string, limit int) ([]store.Inspection, error) {
	return store.NewInspectionRepository(a.st).ListRuns(ctx, scope, nodeID, limit)
}
func (a *InspectionAdapter) MarkRunning(ctx context.Context, scope tenancy.Scope, id, runID string) (bool, error) {
	return store.NewInspectionRepository(a.st).MarkRunning(ctx, scope, id, runID)
}
func (a *InspectionAdapter) Complete(ctx context.Context, scope tenancy.Scope, id, runID, status string, results map[string]json.RawMessage) (*store.Inspection, error) {
	return store.NewInspectionRepository(a.st).Complete(ctx, scope, id, runID, status, results)
}
func (a *InspectionAdapter) ExistsNode(ctx context.Context, scope tenancy.Scope, nodeID string) (bool, error) {
	return store.NewInspectionRepository(a.st).ExistsNode(ctx, scope, nodeID)
}

var _ inspectioncenter.InspectionStore = (*InspectionAdapter)(nil)

type TenantAdapter struct{ st *store.Store }

func NewTenants(st *store.Store) *TenantAdapter { return &TenantAdapter{st: st} }

func (a *TenantAdapter) ListActive(ctx context.Context) ([]store.Tenant, error) {
	return store.NewTenantRepository(a.st).ListActive(ctx)
}

var _ inspectioncenter.TenantStore = (*TenantAdapter)(nil)
