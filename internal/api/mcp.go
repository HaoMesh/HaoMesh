package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"

	"haomesh/internal/auth"
	"haomesh/internal/model"
)

const mcpProtocolVersion = "2025-03-26"

type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type mcpToolDef struct {
	Name          string                                                               `json:"name"`
	Description   string                                                               `json:"description"`
	InputSchema   map[string]any                                                       `json:"inputSchema"`
	RequiredScope string                                                               `json:"-"`
	Dispatch      func(ctx context.Context, args json.RawMessage) (int, []byte, error) `json:"-"`
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		// Streamable HTTP spec: return 405 when server does not open an unsolicited SSE stream.
		w.Header().Set("Allow", "POST, DELETE")
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	case http.MethodDelete:
		// Stateless MCP transport: session termination is a clean no-op.
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodPost:
	default:
		w.Header().Set("Allow", "POST, DELETE")
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &jsonRPCError{Code: -32700, Message: "failed to read request body"},
		})
		return
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		writeJSON(w, http.StatusBadRequest, jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &jsonRPCError{Code: -32600, Message: "empty JSON-RPC payload"},
		})
		return
	}

	if trimmed[0] == '[' {
		var batch []jsonRPCRequest
		if err := json.Unmarshal(trimmed, &batch); err != nil || len(batch) == 0 {
			writeJSON(w, http.StatusBadRequest, jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &jsonRPCError{Code: -32700, Message: "invalid JSON-RPC batch"},
			})
			return
		}
		responses := make([]jsonRPCResponse, 0, len(batch))
		for _, req := range batch {
			if resp, hasResp := s.handleMCPRequest(r.Context(), req); hasResp {
				responses = append(responses, resp)
			}
		}
		if len(responses) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeJSON(w, http.StatusOK, responses)
		return
	}

	var req jsonRPCRequest
	if err := json.Unmarshal(trimmed, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &jsonRPCError{Code: -32700, Message: "invalid JSON-RPC payload"},
		})
		return
	}
	resp, hasResp := s.handleMCPRequest(r.Context(), req)
	if !hasResp {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func isJSONRPCNotification(id json.RawMessage) bool {
	trimmed := bytes.TrimSpace(id)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

func (s *Server) handleMCPRequest(ctx context.Context, req jsonRPCRequest) (jsonRPCResponse, bool) {
	id := req.ID
	if isJSONRPCNotification(id) && strings.HasPrefix(req.Method, "notifications/") {
		return jsonRPCResponse{}, false
	}
	if len(bytes.TrimSpace(id)) == 0 {
		id = json.RawMessage("null")
	}

	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &params)
		}
		proto := strings.TrimSpace(params.ProtocolVersion)
		if proto == "" {
			proto = mcpProtocolVersion
		}
		return jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      id,
			Result: map[string]any{
				"protocolVersion": proto,
				"capabilities": map[string]any{
					"tools": map[string]any{
						"listChanged": false,
					},
				},
				"serverInfo": map[string]any{
					"name":    "haomesh",
					"version": version,
				},
			},
		}, true

	case "ping":
		return jsonRPCResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{}}, true

	case "notifications/initialized", "notifications/cancelled":
		return jsonRPCResponse{}, false

	case "tools/list":
		allTools := s.mcpTools()
		visible := make([]mcpToolDef, 0, len(allTools))
		for _, tool := range allTools {
			if mcpCallerHasScope(ctx, tool.RequiredScope) {
				visible = append(visible, tool)
			}
		}
		return jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      id,
			Result: map[string]any{
				"tools": visible,
			},
		}, true

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.Name) == "" {
			return jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      id,
				Error:   &jsonRPCError{Code: -32602, Message: "invalid params: tool name is required"},
			}, true
		}
		var matched *mcpToolDef
		for _, candidate := range s.mcpTools() {
			if candidate.Name == params.Name {
				copyTool := candidate
				matched = &copyTool
				break
			}
		}
		if matched == nil {
			return jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      id,
				Error:   &jsonRPCError{Code: -32601, Message: fmt.Sprintf("unknown tool: %s", params.Name)},
			}, true
		}
		if !mcpCallerHasScope(ctx, matched.RequiredScope) {
			return jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      id,
				Result: map[string]any{
					"isError": true,
					"content": []map[string]any{
						{
							"type": "text",
							"text": fmt.Sprintf("Permission denied: token lacks required scope %q", matched.RequiredScope),
						},
					},
				},
			}, true
		}
		args := params.Arguments
		if len(bytes.TrimSpace(args)) == 0 {
			args = json.RawMessage("{}")
		}
		status, payload, err := matched.Dispatch(ctx, args)
		if err != nil {
			return jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      id,
				Result: map[string]any{
					"isError": true,
					"content": []map[string]any{
						{
							"type": "text",
							"text": err.Error(),
						},
					},
				},
			}, true
		}
		return jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      id,
			Result: map[string]any{
				"isError": status >= 400,
				"content": []map[string]any{
					{
						"type": "text",
						"text": formatMCPJSON(payload),
					},
				},
			},
		}, true

	default:
		if isJSONRPCNotification(id) {
			return jsonRPCResponse{}, false
		}
		return jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      id,
			Error:   &jsonRPCError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)},
		}, true
	}
}

func mcpCallerHasScope(ctx context.Context, required string) bool {
	if required == "" {
		return true
	}
	principal, ok := principalFrom(ctx)
	if !ok {
		return false
	}
	if principal.AuthMethod != "api_token" {
		return true
	}
	return auth.HasAPIScope(principal.Scopes, required)
}

func formatMCPJSON(raw []byte) string {
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err == nil {
		return buf.String()
	}
	return string(bytes.TrimSpace(raw))
}

// dispatchInternal invokes the authenticated router directly with the caller's
// existing principal & tenant context so MCP tools share 100% of REST validation,
// storage semantics, and event publication.
func (s *Server) dispatchInternal(ctx context.Context, method, rawURL string, body any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return 0, nil, fmt.Errorf("encode request body: %w", err)
		}
		reader = bytes.NewReader(encoded)
	}
	req := httptest.NewRequest(method, rawURL, reader).WithContext(ctx)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes(), nil
}

func decodeMCPArgs[T any](raw json.RawMessage) (T, error) {
	var out T
	if len(bytes.TrimSpace(raw)) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("invalid tool arguments: %w", err)
	}
	return out, nil
}

func requireNonEmptyID(label, value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", fmt.Errorf("%s is required", label)
	}
	return url.PathEscape(trimmed), nil
}

func (s *Server) mcpTools() []mcpToolDef {
	return []mcpToolDef{
		{
			Name:          "haomesh_list_sources",
			Description:   "List all proxy subscription and manual sources configured in HaoMesh along with sync status and node counts.",
			RequiredScope: auth.ScopeSourcesRead,
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
			Dispatch: func(ctx context.Context, _ json.RawMessage) (int, []byte, error) {
				return s.dispatchInternal(ctx, http.MethodGet, "/api/v1/sources", nil)
			},
		},
		{
			Name:          "haomesh_create_source",
			Description:   "Create a new subscription URL or manual/API node source in HaoMesh.",
			RequiredScope: auth.ScopeSourcesWrite,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"name":       map[string]any{"type": "string", "description": "Display name of the source"},
					"kind":       map[string]any{"type": "string", "enum": []string{"manual", "subscription_url", "file", "api"}, "description": "Source kind (defaults to manual, or subscription_url when url is used)"},
					"url":        map[string]any{"type": "string", "description": "Subscription URL when kind=subscription_url"},
					"category":   map[string]any{"type": "string", "enum": []string{"paid_subscription", "public_free", "wild", "transparent", "unclassified"}},
					"visibility": map[string]any{"type": "string", "enum": []string{"private", "public"}},
					"trustClass": map[string]any{"type": "string", "enum": []string{"T0", "T1", "T2", "T3", "T4"}},
					"namePrefix": map[string]any{"type": "string"},
					"note":       map[string]any{"type": "string"},
					"enabled":    map[string]any{"type": "boolean"},
				},
			},
			Dispatch: func(ctx context.Context, raw json.RawMessage) (int, []byte, error) {
				args, err := decodeMCPArgs[createSourceRequest](raw)
				if err != nil {
					return 0, nil, err
				}
				return s.dispatchInternal(ctx, http.MethodPost, "/api/v1/sources", args)
			},
		},
		{
			Name:          "haomesh_import_source_nodes",
			Description:   "Import raw proxy share links (ss://, vmess://, vless://, trojan://, hy2://, Clash YAML, or base64) into a manual/api/file source.",
			RequiredScope: auth.ScopeSourcesWrite,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"sourceId", "content"},
				"properties": map[string]any{
					"sourceId": map[string]any{"type": "string", "description": "Target source UUID"},
					"content":  map[string]any{"type": "string", "description": "Share links, Clash YAML, or base64 subscription content"},
				},
			},
			Dispatch: func(ctx context.Context, raw json.RawMessage) (int, []byte, error) {
				args, err := decodeMCPArgs[struct {
					SourceID string `json:"sourceId"`
					Content  string `json:"content"`
				}](raw)
				if err != nil {
					return 0, nil, err
				}
				id, err := requireNonEmptyID("sourceId", args.SourceID)
				if err != nil {
					return 0, nil, err
				}
				if strings.TrimSpace(args.Content) == "" {
					return 0, nil, errors.New("content is required")
				}
				return s.dispatchInternal(ctx, http.MethodPost, "/api/v1/sources/"+id+"/import", map[string]string{"content": args.Content})
			},
		},
		{
			Name:          "haomesh_refresh_source",
			Description:   "Trigger an immediate subscription fetch and ingest for a URL source.",
			RequiredScope: auth.ScopeSourcesWrite,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"sourceId"},
				"properties": map[string]any{
					"sourceId": map[string]any{"type": "string", "description": "Source UUID to refresh"},
				},
			},
			Dispatch: func(ctx context.Context, raw json.RawMessage) (int, []byte, error) {
				args, err := decodeMCPArgs[struct {
					SourceID string `json:"sourceId"`
				}](raw)
				if err != nil {
					return 0, nil, err
				}
				id, err := requireNonEmptyID("sourceId", args.SourceID)
				if err != nil {
					return 0, nil, err
				}
				return s.dispatchInternal(ctx, http.MethodPost, "/api/v1/sources/"+id+"/refresh", nil)
			},
		},
		{
			Name:          "haomesh_delete_source",
			Description:   "Permanently delete a source and prune any orphaned nodes exclusively belonging to it.",
			RequiredScope: auth.ScopeSourcesWrite,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"sourceId"},
				"properties": map[string]any{
					"sourceId": map[string]any{"type": "string", "description": "Source UUID to delete"},
				},
			},
			Dispatch: func(ctx context.Context, raw json.RawMessage) (int, []byte, error) {
				args, err := decodeMCPArgs[struct {
					SourceID string `json:"sourceId"`
				}](raw)
				if err != nil {
					return 0, nil, err
				}
				id, err := requireNonEmptyID("sourceId", args.SourceID)
				if err != nil {
					return 0, nil, err
				}
				return s.dispatchInternal(ctx, http.MethodDelete, "/api/v1/sources/"+id, nil)
			},
		},
		{
			Name:          "haomesh_search_nodes",
			Description:   "Search and filter proxy nodes using HaoMesh query syntax (e.g. 'country:JP', 'tag:chatgpt', 'proto:anytls', 'enabled:true').",
			RequiredScope: auth.ScopeNodesRead,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"q":      map[string]any{"type": "string", "description": "Query expression filter"},
					"limit":  map[string]any{"type": "integer", "description": "Page size (default 50, max 500)"},
					"offset": map[string]any{"type": "integer", "description": "Result offset"},
					"sort":   map[string]any{"type": "string", "description": "Sort field (e.g. latency, name, score)"},
					"dir":    map[string]any{"type": "string", "enum": []string{"asc", "desc"}},
				},
			},
			Dispatch: func(ctx context.Context, raw json.RawMessage) (int, []byte, error) {
				args, err := decodeMCPArgs[struct {
					Q      string `json:"q"`
					Limit  int    `json:"limit"`
					Offset int    `json:"offset"`
					Sort   string `json:"sort"`
					Dir    string `json:"dir"`
				}](raw)
				if err != nil {
					return 0, nil, err
				}
				params := url.Values{}
				if args.Q != "" {
					params.Set("q", args.Q)
				}
				if args.Limit > 0 {
					params.Set("limit", strconv.Itoa(args.Limit))
				}
				if args.Offset > 0 {
					params.Set("offset", strconv.Itoa(args.Offset))
				}
				if args.Sort != "" {
					params.Set("sort", args.Sort)
				}
				if args.Dir != "" {
					params.Set("dir", args.Dir)
				}
				target := "/api/v1/nodes"
				if encoded := params.Encode(); encoded != "" {
					target += "?" + encoded
				}
				return s.dispatchInternal(ctx, http.MethodGet, target, nil)
			},
		},
		{
			Name:          "haomesh_tag_node",
			Description:   "Add or remove manual tags on a specific proxy node.",
			RequiredScope: auth.ScopeNodesWrite,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"nodeId"},
				"properties": map[string]any{
					"nodeId": map[string]any{"type": "string", "description": "Node UUID"},
					"add":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Tag names/values to add"},
					"remove": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Tag names/values to remove"},
				},
			},
			Dispatch: func(ctx context.Context, raw json.RawMessage) (int, []byte, error) {
				args, err := decodeMCPArgs[struct {
					NodeID string   `json:"nodeId"`
					Add    []string `json:"add"`
					Remove []string `json:"remove"`
				}](raw)
				if err != nil {
					return 0, nil, err
				}
				id, err := requireNonEmptyID("nodeId", args.NodeID)
				if err != nil {
					return 0, nil, err
				}
				return s.dispatchInternal(ctx, http.MethodPost, "/api/v1/nodes/"+id+"/tags", map[string]any{
					"add":    args.Add,
					"remove": args.Remove,
				})
			},
		},
		{
			Name:          "haomesh_apply_tag_rules",
			Description:   "Re-evaluate and apply automatic node classification tag rules across matching nodes.",
			RequiredScope: auth.ScopeNodesWrite,
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
			Dispatch: func(ctx context.Context, _ json.RawMessage) (int, []byte, error) {
				return s.dispatchInternal(ctx, http.MethodPost, "/api/v1/tag-rules/apply", map[string]any{})
			},
		},
		{
			Name:          "haomesh_list_detection_targets",
			Description:   "List configured detection targets grouped by category (unlock, region, ip_profile, latency).",
			RequiredScope: auth.ScopeDetectionRead,
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
			Dispatch: func(ctx context.Context, _ json.RawMessage) (int, []byte, error) {
				return s.dispatchInternal(ctx, http.MethodGet, "/api/v1/detection-targets", nil)
			},
		},
		{
			Name:          "haomesh_add_detection_target",
			Description:   "Add a site unlock or endpoint detection target (e.g. x.ai / Grok) that automatically tags reachable nodes and can drive sticky routing.",
			RequiredScope: auth.ScopeDetectionWrite,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"category", "name", "endpoint"},
				"properties": map[string]any{
					"category":     map[string]any{"type": "string", "enum": []string{"unlock", "region", "ip_profile", "latency"}},
					"name":         map[string]any{"type": "string", "description": "Display name (e.g. Grok / x.ai)"},
					"endpoint":     map[string]any{"type": "string", "description": "Full HTTP(S) probe URL (e.g. https://x.ai)"},
					"tagSlug":      map[string]any{"type": "string", "description": "Node tag slug applied when accessible (e.g. grok)"},
					"matchDomains": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Domains associated with this target (e.g. [\"x.ai\"])"},
					"expectMarker": map[string]any{"type": "string"},
					"enabled":      map[string]any{"type": "boolean"},
				},
			},
			Dispatch: func(ctx context.Context, raw json.RawMessage) (int, []byte, error) {
				args, err := decodeMCPArgs[createDetectionTargetRequest](raw)
				if err != nil {
					return 0, nil, err
				}
				return s.dispatchInternal(ctx, http.MethodPost, "/api/v1/detection-targets", args)
			},
		},
		{
			Name:          "haomesh_run_inspection_job",
			Description:   "Trigger an asynchronous inspection job across a query scope (e.g. 'enabled:true') or explicit nodeIds.",
			RequiredScope: auth.ScopeDetectionWrite,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"checks"},
				"properties": map[string]any{
					"name":    map[string]any{"type": "string"},
					"scope":   map[string]any{"type": "string", "description": "Node query scope, e.g. 'enabled:true' or 'country:JP' (provide either scope or nodeIds)"},
					"nodeIds": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Explicit node UUIDs (provide either scope or nodeIds)"},
					"checks":  map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{"probe", "ip", "unlock", "speed"}}},
				},
			},
			Dispatch: func(ctx context.Context, raw json.RawMessage) (int, []byte, error) {
				args, err := decodeMCPArgs[createInspectionJobRequest](raw)
				if err != nil {
					return 0, nil, err
				}
				return s.dispatchInternal(ctx, http.MethodPost, "/api/v1/inspection-jobs", args)
			},
		},
		{
			Name:          "haomesh_get_inspection_job",
			Description:   "Fetch status and per-node inspection results for a running or completed inspection job.",
			RequiredScope: auth.ScopeDetectionRead,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"jobId"},
				"properties": map[string]any{
					"jobId": map[string]any{"type": "string", "description": "Inspection job UUID"},
				},
			},
			Dispatch: func(ctx context.Context, raw json.RawMessage) (int, []byte, error) {
				args, err := decodeMCPArgs[struct {
					JobID string `json:"jobId"`
				}](raw)
				if err != nil {
					return 0, nil, err
				}
				id, err := requireNonEmptyID("jobId", args.JobID)
				if err != nil {
					return 0, nil, err
				}
				return s.dispatchInternal(ctx, http.MethodGet, "/api/v1/inspection-jobs/"+id, nil)
			},
		},
		{
			Name:          "haomesh_list_route_rules",
			Description:   "List routing rules configured in HaoMesh.",
			RequiredScope: auth.ScopeRoutingRead,
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
			Dispatch: func(ctx context.Context, _ json.RawMessage) (int, []byte, error) {
				return s.dispatchInternal(ctx, http.MethodGet, "/api/v1/route-rules", nil)
			},
		},
		{
			Name:          "haomesh_create_route_rule",
			Description:   "Create a routing rule matching domains/geosite/geoip/ports and dispatching to a tag, node list, pool, chain, or direct/reject.",
			RequiredScope: auth.ScopeRoutingWrite,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name", "match", "targetType"},
				"properties": map[string]any{
					"name":           map[string]any{"type": "string"},
					"priority":       map[string]any{"type": "integer"},
					"match":          map[string]any{"type": "object", "description": "Route match object, e.g. {\"domainSuffix\":[\"x.ai\"]}"},
					"targetType":     map[string]any{"type": "string", "enum": []string{"tag", "nodes", "pool", "chain", "proxy", "group", "direct", "reject"}},
					"targetTag":      map[string]any{"type": "string", "description": "Tag slug when targetType=tag"},
					"targetStrategy": map[string]any{"type": "string", "enum": []string{"", "url-test", "sticky-sessions", "consistent-hashing", "round-robin", "fallback", "select"}},
					"targetId":       map[string]any{"type": "string"},
					"ruleSetId":      map[string]any{"type": "string"},
					"enabled":        map[string]any{"type": "boolean"},
				},
			},
			Dispatch: func(ctx context.Context, raw json.RawMessage) (int, []byte, error) {
				args, err := decodeMCPArgs[createRouteRuleRequest](raw)
				if err != nil {
					return 0, nil, err
				}
				return s.dispatchInternal(ctx, http.MethodPost, "/api/v1/route-rules", args)
			},
		},
		{
			Name:          "haomesh_apply_route_rules",
			Description:   "Publish pending routing rules to all active proxy pools.",
			RequiredScope: auth.ScopeRoutingWrite,
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
			Dispatch: func(ctx context.Context, _ json.RawMessage) (int, []byte, error) {
				return s.dispatchInternal(ctx, http.MethodPost, "/api/v1/route-rules/apply", map[string]any{})
			},
		},
		{
			Name:          "haomesh_list_templates",
			Description:   "List delivery templates and their policy group configurations.",
			RequiredScope: auth.ScopeRoutingRead,
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
			Dispatch: func(ctx context.Context, _ json.RawMessage) (int, []byte, error) {
				return s.dispatchInternal(ctx, http.MethodGet, "/api/v1/delivery-templates", nil)
			},
		},
		{
			Name:          "haomesh_upsert_policy_group",
			Description:   "Create or update a policy group inside a delivery template, including sticky sessions, fail-closed kill-switch, and pinned account exit.",
			RequiredScope: auth.ScopeRoutingWrite,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"templateId":   map[string]any{"type": "string", "description": "Optional template ID (defaults to active default template)"},
					"name":         map[string]any{"type": "string", "description": "Policy group name (e.g. Claude, Grok / xAI)"},
					"category":     map[string]any{"type": "string"},
					"type":         map[string]any{"type": "string", "enum": []string{"select", "url-test", "fallback", "load-balance"}},
					"strategy":     map[string]any{"type": "string", "enum": []string{"", "sticky-sessions", "consistent-hashing", "round-robin"}},
					"nodeMode":     map[string]any{"type": "string", "enum": []string{"groups", "tag", "regex", "manual", "chain"}},
					"matchTags":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"matchAllTags": map[string]any{"type": "boolean"},
					"filterRegex":  map[string]any{"type": "string"},
					"excludeRegex": map[string]any{"type": "string"},
					"pinNodeId":    map[string]any{"type": "string", "description": "Lock traffic exclusively to a single node UUID (auto Fail-Closed)"},
					"pinChainId":   map[string]any{"type": "string", "description": "Lock traffic exclusively to a multi-hop chain UUID (auto Fail-Closed)"},
					"boundAccount": map[string]any{"type": "string", "description": "Optional account or agent label for audit"},
					"failClosed":   map[string]any{"type": "boolean", "description": "Block traffic (REJECT) when zero nodes match"},
				},
			},
			Dispatch: func(ctx context.Context, raw json.RawMessage) (int, []byte, error) {
				args, err := decodeMCPArgs[struct {
					TemplateID   string   `json:"templateId"`
					Name         string   `json:"name"`
					Category     string   `json:"category"`
					Type         string   `json:"type"`
					Strategy     string   `json:"strategy"`
					NodeMode     string   `json:"nodeMode"`
					MatchTags    []string `json:"matchTags"`
					MatchAllTags bool     `json:"matchAllTags"`
					FilterRegex  string   `json:"filterRegex"`
					ExcludeRegex string   `json:"excludeRegex"`
					PinNodeID    string   `json:"pinNodeId"`
					PinChainID   string   `json:"pinChainId"`
					BoundAccount string   `json:"boundAccount"`
					FailClosed   *bool    `json:"failClosed"`
				}](raw)
				if err != nil {
					return 0, nil, err
				}
				name := strings.TrimSpace(args.Name)
				if name == "" {
					return 0, nil, errors.New("name is required")
				}
				scope, ok := tenantScopeFrom(ctx)
				if !ok {
					return 0, nil, errors.New("tenant scope missing")
				}
				list, err := s.templates.List(ctx, scope)
				if err != nil {
					return 0, nil, err
				}
				var target *model.DeliveryTemplate
				for i := range list {
					if args.TemplateID != "" && list[i].ID == args.TemplateID {
						target = &list[i]
						break
					}
					if args.TemplateID == "" && list[i].IsDefault {
						target = &list[i]
						break
					}
				}
				if target == nil && len(list) > 0 {
					target = &list[0]
				}
				if target == nil {
					return 0, nil, errors.New("no delivery template found")
				}
				spec := model.PolicyGroupSpec{
					ID:           stableCustomID("mcp-pg", name),
					Name:         name,
					Category:     strings.TrimSpace(args.Category),
					Type:         strings.TrimSpace(args.Type),
					Strategy:     strings.TrimSpace(args.Strategy),
					NodeMode:     strings.TrimSpace(args.NodeMode),
					MatchTags:    args.MatchTags,
					MatchAllTags: args.MatchAllTags,
					FilterRegex:  strings.TrimSpace(args.FilterRegex),
					ExcludeRegex: strings.TrimSpace(args.ExcludeRegex),
					PinNodeID:    strings.TrimSpace(args.PinNodeID),
					PinChainID:   strings.TrimSpace(args.PinChainID),
					BoundAccount: strings.TrimSpace(args.BoundAccount),
				}
				if spec.Type == "" {
					spec.Type = model.PolicyGroupTypeLoadBalance
					if spec.Strategy == "" {
						spec.Strategy = model.PolicyLBStrategyStickySessions
					}
				}
				if spec.NodeMode == "" {
					if len(spec.MatchTags) > 0 {
						spec.NodeMode = model.PolicyNodeModeTag
					} else {
						spec.NodeMode = model.PolicyNodeModeRegex
					}
				}
				if args.FailClosed != nil {
					spec.FailClosed = *args.FailClosed
				}
				if spec.PinNodeID != "" || spec.PinChainID != "" {
					spec.FailClosed = true
				}
				if spec.FailClosed {
					spec.FallbackTarget = "REJECT"
				}

				updatedGroups := make([]model.PolicyGroupSpec, 0, len(target.PolicyGroups)+1)
				replaced := false
				for _, g := range target.PolicyGroups {
					if strings.EqualFold(g.Name, name) {
						spec.ID = g.ID
						updatedGroups = append(updatedGroups, spec)
						replaced = true
					} else {
						updatedGroups = append(updatedGroups, g)
					}
				}
				if !replaced {
					updatedGroups = append(updatedGroups, spec)
				}
				saved, err := s.templates.Update(ctx, scope, target.ID, model.UpsertDeliveryTemplateInput{
					Name:                      target.Name,
					Preset:                    target.Preset,
					ProxyGroupName:            target.ProxyGroupName,
					EnableAutoGroup:           target.EnableAutoGroup,
					AutoGroupName:             target.AutoGroupName,
					URLTestURL:                target.URLTestURL,
					URLTestIntervalSec:        target.URLTestIntervalSec,
					URLTestToleranceMs:        target.URLTestToleranceMs,
					EnableFallbackGroup:       target.EnableFallbackGroup,
					EnableRegionGroups:        target.EnableRegionGroups,
					AntiDNSLeak:               target.AntiDNSLeak,
					ExcludeRegex:              target.ExcludeRegex,
					IncludeRegex:              target.IncludeRegex,
					IncludeSharedRoutingRules: target.IncludeSharedRoutingRules,
					DefaultFinalAction:        target.DefaultFinalAction,
					DNSMode:                   target.DNSMode,
					DNSNameservers:            target.DNSNameservers,
					IsDefault:                 target.IsDefault,
					SourceLabel:               target.SourceLabel,
					SourceURL:                 target.SourceURL,
					RouteRuleSetID:            target.RouteRuleSetID,
					PolicyGroups:              updatedGroups,
				})
				if err != nil {
					return 0, nil, err
				}
				body, _ := json.Marshal(map[string]any{
					"templateId": saved.ID,
					"group":      spec,
					"replaced":   replaced,
				})
				return http.StatusOK, body, nil
			},
		},
		{
			Name:          "haomesh_diagnose_groups",
			Description:   "Diagnose policy groups with zero healthy exits, active Fail-Closed REJECT blocks, or risk-blocked quarantined nodes.",
			RequiredScope: auth.ScopeRoutingRead,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"templateId": map[string]any{"type": "string"},
				},
			},
			Dispatch: func(ctx context.Context, raw json.RawMessage) (int, []byte, error) {
				args, err := decodeMCPArgs[struct {
					TemplateID string `json:"templateId"`
				}](raw)
				if err != nil {
					return 0, nil, err
				}
				scope, ok := tenantScopeFrom(ctx)
				if !ok {
					return 0, nil, errors.New("tenant scope missing")
				}
				analytics, err := s.buildRoutingAnalytics(ctx, scope, strings.TrimSpace(args.TemplateID))
				if err != nil {
					return 0, nil, err
				}
				alerts := make([]policyGroupHealthStat, 0)
				for _, g := range analytics.Groups {
					if g.Status != "ok" && g.Status != "direct" && g.Status != "reject" {
						alerts = append(alerts, g)
					}
				}
				body, _ := json.Marshal(map[string]any{
					"templateName":             analytics.TemplateName,
					"failClosedTriggeredCount": analytics.FailClosedTriggeredCount,
					"degradedGroups":           analytics.DegradedGroups,
					"riskBlockedNodes":         analytics.RiskBlockedNodes,
					"alerts":                   alerts,
				})
				return http.StatusOK, body, nil
			},
		},
		{
			Name:          "haomesh_share_audit",
			Description:   "Inspect recent subscriber access logs and live node diff for a subscription share.",
			RequiredScope: auth.ScopeSharesRead,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"shareId"},
				"properties": map[string]any{
					"shareId": map[string]any{"type": "string", "description": "Share UUID"},
				},
			},
			Dispatch: func(ctx context.Context, raw json.RawMessage) (int, []byte, error) {
				args, err := decodeMCPArgs[struct {
					ShareID string `json:"shareId"`
				}](raw)
				if err != nil {
					return 0, nil, err
				}
				id, err := requireNonEmptyID("shareId", args.ShareID)
				if err != nil {
					return 0, nil, err
				}
				statusLogs, logsBody, err := s.dispatchInternal(ctx, http.MethodGet, "/api/v1/shares/"+id+"/access-logs?limit=20", nil)
				if err != nil || statusLogs >= 400 {
					return statusLogs, logsBody, err
				}
				statusDiff, diffBody, err := s.dispatchInternal(ctx, http.MethodGet, "/api/v1/shares/"+id+"/diff", nil)
				if err != nil || statusDiff >= 400 {
					return statusDiff, diffBody, err
				}
				var logsObj, diffObj any
				_ = json.Unmarshal(logsBody, &logsObj)
				_ = json.Unmarshal(diffBody, &diffObj)
				out, _ := json.Marshal(map[string]any{
					"diff":     diffObj,
					"accesses": logsObj,
				})
				return http.StatusOK, out, nil
			},
		},
		{
			Name:          "haomesh_routing_analytics",
			Description:   "Fetch live policy group health, Fail-Closed REJECT status, rule coverage, and risk-blocked node metrics.",
			RequiredScope: auth.ScopeRoutingRead,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"templateId": map[string]any{"type": "string"},
				},
			},
			Dispatch: func(ctx context.Context, raw json.RawMessage) (int, []byte, error) {
				args, err := decodeMCPArgs[struct {
					TemplateID string `json:"templateId"`
				}](raw)
				if err != nil {
					return 0, nil, err
				}
				path := "/api/v1/routing/analytics"
				if id := strings.TrimSpace(args.TemplateID); id != "" {
					path += "?templateId=" + url.QueryEscape(id)
				}
				return s.dispatchInternal(ctx, http.MethodGet, path, nil)
			},
		},
	}
}
