package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"haomesh/internal/api"
	"haomesh/internal/config"
	"haomesh/internal/kernel"
	"haomesh/internal/store"
)

func main() {
	// `kernel ...` hosts an embedded Mihomo instance for probes; see internal/kernel.
	if len(os.Args) > 1 && os.Args[1] == "kernel" {
		os.Exit(kernel.Main(os.Args[2:]))
	}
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

	warmCtx, warmCancel := context.WithTimeout(ctx, 10*time.Second)
	if err := st.WarmPool(warmCtx, 4); err != nil {
		logger.Warn("warm database pool", "error", err)
	}
	warmCancel()

	if err := store.NewTenantRepository(st).EnsureDefault(ctx, store.Tenant{
		ID:     cfg.DefaultTenantID,
		Name:   cfg.DefaultTenantName,
		Slug:   cfg.DefaultTenantSlug,
		Status: "active",
	}); err != nil {
		logger.Error("seed default tenant", "error", err)
		os.Exit(1)
	}

	server := api.NewServer(cfg, st, logger)
	// Seal plaintext custom pool passwords left by pre-squash schemas before
	// the first request can read them. NewServer configured the store secret box.
	if sealed, err := store.NewPoolRepository(st).SealLegacyPoolPasswords(ctx); err != nil {
		logger.Error("seal legacy pool passwords", "error", err)
	} else if sealed > 0 {
		logger.Info("sealed legacy pool passwords", "count", sealed)
	}
	// The inspection queue lives in the API process and shares the signal
	// context, so shutdown stops claiming new items and cancels running work.
	api.StartInspectionQueue(ctx, cfg, st, logger)
	go cleanAuthSessions(ctx, st, logger)
	go runDataMaintenance(ctx, cfg, st, logger)
	errCh := make(chan error, 1)
	go func() {
		logger.Info("api listening", "addr", cfg.HTTPAddr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutdown requested")
	case err := <-errCh:
		logger.Error("server error", "error", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("shutdown", "error", err)
	}
	logger.Info("api stopped")
}

// cleanAuthSessions removes expired and long-revoked sessions hourly so the
// table stays bounded. Failures are logged and retried on the next tick.
func cleanAuthSessions(ctx context.Context, st *store.Store, logger *slog.Logger) {
	repo := store.NewSessionRepository(st)
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if n, err := repo.DeleteExpired(ctx); err != nil {
				logger.Warn("delete expired sessions", "error", err)
			} else if n > 0 {
				logger.Info("deleted expired sessions", "count", n)
			}
		}
	}
}

// runDataMaintenance ensures probe_results has monthly partitions ahead of
// time and prunes operational tables according to the retention windows. It
// is advisory-locked and idempotent so multiple API instances are safe.
func runDataMaintenance(ctx context.Context, cfg config.Config, st *store.Store, logger *slog.Logger) {
	repo := store.NewMaintenanceRepository(st)
	runOnce := func() {
		now := time.Now().UTC()
		created, err := repo.EnsureProbePartitions(ctx, now, cfg.ProbePartitionMonthsAhead)
		if err != nil {
			logger.Warn("ensure probe partitions", "error", err)
		} else if len(created) > 0 {
			logger.Info("created probe partitions", "partitions", created)
		}
		policy := store.RetentionPolicy{
			Now:          now,
			DefaultDays:  cfg.DataRetentionDays,
			SnapshotDays: cfg.SnapshotRetentionDays,
		}
		if policy.DefaultDays <= 0 && policy.SnapshotDays <= 0 {
			return
		}
		pruned, err := repo.Prune(ctx, policy)
		if err != nil {
			logger.Warn("prune operational data", "error", err)
			return
		}
		for table, rows := range pruned {
			if rows > 0 {
				logger.Info("pruned operational data", "table", table, "rows", rows)
			}
		}
	}
	runOnce()
	ticker := time.NewTicker(cfg.MaintenanceInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runOnce()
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
