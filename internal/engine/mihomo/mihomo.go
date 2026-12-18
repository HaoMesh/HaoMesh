// Package mihomo implements the L1 probe adapter backed by a Mihomo
// (Clash Meta) process and its external controller delay API.
//
// Lifecycle
//
//	engine, err := mihomo.New(cfg)   // validate config, pick loopback ports
//	err = engine.Start(ctx)          // validate the binary, create a temp dir
//	results, err := engine.Probe(ctx, targets)
//	err = engine.Close()
//
// Start prepares the process environment; the actual Mihomo process is launched
// lazily by the first Probe call because the proxy list is defined by the batch
// passed to Probe. The process then stays alive until Close, so later Probe
// calls reuse it (targets whose names were not loaded in the first batch are
// reported by the controller as unknown proxies).
//
// ProbeBatch is the recommended one-shot entry point for worker shards: it
// starts one engine for the batch, probes every target and stops the engine.
//
// The adapter renders one minimal Mihomo config per batch, writes it to a
// private temp directory, starts Mihomo with exec.CommandContext, waits for
// /version, and calls
//
//	GET /proxies/{name}/delay?url=<escaped>&timeout=<ms>
//
// for every target through a bounded worker pool. Engine and Proxy payloads
// are never logged; error messages are truncated and have node credentials
// redacted.
package mihomo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"haomesh/internal/domain"
	"haomesh/internal/engine/runtime"
	"haomesh/internal/protocol"
	"haomesh/internal/redact"
)

// Defaults for Config fields that are left zero. They mirror the values used
// by the Phase 0 throughput spike (spike artifacts were removed under D-044).
const (
	DefaultTestURL        = "https://www.gstatic.com/generate_204"
	DefaultStartupTimeout = 15 * time.Second
	DefaultRequestTimeout = 8 * time.Second
	DefaultConcurrency    = 16
)

// MaxBatchSize caps how many proxies one engine may load. The spike found
// 5,000 proxies per shard to be the stable default (roughly 110 MB RSS at
// concurrency 16-32); 20,000 is only an optional upper bound.
const MaxBatchSize = 5000

// Stable error codes stored with an L1 result. Callers must not parse
// ErrorMessage for classification.
const (
	ErrorCodeHTTP                  = "l1_http_error"
	ErrorCodeTimeout               = "l1_timeout"
	ErrorCodeEngineStartFailed     = "engine_start_failed"
	ErrorCodeRenderFailed          = "render_failed"
	ErrorCodeControllerUnreachable = "controller_unreachable"
)

// requestGrace is added to the per-target context deadline so the controller
// can return its own timeout error before the HTTP client gives up. The delay
// API timeout parameter itself is RequestTimeout.
const requestGrace = 200 * time.Millisecond

// ErrClosed is returned when the engine has already been closed.
var ErrClosed = errors.New("mihomo: engine is closed")

// ErrBatchTooLarge is returned when a batch exceeds MaxBatchSize.
var ErrBatchTooLarge = errors.New("mihomo: batch exceeds MaxBatchSize")

// ErrGroupMismatch is returned when an engine that was started without a
// selector group (L1) is asked to run L2/L3, or when the group name changes.
// The group is fixed when the process starts, because it is part of the
// rendered config.
var ErrGroupMismatch = errors.New("mihomo: engine proxy group mismatch")

// Config configures one engine. Binary is required; all other fields have
// defaults. ControllerPort and the internal mixed-port are bound to loopback
// only.
type Config struct {
	Binary         string        // path to mihomo; required
	TestURL        string        // default https://www.gstatic.com/generate_204
	StartupTimeout time.Duration // default 15s
	RequestTimeout time.Duration // default 8s
	Concurrency    int           // default 16
	ControllerPort int           // 0 = pick a free loopback port
	WorkDir        string        // optional parent for temp config; default os.TempDir()

	// The fields below configure the L2 exit-info and L3 speed probes, which
	// share the same process and its mixed HTTP port. L1 Probe/ProbeBatch
	// ignores them.

	ExitURL        string        // JSON exit-info endpoint; default https://ipinfo.io/json
	SpeedURL       string        // download endpoint; default speed.cloudflare.com 1 MB
	SpeedBytes     int64         // payload bytes to read; default 1 MB
	MaxSpeedBytes  int64         // hard cap on bytes read; default 5 MiB
	L2Timeout      time.Duration // per-target L2 timeout; default 10s
	L3Timeout      time.Duration // per-target L3 timeout; default 20s
	L3Enabled      bool          // run L3 after a successful L2; default false
	ProxyGroupName string        // selector group rendered for L2/L3; default haomesh-probe
}

// Target is one canonical node plus the stable proxy name used in the
// rendered config and controller API. Name must be unique within a batch.
type Target struct {
	NodeID string
	Name   string
	Node   *domain.Node
}

// Result is one L1 observation. NodeID echoes Target.NodeID. LatencyMS is nil
// unless OK is true. DurationMS is the wall-clock time spent on that target's
// delay request and is never negative.
type Result struct {
	NodeID       string
	OK           bool
	LatencyMS    *int
	ErrorCode    string
	ErrorMessage string
	DurationMS   int
}

// Engine owns one lazily started Mihomo process. A single Engine is not safe
// for concurrent Probe or Start/Close calls; worker shards should use one
// Engine per batch (ProbeBatch) or serialize access.
type Engine struct {
	cfg Config

	controllerPort int
	mixedPort      int
	secret         string
	controllerURL  string

	lifetime context.Context
	cancel   context.CancelFunc

	// controllerURLOverride lets tests point at an httptest server.
	httpClient *http.Client

	mu           sync.Mutex
	started      bool
	closed       bool
	startedGroup string // selector group rendered at start; "" for L1-only
	proc         *runtime.Process
	proxyNames   map[string]struct{}

	// l2mu serializes L2/L3 runs. Selection is stateful: every probe switches
	// the shared mixed-port route to its own proxy, so concurrent targets would
	// race. L1 uses the controller delay API and stays parallel.
	l2mu sync.Mutex

	// tests may pre-set controllerURL, secret, started and proxyNames to use a
	// fake controller without launching a process.
}

// New validates cfg, fills defaults, allocates loopback ports and a random
// controller secret. It does not touch the filesystem or start a process.
func New(cfg Config) (*Engine, error) {
	if strings.TrimSpace(cfg.Binary) == "" {
		cfg.Binary = runtime.EmbeddedKernel
	}
	if cfg.TestURL == "" {
		cfg.TestURL = DefaultTestURL
	}
	if cfg.StartupTimeout <= 0 {
		cfg.StartupTimeout = DefaultStartupTimeout
	}
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = DefaultRequestTimeout
	}
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = DefaultConcurrency
	}
	if cfg.ControllerPort < 0 || cfg.ControllerPort > 65535 {
		return nil, fmt.Errorf("mihomo: invalid ControllerPort %d", cfg.ControllerPort)
	}
	if cfg.ExitURL == "" {
		cfg.ExitURL = DefaultExitURL
	}
	if cfg.SpeedURL == "" {
		cfg.SpeedURL = DefaultSpeedURL
	}
	if cfg.SpeedBytes <= 0 {
		cfg.SpeedBytes = DefaultSpeedBytes
	}
	if cfg.MaxSpeedBytes <= 0 {
		cfg.MaxSpeedBytes = DefaultMaxSpeedBytes
	}
	if cfg.L2Timeout <= 0 {
		cfg.L2Timeout = DefaultL2Timeout
	}
	if cfg.L3Timeout <= 0 {
		cfg.L3Timeout = DefaultL3Timeout
	}
	if cfg.ProxyGroupName == "" {
		cfg.ProxyGroupName = DefaultProxyGroupName
	}

	controllerPort := cfg.ControllerPort
	if controllerPort == 0 {
		port, err := runtime.FreeLoopbackPort()
		if err != nil {
			return nil, fmt.Errorf("mihomo: allocate controller port: %w", err)
		}
		controllerPort = port
	}
	mixedPort, err := runtime.FreeLoopbackPort()
	if err != nil {
		return nil, fmt.Errorf("mihomo: allocate mixed port: %w", err)
	}
	secret, err := runtime.RandomHex(24)
	if err != nil {
		return nil, fmt.Errorf("mihomo: generate controller secret: %w", err)
	}

	lifetime, cancel := context.WithCancel(context.Background())
	return &Engine{
		cfg:            cfg,
		controllerPort: controllerPort,
		mixedPort:      mixedPort,
		secret:         secret,
		controllerURL:  fmt.Sprintf("http://127.0.0.1:%d", controllerPort),
		lifetime:       lifetime,
		cancel:         cancel,
		httpClient:     &http.Client{},
	}, nil
}

// Start validates that the binary is resolvable. The Mihomo process itself is
// launched by the first Probe, because the proxy list comes from the batch.
func (e *Engine) Start(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !runtime.IsEmbeddedKernel(e.cfg.Binary) {
		if _, err := exec.LookPath(e.cfg.Binary); err != nil {
			return fmt.Errorf("%s: mihomo binary %q: %w", ErrorCodeEngineStartFailed, e.cfg.Binary, err)
		}
	}
	return nil
}

// Probe ensures the engine is running for targets and probes every target via
// the controller delay API. The result slice is always the same length and
// order as targets. If ctx is canceled or its deadline expires, completed and
// canceled results are returned together with ctx.Err().
func (e *Engine) Probe(ctx context.Context, targets []Target) ([]Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(targets) > MaxBatchSize {
		return nil, fmt.Errorf("%w: got %d targets", ErrBatchTooLarge, len(targets))
	}
	if len(targets) == 0 {
		return []Result{}, nil
	}

	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil, ErrClosed
	}
	if err := e.ensureStartedLocked(ctx, targets); err != nil {
		e.mu.Unlock()
		return nil, err
	}
	e.mu.Unlock()

	results := make([]Result, len(targets))
	jobs := make(chan int, len(targets))
	for i := range targets {
		jobs <- i
	}
	close(jobs)

	workers := e.cfg.Concurrency
	if workers < 1 {
		workers = 1
	}
	if workers > len(targets) {
		workers = len(targets)
	}

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for i := range jobs {
				results[i] = e.probeOne(ctx, targets[i])
			}
		}()
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return results, err
	}
	return results, nil
}

// ProbeBatch starts one engine for targets, probes them and stops the engine.
// It is the recommended entry point for worker shards of up to MaxBatchSize
// nodes.
func ProbeBatch(ctx context.Context, cfg Config, targets []Target) ([]Result, error) {
	engine, err := New(cfg)
	if err != nil {
		return nil, err
	}
	results, probeErr := engine.Probe(ctx, targets)
	closeErr := engine.Close()
	if probeErr != nil {
		return results, probeErr
	}
	return results, closeErr
}

// Close stops the Mihomo process, removes the temp directory and releases the
// lifetime context. It is idempotent and safe to call on a never-started
// engine.
func (e *Engine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil
	}
	e.closed = true
	if e.cancel != nil {
		e.cancel()
	}
	e.stopProcessLocked()
	return nil
}

func (e *Engine) ensureStartedLocked(ctx context.Context, targets []Target) error {
	return e.ensureStartedForGroupLocked(ctx, targets, "")
}

// ensureStartedForGroupLocked starts the process with an optional selector
// proxy group. An engine starts once, so the group is fixed for its lifetime;
// a later call with a different group fails with ErrGroupMismatch.
func (e *Engine) ensureStartedForGroupLocked(ctx context.Context, targets []Target, group string) error {
	if e.started {
		if e.startedGroup != group {
			return fmt.Errorf("%w: started with group %q, want %q", ErrGroupMismatch, e.startedGroup, group)
		}
		return nil
	}
	data, names, err := buildConfigWithGroup(targets, e.controllerAddr(), e.mixedPort, e.secret, group)
	if err != nil {
		return fmt.Errorf("%s: %w", ErrorCodeRenderFailed, err)
	}
	procCtx := e.lifetime
	if procCtx == nil {
		procCtx = context.Background()
	}
	proc, err := runtime.Start(procCtx, ctx, runtime.Config{
		Binary:         e.cfg.Binary,
		WorkDir:        e.cfg.WorkDir,
		TempPrefix:     "haomesh-mihomo-*",
		StartupTimeout: e.cfg.StartupTimeout,
		StopGrace:      runtime.DefaultStopGrace,
		LogLimit:       8 << 10,
		ControllerAddr: e.controllerAddr(),
		Secret:         e.secret,
		Client:         e.httpClient,
	}, data)
	if err != nil {
		return e.engineStartError(err)
	}
	e.proc = proc
	e.started = true
	e.startedGroup = group
	e.proxyNames = names
	return nil
}

func (e *Engine) engineStartError(err error) error {
	var startErr *runtime.StartError
	if errors.As(err, &startErr) {
		tail := sanitizeMessage(startErr.Output, nil)
		if tail != "" {
			tail = ": " + tail
		}
		return fmt.Errorf("%s: %s%s", ErrorCodeEngineStartFailed, startErr.Message, tail)
	}
	return fmt.Errorf("%s: %w", ErrorCodeEngineStartFailed, err)
}

func (e *Engine) stopProcessLocked() {
	p := e.proc
	if p == nil {
		return
	}
	e.proc = nil
	_ = p.Close()
}

func (e *Engine) probeOne(parent context.Context, target Target) (res Result) {
	start := time.Now()
	res.NodeID = target.NodeID
	defer func() {
		res.DurationMS = elapsedMS(start)
	}()

	if err := parent.Err(); err != nil {
		res.ErrorCode = ErrorCodeTimeout
		res.ErrorMessage = sanitizeMessage("probe canceled: "+err.Error(), target.Node)
		return res
	}
	name := strings.TrimSpace(target.Name)
	if name == "" {
		res.ErrorCode = ErrorCodeHTTP
		res.ErrorMessage = "empty probe name"
		return res
	}

	requestTimeout := e.cfg.RequestTimeout
	if requestTimeout <= 0 {
		requestTimeout = DefaultRequestTimeout
	}
	testURL := e.cfg.TestURL
	if testURL == "" {
		testURL = DefaultTestURL
	}
	timeoutMS := requestTimeout.Milliseconds()
	if timeoutMS < 1 {
		timeoutMS = 1
	}

	delayURL := e.controllerURL + "/proxies/" + url.PathEscape(name) +
		"/delay?url=" + url.QueryEscape(testURL) +
		"&timeout=" + strconv.FormatInt(timeoutMS, 10)
	if strings.Contains(strings.ToLower(testURL), "generate_204") {
		delayURL += "&expected=204"
	}

	reqCtx, cancel := context.WithTimeout(parent, requestTimeout+requestGrace)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, delayURL, nil)
	if err != nil {
		res.ErrorCode = ErrorCodeHTTP
		res.ErrorMessage = sanitizeMessage("build delay request: "+err.Error(), target.Node)
		return res
	}
	e.authorize(req)

	resp, err := e.client().Do(req)
	if err != nil {
		res.ErrorCode, res.ErrorMessage = classifyTransportError(parent, err, target.Node)
		return res
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		_ = resp.Body.Close()
	}()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if resp.StatusCode == http.StatusOK {
		var payload struct {
			Delay *int `json:"delay"`
		}
		if err := json.Unmarshal(body, &payload); err != nil || payload.Delay == nil || *payload.Delay < 0 {
			res.ErrorCode = ErrorCodeHTTP
			res.ErrorMessage = sanitizeMessage("invalid controller response", target.Node)
			return res
		}
		res.OK = true
		res.LatencyMS = payload.Delay
		return res
	}

	if resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusGatewayTimeout {
		res.ErrorCode = ErrorCodeTimeout
	} else {
		res.ErrorCode = ErrorCodeHTTP
	}
	message := fmt.Sprintf("controller status %d", resp.StatusCode)
	if trimmed := strings.TrimSpace(string(body)); trimmed != "" {
		message += ": " + trimmed
	}
	res.ErrorMessage = sanitizeMessage(message, target.Node)
	return res
}

func (e *Engine) controllerAddr() string {
	return fmt.Sprintf("127.0.0.1:%d", e.controllerPort)
}

func (e *Engine) client() *http.Client {
	if e.httpClient != nil {
		return e.httpClient
	}
	return http.DefaultClient
}

func (e *Engine) authorize(req *http.Request) {
	if e.secret != "" {
		req.Header.Set("Authorization", "Bearer "+e.secret)
	}
}

// buildConfig renders targets as a minimal Mihomo config and returns the
// rendered bytes plus the set of proxy names. It validates names, node
// pointers and batch size. It renders no selector group, matching L1's
// MATCH,DIRECT routing.
func buildConfig(targets []Target, controllerAddr string, mixedPort int, secret string) ([]byte, map[string]struct{}, error) {
	return buildConfigWithGroup(targets, controllerAddr, mixedPort, secret, "")
}

// buildConfigWithGroup is buildConfig plus an optional selector proxy group.
// When group is non-empty, every proxy is placed in a select group and the
// only rule is MATCH,<group>; the L2/L3 adapter switches that group through the
// controller before each probe.
func buildConfigWithGroup(targets []Target, controllerAddr string, mixedPort int, secret, group string) ([]byte, map[string]struct{}, error) {
	if len(targets) == 0 {
		return nil, nil, errors.New("no targets")
	}
	if len(targets) > MaxBatchSize {
		return nil, nil, fmt.Errorf("%w: got %d targets", ErrBatchTooLarge, len(targets))
	}
	group = strings.TrimSpace(group)
	if strings.ContainsAny(group, ",\n\r") {
		return nil, nil, fmt.Errorf("invalid proxy group name %q", group)
	}

	proxies := make([]map[string]any, 0, len(targets))
	names := make(map[string]struct{}, len(targets))
	nameList := make([]string, 0, len(targets))
	for i, target := range targets {
		name := strings.TrimSpace(target.Name)
		if name == "" {
			return nil, nil, fmt.Errorf("target %d: empty name", i)
		}
		if _, dup := names[name]; dup {
			return nil, nil, fmt.Errorf("duplicate proxy name %q", name)
		}
		if target.Node == nil {
			return nil, nil, fmt.Errorf("target %q: nil node", name)
		}
		proxy, err := protocol.RenderClashProxy(target.Node, name)
		if err != nil {
			return nil, nil, fmt.Errorf("target %q: %w", name, err)
		}
		proxies = append(proxies, proxy)
		names[name] = struct{}{}
		nameList = append(nameList, name)
	}

	doc := map[string]any{
		"mixed-port":          mixedPort,
		"allow-lan":           false,
		"mode":                "rule",
		"log-level":           "warning",
		"external-controller": controllerAddr,
		"secret":              secret,
		"geodata-mode":        false,
		"geo-auto-update":     false,
		"proxies":             proxies,
	}
	if group != "" {
		if _, clash := names[group]; clash {
			return nil, nil, fmt.Errorf("proxy group name %q collides with a proxy name", group)
		}
		doc["proxy-groups"] = []map[string]any{{
			"name":    group,
			"type":    "select",
			"proxies": nameList,
		}}
		doc["rules"] = []string{"MATCH," + group}
	} else {
		doc["rules"] = []string{"MATCH,DIRECT"}
	}
	data, err := yaml.Marshal(doc)
	if err != nil {
		return nil, nil, err
	}
	return data, names, nil
}

func classifyTransportError(parent context.Context, err error, node *domain.Node) (string, string) {
	if parent.Err() != nil {
		return ErrorCodeTimeout, sanitizeMessage("probe canceled: "+parent.Err().Error(), node)
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
		return ErrorCodeTimeout, sanitizeMessage("delay request timed out: "+err.Error(), node)
	}
	return ErrorCodeControllerUnreachable, sanitizeMessage("controller unreachable: "+err.Error(), node)
}

// sanitizeMessage trims and truncates human-readable text, strips control
// characters and redacts URI userinfo plus known node credentials. It is the
// only path by which external text reaches Result.ErrorMessage.
func sanitizeMessage(message string, node *domain.Node) string {
	message = redact.Userinfo(strings.TrimSpace(message))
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
	message = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, message)
	message = strings.Join(strings.Fields(message), " ")
	const maxLen = 300
	if len(message) > maxLen {
		message = message[:maxLen] + "..."
	}
	return message
}

func redactValue(message, value string) string {
	if value == "" || len(value) < 3 {
		return message
	}
	return strings.ReplaceAll(message, value, "***")
}

// looksSensitive reports whether an extra key or value probably carries a
// credential. Extra values are free-form (plugin JSON, headers), so checking
// the value as well as the key avoids leaking plugin passwords in errors.
func looksSensitive(s string) bool {
	lower := strings.ToLower(s)
	for _, marker := range []string{"pass", "secret", "token", "uuid", "credential"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func elapsedMS(start time.Time) int {
	ms := time.Since(start).Milliseconds()
	if ms < 0 {
		return 0
	}
	return int(ms)
}
