package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"

	"nodehub/internal/store"
)

type hostErrorBody struct {
	Code string `json:"code"`
}

func TestHostEndpointsIntegration(t *testing.T) {
	f := newPoolHTTPFixture(t)

	rec := f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
		`{"name":"Host Pool","expression":"proto:vless","strategy":"select","minTrustClass":"T1","maxNodes":10,"listenAddr":"127.0.0.1","listenPort":19400}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create pool = %d: %s", rec.Code, rec.Body.String())
	}
	var pool poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &pool); err != nil {
		t.Fatal(err)
	}

	rec = f.do(t, http.MethodPost, "/api/v1/shares", f.tenantID,
		`{"name":"Host Share","expression":"proto:vless","format":"clash"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create share = %d: %s", rec.Code, rec.Body.String())
	}
	var share createShareResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &share); err != nil {
		t.Fatal(err)
	}

	// Global host: hostname is lowercased, IP is returned without a prefix.
	rec = f.do(t, http.MethodPost, "/api/v1/hosts", f.tenantID,
		`{"hostname":"API.Example.COM","ip":"192.0.2.10","scope":"global","note":"office dns"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create global host = %d: %s", rec.Code, rec.Body.String())
	}
	var global hostResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &global); err != nil {
		t.Fatal(err)
	}
	if global.Hostname != "api.example.com" || global.IP != "192.0.2.10" {
		t.Fatalf("global host = %+v", global)
	}
	if global.Scope != store.HostScopeGlobal || global.ScopeID != "" || !global.Enabled || global.Note != "office dns" {
		t.Fatalf("global host fields = %+v", global)
	}

	rec = f.do(t, http.MethodPost, "/api/v1/hosts", f.tenantID,
		`{"hostname":"pool.example.com","ip":"2001:db8::1","scope":"pool","scopeId":"`+pool.ID+`"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create pool host = %d: %s", rec.Code, rec.Body.String())
	}
	var poolHost hostResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &poolHost); err != nil {
		t.Fatal(err)
	}
	if poolHost.ScopeID != pool.ID || poolHost.IP != "2001:db8::1" || !poolHost.Enabled {
		t.Fatalf("pool host = %+v", poolHost)
	}

	rec = f.do(t, http.MethodPost, "/api/v1/hosts", f.tenantID,
		`{"hostname":"share.example.com","ip":"192.0.2.30","scope":"share","scopeId":"`+share.ID+`"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create share host = %d: %s", rec.Code, rec.Body.String())
	}

	rec = f.do(t, http.MethodPost, "/api/v1/hosts", f.tenantID,
		`{"hostname":"off.example.com","ip":"192.0.2.40","resolver":"system","scope":"global","enabled":false}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create disabled host = %d: %s", rec.Code, rec.Body.String())
	}
	var offHost hostResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &offHost); err != nil {
		t.Fatal(err)
	}
	if offHost.Resolver != "system" {
		t.Fatalf("created host resolver = %q, want system", offHost.Resolver)
	}

	// Duplicate after case folding.
	rec = f.do(t, http.MethodPost, "/api/v1/hosts", f.tenantID,
		`{"hostname":"api.example.com","ip":"192.0.2.11","scope":"global"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate host = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	var dupErr hostErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &dupErr); err != nil {
		t.Fatal(err)
	}
	if dupErr.Code != "host_exists" {
		t.Fatalf("duplicate code = %q", dupErr.Code)
	}

	// Validation and scope target errors.
	cases := []struct {
		name   string
		body   string
		status int
		code   string
	}{
		{"bad hostname", `{"hostname":"-bad.example.com","ip":"192.0.2.1","scope":"global"}`, http.StatusBadRequest, "invalid_hostname"},
		{"bad ip", `{"hostname":"bad.example.com","ip":"not-an-ip","scope":"global"}`, http.StatusBadRequest, "invalid_ip"},
		{"bad resolver", `{"hostname":"resolver.example.com","ip":"192.0.2.1","resolver":"bad\nresolver","scope":"global"}`, http.StatusBadRequest, "invalid_resolver"},
		{"global with scope", `{"hostname":"global2.example.com","ip":"192.0.2.1","scope":"global","scopeId":"` + pool.ID + `"}`, http.StatusBadRequest, "invalid_scope"},
		{"pool without scope", `{"hostname":"pool2.example.com","ip":"192.0.2.1","scope":"pool"}`, http.StatusBadRequest, "invalid_scope"},
		{"unknown pool", `{"hostname":"pool3.example.com","ip":"192.0.2.1","scope":"pool","scopeId":"` + uuid.NewString() + `"}`, http.StatusNotFound, "scope_target_not_found"},
		{"bad note", `{"hostname":"note.example.com","ip":"192.0.2.1","scope":"global","note":"line\nbreak"}`, http.StatusBadRequest, "invalid_note"},
	}
	for _, tc := range cases {
		rec := f.do(t, http.MethodPost, "/api/v1/hosts", f.tenantID, tc.body)
		if rec.Code != tc.status {
			t.Fatalf("%s = %d, want %d: %s", tc.name, rec.Code, tc.status, rec.Body.String())
		}
		var body hostErrorBody
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Code != tc.code {
			t.Fatalf("%s code = %q, want %q", tc.name, body.Code, tc.code)
		}
	}

	// A pool belonging to another tenant is indistinguishable from a missing one.
	otherTenant := uuid.NewString()
	otherScope := store.TenantScope{TenantID: otherTenant}
	tenants := store.NewTenantRepository(f.store)
	if err := tenants.EnsureDefault(context.Background(), store.Tenant{
		ID: otherTenant, Name: "Host Other", Slug: "host-other-" + otherTenant[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), otherScope) })
	otherPool, err := store.NewPoolRepository(f.store).Create(context.Background(), otherScope, store.CreatePoolInput{
		Name: "Other Pool", Expression: "proto:vless", Strategy: store.PoolStrategySelect,
		MinTrustClass: "T1", MaxNodes: 10, ListenAddr: "127.0.0.1", ListenPort: 19401, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodPost, "/api/v1/hosts", f.tenantID,
		`{"hostname":"cross.example.com","ip":"192.0.2.1","scope":"pool","scopeId":"`+otherPool.ID+`"}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant pool target = %d, want 404: %s", rec.Code, rec.Body.String())
	}

	// List is ordered by hostname then scope.
	rec = f.do(t, http.MethodGet, "/api/v1/hosts", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list hosts = %d: %s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Hosts []hostResponse `json:"hosts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Hosts) != 4 {
		t.Fatalf("listed hosts = %d, want 4", len(listed.Hosts))
	}
	wantOrder := []string{"api.example.com", "off.example.com", "pool.example.com", "share.example.com"}
	for i, want := range wantOrder {
		if listed.Hosts[i].Hostname != want {
			t.Fatalf("host order[%d] = %q, want %q", i, listed.Hosts[i].Hostname, want)
		}
	}

	// Tenant isolation for list.
	rec = f.do(t, http.MethodGet, "/api/v1/hosts", otherTenant, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("other tenant list = %d", rec.Code)
	}
	var otherList struct {
		Hosts []hostResponse `json:"hosts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &otherList); err != nil {
		t.Fatal(err)
	}
	if len(otherList.Hosts) != 0 {
		t.Fatalf("other tenant saw %d hosts", len(otherList.Hosts))
	}

	// Pool preview: global + this pool, never share-scoped or disabled hosts.
	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+pool.ID+"/preview", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("pool preview = %d: %s", rec.Code, rec.Body.String())
	}
	var poolPreview poolPreviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &poolPreview); err != nil {
		t.Fatal(err)
	}
	poolHosts := parseYAMLHosts(t, []byte(poolPreview.Content))
	wantPoolHosts := map[string]string{
		"api.example.com":  "192.0.2.10",
		"pool.example.com": "2001:db8::1",
	}
	if !equalStringMaps(poolHosts, wantPoolHosts) {
		t.Fatalf("pool preview hosts = %v, want %v", poolHosts, wantPoolHosts)
	}
	for _, forbidden := range []string{"share.example.com", "off.example.com"} {
		if _, ok := poolHosts[forbidden]; ok {
			t.Fatalf("pool preview leaked %s", forbidden)
		}
	}

	// Public share: global + this share, never pool-scoped.
	rec = f.do(t, http.MethodGet, share.Path, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("public share = %d: %s", rec.Code, rec.Body.String())
	}
	shareHosts := parseYAMLHosts(t, rec.Body.Bytes())
	wantShareHosts := map[string]string{
		"api.example.com":   "192.0.2.10",
		"share.example.com": "192.0.2.30",
	}
	if !equalStringMaps(shareHosts, wantShareHosts) {
		t.Fatalf("share hosts = %v, want %v", shareHosts, wantShareHosts)
	}
	if _, ok := shareHosts["pool.example.com"]; ok {
		t.Fatal("share leaked a pool-scoped host")
	}

	// Cross-tenant delete is a 404; own delete is idempotent only once.
	rec = f.do(t, http.MethodDelete, "/api/v1/hosts/"+global.ID, otherTenant, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant delete = %d, want 404", rec.Code)
	}
	rec = f.do(t, http.MethodDelete, "/api/v1/hosts/"+global.ID, f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete host = %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodDelete, "/api/v1/hosts/"+global.ID, f.tenantID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("second delete = %d, want 404", rec.Code)
	}
	rec = f.do(t, http.MethodDelete, "/api/v1/hosts/not-a-uuid", f.tenantID, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid id delete = %d, want 400", rec.Code)
	}
}

func TestHostUpdateIntegration(t *testing.T) {
	f := newPoolHTTPFixture(t)

	rec := f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
		`{"name":"Update Pool","expression":"proto:vless","strategy":"select","minTrustClass":"T1","maxNodes":10,"listenAddr":"127.0.0.1","listenPort":19410}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create pool = %d: %s", rec.Code, rec.Body.String())
	}
	var pool poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &pool); err != nil {
		t.Fatal(err)
	}

	createHost := func(body string) hostResponse {
		t.Helper()
		rec := f.do(t, http.MethodPost, "/api/v1/hosts", f.tenantID, body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create host = %d: %s", rec.Code, rec.Body.String())
		}
		var h hostResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &h); err != nil {
			t.Fatal(err)
		}
		return h
	}
	patchHost := func(id, tenant, body string) (*httptest.ResponseRecorder, hostResponse) {
		t.Helper()
		rec := f.do(t, http.MethodPatch, "/api/v1/hosts/"+id, tenant, body)
		var h hostResponse
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &h); err != nil {
				t.Fatal(err)
			}
		}
		return rec, h
	}
	assertCode := func(name string, rec *httptest.ResponseRecorder, status int, code string) {
		t.Helper()
		if rec.Code != status {
			t.Fatalf("%s = %d, want %d: %s", name, rec.Code, status, rec.Body.String())
		}
		var body hostErrorBody
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Code != code {
			t.Fatalf("%s code = %q, want %q", name, body.Code, code)
		}
	}

	global := createHost(`{"hostname":"api.example.com","ip":"192.0.2.10","scope":"global","note":"keep me"}`)
	otherGlobal := createHost(`{"hostname":"other.example.com","ip":"192.0.2.11","scope":"global"}`)
	poolHost := createHost(`{"hostname":"pool.example.com","ip":"2001:db8::1","scope":"pool","scopeId":"` + pool.ID + `","note":"pinned"}`)

	// Partial update: only ip changes; scope, target, note and enabled survive.
	rec, updated := patchHost(poolHost.ID, f.tenantID, `{"ip":"192.0.2.77"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch ip = %d: %s", rec.Code, rec.Body.String())
	}
	if updated.IP != "192.0.2.77" || updated.Hostname != "pool.example.com" ||
		updated.Scope != store.HostScopePool || updated.ScopeID != pool.ID ||
		updated.Note != "pinned" || !updated.Enabled {
		t.Fatalf("partial update merged wrongly: %+v", updated)
	}

	// editable resolver and note.
	rec, updated = patchHost(poolHost.ID, f.tenantID, `{"resolver":"system","note":"edited"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch resolver = %d: %s", rec.Code, rec.Body.String())
	}
	if updated.Resolver != "system" || updated.Note != "edited" || updated.IP != "192.0.2.77" {
		t.Fatalf("resolver/note update = %+v", updated)
	}

	// Hostname is normalized on update.
	rec, updated = patchHost(global.ID, f.tenantID, `{"hostname":"API2.Example.COM"}`)
	if rec.Code != http.StatusOK || updated.Hostname != "api2.example.com" {
		t.Fatalf("hostname update = %d %+v: %s", rec.Code, updated, rec.Body.String())
	}

	// Enable/disable toggle.
	rec, updated = patchHost(poolHost.ID, f.tenantID, `{"enabled":false}`)
	if rec.Code != http.StatusOK || updated.Enabled {
		t.Fatalf("disable = %d %+v: %s", rec.Code, updated, rec.Body.String())
	}
	rec, updated = patchHost(poolHost.ID, f.tenantID, `{"enabled":true}`)
	if rec.Code != http.StatusOK || !updated.Enabled {
		t.Fatalf("enable = %d %+v: %s", rec.Code, updated, rec.Body.String())
	}

	// Switching to global clears the deep link; a non-empty scopeId with the
	// merged global scope is rejected.
	rec, updated = patchHost(poolHost.ID, f.tenantID, `{"scope":"global"}`)
	if rec.Code != http.StatusOK || updated.Scope != store.HostScopeGlobal || updated.ScopeID != "" {
		t.Fatalf("scope global = %d %+v: %s", rec.Code, updated, rec.Body.String())
	}
	rec, _ = patchHost(poolHost.ID, f.tenantID, `{"scopeId":"`+pool.ID+`"}`)
	assertCode("global scope with scopeId", rec, http.StatusBadRequest, "invalid_scope")
	rec, _ = patchHost(poolHost.ID, f.tenantID, `{"scope":"pool"}`)
	assertCode("pool scope without scopeId", rec, http.StatusBadRequest, "invalid_scope")
	rec, updated = patchHost(poolHost.ID, f.tenantID, `{"scope":"pool","scopeId":"`+pool.ID+`"}`)
	if rec.Code != http.StatusOK || updated.Scope != store.HostScopePool || updated.ScopeID != pool.ID {
		t.Fatalf("scope back to pool = %d %+v: %s", rec.Code, updated, rec.Body.String())
	}
	rec, _ = patchHost(poolHost.ID, f.tenantID, `{"scopeId":""}`)
	assertCode("empty scopeId", rec, http.StatusBadRequest, "invalid_scope")

	// Another tenant's pool target is indistinguishable from a missing one.
	otherTenant := uuid.NewString()
	otherScope := store.TenantScope{TenantID: otherTenant}
	tenants := store.NewTenantRepository(f.store)
	if err := tenants.EnsureDefault(context.Background(), store.Tenant{
		ID: otherTenant, Name: "Update Other", Slug: "update-other-" + otherTenant[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), otherScope) })
	otherPool, err := store.NewPoolRepository(f.store).Create(context.Background(), otherScope, store.CreatePoolInput{
		Name: "Other Update Pool", Expression: "proto:vless", Strategy: store.PoolStrategySelect,
		MinTrustClass: "T1", MaxNodes: 10, ListenAddr: "127.0.0.1", ListenPort: 19411, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec, _ = patchHost(poolHost.ID, f.tenantID, `{"scopeId":"`+otherPool.ID+`"}`)
	assertCode("cross-tenant scope target", rec, http.StatusNotFound, "scope_target_not_found")

	// Renaming onto an existing (hostname, scope) pair is a 409.
	rec, _ = patchHost(otherGlobal.ID, f.tenantID, `{"hostname":"API2.EXAMPLE.COM"}`)
	assertCode("duplicate hostname", rec, http.StatusConflict, "host_exists")

	// Cross-tenant update is a 404 and must not mutate the owner's row.
	rec, _ = patchHost(global.ID, otherTenant, `{"note":"stolen","enabled":false}`)
	assertCode("cross-tenant update", rec, http.StatusNotFound, "not_found")
	rec, updated = patchHost(global.ID, f.tenantID, `{"note":"owner edit"}`)
	if rec.Code != http.StatusOK || updated.Note != "owner edit" || !updated.Enabled {
		t.Fatalf("owner update after cross-tenant attempt = %d %+v: %s", rec.Code, updated, rec.Body.String())
	}

	// Missing and malformed ids.
	rec, _ = patchHost(uuid.NewString(), f.tenantID, `{"note":"x"}`)
	assertCode("missing host", rec, http.StatusNotFound, "not_found")
	rec, _ = patchHost("not-a-uuid", f.tenantID, `{"note":"x"}`)
	assertCode("invalid host id", rec, http.StatusBadRequest, "invalid_id")

	// Reject invalid values on update.
	rec, _ = patchHost(global.ID, f.tenantID, `{"ip":"nope"}`)
	assertCode("invalid ip", rec, http.StatusBadRequest, "invalid_ip")
	rec, _ = patchHost(global.ID, f.tenantID, `{"resolver":"bad\nresolver"}`)
	assertCode("invalid resolver", rec, http.StatusBadRequest, "invalid_resolver")
}

func parseYAMLHosts(t *testing.T, content []byte) map[string]string {
	t.Helper()
	var doc struct {
		Hosts map[string]string `yaml:"hosts"`
	}
	if err := yaml.Unmarshal(content, &doc); err != nil {
		t.Fatalf("parse rendered YAML: %v\n%s", err, content)
	}
	return doc.Hosts
}

func equalStringMaps(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
