package api

import (
	"errors"
	"haomesh/internal/model"
	"net/http"
	"time"

	"github.com/google/uuid"
)

type createHostRequest struct {
	Hostname    string `json:"hostname"`
	IP          string `json:"ip"`
	Resolver    string `json:"resolver"`
	Scope       string `json:"scope"`
	ScopeID     string `json:"scopeId"`
	Enabled     *bool  `json:"enabled"`
	Note        string `json:"note"`
	SourceLabel string `json:"sourceLabel"`
	SourceURL   string `json:"sourceUrl"`
}

type updateHostRequest struct {
	Hostname    *string `json:"hostname"`
	IP          *string `json:"ip"`
	Resolver    *string `json:"resolver"`
	Scope       *string `json:"scope"`
	ScopeID     *string `json:"scopeId"`
	Enabled     *bool   `json:"enabled"`
	Note        *string `json:"note"`
	SourceLabel *string `json:"sourceLabel"`
	SourceURL   *string `json:"sourceUrl"`
}

type hostResponse struct {
	ID             string `json:"id"`
	Hostname       string `json:"hostname"`
	IP             string `json:"ip"`
	Resolver       string `json:"resolver,omitempty"`
	Scope          string `json:"scope"`
	ScopeID        string `json:"scopeId,omitempty"`
	Enabled        bool   `json:"enabled"`
	Note           string `json:"note"`
	SourceLabel    string `json:"sourceLabel,omitempty"`
	SourceURL      string `json:"sourceUrl,omitempty"`
	SourceSyncedAt string `json:"sourceSyncedAt,omitempty"`
	CreatedAt      string `json:"createdAt"`
	UpdatedAt      string `json:"updatedAt"`
}

func (s *Server) handleListHosts(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	s.ensureBuiltinDefaults(r.Context(), scope)
	entries, err := s.hosts.List(r.Context(), scope)
	if err != nil {
		s.logger.Error("list host entries", "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		return
	}
	out := make([]hostResponse, 0, len(entries))
	for _, e := range entries {
		out = append(out, toHostResponse(e))
	}
	writeJSON(w, http.StatusOK, map[string]any{"hosts": out})
}

func (s *Server) handleCreateHost(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req createHostRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	created, err := s.hosts.Create(r.Context(), scope, model.CreateHostInput{
		Hostname:    req.Hostname,
		IP:          req.IP,
		Resolver:    req.Resolver,
		Scope:       req.Scope,
		ScopeID:     req.ScopeID,
		Enabled:     enabled,
		Note:        req.Note,
		SourceLabel: req.SourceLabel,
		SourceURL:   req.SourceURL,
	})
	if err != nil {
		s.writeHostError(w, r, err, true)
		return
	}
	writeJSON(w, http.StatusCreated, toHostResponse(*created))
}

func (s *Server) handleUpdateHost(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_id", "host entry id must be a UUID")
		return
	}
	var req updateHostRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	updated, err := s.hosts.Update(r.Context(), scope, id, model.UpdateHostInput{
		Hostname:    req.Hostname,
		IP:          req.IP,
		Resolver:    req.Resolver,
		Scope:       req.Scope,
		ScopeID:     req.ScopeID,
		Enabled:     req.Enabled,
		Note:        req.Note,
		SourceLabel: req.SourceLabel,
		SourceURL:   req.SourceURL,
	})
	if err != nil {
		s.writeHostError(w, r, err, false)
		return
	}
	writeJSON(w, http.StatusOK, toHostResponse(*updated))
}

func (s *Server) handleDeleteHost(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_id", "host entry id must be a UUID")
		return
	}
	if err := s.hosts.Delete(r.Context(), scope, id); err != nil {
		s.writeHostError(w, r, err, false)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) writeHostError(w http.ResponseWriter, r *http.Request, err error, creating bool) {
	switch {
	case errors.Is(err, model.ErrInvalidHostname):
		writeAPIError(w, r, http.StatusBadRequest, "invalid_hostname", err.Error())
	case errors.Is(err, model.ErrInvalidHostIP):
		writeAPIError(w, r, http.StatusBadRequest, "invalid_ip", err.Error())
	case errors.Is(err, model.ErrInvalidHostScope):
		writeAPIError(w, r, http.StatusBadRequest, "invalid_scope", err.Error())
	case errors.Is(err, model.ErrInvalidHostNote):
		writeAPIError(w, r, http.StatusBadRequest, "invalid_note", err.Error())
	case errors.Is(err, model.ErrInvalidHostResolver):
		writeAPIError(w, r, http.StatusBadRequest, "invalid_resolver", err.Error())
	case errors.Is(err, model.ErrHostExists):
		writeAPIError(w, r, http.StatusConflict, "host_exists",
			"a host entry with this hostname and scope already exists")
	case errors.Is(err, model.ErrHostScopeTargetNotFound):
		writeAPIError(w, r, http.StatusNotFound, "scope_target_not_found",
			"pool or share target not found in this tenant")
	case errors.Is(err, model.ErrNotFound):
		if creating {
			writeAPIError(w, r, http.StatusNotFound, "scope_target_not_found",
				"pool or share target not found in this tenant")
			return
		}
		writeAPIError(w, r, http.StatusNotFound, "not_found", "host entry not found")
	default:
		s.logger.Error("host entry request", "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}

func toHostResponse(e model.HostEntry) hostResponse {
	resp := hostResponse{
		ID:          e.ID,
		Hostname:    e.Hostname,
		IP:          e.IP,
		Resolver:    e.Resolver,
		Scope:       e.Scope,
		ScopeID:     e.ScopeID,
		Enabled:     e.Enabled,
		Note:        e.Note,
		SourceLabel: e.SourceLabel,
		SourceURL:   e.SourceURL,
		CreatedAt:   e.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:   e.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if e.SourceSyncedAt != nil && !e.SourceSyncedAt.IsZero() {
		resp.SourceSyncedAt = e.SourceSyncedAt.UTC().Format(time.RFC3339)
	}
	return resp
}
