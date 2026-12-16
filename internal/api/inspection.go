package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"haomesh/internal/config"
	"haomesh/internal/detectionplans"
	detectionplansstore "haomesh/internal/detectionplans/storeadapter"
	"haomesh/internal/engine/detection"
	detectionstore "haomesh/internal/engine/detection/storeadapter"
	"haomesh/internal/engine/inspection"
	"haomesh/internal/inspectioncenter"
	inspectioncenterstore "haomesh/internal/inspectioncenter/storeadapter"
	"haomesh/internal/model"
	"haomesh/internal/secret"
	"haomesh/internal/store"
	"haomesh/internal/tenancy"
)

type inspectionResponse struct {
	ID           string                         `json:"id"`
	InspectionID string                         `json:"inspectionId"`
	NodeID       string                         `json:"nodeId"`
	RunID        string                         `json:"runId"`
	Checks       []string                       `json:"checks"`
	Results      map[string]inspection.Response `json:"results,omitempty"`
	Status       string                         `json:"status"`
	CreatedAt    string                         `json:"createdAt"`
	CompletedAt  string                         `json:"completedAt,omitempty"`
}

// inspectionExecutor owns the lazily-created engine. The API-process
// InspectionQueue calls it for every claimed job item.
func newInspectionCenterService(st *store.Store) *inspectioncenter.Service {
	return inspectioncenter.NewService(
		inspectioncenterstore.NewJobs(st),
		inspectioncenterstore.NewSchedules(st),
		inspectioncenterstore.NewPolicies(st),
		inspectioncenterstore.NewInspections(st),
		inspectioncenterstore.NewTenants(st),
	)
}

type inspectionExecutor struct {
	cfg     config.Config
	store   *store.Store
	center  *inspectioncenter.Service
	targets *detectionplans.Service
	logger  *slog.Logger
	mu      sync.Mutex
	engine  *inspection.Engine
	// testEngine is set only by integration tests to avoid launching Mihomo.
	testEngine *inspection.Engine
}

func newInspectionExecutor(cfg config.Config, st *store.Store, logger *slog.Logger) *inspectionExecutor {
	// Tests and embedders construct config.Config directly, so normalize the
	// two D-047 timings here as well as in config.Load.
	if cfg.InspectionStale <= 0 {
		cfg.InspectionStale = model.DefaultInspectionStaleAfter
	}
	if cfg.InspectionExecTimeout <= 0 {
		cfg.InspectionExecTimeout = 10 * time.Minute
	}
	return &inspectionExecutor{
		cfg:     cfg,
		store:   st,
		center:  newInspectionCenterService(st),
		targets: detectionplans.NewService(detectionplansstore.NewTargets(st)),
		logger:  logger,
	}
}

// newDetectionRunner builds the short-lived Mihomo runner shared by inspection
// sessions and ingest node-proxy downloads. It contains no plan scheduler.
func newDetectionRunner(cfg config.Config, st *store.Store, logger *slog.Logger) *detection.Runner {
	box, err := secret.New([]byte(cfg.NodeSecretKey))
	if err != nil && logger != nil {
		logger.Warn("detection secret box unavailable", "error", err)
	}
	return detection.NewRunner(detection.Config{
		Binary:         cfg.ProbeMihomoBin,
		StartupTimeout: cfg.GatewayStartupTimeout,
		RequestTimeout: cfg.ProbeTimeout,
	}, detectionstore.NewNodeSource(st, box), logger)
}

func (e *inspectionExecutor) get() (*inspection.Engine, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.testEngine != nil {
		e.engine = e.testEngine
		return e.engine, nil
	}
	if e.engine != nil {
		return e.engine, nil
	}
	cfg := inspection.Config{
		Timeout:      e.cfg.InspectionTimeout,
		Concurrency:  e.cfg.InspectionConcurrency,
		MaxBodyBytes: detection.DefaultMaxBodyBytes,
	}
	if raw := strings.TrimSpace(e.cfg.InspectionTargetConfig); raw != "" {
		targets := map[string][]string{}
		if err := json.Unmarshal([]byte(raw), &targets); err != nil {
			return nil, fmt.Errorf("INSPECTION_TARGETS_JSON: %w", err)
		}
		cfg.Targets = targets
	}
	if raw := strings.TrimSpace(e.cfg.InspectionAIProviderConfig); raw != "" {
		providers := []inspection.AIProviderTarget{}
		if err := json.Unmarshal([]byte(raw), &providers); err != nil {
			return nil, fmt.Errorf("INSPECTION_AI_PROVIDERS_JSON: %w", err)
		}
		cfg.AIProviders = providers
	}
	runner := newDetectionRunner(e.cfg, e.store, e.logger)
	engine := inspection.New(cfg, func(ctx context.Context, scope tenancy.Scope, nodeID string) (inspection.Provider, error) {
		return runner.StartInspectionSession(ctx, scope, nodeID)
	})
	e.engine = engine
	return engine, nil
}

func (e *inspectionExecutor) forScopeWithPolicy(ctx context.Context, scope tenancy.Scope, policy model.InspectionPolicy, isPaid bool) (*inspection.Engine, error) {
	engine, _, err := e.forScopeWithUnlockTargets(ctx, scope, policy, isPaid, nil)
	return engine, err
}

func (e *inspectionExecutor) filterAIProviders(candidates []inspection.AIProviderTarget, requestedTargets []string) ([]inspection.AIProviderTarget, error) {
	seen := make(map[string]bool)
	selected := make([]inspection.AIProviderTarget, 0, len(requestedTargets))
	for _, reqName := range requestedTargets {
		normalized := strings.ToLower(strings.TrimSpace(reqName))
		if normalized == "" || seen[normalized] {
			continue
		}
		found := false
		for _, prov := range candidates {
			if strings.EqualFold(prov.Name, reqName) || (prov.TagSlug != "" && strings.EqualFold(prov.TagSlug, reqName)) {
				seen[normalized] = true
				selected = append(selected, prov)
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("requested unlock target %q not found in available providers", reqName)
		}
	}
	if len(selected) == 0 {
		return nil, errors.New("no valid unlock targets matched")
	}
	return selected, nil
}

func (e *inspectionExecutor) forScopeWithUnlockTargets(ctx context.Context, scope tenancy.Scope, policy model.InspectionPolicy, isPaid bool, requestedTargets []string) (*inspection.Engine, []inspection.AIProviderTarget, error) {
	if e.testEngine != nil {
		candidates := inspection.DefaultAIProviders
		if len(requestedTargets) > 0 {
			selected, err := e.filterAIProviders(candidates, requestedTargets)
			if err != nil {
				return nil, nil, err
			}
			return e.testEngine, selected, nil
		}
		return e.testEngine, candidates, nil
	}
	if e.store == nil {
		engine, err := e.get()
		return engine, inspection.DefaultAIProviders, err
	}
	grouped, _, err := e.targets.EffectiveTargets(ctx, scope)
	if err != nil {
		engine, err := e.get()
		return engine, inspection.DefaultAIProviders, err
	}
	nodeCheckConcurrency := e.cfg.InspectionConcurrency
	if nodeCheckConcurrency <= 0 || nodeCheckConcurrency > 4 {
		nodeCheckConcurrency = 4
	}
	if isPaid {
		// Paid airport subscriptions run per-check requests strictly serially to
		// prevent triggering simultaneous connection bursts on a single node.
		nodeCheckConcurrency = 1
	}
	cfg := inspection.Config{
		Timeout:            e.cfg.InspectionTimeout,
		Concurrency:        nodeCheckConcurrency,
		MaxBodyBytes:       detection.DefaultMaxBodyBytes,
		StrictConnectivity: policy.StrictConnectivity,
		Targets:            map[string][]string{},
	}
	if raw := strings.TrimSpace(e.cfg.InspectionTargetConfig); raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg.Targets)
	}
	candidates := inspection.DefaultAIProviders
	if unlockList := grouped[model.TargetCategoryUnlock]; len(unlockList) > 0 {
		providers := make([]inspection.AIProviderTarget, 0, len(unlockList))
		for _, item := range unlockList {
			if !item.Enabled {
				continue
			}
			providers = append(providers, inspection.AIProviderTarget{
				Name:         item.Name,
				TagSlug:      item.TagSlug,
				URL:          item.Endpoint,
				ExpectMarker: item.ExpectMarker,
			})
		}
		if len(providers) > 0 {
			candidates = providers
		}
	}
	selectedProviders := candidates
	if len(requestedTargets) > 0 {
		filtered, err := e.filterAIProviders(candidates, requestedTargets)
		if err != nil {
			return nil, nil, err
		}
		selectedProviders = filtered
	}
	cfg.AIProviders = selectedProviders
	if ipList := grouped[model.TargetCategoryIPProfile]; len(ipList) > 0 {
		urls := make([]string, 0, len(ipList))
		for _, item := range ipList {
			if item.Enabled {
				urls = append(urls, item.Endpoint)
			}
		}
		// Always append the built-in enrichment providers after the tenant's
		// selected primary source: ippure (or a custom source) supplies the
		// primary profile, while ip-api/ipwho.is/ipinfo fill proxy flags,
		// domain and geolocation fields that a single provider leaves empty.
		mergedIP := inspection.MergeIPProfileTargets(urls)
		cfg.Targets[inspection.CheckIPProperties] = mergedIP
		cfg.Targets[inspection.CheckGeolocation] = mergedIP
	} else {
		cfg.Targets[inspection.CheckIPProperties] = inspection.DefaultIPProfileTargets()
		cfg.Targets[inspection.CheckGeolocation] = inspection.DefaultIPProfileTargets()
	}
	connURLs := make([]string, 0, 4)
	seenConn := map[string]bool{}
	addConnURL := func(raw string) {
		u := strings.TrimSpace(raw)
		if u == "" || seenConn[u] {
			return
		}
		seenConn[u] = true
		connURLs = append(connURLs, u)
	}
	if latencyList := grouped[model.TargetCategoryLatency]; len(latencyList) > 0 {
		for _, item := range latencyList {
			if item.Enabled {
				addConnURL(item.Endpoint)
			}
		}
	}
	if policy.StrictConnectivity {
		addConnURL(policy.GoogleVerifyURL)
		addConnURL(policy.PayloadVerifyURL)
	}
	if len(connURLs) > 0 {
		cfg.Targets[inspection.CheckConnectivity] = connURLs
	}
	runner := newDetectionRunner(e.cfg, e.store, e.logger)
	return inspection.New(cfg, func(ctx context.Context, scope tenancy.Scope, nodeID string) (inspection.Provider, error) {
		return runner.StartInspectionSession(ctx, scope, nodeID)
	}), selectedProviders, nil
}

func (s *Server) handleListInspections(w http.ResponseWriter, r *http.Request) {
	scope, nodeID, limit, ok := s.parseNodeInspectionListRequest(w, r)
	if !ok {
		return
	}
	items, err := s.inspectCenter.ListInspections(r.Context(), scope, nodeID, limit)
	if err != nil {
		s.writeInspectionError(w, r, err)
		return
	}
	out := make([]inspectionResponse, 0, len(items))
	for _, item := range items {
		out = append(out, toInspectionResponse(item))
	}
	writeJSON(w, http.StatusOK, map[string]any{"inspections": out})
}

func (s *Server) handleRunNodeUnlockCheck(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	nodeID := strings.TrimSpace(r.PathValue("id"))
	if nodeID == "" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_request", "node id is required")
		return
	}
	node, err := s.catalog.GetNode(r.Context(), scope, nodeID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "node not found")
			return
		}
		s.logger.Error("unlock check node lookup", "error", err, "nodeID", nodeID, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "failed to load node")
		return
	}
	var reqBody struct {
		Targets []string `json:"targets"`
	}
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil && !errors.Is(err, io.EOF) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_body", "failed to read request body")
		return
	}
	if len(strings.TrimSpace(string(rawBody))) > 0 {
		if err := json.Unmarshal(rawBody, &reqBody); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_json", "request body must be valid JSON")
			return
		}
	}

	policy, err := s.inspectCenter.GetPolicy(r.Context(), scope)
	if err != nil {
		policy = model.DefaultInspectionPolicy(scope.TenantID)
	}
	execTimeout := s.cfg.InspectionExecTimeout
	if execTimeout <= 0 {
		execTimeout = 2 * time.Minute
	}
	execCtx, cancel := context.WithTimeout(r.Context(), execTimeout)
	defer cancel()

	isPaid := node.SourceCategory == model.SourceCategoryPaidSubscription
	engine, selectedTargets, err := s.inspectionExec.forScopeWithUnlockTargets(execCtx, scope, policy, isPaid, reqBody.Targets)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_targets", err.Error())
		return
	}

	var prevCompleted *model.Inspection
	if prevList, listErr := s.inspectCenter.ListInspections(execCtx, scope, nodeID, 1); listErr == nil && len(prevList) > 0 {
		if prevList[0].Status == model.InspectionStatusCompleted {
			prevCompleted = &prevList[0]
		}
	}

	created, err := s.inspectCenter.CreateInspection(execCtx, scope, nodeID, []string{inspection.CheckAIUnlock}, s.cfg.InspectionStale)
	if err != nil {
		var inProgressErr *store.InspectionInProgressError
		if errors.As(err, &inProgressErr) {
			writeAPIError(w, r, http.StatusConflict, "inspection_in_progress", "another inspection is already running for this node")
			return
		}
		s.logger.Error("unlock check create inspection", "error", err, "nodeID", nodeID)
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "failed to start unlock check")
		return
	}
	marked, err := s.inspectCenter.MarkInspectionRunning(execCtx, scope, created.ID, created.RunID)
	if err != nil || !marked {
		writeAPIError(w, r, http.StatusConflict, "inspection_superseded", "inspection run could not acquire lock")
		return
	}

	targetNames := make([]string, 0, len(selectedTargets))
	for _, tgt := range selectedTargets {
		targetNames = append(targetNames, tgt.Name)
	}

	runResults, runErr := engine.Run(execCtx, scope, nodeID, []string{inspection.CheckAIUnlock})
	if runErr != nil {
		failCtx, failCancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, _ = s.inspectCenter.CompleteInspection(failCtx, scope, created.ID, created.RunID, model.InspectionStatusFailed, nil)
		failCancel()
		writeAPIError(w, r, http.StatusBadGateway, "unlock_check_failed", runErr.Error())
		return
	}

	mergedRaw := make(map[string]json.RawMessage)
	if prevCompleted != nil && len(prevCompleted.Results) > 0 {
		for k, v := range prevCompleted.Results {
			mergedRaw[k] = v
		}
	}

	if newUnlock, ok := runResults[inspection.CheckAIUnlock]; ok {
		mergedPerProvider := make(map[string]any)
		if rawPrevAI, hasPrevAI := mergedRaw[inspection.CheckAIUnlock]; hasPrevAI {
			var prevResp inspection.Response
			if err := json.Unmarshal(rawPrevAI, &prevResp); err == nil && prevResp.Data != nil {
				if prevMap, ok := prevResp.Data["perProvider"].(map[string]any); ok {
					for provName, provVal := range prevMap {
						mergedPerProvider[provName] = provVal
					}
				}
			}
		}
		if newUnlock.Data != nil {
			if rawNew, err := json.Marshal(newUnlock.Data["perProvider"]); err == nil {
				var newMap map[string]any
				if err := json.Unmarshal(rawNew, &newMap); err == nil {
					for provName, provVal := range newMap {
						mergedPerProvider[provName] = provVal
					}
				}
			}
		}
		granted := 0
		for _, val := range mergedPerProvider {
			if m, ok := val.(map[string]any); ok {
				if st, _ := m["status"].(string); st == inspection.StatusOK || st == "granted" {
					granted++
				}
			}
		}
		overall := inspection.StatusUnknown
		if granted > 0 {
			overall = inspection.StatusOK
		}
		mergedAIResp := inspection.Response{
			Status: overall,
			Data: map[string]any{
				"perProvider": mergedPerProvider,
				"granted":     granted,
				"total":       len(mergedPerProvider),
			},
			Evidence: newUnlock.Evidence,
		}
		if len(mergedPerProvider) > 0 {
			mergedAIResp.Evidence = fmt.Sprintf("%s: %d/%d granted", overall, granted, len(mergedPerProvider))
		}
		if encodedAI, err := json.Marshal(mergedAIResp); err == nil {
			mergedRaw[inspection.CheckAIUnlock] = encodedAI
		}
	}

	finishCtx, finishCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer finishCancel()
	completed, err := s.inspectCenter.CompleteInspection(finishCtx, scope, created.ID, created.RunID, model.InspectionStatusCompleted, mergedRaw)
	if err != nil {
		s.logger.Error("unlock check complete inspection", "error", err, "inspectionID", created.ID)
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "failed to store unlock check results")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"inspection":     toInspectionResponse(*completed),
		"checkedTargets": targetNames,
	})
}

func (s *Server) handleListInspectionRuns(w http.ResponseWriter, r *http.Request) {
	scope, nodeID, limit, ok := s.parseNodeInspectionListRequest(w, r)
	if !ok {
		return
	}
	runs, err := s.inspectCenter.ListInspectionRuns(r.Context(), scope, nodeID, limit)
	if err != nil {
		s.writeInspectionError(w, r, err)
		return
	}
	out := make([]inspectionResponse, 0, len(runs))
	for _, run := range runs {
		out = append(out, toInspectionResponse(run))
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"runs": out})
}

func (s *Server) parseNodeInspectionListRequest(w http.ResponseWriter, r *http.Request) (tenancy.Scope, string, int, bool) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return tenancy.Scope{}, "", 0, false
	}
	nodeID := r.PathValue("id")
	exists, err := s.inspectCenter.ExistsNode(r.Context(), scope, nodeID)
	if err != nil {
		s.logger.Error("inspection node lookup", "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		return tenancy.Scope{}, "", 0, false
	}
	if !exists {
		writeAPIError(w, r, http.StatusNotFound, "not_found", "node not found")
		return tenancy.Scope{}, "", 0, false
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_limit", "limit must be between 1 and 100")
			return tenancy.Scope{}, "", 0, false
		}
		limit = parsed
	}
	return scope, nodeID, limit, true
}

func (s *Server) writeInspectionError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, model.ErrNotFound) {
		writeAPIError(w, r, http.StatusNotFound, "not_found", "inspection not found")
		return
	}
	s.logger.Error("inspection API error", "error", err, "request_id", requestIDFrom(r.Context()))
	writeAPIError(w, r, http.StatusBadRequest, "invalid_inspection", err.Error())
}

func toInspectionResponse(item model.Inspection) inspectionResponse {
	out := inspectionResponse{
		ID: item.ID, InspectionID: item.ID, NodeID: item.NodeID, RunID: item.RunID, Checks: item.Checks,
		Status: item.Status, CreatedAt: item.CreatedAt.UTC().Format(time.RFC3339),
	}
	if item.CompletedAt != nil {
		out.CompletedAt = item.CompletedAt.UTC().Format(time.RFC3339)
	}
	if len(item.Results) > 0 {
		out.Results = make(map[string]inspection.Response, len(item.Results))
		for id, raw := range item.Results {
			var check inspection.Response
			if err := json.Unmarshal(raw, &check); err == nil {
				out.Results[id] = check
			}
		}
	}
	if out.Checks == nil {
		out.Checks = []string{}
	}
	return out
}
