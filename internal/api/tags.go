package api

import (
	"net/http"
)

type tagUsageResponse struct {
	Namespace string `json:"namespace"`
	Value     string `json:"value"`
	System    bool   `json:"system"`
	NodeCount int    `json:"nodeCount"`
}

type tagUsageListResponse struct {
	Tags []tagUsageResponse `json:"tags"`
}

type tagRuleSuggestionResponse struct {
	Name         string   `json:"name"`
	Condition    string   `json:"condition"`
	Add          []string `json:"add"`
	MatchedNodes int      `json:"matchedNodes"`
	Reason       string   `json:"reason"`
}

type tagRuleSuggestionListResponse struct {
	Suggestions []tagRuleSuggestionResponse `json:"suggestions"`
}

// handleListTags returns the tenant tag catalog with live node counts. The UI
// uses it to offer existing tags for selection instead of free-text entry and
// to render an accurate tag cloud.
func (s *Server) handleListTags(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	usage, err := s.tagging.Usage(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	out := make([]tagUsageResponse, 0, len(usage))
	for _, item := range usage {
		out = append(out, tagUsageResponse{
			Namespace: item.Namespace,
			Value:     item.Value,
			System:    item.System,
			NodeCount: item.NodeCount,
		})
	}
	writeJSON(w, http.StatusOK, tagUsageListResponse{Tags: out})
}

// handleTagRuleSuggestions proposes rules from the current node catalog:
// observed countries without a region rule, service/line/role keywords found in
// node names, and fast nodes without a line:fast rule. Read-only; the caller
// creates a rule through POST /tag-rules and applies it.
func (s *Server) handleTagRuleSuggestions(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	suggestions, err := s.tagging.Suggest(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	out := make([]tagRuleSuggestionResponse, 0, len(suggestions))
	for _, item := range suggestions {
		add := make([]string, 0, len(item.Add))
		for _, key := range item.Add {
			add = append(add, key.String())
		}
		out = append(out, tagRuleSuggestionResponse{
			Name:         item.Name,
			Condition:    item.Condition,
			Add:          add,
			MatchedNodes: item.MatchedNodes,
			Reason:       item.Reason,
		})
	}
	writeJSON(w, http.StatusOK, tagRuleSuggestionListResponse{Suggestions: out})
}
