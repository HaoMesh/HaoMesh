package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadRequiresDatabaseURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("TENANT_IDENTITY_KEY", "test-key")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for missing DATABASE_URL")
	}
}

func TestLoadProductionKeyGuard(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("TENANT_IDENTITY_KEY", "dev-only-change-me")
	t.Setenv("NODE_SECRET_KEY", "node-secret")
	if _, err := Load(); err == nil {
		t.Fatal("expected production key guard")
	}
}

func TestLoadProductionGuards(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("TENANT_IDENTITY_KEY", "real-identity-key")
	t.Setenv("NODE_SECRET_KEY", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected NODE_SECRET_KEY guard")
	}
	t.Setenv("NODE_SECRET_KEY", "node-secret")
	t.Setenv("PROBE_ALLOW_PRIVATE", "true")
	if _, err := Load(); err == nil {
		t.Fatal("expected PROBE_ALLOW_PRIVATE guard")
	}
}

func TestLoadSessionTTL(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("TENANT_IDENTITY_KEY", "test-key")
	t.Setenv("AUTH_SESSION_TTL_HOURS", "24")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.AuthSessionTTL != 24*time.Hour {
		t.Fatalf("AuthSessionTTL = %v, want 24h", cfg.AuthSessionTTL)
	}
	t.Setenv("AUTH_SESSION_TTL_HOURS", "0")
	if _, err := Load(); err == nil {
		t.Fatal("expected non-positive AUTH_SESSION_TTL_HOURS guard")
	}
}

func TestLoadTagRuleApplyInterval(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("TENANT_IDENTITY_KEY", "test-key")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.TagRuleApplyInterval != 5*time.Minute {
		t.Fatalf("default TagRuleApplyInterval = %v, want 5m", cfg.TagRuleApplyInterval)
	}

	t.Setenv("TAG_RULE_APPLY_INTERVAL_SEC", "0")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("load with 0: %v", err)
	}
	if cfg.TagRuleApplyInterval != 0 {
		t.Fatalf("TagRuleApplyInterval = %v, want 0 (disabled)", cfg.TagRuleApplyInterval)
	}

	t.Setenv("TAG_RULE_APPLY_INTERVAL_SEC", "-5")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("load with negative: %v", err)
	}
	if cfg.TagRuleApplyInterval != 5*time.Minute {
		t.Fatalf("negative interval fallback = %v, want 5m", cfg.TagRuleApplyInterval)
	}
}

func TestLoadDefaults(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("TENANT_IDENTITY_KEY", "test-key")
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("DEFAULT_TENANT_SLUG", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Fatalf("HTTPAddr = %q", cfg.HTTPAddr)
	}
	if cfg.DefaultTenantSlug != "default" {
		t.Fatalf("DefaultTenantSlug = %q", cfg.DefaultTenantSlug)
	}
}

func TestLoadProbeDefaults(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("TENANT_IDENTITY_KEY", "test-key")
	for _, key := range []string{"PROBE_ENABLED", "PROBE_BATCH_SIZE", "PROBE_CONCURRENCY", "PROBE_TIMEOUT_SEC", "PROBE_LEASE_SEC", "PROBE_REFILL_INTERVAL_SEC", "PROBE_L1_ENABLED", "PROBE_MIHOMO_BIN", "PROBE_TEST_URL", "PROBE_ALLOW_PRIVATE", "PROBE_GLOBAL_BUDGET_BYTES", "PROBE_L1_ESTIMATED_BYTES", "PROBE_L2_ESTIMATED_BYTES", "PROBE_SOURCE_CONCURRENCY", "PROBE_L2_ENABLED", "PROBE_L3_ENABLED", "PROBE_EXIT_URL", "PROBE_SPEED_URL", "PROBE_SPEED_BYTES", "PROBE_MAX_SPEED_BYTES", "PROBE_L2_TIMEOUT_SEC", "PROBE_L3_TIMEOUT_SEC", "PROBE_SANDBOX_URL", "PROBE_SANDBOX_TOKEN", "PROBE_SANDBOX_TIMEOUT_SEC"} {
		t.Setenv(key, "")
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ProbeEnabled || cfg.ProbeBatchSize != 50 || cfg.ProbeConcurrency != 16 {
		t.Fatalf("probe defaults = enabled:%t batch:%d concurrency:%d", cfg.ProbeEnabled, cfg.ProbeBatchSize, cfg.ProbeConcurrency)
	}
	if cfg.ProbeTimeout != 8*time.Second || cfg.ProbeLease != 120*time.Second || cfg.ProbeRefill != 30*time.Second {
		t.Fatalf("probe durations = timeout:%s lease:%s refill:%s", cfg.ProbeTimeout, cfg.ProbeLease, cfg.ProbeRefill)
	}
	if cfg.ProbeL1Enabled || cfg.ProbeMihomoBin != "embedded" || cfg.ProbeTestURL == "" {
		t.Fatalf("probe L1 defaults = enabled:%t bin:%q url:%q", cfg.ProbeL1Enabled, cfg.ProbeMihomoBin, cfg.ProbeTestURL)
	}
	if cfg.ProbeAllowPrivate {
		t.Fatal("PROBE_ALLOW_PRIVATE must default to false")
	}
	if cfg.ProbeGlobalBudgetBytes != 0 || cfg.ProbeL1EstimatedBytes != 2048 || cfg.ProbeL2EstimatedBytes != 4096 || cfg.ProbeSourceConcurrency != 2 {
		t.Fatalf("probe budget defaults = global:%d l1:%d l2:%d source-concurrency:%d", cfg.ProbeGlobalBudgetBytes, cfg.ProbeL1EstimatedBytes, cfg.ProbeL2EstimatedBytes, cfg.ProbeSourceConcurrency)
	}
	if cfg.ProbeL2Enabled || cfg.ProbeL3Enabled || cfg.ProbeExitURL == "" || cfg.ProbeSpeedURL == "" {
		t.Fatalf("probe L2/L3 defaults = l2:%t l3:%t exit:%q speed:%q", cfg.ProbeL2Enabled, cfg.ProbeL3Enabled, cfg.ProbeExitURL, cfg.ProbeSpeedURL)
	}
	if cfg.ProbeSandboxURL != "" || cfg.ProbeSandboxToken != "" || cfg.ProbeSandboxTimeout != 30*time.Second {
		t.Fatalf("probe sandbox defaults = url:%q token-set:%t timeout:%s", cfg.ProbeSandboxURL, cfg.ProbeSandboxToken != "", cfg.ProbeSandboxTimeout)
	}
}

func TestLoadWebhookDefaults(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("TENANT_IDENTITY_KEY", "test-key")
	for _, key := range []string{"WEBHOOK_URL", "WEBHOOK_SECRET", "WEBHOOK_TIMEOUT_SEC", "WEBHOOK_EVENTS"} {
		t.Setenv(key, "")
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.WebhookURLs) != 0 || cfg.WebhookSecret != "" || cfg.WebhookTimeout != 5*time.Second {
		t.Fatalf("webhook defaults = urls:%v secret-set:%t timeout:%s", cfg.WebhookURLs, cfg.WebhookSecret != "", cfg.WebhookTimeout)
	}
	if len(cfg.WebhookEvents) != 1 || cfg.WebhookEvents[0] != "*" {
		t.Fatalf("webhook events = %v", cfg.WebhookEvents)
	}
}

func TestLoadWebhookParsing(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("TENANT_IDENTITY_KEY", "test-key")
	t.Setenv("WEBHOOK_URL", "https://a.example/hook, https://b.example/hook ")
	t.Setenv("WEBHOOK_SECRET", "sig-key")
	t.Setenv("WEBHOOK_TIMEOUT_SEC", "3")
	t.Setenv("WEBHOOK_EVENTS", "gateway.error,gateway.active")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.WebhookURLs) != 2 || cfg.WebhookURLs[0] != "https://a.example/hook" || cfg.WebhookURLs[1] != "https://b.example/hook" {
		t.Fatalf("webhook urls = %v", cfg.WebhookURLs)
	}
	if cfg.WebhookSecret != "sig-key" || cfg.WebhookTimeout != 3*time.Second {
		t.Fatalf("webhook secret/timeout = %q/%s", cfg.WebhookSecret, cfg.WebhookTimeout)
	}
	if len(cfg.WebhookEvents) != 2 || cfg.WebhookEvents[0] != "gateway.error" || cfg.WebhookEvents[1] != "gateway.active" {
		t.Fatalf("webhook events = %v", cfg.WebhookEvents)
	}
}

func TestLoadFileDoesNotOverrideEnvironment(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("DATABASE_URL=from-file\nTENANT_IDENTITY_KEY=file-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_URL", "from-env")
	// LoadFile checks os.Getenv, so an empty value counts as unset.
	t.Setenv("TENANT_IDENTITY_KEY", "")
	if err := LoadFile(path); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("DATABASE_URL"); got != "from-env" {
		t.Fatalf("DATABASE_URL = %q, want from-env", got)
	}
	if got := os.Getenv("TENANT_IDENTITY_KEY"); got != "file-key" {
		t.Fatalf("TENANT_IDENTITY_KEY = %q, want file-key", got)
	}
}

func TestLoadSourceSchedulerDefaults(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("TENANT_IDENTITY_KEY", "test-key")
	t.Setenv("SOURCE_REFILL_INTERVAL_SEC", "")
	t.Setenv("SOURCE_SCHEDULER_BATCH", "")
	t.Setenv("SOURCE_SCHEDULER_CONCURRENCY", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SourceRefillInterval != time.Minute || cfg.SourceSchedulerBatch != 50 || cfg.SourceSchedulerConcurrency != 4 {
		t.Fatalf("scheduler defaults = %v/%d/%d", cfg.SourceRefillInterval, cfg.SourceSchedulerBatch, cfg.SourceSchedulerConcurrency)
	}
}
