package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"haomesh/internal/chain"
	"haomesh/internal/config"
	credentialstore "haomesh/internal/credential/storeadapter"
	deliverystore "haomesh/internal/delivery/storeadapter"
	"haomesh/internal/gateway/chainprobe"
	gw "haomesh/internal/gateway/runtime"
	gwruntimeadapter "haomesh/internal/gateway/runtime/storeadapter"
	"haomesh/internal/kernel"
	"haomesh/internal/notify"
	"haomesh/internal/secret"
	"haomesh/internal/store"
)

func main() {
	// `haomesh-gateway kernel ...` hosts one embedded Mihomo instance per pool.
	// The gateway supervisor re-executes its own binary in this mode so the
	// deployment does not need a separate mihomo executable.
	if len(os.Args) > 1 && os.Args[1] == "kernel" {
		os.Exit(kernel.Main(os.Args[2:]))
	}
	once := flag.Bool("once", false, "reconcile once and exit")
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

	box, err := secret.New([]byte(cfg.NodeSecretKey))
	if err != nil {
		logger.Error("initialize gateway secret box", "error", err)
		os.Exit(1)
	}
	st.SetSecretBox(box)
	chainDelivery := deliverystore.NewChain(st)
	chainService := chain.NewService(chainDelivery, chainDelivery, credentialstore.New(st, box), logger)
	manager, err := gw.NewManager(gw.Config{
		MihomoBin:      cfg.GatewayMihomoBin,
		WorkDir:        cfg.GatewayWorkDir,
		GeodataDir:     cfg.GatewayGeodataDir,
		StartupTimeout: cfg.GatewayStartupTimeout,
		StopGrace:      cfg.GatewayStopGrace,
	}, box, gwruntimeadapter.New(st), logger)
	if err != nil {
		logger.Error("initialize gateway runtime", "error", err)
		os.Exit(1)
	}
	defer manager.Close()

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
	manager.SetNotifier(notifier)
	go chainprobe.Run(ctx, cfg, st, chainService, logger)

	logger.Info("gateway runtime started",
		"mihomo", cfg.GatewayMihomoBin,
		"work_dir", cfg.GatewayWorkDir,
		"poll_interval", cfg.GatewayPollInterval,
		"once", *once,
	)
	if *once {
		if err := manager.RunOnce(ctx); err != nil {
			logger.Error("gateway reconcile once failed", "error", err)
			os.Exit(1)
		}
		logger.Info("gateway reconcile once complete")
		return
	}
	if err := manager.Run(ctx, cfg.GatewayPollInterval); err != nil {
		logger.Error("gateway runtime stopped", "error", err)
		os.Exit(1)
	}
	logger.Info("gateway runtime stopped")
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
