// Command probe-sandbox runs the outbound-only L1 probe sandbox for T3/T4
// nodes. It has no database connection, no tenant state and no persistent
// storage. The control-plane worker sends bounded JSON batches over a
// Unix-domain socket (SANDBOX_SOCKET); TCP via SANDBOX_ADDR exists only for
// tests and local development. Every server address is checked by netguard
// before Mihomo sees it.
//
// Startup is fail-closed: unless PROBE_SANDBOX_REQUIRE_EGRESS_GUARD=false, the
// host must have written SANDBOX_GUARD_SENTINEL after applying the external
// egress guard, and metadata/loopback self-checks must fail. This process never
// modifies host nftables.
//
// This process intentionally does not import internal/config: that package
// requires DATABASE_URL and TENANT_IDENTITY_KEY, which must never be present in
// the sandbox. Configuration is limited to the SANDBOX_* / PROBE_* variables
// read below.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"haomesh/internal/engine/mihomo"
	"haomesh/internal/kernel"
	"haomesh/internal/sandbox"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "kernel" {
		os.Exit(kernel.Main(os.Args[2:]))
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "probe-sandbox:", err)
		os.Exit(1)
	}
}

func run() error {
	token := strings.TrimSpace(os.Getenv("SANDBOX_TOKEN"))
	if token == "" {
		return errors.New("SANDBOX_TOKEN is required")
	}

	logger := newLogger(os.Getenv("SANDBOX_LOG_LEVEL"))
	socketPath := strings.TrimSpace(os.Getenv("SANDBOX_SOCKET"))
	addr := getenv("SANDBOX_ADDR", ":8081")
	mihomoBin := getenv("MIHOMO_BIN", "embedded")
	testURL := getenv("PROBE_TEST_URL", mihomo.DefaultTestURL)
	requestTimeout := getenvDuration("SANDBOX_REQUEST_TIMEOUT_SEC", sandbox.DefaultTimeout)
	probeTimeout := getenvDuration("PROBE_TIMEOUT_SEC", mihomo.DefaultRequestTimeout)
	concurrency := getenvInt("SANDBOX_CONCURRENCY", 4)

	requireGuard, err := getenvBool("PROBE_SANDBOX_REQUIRE_EGRESS_GUARD", true)
	if err != nil {
		return err
	}
	sentinel := getenv("SANDBOX_GUARD_SENTINEL", sandbox.DefaultGuardSentinel)
	guardTimeout := getenvDuration("SANDBOX_GUARD_TIMEOUT_SEC", 3*time.Second)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Fail closed before opening the control socket. The host firewall is the
	// hard boundary; this process never installs or edits nftables rules.
	if requireGuard {
		if err := sandbox.VerifyEgressGuard(ctx, sandbox.EgressGuardConfig{
			Require:      true,
			SentinelPath: sentinel,
			Timeout:      guardTimeout,
		}); err != nil {
			return err
		}
		logger.Info("egress guard verified", "sentinel", sentinel)
	} else {
		logger.Warn("egress guard requirement disabled; T3/T4 isolation is not fail-closed")
	}

	server, err := sandbox.NewServer(sandbox.ServerConfig{
		Token:          token,
		MihomoBin:      mihomoBin,
		TestURL:        testURL,
		RequestTimeout: probeTimeout,
		Concurrency:    concurrency,
		Timeout:        requestTimeout,
		Logger:         logger,
	})
	if err != nil {
		return err
	}

	listener, err := sandbox.Listen(socketPath, addr)
	if err != nil {
		return err
	}
	defer listener.Close()

	transport := "tcp"
	if socketPath != "" {
		transport = "unix"
	}

	// Startup metadata only: never the token, node credentials or targets.
	attrs := []any{
		"transport", transport,
		"mihomo_bin", mihomoBin,
		"test_url", testURL,
		"request_timeout", requestTimeout.String(),
		"probe_timeout", probeTimeout.String(),
		"concurrency", concurrency,
		"token_set", true,
		"token_length", len(token),
	}
	if transport == "unix" {
		attrs = append(attrs, "socket", socketPath)
	} else {
		attrs = append(attrs, "addr", addr)
	}
	logger.Info("starting probe sandbox", attrs...)
	if bin := strings.ToLower(strings.TrimSpace(mihomoBin)); bin != "" && bin != "embedded" {
		if _, err := exec.LookPath(mihomoBin); err != nil {
			logger.Warn("mihomo binary not found at startup; probes will fail until it is available",
				"mihomo_bin", mihomoBin)
		}
	}

	httpServer := &http.Server{
		Addr:              addr,
		Handler:           server.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      requestTimeout + 5*time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	errCh := make(chan error, 1)
	go func() {
		if transport == "unix" {
			logger.Info("probe sandbox listening", "transport", "unix", "socket", socketPath)
		} else {
			logger.Info("probe sandbox listening", "transport", "tcp", "addr", addr)
		}
		errCh <- httpServer.Serve(listener)
	}()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
	}

	logger.Info("shutting down probe sandbox")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}

func newLogger(levelName string) *slog.Logger {
	var level slog.Level
	switch strings.ToLower(strings.TrimSpace(levelName)) {
	case "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
}

func getenv(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func getenvInt(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}

func getenvBool(key string, fallback bool) (bool, error) {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	if raw == "" {
		return fallback, nil
	}
	switch raw {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("%s must be a boolean, got %q", key, raw)
	}
}

func getenvDuration(key string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	seconds, err := strconv.Atoi(raw)
	if err != nil || seconds <= 0 {
		return fallback
	}
	return time.Duration(seconds) * time.Second
}
