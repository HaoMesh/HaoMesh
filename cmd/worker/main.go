package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"haomesh/internal/chain"
	"haomesh/internal/config"
	"haomesh/internal/credential"
	credentialstore "haomesh/internal/credential/storeadapter"
	deliverystore "haomesh/internal/delivery/storeadapter"
	"haomesh/internal/engine/detection"
	detectionstore "haomesh/internal/engine/detection/storeadapter"
	"haomesh/internal/gateway/chainprobe"
	gw "haomesh/internal/gateway/runtime"
	gwruntimeadapter "haomesh/internal/gateway/runtime/storeadapter"
	"haomesh/internal/ingest"
	ingeststore "haomesh/internal/ingest/storeadapter"
	"haomesh/internal/kernel"
	"haomesh/internal/notify"
	"haomesh/internal/rules"
	rulesstore "haomesh/internal/rules/storeadapter"
	"haomesh/internal/secret"
	"haomesh/internal/store"
	"haomesh/internal/tenancy"
	"haomesh/internal/worker"
	workerstore "haomesh/internal/worker/storeadapter"
)

func main() {
	// `kernel ...` hosts an embedded Mihomo instance for probes; see internal/kernel.
	if len(os.Args) > 1 && os.Args[1] == "kernel" {
		os.Exit(kernel.Main(os.Args[2:]))
	}
	once := flag.Bool("once", false, "run one probe pass and exit")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		slog.Error("load config", "error", err)
		os.Exit(1)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: parseLevel(cfg.LogLevel)}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("open store", "error", err)
		os.Exit(1)
	}
	defer st.Close()
	st.SetIdentityKey([]byte(cfg.TenantIdentityKey))

	logger.Info("worker started", "app_env", cfg.AppEnv)
	notifier := notify.New(notify.Config{
		URLs:             cfg.WebhookURLs,
		Secret:           cfg.WebhookSecret,
		Timeout:          cfg.WebhookTimeout,
		Events:           cfg.WebhookEvents,
		TelegramBotToken: cfg.TelegramBotToken,
		TelegramChatID:   cfg.TelegramChatID,
		TelegramAPIBase:  cfg.TelegramAPIBase,
	}, logger)
	defer notifier.Close()
	box, boxErr := secret.New([]byte(cfg.NodeSecretKey))
	if boxErr != nil {
		logger.Warn("initialize node secret box", "error", boxErr)
	}
	var credentials credential.Resolver
	if boxErr == nil {
		credentials = credentialstore.New(st, box)
	}
	workerPorts := workerstore.New(st)
	nodeSource := detectionstore.NewNodeSource(st, box)
	detectionRunner := detection.NewRunner(detection.Config{
		Binary:         cfg.ProbeMihomoBin,
		StartupTimeout: cfg.GatewayStartupTimeout,
		RequestTimeout: cfg.ProbeTimeout,
	}, nodeSource, logger)
	svc := ingest.NewServiceWithSecretKey(ingeststore.New(st), []byte(cfg.TenantIdentityKey), []byte(cfg.NodeSecretKey), logger)
	svc.SetNodeFetcher(detectionRunner)
	scheduler := ingest.NewScheduler(cfg, ingeststore.NewSourceLister(st), svc, logger, notifier)
	if !*once {
		go scheduler.Run(ctx)
		go runTagRuleScheduler(ctx, cfg.TagRuleApplyInterval, st, logger)
		logger.Info("source scheduler enabled",
			"refill", cfg.SourceRefillInterval,
			"batch", cfg.SourceSchedulerBatch,
			"concurrency", cfg.SourceSchedulerConcurrency)
	}
	if cfg.ProbeEnabled {
		logger.Info("probe worker enabled",
			"batch_size", cfg.ProbeBatchSize,
			"concurrency", cfg.ProbeConcurrency,
			"lease", cfg.ProbeLease,
			"refill", cfg.ProbeRefill,
			"once", *once,
		)
		runner := worker.NewProbeRunner(cfg, workerPorts, credentials, logger)
		if *once {
			runner.RunOnce(ctx)
			logger.Info("probe worker once complete")
			return
		}
		go runner.Run(ctx)
	} else {
		logger.Info("probe worker disabled; set PROBE_ENABLED=true to run")
	}

	if cfg.GatewayEnabled && !*once && boxErr == nil {
		st.SetSecretBox(box)
		chainDelivery := deliverystore.NewChain(st)
		chainService := chain.NewService(chainDelivery, chainDelivery, credentials, logger)
		manager, err := gw.NewManager(gw.Config{
			MihomoBin:      cfg.GatewayMihomoBin,
			WorkDir:        cfg.GatewayWorkDir,
			GeodataDir:     cfg.GatewayGeodataDir,
			StartupTimeout: cfg.GatewayStartupTimeout,
			StopGrace:      cfg.GatewayStopGrace,
		}, box, gwruntimeadapter.New(st), logger)
		if err != nil {
			logger.Error("initialize integrated gateway runtime", "error", err)
		} else {
			defer manager.Close()
			manager.SetNotifier(notifier)
			go chainprobe.Run(ctx, cfg, st, chainService, logger)
			logger.Info("integrated gateway runtime enabled",
				"mihomo", cfg.GatewayMihomoBin,
				"work_dir", cfg.GatewayWorkDir,
				"poll_interval", cfg.GatewayPollInterval)
			go func() {
				if err := manager.Run(ctx, cfg.GatewayPollInterval); err != nil && ctx.Err() == nil {
					logger.Error("integrated gateway runtime stopped", "error", err)
				}
			}()
		}
	}

	if *once {
		logger.Info("worker once complete")
		return
	}

	for {
		select {
		case <-ctx.Done():
			logger.Info("worker stopped")
			return
		case <-time.After(30 * time.Second):
			logger.Debug("worker heartbeat")
		}
	}
}

// runTagRuleScheduler re-applies each tenant's tag rules on an interval so
// nodes imported or probed since the last pass receive rule tags without an
// admin pressing "Apply now". Apply is a full rebuild per tenant, so the
// interval bounds the cost; zero disables the loop.
func runTagRuleScheduler(ctx context.Context, interval time.Duration, st *store.Store, logger *slog.Logger) {
	if interval <= 0 {
		logger.Info("tag rule auto-apply disabled")
		return
	}
	svc := rules.NewService(rulesstore.New(st))
	tenants := store.NewTenantRepository(st)
	ruleRepo := store.NewTagRuleRepository(st)

	applyAll := func() {
		active, err := tenants.ListActive(ctx)
		if err != nil {
			logger.Warn("list tenants for tag rules", "error", err)
			return
		}
		for _, tenant := range active {
			scope := tenancy.Scope{TenantID: tenant.ID}
			enabled, err := ruleRepo.ListEnabled(ctx, scope)
			if err != nil {
				logger.Warn("list enabled tag rules", "tenant_id", tenant.ID, "error", err)
				continue
			}
			if len(enabled) == 0 {
				continue
			}
			result, err := svc.Apply(ctx, scope)
			if err != nil {
				logger.Warn("apply tag rules", "tenant_id", tenant.ID, "error", err)
				continue
			}
			logger.Info("tag rules applied",
				"tenant_id", tenant.ID,
				"matched", result.MatchedNodes,
				"added", result.Added,
				"removed", result.Removed)
		}
	}

	applyAll()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			applyAll()
		}
	}
}

func parseLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
