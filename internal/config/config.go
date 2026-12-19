package config

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the complete runtime configuration for the control plane.
type Config struct {
	AppEnv                     string
	HTTPAddr                   string
	LogLevel                   string
	AuthSessionTTL             time.Duration
	DatabaseURL                string
	TenantIdentityKey          string
	NodeSecretKey              string
	DefaultTenantID            string
	DefaultTenantName          string
	DefaultTenantSlug          string
	ProbeEnabled               bool
	ProbeBatchSize             int
	ProbeConcurrency           int
	ProbeTimeout               time.Duration
	ProbeLease                 time.Duration
	ProbeRefill                time.Duration
	ProbeL1Enabled             bool
	ProbeMihomoBin             string
	ProbeTestURL               string
	ProbeAllowPrivate          bool
	ProbeGlobalBudgetBytes     int64
	ProbeL1EstimatedBytes      int64
	ProbeL2EstimatedBytes      int64
	ProbeSourceConcurrency     int
	ProbeL2Enabled             bool
	ProbeL3Enabled             bool
	ProbeExitURL               string
	ProbeSpeedURL              string
	ProbeSpeedBytes            int64
	ProbeMaxSpeedBytes         int64
	ProbeL2Timeout             time.Duration
	ProbeL3Timeout             time.Duration
	ProbeSandboxURL            string
	ProbeSandboxToken          string
	ProbeSandboxTimeout        time.Duration
	GatewayMihomoBin           string
	GatewayWorkDir             string
	GatewayGeodataDir          string
	GatewayPollInterval        time.Duration
	GatewayStartupTimeout      time.Duration
	GatewayStopGrace           time.Duration
	GatewayChainProbeURL       string
	GatewayChainProbeInterval  time.Duration
	SourceRefillInterval       time.Duration
	SourceSchedulerBatch       int
	SourceSchedulerConcurrency int
	DetectionPollInterval      time.Duration
	TagRuleApplyInterval       time.Duration
	InspectionTargetConfig     string
	InspectionAIProviderConfig string
	InspectionConcurrency      int
	InspectionTimeout          time.Duration
	InspectionStale            time.Duration
	InspectionExecTimeout      time.Duration
	DataRetentionDays          int
	SnapshotRetentionDays      int
	ProbePartitionMonthsAhead  int
	MaintenanceInterval        time.Duration
	WebhookURLs                []string
	WebhookSecret              string
	WebhookTimeout             time.Duration
	WebhookEvents              []string
	TelegramBotToken           string
	TelegramChatID             string
	TelegramAPIBase            string
	SMTPHost                   string
	SMTPPort                   int
	SMTPUsername               string
	SMTPPassword               string
	SMTPFrom                   string
	SMTPTLSMode                string
	SMTPInsecureSkipVerify     bool
	SMTPTimeout                time.Duration
	WebDir                     string
	GatewayEnabled             bool
}

// Load reads .env (without overriding real environment variables) and then
// validates the required settings.
func Load() (Config, error) {
	if err := LoadFile(".env"); err != nil && !os.IsNotExist(err) {
		return Config{}, fmt.Errorf("load .env: %w", err)
	}
	cfg := Config{
		AppEnv:                     getenv("APP_ENV", "development"),
		HTTPAddr:                   getenv("HTTP_ADDR", ":8080"),
		LogLevel:                   getenv("LOG_LEVEL", "info"),
		AuthSessionTTL:             time.Duration(getenvInt("AUTH_SESSION_TTL_HOURS", 168)) * time.Hour,
		DatabaseURL:                os.Getenv("DATABASE_URL"),
		TenantIdentityKey:          os.Getenv("TENANT_IDENTITY_KEY"),
		NodeSecretKey:              getenv("NODE_SECRET_KEY", ""),
		DefaultTenantID:            getenv("DEFAULT_TENANT_ID", "00000000-0000-0000-0000-000000000001"),
		DefaultTenantName:          getenv("DEFAULT_TENANT_NAME", "Default"),
		DefaultTenantSlug:          getenv("DEFAULT_TENANT_SLUG", "default"),
		ProbeEnabled:               getenvBool("PROBE_ENABLED", false),
		ProbeBatchSize:             getenvInt("PROBE_BATCH_SIZE", 50),
		ProbeConcurrency:           getenvInt("PROBE_CONCURRENCY", 16),
		ProbeTimeout:               time.Duration(getenvInt("PROBE_TIMEOUT_SEC", 8)) * time.Second,
		ProbeLease:                 time.Duration(getenvInt("PROBE_LEASE_SEC", 120)) * time.Second,
		ProbeRefill:                time.Duration(getenvInt("PROBE_REFILL_INTERVAL_SEC", 30)) * time.Second,
		ProbeL1Enabled:             getenvBool("PROBE_L1_ENABLED", false),
		ProbeMihomoBin:             getenv("PROBE_MIHOMO_BIN", "embedded"),
		ProbeTestURL:               getenv("PROBE_TEST_URL", "https://www.gstatic.com/generate_204"),
		ProbeAllowPrivate:          getenvBool("PROBE_ALLOW_PRIVATE", false),
		ProbeGlobalBudgetBytes:     getenvInt64("PROBE_GLOBAL_BUDGET_BYTES", 0),
		ProbeL1EstimatedBytes:      getenvInt64("PROBE_L1_ESTIMATED_BYTES", 2048),
		ProbeL2EstimatedBytes:      getenvInt64("PROBE_L2_ESTIMATED_BYTES", 4096),
		ProbeSourceConcurrency:     getenvInt("PROBE_SOURCE_CONCURRENCY", 2),
		ProbeL2Enabled:             getenvBool("PROBE_L2_ENABLED", false),
		ProbeL3Enabled:             getenvBool("PROBE_L3_ENABLED", false),
		ProbeExitURL:               getenv("PROBE_EXIT_URL", "https://ipinfo.io/json"),
		ProbeSpeedURL:              getenv("PROBE_SPEED_URL", "https://speed.cloudflare.com/__down?bytes=1000000"),
		ProbeSpeedBytes:            getenvInt64("PROBE_SPEED_BYTES", 1000000),
		ProbeMaxSpeedBytes:         getenvInt64("PROBE_MAX_SPEED_BYTES", 5*1024*1024),
		ProbeL2Timeout:             time.Duration(getenvInt("PROBE_L2_TIMEOUT_SEC", 10)) * time.Second,
		ProbeL3Timeout:             time.Duration(getenvInt("PROBE_L3_TIMEOUT_SEC", 20)) * time.Second,
		ProbeSandboxURL:            getenv("PROBE_SANDBOX_URL", ""),
		ProbeSandboxToken:          getenv("PROBE_SANDBOX_TOKEN", ""),
		ProbeSandboxTimeout:        time.Duration(getenvInt("PROBE_SANDBOX_TIMEOUT_SEC", 30)) * time.Second,
		GatewayMihomoBin:           getenv("GATEWAY_MIHOMO_BIN", "embedded"),
		GatewayWorkDir:             getenv("GATEWAY_WORK_DIR", "./data/gateway"),
		GatewayGeodataDir:          getenv("GATEWAY_GEODATA_DIR", ""),
		GatewayPollInterval:        time.Duration(getenvInt("GATEWAY_POLL_INTERVAL_SEC", 2)) * time.Second,
		GatewayStartupTimeout:      time.Duration(getenvInt("GATEWAY_STARTUP_TIMEOUT_SEC", 20)) * time.Second,
		GatewayStopGrace:           time.Duration(getenvInt("GATEWAY_STOP_GRACE_SEC", 8)) * time.Second,
		GatewayChainProbeURL:       getenv("GATEWAY_CHAIN_PROBE_URL", "https://www.gstatic.com/generate_204"),
		GatewayChainProbeInterval:  time.Duration(getenvInt("GATEWAY_CHAIN_PROBE_INTERVAL_SEC", 2)) * time.Second,
		SourceRefillInterval:       time.Duration(getenvInt("SOURCE_REFILL_INTERVAL_SEC", 60)) * time.Second,
		SourceSchedulerBatch:       getenvInt("SOURCE_SCHEDULER_BATCH", 50),
		SourceSchedulerConcurrency: getenvInt("SOURCE_SCHEDULER_CONCURRENCY", 4),
		DetectionPollInterval:      time.Duration(getenvInt("DETECTION_POLL_INTERVAL_SEC", 30)) * time.Second,
		TagRuleApplyInterval:       time.Duration(getenvInt("TAG_RULE_APPLY_INTERVAL_SEC", 300)) * time.Second,
		InspectionTargetConfig:     getenv("INSPECTION_TARGETS_JSON", ""),
		InspectionAIProviderConfig: getenv("INSPECTION_AI_PROVIDERS_JSON", ""),
		InspectionConcurrency:      getenvInt("INSPECTION_CONCURRENCY", 32),
		InspectionTimeout:          time.Duration(getenvInt("INSPECTION_TIMEOUT_SEC", 10)) * time.Second,
		InspectionStale:            time.Duration(getenvInt("INSPECTION_STALE_SEC", 900)) * time.Second,
		InspectionExecTimeout:      time.Duration(getenvInt("INSPECTION_EXEC_TIMEOUT_SEC", 600)) * time.Second,
		DataRetentionDays:          getenvInt("DATA_RETENTION_DAYS", 30),
		SnapshotRetentionDays:      getenvInt("SNAPSHOT_RETENTION_DAYS", 7),
		ProbePartitionMonthsAhead:  getenvInt("PROBE_PARTITION_MONTHS_AHEAD", 3),
		MaintenanceInterval:        time.Duration(getenvInt("MAINTENANCE_INTERVAL_SEC", 3600)) * time.Second,
		WebhookURLs:                splitList(os.Getenv("WEBHOOK_URL")),
		WebhookSecret:              os.Getenv("WEBHOOK_SECRET"),
		WebhookTimeout:             time.Duration(getenvInt("WEBHOOK_TIMEOUT_SEC", 5)) * time.Second,
		WebhookEvents:              splitList(getenv("WEBHOOK_EVENTS", "*")),
		TelegramBotToken:           os.Getenv("TELEGRAM_BOT_TOKEN"),
		TelegramChatID:             os.Getenv("TELEGRAM_CHAT_ID"),
		TelegramAPIBase:            os.Getenv("TELEGRAM_API_BASE"),
		SMTPHost:                   os.Getenv("SMTP_HOST"),
		SMTPPort:                   getenvInt("SMTP_PORT", 587),
		SMTPUsername:               os.Getenv("SMTP_USERNAME"),
		SMTPPassword:               os.Getenv("SMTP_PASSWORD"),
		SMTPFrom:                   os.Getenv("SMTP_FROM"),
		SMTPTLSMode:                getenv("SMTP_TLS_MODE", "starttls"),
		SMTPInsecureSkipVerify:     getenvBool("SMTP_INSECURE_SKIP_VERIFY", false),
		SMTPTimeout:                time.Duration(getenvInt("SMTP_TIMEOUT_SEC", 10)) * time.Second,
		WebDir:                     getenv("WEB_DIR", ""),
		GatewayEnabled:             getenvBool("GATEWAY_ENABLED", false),
	}
	if cfg.ProbeBatchSize <= 0 {
		cfg.ProbeBatchSize = 50
	}
	if cfg.ProbeConcurrency <= 0 {
		cfg.ProbeConcurrency = 16
	}
	if cfg.ProbeTimeout <= 0 {
		cfg.ProbeTimeout = 8 * time.Second
	}
	if cfg.ProbeLease <= 0 {
		cfg.ProbeLease = 120 * time.Second
	}
	if cfg.ProbeRefill <= 0 {
		cfg.ProbeRefill = 30 * time.Second
	}
	if cfg.ProbeGlobalBudgetBytes < 0 {
		cfg.ProbeGlobalBudgetBytes = 0
	}
	if cfg.ProbeL1EstimatedBytes <= 0 {
		cfg.ProbeL1EstimatedBytes = 2048
	}
	if cfg.ProbeL2EstimatedBytes <= 0 {
		cfg.ProbeL2EstimatedBytes = 4096
	}
	if cfg.ProbeSourceConcurrency <= 0 {
		cfg.ProbeSourceConcurrency = 2
	}
	if cfg.ProbeSpeedBytes <= 0 {
		cfg.ProbeSpeedBytes = 1000000
	}
	if cfg.ProbeMaxSpeedBytes <= 0 {
		cfg.ProbeMaxSpeedBytes = 5 * 1024 * 1024
	}
	if cfg.ProbeL2Timeout <= 0 {
		cfg.ProbeL2Timeout = 10 * time.Second
	}
	if cfg.ProbeL3Timeout <= 0 {
		cfg.ProbeL3Timeout = 20 * time.Second
	}
	if cfg.ProbeSandboxTimeout <= 0 {
		cfg.ProbeSandboxTimeout = 30 * time.Second
	}
	if cfg.GatewayMihomoBin == "" {
		cfg.GatewayMihomoBin = "embedded"
	}
	if cfg.GatewayWorkDir == "" {
		cfg.GatewayWorkDir = "./data/gateway"
	}
	if cfg.GatewayPollInterval <= 0 {
		cfg.GatewayPollInterval = 2 * time.Second
	}
	if cfg.GatewayStartupTimeout <= 0 {
		cfg.GatewayStartupTimeout = 20 * time.Second
	}
	if cfg.GatewayStopGrace <= 0 {
		cfg.GatewayStopGrace = 8 * time.Second
	}
	if cfg.GatewayChainProbeURL == "" {
		cfg.GatewayChainProbeURL = "https://www.gstatic.com/generate_204"
	}
	if cfg.GatewayChainProbeInterval <= 0 {
		cfg.GatewayChainProbeInterval = 2 * time.Second
	}
	if cfg.SourceRefillInterval <= 0 {
		cfg.SourceRefillInterval = time.Minute
	}
	if cfg.SourceSchedulerBatch <= 0 {
		cfg.SourceSchedulerBatch = 50
	}
	if cfg.SourceSchedulerConcurrency <= 0 {
		cfg.SourceSchedulerConcurrency = 4
	}
	if cfg.DetectionPollInterval <= 0 {
		cfg.DetectionPollInterval = 30 * time.Second
	}
	// Zero disables the automatic tag-rule pass; negative values fall back to
	// the default interval.
	if cfg.TagRuleApplyInterval < 0 {
		cfg.TagRuleApplyInterval = 5 * time.Minute
	}
	if cfg.InspectionConcurrency <= 0 {
		cfg.InspectionConcurrency = 4
	}
	if cfg.InspectionTimeout <= 0 {
		cfg.InspectionTimeout = 10 * time.Second
	}
	if cfg.InspectionStale <= 0 {
		cfg.InspectionStale = 15 * time.Minute
	}
	if cfg.InspectionExecTimeout <= 0 {
		cfg.InspectionExecTimeout = 10 * time.Minute
	}
	if cfg.DataRetentionDays < 0 {
		cfg.DataRetentionDays = 0
	}
	if cfg.SnapshotRetentionDays < 0 {
		cfg.SnapshotRetentionDays = 0
	}
	if cfg.ProbePartitionMonthsAhead < 0 {
		cfg.ProbePartitionMonthsAhead = 0
	}
	if cfg.MaintenanceInterval <= 0 {
		cfg.MaintenanceInterval = time.Hour
	}
	if cfg.WebhookTimeout <= 0 {
		cfg.WebhookTimeout = 5 * time.Second
	}
	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	if cfg.TenantIdentityKey == "" {
		return Config{}, fmt.Errorf("TENANT_IDENTITY_KEY is required")
	}
	if cfg.NodeSecretKey == "" {
		// Development fallback; production should set a separate key.
		cfg.NodeSecretKey = cfg.TenantIdentityKey
	}
	if cfg.AppEnv == "production" && cfg.TenantIdentityKey == "dev-only-change-me" {
		return Config{}, fmt.Errorf("TENANT_IDENTITY_KEY must be changed in production")
	}
	if cfg.AppEnv == "production" && os.Getenv("NODE_SECRET_KEY") == "" {
		return Config{}, fmt.Errorf("NODE_SECRET_KEY is required in production (identity-key fallback is development-only)")
	}
	if cfg.AppEnv == "production" && cfg.ProbeAllowPrivate {
		return Config{}, fmt.Errorf("PROBE_ALLOW_PRIVATE is test-only and cannot be enabled in production")
	}
	if cfg.AuthSessionTTL <= 0 {
		return Config{}, fmt.Errorf("AUTH_SESSION_TTL_HOURS must be positive")
	}
	if cfg.DefaultTenantID == "" {
		return Config{}, fmt.Errorf("DEFAULT_TENANT_ID is required")
	}
	return cfg, nil
}

// LoadFile loads KEY=VALUE pairs from path. Existing environment variables
// win, so .env is a development convenience, not an override mechanism.
func LoadFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		value = strings.Trim(value, `"'`)
		if key == "" {
			continue
		}
		if os.Getenv(key) == "" {
			if err := os.Setenv(key, value); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// splitList parses comma/space separated configuration lists and drops empty
// entries. WEBHOOK_EVENTS defaults to "*" (all events) only when URLs are set.
func splitList(v string) []string {
	fields := strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' })
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f := strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

func getenvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func getenvBool(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

func getenvInt64(key string, fallback int64) int64 {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return fallback
	}
	return n
}
