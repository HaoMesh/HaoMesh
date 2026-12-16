package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"nodehub/internal/auth"
	"nodehub/internal/config"
	"nodehub/internal/model"
)

func mcpTestContext(authMethod string, scopes ...string) context.Context {
	principal := model.Principal{
		User:       model.User{ID: "00000000-0000-0000-0000-000000000001", Email: "ops@example.com"},
		Tenant:     model.Tenant{ID: "00000000-0000-0000-0000-0000000000f1", Name: "Default", Slug: "default"},
		Role:       "api_agent",
		AuthMethod: authMethod,
		Scopes:     scopes,
	}
	ctx := context.WithValue(context.Background(), principalKey{}, principal)
	return ctx
}

func TestMCPRequiredScopeBypass(t *testing.T) {
	if got := requiredScopeForRequest(http.MethodPost, "/api/v1/mcp"); got != "" {
		t.Fatalf("POST /api/v1/mcp required scope = %q, want empty", got)
	}
}

func TestMCPInitializeAndMethods(t *testing.T) {
	srv := newServer(config.Config{}, nil, nil)

	// GET returns 405 Method Not Allowed per Streamable HTTP spec.
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/mcp", nil)
	getRec := httptest.NewRecorder()
	srv.handleMCP(getRec, getReq)
	if getRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/v1/mcp = %d, want 405", getRec.Code)
	}

	// notifications/initialized returns 202 Accepted.
	notifReq := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	notifRec := httptest.NewRecorder()
	srv.handleMCP(notifRec, notifReq)
	if notifRec.Code != http.StatusAccepted {
		t.Fatalf("notification status = %d, want 202", notifRec.Code)
	}

	// initialize echoes protocolVersion and server info.
	initReq := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`))
	initRec := httptest.NewRecorder()
	srv.handleMCP(initRec, initReq)
	if initRec.Code != http.StatusOK {
		t.Fatalf("initialize status = %d, want 200", initRec.Code)
	}
	var initResp struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
			ServerInfo      struct {
				Name string `json:"name"`
			} `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal(initRec.Body.Bytes(), &initResp); err != nil {
		t.Fatalf("decode init response: %v", err)
	}
	if initResp.Result.ProtocolVersion != "2025-03-26" || initResp.Result.ServerInfo.Name != "nodehub" {
		t.Fatalf("unexpected initialize result: %+v", initResp.Result)
	}
}

func TestMCPToolsListFiltersByTokenScope(t *testing.T) {
	srv := newServer(config.Config{}, nil, nil)

	listFor := func(scopes ...string) []string {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)).
			WithContext(mcpTestContext("api_token", scopes...))
		rec := httptest.NewRecorder()
		srv.handleMCP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("tools/list status = %d", rec.Code)
		}
		var parsed struct {
			Result struct {
				Tools []struct {
					Name string `json:"name"`
				} `json:"tools"`
			} `json:"result"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
			t.Fatalf("decode tools/list: %v", err)
		}
		names := make([]string, 0, len(parsed.Result.Tools))
		for _, tool := range parsed.Result.Tools {
			names = append(names, tool.Name)
		}
		return names
	}

	readOnlySources := listFor(auth.ScopeSourcesRead)
	if len(readOnlySources) != 1 || readOnlySources[0] != "nodehub_list_sources" {
		t.Fatalf("sources:read visible tools = %v, want [nodehub_list_sources]", readOnlySources)
	}

	writeSources := listFor(auth.ScopeSourcesWrite)
	if len(writeSources) != 5 {
		t.Fatalf("sources:write visible tools count = %d (%v), want 5", len(writeSources), writeSources)
	}

	adminTools := listFor(auth.ScopeAdminAll)
	if len(adminTools) != len(srv.mcpTools()) {
		t.Fatalf("admin:all visible tools count = %d, want %d", len(adminTools), len(srv.mcpTools()))
	}
}

func TestMCPToolsCallEnforcesScope(t *testing.T) {
	srv := newServer(config.Config{}, nil, nil)
	req := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/mcp",
		bytes.NewBufferString(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"nodehub_create_source","arguments":{"name":"test"}}}`),
	).WithContext(mcpTestContext("api_token", auth.ScopeSourcesRead))

	rec := httptest.NewRecorder()
	srv.handleMCP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("tools/call status = %d, want 200 JSON-RPC envelope", rec.Code)
	}
	var resp struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode tools/call response: %v", err)
	}
	if !resp.Result.IsError || len(resp.Result.Content) == 0 {
		t.Fatalf("expected isError permission denied result, got %+v", resp.Result)
	}
}
