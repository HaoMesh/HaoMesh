// Package inspectioncenter is the application service for inspection jobs,
// schedules and policy.
package inspectioncenter

import (
	"context"
	"encoding/json"
	"time"

	"haomesh/internal/model"
	"haomesh/internal/tenancy"
)

type JobStore interface {
	ListInspectionJobs(ctx context.Context, scope tenancy.Scope, limit, offset int, status string) ([]model.InspectionJob, error)
	CreateInspectionJob(ctx context.Context, scope tenancy.Scope, in model.CreateInspectionJobInput) (*model.InspectionJob, error)
	GetInspectionJob(ctx context.Context, scope tenancy.Scope, id string, itemLimit, itemOffset int) (*model.InspectionJob, []model.InspectionJobItem, error)
	CancelInspectionJob(ctx context.Context, scope tenancy.Scope, id string) (*model.InspectionJob, error)
	DeleteInspectionJob(ctx context.Context, scope tenancy.Scope, id string) error
	CleanupInspectionJobs(ctx context.Context, scope tenancy.Scope, mode string) (int64, error)
	ReclaimStaleInspectionItems(ctx context.Context, scope tenancy.Scope, olderThan time.Time) (int, error)
	ClaimInspectionJobItems(ctx context.Context, scope tenancy.Scope, limit int) ([]model.ClaimedInspectionItem, error)
	FinishInspectionJobItem(ctx context.Context, scope tenancy.Scope, itemID int64, status, inspectionID, runID, errorCode, message string) (*model.InspectionJobItem, *model.InspectionJob, error)
}

type InspectionStore interface {
	Create(ctx context.Context, scope tenancy.Scope, nodeID string, checks []string, staleAfter time.Duration) (*model.Inspection, error)
	List(ctx context.Context, scope tenancy.Scope, nodeID string, limit int) ([]model.Inspection, error)
	ListRuns(ctx context.Context, scope tenancy.Scope, nodeID string, limit int) ([]model.Inspection, error)
	MarkRunning(ctx context.Context, scope tenancy.Scope, id, runID string) (bool, error)
	Complete(ctx context.Context, scope tenancy.Scope, id, runID, status string, results map[string]json.RawMessage) (*model.Inspection, error)
	ExistsNode(ctx context.Context, scope tenancy.Scope, nodeID string) (bool, error)
}

type ScheduleStore interface {
	ListInspectionSchedules(ctx context.Context, scope tenancy.Scope) ([]model.InspectionSchedule, error)
	CreateInspectionSchedule(ctx context.Context, scope tenancy.Scope, in model.CreateInspectionScheduleInput) (*model.InspectionSchedule, error)
	UpdateInspectionSchedule(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateInspectionScheduleInput) (*model.InspectionSchedule, error)
	DeleteInspectionSchedule(ctx context.Context, scope tenancy.Scope, id string) error
	RunInspectionScheduleNow(ctx context.Context, scope tenancy.Scope, id string) (*model.InspectionJob, *model.InspectionSchedule, error)
	RunDueInspectionSchedules(ctx context.Context, scope tenancy.Scope, now time.Time, limit int) ([]model.DueInspectionScheduleRun, error)
}

type TenantStore interface {
	ListActive(ctx context.Context) ([]model.Tenant, error)
}

type PolicyStore interface {
	Get(ctx context.Context, scope tenancy.Scope) (model.InspectionPolicy, error)
	Upsert(ctx context.Context, scope tenancy.Scope, in model.UpsertInspectionPolicyInput) (model.InspectionPolicy, error)
}

type Service struct {
	jobs        JobStore
	schedules   ScheduleStore
	policies    PolicyStore
	inspections InspectionStore
	tenants     TenantStore
}

func NewService(jobs JobStore, schedules ScheduleStore, policies PolicyStore, inspections InspectionStore, tenants TenantStore) *Service {
	return &Service{jobs: jobs, schedules: schedules, policies: policies, inspections: inspections, tenants: tenants}
}

func (s *Service) ListActiveTenants(ctx context.Context) ([]model.Tenant, error) {
	return s.tenants.ListActive(ctx)
}

func (s *Service) ListJobs(ctx context.Context, scope tenancy.Scope, limit, offset int, status string) ([]model.InspectionJob, error) {
	return s.jobs.ListInspectionJobs(ctx, scope, limit, offset, status)
}
func (s *Service) CreateJob(ctx context.Context, scope tenancy.Scope, in model.CreateInspectionJobInput) (*model.InspectionJob, error) {
	return s.jobs.CreateInspectionJob(ctx, scope, in)
}
func (s *Service) GetJob(ctx context.Context, scope tenancy.Scope, id string, itemLimit, itemOffset int) (*model.InspectionJob, []model.InspectionJobItem, error) {
	return s.jobs.GetInspectionJob(ctx, scope, id, itemLimit, itemOffset)
}
func (s *Service) CancelJob(ctx context.Context, scope tenancy.Scope, id string) (*model.InspectionJob, error) {
	return s.jobs.CancelInspectionJob(ctx, scope, id)
}
func (s *Service) DeleteJob(ctx context.Context, scope tenancy.Scope, id string) error {
	return s.jobs.DeleteInspectionJob(ctx, scope, id)
}
func (s *Service) CleanupJobs(ctx context.Context, scope tenancy.Scope, mode string) (int64, error) {
	return s.jobs.CleanupInspectionJobs(ctx, scope, mode)
}

func (s *Service) ReclaimStaleItems(ctx context.Context, scope tenancy.Scope, olderThan time.Time) (int, error) {
	return s.jobs.ReclaimStaleInspectionItems(ctx, scope, olderThan)
}
func (s *Service) ClaimItems(ctx context.Context, scope tenancy.Scope, limit int) ([]model.ClaimedInspectionItem, error) {
	return s.jobs.ClaimInspectionJobItems(ctx, scope, limit)
}
func (s *Service) FinishItem(ctx context.Context, scope tenancy.Scope, itemID int64, status, inspectionID, runID, errorCode, message string) (*model.InspectionJobItem, *model.InspectionJob, error) {
	return s.jobs.FinishInspectionJobItem(ctx, scope, itemID, status, inspectionID, runID, errorCode, message)
}
func (s *Service) RunDueSchedules(ctx context.Context, scope tenancy.Scope, now time.Time, limit int) ([]model.DueInspectionScheduleRun, error) {
	return s.schedules.RunDueInspectionSchedules(ctx, scope, now, limit)
}

func (s *Service) ListSchedules(ctx context.Context, scope tenancy.Scope) ([]model.InspectionSchedule, error) {
	return s.schedules.ListInspectionSchedules(ctx, scope)
}
func (s *Service) CreateSchedule(ctx context.Context, scope tenancy.Scope, in model.CreateInspectionScheduleInput) (*model.InspectionSchedule, error) {
	return s.schedules.CreateInspectionSchedule(ctx, scope, in)
}
func (s *Service) UpdateSchedule(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateInspectionScheduleInput) (*model.InspectionSchedule, error) {
	return s.schedules.UpdateInspectionSchedule(ctx, scope, id, in)
}
func (s *Service) DeleteSchedule(ctx context.Context, scope tenancy.Scope, id string) error {
	return s.schedules.DeleteInspectionSchedule(ctx, scope, id)
}
func (s *Service) RunSchedule(ctx context.Context, scope tenancy.Scope, id string) (*model.InspectionJob, *model.InspectionSchedule, error) {
	return s.schedules.RunInspectionScheduleNow(ctx, scope, id)
}

func (s *Service) GetPolicy(ctx context.Context, scope tenancy.Scope) (model.InspectionPolicy, error) {
	return s.policies.Get(ctx, scope)
}
func (s *Service) UpsertPolicy(ctx context.Context, scope tenancy.Scope, in model.UpsertInspectionPolicyInput) (model.InspectionPolicy, error) {
	return s.policies.Upsert(ctx, scope, in)
}

func (s *Service) CreateInspection(ctx context.Context, scope tenancy.Scope, nodeID string, checks []string, staleAfter time.Duration) (*model.Inspection, error) {
	return s.inspections.Create(ctx, scope, nodeID, checks, staleAfter)
}
func (s *Service) ListInspections(ctx context.Context, scope tenancy.Scope, nodeID string, limit int) ([]model.Inspection, error) {
	return s.inspections.List(ctx, scope, nodeID, limit)
}
func (s *Service) ListInspectionRuns(ctx context.Context, scope tenancy.Scope, nodeID string, limit int) ([]model.Inspection, error) {
	return s.inspections.ListRuns(ctx, scope, nodeID, limit)
}
func (s *Service) MarkInspectionRunning(ctx context.Context, scope tenancy.Scope, id, runID string) (bool, error) {
	return s.inspections.MarkRunning(ctx, scope, id, runID)
}
func (s *Service) CompleteInspection(ctx context.Context, scope tenancy.Scope, id, runID, status string, results map[string]json.RawMessage) (*model.Inspection, error) {
	return s.inspections.Complete(ctx, scope, id, runID, status, results)
}
func (s *Service) ExistsNode(ctx context.Context, scope tenancy.Scope, nodeID string) (bool, error) {
	return s.inspections.ExistsNode(ctx, scope, nodeID)
}
