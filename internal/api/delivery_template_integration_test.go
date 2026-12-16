package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDeliveryTemplateAndDetectionTargetsIntegration(t *testing.T) {
	f := newPoolHTTPFixture(t)

	// 1. Update global delivery template and verify persistence.
	rec := f.do(t, http.MethodPut, "/api/v1/delivery-template", f.tenantID, `{
		"name":"Office Global Template",
		"preset":"full",
		"proxyGroupName":"OfficeProxy",
		"enableAutoGroup":true,
		"autoGroupName":"OfficeAuto",
		"urlTestUrl":"https://www.gstatic.com/generate_204",
		"urlTestIntervalSec":300,
		"urlTestToleranceMs":50,
		"enableFallbackGroup":true,
		"enableRegionGroups":true,
		"antiDnsLeak":true,
		"excludeRegex":"过期|流量",
		"includeRegex":"",
		"includeSharedRoutingRules":true,
		"defaultFinalAction":"proxy",
		"dnsMode":"fake-ip",
		"dnsNameservers":["https://1.1.1.1/dns-query"]
	}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT delivery-template = %d: %s", rec.Code, rec.Body.String())
	}
	var updatedTmpl map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &updatedTmpl); err != nil {
		t.Fatal(err)
	}
	if updatedTmpl["proxyGroupName"] != "OfficeProxy" || updatedTmpl["builtin"] != false || updatedTmpl["isDefault"] != true {
		t.Fatalf("unexpected updated template: %+v", updatedTmpl)
	}

	// 2b. Multi-template CRUD: create a second named template, list both, update it, bind a share to it, then delete it.
	rec = f.do(t, http.MethodPost, "/api/v1/delivery-templates", f.tenantID, `{
		"name":"Mobile Lite Template",
		"proxyGroupName":"MobileProxy",
		"enableAutoGroup":true,
		"autoGroupName":"MobileAuto",
		"urlTestUrl":"https://www.gstatic.com/generate_204",
		"urlTestIntervalSec":300,
		"urlTestToleranceMs":50,
		"enableFallbackGroup":false,
		"enableRegionGroups":true,
		"antiDnsLeak":true,
		"includeSharedRoutingRules":true,
		"defaultFinalAction":"proxy",
		"dnsMode":"fake-ip",
		"dnsNameservers":["https://1.1.1.1/dns-query"]
	}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST delivery-templates = %d: %s", rec.Code, rec.Body.String())
	}
	var secondTmpl map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &secondTmpl); err != nil {
		t.Fatal(err)
	}
	secondID, _ := secondTmpl["id"].(string)
	if secondID == "" || secondTmpl["proxyGroupName"] != "MobileProxy" {
		t.Fatalf("unexpected second template: %+v", secondTmpl)
	}

	rec = f.do(t, http.MethodGet, "/api/v1/delivery-templates", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET delivery-templates = %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Templates []map[string]any `json:"templates"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Templates) != 2 {
		t.Fatalf("expected 2 delivery templates, got %d", len(listResp.Templates))
	}

	// 3. Create a shared routing rule and verify template preview compiles it into Surge & Clash.
	rec = f.do(t, http.MethodPost, "/api/v1/route-rules", f.tenantID,
		`{"name":"OpenAI","match":{"type":"domain_suffix","value":"openai.com"},"targetType":"direct","minTrustClass":"T2","priority":10,"enabled":true}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create route rule = %d: %s", rec.Code, rec.Body.String())
	}

	rec = f.do(t, http.MethodPost, "/api/v1/delivery-template/preview", f.tenantID, `{"format":"surge","limit":5}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST delivery-template/preview surge = %d: %s", rec.Code, rec.Body.String())
	}
	surgeBody := rec.Body.String()
	if !strings.Contains(surgeBody, "[Proxy Group]") || !strings.Contains(surgeBody, "OfficeProxy = select") || !strings.Contains(surgeBody, "DOMAIN-SUFFIX,openai.com,DIRECT") {
		t.Fatalf("unexpected surge preview:\n%s", surgeBody)
	}

	// 4. Create an "auto" multi-client share bound to the second template and verify UA auto-detection + ?format= override.
	rec = f.do(t, http.MethodPost, "/api/v1/shares", f.tenantID,
		`{"name":"Universal Share","expression":"enabled:true","format":"auto","allowPaid":true,"templateId":"`+secondID+`","selectionMode":"dynamic","deduplicate":true,"onlyHealthy":false}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create auto share = %d: %s", rec.Code, rec.Body.String())
	}
	var shareResp createShareResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &shareResp); err != nil {
		t.Fatal(err)
	}
	if shareResp.Format != "auto" || shareResp.TemplateID != secondID || !shareResp.Deduplicate {
		t.Fatalf("unexpected share response: %+v", shareResp)
	}

	// Fetch public share with Surge User-Agent -> should render Surge INI using MobileProxy template.
	req := httptest.NewRequest(http.MethodGet, shareResp.Path, nil)
	req.Header.Set("User-Agent", "Surge/5.8.0")
	pubRec := httptest.NewRecorder()
	f.server.Handler.ServeHTTP(pubRec, req)
	if pubRec.Code != http.StatusOK {
		t.Fatalf("public share surge UA = %d: %s", pubRec.Code, pubRec.Body.String())
	}
	if !strings.Contains(pubRec.Body.String(), "[Proxy Group]") || !strings.Contains(pubRec.Body.String(), "MobileProxy = select") {
		t.Fatalf("expected Surge INI using MobileProxy template for Surge UA, got:\n%s", pubRec.Body.String())
	}

	// Fetch same URL with explicit ?format=singbox -> should render sing-box JSON.
	req2 := httptest.NewRequest(http.MethodGet, shareResp.Path+"?format=singbox", nil)
	req2.Header.Set("User-Agent", "Surge/5.8.0")
	pubRec2 := httptest.NewRecorder()
	f.server.Handler.ServeHTTP(pubRec2, req2)
	if pubRec2.Code != http.StatusOK {
		t.Fatalf("public share ?format=singbox = %d: %s", pubRec2.Code, pubRec2.Body.String())
	}
	if !strings.Contains(pubRec2.Body.String(), `"outbounds"`) {
		t.Fatalf("expected sing-box JSON for ?format=singbox, got:\n%s", pubRec2.Body.String())
	}

	// 5. Detection targets: defaults -> create custom -> update -> reset back to built-in.
	rec = f.do(t, http.MethodGet, "/api/v1/detection-targets", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET detection-targets = %d: %s", rec.Code, rec.Body.String())
	}
	var dtResp struct {
		Categories   map[string][]map[string]any `json:"categories"`
		UsingBuiltin map[string]bool             `json:"usingBuiltin"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &dtResp); err != nil {
		t.Fatal(err)
	}
	if !dtResp.UsingBuiltin["unlock"] || len(dtResp.Categories["unlock"]) < 10 {
		t.Fatalf("expected built-in unlock defaults, got %+v", dtResp.UsingBuiltin)
	}
	if !dtResp.UsingBuiltin["ip_profile"] || len(dtResp.Categories["ip_profile"]) != 1 {
		t.Fatalf("expected built-in ip_profile singleton, got %+v", dtResp.Categories["ip_profile"])
	}

	// Add custom unlock target.
	rec = f.do(t, http.MethodPost, "/api/v1/detection-targets", f.tenantID,
		`{"category":"unlock","name":"CustomAI","endpoint":"https://example.com/check","expectMarker":"ok","enabled":true}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST detection-targets = %d: %s", rec.Code, rec.Body.String())
	}
	var createdTarget struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &createdTarget); err != nil {
		t.Fatal(err)
	}

	// Verify category switched from built-in to custom.
	rec = f.do(t, http.MethodGet, "/api/v1/detection-targets", f.tenantID, "")
	if err := json.Unmarshal(rec.Body.Bytes(), &dtResp); err != nil {
		t.Fatal(err)
	}
	if dtResp.UsingBuiltin["unlock"] || len(dtResp.Categories["unlock"]) <= 1 || !strings.Contains(rec.Body.String(), `"CustomAI"`) {
		t.Fatalf("expected custom unlock merged onto built-in list with CustomAI, got usingBuiltin=%v len=%d",
			dtResp.UsingBuiltin["unlock"], len(dtResp.Categories["unlock"]))
	}

	// Reset category back to built-in.
	rec = f.do(t, http.MethodPost, "/api/v1/detection-targets/reset", f.tenantID, `{"category":"unlock"}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("POST detection-targets/reset = %d: %s", rec.Code, rec.Body.String())
	}

	rec = f.do(t, http.MethodGet, "/api/v1/detection-targets", f.tenantID, "")
	if err := json.Unmarshal(rec.Body.Bytes(), &dtResp); err != nil {
		t.Fatal(err)
	}
	if !dtResp.UsingBuiltin["unlock"] {
		t.Fatalf("expected unlock back to built-in after reset")
	}
}

func TestUpstreamPresetsIntegration(t *testing.T) {
	f := newPoolHTTPFixture(t)

	// 1. List catalog across all domains.
	rec := f.do(t, http.MethodGet, "/api/v1/upstream-presets", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET upstream-presets = %d: %s", rec.Code, rec.Body.String())
	}
	var catResp struct {
		Presets []upstreamPresetInfo `json:"presets"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &catResp); err != nil {
		t.Fatal(err)
	}
	if len(catResp.Presets) < 10 {
		t.Fatalf("expected >= 10 curated presets, got %d", len(catResp.Presets))
	}

	// 2. Sync all domains idempotently.
	rec = f.do(t, http.MethodPost, "/api/v1/upstream-presets/sync", f.tenantID, `{"domain":"all"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST upstream-presets/sync all = %d: %s", rec.Code, rec.Body.String())
	}
	var syncResp syncUpstreamPresetResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &syncResp); err != nil {
		t.Fatal(err)
	}
	if syncResp.Imported == 0 || syncResp.SyncedAt == "" {
		t.Fatalf("expected imported > 0 and syncedAt, got %+v", syncResp)
	}

	// 3. Verify templates, route rules (group and proxy targets), hosts, and detection targets carry source metadata.
	rec = f.do(t, http.MethodGet, "/api/v1/delivery-templates", f.tenantID, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "HaoMesh Standard") {
		t.Fatalf("expected synced templates with HaoMesh Standard metadata, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodGet, "/api/v1/route-rules", f.tenantID, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"targetType":"group"`) || !strings.Contains(rec.Body.String(), `"targetGroup"`) || !strings.Contains(rec.Body.String(), "MetaCubeX/meta-rules-dat") {
		t.Fatalf("expected synced route rules with group target and source metadata, got %d: %s", rec.Code, rec.Body.String())
	}
	// Built-in rules route to named policy groups; the proxy target (default
	// subscription PROXY group) must still be accepted for user-defined rules.
	rec = f.do(t, http.MethodPost, "/api/v1/route-rules", f.tenantID,
		`{"name":"Proxy target probe","priority":999,"match":{"type":"domain_suffix","value":"proxy-target.test"},"targetType":"proxy","minTrustClass":"T4"}`)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"targetType":"proxy"`) {
		t.Fatalf("expected proxy target rule creation, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodGet, "/api/v1/hosts", f.tenantID, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "521xueweihan/GitHub520") || !strings.Contains(rec.Body.String(), "dns.google") {
		t.Fatalf("expected synced hosts with GitHub520 and DoH metadata, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodGet, "/api/v1/detection-targets", f.tenantID, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "lmc999/RegionRestrictionCheck") || !strings.Contains(rec.Body.String(), "shuke12306/clash-node-purity-test") {
		t.Fatalf("expected synced detection targets with GitHub metadata, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Re-sync one single item (e.g. OpenAI target) and confirm idempotent update (imported == 0, updated == 1).
	rec = f.do(t, http.MethodPost, "/api/v1/upstream-presets/sync", f.tenantID, `{"domain":"detection_targets","category":"unlock","itemName":"OpenAI"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST single-item sync = %d: %s", rec.Code, rec.Body.String())
	}
	var itemResp syncUpstreamPresetResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &itemResp); err != nil {
		t.Fatal(err)
	}
	if itemResp.Imported != 0 || itemResp.Updated != 1 {
		t.Fatalf("expected idempotent single-item update (0 imported, 1 updated), got %+v", itemResp)
	}
}
