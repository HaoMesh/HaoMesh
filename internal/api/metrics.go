package api

import (
	"net/http"
	"time"

	"haomesh/internal/metrics"
)

func withHTTPMetrics(registry *metrics.Registry, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		registry.IncInFlight()
		defer func() {
			registry.DecInFlight()
			// SSE streams stay open for minutes; treating their lifetime as
			// request latency would distort the HTTP histogram. They still
			// count toward in-flight requests.
			if r.URL.Path != "/api/v1/events" {
				registry.Observe(r.Method, rec.status, time.Since(start))
			}
		}()
		next.ServeHTTP(rec, r)
	})
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	extra := map[string]float64{"haomesh_database_up": 0}
	if s.store != nil {
		if err := s.store.Ping(r.Context()); err == nil {
			extra["haomesh_database_up"] = 1
			if counts, err := s.store.OperationalCounts(r.Context()); err == nil {
				extra["haomesh_nodes_total"] = float64(counts.Nodes)
				extra["haomesh_nodes_enabled_total"] = float64(counts.EnabledNodes)
				extra["haomesh_sources_total"] = float64(counts.Sources)
				extra["haomesh_sources_enabled_total"] = float64(counts.EnabledSources)
				extra["haomesh_pools_total"] = float64(counts.Pools)
				extra["haomesh_pools_enabled_total"] = float64(counts.EnabledPools)
				extra["haomesh_shares_total"] = float64(counts.Shares)
				extra["haomesh_shares_active"] = float64(counts.ActiveShares)
				extra["haomesh_detection_plans_total"] = float64(counts.DetectionPlans)
				extra["haomesh_detection_results_total"] = float64(counts.DetectionResults)
				extra["haomesh_probe_results_24h_total"] = float64(counts.ProbeResults24h)
			} else {
				extra["haomesh_metrics_query_error"] = 1
				s.logger.Warn("metrics query failed", "error", err, "request_id", requestIDFrom(r.Context()))
			}
		}
	}
	s.metrics.Write(w, extra)
}
