package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"haomesh/internal/secret"
	"haomesh/internal/store"
)

// poolAPITestSecretKey must match the NodeSecretKey set by newPoolHTTPFixture.
const poolAPITestSecretKey = "pool-api-secret"

func decodeRuntimeStatus(t *testing.T, body []byte) runtimeStatusResponse {
	t.Helper()
	var out runtimeStatusResponse
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode runtime status: %v: %s", err, body)
	}
	return out
}

func createRuntimeTestPool(t *testing.T, f *poolHTTPFixture, body string) poolResponse {
	t.Helper()
	rec := f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID, body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create pool = %d: %s", rec.Code, rec.Body.String())
	}
	var p poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPoolRuntimeEndpointsIntegration(t *testing.T) {
	f := newPoolHTTPFixture(t)
	pool := createRuntimeTestPool(t, f,
		`{"name":"Runtime","expression":"proto:vless","strategy":"url-test","minTrustClass":"T1","listenAddr":"127.0.0.1","listenPort":18600}`)
	base := "/api/v1/pools/" + pool.ID + "/runtime"

	// No binding is an explicit stopped state.
	rec := f.do(t, http.MethodGet, base, f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("initial runtime = %d: %s", rec.Code, rec.Body.String())
	}
	initial := decodeRuntimeStatus(t, rec.Body.Bytes())
	if initial.Status != "stopped" || initial.DesiredAction != "stop" || initial.Version != 0 ||
		initial.ConfigVersionID != "" || initial.RuntimeID != "" || initial.UpdatedAt != "" {
		t.Fatalf("initial runtime = %+v", initial)
	}

	// Apply compiles, encrypts, stores a draft and requests desired state.
	rec = f.do(t, http.MethodPost, base+"/apply", f.tenantID, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("apply = %d: %s", rec.Code, rec.Body.String())
	}
	applied := decodeRuntimeStatus(t, rec.Body.Bytes())
	if applied.Status != "pending" || applied.DesiredAction != "apply" || applied.Version != 1 {
		t.Fatalf("applied runtime = %+v", applied)
	}
	if applied.ConfigVersionID == "" || applied.Checksum == "" {
		t.Fatalf("applied runtime ids = %+v", applied)
	}
	if _, err := hex.DecodeString(applied.Checksum); err != nil || len(applied.Checksum) != 64 {
		t.Fatalf("checksum %q is not a SHA-256 hex digest", applied.Checksum)
	}
	for _, forbidden := range []string{"mixed-port", "authentication:", "proxies:", "password", "api-a.example.com"} {
		if strings.Contains(rec.Body.String(), forbidden) {
			t.Fatalf("apply response leaked config material %q: %s", forbidden, rec.Body.String())
		}
	}

	// The stored envelope decrypts only with the version-bound associated data.
	repo := store.NewGatewayRepository(f.store)
	cv, err := repo.GetConfigVersion(context.Background(), f.scope, applied.ConfigVersionID)
	if err != nil {
		t.Fatal(err)
	}
	if cv.Status != store.ConfigStatusDraft {
		t.Fatalf("new version status = %s, want draft", cv.Status)
	}
	if cv.ContentRef != "db:"+cv.ID {
		t.Fatalf("content ref = %q", cv.ContentRef)
	}
	if strings.Contains(string(cv.ContentCiphertext), "mixed-port") || strings.Contains(string(cv.ContentCiphertext), "api-a.example.com") {
		t.Fatal("stored ciphertext contains plaintext config")
	}
	box, err := secret.New([]byte(poolAPITestSecretKey))
	if err != nil {
		t.Fatal(err)
	}
	plaintext, err := box.Open(cv.ContentCiphertext, cv.ContentNonce,
		secret.ConfigVersionAssociatedData(f.tenantID, cv.ID), cv.KeyVersion)
	if err != nil {
		t.Fatalf("open stored config: %v", err)
	}
	for _, want := range []string{"mixed-port: 18600", "api-a.example.com", "authentication:"} {
		if !strings.Contains(string(plaintext), want) {
			t.Fatalf("decrypted config missing %q", want)
		}
	}
	wantSum := sha256.Sum256(plaintext)
	if hex.EncodeToString(wantSum[:]) != cv.Checksum {
		t.Fatalf("checksum mismatch: stored %s, computed %s", cv.Checksum, hex.EncodeToString(wantSum[:]))
	}
	if _, err := box.Open(cv.ContentCiphertext, cv.ContentNonce,
		secret.ConfigVersionAssociatedData(f.tenantID, uuid.NewString()), cv.KeyVersion); err == nil {
		t.Fatal("ciphertext opened under a different version id")
	}

	// Status reflects the pending desired state.
	rec = f.do(t, http.MethodGet, base, f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("runtime after apply = %d: %s", rec.Code, rec.Body.String())
	}
	status := decodeRuntimeStatus(t, rec.Body.Bytes())
	if status.Status != "pending" || status.DesiredAction != "apply" || status.ConfigVersionID != applied.ConfigVersionID || status.Version != 1 {
		t.Fatalf("runtime after apply = %+v", status)
	}

	// No superseded version yet.
	rec = f.do(t, http.MethodPost, base+"/rollback", f.tenantID, "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("rollback without candidate = %d: %s", rec.Code, rec.Body.String())
	}
	if code := apiErrorCode(t, rec.Body.Bytes()); code != "no_rollback_version" {
		t.Fatalf("rollback error code = %q", code)
	}

	// Simulate the gateway process activating v1, then apply and activate v2.
	binding, err := repo.GetRuntimeBinding(context.Background(), f.scope, store.RuntimeResourcePool, pool.ID, store.DefaultRuntimeType)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkRuntimeActive(context.Background(), binding.ID, "runtime-1", cv.ID); err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodPost, base+"/apply", f.tenantID, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("second apply = %d: %s", rec.Code, rec.Body.String())
	}
	second := decodeRuntimeStatus(t, rec.Body.Bytes())
	if second.Version != 2 {
		t.Fatalf("second apply version = %d, want 2", second.Version)
	}
	if err := repo.MarkRuntimeActive(context.Background(), binding.ID, "runtime-2", second.ConfigVersionID); err != nil {
		t.Fatal(err)
	}

	// Rollback now targets v1 and only records desired state.
	rec = f.do(t, http.MethodPost, base+"/rollback", f.tenantID, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("rollback = %d: %s", rec.Code, rec.Body.String())
	}
	rolledBack := decodeRuntimeStatus(t, rec.Body.Bytes())
	if rolledBack.Status != "pending" || rolledBack.DesiredAction != "rollback" ||
		rolledBack.Version != 1 || rolledBack.ConfigVersionID != cv.ID {
		t.Fatalf("rollback runtime = %+v", rolledBack)
	}

	// Stop keeps the referenced version.
	rec = f.do(t, http.MethodPost, base+"/stop", f.tenantID, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("stop = %d: %s", rec.Code, rec.Body.String())
	}
	stopped := decodeRuntimeStatus(t, rec.Body.Bytes())
	if stopped.Status != "pending" || stopped.DesiredAction != "stop" || stopped.ConfigVersionID != cv.ID || stopped.Version != 1 {
		t.Fatalf("stop runtime = %+v", stopped)
	}

	// Missing and malformed pool ids are 404 on every endpoint.
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		for _, suffix := range []string{"", "/apply", "/rollback", "/stop"} {
			if (method == http.MethodGet) != (suffix == "") {
				continue
			}
			for _, id := range []string{uuid.NewString(), "not-a-uuid"} {
				rec := f.do(t, method, "/api/v1/pools/"+id+"/runtime"+suffix, f.tenantID, "")
				if rec.Code != http.StatusNotFound {
					t.Fatalf("%s %s id=%s = %d, want 404", method, suffix, id, rec.Code)
				}
			}
		}
	}

	// Empty pool renders as 422 and writes no version.
	empty := createRuntimeTestPool(t, f,
		`{"name":"Runtime Empty","expression":"proto:no-such-protocol","strategy":"select","minTrustClass":"T1","listenPort":18601}`)
	rec = f.do(t, http.MethodPost, "/api/v1/pools/"+empty.ID+"/runtime/apply", f.tenantID, "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty apply = %d: %s", rec.Code, rec.Body.String())
	}
	if code := apiErrorCode(t, rec.Body.Bytes()); code != "pool_empty" {
		t.Fatalf("empty apply code = %q", code)
	}
	versions, err := repo.ListConfigVersions(context.Background(), f.scope, store.RuntimeResourcePool, empty.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 0 {
		t.Fatalf("empty pool stored %d config versions", len(versions))
	}
}

func TestPoolRuntimeTenantIsolationIntegration(t *testing.T) {
	f := newPoolHTTPFixture(t)
	pool := createRuntimeTestPool(t, f,
		`{"name":"Runtime Isolated","expression":"proto:vless","strategy":"select","minTrustClass":"T1","listenPort":18610}`)

	otherTenant := uuid.NewString()
	otherScope := store.TenantScope{TenantID: otherTenant}
	tenants := store.NewTenantRepository(f.store)
	if err := tenants.EnsureDefault(context.Background(), store.Tenant{
		ID: otherTenant, Name: "Runtime Other", Slug: "runtime-other-" + otherTenant[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), otherScope) })

	base := "/api/v1/pools/" + pool.ID + "/runtime"
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, base},
		{http.MethodPost, base + "/apply"},
		{http.MethodPost, base + "/rollback"},
		{http.MethodPost, base + "/stop"},
	} {
		rec := f.do(t, tc.method, tc.path, otherTenant, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("cross-tenant %s %s = %d, want 404: %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// Nothing was created for the other tenant.
	repo := store.NewGatewayRepository(f.store)
	if _, err := repo.GetRuntimeBinding(context.Background(), otherScope, store.RuntimeResourcePool, pool.ID, store.DefaultRuntimeType); err == nil {
		t.Fatal("cross-tenant binding was created")
	}
	versions, err := repo.ListConfigVersions(context.Background(), otherScope, store.RuntimeResourcePool, pool.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 0 {
		t.Fatalf("other tenant saw %d versions", len(versions))
	}
}

func TestPoolRuntimeEventsEndpointIntegration(t *testing.T) {
	f := newPoolHTTPFixture(t)
	poolA := createRuntimeTestPool(t, f,
		`{"name":"Gateway Alpha","expression":"proto:vless","strategy":"url-test","minTrustClass":"T1","listenAddr":"127.0.0.1","listenPort":18620}`)
	poolB := createRuntimeTestPool(t, f,
		`{"name":"Gateway Beta","expression":"proto:vless","strategy":"select","minTrustClass":"T1","listenAddr":"127.0.0.1","listenPort":18621}`)

	baseA := "/api/v1/pools/" + poolA.ID + "/runtime"
	rec := f.do(t, http.MethodPost, baseA+"/apply", f.tenantID, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("apply v1 = %d: %s", rec.Code, rec.Body.String())
	}
	v1 := decodeRuntimeStatus(t, rec.Body.Bytes())
	repo := store.NewGatewayRepository(f.store)
	binding, err := repo.GetRuntimeBinding(context.Background(), f.scope, store.RuntimeResourcePool, poolA.ID, store.DefaultRuntimeType)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkRuntimeActive(context.Background(), binding.ID, "mihomo-alpha", v1.ConfigVersionID); err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodPost, baseA+"/apply", f.tenantID, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("apply v2 = %d: %s", rec.Code, rec.Body.String())
	}
	v2 := decodeRuntimeStatus(t, rec.Body.Bytes())
	if err := repo.MarkRuntimeActive(context.Background(), binding.ID, "mihomo-alpha", v2.ConfigVersionID); err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodPost, baseA+"/rollback", f.tenantID, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("rollback = %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodPost, baseA+"/stop", f.tenantID, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("stop = %d: %s", rec.Code, rec.Body.String())
	}

	rec = f.do(t, http.MethodPost, "/api/v1/pools/"+poolB.ID+"/runtime/apply", f.tenantID, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("apply poolB = %d: %s", rec.Code, rec.Body.String())
	}

	// Tenant-wide list includes events from both pools, ordered newest first.
	rec = f.do(t, http.MethodGet, "/api/v1/pools/runtime/events?limit=20", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list events = %d: %s", rec.Code, rec.Body.String())
	}
	var all struct {
		Events []runtimeEventResponse `json:"events"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &all); err != nil {
		t.Fatal(err)
	}
	if len(all.Events) != 7 {
		t.Fatalf("len(events) = %d, want 7: %s", len(all.Events), rec.Body.String())
	}
	if all.Events[0].PoolID != poolB.ID || all.Events[0].PoolName != "Gateway Beta" || all.Events[0].Action != "apply" {
		t.Fatalf("latest event = %+v", all.Events[0])
	}
	if all.Events[1].PoolID != poolA.ID || all.Events[1].PoolName != "Gateway Alpha" || all.Events[1].Action != "stop" || all.Events[1].Status != "pending" {
		t.Fatalf("second event = %+v", all.Events[1])
	}
	for _, forbidden := range []string{"mixed-port", "authentication:", "proxies:", "password"} {
		if strings.Contains(rec.Body.String(), forbidden) {
			t.Fatalf("events response leaked %q: %s", forbidden, rec.Body.String())
		}
	}

	// poolId query filter returns only that pool's events.
	rec = f.do(t, http.MethodGet, "/api/v1/pools/runtime/events?poolId="+poolA.ID, f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("filtered events = %d: %s", rec.Code, rec.Body.String())
	}
	var filtered struct {
		Events []runtimeEventResponse `json:"events"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &filtered); err != nil {
		t.Fatal(err)
	}
	if len(filtered.Events) != 6 {
		t.Fatalf("len(filtered) = %d, want 6", len(filtered.Events))
	}

	// Limit validation and invalid/cross-tenant poolId isolation.
	for _, bad := range []string{"limit=0", "limit=101", "limit=abc"} {
		rec = f.do(t, http.MethodGet, "/api/v1/pools/runtime/events?"+bad, f.tenantID, "")
		if rec.Code != http.StatusBadRequest || apiErrorCode(t, rec.Body.Bytes()) != "invalid_limit" {
			t.Fatalf("%s = %d: %s", bad, rec.Code, rec.Body.String())
		}
	}
	rec = f.do(t, http.MethodGet, "/api/v1/pools/runtime/events?poolId=not-a-uuid", f.tenantID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("bad poolId = %d, want 404: %s", rec.Code, rec.Body.String())
	}

	otherTenant := uuid.NewString()
	otherScope := store.TenantScope{TenantID: otherTenant}
	tenants := store.NewTenantRepository(f.store)
	if err := tenants.EnsureDefault(context.Background(), store.Tenant{
		ID: otherTenant, Name: "Events Other", Slug: "events-other-" + otherTenant[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), otherScope) })

	rec = f.do(t, http.MethodGet, "/api/v1/pools/runtime/events", otherTenant, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("other tenant list = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &all); err != nil {
		t.Fatal(err)
	}
	if len(all.Events) != 0 {
		t.Fatalf("other tenant saw %d events", len(all.Events))
	}
	rec = f.do(t, http.MethodGet, "/api/v1/pools/runtime/events?poolId="+poolA.ID, otherTenant, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant poolId = %d, want 404: %s", rec.Code, rec.Body.String())
	}
}

func apiErrorCode(t *testing.T, body []byte) string {
	t.Helper()
	var e struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &e); err != nil {
		t.Fatalf("decode api error: %v: %s", err, body)
	}
	return e.Code
}
