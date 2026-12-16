package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nodehub/internal/store"
)

func decodeAPIErrorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode API error: %v\nbody=%s", err, rec.Body.String())
	}
	return body.Code
}

// TestUpdateNodeAliasNoteHTTPIntegration covers the D-048 PATCH contract,
// validation, tenant scope and the guarantee that display metadata never
// mutates canonical node fields or exposes node secrets.
func TestUpdateNodeAliasNoteHTTPIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()

	nodeID := f.insertNode(t, testNodeInput{
		Server:      "alias-api.example.com",
		DisplayName: "Alias API",
		Protocol:    "vless",
		Visibility:  "private",
		TrustClass:  "T1",
		Tier:        "good",
		Score:       77,
		Enabled:     true,
		Transport:   `{"type":"ws","path":"/ws","host":"cdn.example.com"}`,
		Security:    `{"type":"reality","sni":"cdn.example.com","fingerprint":"chrome"}`,
		Mux:         `{"enabled":true,"protocol":"smux"}`,
		Extra:       `{"obfs-password":"D048-SECRET-SENTINEL"}`, //gitleaks:allow
		TagKeys:     []string{"proto:vless"},
	})
	f.insertSecret(t, f.tenantID, nodeID, "D048-NODE-SECRET") //gitleaks:allow

	type canonicalSnapshot struct {
		identity, protocol, server, transport, security, mux, extra string
		display, visibility, trustClass                             string
		port                                                        int
	}
	readCanonical := func() canonicalSnapshot {
		var snap canonicalSnapshot
		if err := f.st.Pool().QueryRow(context.Background(),
			`SELECT identity_hash, protocol, server, port, transport::text, security::text, mux::text, extra::text,
			        display_name, visibility, trust_class
			 FROM nodes WHERE tenant_id=$1 AND id=$2`, f.tenantID, nodeID).
			Scan(&snap.identity, &snap.protocol, &snap.server, &snap.port, &snap.transport, &snap.security,
				&snap.mux, &snap.extra, &snap.display, &snap.visibility, &snap.trustClass); err != nil {
			t.Fatalf("read canonical row: %v", err)
		}
		return snap
	}
	beforeCanonical := readCanonical()

	before := decodeNodeResponse(t, f.do(t, http.MethodGet, "/api/v1/nodes/"+nodeID, f.tenantID, ""))
	if before.Alias != nil || before.Note != nil || before.SourceName != "" {
		t.Fatalf("new node alias/note/sourceName = %v/%v/%q", before.Alias, before.Note, before.SourceName)
	}

	// Set alias only. The response, detail and list expose it while note stays
	// unset and therefore omitted from JSON.
	rec := f.do(t, http.MethodPatch, "/api/v1/nodes/"+nodeID, f.tenantID, `{"alias":"测试别名"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("set alias = %d: %s", rec.Code, rec.Body.String())
	}
	for _, sentinel := range []string{"D048-SECRET-SENTINEL", "D048-NODE-SECRET"} {
		if strings.Contains(rec.Body.String(), sentinel) {
			t.Fatalf("PATCH response leaked %q: %s", sentinel, rec.Body.String())
		}
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if raw["alias"] != "测试别名" {
		t.Fatalf("raw alias = %v", raw["alias"])
	}
	if _, ok := raw["note"]; ok {
		t.Fatalf("note should be omitted when NULL: %s", rec.Body.String())
	}
	got := decodeNodeResponse(t, rec)
	if got.Alias == nil || *got.Alias != "测试别名" || got.Note != nil {
		t.Fatalf("set alias response = %v/%v", got.Alias, got.Note)
	}

	detail := decodeNodeResponse(t, f.do(t, http.MethodGet, "/api/v1/nodes/"+nodeID, f.tenantID, ""))
	if detail.Alias == nil || *detail.Alias != "测试别名" || detail.Note != nil {
		t.Fatalf("detail alias/note = %v/%v", detail.Alias, detail.Note)
	}

	var page struct {
		Nodes []nodeResponse `json:"nodes"`
	}
	rec = f.do(t, http.MethodGet, "/api/v1/nodes?limit=50", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, n := range page.Nodes {
		if n.ID == nodeID {
			found = true
			if n.Alias == nil || *n.Alias != "测试别名" {
				t.Fatalf("list alias = %v", n.Alias)
			}
		}
	}
	if !found {
		t.Fatalf("node %s missing from list", nodeID)
	}

	// Note-only update preserves the alias.
	rec = f.do(t, http.MethodPatch, "/api/v1/nodes/"+nodeID, f.tenantID, `{"note":"测试备注"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("set note = %d: %s", rec.Code, rec.Body.String())
	}
	got = decodeNodeResponse(t, rec)
	if got.Alias == nil || *got.Alias != "测试别名" || got.Note == nil || *got.Note != "测试备注" {
		t.Fatalf("note-only response = %v/%v", got.Alias, got.Note)
	}

	// enabled + alias in one request.
	rec = f.do(t, http.MethodPatch, "/api/v1/nodes/"+nodeID, f.tenantID, `{"enabled":false,"alias":"组合别名"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("combined update = %d: %s", rec.Code, rec.Body.String())
	}
	got = decodeNodeResponse(t, rec)
	if got.Enabled || got.Alias == nil || *got.Alias != "组合别名" || got.Note == nil || *got.Note != "测试备注" {
		t.Fatalf("combined response = %+v", got)
	}

	// Empty string clears to NULL and removes the field from JSON.
	rec = f.do(t, http.MethodPatch, "/api/v1/nodes/"+nodeID, f.tenantID, `{"alias":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear alias = %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"alias"`) {
		t.Fatalf("cleared alias still present: %s", rec.Body.String())
	}
	got = decodeNodeResponse(t, rec)
	if got.Alias != nil || got.Note == nil || *got.Note != "测试备注" {
		t.Fatalf("clear alias response = %v/%v", got.Alias, got.Note)
	}

	// 128 characters is accepted (multi-byte counts per character, not byte).
	maxAlias := strings.Repeat("中", 128)
	rec = f.do(t, http.MethodPatch, "/api/v1/nodes/"+nodeID, f.tenantID, fmt.Sprintf(`{"alias":%q}`, maxAlias))
	if rec.Code != http.StatusOK {
		t.Fatalf("128-character alias = %d: %s", rec.Code, rec.Body.String())
	}
	// Clearing again keeps the rest of the contract tests independent.
	rec = f.do(t, http.MethodPatch, "/api/v1/nodes/"+nodeID, f.tenantID, `{"alias":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear max alias = %d: %s", rec.Code, rec.Body.String())
	}

	invalid := []struct {
		name string
		body string
		code string
	}{
		{"alias too long", fmt.Sprintf(`{"alias":%q}`, strings.Repeat("x", 129)), "invalid_alias"},
		{"alias multibyte too long", fmt.Sprintf(`{"alias":%q}`, strings.Repeat("中", 129)), "invalid_alias"},
		{"alias newline", `{"alias":"line\nbreak"}`, "invalid_alias"},
		{"alias tab", `{"alias":"tab\tname"}`, "invalid_alias"},
		{"alias DEL", `{"alias":"del\u007f"}`, "invalid_alias"},
		{"note too long", fmt.Sprintf(`{"note":%q}`, strings.Repeat("x", 129)), "invalid_note"},
		{"note newline", `{"note":"line\nbreak"}`, "invalid_note"},
		{"note C1 control", `{"note":"c1\u0085"}`, "invalid_note"},
		{"empty update", `{}`, "empty_update"},
		{"null only", `{"alias":null}`, "empty_update"},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			rec := f.do(t, http.MethodPatch, "/api/v1/nodes/"+nodeID, f.tenantID, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
			}
			if code := decodeAPIErrorCode(t, rec); code != tc.code {
				t.Fatalf("code = %q, want %q", code, tc.code)
			}
		})
	}

	// Invalid values leave the stored display metadata untouched.
	detail = decodeNodeResponse(t, f.do(t, http.MethodGet, "/api/v1/nodes/"+nodeID, f.tenantID, ""))
	if detail.Alias != nil || detail.Note == nil || *detail.Note != "测试备注" {
		t.Fatalf("invalid requests mutated node: %v/%v", detail.Alias, detail.Note)
	}

	// Display metadata cannot change canonical identity fields.
	if after := readCanonical(); after != beforeCanonical {
		t.Fatalf("canonical fields changed:\nbefore=%+v\nafter=%+v", beforeCanonical, after)
	}

	// Cross-tenant updates are 404 and do not mutate the row.
	rec = f.do(t, http.MethodPatch, "/api/v1/nodes/"+nodeID, f.otherTenantID, `{"alias":"stolen"}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	detail = decodeNodeResponse(t, f.do(t, http.MethodGet, "/api/v1/nodes/"+nodeID, f.tenantID, ""))
	if detail.Alias != nil {
		t.Fatalf("cross-tenant wrote alias %q", *detail.Alias)
	}

	// flag:blocked nodes stay editable and the PATCH response returns the row.
	blockedID := f.insertNode(t, testNodeInput{
		Server: "alias-blocked-api.example.com", DisplayName: "Blocked", TagKeys: []string{"flag:blocked"},
	})
	rec = f.do(t, http.MethodPatch, "/api/v1/nodes/"+blockedID, f.tenantID, `{"alias":"blocked alias"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("blocked patch = %d: %s", rec.Code, rec.Body.String())
	}
	blocked := decodeNodeResponse(t, rec)
	if blocked.Alias == nil || *blocked.Alias != "blocked alias" {
		t.Fatalf("blocked alias = %v", blocked.Alias)
	}
	rec = f.do(t, http.MethodGet, "/api/v1/nodes/"+blockedID, f.tenantID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("blocked get = %d, want 404: %s", rec.Code, rec.Body.String())
	}
}

func TestNodeSourceNameHTTPIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()

	now := time.Now().UTC().Truncate(time.Second)
	paidID := f.insertSource(t, f.tenantID, "Paid", "subscription_url",
		store.SourceCategoryPaidSubscription, nil)
	wildID := f.insertSource(t, f.tenantID, "Wild", "manual", store.SourceCategoryWild, nil)
	nodeID := f.insertNode(t, testNodeInput{Server: "source-name-api.example.com", DisplayName: "Source name API"})
	f.insertSightingNamed(t, f.tenantID, wildID, nodeID, "打野原始名", true, now.Add(-time.Hour))
	f.insertSightingNamed(t, f.tenantID, paidID, nodeID, "付费原始名", true, now.Add(-2*time.Hour))

	rec := f.do(t, http.MethodGet, "/api/v1/nodes/"+nodeID, f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get = %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"sourceName":"付费原始名"`) {
		t.Fatalf("sourceName missing from detail: %s", body)
	}
	detail := decodeNodeResponse(t, rec)
	if detail.SourceName != "付费原始名" {
		t.Fatalf("sourceName = %q", detail.SourceName)
	}
	if detail.PrimarySource == nil || detail.PrimarySource.ID != paidID {
		t.Fatalf("primarySource = %+v, want paid", detail.PrimarySource)
	}

	var page struct {
		Nodes []nodeResponse `json:"nodes"`
	}
	rec = f.do(t, http.MethodGet, "/api/v1/nodes?limit=50", f.tenantID, "")
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, n := range page.Nodes {
		if n.ID == nodeID {
			found = true
			if n.SourceName != "付费原始名" {
				t.Fatalf("list sourceName = %q", n.SourceName)
			}
		}
	}
	if !found {
		t.Fatalf("node %s missing from list", nodeID)
	}

	// No sighting means the field is omitted entirely.
	emptyID := f.insertNode(t, testNodeInput{Server: "source-name-empty-api.example.com", DisplayName: "Empty"})
	rec = f.do(t, http.MethodGet, "/api/v1/nodes/"+emptyID, f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("empty get = %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"sourceName"`) {
		t.Fatalf("empty node returned sourceName: %s", rec.Body.String())
	}
	empty := decodeNodeResponse(t, rec)
	if empty.SourceName != "" || empty.PrimarySource != nil {
		t.Fatalf("empty sourceName = %q primary=%+v", empty.SourceName, empty.PrimarySource)
	}
}
