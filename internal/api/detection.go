package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"

	"nodehub/internal/config"
	"nodehub/internal/engine/detection"
	detectionstore "nodehub/internal/engine/detection/storeadapter"
	"nodehub/internal/model"
	"nodehub/internal/secret"
	"nodehub/internal/store"
	"nodehub/internal/tenancy"
)

type detectionTargetRequest struct {
	Name         string `json:"name"`
	URL          string `json:"url"`
	ExpectMarker string `json:"expectMarker"`
}

type detectionPlanResponse struct {
	ID              string                   `json:"id"`
	Name            string                   `json:"name"`
	ScopeExpression string                   `json:"scopeExpression"`
	Targets         []detectionTargetRequest `json:"targets"`
	IntervalSec     int                      `json:"intervalSec"`
	Enabled         bool                     `json:"enabled"`
	LastRunAt       string                   `json:"lastRunAt,omitempty"`
	NextRunAt       string                   `json:"nextRunAt,omitempty"`
	CreatedAt       string                   `json:"createdAt"`
	UpdatedAt       string                   `json:"updatedAt"`
}

type detectionResultResponse struct {
	ID         string `json:"id"`
	PlanID     string `json:"planId,omitempty"`
	PlanName   string `json:"planName,omitempty"`
	NodeID     string `json:"nodeId"`
	NodeName   string `json:"nodeName,omitempty"`
	NodeServer string `json:"nodeServer,omitempty"`
	Target     string `json:"target"`
	URL        string `json:"url,omitempty"`
	Status     string `json:"status"`
	Evidence   string `json:"evidence"`
	HTTPStatus *int   `json:"httpStatus,omitempty"`
	DurationMS int    `json:"durationMs"`
	ProbedAt   string `json:"probedAt"`
}

type nodeDetectionPlanResponse struct {
	detectionPlanResponse
	MatchesNode bool `json:"matchesNode"`
}

// detectionRunner is the API-side execution engine. It is created lazily so
// tests that never trigger a run need no Mihomo binary or secret box.
type detectionRunner struct {
	cfg    config.Config
	store  *store.Store
	logger *slog.Logger
	mu     sync.Mutex
	runner *detection.Runner
}

func (d *detectionRunner) get() *detection.Runner {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.runner != nil {
		return d.runner
	}
	box, err := secret.New([]byte(d.cfg.NodeSecretKey))
	if err != nil && d.logger != nil {
		d.logger.Warn("detection secret box unavailable", "error", err)
	}
	d.runner = detection.NewRunner(detection.Config{
		Binary:         d.cfg.ProbeMihomoBin,
		StartupTimeout: d.cfg.GatewayStartupTimeout,
		RequestTimeout: d.cfg.ProbeTimeout,
	}, detectionstore.NewNodeSource(d.store, box), d.logger)
	return d.runner
}

func (s *Server) handleListDetectionPlans(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	plans, err := s.detectionplans.ListPlans(r.Context(), scope)
	if err != nil {
		s.logger.Error("list detection plans", "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		return
	}
	out := make([]detectionPlanResponse, 0, len(plans))
	for _, plan := range plans {
		out = append(out, toDetectionPlanResponse(plan))
	}
	writeJSON(w, http.StatusOK, map[string]any{"plans": out})
}

// handleRunDetectionPlan marks the plan as started and executes it in the
// background. The 202 response carries the updated plan; results are read
// from the results endpoint.
func (s *Server) handleRunDetectionPlan(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	plan, err := s.detectionplans.CreatePlanRun(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		s.writeDetectionError(w, r, err)
		return
	}
	go s.executeDetectionPlan(scope, plan)
	writeJSON(w, http.StatusAccepted, toDetectionPlanResponse(*plan))
}

func (s *Server) executeDetectionPlan(scope tenancy.Scope, plan *model.DetectionPlan) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	runner := s.detectionRunner.get()
	port := detectionstore.NewPlanRepository(s.store)
	if _, err := runner.RunPlan(ctx, scope, detectionstore.Plan(plan), port, port); err != nil {
		s.logger.Error("run detection plan", "tenant_id", scope.TenantID, "plan_id", plan.ID,
			"error", err, "request_id", requestIDFrom(ctx))
	}
}

func (s *Server) handleListNodeDetectionResults(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	nodeID := r.PathValue("id")
	exists, err := s.inspectCenter.ExistsNode(r.Context(), scope, nodeID)
	if err != nil {
		s.logger.Error("node detection lookup", "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		return
	}
	if !exists {
		writeAPIError(w, r, http.StatusNotFound, "not_found", "node not found")
		return
	}
	results, err := s.detectionplans.ListNodeResults(r.Context(), scope, nodeID)
	if err != nil {
		s.writeDetectionError(w, r, err)
		return
	}
	plans, err := s.detectionplans.ListPlansForNode(r.Context(), scope, nodeID)
	if err != nil {
		s.writeDetectionError(w, r, err)
		return
	}
	outResults := make([]detectionResultResponse, 0, len(results))
	for _, item := range results {
		outResults = append(outResults, detectionResultResponse{
			ID:         item.ID,
			PlanID:     item.PlanID,
			PlanName:   item.PlanName,
			NodeID:     item.NodeID,
			Target:     item.Target,
			URL:        item.TargetURL,
			Status:     item.Status,
			Evidence:   item.Evidence,
			HTTPStatus: item.HTTPStatus,
			DurationMS: item.DurationMS,
			ProbedAt:   item.ProbedAt.UTC().Format(time.RFC3339),
		})
	}
	outPlans := make([]nodeDetectionPlanResponse, 0, len(plans))
	for _, entry := range plans {
		outPlans = append(outPlans, nodeDetectionPlanResponse{
			detectionPlanResponse: toDetectionPlanResponse(entry.Plan),
			MatchesNode:           entry.MatchesNode,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"results": outResults,
		"plans":   outPlans,
	})
}

func (s *Server) writeDetectionError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrNotFound):
		writeAPIError(w, r, http.StatusNotFound, "not_found", "detection plan not found")
	case errors.Is(err, store.ErrDetectionPlanNameTaken):
		writeAPIError(w, r, http.StatusConflict, "name_taken", "another plan in this tenant already uses that name")
	default:
		s.logger.Error("detection API error", "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusBadRequest, "invalid_plan", err.Error())
	}
}

func toAPIDetectionTargets(in []model.DetectionTarget) []detectionTargetRequest {
	out := make([]detectionTargetRequest, 0, len(in))
	for _, target := range in {
		out = append(out, detectionTargetRequest{
			Name:         target.Name,
			URL:          target.URL,
			ExpectMarker: target.ExpectMarker,
		})
	}
	return out
}

func toDetectionPlanResponse(plan model.DetectionPlan) detectionPlanResponse {
	out := detectionPlanResponse{
		ID:              plan.ID,
		Name:            plan.Name,
		ScopeExpression: plan.ScopeExpression,
		Targets:         toAPIDetectionTargets(plan.Targets),
		IntervalSec:     plan.IntervalSec,
		Enabled:         plan.Enabled,
		CreatedAt:       plan.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:       plan.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if plan.LastRunAt != nil {
		out.LastRunAt = plan.LastRunAt.UTC().Format(time.RFC3339)
	}
	if plan.NextRunAt != nil {
		out.NextRunAt = plan.NextRunAt.UTC().Format(time.RFC3339)
	}
	return out
}

var _ = uuid.Nil
