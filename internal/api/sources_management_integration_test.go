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

func TestSourceManagementHTTPIntegration(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	tenantID := uuid.NewString()
	tenants := store.NewTenantRepository(st)
	if err := tenants.EnsureDefault(ctx, store.Tenant{
		ID: tenantID, Name: "Source mgmt " + tenantID[:8], Slug: "source-mgmt-" + tenantID[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = tenants.Delete(context.Background(), store.TenantScope{TenantID: tenantID})
	})

	cfg := config.Config{
		AppEnv: "test", HTTPAddr: ":0", TenantIdentityKey: "source-mgmt-identity",
		NodeSecretKey: "source-mgmt-secret", DefaultTenantID: tenantID,
	}
	handler := newServer(cfg, st, testLogger()).handler()

	do := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie := testSessionFor(t, st, tenantID); cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	proxyNodeID := uuid.NewString()
	if _, err := st.Pool().Exec(ctx,
		`INSERT INTO nodes (id, tenant_id, identity_hash, protocol, server, port)
		 VALUES ($1,$2,$3,'vless','proxy.example.com',443)`,
		proxyNodeID, tenantID, "proxy-"+proxyNodeID); err != nil {
		t.Fatalf("insert proxy node: %v", err)
	}

	create := `{
	  "name":"managed","kind":"subscription_url","url":"https://example.com/sub",
	  "visibility":"private","trustClass":"T1","category":"paid_subscription",
	  "refreshIntervalSec":1800,"scheduleEnabled":false,"userAgent":"HaoMesh-test",
	  "headers":{"X-Token":"abc"},"note":"primary airport",
	  "nameFilter":"(?i)netflix","nameExclude":"剩余|到期","protocolAllow":["vmess","vless"],"protocolDeny":["ss"],
	  "logo":"data:image/png;base64,AAAA","groupName":"main","parseUsage":false,
	  "insecureTls":true,"recheckAfterRefresh":true,"autoCountry":true,
	  "nameReplacements":[{"pattern":"(?i)netflix","replacement":"NF"}],"uniqueNames":true
	}`
	create = strings.Replace(create, `"uniqueNames":true`, `"uniqueNames":true,"proxyNodeId":"`+proxyNodeID+`"`, 1)
	rec := do(http.MethodPost, "/api/v1/sources", create)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	var created sourceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	if created.ScheduleEnabled || created.Note != "primary airport" ||
		created.Headers["X-Token"] != "abc" || created.NameFilter != "(?i)netflix" || created.NameExclude != "剩余|到期" ||
		len(created.ProtocolAllow) != 2 || created.ProtocolDeny[0] != "ss" {
		t.Fatalf("created source = %+v", created)
	}
	if created.Logo == "" || created.GroupName != "main" || created.ParseUsage ||
		!created.InsecureTLS || !created.RecheckAfterRefresh || !created.AutoCountry ||
		len(created.NameReplacements) != 1 || !created.UniqueNames ||
		created.ProxyNodeID != proxyNodeID {
		t.Fatalf("created management fields = %+v", created)
	}

	update := `{
	  "scheduleEnabled":true,"headers":{"X-New":"1"},"nameFilter":"","nameExclude":"",
	  "protocolAllow":["trojan"],"protocolDeny":[],"kind":"manual"
	}`
	rec = do(http.MethodPatch, "/api/v1/sources/"+created.ID, update)
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d body=%s", rec.Code, rec.Body.String())
	}
	var updated sourceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode updated: %v", err)
	}
	if !updated.ScheduleEnabled || updated.Headers["X-New"] != "1" || len(updated.Headers) != 1 ||
		updated.NameFilter != "" || updated.NameExclude != "" || len(updated.ProtocolAllow) != 1 ||
		updated.ProtocolAllow[0] != "trojan" || len(updated.ProtocolDeny) != 0 {
		t.Fatalf("updated source = %+v", updated)
	}
	if updated.Kind != "manual" {
		t.Fatalf("updated kind = %q, want manual", updated.Kind)
	}
	// Switching back to subscription_url uses the existing URL.
	if rec := do(http.MethodPatch, "/api/v1/sources/"+created.ID, `{"kind":"subscription_url"}`); rec.Code != http.StatusOK {
		t.Fatalf("switch back status = %d body=%s", rec.Code, rec.Body.String())
	}

	nodeID := uuid.NewString()
	if _, err := st.Pool().Exec(ctx,
		`INSERT INTO nodes (id, tenant_id, identity_hash, protocol, server, port, display_name)
		 VALUES ($1,$2,$3,'vless','jp.example.com',443,'JP node')`,
		nodeID, tenantID, "node-"+nodeID); err != nil {
		t.Fatalf("insert node: %v", err)
	}
	if _, err := st.Pool().Exec(ctx,
		`INSERT INTO sightings (tenant_id, source_id, node_id, name_in_source, trust_class, visibility)
		 VALUES ($1,$2,$3,'🇯🇵 Tokyo 01','T1','private')`,
		tenantID, created.ID, nodeID); err != nil {
		t.Fatalf("insert sighting: %v", err)
	}
	rec = do(http.MethodPost, "/api/v1/sources/"+created.ID+"/backfill-country", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("backfill status = %d body=%s", rec.Code, rec.Body.String())
	}
	var backfill struct {
		Updated int `json:"updated"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &backfill); err != nil || backfill.Updated != 1 {
		t.Fatalf("backfill = %+v err=%v", backfill, err)
	}
	var country string
	if err := st.Pool().QueryRow(ctx,
		`SELECT COALESCE(metric_country,'') FROM nodes WHERE tenant_id=$1 AND id=$2`,
		tenantID, nodeID).Scan(&country); err != nil || country != "JP" {
		t.Fatalf("node country = %q err=%v", country, err)
	}

	invalid := []string{
		`{"nameFilter":"["}`,
		`{"headers":{"Host":"example.com"}}`,
		`{"protocolAllow":["ss"],"protocolDeny":["ss"]}`,
		`{"protocolAllow":["ftp"]}`,
		`{"proxyNodeId":"00000000-0000-0000-0000-0000000000ff"}`,
	}
	for _, body := range invalid {
		if rec := do(http.MethodPatch, "/api/v1/sources/"+created.ID, body); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid body %s status = %d body=%s", body, rec.Code, rec.Body.String())
		}
	}
}
