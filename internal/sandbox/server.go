package sandbox

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"haomesh/internal/domain"
	"haomesh/internal/engine/mihomo"
	"haomesh/internal/netguard"
	"haomesh/internal/redact"
)

// DefaultSocketPath is the Unix-domain socket path used by the compose
// deployment. SANDBOX_SOCKET overrides it. When set, the sandbox listens only
// on this socket and never opens a TCP port.
const DefaultSocketPath = "/run/haomesh/probe.sock"

// DefaultGuardSentinel is written by the host after it applies the external
// egress guard. The sandbox only reads this file; it never changes nftables.
const DefaultGuardSentinel = "/run/haomesh/egress-guard-ok"

// socketPermission is the mode required on the control-plane socket. Only the
// sandbox/worker uid should be able to connect.
const socketPermission os.FileMode = 0o600

// ProbeFunc runs one engine batch. The default is mihomo.ProbeBatch; tests
// inject a fake so no Mihomo binary is required. It must return one result per
// target in request order.
type ProbeFunc func(ctx context.Context, cfg mihomo.Config, targets []mihomo.Target) ([]mihomo.Result, error)

// ServerConfig configures the sandbox HTTP service. Token is required and is
// checked with a constant-time comparison. The zero timeouts and concurrency
// fall back to bounded defaults.
type ServerConfig struct {
	Token          string
	MihomoBin      string
	TestURL        string
	RequestTimeout time.Duration
	Concurrency    int
	Timeout        time.Duration
	Logger         *slog.Logger

	// ProbeFunc is a test/embedding seam. nil means mihomo.ProbeBatch.
	ProbeFunc ProbeFunc
}

// Server implements the sandbox HTTP contract. It deliberately exposes no
// policy switch for private addresses: the Guard is always constructed with the
// production default (AllowPrivate false), so loopback, RFC1918, link-local,
// metadata and CGNAT targets are rejected per target.
type Server struct {
	cfg    ServerConfig
	guard  *netguard.Guard
	probe  ProbeFunc
	logger *slog.Logger
}

// NewServer validates cfg and returns a server. An empty token is a startup
// error: the sandbox must never run unauthenticated.
func NewServer(cfg ServerConfig) (*Server, error) {
	if strings.TrimSpace(cfg.Token) == "" {
		return nil, errors.New("sandbox: token is required")
	}
	cfg.Token = strings.TrimSpace(cfg.Token)
	if cfg.MihomoBin == "" {
		cfg.MihomoBin = "mihomo"
	}
	if cfg.TestURL == "" {
		cfg.TestURL = mihomo.DefaultTestURL
	}
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = mihomo.DefaultRequestTimeout
	}
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = mihomo.DefaultConcurrency
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	probe := cfg.ProbeFunc
	if probe == nil {
		probe = mihomo.ProbeBatch
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Server{
		cfg:    cfg,
		guard:  netguard.New(netguard.Config{}),
		probe:  probe,
		logger: logger,
	}, nil
}

// Handler returns the HTTP routes. /healthz is unauthenticated so a container
// healthcheck can use it; /v1/probe requires a bearer token.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("POST /v1/probe", s.handleProbe)
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"service": "probe-sandbox",
	})
}

func (s *Server) handleProbe(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="probe-sandbox"`)
		writeError(w, http.StatusUnauthorized, "unauthorized", "")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, MaxRequestBytes)
	defer r.Body.Close()

	var req probeRequest
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "request_too_large",
				fmt.Sprintf("request body exceeds %d bytes", MaxRequestBytes))
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_request", "request body must be JSON")
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "request_too_large",
				fmt.Sprintf("request body exceeds %d bytes", MaxRequestBytes))
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_request", "request body must contain one JSON object")
		return
	}

	switch {
	case len(req.Targets) == 0:
		writeError(w, http.StatusBadRequest, "no_targets", "at least one target is required")
		return
	case len(req.Targets) > MaxTargets:
		writeError(w, http.StatusBadRequest, ErrorCodeTooManyTargets,
			fmt.Sprintf("%d targets exceeds maximum %d", len(req.Targets), MaxTargets))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), s.cfg.Timeout)
	defer cancel()

	results := make([]Result, len(req.Targets))
	engineTargets := make([]mihomo.Target, 0, len(req.Targets))
	engineIndex := make([]int, 0, len(req.Targets))
	seenNames := make(map[string]struct{}, len(req.Targets))

	for i := range req.Targets {
		target := req.Targets[i]
		results[i].NodeID = target.NodeID

		name := strings.TrimSpace(target.Name)
		switch {
		case target.NodeID == "":
			results[i] = invalidTargetResult(target.NodeID, ErrorCodeInvalidTarget, "nodeId is required")
			continue
		case name == "":
			results[i] = invalidTargetResult(target.NodeID, ErrorCodeInvalidTarget, "name is required")
			continue
		case len(name) > 128 || strings.ContainsAny(name, "\x00\r\n"):
			results[i] = invalidTargetResult(target.NodeID, ErrorCodeInvalidTarget, "invalid name")
			continue
		case target.Node == nil:
			results[i] = invalidTargetResult(target.NodeID, ErrorCodeInvalidTarget, "node is required")
			continue
		}
		if _, duplicate := seenNames[name]; duplicate {
			results[i] = invalidTargetResult(target.NodeID, ErrorCodeInvalidTarget, "duplicate target name")
			continue
		}
		if err := target.Node.Validate(); err != nil {
			// Do not echo the validation error wholesale; it can include
			// source-controlled text. The stable code is enough for the worker.
			results[i] = invalidTargetResult(target.NodeID, ErrorCodeInvalidTarget, "invalid node configuration")
			continue
		}
		if _, err := s.guard.ResolveAndCheck(ctx, target.Node.Server); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				// The request deadline expired during validation. Stop and
				// report a transport-level timeout instead of a 200 response
				// full of misleading per-target failures.
				writeError(w, http.StatusServiceUnavailable, ErrorCodeTimeout, "probe request timed out")
				return
			}
			if netguard.IsBlocked(err) {
				results[i] = invalidTargetResult(target.NodeID, ErrorCodeBlockedAddress, "server address is not allowed")
			} else {
				results[i] = invalidTargetResult(target.NodeID, ErrorCodeInvalidTarget, "server address could not be resolved")
			}
			continue
		}

		seenNames[name] = struct{}{}
		engineTargets = append(engineTargets, mihomo.Target{
			NodeID: target.NodeID,
			Name:   name,
			Node:   target.Node,
		})
		engineIndex = append(engineIndex, i)
	}

	// All targets were rejected before reaching the engine: this is a valid
	// bounded response, not a process-wide failure.
	if len(engineTargets) == 0 {
		writeJSON(w, http.StatusOK, probeResponse{Results: results})
		return
	}

	engineResults, err := s.probe(ctx, mihomo.Config{
		Binary:         s.cfg.MihomoBin,
		TestURL:        s.cfg.TestURL,
		RequestTimeout: s.cfg.RequestTimeout,
		Concurrency:    s.cfg.Concurrency,
	}, engineTargets)
	if err != nil {
		timedOut := errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded)
		if timedOut {
			s.logger.Warn("probe engine timed out", "targets", len(engineTargets))
			writeError(w, http.StatusServiceUnavailable, ErrorCodeTimeout, "probe engine timed out")
			return
		}
		// Never include err: mihomo diagnostics may quote rendered config or
		// process output. The worker only needs a stable category.
		s.logger.Warn("probe engine failed", "targets", len(engineTargets))
		writeError(w, http.StatusServiceUnavailable, ErrorCodeEngine, "probe engine unavailable")
		return
	}
	if len(engineResults) != len(engineTargets) {
		s.logger.Warn("probe engine returned mismatched result count",
			"targets", len(engineTargets), "results", len(engineResults))
		writeError(w, http.StatusServiceUnavailable, ErrorCodeEngine, "probe engine returned an invalid result set")
		return
	}

	for i, engineResult := range engineResults {
		idx := engineIndex[i]
		results[idx] = resultFromEngine(req.Targets[idx], engineResult)
	}
	writeJSON(w, http.StatusOK, probeResponse{Results: results})
}

func (s *Server) authorized(r *http.Request) bool {
	header := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return false
	}
	got := strings.TrimSpace(strings.TrimPrefix(header, prefix))
	if got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.cfg.Token)) == 1
}

func invalidTargetResult(nodeID, code, message string) Result {
	return Result{
		NodeID:       nodeID,
		OK:           false,
		ErrorCode:    code,
		ErrorMessage: message,
	}
}

func resultFromEngine(target Target, result mihomo.Result) Result {
	out := Result{
		NodeID:     target.NodeID,
		OK:         result.OK,
		DurationMS: result.DurationMS,
	}
	if out.DurationMS < 0 {
		out.DurationMS = 0
	}
	if result.OK {
		out.LatencyMS = result.LatencyMS
		return out
	}
	out.ErrorCode = result.ErrorCode
	out.ErrorMessage = sanitizeTargetMessage(result.ErrorMessage, target.Node)
	return out
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, detail string) {
	writeJSON(w, status, errorResponse{Error: code, Detail: detail})
}

// sanitizeTargetMessage redacts node credentials and flattens external text
// before it is returned to the worker. Engine errors are already sanitized by
// mihomo, but the sandbox repeats the step so injected or future engines cannot
// leak secrets.
func sanitizeTargetMessage(message string, node *domain.Node) string {
	message = redact.Userinfo(message)
	if node != nil {
		message = redactValue(message, node.Password)
		message = redactValue(message, node.UUID)
		message = redactValue(message, node.Username)
		for key, value := range node.Extra {
			if looksSensitive(key) || looksSensitive(value) {
				message = redactValue(message, value)
			}
		}
	}
	return sanitizeText(message, maxErrorMessage)
}

func sanitizeText(message string, max int) string {
	message = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, message)
	message = strings.Join(strings.Fields(message), " ")
	if max > 0 && len(message) > max {
		message = message[:max] + "..."
	}
	return message
}

func redactValue(message, value string) string {
	if value == "" || len(value) < 3 {
		return message
	}
	return strings.ReplaceAll(message, value, "***")
}

func looksSensitive(s string) bool {
	lower := strings.ToLower(s)
	for _, marker := range []string{"pass", "secret", "token", "uuid", "credential"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// Listen opens the sandbox listener. A non-empty socketPath takes precedence
// and opens a Unix-domain socket; addr is only used when socketPath is empty,
// which keeps TCP as an explicit test/dev fallback. The caller owns the
// listener for the process lifetime.
func Listen(socketPath, addr string) (net.Listener, error) {
	if socketPath = strings.TrimSpace(socketPath); socketPath != "" {
		return ListenUnix(socketPath)
	}
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil, errors.New("sandbox: TCP address is required when no socket is configured")
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("sandbox: listen on %s: %w", addr, err)
	}
	return listener, nil
}

// ListenUnix creates a Unix-domain socket listener with mode 0600. It refuses
// to replace a non-socket path and removes a stale socket left by a previous
// crash. The parent directory must already exist (compose mounts
// /run/haomesh); it is never created here so startup cannot silently change
// host directory ownership.
func ListenUnix(path string) (net.Listener, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("sandbox: socket path is required")
	}
	if strings.ContainsRune(path, '\x00') {
		return nil, errors.New("sandbox: socket path is invalid")
	}
	if !filepath.IsAbs(path) {
		return nil, errors.New("sandbox: socket path must be absolute")
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("sandbox: refusing to replace non-socket %s", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, fmt.Errorf("sandbox: remove stale socket %s: %w", path, err)
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("sandbox: inspect socket path %s: %w", path, err)
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("sandbox: listen on unix socket %s: %w", path, err)
	}
	if err := os.Chmod(path, socketPermission); err != nil {
		_ = listener.Close()
		_ = os.Remove(path)
		return nil, fmt.Errorf("sandbox: set socket permissions: %w", err)
	}
	return listener, nil
}

// EgressGuardConfig controls the fail-closed startup check. The sandbox does
// not install firewall rules; the host applies them and then writes the
// sentinel. Require is set from PROBE_SANDBOX_REQUIRE_EGRESS_GUARD (default
// true). Dial is a test seam: nil means a real TCP dial, and nil result means
// the destination was reachable (which fails the guard).
type EgressGuardConfig struct {
	Require      bool
	SentinelPath string
	Targets      []string
	Timeout      time.Duration
	Dial         func(ctx context.Context, address string) error
}

// DefaultEgressGuardTargets must be unreachable when the external guard is
// active: cloud metadata and a loopback port that should never have a listener.
var DefaultEgressGuardTargets = []string{
	"169.254.169.254:80",
	"127.0.0.1:1",
}

// VerifyEgressGuard enforces the external firewall boundary before the
// sandbox starts serving probes. It fails if the sentinel is missing, if any
// guarded destination is reachable, or if ctx is cancelled. A successful check
// is not proof of full isolation: the host nftables rules remain the hard
// boundary and must be verified separately.
func VerifyEgressGuard(ctx context.Context, cfg EgressGuardConfig) error {
	if !cfg.Require {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	sentinel := strings.TrimSpace(cfg.SentinelPath)
	if sentinel == "" {
		sentinel = DefaultGuardSentinel
	}
	info, err := os.Stat(sentinel)
	switch {
	case err != nil && os.IsNotExist(err):
		return fmt.Errorf("sandbox: egress guard sentinel %s is missing", sentinel)
	case err != nil:
		return fmt.Errorf("sandbox: egress guard sentinel %s is unreadable: %w", sentinel, err)
	case info.IsDir():
		return fmt.Errorf("sandbox: egress guard sentinel %s is a directory", sentinel)
	}

	targets := cfg.Targets
	if len(targets) == 0 {
		targets = DefaultEgressGuardTargets
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	dial := cfg.Dial
	if dial == nil {
		dial = tcpReachability(timeout)
	}
	for _, address := range targets {
		checkCtx, cancel := context.WithTimeout(ctx, timeout)
		err := dial(checkCtx, address)
		cancel()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("sandbox: egress guard check aborted: %w", ctxErr)
		}
		if err == nil {
			return fmt.Errorf("sandbox: egress guard self-check failed: %s is reachable", address)
		}
	}
	return nil
}

func tcpReachability(timeout time.Duration) func(context.Context, string) error {
	return func(ctx context.Context, address string) error {
		dialer := net.Dialer{Timeout: timeout}
		conn, err := dialer.DialContext(ctx, "tcp", address)
		if err != nil {
			return err
		}
		_ = conn.Close()
		return nil
	}
}
