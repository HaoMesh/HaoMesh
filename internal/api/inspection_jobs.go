package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"haomesh/internal/engine/inspection"
	"haomesh/internal/model"
)

type createInspectionJobRequest struct {
	Name        string   `json:"name"`
	Scope       string   `json:"scope"`
	NodeIDs     []string `json:"nodeIds"`
	Checks      []string `json:"checks"`
	Concurrency *int     `json:"concurrency"`
}

type inspectionJobResponse struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	ScopeExpression string   `json:"scopeExpression"`
	Checks          []string `json:"checks"`
	Total           int      `json:"total"`
	Queued          int      `json:"queued"`
	Running         int      `json:"running"`
	Completed       int      `json:"completed"`
	Failed          int      `json:"failed"`
	Skipped         int      `json:"skipped"`
	Cancelled       int      `json:"cancelled"`
	Status          string   `json:"status"`
	CreatedAt       string   `json:"createdAt"`
	StartedAt       string   `json:"startedAt,omitempty"`
	FinishedAt      string   `json:"finishedAt,omitempty"`
}

type inspectionJobDetailResponse struct {
	inspectionJobResponse
	Items []inspectionJobItemResponse `json:"items"`
}

type inspectionJobItemResponse struct {
	ID           int64  `json:"id"`
	NodeID       string `json:"nodeId"`
	NodeName     string `json:"nodeName"`
	NodeServer   string `json:"nodeServer"`
	Status       string `json:"status"`
	InspectionID string `json:"inspectionId,omitempty"`
	RunID        string `json:"runId,omitempty"`
	ErrorCode    string `json:"errorCode,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`
	CreatedAt    string `json:"createdAt"`
	StartedAt    string `json:"startedAt,omitempty"`
	FinishedAt   string `json:"finishedAt,omitempty"`
}

type createInspectionScheduleRequest struct {
	Name            string   `json:"name"`
	ScopeExpression string   `json:"scopeExpression"`
	Checks          []string `json:"checks"`
	IntervalSec     int      `json:"intervalSec"`
	Concurrency     *int     `json:"concurrency"`
	WaveSize        int      `json:"waveSize"`
	Enabled         *bool    `json:"enabled"`
}

type updateInspectionScheduleRequest struct {
	Name            *string   `json:"name"`
	ScopeExpression *string   `json:"scopeExpression"`
	Checks          *[]string `json:"checks"`
	IntervalSec     *int      `json:"intervalSec"`
	Concurrency     *int      `json:"concurrency"`
	WaveSize        *int      `json:"waveSize"`
	Enabled         *bool     `json:"enabled"`
}

type inspectionScheduleResponse struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	ScopeExpression string   `json:"scopeExpression"`
	Checks          []string `json:"checks"`
	IntervalSec     int      `json:"intervalSec"`
	Concurrency     int      `json:"concurrency"`
	WaveSize        int      `json:"waveSize"`
	Enabled         bool     `json:"enabled"`
	LastRunAt       string   `json:"lastRunAt,omitempty"`
	NextRunAt       string   `json:"nextRunAt,omitempty"`
	SweepStartedAt  string   `json:"sweepStartedAt,omitempty"`
	SweepDone       int      `json:"sweepDone"`
	Sweeping        bool     `json:"sweeping"`
	CreatedAt       string   `json:"createdAt"`
	UpdatedAt       string   `json:"updatedAt"`
}

func (s *Server) handleListInspectionJobs(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	limit, err := parseInspectionPageValue(r.URL.Query().Get("limit"), 1, model.MaxInspectionJobPageLimit, model.DefaultInspectionJobPageLimit)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_job", "limit must be between 1 and 200")
		return
	}
	offset, err := parseInspectionPageValue(r.URL.Query().Get("offset"), 0, 1_000_000, 0)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_job", "offset must be a non-negative integer")
		return
	}
	status := r.URL.Query().Get("status")
	jobs, err := s.inspectCenter.ListJobs(r.Context(), scope, limit, offset, status)
	if err != nil {
		s.writeInspectionCenterError(w, r, err)
		return
	}
	out := make([]inspectionJobResponse, 0, len(jobs))
	for _, job := range jobs {
		out = append(out, toInspectionJobResponse(job))
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": out})
}

func (s *Server) handleCreateInspectionJob(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req createInspectionJobRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	hasScope := req.Scope != ""
	hasNodes := len(req.NodeIDs) > 0
	if hasScope == hasNodes {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_scope", "provide exactly one of scope or nodeIds")
		return
	}
	checks, err := model.NormalizeInspectionChecks(req.Checks, inspection.AllowedCheckIDs())
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_job", err.Error())
		return
	}
	concurrency := 0
	if req.Concurrency != nil {
		concurrency = *req.Concurrency
	}
	job, err := s.inspectCenter.CreateJob(r.Context(), scope, model.CreateInspectionJobInput{
		Name:        req.Name,
		Scope:       req.Scope,
		NodeIDs:     req.NodeIDs,
		Checks:      checks,
		Concurrency: concurrency,
	})
	if err != nil {
		s.writeInspectionCenterError(w, r, err)
		return
	}
	publishInspectionEvent(scope.TenantID, inspectionEvent{
		Type:   "inspection.job",
		JobID:  job.ID,
		Status: job.Status,
	})
	writeJSON(w, http.StatusAccepted, toInspectionJobResponse(*job))
}

func (s *Server) handleGetInspectionJob(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	itemLimit, err := parseInspectionPageValue(r.URL.Query().Get("itemLimit"), 1, model.MaxInspectionJobItemLimit, model.DefaultInspectionJobItemLimit)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_job", "itemLimit must be between 1 and 500")
		return
	}
	itemOffset, err := parseInspectionPageValue(r.URL.Query().Get("itemOffset"), 0, 1_000_000, 0)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_job", "itemOffset must be a non-negative integer")
		return
	}
	job, items, err := s.inspectCenter.GetJob(
		r.Context(), scope, r.PathValue("id"), itemLimit, itemOffset)
	if err != nil {
		s.writeInspectionCenterError(w, r, err)
		return
	}
	detail := inspectionJobDetailResponse{
		inspectionJobResponse: toInspectionJobResponse(*job),
		Items:                 make([]inspectionJobItemResponse, 0, len(items)),
	}
	for _, item := range items {
		detail.Items = append(detail.Items, toInspectionJobItemResponse(item))
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleCancelInspectionJob(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	job, err := s.inspectCenter.CancelJob(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		s.writeInspectionCenterError(w, r, err)
		return
	}
	publishInspectionEvent(scope.TenantID, inspectionEvent{
		Type:   "inspection.job",
		JobID:  job.ID,
		Status: job.Status,
	})
	writeJSON(w, http.StatusOK, toInspectionJobResponse(*job))
}

func (s *Server) handleDeleteInspectionJob(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	jobID := r.PathValue("id")
	if err := s.inspectCenter.DeleteJob(r.Context(), scope, jobID); err != nil {
		s.writeInspectionCenterError(w, r, err)
		return
	}
	publishInspectionEvent(scope.TenantID, inspectionEvent{
		Type:   "inspection.job",
		JobID:  jobID,
		Status: "deleted",
	})
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleCleanupInspectionJobs(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req struct {
		Mode string `json:"mode"`
	}
	if r.ContentLength != 0 {
		if err := readJSON(w, r, &req); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
			return
		}
	}
	deleted, err := s.inspectCenter.CleanupJobs(r.Context(), scope, req.Mode)
	if err != nil {
		s.writeInspectionCenterError(w, r, err)
		return
	}
	publishInspectionEvent(scope.TenantID, inspectionEvent{Type: "inspection.cleanup"})
	writeJSON(w, http.StatusOK, map[string]any{"deleted": deleted})
}

func (s *Server) handleListInspectionSchedules(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	// Opening the detection center also runs the built-in seeding, so the
	// starter schedules (all switched off) exist even on a tenant that never
	// visited templates/hosts/routing first.
	s.ensureBuiltinDefaults(r.Context(), scope)
	schedules, err := s.inspectCenter.ListSchedules(r.Context(), scope)
	if err != nil {
		s.writeInspectionCenterError(w, r, err)
		return
	}
	out := make([]inspectionScheduleResponse, 0, len(schedules))
	for _, schedule := range schedules {
		out = append(out, toInspectionScheduleResponse(schedule))
	}
	writeJSON(w, http.StatusOK, map[string]any{"schedules": out})
}

func (s *Server) handleCreateInspectionSchedule(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req createInspectionScheduleRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	checks, err := model.NormalizeInspectionChecks(req.Checks, inspection.AllowedCheckIDs())
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_job", err.Error())
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	interval := req.IntervalSec
	if interval == 0 {
		interval = model.MinInspectionScheduleIntervalSec
	}
	concurrency := 0
	if req.Concurrency != nil {
		concurrency = *req.Concurrency
	}
	schedule, err := s.inspectCenter.CreateSchedule(r.Context(), scope, model.CreateInspectionScheduleInput{
		Name:            req.Name,
		ScopeExpression: req.ScopeExpression,
		Checks:          checks,
		IntervalSec:     interval,
		Concurrency:     concurrency,
		WaveSize:        req.WaveSize,
		Enabled:         enabled,
	})
	if err != nil {
		s.writeInspectionCenterError(w, r, err)
		return
	}
	publishInspectionEvent(scope.TenantID, inspectionEvent{Type: "inspection.schedule", ScheduleID: schedule.ID})
	writeJSON(w, http.StatusCreated, toInspectionScheduleResponse(*schedule))
}

func (s *Server) handleUpdateInspectionSchedule(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req updateInspectionScheduleRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	input := model.UpdateInspectionScheduleInput{
		Name:            req.Name,
		ScopeExpression: req.ScopeExpression,
		IntervalSec:     req.IntervalSec,
		Concurrency:     req.Concurrency,
		WaveSize:        req.WaveSize,
		Enabled:         req.Enabled,
	}
	if req.Checks != nil {
		checks, err := model.NormalizeInspectionChecks(*req.Checks, inspection.AllowedCheckIDs())
		if err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_job", err.Error())
			return
		}
		input.Checks = &checks
	}
	schedule, err := s.inspectCenter.UpdateSchedule(r.Context(), scope, r.PathValue("id"), input)
	if err != nil {
		s.writeInspectionCenterError(w, r, err)
		return
	}
	publishInspectionEvent(scope.TenantID, inspectionEvent{Type: "inspection.schedule", ScheduleID: schedule.ID})
	writeJSON(w, http.StatusOK, toInspectionScheduleResponse(*schedule))
}

func (s *Server) handleDeleteInspectionSchedule(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	scheduleID := r.PathValue("id")
	if err := s.inspectCenter.DeleteSchedule(r.Context(), scope, scheduleID); err != nil {
		s.writeInspectionCenterError(w, r, err)
		return
	}
	publishInspectionEvent(scope.TenantID, inspectionEvent{
		Type:       "inspection.schedule",
		ScheduleID: scheduleID,
		Status:     "deleted",
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRunInspectionSchedule(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	job, schedule, err := s.inspectCenter.RunSchedule(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		s.writeInspectionCenterError(w, r, err)
		return
	}
	publishInspectionEvent(scope.TenantID, inspectionEvent{
		Type:       "inspection.job",
		JobID:      job.ID,
		Status:     job.Status,
		ScheduleID: schedule.ID,
	})
	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":      toInspectionJobResponse(*job),
		"schedule": toInspectionScheduleResponse(*schedule),
	})
}

func (s *Server) writeInspectionCenterError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrNotFound):
		writeAPIError(w, r, http.StatusNotFound, "not_found", "inspection job or schedule not found")
	case errors.Is(err, model.ErrNameConflict):
		writeAPIError(w, r, http.StatusConflict, "name_conflict", "another schedule in this tenant already uses that name")
	case errors.Is(err, model.ErrJobLimit):
		writeAPIError(w, r, http.StatusConflict, "job_limit", "too many queued or running inspection jobs in this tenant")
	case errors.Is(err, model.ErrTooManyNodes):
		writeAPIError(w, r, http.StatusBadRequest, "too_many_nodes", "an inspection job may target at most "+strconv.Itoa(model.MaxInspectionJobNodes)+" nodes")
	case errors.Is(err, model.ErrInvalidNodes):
		writeAPIError(w, r, http.StatusBadRequest, "invalid_nodes", err.Error())
	case errors.Is(err, model.ErrInvalidScope):
		writeAPIError(w, r, http.StatusBadRequest, "invalid_scope", err.Error())
	case errors.Is(err, model.ErrInvalidJob), errors.Is(err, model.ErrInvalidSchedule):
		writeAPIError(w, r, http.StatusBadRequest, "invalid_job", err.Error())
	default:
		s.logger.Error("inspection center API error", "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}

func parseInspectionPageValue(raw string, min, max, fallback int) (int, error) {
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < min || value > max {
		return 0, errors.New("out of range")
	}
	return value, nil
}

func toInspectionJobResponse(job model.InspectionJob) inspectionJobResponse {
	out := inspectionJobResponse{
		ID:              job.ID,
		Name:            job.Name,
		ScopeExpression: job.ScopeExpression,
		Checks:          job.Checks,
		Total:           job.Total,
		Queued:          job.Queued,
		Running:         job.Running,
		Completed:       job.Completed,
		Failed:          job.Failed,
		Skipped:         job.Skipped,
		Cancelled:       job.Cancelled,
		Status:          job.Status,
		CreatedAt:       job.CreatedAt.UTC().Format(time.RFC3339),
	}
	if out.Checks == nil {
		out.Checks = []string{}
	}
	if job.StartedAt != nil {
		out.StartedAt = job.StartedAt.UTC().Format(time.RFC3339)
	}
	if job.FinishedAt != nil {
		out.FinishedAt = job.FinishedAt.UTC().Format(time.RFC3339)
	}
	return out
}

func toInspectionJobItemResponse(item model.InspectionJobItem) inspectionJobItemResponse {
	out := inspectionJobItemResponse{
		ID:         item.ID,
		NodeID:     item.NodeID,
		NodeName:   item.NodeName,
		NodeServer: item.NodeServer,
		Status:     item.Status,
		CreatedAt:  item.CreatedAt.UTC().Format(time.RFC3339),
	}
	if item.InspectionID != nil {
		out.InspectionID = *item.InspectionID
	}
	if item.RunID != nil {
		out.RunID = *item.RunID
	}
	if item.ErrorCode != nil {
		out.ErrorCode = *item.ErrorCode
	}
	if item.ErrorMessage != nil {
		out.ErrorMessage = *item.ErrorMessage
	}
	if item.StartedAt != nil {
		out.StartedAt = item.StartedAt.UTC().Format(time.RFC3339)
	}
	if item.FinishedAt != nil {
		out.FinishedAt = item.FinishedAt.UTC().Format(time.RFC3339)
	}
	return out
}

func toInspectionScheduleResponse(schedule model.InspectionSchedule) inspectionScheduleResponse {
	out := inspectionScheduleResponse{
		ID:              schedule.ID,
		Name:            schedule.Name,
		ScopeExpression: schedule.ScopeExpression,
		Checks:          schedule.Checks,
		IntervalSec:     schedule.IntervalSec,
		Concurrency:     schedule.Concurrency,
		WaveSize:        schedule.WaveSize,
		Enabled:         schedule.Enabled,
		SweepDone:       schedule.SweepDone,
		Sweeping:        schedule.CursorNodeID != "",
		CreatedAt:       schedule.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:       schedule.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if out.Checks == nil {
		out.Checks = []string{}
	}
	if schedule.LastRunAt != nil {
		out.LastRunAt = schedule.LastRunAt.UTC().Format(time.RFC3339)
	}
	if schedule.NextRunAt != nil {
		out.NextRunAt = schedule.NextRunAt.UTC().Format(time.RFC3339)
	}
	if schedule.SweepStartedAt != nil {
		out.SweepStartedAt = schedule.SweepStartedAt.UTC().Format(time.RFC3339)
	}
	return out
}
