package api

import (
	"net/http"
	"nodehub/internal/model"
	"strconv"
	"strings"
	"time"
)

// poolConnectionResponse is one gateway connection snapshot. Optional
// timestamps are omitted when the controller never reported them. active is
// derived from endedAt being absent.
type poolConnectionResponse struct {
	ConnectionID  string  `json:"connectionId"`
	Username      string  `json:"username"`
	StartedAt     *string `json:"startedAt,omitempty"`
	LastSeenAt    string  `json:"lastSeenAt"`
	EndedAt       *string `json:"endedAt,omitempty"`
	UploadBytes   int64   `json:"uploadBytes"`
	DownloadBytes int64   `json:"downloadBytes"`
	TotalBytes    int64   `json:"totalBytes"`
	Active        bool    `json:"active"`
}

type poolConnectionsResponse struct {
	Connections []poolConnectionResponse `json:"connections"`
}

// handleListPoolConnections returns the most recently seen connections for one
// pool. Invalid and cross-tenant pool ids both return 404 so callers cannot
// probe another tenant. Logs are read-only and never include credentials or
// destinations beyond the controller-reported username.
func (s *Server) handleListPoolConnections(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	p, ok := s.requireRuntimePool(w, r, scope)
	if !ok {
		return
	}

	limit := model.DefaultConnectionLogLimit
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > model.MaxConnectionLogLimit {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_limit",
				"limit must be between 1 and 500")
			return
		}
		limit = n
	}

	logs, err := s.poolUsage.RecentConnections(r.Context(), scope, p.ID, limit)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}

	out := poolConnectionsResponse{Connections: make([]poolConnectionResponse, 0, len(logs))}
	for _, entry := range logs {
		out.Connections = append(out.Connections, toPoolConnectionResponse(entry))
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

func toPoolConnectionResponse(c model.ConnectionLog) poolConnectionResponse {
	out := poolConnectionResponse{
		ConnectionID:  c.ConnectionID,
		Username:      c.Username,
		LastSeenAt:    c.LastSeenAt.UTC().Format(time.RFC3339),
		UploadBytes:   c.UploadBytes,
		DownloadBytes: c.DownloadBytes,
		TotalBytes:    c.TotalBytes(),
		Active:        c.EndedAt == nil,
	}
	out.StartedAt = formatOptionalTime(c.StartedAt)
	out.EndedAt = formatOptionalTime(c.EndedAt)
	return out
}

func formatOptionalTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}
