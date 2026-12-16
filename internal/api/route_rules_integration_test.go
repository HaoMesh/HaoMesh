package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"haomesh/internal/config"
	"haomesh/internal/store"
)

type routeHTTPFixture struct {
	server   *http.Server
	store    *store.Store
	tenantID string
	scope    store.TenantScope
	poolID   string
}

func newRouteHTTPFixture(t *testing.T) *routeHTTPFixture {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)

	tenantID := uuid.NewString()
	scope := store.TenantScope{TenantID: tenantID}
	tenants := store.NewTenantRepository(st)
	if err := tenants.EnsureDefault(ctx, store.Tenant{
		ID: tenantID, Name: "Route API", Slug: "route-api-" + tenantID[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	pool, err := store.NewPoolRepository(st).Create(ctx, scope, store.CreatePoolInput{
		Name: "Routing API Pool", Expression: "proto:vless", Strategy: store.PoolStrategySelect,
		MinTrustClass: "T1", ListenPort: 19200, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		AppEnv:            "test",
		HTTPAddr:          ":0",
		TenantIdentityKey: "route-api-identity",
		NodeSecretKey:     "route-api-secret",
		DefaultTenantID:   tenantID,
	}
	server := NewServer(cfg, st, testLogger())
	return &routeHTTPFixture{server: server, store: st, tenantID: tenantID, scope: scope, poolID: pool.ID}
}

func (f *routeHTTPFixture) do(t *testing.T, method, path, tenant, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if cookie := testSessionFor(t, f.store, tenant); cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	f.server.Handler.ServeHTTP(rec, req)
	return rec
}

func (f *routeHTTPFixture) createRule(t *testing.T, name, body string) routeRuleResponse {
	t.Helper()
	rec := f.do(t, http.MethodPost, "/api/v1/route-rules", f.tenantID, body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create rule %s = %d: %s", name, rec.Code, rec.Body.String())
	}
	var rule routeRuleResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &rule); err != nil {
		t.Fatal(err)
	}
	return rule
}

func TestRouteRuleEndpointsIntegration(t *testing.T) {
	f := newRouteHTTPFixture(t)

	rule := f.createRule(t, "pool", `{"name":"API pool","priority":10,`+
		`"match":{"type":"domain_suffix","value":"Example.COM"},`+
		`"targetType":"pool","targetId":"`+f.poolID+`","minTrustClass":"T1"}`)
	if rule.ID == "" || rule.Name != "API pool" || rule.Priority != 10 {
		t.Fatalf("created rule = %+v", rule)
	}
	if rule.Match != (store.RouteMatch{Type: store.RouteMatchDomainSuffix, Value: "example.com"}) {
		t.Fatalf("match = %+v", rule.Match)
	}
	if rule.TargetType != "pool" || rule.TargetID != f.poolID || rule.TargetName != "Routing API Pool" {
		t.Fatalf("target = %+v", rule)
	}
	if rule.MinTrustClass != "T1" || !rule.Enabled || rule.Version != 1 {
		t.Fatalf("rule fields = %+v", rule)
	}

	rec := f.do(t, http.MethodGet, "/api/v1/route-rules", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list rules = %d: %s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Rules []routeRuleResponse `json:"rules"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Rules) != 1 || listed.Rules[0].ID != rule.ID {
		t.Fatalf("listed rules = %+v", listed.Rules)
	}

	// Pool target: first match wins and the tester reports the pool name and
	// trust floor.
	rec = f.do(t, http.MethodPost, "/api/v1/route-rules/test", f.tenantID, `{"domain":"api.example.com"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("test pool = %d: %s", rec.Code, rec.Body.String())
	}
	var result routeTestResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Matched || result.Rule == nil || result.Rule.ID != rule.ID {
		t.Fatalf("pool result = %+v", result)
	}
	if result.TargetType != "pool" || result.TargetName != "Routing API Pool" ||
		result.TargetID != f.poolID || result.TargetTrustClass != "T1" ||
		result.MinTrustClass != "T1" || result.Reason != "matched" {
		t.Fatalf("pool target result = %+v", result)
	}

	// No match defaults to DIRECT.
	rec = f.do(t, http.MethodPost, "/api/v1/route-rules/test", f.tenantID, `{"domain":"other.org"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("test no rule = %d: %s", rec.Code, rec.Body.String())
	}
	result = routeTestResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Matched || result.Rule != nil || result.TargetType != "direct" ||
		result.TargetName != "DIRECT" || result.Reason != "no_rule" || result.MinTrustClass != "T4" {
		t.Fatalf("no-rule result = %+v", result)
	}

	// A higher-priority reject rule wins over the suffix pool rule.
	reject := f.createRule(t, "reject", `{"name":"Blocked","priority":5,`+
		`"match":{"type":"domain","value":"blocked.example.com"},"targetType":"reject","minTrustClass":"T2"}`)
	if reject.TargetID != "" || reject.TargetName != "REJECT" {
		t.Fatalf("reject target = %+v", reject)
	}
	rec = f.do(t, http.MethodPost, "/api/v1/route-rules/test", f.tenantID, `{"domain":"blocked.example.com"}`)
	result = routeTestResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Matched || result.Rule == nil || result.Rule.ID != reject.ID ||
		result.TargetType != "reject" || result.TargetName != "REJECT" ||
		result.MinTrustClass != "T2" || result.TargetTrustClass != "" {
		t.Fatalf("reject result = %+v", result)
	}

	// Port matcher with a numeric port payload.
	portRule := f.createRule(t, "port", `{"name":"Port","priority":1,`+
		`"match":{"type":"port","value":8443},"targetType":"direct","minTrustClass":"T4"}`)
	if portRule.Match.Value != "8443" {
		t.Fatalf("numeric port canonicalization = %+v", portRule.Match)
	}
	rec = f.do(t, http.MethodPost, "/api/v1/route-rules/test", f.tenantID, `{"ip":"203.0.113.9","port":8443}`)
	result = routeTestResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Matched || result.Rule == nil || result.Rule.ID != portRule.ID || result.TargetType != "direct" {
		t.Fatalf("port result = %+v", result)
	}

	// List is in priority order.
	rec = f.do(t, http.MethodGet, "/api/v1/route-rules", f.tenantID, "")
	listed.Rules = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Rules) != 3 || listed.Rules[0].ID != portRule.ID ||
		listed.Rules[1].ID != reject.ID || listed.Rules[2].ID != rule.ID {
		t.Fatalf("ordered rules = %+v", listed.Rules)
	}

	// Delete, then a second delete is 404.
	rec = f.do(t, http.MethodDelete, "/api/v1/route-rules/"+rule.ID, f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete rule = %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodDelete, "/api/v1/route-rules/"+rule.ID, f.tenantID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("second delete = %d, want 404", rec.Code)
	}
	// The pool rule no longer matches; the suffix was the only domain rule.
	rec = f.do(t, http.MethodPost, "/api/v1/route-rules/test", f.tenantID, `{"domain":"api.example.com"}`)
	result = routeTestResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Matched {
		t.Fatalf("deleted rule still matched: %+v", result)
	}
}

func TestRouteRuleEndpointsValidationIntegration(t *testing.T) {
	f := newRouteHTTPFixture(t)

	cases := []struct {
		name string
		body string
		want int
		code string
	}{
		{"unknown match", `{"name":"x","match":{"type":"bogus","value":"JP"},"targetType":"direct","minTrustClass":"T4"}`, 400, "invalid_route_rule"},
		{"bad geoip", `{"name":"x","match":{"type":"geoip","value":"JPN"},"targetType":"direct","minTrustClass":"T4"}`, 400, "invalid_route_rule"},
		{"bad geosite", `{"name":"x","match":{"type":"geosite","value":"bad/category"},"targetType":"direct","minTrustClass":"T4"}`, 400, "invalid_route_rule"},
		{"extra match field", `{"name":"x","match":{"type":"domain","value":"a.test","port":1},"targetType":"direct","minTrustClass":"T4"}`, 400, "invalid_json"},
		{"wildcard domain", `{"name":"x","match":{"type":"domain","value":"*.example.com"},"targetType":"direct","minTrustClass":"T4"}`, 400, "invalid_route_rule"},
		{"bad priority", `{"name":"x","priority":1001,"match":{"type":"domain","value":"a.test"},"targetType":"direct","minTrustClass":"T4"}`, 400, "invalid_route_rule"},
		{"bad trust", `{"name":"x","match":{"type":"domain","value":"a.test"},"targetType":"direct","minTrustClass":"T9"}`, 400, "invalid_route_rule"},
		{"bad target type", `{"name":"x","match":{"type":"domain","value":"a.test"},"targetType":"bogus","minTrustClass":"T4"}`, 400, "invalid_route_rule"},
		{"pool without target", `{"name":"x","match":{"type":"domain","value":"a.test"},"targetType":"pool","minTrustClass":"T1"}`, 400, "invalid_route_rule"},
		{"direct with target", `{"name":"x","match":{"type":"domain","value":"a.test"},"targetType":"direct","targetId":"` + uuid.NewString() + `","minTrustClass":"T4"}`, 400, "invalid_route_rule"},
		{"missing chain", `{"name":"x","match":{"type":"domain","value":"a.test"},"targetType":"chain","targetId":"` + uuid.NewString() + `","minTrustClass":"T1"}`, 404, "target_not_found"},
		{"missing pool", `{"name":"x","match":{"type":"domain","value":"a.test"},"targetType":"pool","targetId":"` + uuid.NewString() + `","minTrustClass":"T1"}`, 404, "target_not_found"},
		{"trust mismatch", `{"name":"x","match":{"type":"domain","value":"a.test"},"targetType":"pool","targetId":"` + f.poolID + `","minTrustClass":"T0"}`, 422, "trust_mismatch"},
	}
	for _, tc := range cases {
		rec := f.do(t, http.MethodPost, "/api/v1/route-rules", f.tenantID, tc.body)
		if rec.Code != tc.want {
			t.Fatalf("%s: status = %d, want %d: %s", tc.name, rec.Code, tc.want, rec.Body.String())
		}
		var apiErr struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &apiErr); err != nil {
			t.Fatal(err)
		}
		if apiErr.Code != tc.code {
			t.Fatalf("%s: code = %q, want %q", tc.name, apiErr.Code, tc.code)
		}
	}

	// Duplicate names are 409.
	ok := `{"name":"dup","match":{"type":"domain","value":"a.test"},"targetType":"direct","minTrustClass":"T4"}`
	if rec := f.do(t, http.MethodPost, "/api/v1/route-rules", f.tenantID, ok); rec.Code != http.StatusCreated {
		t.Fatalf("create first = %d: %s", rec.Code, rec.Body.String())
	}
	rec := f.do(t, http.MethodPost, "/api/v1/route-rules", f.tenantID, ok)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate = %d, want 409: %s", rec.Code, rec.Body.String())
	}

	// Tester validation.
	testCases := []struct {
		name string
		body string
		code string
	}{
		{"empty", `{}`, "invalid_test_input"},
		{"bad domain", `{"domain":"*.example.com"}`, "invalid_test_input"},
		{"bad ip", `{"ip":"999.1.1.1"}`, "invalid_test_input"},
		{"bad port", `{"port":0}`, "invalid_test_input"},
	}
	for _, tc := range testCases {
		rec := f.do(t, http.MethodPost, "/api/v1/route-rules/test", f.tenantID, tc.body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400: %s", tc.name, rec.Code, rec.Body.String())
		}
		var apiErr struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &apiErr); err != nil {
			t.Fatal(err)
		}
		if apiErr.Code != tc.code {
			t.Fatalf("%s: code = %q, want %q", tc.name, apiErr.Code, tc.code)
		}
	}

	if rec := f.do(t, http.MethodDelete, "/api/v1/route-rules/not-a-uuid", f.tenantID, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid id delete = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

func TestRouteRuleUpdateIntegration(t *testing.T) {
	f := newRouteHTTPFixture(t)

	rule := f.createRule(t, "pool", `{"name":"Editable","priority":10,`+
		`"match":{"type":"domain_suffix","value":"Example.COM"},`+
		`"targetType":"pool","targetId":"`+f.poolID+`","minTrustClass":"T1"}`)

	// Partial update: only name and enabled change; matcher, priority and target
	// keep their stored values.
	rec := f.do(t, http.MethodPatch, "/api/v1/route-rules/"+rule.ID, f.tenantID,
		`{"name":"Renamed","enabled":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("partial update = %d: %s", rec.Code, rec.Body.String())
	}
	var updated routeRuleResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Name != "Renamed" || updated.Enabled || updated.Priority != 10 ||
		updated.Match != rule.Match || updated.TargetType != "pool" ||
		updated.TargetID != f.poolID || updated.MinTrustClass != "T1" {
		t.Fatalf("partial update fields = %+v", updated)
	}
	if updated.Version != rule.Version+1 {
		t.Fatalf("version = %d, want %d", updated.Version, rule.Version+1)
	}

	// Matcher-only update keeps the rest and canonicalizes the value.
	rec = f.do(t, http.MethodPatch, "/api/v1/route-rules/"+rule.ID, f.tenantID,
		`{"match":{"type":"domain","value":"New.Example.COM"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("match update = %d: %s", rec.Code, rec.Body.String())
	}
	updated = routeRuleResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Match != (store.RouteMatch{Type: store.RouteMatchDomain, Value: "new.example.com"}) {
		t.Fatalf("updated match = %+v", updated.Match)
	}
	if updated.Name != "Renamed" || updated.Enabled || updated.Priority != 10 {
		t.Fatalf("match update disturbed other fields = %+v", updated)
	}

	// Switching to DIRECT requires clearing targetId; the empty string clears it.
	rec = f.do(t, http.MethodPatch, "/api/v1/route-rules/"+rule.ID, f.tenantID,
		`{"targetType":"direct","targetId":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("switch to direct = %d: %s", rec.Code, rec.Body.String())
	}
	updated = routeRuleResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.TargetType != "direct" || updated.TargetID != "" || updated.TargetName != "DIRECT" {
		t.Fatalf("direct target = %+v", updated)
	}

	// The trust floor is re-checked on every update.
	rec = f.do(t, http.MethodPatch, "/api/v1/route-rules/"+rule.ID, f.tenantID,
		`{"targetType":"pool","targetId":"`+f.poolID+`","minTrustClass":"T0"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("trust mismatch update = %d, want 422: %s", rec.Code, rec.Body.String())
	}
	var apiErr struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &apiErr); err != nil {
		t.Fatal(err)
	}
	if apiErr.Code != "trust_mismatch" {
		t.Fatalf("trust mismatch code = %q", apiErr.Code)
	}
	// The rejected update did not partially apply.
	rec = f.do(t, http.MethodGet, "/api/v1/route-rules", f.tenantID, "")
	var listed struct {
		Rules []routeRuleResponse `json:"rules"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Rules) != 1 || listed.Rules[0].TargetType != "direct" ||
		listed.Rules[0].MinTrustClass != "T1" {
		t.Fatalf("rule after rejected update = %+v", listed.Rules)
	}

	// Validation and not-found responses.
	patchCases := []struct {
		name string
		id   string
		body string
		want int
		code string
	}{
		{"empty patch", rule.ID, `{}`, 400, "invalid_update"},
		{"bad priority", rule.ID, `{"priority":1001}`, 400, "invalid_route_rule"},
		{"bad match", rule.ID, `{"match":{"type":"bogus","value":"x"}}`, 400, "invalid_route_rule"},
		{"unknown rule", uuid.NewString(), `{"enabled":true}`, 404, "not_found"},
		{"invalid id", "not-a-uuid", `{"enabled":true}`, 400, "invalid_id"},
	}
	for _, tc := range patchCases {
		rec := f.do(t, http.MethodPatch, "/api/v1/route-rules/"+tc.id, f.tenantID, tc.body)
		if rec.Code != tc.want {
			t.Fatalf("%s: status = %d, want %d: %s", tc.name, rec.Code, tc.want, rec.Body.String())
		}
		var got struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Code != tc.code {
			t.Fatalf("%s: code = %q, want %q", tc.name, got.Code, tc.code)
		}
	}
}

func TestRouteRuleReorderIntegration(t *testing.T) {
	f := newRouteHTTPFixture(t)

	first := f.createRule(t, "first", `{"name":"First","priority":30,`+
		`"match":{"type":"domain","value":"a.test"},"targetType":"direct","minTrustClass":"T4"}`)
	second := f.createRule(t, "second", `{"name":"Second","priority":10,`+
		`"match":{"type":"domain","value":"a.test"},"targetType":"direct","minTrustClass":"T4"}`)
	third := f.createRule(t, "third", `{"name":"Third","priority":20,`+
		`"match":{"type":"domain","value":"a.test"},"targetType":"direct","minTrustClass":"T4"}`)

	// Partial reorder: only First and Second move; Third keeps priority 20.
	rec := f.do(t, http.MethodPatch, "/api/v1/route-rules/order", f.tenantID,
		`[{"id":"`+first.ID+`","priority":1},{"id":"`+second.ID+`","priority":2}]`)
	if rec.Code != http.StatusOK {
		t.Fatalf("reorder = %d: %s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Rules []routeRuleResponse `json:"rules"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Rules) != 3 || listed.Rules[0].ID != first.ID ||
		listed.Rules[1].ID != second.ID || listed.Rules[2].ID != third.ID {
		t.Fatalf("reordered rules = %+v", listed.Rules)
	}
	if listed.Rules[0].Priority != 1 || listed.Rules[1].Priority != 2 || listed.Rules[2].Priority != 20 {
		t.Fatalf("reordered priorities = %+v", listed.Rules)
	}

	// The tester follows the new priority order.
	rec = f.do(t, http.MethodPost, "/api/v1/route-rules/test", f.tenantID, `{"domain":"a.test"}`)
	var result routeTestResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Rule == nil || result.Rule.ID != first.ID {
		t.Fatalf("tester after reorder = %+v", result)
	}

	// Reorder validation.
	if rec := f.do(t, http.MethodPatch, "/api/v1/route-rules/order", f.tenantID, `[]`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty reorder = %d, want 400", rec.Code)
	}
	dup := `[{"id":"` + first.ID + `","priority":5},{"id":"` + first.ID + `","priority":6}]`
	if rec := f.do(t, http.MethodPatch, "/api/v1/route-rules/order", f.tenantID, dup); rec.Code != http.StatusBadRequest {
		t.Fatalf("duplicate reorder = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	badPriority := `[{"id":"` + first.ID + `","priority":1001}]`
	if rec := f.do(t, http.MethodPatch, "/api/v1/route-rules/order", f.tenantID, badPriority); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad priority reorder = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if rec := f.do(t, http.MethodPatch, "/api/v1/route-rules/order", f.tenantID,
		`[{"id":"not-a-uuid","priority":1}]`); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid id reorder = %d, want 400: %s", rec.Code, rec.Body.String())
	}

	// A batch containing an id from another tenant is rejected as a whole and
	// changes nothing.
	otherTenant := uuid.NewString()
	otherScope := store.TenantScope{TenantID: otherTenant}
	tenants := store.NewTenantRepository(f.store)
	if err := tenants.EnsureDefault(context.Background(), store.Tenant{
		ID: otherTenant, Name: "Reorder Other", Slug: "route-reorder-" + otherTenant[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), otherScope) })
	foreign, err := store.NewRouteRuleRepository(f.store).Create(context.Background(), otherScope, store.CreateRouteRuleInput{
		Name: "Foreign", Match: store.RouteMatch{Type: store.RouteMatchDomain, Value: "foreign.test"},
		TargetType: store.RouteTargetDirect, MinTrustClass: "T4",
	})
	if err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodPatch, "/api/v1/route-rules/order", f.tenantID,
		`[{"id":"`+third.ID+`","priority":-5},{"id":"`+foreign.ID+`","priority":-6}]`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant reorder = %d, want 404: %s", rec.Code, rec.Body.String())
	}

	rec = f.do(t, http.MethodGet, "/api/v1/route-rules", f.tenantID, "")
	listed.Rules = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Rules) != 3 || listed.Rules[0].ID != first.ID ||
		listed.Rules[1].ID != second.ID || listed.Rules[2].ID != third.ID ||
		listed.Rules[2].Priority != 20 {
		t.Fatalf("rules after rejected reorder = %+v", listed.Rules)
	}
}

func TestRouteRuleEndpointsTenantIsolationIntegration(t *testing.T) {
	f := newRouteHTTPFixture(t)

	rule := f.createRule(t, "isolated", `{"name":"Isolated","match":{"type":"domain","value":"a.test"},`+
		`"targetType":"direct","minTrustClass":"T4"}`)

	otherTenant := uuid.NewString()
	otherScope := store.TenantScope{TenantID: otherTenant}
	tenants := store.NewTenantRepository(f.store)
	if err := tenants.EnsureDefault(context.Background(), store.Tenant{
		ID: otherTenant, Name: "Other", Slug: "route-other-" + otherTenant[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), otherScope) })

	rec := f.do(t, http.MethodGet, "/api/v1/route-rules", otherTenant, "")
	var listed struct {
		Rules []routeRuleResponse `json:"rules"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || len(listed.Rules) != 0 {
		t.Fatalf("other tenant list = %d %+v", rec.Code, listed.Rules)
	}
	if rec := f.do(t, http.MethodDelete, "/api/v1/route-rules/"+rule.ID, otherTenant, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant delete = %d, want 404", rec.Code)
	}
	if rec := f.do(t, http.MethodPatch, "/api/v1/route-rules/"+rule.ID, otherTenant, `{"enabled":false}`); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant update = %d, want 404", rec.Code)
	}
	if rec := f.do(t, http.MethodPatch, "/api/v1/route-rules/order", otherTenant,
		`[{"id":"`+rule.ID+`","priority":1}]`); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant reorder = %d, want 404", rec.Code)
	}
	// The tester in tenant B sees none of tenant A's rules.
	rec = f.do(t, http.MethodPost, "/api/v1/route-rules/test", otherTenant, `{"domain":"a.test"}`)
	var result routeTestResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Matched || result.Reason != "no_rule" {
		t.Fatalf("cross-tenant tester = %+v", result)
	}
}
