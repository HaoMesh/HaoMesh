package api

import (
	"errors"
	"haomesh/internal/model"
	"net/http"
	"time"
)

type savedQueryResponse struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Expression string `json:"expression"`
	CreatedAt  string `json:"createdAt"`
	UpdatedAt  string `json:"updatedAt"`
}

type bulkTagRequest struct {
	NodeIDs []string `json:"nodeIds"`
	Add     []string `json:"add"`
	Remove  []string `json:"remove"`
}

func (s *Server) handleListSavedQueries(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	queries, err := s.workspace.ListQueries(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	out := make([]savedQueryResponse, 0, len(queries))
	for _, q := range queries {
		out = append(out, toSavedQueryResponse(q))
	}
	writeJSON(w, http.StatusOK, map[string]any{"queries": out})
}

func (s *Server) handleBulkTagNodes(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req bulkTagRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if len(req.NodeIDs) == 0 || len(req.NodeIDs) > 1000 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_nodes",
			"nodeIds must contain 1..1000 ids; split larger selections into batches of at most 1000")
		return
	}
	add, err := parseTagKeys(req.Add)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_tag", err.Error())
		return
	}
	remove, err := parseTagKeys(req.Remove)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_tag", err.Error())
		return
	}
	if err := s.catalog.ApplyManualTagsBulk(r.Context(), scope, req.NodeIDs, add, remove); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "one or more nodes not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_tag", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "nodes": len(req.NodeIDs)})
}

func toSavedQueryResponse(q model.SavedQuery) savedQueryResponse {
	return savedQueryResponse{
		ID:         q.ID,
		Name:       q.Name,
		Expression: q.Expression,
		CreatedAt:  q.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:  q.UpdatedAt.UTC().Format(time.RFC3339),
	}
}
