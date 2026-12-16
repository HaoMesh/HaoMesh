package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestConnectionLogsMigration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var table *string
	if err := s.pool.QueryRow(ctx, `SELECT to_regclass('gateway_connection_logs')::text`).Scan(&table); err != nil {
		t.Fatal(err)
	}
	if table == nil {
		t.Fatal("gateway_connection_logs table is missing; run migrations")
	}

	var pkDef, fkDef string
	if err := s.pool.QueryRow(ctx,
		`SELECT pg_get_constraintdef(oid) FROM pg_constraint
		 WHERE conrelid = 'gateway_connection_logs'::regclass AND contype = 'p'`).Scan(&pkDef); err != nil {
		t.Fatal(err)
	}
	for _, column := range []string{"tenant_id", "pool_id", "connection_id"} {
		if !strings.Contains(pkDef, column) {
			t.Fatalf("primary key %q is missing %s", pkDef, column)
		}
	}
	if err := s.pool.QueryRow(ctx,
		`SELECT pg_get_constraintdef(oid) FROM pg_constraint
		 WHERE conrelid = 'gateway_connection_logs'::regclass AND contype = 'f'`).Scan(&fkDef); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fkDef, "pools(tenant_id, id)") || !strings.Contains(fkDef, "ON DELETE CASCADE") {
		t.Fatalf("foreign key = %q, want tenant-scoped cascade to pools", fkDef)
	}

	var checks int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_constraint
		 WHERE conrelid = 'gateway_connection_logs'::regclass AND contype = 'c'`).Scan(&checks); err != nil {
		t.Fatal(err)
	}
	if checks < 3 {
		t.Fatalf("check constraints = %d, want at least 3 (id, upload, download)", checks)
	}

	var indexDef string
	if err := s.pool.QueryRow(ctx,
		`SELECT indexdef FROM pg_indexes
		 WHERE schemaname = 'public' AND tablename = 'gateway_connection_logs'
		   AND indexname = 'gateway_connection_logs_pool_recent_idx'`).Scan(&indexDef); err != nil {
		t.Fatalf("recent index missing: %v", err)
	}
	if !strings.Contains(indexDef, "last_seen_at DESC") {
		t.Fatalf("recent index = %q, want last_seen_at DESC", indexDef)
	}

	// Database constraints guard direct writers too.
	scope, cleanup := newPoolTestTenant(t, s, "Conn Log Constraints")
	defer cleanup()
	p, err := NewPoolRepository(s).Create(ctx, scope, CreatePoolInput{
		Name: "Constraints", Expression: "proto:vless", Strategy: PoolStrategySelect,
		MinTrustClass: "T1", ListenPort: 18700, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO gateway_connection_logs (tenant_id, pool_id, connection_id, username)
		 VALUES ($1, $2, '   ', 'alice')`, scope.TenantID, p.ID); err == nil {
		t.Fatal("blank connection id was accepted by the database")
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO gateway_connection_logs (tenant_id, pool_id, connection_id, username, upload_bytes)
		 VALUES ($1, $2, 'negative', 'alice', -1)`, scope.TenantID, p.ID); err == nil {
		t.Fatal("negative upload_bytes was accepted by the database")
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO gateway_connection_logs (tenant_id, pool_id, connection_id, username)
		 VALUES ($1, $2, 'dup', 'alice')`, scope.TenantID, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO gateway_connection_logs (tenant_id, pool_id, connection_id, username)
		 VALUES ($1, $2, 'dup', 'bob')`, scope.TenantID, p.ID); err == nil {
		t.Fatal("duplicate (tenant,pool,connection_id) was accepted by the database")
	}
}

func TestConnectionLogRepositoryIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	scopeA, cleanupA := newPoolTestTenant(t, s, "Conn Log A")
	defer cleanupA()
	scopeB, cleanupB := newPoolTestTenant(t, s, "Conn Log B")
	defer cleanupB()

	pools := NewPoolRepository(s)
	poolA, err := pools.Create(ctx, scopeA, CreatePoolInput{
		Name: "Conn Pool A", Expression: "proto:vless", Strategy: PoolStrategySelect,
		MinTrustClass: "T1", ListenPort: 18710, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	poolB, err := pools.Create(ctx, scopeB, CreatePoolInput{
		Name: "Conn Pool B", Expression: "proto:vless", Strategy: PoolStrategySelect,
		MinTrustClass: "T1", ListenPort: 18711, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	repo := NewConnectionLogRepository(s)

	base := time.Now().UTC().Truncate(time.Millisecond)
	started := base.Add(-10 * time.Minute)

	if err := repo.Upsert(ctx, scopeA, poolA.ID, ConnectionLogInput{
		ConnectionID: "conn-1", Username: "alice", StartedAt: &started,
		UploadBytes: 100, DownloadBytes: 200, LastSeenAt: base,
	}); err != nil {
		t.Fatal(err)
	}
	logs, err := repo.ListRecent(ctx, scopeA, poolA.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 {
		t.Fatalf("logs after first upsert = %d, want 1", len(logs))
	}
	first := logs[0]
	if first.ConnectionID != "conn-1" || first.Username != "alice" {
		t.Fatalf("first log identity = %+v", first)
	}
	if first.StartedAt == nil || !first.StartedAt.Equal(started) {
		t.Fatalf("started_at = %v, want %v", first.StartedAt, started)
	}
	if !first.LastSeenAt.Equal(base) {
		t.Fatalf("last_seen_at = %v, want %v", first.LastSeenAt, base)
	}
	if first.EndedAt != nil {
		t.Fatalf("ended_at = %v, want nil", first.EndedAt)
	}
	if first.UploadBytes != 100 || first.DownloadBytes != 200 || first.TotalBytes() != 300 {
		t.Fatalf("first bytes = %+v", first)
	}

	// A later snapshot updates username and raises counters while preserving the
	// first known start time even though the caller omitted it.
	if err := repo.Upsert(ctx, scopeA, poolA.ID, ConnectionLogInput{
		ConnectionID: "conn-1", Username: "alice-2", StartedAt: nil,
		UploadBytes: 150, DownloadBytes: 250, LastSeenAt: base.Add(10 * time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	logs, err = repo.ListRecent(ctx, scopeA, poolA.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 {
		t.Fatalf("upsert created a second row: %+v", logs)
	}
	if logs[0].Username != "alice-2" || logs[0].UploadBytes != 150 || logs[0].DownloadBytes != 250 {
		t.Fatalf("updated log = %+v", logs[0])
	}
	if logs[0].StartedAt == nil || !logs[0].StartedAt.Equal(started) {
		t.Fatalf("started_at not coalesced: %v, want %v", logs[0].StartedAt, started)
	}
	if !logs[0].LastSeenAt.Equal(base.Add(10 * time.Second)) {
		t.Fatalf("last_seen_at = %v, want %v", logs[0].LastSeenAt, base.Add(10*time.Second))
	}

	// A stale snapshot never lowers bytes or last_seen_at.
	if err := repo.Upsert(ctx, scopeA, poolA.ID, ConnectionLogInput{
		ConnectionID: "conn-1", Username: "alice-stale",
		UploadBytes: 10, DownloadBytes: 10, LastSeenAt: base.Add(-time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	logs, err = repo.ListRecent(ctx, scopeA, poolA.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if logs[0].UploadBytes != 150 || logs[0].DownloadBytes != 250 {
		t.Fatalf("bytes decreased on stale upsert: %+v", logs[0])
	}
	if !logs[0].LastSeenAt.Equal(base.Add(10 * time.Second)) {
		t.Fatalf("last_seen_at regressed: %v", logs[0].LastSeenAt)
	}

	// Close records ended_at and final counters.
	ended := base.Add(20 * time.Second)
	if err := repo.Close(ctx, scopeA, poolA.ID, "conn-1", 200, 300, ended); err != nil {
		t.Fatal(err)
	}
	logs, err = repo.ListRecent(ctx, scopeA, poolA.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if logs[0].EndedAt == nil || !logs[0].EndedAt.Equal(ended) {
		t.Fatalf("ended_at = %v, want %v", logs[0].EndedAt, ended)
	}
	if logs[0].UploadBytes != 200 || logs[0].DownloadBytes != 300 {
		t.Fatalf("close bytes = %+v", logs[0])
	}

	// A lower close report cannot reduce counters.
	if err := repo.Close(ctx, scopeA, poolA.ID, "conn-1", 1, 1, ended.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	logs, err = repo.ListRecent(ctx, scopeA, poolA.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if logs[0].UploadBytes != 200 || logs[0].DownloadBytes != 300 {
		t.Fatalf("close decreased bytes: %+v", logs[0])
	}

	// A later snapshot reopens the connection.
	if err := repo.Upsert(ctx, scopeA, poolA.ID, ConnectionLogInput{
		ConnectionID: "conn-1", Username: "alice-2",
		UploadBytes: 250, DownloadBytes: 350, LastSeenAt: base.Add(30 * time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	logs, err = repo.ListRecent(ctx, scopeA, poolA.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if logs[0].EndedAt != nil {
		t.Fatalf("reopened log ended_at = %v, want nil", logs[0].EndedAt)
	}
	if logs[0].UploadBytes != 250 || logs[0].DownloadBytes != 350 {
		t.Fatalf("reopened bytes = %+v", logs[0])
	}

	// A fresh connection with no start time keeps started_at NULL.
	if err := repo.Upsert(ctx, scopeA, poolA.ID, ConnectionLogInput{
		ConnectionID: "conn-2", Username: "bob",
		UploadBytes: 0, DownloadBytes: 0, LastSeenAt: base.Add(5 * time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Upsert(ctx, scopeA, poolA.ID, ConnectionLogInput{
		ConnectionID: "conn-3", Username: "carol", StartedAt: &started,
		UploadBytes: 1, DownloadBytes: 2, LastSeenAt: base.Add(40 * time.Second),
	}); err != nil {
		t.Fatal(err)
	}

	logs, err = repo.ListRecent(ctx, scopeA, poolA.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 3 {
		t.Fatalf("logs = %d, want 3: %+v", len(logs), logs)
	}
	if logs[0].ConnectionID != "conn-3" || logs[1].ConnectionID != "conn-1" || logs[2].ConnectionID != "conn-2" {
		t.Fatalf("order = %s,%s,%s, want conn-3,conn-1,conn-2",
			logs[0].ConnectionID, logs[1].ConnectionID, logs[2].ConnectionID)
	}
	if logs[2].StartedAt != nil {
		t.Fatalf("conn-2 started_at = %v, want nil", logs[2].StartedAt)
	}

	limited, err := repo.ListRecent(ctx, scopeA, poolA.ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(limited) != 2 || limited[0].ConnectionID != "conn-3" || limited[1].ConnectionID != "conn-1" {
		t.Fatalf("limited logs = %+v", limited)
	}

	// A pool without traffic returns an empty slice rather than ErrNotFound.
	empty, err := repo.ListRecent(ctx, scopeB, poolB.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty pool logs = %+v, want empty slice", empty)
	}

	// Validation.
	badInputs := []struct {
		name string
		pool string
		in   ConnectionLogInput
	}{
		{"empty id", poolA.ID, ConnectionLogInput{ConnectionID: "  ", Username: "alice", LastSeenAt: base}},
		{"oversized id", poolA.ID, ConnectionLogInput{ConnectionID: strings.Repeat("x", MaxConnectionLogIDLen+1), Username: "alice", LastSeenAt: base}},
		{"control id", poolA.ID, ConnectionLogInput{ConnectionID: "conn\x00x", Username: "alice", LastSeenAt: base}},
		{"empty username", poolA.ID, ConnectionLogInput{ConnectionID: "conn-4", Username: " ", LastSeenAt: base}},
		{"oversized username", poolA.ID, ConnectionLogInput{ConnectionID: "conn-4", Username: strings.Repeat("u", MaxGatewayUsageUsernameLen+1), LastSeenAt: base}},
		{"negative upload", poolA.ID, ConnectionLogInput{ConnectionID: "conn-4", Username: "alice", UploadBytes: -1, LastSeenAt: base}},
		{"negative download", poolA.ID, ConnectionLogInput{ConnectionID: "conn-4", Username: "alice", DownloadBytes: -1, LastSeenAt: base}},
		{"invalid pool id", "not-a-uuid", ConnectionLogInput{ConnectionID: "conn-4", Username: "alice", LastSeenAt: base}},
	}
	for _, tc := range badInputs {
		if err := repo.Upsert(ctx, scopeA, tc.pool, tc.in); err == nil {
			t.Fatalf("%s: invalid input was accepted", tc.name)
		}
	}
	if err := repo.Upsert(ctx, scopeB, poolA.ID, ConnectionLogInput{
		ConnectionID: "conn-x", Username: "alice", LastSeenAt: base,
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant upsert = %v, want ErrNotFound", err)
	}
	if err := repo.Upsert(ctx, scopeA, uuid.NewString(), ConnectionLogInput{
		ConnectionID: "conn-x", Username: "alice", LastSeenAt: base,
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown pool upsert = %v, want ErrNotFound", err)
	}
	if _, err := repo.ListRecent(ctx, scopeB, poolA.ID, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant list = %v, want ErrNotFound", err)
	}
	if _, err := repo.ListRecent(ctx, scopeA, uuid.NewString(), 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown pool list = %v, want ErrNotFound", err)
	}
	if _, err := repo.ListRecent(ctx, scopeA, "not-a-uuid", 0); err == nil {
		t.Fatal("invalid pool id list was accepted")
	}
	for _, limit := range []int{-1, MaxConnectionLogLimit + 1} {
		if _, err := repo.ListRecent(ctx, scopeA, poolA.ID, limit); err == nil {
			t.Fatalf("limit %d was accepted", limit)
		}
	}
	if err := repo.Close(ctx, scopeA, poolA.ID, "missing", 1, 1, ended); !errors.Is(err, ErrNotFound) {
		t.Fatalf("close missing = %v, want ErrNotFound", err)
	}
	if err := repo.Close(ctx, scopeA, poolA.ID, " ", 1, 1, ended); err == nil {
		t.Fatal("close with blank id was accepted")
	}
	if err := repo.Close(ctx, scopeA, poolA.ID, "conn-1", -1, 1, ended); err == nil {
		t.Fatal("close with negative bytes was accepted")
	}

	// Deleting a pool cascades its connection logs.
	if err := pools.Delete(ctx, scopeA, poolA.ID); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM gateway_connection_logs WHERE tenant_id = $1 AND pool_id = $2`,
		scopeA.TenantID, poolA.ID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("logs after pool delete = %d, want 0", remaining)
	}

	// Deleting a tenant cascades its pools and logs.
	if err := repo.Upsert(ctx, scopeB, poolB.ID, ConnectionLogInput{
		ConnectionID: "tenant-cascade", Username: "carol", LastSeenAt: base,
	}); err != nil {
		t.Fatal(err)
	}
	if err := NewTenantRepository(s).Delete(ctx, scopeB); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM gateway_connection_logs WHERE tenant_id = $1`,
		scopeB.TenantID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("logs after tenant delete = %d, want 0", remaining)
	}
}
