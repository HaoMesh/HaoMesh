package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"nodehub/internal/model"
	"nodehub/internal/pool"
	"nodehub/internal/secret"
	"nodehub/internal/tenancy"
)

// runtimeStatusResponse is the desired-state view of a pool's gateway runtime.
// It never contains rendered YAML, inbound credentials or node credentials.
type runtimeStatusResponse struct {
	PoolID          string `json:"poolId"`
	Status          string `json:"status"`
	DesiredAction   string `json:"desiredAction"`
	ConfigVersionID string `json:"configVersionId"`
	Version         int    `json:"version"`
	Checksum        string `json:"checksum"`
	RuntimeID       string `json:"runtimeId"`
	LastError       string `json:"lastError"`
	LastHealthAt    string `json:"lastHealthAt"`
	UpdatedAt       string `json:"updatedAt"`
}

// runtimeEventResponse is one immutable gateway desired-state or observed
// lifecycle event for a pool runtime. Never contains config YAML or creds.
type runtimeEventResponse struct {
	ID              string `json:"id"`
	PoolID          string `json:"poolId"`
	PoolName        string `json:"poolName"`
	Engine          string `json:"engine"`
	Action          string `json:"action"`
	Status          string `json:"status"`
	ConfigVersionID string `json:"configVersionId"`
	Version         int    `json:"version"`
	RuntimeID       string `json:"runtimeId"`
	Message         string `json:"message"`
	OccurredAt      string `json:"occurredAt"`
}

type runtimeEventsResponse struct {
	Events []runtimeEventResponse `json:"events"`
}

// requireRuntimePool resolves the path id to a tenant-scoped pool or writes the
// appropriate error. Invalid and absent ids both return 404 so callers cannot
// probe another tenant's ids.
func (s *Server) requireRuntimePool(w http.ResponseWriter, r *http.Request, scope tenancy.Scope) (*model.Pool, bool) {
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		writeAPIError(w, r, http.StatusNotFound, "not_found", "pool not found")
		return nil, false
	}
	p, err := s.gatewayAdmin.GetPool(r.Context(), scope, id)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "pool not found")
			return nil, false
		}
		s.writeStoreError(w, r, err)
		return nil, false
	}
	return p, true
}

// handleListPoolRuntimeEvents returns the newest gateway lifecycle events for
// the tenant, optionally filtered to one pool via poolId.
func (s *Server) handleListPoolRuntimeEvents(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	limit := model.DefaultRuntimeEventLimit
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > model.MaxRuntimeEventLimit {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_limit",
				"limit must be between 1 and 100")
			return
		}
		limit = n
	}
	poolID := strings.TrimSpace(r.URL.Query().Get("poolId"))
	if poolID != "" {
		if _, err := uuid.Parse(poolID); err != nil {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "pool not found")
			return
		}
		if _, err := s.gatewayAdmin.GetPool(r.Context(), scope, poolID); err != nil {
			if errors.Is(err, model.ErrNotFound) {
				writeAPIError(w, r, http.StatusNotFound, "not_found", "pool not found")
				return
			}
			s.writeStoreError(w, r, err)
			return
		}
	}

	events, err := s.gatewayAdmin.ListRuntimeEvents(
		r.Context(), scope, model.RuntimeResourcePool, poolID, limit)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	out := runtimeEventsResponse{Events: make([]runtimeEventResponse, 0, len(events))}
	for _, ev := range events {
		out.Events = append(out.Events, runtimeEventResponse{
			ID:              ev.ID,
			PoolID:          ev.ResourceID,
			PoolName:        ev.ResourceName,
			Engine:          ev.Engine,
			Action:          ev.Action,
			Status:          ev.Status,
			ConfigVersionID: ev.ConfigVersionID,
			Version:         ev.Version,
			RuntimeID:       ev.RuntimeID,
			Message:         ev.Message,
			OccurredAt:      ev.OccurredAt.UTC().Format(time.RFC3339),
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// handleGetPoolRuntime returns desired state. A pool with no binding is reported
// as stopped with zero version and empty ids; it does not imply the gateway is
// actually healthy.
func (s *Server) handleGetPoolRuntime(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	p, ok := s.requireRuntimePool(w, r, scope)
	if !ok {
		return
	}
	binding, err := s.gatewayAdmin.GetRuntimeBinding(r.Context(), scope, model.RuntimeResourcePool, p.ID, model.DefaultRuntimeType)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeRuntimeStatus(w, http.StatusOK, toRuntimeStatusResponse(p.ID, nil, nil))
			return
		}
		s.writeStoreError(w, r, err)
		return
	}
	var cv *model.ConfigVersion
	if binding.ConfigVersionID != "" {
		// A version reference can be cleared by FK on delete; a lookup miss
		// degrades to version 0 rather than failing the status endpoint.
		cv, _ = s.gatewayAdmin.GetConfigVersion(r.Context(), scope, binding.ConfigVersionID)
	}
	writeRuntimeStatus(w, http.StatusOK, toRuntimeStatusResponse(p.ID, binding, cv))
}

// handleApplyPoolRuntime compiles the current pool, seals the YAML as a draft
// config version, and records desired_action=apply. It never starts an engine:
// the separate gateway process observes the pending binding.
func (s *Server) handleApplyPoolRuntime(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	p, ok := s.requireRuntimePool(w, r, scope)
	if !ok {
		return
	}

	// Build the box before rendering so a missing key reports 503 rather than a
	// generic internal error.
	if _, err := secret.New([]byte(s.cfg.NodeSecretKey)); err != nil {
		s.writeRuntimeUnavailable(w, r, p.ID, "encrypt", err)
		return
	}

	preview, err := s.renderPoolRuntime(r.Context(), scope, p)
	if err != nil {
		if errors.Is(err, pool.ErrEmptyPool) {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "pool_empty", "pool has no eligible nodes; import or enable nodes first")
			return
		}
		if errors.Is(err, pool.ErrRouteTargetEmpty) {
			writeAPIError(w, r, http.StatusUnprocessableEntity, "route_target_empty", err.Error())
			return
		}
		s.logger.Error("render pool runtime config", "pool_id", p.ID, "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		return
	}

	binding, cv, err := s.storePoolRuntimeApply(r.Context(), scope, p, preview.Content)
	if err != nil {
		s.writeRuntimeUnavailable(w, r, p.ID, "store runtime apply", err)
		return
	}
	writeRuntimeStatus(w, http.StatusAccepted, toRuntimeStatusResponse(p.ID, binding, cv))
}

// handleRollbackPoolRuntime records desired_action=rollback to the newest
// superseded/rolled-back version. It never applies anything itself.
func (s *Server) handleRollbackPoolRuntime(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	p, ok := s.requireRuntimePool(w, r, scope)
	if !ok {
		return
	}
	candidate, err := s.gatewayAdmin.RollbackCandidate(r.Context(), scope,
		model.RuntimeResourcePool, p.ID, model.ConfigEngineMihomo)
	if err != nil {
		if errors.Is(err, model.ErrNoRollbackVersion) {
			writeAPIError(w, r, http.StatusConflict, "no_rollback_version", "no previous config version is available to roll back to")
			return
		}
		s.writeStoreError(w, r, err)
		return
	}
	binding, err := s.gatewayAdmin.RequestRuntimeAction(r.Context(), scope,
		model.RuntimeResourcePool, p.ID, model.RuntimeActionRollback, candidate.ID)
	if err != nil {
		s.writeRuntimeUnavailable(w, r, p.ID, "store runtime action", err)
		return
	}
	writeRuntimeStatus(w, http.StatusAccepted, toRuntimeStatusResponse(p.ID, binding, candidate))
}

// handleStopPoolRuntime records desired_action=stop while retaining the last
// config version reference for status display.
func (s *Server) handleStopPoolRuntime(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	p, ok := s.requireRuntimePool(w, r, scope)
	if !ok {
		return
	}
	var versionID string
	existing, err := s.gatewayAdmin.GetRuntimeBinding(r.Context(), scope,
		model.RuntimeResourcePool, p.ID, model.DefaultRuntimeType)
	switch {
	case err == nil:
		versionID = existing.ConfigVersionID
	case errors.Is(err, model.ErrNotFound):
		// A never-applied pool can still be marked stopped.
	default:
		s.writeStoreError(w, r, err)
		return
	}

	binding, err := s.gatewayAdmin.RequestRuntimeAction(r.Context(), scope,
		model.RuntimeResourcePool, p.ID, model.RuntimeActionStop, versionID)
	if err != nil {
		s.writeRuntimeUnavailable(w, r, p.ID, "store runtime action", err)
		return
	}
	var cv *model.ConfigVersion
	if binding.ConfigVersionID != "" {
		cv, _ = s.gatewayAdmin.GetConfigVersion(r.Context(), scope, binding.ConfigVersionID)
	}
	writeRuntimeStatus(w, http.StatusAccepted, toRuntimeStatusResponse(p.ID, binding, cv))
}

func (s *Server) writeRuntimeUnavailable(w http.ResponseWriter, r *http.Request, poolID, action string, err error) {
	s.logger.Error("pool runtime control plane failure", "pool_id", poolID, "action", action,
		"error", err, "request_id", requestIDFrom(r.Context()))
	writeAPIError(w, r, http.StatusServiceUnavailable, "runtime_unavailable",
		"control plane could not store runtime desired state")
}

// renderPoolRuntime uses the route-aware multi-pool renderer when the tenant
// has route rules; otherwise the P4 single-pool preview remains unchanged.
func (s *Server) renderPoolRuntime(ctx context.Context, scope tenancy.Scope, target *model.Pool) (*pool.Preview, error) {
	rules, err := s.gatewayAdmin.ListEnabledRulesByRuleSet(ctx, scope, target.RouteRuleSetID)
	if err != nil {
		return nil, err
	}
	if len(rules) == 0 {
		return s.poolService().Render(ctx, target)
	}
	all, err := s.gatewayAdmin.ListPools(ctx, scope)
	if err != nil {
		return nil, err
	}
	chains, err := s.gatewayAdmin.ListChains(ctx, scope)
	if err != nil {
		return nil, err
	}
	policyGroups := model.BuiltinPolicyGroups()
	if s.templates != nil {
		if tpl, err := s.templates.Get(ctx, scope); err == nil && len(tpl.PolicyGroups) > 0 {
			policyGroups = tpl.PolicyGroups
		}
	}
	return s.poolService().RenderGatewayWithPolicyGroups(ctx, target, all, chains, rules, policyGroups)
}

func (s *Server) storePoolRuntimeApply(ctx context.Context, scope tenancy.Scope, target *model.Pool, content []byte) (*model.RuntimeBinding, *model.ConfigVersion, error) {
	box, err := secret.New([]byte(s.cfg.NodeSecretKey))
	if err != nil {
		return nil, nil, err
	}
	versionID := uuid.NewString()
	ciphertext, nonce, keyVersion, err := box.Seal(content,
		secret.ConfigVersionAssociatedData(scope.TenantID, versionID))
	if err != nil {
		return nil, nil, err
	}
	sum := sha256.Sum256(content)
	cv, err := s.gatewayAdmin.CreateConfigVersion(ctx, scope, model.CreateConfigVersionInput{
		ID:                versionID,
		ResourceType:      model.RuntimeResourcePool,
		ResourceID:        target.ID,
		Engine:            model.ConfigEngineMihomo,
		ContentCiphertext: ciphertext,
		ContentNonce:      nonce,
		KeyVersion:        keyVersion,
		Checksum:          hex.EncodeToString(sum[:]),
	})
	if err != nil {
		return nil, nil, err
	}
	binding, err := s.gatewayAdmin.RequestRuntimeAction(ctx, scope,
		model.RuntimeResourcePool, target.ID, model.RuntimeActionApply, cv.ID)
	if err != nil {
		return nil, nil, err
	}
	return binding, cv, nil
}

func writeRuntimeStatus(w http.ResponseWriter, status int, out runtimeStatusResponse) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, out)
}

// toRuntimeStatusResponse merges a binding with its config version. With no
// binding the result is the explicit stopped/zero state.
func toRuntimeStatusResponse(poolID string, b *model.RuntimeBinding, cv *model.ConfigVersion) runtimeStatusResponse {
	out := runtimeStatusResponse{
		PoolID:        poolID,
		Status:        model.RuntimeStatusStopped,
		DesiredAction: model.RuntimeActionStop,
	}
	if b != nil {
		out.Status = b.Status
		out.DesiredAction = b.DesiredAction
		out.ConfigVersionID = b.ConfigVersionID
		out.RuntimeID = b.RuntimeID
		out.LastError = b.LastError
		if b.LastHealthAt != nil {
			out.LastHealthAt = b.LastHealthAt.UTC().Format(time.RFC3339)
		}
		if !b.UpdatedAt.IsZero() {
			out.UpdatedAt = b.UpdatedAt.UTC().Format(time.RFC3339)
		}
	}
	if cv != nil {
		out.ConfigVersionID = cv.ID
		out.Version = cv.Version
		out.Checksum = cv.Checksum
	}
	return out
}
