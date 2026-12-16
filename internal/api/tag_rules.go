package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"haomesh/internal/model"
	"haomesh/internal/query"
)

type createTagRuleRequest struct {
	Name      string   `json:"name"`
	Condition string   `json:"condition"`
	Add       []string `json:"add"`
	Remove    []string `json:"remove"`
	Priority  *int     `json:"priority"`
	Enabled   *bool    `json:"enabled"`
}

type updateTagRuleRequest struct {
	Name      *string   `json:"name"`
	Condition *string   `json:"condition"`
	Add       *[]string `json:"add"`
	Remove    *[]string `json:"remove"`
	Priority  *int      `json:"priority"`
	Enabled   *bool     `json:"enabled"`
}

type tagRulePriorityRequest struct {
	ID       string `json:"id"`
	Priority int    `json:"priority"`
}

type tagRuleResponse struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Condition string   `json:"condition"`
	Add       []string `json:"add"`
	Remove    []string `json:"remove"`
	Priority  int      `json:"priority"`
	Enabled   bool     `json:"enabled"`
	CreatedAt string   `json:"createdAt"`
	UpdatedAt string   `json:"updatedAt"`
}

type applyTagRulesResponse struct {
	MatchedNodes int `json:"matchedNodes"`
	Added        int `json:"added"`
	Removed      int `json:"removed"`
}

func (s *Server) handleListTagRules(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	listed, err := s.ruleSvc.List(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	out := make([]tagRuleResponse, 0, len(listed))
	for _, rule := range listed {
		out = append(out, toTagRuleResponse(rule))
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": out})
}

func (s *Server) handleCreateTagRule(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req createTagRuleRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_name", "tag rule name is required")
		return
	}
	condition := strings.TrimSpace(req.Condition)
	if condition == "" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_condition", "tag rule condition is required")
		return
	}
	if _, _, err := query.Build(condition, 2); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_condition", err.Error())
		return
	}
	add, err := parseTagKeyList(req.Add)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_add", err.Error())
		return
	}
	remove, err := parseTagKeyList(req.Remove)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_remove", err.Error())
		return
	}
	if err := model.ValidateRuleTagActions(add, remove); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_actions", err.Error())
		return
	}
	if req.Priority != nil && (*req.Priority < model.MinTagRulePriority || *req.Priority > model.MaxTagRulePriority) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_priority", "priority must be between -1000 and 1000")
		return
	}

	created, err := s.ruleSvc.Create(r.Context(), scope, model.CreateTagRuleInput{
		Name:      name,
		Condition: condition,
		Add:       add,
		Remove:    remove,
		Priority:  req.Priority,
		Enabled:   req.Enabled,
	})
	if err != nil {
		if errors.Is(err, model.ErrRuleNameExists) {
			writeAPIError(w, r, http.StatusConflict, "name_taken", "another tag rule in this tenant already uses that name")
			return
		}
		s.logger.Error("create tag rule", "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusBadRequest, "invalid_rule", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, toTagRuleResponse(*created))
}

func (s *Server) handleUpdateTagRule(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req updateTagRuleRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Name == nil && req.Condition == nil && req.Add == nil && req.Remove == nil &&
		req.Priority == nil && req.Enabled == nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_update", "at least one field is required")
		return
	}

	in := model.UpdateTagRuleInput{
		Name:      req.Name,
		Condition: req.Condition,
		Priority:  req.Priority,
		Enabled:   req.Enabled,
	}
	if req.Add != nil {
		add, err := parseTagKeyList(*req.Add)
		if err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_add", err.Error())
			return
		}
		in.Add = &add
	}
	if req.Remove != nil {
		remove, err := parseTagKeyList(*req.Remove)
		if err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_remove", err.Error())
			return
		}
		in.Remove = &remove
	}

	updated, err := s.ruleSvc.Update(r.Context(), scope, r.PathValue("id"), in)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "tag rule not found")
			return
		}
		if errors.Is(err, model.ErrRuleNameExists) {
			writeAPIError(w, r, http.StatusConflict, "name_taken", "another tag rule in this tenant already uses that name")
			return
		}
		s.logger.Error("update tag rule", "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusBadRequest, "invalid_rule", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toTagRuleResponse(*updated))
}

// handleReorderTagRules applies priority changes as one transaction. It is a
// partial update: rules absent from the body keep their priority.
func (s *Server) handleReorderTagRules(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req []tagRulePriorityRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if len(req) == 0 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_order", "at least one tag rule priority is required")
		return
	}
	items := make([]model.TagRulePriority, 0, len(req))
	for _, item := range req {
		items = append(items, model.TagRulePriority{ID: item.ID, Priority: item.Priority})
	}
	listed, err := s.ruleSvc.Reorder(r.Context(), scope, items)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "one or more tag rules were not found in this tenant")
			return
		}
		s.logger.Error("reorder tag rules", "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusBadRequest, "invalid_order", err.Error())
		return
	}
	out := make([]tagRuleResponse, 0, len(listed))
	for _, rule := range listed {
		out = append(out, toTagRuleResponse(rule))
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": out})
}

func (s *Server) handleDeleteTagRule(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	if err := s.ruleSvc.Delete(r.Context(), scope, r.PathValue("id")); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "tag rule not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_rule", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleApplyTagRules rebuilds every rule-origin tag for the tenant. It is a
// synchronous admin action; the UI exposes it as "Apply now".
func (s *Server) handleApplyTagRules(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	result, err := s.ruleSvc.Apply(r.Context(), scope)
	if err != nil {
		s.logger.Error("apply tag rules", "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, applyTagRulesResponse{
		MatchedNodes: result.MatchedNodes,
		Added:        result.Added,
		Removed:      result.Removed,
	})
}

func parseTagKeyList(raw []string) ([]model.TagKey, error) {
	out := make([]model.TagKey, 0, len(raw))
	for _, item := range raw {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		namespace, value, ok := strings.Cut(item, ":")
		if !ok || strings.TrimSpace(namespace) == "" || strings.TrimSpace(value) == "" {
			return nil, errors.New("tag must use namespace:value form")
		}
		out = append(out, model.TagKey{Namespace: namespace, Value: value})
	}
	return out, nil
}

func toTagRuleResponse(rule model.TagRule) tagRuleResponse {
	add := make([]string, 0, len(rule.Add))
	for _, tag := range rule.Add {
		add = append(add, tag.String())
	}
	remove := make([]string, 0, len(rule.Remove))
	for _, tag := range rule.Remove {
		remove = append(remove, tag.String())
	}
	return tagRuleResponse{
		ID:        rule.ID,
		Name:      rule.Name,
		Condition: rule.Condition,
		Add:       add,
		Remove:    remove,
		Priority:  rule.Priority,
		Enabled:   rule.Enabled,
		CreatedAt: rule.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt: rule.UpdatedAt.UTC().Format(time.RFC3339),
	}
}
