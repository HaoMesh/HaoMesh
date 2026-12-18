// Package runtime supervises a single Mihomo gateway instance for one pool.
//
// This package owns process lifecycle only: it prepares a private work
// directory, writes a 0600 config, validates it with `mihomo -t`, starts the
// process, checks the external controller, and stops it with a grace period.
// Desired-state persistence and reconciliation across pools belong to the
// gateway daemon; this type has no database dependency.
//
// The rendered base config does not contain controller fields. Runner merges a
// loopback external controller and random bearer secret at launch time so
// persisted config versions stay portable and do not need to be rewritten for
// every runtime restart.
package runtime

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	DefaultStartupTimeout = 20 * time.Second
	DefaultStopGrace      = 8 * time.Second
	DefaultHealthInterval = 15 * time.Second
	maxOutput             = 8 << 10
)

// Config controls process launch. WorkDir is the parent directory for one
// private directory per pool. MihomoBin selects the kernel: the literal value
// "embedded" (or an empty value) re-executes the gateway binary in its
// `kernel` mode; any other value is treated as an external mihomo path.
type Config struct {
	MihomoBin      string
	WorkDir        string
	GeodataDir     string
	StartupTimeout time.Duration
	StopGrace      time.Duration
}

// StartOptions identifies one pool and its base Mihomo YAML.
type StartOptions struct {
	PoolID   string
	PoolName string
	BaseYAML []byte
}

// Process is one running Mihomo child. It is safe for concurrent Health/Stop
// calls but only one process per pool should own a given listen port.
type Process struct {
	workDir        string
	configPath     string
	geodataDir     string
	controllerAddr string
	controllerURL  string
	secret         string
	poolID         string
	poolName       string
	baseYAML       []byte
	startedAt      time.Time

	kernelMode bool

	cmd    *exec.Cmd
	done   chan struct{}
	output *boundedBuffer

	mu      sync.Mutex
	waitErr error
	stopped bool
}

// Start validates and launches one Mihomo process. Any error includes only
// sanitized engine output, never the rendered credentials.
func Start(ctx context.Context, cfg Config, opts StartOptions) (*Process, error) {
	if !isEmbeddedKernel(cfg.MihomoBin) && strings.TrimSpace(cfg.MihomoBin) == "" {
		return nil, errors.New("runtime: mihomo binary is required")
	}
	if strings.TrimSpace(opts.PoolID) == "" {
		return nil, errors.New("runtime: pool id is required")
	}
	if len(opts.BaseYAML) == 0 {
		return nil, errors.New("runtime: base config is empty")
	}
	if cfg.StartupTimeout <= 0 {
		cfg.StartupTimeout = DefaultStartupTimeout
	}
	if cfg.StopGrace <= 0 {
		cfg.StopGrace = DefaultStopGrace
	}
	if cfg.WorkDir == "" {
		cfg.WorkDir = os.TempDir()
	}
	if err := os.MkdirAll(cfg.WorkDir, 0o700); err != nil {
		return nil, fmt.Errorf("runtime: create work root: %w", err)
	}
	workDir, err := os.MkdirTemp(cfg.WorkDir, "pool-"+safeID(opts.PoolID)+"-*")
	if err != nil {
		return nil, fmt.Errorf("runtime: create pool work dir: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(workDir)
		}
	}()
	if err := prepareGeodata(workDir, cfg.GeodataDir, opts.BaseYAML); err != nil {
		return nil, err
	}

	controllerPort, err := freeLoopbackPort()
	if err != nil {
		return nil, fmt.Errorf("runtime: allocate controller port: %w", err)
	}
	controllerAddr := "127.0.0.1:" + fmt.Sprint(controllerPort)
	controllerURL := "http://" + controllerAddr
	secret, err := randomSecret()
	if err != nil {
		return nil, fmt.Errorf("runtime: generate controller secret: %w", err)
	}
	configData, err := MergeController(opts.BaseYAML, controllerAddr, secret)
	if err != nil {
		return nil, err
	}
	configPath := filepath.Join(workDir, "config.yaml")
	if err := os.WriteFile(configPath, configData, 0o600); err != nil {
		return nil, fmt.Errorf("runtime: write config: %w", err)
	}
	if err := preflight(ctx, cfg, workDir, configPath); err != nil {
		return nil, err
	}

	cmd, err := kernelCommand(ctx, cfg, workDir, configPath, false)
	if err != nil {
		return nil, err
	}
	cmd.Env = safeEnv()
	output := newBoundedBuffer(maxOutput)
	cmd.Stdout = output
	cmd.Stderr = output
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("runtime: start mihomo: %w", err)
	}
	p := &Process{
		workDir:        workDir,
		configPath:     configPath,
		geodataDir:     cfg.GeodataDir,
		controllerAddr: controllerAddr,
		controllerURL:  controllerURL,
		secret:         secret,
		poolID:         opts.PoolID,
		poolName:       opts.PoolName,
		baseYAML:       append([]byte(nil), opts.BaseYAML...),
		kernelMode:     isEmbeddedKernel(cfg.MihomoBin),
		startedAt:      time.Now().UTC(),
		cmd:            cmd,
		done:           make(chan struct{}),
		output:         output,
	}
	go func() {
		err := cmd.Wait()
		p.mu.Lock()
		p.waitErr = err
		p.mu.Unlock()
		close(p.done)
	}()

	if err := p.waitReady(ctx, cfg.StartupTimeout); err != nil {
		_ = p.Stop(cfg.StopGrace)
		return nil, err
	}
	if err := p.checkConfigLoaded(ctx); err != nil {
		_ = p.Stop(cfg.StopGrace)
		return nil, err
	}
	cleanup = false
	return p, nil
}

// MergeController adds runtime-only controller and hardening fields to a base
// Mihomo document. The base document is not persisted with these fields.
func MergeController(base []byte, controllerURL, secret string) ([]byte, error) {
	if strings.TrimSpace(controllerURL) == "" {
		return nil, errors.New("runtime: controller address is required")
	}
	if strings.TrimSpace(secret) == "" {
		return nil, errors.New("runtime: controller secret is required")
	}
	var doc map[string]any
	if err := yaml.Unmarshal(base, &doc); err != nil {
		return nil, fmt.Errorf("runtime: parse base config: %w", err)
	}
	if doc == nil {
		return nil, errors.New("runtime: base config must be a YAML mapping")
	}
	doc["external-controller"] = controllerURL
	doc["secret"] = secret
	// The gateway mounts GeoSite.dat/GeoIP.dat, not Country.mmdb.
	doc["geodata-mode"] = true
	doc["geo-auto-update"] = false
	data, err := yaml.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("runtime: marshal runtime config: %w", err)
	}
	return data, nil
}

func preflight(ctx context.Context, cfg Config, workDir, configPath string) error {
	runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd, err := kernelCommand(runCtx, cfg, workDir, configPath, true)
	if err != nil {
		return err
	}
	cmd.Env = safeEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		tail := sanitizeTail(out)
		if tail != "" {
			return fmt.Errorf("runtime: mihomo preflight failed: %w: %s", err, tail)
		}
		return fmt.Errorf("runtime: mihomo preflight failed: %w", err)
	}
	return nil
}

// Preflight validates a base config with `mihomo -t` without starting a
// process. It uses a temporary private directory and never persists the
// controller secret. It is safe to call before replacing a running instance.
func Preflight(ctx context.Context, cfg Config, baseYAML []byte) error {
	if !isEmbeddedKernel(cfg.MihomoBin) && strings.TrimSpace(cfg.MihomoBin) == "" {
		return errors.New("runtime: mihomo binary is required")
	}
	if len(baseYAML) == 0 {
		return errors.New("runtime: base config is empty")
	}
	parent := cfg.WorkDir
	if parent == "" {
		parent = os.TempDir()
	}
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return fmt.Errorf("runtime: create work root: %w", err)
	}
	workDir, err := os.MkdirTemp(parent, "preflight-*")
	if err != nil {
		return fmt.Errorf("runtime: create preflight dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(workDir) }()
	if err := prepareGeodata(workDir, cfg.GeodataDir, baseYAML); err != nil {
		return err
	}
	configData, err := MergeController(baseYAML, "127.0.0.1:1", "preflight")
	if err != nil {
		return err
	}
	configPath := filepath.Join(workDir, "config.yaml")
	if err := os.WriteFile(configPath, configData, 0o600); err != nil {
		return fmt.Errorf("runtime: write preflight config: %w", err)
	}
	return preflight(ctx, cfg, workDir, configPath)
}

func (p *Process) waitReady(ctx context.Context, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		select {
		case <-p.done:
			return fmt.Errorf("runtime: mihomo exited before controller became ready: %v%s", p.err(), p.output.tail())
		default:
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("runtime: controller did not become ready within %s%s", timeout, p.output.tail())
		}
		if err := p.get(ctx, "/version"); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("runtime: startup canceled: %w", ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (p *Process) checkConfigLoaded(ctx context.Context) error {
	if err := p.get(ctx, "/configs"); err != nil {
		return fmt.Errorf("runtime: controller config check failed: %w", err)
	}
	if strings.TrimSpace(p.poolName) != "" {
		if err := p.get(ctx, "/proxies/"+url.PathEscape(p.poolName)); err != nil {
			return fmt.Errorf("runtime: controller pool group check failed: %w", err)
		}
	}
	return nil
}

func (p *Process) get(ctx context.Context, path string) error {
	reqCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, p.controllerURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+p.secret)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("controller returned HTTP %d", resp.StatusCode)
	}
	return nil
}

// Connection is one active Mihomo connection from the external controller.
// Upload/download are cumulative for the connection's lifetime.
type Connection struct {
	ID       string `json:"id"`
	Upload   int64  `json:"upload"`
	Download int64  `json:"download"`
	Start    string `json:"start"`
	Metadata struct {
		InboundUser string `json:"inboundUser"`
		InboundName string `json:"inboundName"`
	} `json:"metadata"`
}

type connectionsResponse struct {
	Connections []Connection `json:"connections"`
}

// Connections reads the controller's active-connection snapshot. The controller
// is loopback-only and authenticated with the process secret.
func (p *Process) Connections(ctx context.Context) ([]Connection, error) {
	if p == nil {
		return nil, errors.New("runtime: nil process")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, p.controllerURL+"/connections", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.secret)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("runtime: read connections: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("runtime: connections returned HTTP %d", resp.StatusCode)
	}
	var out connectionsResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("runtime: decode connections: %w", err)
	}
	return out.Connections, nil
}

// CloseConnection asks the controller to terminate one connection.
func (p *Process) CloseConnection(ctx context.Context, id string) error {
	if p == nil || id == "" {
		return errors.New("runtime: connection id is required")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodDelete,
		p.controllerURL+"/connections/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+p.secret)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("runtime: close connection: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("runtime: close connection returned HTTP %d", resp.StatusCode)
	}
	return nil
}

// Delay asks the controller to probe a proxy or group through the chain and
// returns its latency in milliseconds. It is used by active chain checks.
func (p *Process) Delay(ctx context.Context, proxyName, testURL string, timeout time.Duration) (int, error) {
	if p == nil || strings.TrimSpace(proxyName) == "" {
		return 0, errors.New("runtime: proxy name is required")
	}
	if strings.TrimSpace(testURL) == "" {
		return 0, errors.New("runtime: test URL is required")
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout+5*time.Second)
	defer cancel()
	endpoint := p.controllerURL + "/proxies/" + url.PathEscape(proxyName) + "/delay?url=" +
		url.QueryEscape(testURL) + "&timeout=" + fmt.Sprint(timeout.Milliseconds())

	// Mihomo answers 503 while a freshly started proxy provider is still
	// initializing. Retry briefly; a genuinely unreachable proxy keeps
	// returning 503 and the last error is surfaced.
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-time.After(time.Duration(attempt) * 200 * time.Millisecond):
			}
		}
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
		if err != nil {
			return 0, err
		}
		req.Header.Set("Authorization", "Bearer "+p.secret)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, fmt.Errorf("runtime: delay request: %w", err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("runtime: delay returned HTTP %d: %s", resp.StatusCode, sanitizeTail(body))
			if resp.StatusCode == http.StatusServiceUnavailable {
				continue
			}
			return 0, lastErr
		}
		var result struct {
			Delay int `json:"delay"`
		}
		if err := json.Unmarshal(body, &result); err != nil {
			return 0, fmt.Errorf("runtime: decode delay: %w", err)
		}
		if result.Delay <= 0 {
			return 0, errors.New("runtime: delay returned no positive latency")
		}
		return result.Delay, nil
	}
	return 0, lastErr
}

// Health verifies the child is alive and the controller responds.
func (p *Process) Health(ctx context.Context) error {
	if p == nil {
		return errors.New("runtime: nil process")
	}
	select {
	case <-p.done:
		return fmt.Errorf("runtime: mihomo exited: %v%s", p.err(), p.output.tail())
	default:
	}
	return p.get(ctx, "/version")
}

// Reload validates newBase, atomically replaces the process config file and
// asks Mihomo's external controller to reload it. On a failed reload it
// restores the previous file and attempts to reload that, returning the error.
// The listener process stays alive; this avoids the stop/start gap.
func (p *Process) Reload(ctx context.Context, newBase []byte) error {
	if p == nil {
		return errors.New("runtime: nil process")
	}
	if len(newBase) == 0 {
		return errors.New("runtime: base config is empty")
	}
	preflightBin := p.binaryPath()
	if p.kernelMode {
		preflightBin = EmbeddedKernel
	}
	if err := Preflight(ctx, Config{MihomoBin: preflightBin, WorkDir: p.workDir, GeodataDir: p.geodataDir}, newBase); err != nil {
		return err
	}
	newData, err := MergeController(newBase, p.controllerAddr, p.secret)
	if err != nil {
		return err
	}
	oldData, err := os.ReadFile(p.configPath)
	if err != nil {
		return fmt.Errorf("runtime: read current config: %w", err)
	}
	if err := writeAtomic(p.configPath, newData); err != nil {
		return err
	}
	if err := p.putConfigs(ctx); err != nil {
		if restoreErr := p.restoreConfig(ctx, oldData); restoreErr != nil {
			return fmt.Errorf("%w (restore failed: %v)", err, restoreErr)
		}
		return err
	}
	if err := p.checkConfigLoaded(ctx); err != nil {
		if restoreErr := p.restoreConfig(ctx, oldData); restoreErr != nil {
			return fmt.Errorf("%w (restore failed: %v)", err, restoreErr)
		}
		return err
	}
	p.mu.Lock()
	p.baseYAML = append([]byte(nil), newBase...)
	p.mu.Unlock()
	return nil
}

// EmbeddedKernel is the MihomoBin value that selects the built-in kernel.
const EmbeddedKernel = "embedded"

func isEmbeddedKernel(bin string) bool {
	value := strings.ToLower(strings.TrimSpace(bin))
	return value == "" || value == EmbeddedKernel
}

// kernelCommand builds the exec.Cmd for either the embedded kernel (the
// gateway binary re-executed with the `kernel` subcommand) or an external
// mihomo binary, preserving the mihomo CLI flags used by preflight.
func kernelCommand(ctx context.Context, cfg Config, workDir, configPath string, test bool) (*exec.Cmd, error) {
	args := make([]string, 0, 6)
	if test {
		args = append(args, "-t")
	}
	if isEmbeddedKernel(cfg.MihomoBin) {
		exe, err := os.Executable()
		if err != nil {
			return nil, fmt.Errorf("runtime: resolve own executable: %w", err)
		}
		args = append([]string{"kernel"}, args...)
		args = append(args, "-d", workDir, "-f", configPath)
		return exec.CommandContext(ctx, exe, args...), nil
	}
	args = append(args, "-d", workDir, "-f", configPath)
	return exec.CommandContext(ctx, cfg.MihomoBin, args...), nil
}

func (p *Process) binaryPath() string {
	// MihomoBin is not stored on Process; the process executable path is the
	// exact binary that was launched.
	if p != nil && p.cmd != nil {
		return p.cmd.Path
	}
	return ""
}

func (p *Process) restoreConfig(ctx context.Context, data []byte) error {
	if err := writeAtomic(p.configPath, data); err != nil {
		return err
	}
	return p.putConfigs(ctx)
}

func (p *Process) putConfigs(ctx context.Context) error {
	body, err := json.Marshal(map[string]string{"path": p.configPath})
	if err != nil {
		return err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPut, p.controllerURL+"/configs?force=true", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("runtime: build reload request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+p.secret)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("runtime: reload controller: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("runtime: controller reload returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func writeAtomic(path string, data []byte) error {
	tmp := path + ".next"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("runtime: write next config: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("runtime: activate next config: %w", err)
	}
	return nil
}

// Stop terminates the child: SIGTERM, wait for StopGrace, then kill. It is
// idempotent and removes the pool work directory.
func (p *Process) Stop(grace time.Duration) error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return nil
	}
	p.stopped = true
	p.mu.Unlock()

	_ = p.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-p.done:
	case <-time.After(grace):
		_ = p.cmd.Process.Kill()
		select {
		case <-p.done:
		case <-time.After(5 * time.Second):
		}
	}
	err := p.err()
	_ = os.RemoveAll(p.workDir)
	return err
}

// PID returns the OS process id, or 0 if it has exited.
func (p *Process) PID() int {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

func (p *Process) err() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.waitErr
}

func freeLoopbackPort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func randomSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// safeEnv prevents the engine child from inheriting control-plane secrets such
// as DATABASE_URL and NODE_SECRET_KEY. Mihomo only needs basic process
// environment values (PATH/HOME/temp/locale) to run.
func safeEnv() []string {
	allowed := []string{"PATH", "HOME", "TMPDIR", "TEMP", "TMP", "LANG", "LC_ALL", "TZ", "SystemRoot"}
	out := make([]string, 0, len(allowed))
	for _, key := range allowed {
		if value, ok := os.LookupEnv(key); ok {
			out = append(out, key+"="+value)
		}
	}
	return out
}

func safeID(id string) string {
	id = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, id)
	if id == "" {
		return "pool"
	}
	if len(id) > 40 {
		return id[:40]
	}
	return id
}

func sanitizeTail(out []byte) string {
	s := strings.TrimSpace(string(out))
	if len(s) > 1024 {
		s = s[len(s)-1024:]
	}
	s = strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
	return s
}

type boundedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func newBoundedBuffer(max int) *boundedBuffer {
	if max <= 0 {
		max = 8 << 10
	}
	return &boundedBuffer{max: max}
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	if len(p) >= b.max {
		b.buf.Reset()
		_, _ = b.buf.Write(p[len(p)-b.max:])
		return n, nil
	}
	if b.buf.Len()+len(p) > b.max {
		data := b.buf.Bytes()
		keep := b.max - len(p)
		if keep < 0 {
			keep = 0
		}
		b.buf.Reset()
		_, _ = b.buf.Write(data[len(data)-keep:])
	}
	_, _ = b.buf.Write(p)
	return n, nil
}

func (b *boundedBuffer) tail() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := strings.TrimSpace(b.buf.String())
	if s == "" {
		return ""
	}
	return ": " + s
}
