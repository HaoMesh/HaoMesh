package chainprobe

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"haomesh/internal/chain"
	"haomesh/internal/config"
	gwruntime "haomesh/internal/gateway/runtime"
	"haomesh/internal/store"
)

// Run polls and executes queued end-to-end chain probe requests until ctx is cancelled.
func Run(ctx context.Context, cfg config.Config, st *store.Store, chains *chain.Service, logger *slog.Logger) {
	interval := cfg.GatewayChainProbeInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	repo := store.NewChainProbeRepository(st)
	if n, err := repo.FailStaleRunning(ctx, 10*time.Minute); err != nil {
		if !errors.Is(err, context.Canceled) {
			logger.Error("fail stale chain probes", "error", err)
		}
	} else if n > 0 {
		logger.Warn("marked interrupted chain probes as failed", "count", n)
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		runPass(ctx, cfg, st, chains, logger)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func runPass(ctx context.Context, cfg config.Config, st *store.Store, chainService *chain.Service, logger *slog.Logger) {
	repo := store.NewChainProbeRepository(st)
	for {
		req, err := repo.ClaimPending(ctx, "")
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				logger.Error("chain probe claim", "error", err)
			}
			return
		}
		if req == nil {
			return
		}
		scope := store.TenantScope{TenantID: req.TenantID}
		ch, err := store.NewChainRepository(st).Get(ctx, scope, req.ChainID)
		if err != nil {
			_ = repo.Complete(ctx, req.ID, 0, "chain_not_found", err.Error())
			continue
		}
		probeCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		latency, probeErr := chainService.Probe(probeCtx, ch, gwruntime.Config{
			MihomoBin:      cfg.GatewayMihomoBin,
			WorkDir:        cfg.GatewayWorkDir,
			GeodataDir:     cfg.GatewayGeodataDir,
			StartupTimeout: cfg.GatewayStartupTimeout,
			StopGrace:      cfg.GatewayStopGrace,
		}, req.TestURL)
		cancel()
		if probeErr != nil {
			_ = repo.Complete(ctx, req.ID, 0, "chain_probe_failed", probeErr.Error())
			logger.Warn("chain active probe failed", "chain_id", ch.ID, "error", probeErr)
			continue
		}
		if err := repo.Complete(ctx, req.ID, latency, "", ""); err != nil {
			logger.Error("chain probe complete", "chain_id", ch.ID, "error", err)
			continue
		}
		logger.Info("chain active probe succeeded", "chain_id", ch.ID, "latency_ms", latency)
	}
}
