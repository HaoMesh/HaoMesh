package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"haomesh/internal/model"
)

type nodeGroupResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	SortOrder int    `json:"sortOrder"`
	NodeCount int    `json:"nodeCount"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

type createNodeGroupRequest struct {
	Name      string `json:"name"`
	Color     string `json:"color"`
	SortOrder int    `json:"sortOrder"`
}

type updateNodeGroupRequest struct {
	Name      *string `json:"name"`
	Color     *string `json:"color"`
	SortOrder *int    `json:"sortOrder"`
}

type nodeGroupMembersRequest struct {
	NodeIDs []string `json:"nodeIds"`
	Action  string   `json:"action"`
}

func toNodeGroupResponse(g model.NodeGroup) nodeGroupResponse {
	return nodeGroupResponse{
		ID: g.ID, Name: g.Name, Color: g.Color, SortOrder: g.SortOrder, NodeCount: g.NodeCount,
		CreatedAt: g.CreatedAt.UTC().Format(time.RFC3339), UpdatedAt: g.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func (s *Server) handleListNodeGroups(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	groups, err := s.appSvc.ListNodeGroups(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	out := make([]nodeGroupResponse, 0, len(groups))
	for _, g := range groups {
		out = append(out, toNodeGroupResponse(g))
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": out})
}

func (s *Server) handleCreateNodeGroup(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req createNodeGroupRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	group, err := s.appSvc.CreateNodeGroup(r.Context(), scope, model.CreateNodeGroupInput{
		Name: req.Name, Color: req.Color, SortOrder: req.SortOrder,
	})
	if err != nil {
		s.writeNodeGroupError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toNodeGroupResponse(*group))
}

func (s *Server) handleUpdateNodeGroup(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req updateNodeGroupRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	group, err := s.appSvc.UpdateNodeGroup(r.Context(), scope, r.PathValue("id"), model.UpdateNodeGroupInput{
		Name: req.Name, Color: req.Color, SortOrder: req.SortOrder,
	})
	if err != nil {
		s.writeNodeGroupError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toNodeGroupResponse(*group))
}

func (s *Server) handleDeleteNodeGroup(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	if err := s.appSvc.DeleteNodeGroup(r.Context(), scope, r.PathValue("id")); err != nil {
		s.writeNodeGroupError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListNodeGroupMembers(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	ids, err := s.appSvc.ListNodeGroupMembers(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		s.writeNodeGroupError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodeIds": ids})
}

func (s *Server) handleNodeGroupMembers(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req nodeGroupMembersRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if len(req.NodeIDs) == 0 || len(req.NodeIDs) > 5000 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_node_ids", "nodeIds must contain between 1 and 5000 entries")
		return
	}
	var affected int
	var err error
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "add":
		affected, err = s.appSvc.AddNodeGroupMembers(r.Context(), scope, r.PathValue("id"), req.NodeIDs)
	case "remove":
		affected, err = s.appSvc.RemoveNodeGroupMembers(r.Context(), scope, r.PathValue("id"), req.NodeIDs)
	default:
		writeAPIError(w, r, http.StatusBadRequest, "invalid_action", "action must be add or remove")
		return
	}
	if err != nil {
		s.writeNodeGroupError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "nodes": affected})
}

func (s *Server) writeNodeGroupError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrNodeGroupNameTaken):
		writeAPIError(w, r, http.StatusConflict, "node_group_name_taken", err.Error())
	case errors.Is(err, model.ErrInvalidNodeGroup):
		writeAPIError(w, r, http.StatusBadRequest, "invalid_node_group", err.Error())
	case errors.Is(err, model.ErrNotFound):
		writeAPIError(w, r, http.StatusNotFound, "not_found", "node group not found")
	default:
		s.writeStoreError(w, r, err)
	}
}
