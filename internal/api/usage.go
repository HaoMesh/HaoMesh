package api

import (
	"net/http"
	"time"

	"haomesh/internal/model"
)

// poolUsageResponse is the read-only, tenant-scoped daily usage picture for a
// pool. remainingBytes is null when the pool has no daily quota; exhausted is
// false for unlimited pools.
type poolUsageResponse struct {
	PoolID            string          `json:"poolId"`
	Date              string          `json:"date"`
	DailyQuotaBytes   int64           `json:"dailyQuotaBytes"`
	RateLimitBPS      int64           `json:"rateLimitBps"`
	UploadBytes       int64           `json:"uploadBytes"`
	DownloadBytes     int64           `json:"downloadBytes"`
	TotalBytes        int64           `json:"totalBytes"`
	Connections       int64           `json:"connections"`
	ActiveConnections int64           `json:"activeConnections"`
	RemainingBytes    *int64          `json:"remainingBytes"`
	Exhausted         bool            `json:"exhausted"`
	Users             []poolUsageUser `json:"users"`
}

type poolUsageUser struct {
	Username      string `json:"username"`
	UploadBytes   int64  `json:"uploadBytes"`
	DownloadBytes int64  `json:"downloadBytes"`
	TotalBytes    int64  `json:"totalBytes"`
	Connections   int64  `json:"connections"`
}

// handleGetPoolUsage returns today's UTC usage for one pool. A pool that has
// never seen traffic returns zeros with an empty user list. Invalid and
// cross-tenant ids both return 404 so callers cannot probe other tenants.
func (s *Server) handleGetPoolUsage(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	p, ok := s.requireRuntimePool(w, r, scope)
	if !ok {
		return
	}
	rows, err := s.poolUsage.UsageToday(r.Context(), scope, p.ID)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	active, err := s.poolUsage.ActiveConnections(r.Context(), scope, p.ID)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, buildPoolUsageResponse(p, rows, active))
}

// buildPoolUsageResponse folds a pool's ledger rows into the API shape. Both the
// single-pool and the batch overview handlers use it so the two can never
// disagree about how totals, remaining quota or exhaustion are derived.
func buildPoolUsageResponse(p *model.Pool, rows []model.UsageRow, active int64) poolUsageResponse {
	out := poolUsageResponse{
		PoolID:            p.ID,
		Date:              time.Now().UTC().Format("2006-01-02"),
		DailyQuotaBytes:   p.DailyQuotaBytes,
		RateLimitBPS:      p.RateLimitBPS,
		ActiveConnections: active,
		Users:             make([]poolUsageUser, 0, len(rows)),
	}
	for _, u := range rows {
		out.UploadBytes += u.UploadBytes
		out.DownloadBytes += u.DownloadBytes
		out.Connections += u.Connections
		out.Users = append(out.Users, poolUsageUser{
			Username:      u.Username,
			UploadBytes:   u.UploadBytes,
			DownloadBytes: u.DownloadBytes,
			TotalBytes:    u.TotalBytes(),
			Connections:   u.Connections,
		})
	}
	out.TotalBytes = out.UploadBytes + out.DownloadBytes
	if p.DailyQuotaBytes > 0 {
		remaining := p.DailyQuotaBytes - out.TotalBytes
		if remaining < 0 {
			remaining = 0
		}
		out.RemainingBytes = &remaining
		out.Exhausted = out.TotalBytes >= p.DailyQuotaBytes
	}
	return out
}

// poolOverviewResponse is one pool's runtime and usage picture. The pools page
// previously issued 2 requests per pool; this endpoint returns all of them at
// once.
type poolOverviewResponse struct {
	Pool    *poolResponse          `json:"pool"`
	Runtime *runtimeStatusResponse `json:"runtime"`
	Usage   *poolUsageResponse     `json:"usage"`
}

// handleListPoolOverview returns runtime and today's usage for every pool in
// the tenant in a single round trip. Pools without a runtime binding report
// status "stopped", matching the single-pool endpoint.
func (s *Server) handleListPoolOverview(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	pools, err := s.pools.List(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	bindings, err := s.gatewayAdmin.ListRuntimeBindingsByResource(
		r.Context(), scope, model.RuntimeResourcePool, model.DefaultRuntimeType)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	usageByPool, err := s.poolUsage.UsageTodayByPool(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	activeByPool, err := s.poolUsage.ActiveConnectionsByPool(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}

	out := make(map[string]poolOverviewResponse, len(pools))
	for i := range pools {
		p := &pools[i]
		var binding *model.RuntimeBinding
		if b, ok := bindings[p.ID]; ok {
			binding = &b
		}
		runtime := toRuntimeStatusResponse(p.ID, binding, nil)
		usage := buildPoolUsageResponse(p, usageByPool[p.ID], activeByPool[p.ID])
		poolOut := toPoolResponse(*p)
		out[p.ID] = poolOverviewResponse{Pool: &poolOut, Runtime: &runtime, Usage: &usage}
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"pools": out})
}
