package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"nodehub/internal/store"
)

func TestPoolConnectionsEndpointIntegration(t *testing.T) {
	f := newPoolHTTPFixture(t)

	rec := f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
		`{"name":"Observed","expression":"proto:vless","strategy":"select","minTrustClass":"T1","listenPort":18620}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create pool = %d: %s", rec.Code, rec.Body.String())
	}
	var created poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	repo := store.NewConnectionLogRepository(f.store)
	base := time.Now().UTC().Truncate(time.Millisecond)
	started := base.Add(-time.Minute)
	if err := repo.Upsert(context.Background(), f.scope, created.ID, store.ConnectionLogInput{
		ConnectionID: "conn-a", Username: "alice", StartedAt: &started,
		UploadBytes: 10, DownloadBytes: 20, LastSeenAt: base,
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Upsert(context.Background(), f.scope, created.ID, store.ConnectionLogInput{
		ConnectionID: "conn-b", Username: "bob",
		UploadBytes: 30, DownloadBytes: 40, LastSeenAt: base.Add(time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(context.Background(), f.scope, created.ID, "conn-b", 50, 60, base.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}

	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+created.ID+"/connections", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list connections = %d: %s", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("connections Cache-Control = %q", cc)
	}
	var listed poolConnectionsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Connections) != 2 {
		t.Fatalf("connections = %+v, want 2", listed.Connections)
	}
	closed, active := listed.Connections[0], listed.Connections[1]
	if closed.ConnectionID != "conn-b" || closed.Username != "bob" {
		t.Fatalf("newest connection = %+v", closed)
	}
	if closed.Active || closed.EndedAt == nil {
		t.Fatalf("closed connection active/endedAt = %+v", closed)
	}
	if closed.UploadBytes != 50 || closed.DownloadBytes != 60 || closed.TotalBytes != 110 {
		t.Fatalf("closed bytes = %+v", closed)
	}
	if active.ConnectionID != "conn-a" || !active.Active || active.EndedAt != nil {
		t.Fatalf("active connection = %+v", active)
	}
	if active.StartedAt == nil {
		t.Fatalf("active connection startedAt missing: %+v", active)
	}
	if active.UploadBytes != 10 || active.DownloadBytes != 20 || active.TotalBytes != 30 {
		t.Fatalf("active bytes = %+v", active)
	}
	if active.LastSeenAt != base.Format(time.RFC3339) {
		t.Fatalf("active lastSeenAt = %q, want %q", active.LastSeenAt, base.Format(time.RFC3339))
	}

	// limit bounds the result and keeps newest-first ordering.
	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+created.ID+"/connections?limit=1", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("limit=1 = %d: %s", rec.Code, rec.Body.String())
	}
	var limited poolConnectionsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &limited); err != nil {
		t.Fatal(err)
	}
	if len(limited.Connections) != 1 || limited.Connections[0].ConnectionID != "conn-b" {
		t.Fatalf("limit=1 connections = %+v", limited.Connections)
	}

	// A pool with no observed traffic returns an empty array, not null.
	rec = f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
		`{"name":"Quiet","strategy":"select","minTrustClass":"T1","listenPort":18621}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create quiet pool = %d: %s", rec.Code, rec.Body.String())
	}
	var quiet poolResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &quiet); err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+quiet.ID+"/connections", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("empty connections = %d: %s", rec.Code, rec.Body.String())
	}
	var empty struct {
		Connections []json.RawMessage `json:"connections"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &empty); err != nil {
		t.Fatal(err)
	}
	if empty.Connections == nil || len(empty.Connections) != 0 {
		t.Fatalf("empty connections = %+v, want []", empty.Connections)
	}

	// limit is 1..500.
	for _, limit := range []string{"0", "501", "-1", "abc"} {
		rec = f.do(t, http.MethodGet,
			"/api/v1/pools/"+created.ID+"/connections?limit="+limit, f.tenantID, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("limit=%s = %d, want 400: %s", limit, rec.Code, rec.Body.String())
		}
	}

	// Invalid, unknown and cross-tenant ids are opaque 404s.
	rec = f.do(t, http.MethodGet, "/api/v1/pools/not-a-uuid/connections", f.tenantID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("invalid id = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+uuid.NewString()+"/connections", f.tenantID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown pool = %d, want 404: %s", rec.Code, rec.Body.String())
	}

	otherTenant := uuid.NewString()
	tenants := store.NewTenantRepository(f.store)
	if err := tenants.EnsureDefault(context.Background(), store.Tenant{
		ID: otherTenant, Name: "Conn Other", Slug: "conn-other-" + otherTenant[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = tenants.Delete(context.Background(), store.TenantScope{TenantID: otherTenant})
	})
	rec = f.do(t, http.MethodGet, "/api/v1/pools/"+created.ID+"/connections", otherTenant, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant connections = %d, want 404: %s", rec.Code, rec.Body.String())
	}
}
