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

	"nodehub/internal/api"
	"nodehub/internal/config"
	"nodehub/internal/store"
)

func main() {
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
