package api

import (
	"haomesh/internal/model"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

type probeSummaryResponse struct {
	Nodes           int     `json:"nodes"`
	Scheduled       int     `json:"scheduled"`
	Leased          int     `json:"leased"`
	Due             int     `json:"due"`
	QueueLagSeconds int     `json:"queueLagSeconds"`
	Probes24h       int     `json:"probes24h"`
	SuccessRate24h  float64 `json:"successRate24h"`
	P95LatencyMS    int     `json:"p95LatencyMs"`
}

type probeTierCountResponse struct {
	Tier  string `json:"tier"`
	Count int    `json:"count"`
}

type probeResultResponse struct {
	ID            int64  `json:"id"`
	NodeID        string `json:"nodeId"`
	Level         int    `json:"level"`
	OK            bool   `json:"ok"`
	LatencyMS     *int   `json:"latencyMs"`
	JitterMS      *int   `json:"jitterMs,omitempty"`
	ThroughputBPS *int64 `json:"throughputBps,omitempty"`
	ExitIP        string `json:"exitIp,omitempty"`
	Country       string `json:"country,omitempty"`
	ASN           *int   `json:"asn,omitempty"`
	IPType        string `json:"ipType,omitempty"`
	DurationMS    int    `json:"durationMs"`
	ErrorCode     string `json:"errorCode,omitempty"`
	ErrorMessage  string `json:"errorMessage,omitempty"`
	ProbedAt      string `json:"probedAt"`
}

type probeTransitionResponse struct {
	NodeID    string `json:"nodeId"`
	FromTier  string `json:"fromTier"`
	ToTier    string `json:"toTier"`
	Reason    string `json:"reason"`
	CreatedAt string `json:"createdAt"`
}

type probeOverviewResponse struct {
	Summary     probeSummaryResponse      `json:"summary"`
	Tiers       []probeTierCountResponse  `json:"tiers"`
	Recent      []probeResultResponse     `json:"recent"`
	Transitions []probeTransitionResponse `json:"transitions"`
}

type probeSourceBudgetResponse struct {
	SourceID    string `json:"sourceId"`
	Name        string `json:"name"`
	NoSpeedtest bool   `json:"noSpeedtest"`
	LimitBytes  *int64 `json:"limitBytes"`
	UsedBytes   int64  `json:"usedBytes"`
}

func (s *Server) handleProbeBudget(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	sources, err := s.probes.SourceUsage(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	_, globalBytes, err := s.probes.Usage(r.Context(), scope, "")
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	out := make([]probeSourceBudgetResponse, 0, len(sources))
	for _, source := range sources {
		out = append(out, probeSourceBudgetResponse{
			SourceID:    source.SourceID,
			Name:        source.Name,
			NoSpeedtest: source.NoSpeedtest,
			LimitBytes:  source.LimitBytes,
			UsedBytes:   source.UsedBytes,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"globalBytes":      globalBytes,
		"globalLimitBytes": s.cfg.ProbeGlobalBudgetBytes,
		"sources":          out,
	})
}

func (s *Server) handleProbeOverview(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	overview, err := s.probes.Overview(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toProbeOverviewResponse(overview))
}

func (s *Server) handleListProbeResults(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_limit", "limit must be a positive integer")
			return
		}
		if n > 500 {
			n = 500
		}
		limit = n
	}
	nodeID := strings.TrimSpace(r.URL.Query().Get("nodeId"))
	if nodeID == "" {
		overview, err := s.probes.Overview(r.Context(), scope)
		if err != nil {
			s.writeStoreError(w, r, err)
			return
		}
		results := overview.RecentResults
		if len(results) > limit {
			results = results[:limit]
		}
		writeJSON(w, http.StatusOK, map[string]any{"probes": toProbeResultResponses(results)})
		return
	}
	if _, err := uuid.Parse(nodeID); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_node_id", "nodeId must be a UUID")
		return
	}
	results, err := s.probes.ListResults(r.Context(), scope, nodeID, limit)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"probes": toProbeResultResponses(results)})
}

func toProbeOverviewResponse(o model.ProbeOverview) probeOverviewResponse {
	summary := probeSummaryResponse{
		Due:             o.DueCount,
		QueueLagSeconds: o.QueueLagSeconds,
		Probes24h:       o.Probes24h,
		SuccessRate24h:  o.SuccessRate24h,
	}
	for _, tier := range o.TierCounts {
		summary.Nodes += tier.Count
	}
	for _, state := range o.ScheduleStates {
		summary.Scheduled += state.Count
		if state.State == "leased" {
			summary.Leased = state.Count
		}
	}
	if o.P95LatencyMS != nil {
		summary.P95LatencyMS = int(*o.P95LatencyMS + 0.5)
	}

	tiers := make([]probeTierCountResponse, 0, len(o.TierCounts))
	for _, tier := range o.TierCounts {
		tiers = append(tiers, probeTierCountResponse{Tier: tier.Tier, Count: tier.Count})
	}
	transitions := make([]probeTransitionResponse, 0, len(o.RecentTransitions))
	for _, tr := range o.RecentTransitions {
		transitions = append(transitions, probeTransitionResponse{
			NodeID:    tr.NodeID,
			FromTier:  tr.FromTier,
			ToTier:    tr.ToTier,
			Reason:    tr.Reason,
			CreatedAt: tr.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	return probeOverviewResponse{
		Summary:     summary,
		Tiers:       tiers,
		Recent:      toProbeResultResponses(o.RecentResults),
		Transitions: transitions,
	}
}

func toProbeResultResponses(results []model.ProbeResult) []probeResultResponse {
	out := make([]probeResultResponse, 0, len(results))
	for _, result := range results {
		out = append(out, probeResultResponse{
			ID:            result.ID,
			NodeID:        result.NodeID,
			Level:         result.Level,
			OK:            result.OK,
			LatencyMS:     result.LatencyMS,
			JitterMS:      result.JitterMS,
			ThroughputBPS: result.ThroughputBPS,
			ExitIP:        result.ExitIP,
			Country:       result.Country,
			ASN:           result.ASN,
			IPType:        result.IPType,
			DurationMS:    result.DurationMS,
			ErrorCode:     result.ErrorCode,
			ErrorMessage:  result.ErrorMessage,
			ProbedAt:      result.ProbedAt.UTC().Format(time.RFC3339),
		})
	}
	return out
}
