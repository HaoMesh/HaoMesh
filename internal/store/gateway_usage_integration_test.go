package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestGatewayUsageMigration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var table *string
	if err := s.pool.QueryRow(ctx, `SELECT to_regclass('gateway_usage_daily')::text`).Scan(&table); err != nil {
		t.Fatal(err)
	}
	if table == nil {
		t.Fatal("gateway_usage_daily table is missing; run migrations")
	}

	for _, column := range []string{"daily_quota_bytes", "rate_limit_bps"} {
		var present bool
		if err := s.pool.QueryRow(ctx,
			`SELECT EXISTS (
			   SELECT 1 FROM information_schema.columns
			   WHERE table_schema = 'public' AND table_name = 'pools' AND column_name = $1
			 )`, column).Scan(&present); err != nil {
			t.Fatal(err)
		}
		if !present {
			t.Fatalf("pools.%s is missing", column)
		}
		var defaultValue *string
		if err := s.pool.QueryRow(ctx,
			`SELECT column_default FROM information_schema.columns
			 WHERE table_schema = 'public' AND table_name = 'pools' AND column_name = $1`,
			column).Scan(&defaultValue); err != nil {
			t.Fatal(err)
		}
		if defaultValue == nil || *defaultValue != "0" {
			t.Fatalf("pools.%s default = %v, want 0", column, defaultValue)
		}
	}

	// One primary key, one foreign key and three non-negative checks.
	var pks, fks, checks int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FILTER (WHERE contype = 'p'),
		        count(*) FILTER (WHERE contype = 'f'),
		        count(*) FILTER (WHERE contype = 'c')
		 FROM pg_constraint WHERE conrelid = 'gateway_usage_daily'::regclass`).Scan(&pks, &fks, &checks); err != nil {
		t.Fatal(err)
	}
	if pks != 1 || fks != 1 || checks < 3 {
		t.Fatalf("gateway_usage_daily constraints: pk=%d fk=%d checks=%d, want 1/1/>=3", pks, fks, checks)
	}
}

func TestPoolLimitsIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Pool Limits")
	defer cleanup()
	repo := NewPoolRepository(s)

	limited, err := repo.Create(ctx, scope, CreatePoolInput{
		Name: "Limited", Expression: "proto:vless", Strategy: PoolStrategySelect,
		MinTrustClass: "T1", ListenPort: 18500, Enabled: true,
		DailyQuotaBytes: 1 << 30, RateLimitBPS: 1_000_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if limited.DailyQuotaBytes != 1<<30 || limited.RateLimitBPS != 1_000_000 {
		t.Fatalf("created limits = %+v", limited)
	}

	unlimited, err := repo.Create(ctx, scope, CreatePoolInput{
		Name: "Unlimited", Expression: "proto:vless", Strategy: PoolStrategySelect,
		MinTrustClass: "T1", ListenPort: 18501, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if unlimited.DailyQuotaBytes != 0 || unlimited.RateLimitBPS != 0 {
		t.Fatalf("default limits = %+v, want zero", unlimited)
	}

	got, err := repo.Get(ctx, scope, limited.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.DailyQuotaBytes != 1<<30 || got.RateLimitBPS != 1_000_000 {
		t.Fatalf("get limits = %+v", got)
	}
	list, err := repo.List(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]Pool{}
	for _, p := range list {
		seen[p.ID] = p
	}
	if seen[limited.ID].DailyQuotaBytes != 1<<30 || seen[unlimited.ID].DailyQuotaBytes != 0 {
		t.Fatalf("list limits = %+v", list)
	}

	// Limits are updatable in place and re-read through the same columns.
	if _, err := s.pool.Exec(ctx,
		`UPDATE pools SET daily_quota_bytes = $3, rate_limit_bps = $4
		 WHERE tenant_id = $1 AND id = $2`, scope.TenantID, limited.ID, int64(2048), int64(4096)); err != nil {
		t.Fatal(err)
	}
	got, err = repo.Get(ctx, scope, limited.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.DailyQuotaBytes != 2048 || got.RateLimitBPS != 4096 {
		t.Fatalf("updated limits = %+v", got)
	}

	for _, in := range []CreatePoolInput{
		{Name: "NegQuota", Expression: "proto:vless", Strategy: PoolStrategySelect, MinTrustClass: "T1", ListenPort: 18502, DailyQuotaBytes: -1},
		{Name: "BigQuota", Expression: "proto:vless", Strategy: PoolStrategySelect, MinTrustClass: "T1", ListenPort: 18503, DailyQuotaBytes: MaxPoolDailyQuotaBytes + 1},
		{Name: "NegRate", Expression: "proto:vless", Strategy: PoolStrategySelect, MinTrustClass: "T1", ListenPort: 18504, RateLimitBPS: -1},
		{Name: "BigRate", Expression: "proto:vless", Strategy: PoolStrategySelect, MinTrustClass: "T1", ListenPort: 18505, RateLimitBPS: MaxPoolRateLimitBPS + 1},
	} {
		if _, err := repo.Create(ctx, scope, in); err == nil {
			t.Fatalf("%s: invalid limits were accepted", in.Name)
		}
	}
}

func TestUsageRepositoryIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scopeA, cleanupA := newPoolTestTenant(t, s, "Usage A")
	defer cleanupA()
	scopeB, cleanupB := newPoolTestTenant(t, s, "Usage B")
	defer cleanupB()

	pools := NewPoolRepository(s)
	poolA, err := pools.Create(ctx, scopeA, CreatePoolInput{
		Name: "Usage Pool", Expression: "proto:vless", Strategy: PoolStrategySelect,
		MinTrustClass: "T1", ListenPort: 18510, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	usage := NewUsageRepository(s)

	if err := usage.AddUsage(ctx, scopeA, poolA.ID, "alice", 100, 200, 1); err != nil {
		t.Fatal(err)
	}
	if err := usage.AddUsage(ctx, scopeA, poolA.ID, "alice", 50, 50, 2); err != nil {
		t.Fatal(err)
	}
	if err := usage.AddUsage(ctx, scopeA, poolA.ID, "bob", 7, 0, 1); err != nil {
		t.Fatal(err)
	}

	rows, err := usage.GetUsageToday(ctx, scopeA, poolA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("usage rows = %d, want 2: %+v", len(rows), rows)
	}
	if rows[0].Username != "alice" || rows[0].UploadBytes != 150 || rows[0].DownloadBytes != 250 || rows[0].Connections != 3 {
		t.Fatalf("alice usage = %+v", rows[0])
	}
	if rows[0].TotalBytes() != 400 {
		t.Fatalf("alice total = %d, want 400", rows[0].TotalBytes())
	}
	today := time.Now().UTC().Format("2006-01-02")
	if rows[0].UsageDate.UTC().Format("2006-01-02") != today {
		t.Fatalf("usage date = %s, want %s", rows[0].UsageDate.UTC().Format("2006-01-02"), today)
	}
	if rows[1].Username != "bob" || rows[1].UploadBytes != 7 {
		t.Fatalf("bob usage = %+v", rows[1])
	}

	// Yesterday's row is not part of today's aggregate.
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO gateway_usage_daily
		 (tenant_id, pool_id, username, usage_date, upload_bytes, download_bytes, connections)
		 VALUES ($1, $2, 'alice', (now() AT TIME ZONE 'UTC')::date - 1, 999, 999, 9)`,
		scopeA.TenantID, poolA.ID); err != nil {
		t.Fatal(err)
	}
	rows, err = usage.GetUsageToday(ctx, scopeA, poolA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].UploadBytes != 150 || rows[0].Connections != 3 {
		t.Fatalf("today rows after yesterday insert = %+v", rows)
	}

	// Validation and tenant isolation.
	if err := usage.AddUsage(ctx, scopeA, poolA.ID, "alice", -1, 0, 0); err == nil {
		t.Fatal("negative upload delta was accepted")
	}
	if err := usage.AddUsage(ctx, scopeA, poolA.ID, "alice", 0, -1, 0); err == nil {
		t.Fatal("negative download delta was accepted")
	}
	if err := usage.AddUsage(ctx, scopeA, poolA.ID, "alice", 0, 0, -1); err == nil {
		t.Fatal("negative connections delta was accepted")
	}
	if err := usage.AddUsage(ctx, scopeA, poolA.ID, "   ", 1, 1, 1); err == nil {
		t.Fatal("empty username was accepted")
	}
	if err := usage.AddUsage(ctx, scopeA, poolA.ID, strings.Repeat("x", MaxGatewayUsageUsernameLen+1), 1, 1, 1); err == nil {
		t.Fatal("oversized username was accepted")
	}
	if err := usage.AddUsage(ctx, scopeA, "not-a-uuid", "alice", 1, 1, 1); err == nil {
		t.Fatal("invalid pool id was accepted")
	}
	if err := usage.AddUsage(ctx, scopeB, poolA.ID, "alice", 1, 1, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant add = %v, want ErrNotFound", err)
	}
	if err := usage.AddUsage(ctx, scopeA, uuid.NewString(), "alice", 1, 1, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown pool add = %v, want ErrNotFound", err)
	}
	if _, err := usage.GetUsageToday(ctx, scopeB, poolA.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant get = %v, want ErrNotFound", err)
	}
	if _, err := usage.GetUsageToday(ctx, scopeA, uuid.NewString()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown pool get = %v, want ErrNotFound", err)
	}
	if _, err := usage.GetUsageToday(ctx, scopeA, "not-a-uuid"); err == nil {
		t.Fatal("invalid pool id get was accepted")
	}

	// Deleting the pool cascades the ledger.
	if err := pools.Delete(ctx, scopeA, poolA.ID); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM gateway_usage_daily WHERE tenant_id = $1 AND pool_id = $2`,
		scopeA.TenantID, poolA.ID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("usage rows after pool delete = %d, want 0", remaining)
	}

	// Deleting a tenant cascades its pools and usage rows.
	otherPool, err := pools.Create(ctx, scopeB, CreatePoolInput{
		Name: "Tenant Cascade", Expression: "proto:vless", Strategy: PoolStrategySelect,
		MinTrustClass: "T1", ListenPort: 18511, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := usage.AddUsage(ctx, scopeB, otherPool.ID, "carol", 1, 2, 3); err != nil {
		t.Fatal(err)
	}
	if err := NewTenantRepository(s).Delete(ctx, scopeB); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM gateway_usage_daily WHERE tenant_id = $1`,
		scopeB.TenantID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("usage rows after tenant delete = %d, want 0", remaining)
	}
}

func TestMarkRuntimeQuotaExceededIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scope, cleanup := newPoolTestTenant(t, s, "Quota Runtime")
	defer cleanup()

	repo := NewGatewayRepository(s)
	resourceID := uuid.NewString()
	v1 := newGatewayTestVersion(t, repo, scope, RuntimeResourcePool, resourceID, ConfigEngineMihomo, "quota-sum-1")
	binding, err := repo.RequestRuntimeAction(ctx, scope, RuntimeResourcePool, resourceID, RuntimeActionApply, v1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkRuntimeQuotaExceeded(ctx, binding.ID, "daily quota exhausted for alice"); err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetRuntimeBinding(ctx, scope, RuntimeResourcePool, resourceID, DefaultRuntimeType)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != RuntimeStatusStopped {
		t.Fatalf("status = %s, want stopped", got.Status)
	}
	if got.LastError != "daily quota exhausted for alice" {
		t.Fatalf("last_error = %q", got.LastError)
	}
	if got.ConfigVersionID != v1.ID {
		t.Fatalf("config version = %q, want %q retained", got.ConfigVersionID, v1.ID)
	}

	// An empty reason gets a stable default so the operator sees why it stopped.
	if err := repo.MarkRuntimeQuotaExceeded(ctx, binding.ID, "   "); err != nil {
		t.Fatal(err)
	}
	got, err = repo.GetRuntimeBinding(ctx, scope, RuntimeResourcePool, resourceID, DefaultRuntimeType)
	if err != nil {
		t.Fatal(err)
	}
	if got.LastError != "daily quota exceeded" {
		t.Fatalf("default last_error = %q", got.LastError)
	}

	if err := repo.MarkRuntimeQuotaExceeded(ctx, uuid.NewString(), "quota"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown binding = %v, want ErrNotFound", err)
	}
	if err := repo.MarkRuntimeQuotaExceeded(ctx, "not-a-uuid", "quota"); err == nil {
		t.Fatal("invalid binding id was accepted")
	}
}
