// Package runtime owns the short-lived Mihomo process lifecycle shared by the
// probe and detection engines: private work directory, config write, process
// start, controller readiness, bounded output capture, graceful stop and
// cleanup. It knows nothing about tenants, nodes, credentials or storage.
package runtime

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	DefaultStartupTimeout = 15 * time.Second
	DefaultStopGrace      = 5 * time.Second
	DefaultLogLimit       = 8 << 10
	readinessPollInterval = 100 * time.Millisecond
)

// Config controls one engine process. Binary selects the kernel: the literal
// value "embedded" (or an empty value) re-executes the current binary in its
// `kernel` mode; any other value is treated as an external mihomo path.
// ControllerAddr and Secret, when set, are used for the readiness request.
type Config struct {
	Binary         string
	WorkDir        string // parent for the temp dir; default os.TempDir()
	TempPrefix     string // default "haomesh-engine-*"
	StartupTimeout time.Duration
	StopGrace      time.Duration
	LogLimit       int
	// Env replaces the child environment when non-nil. nil inherits the
	// parent process environment.
	Env            []string
	ControllerAddr string // loopback host:port
	Secret         string
	Client         *http.Client
}

// StartError carries the last bounded child output for callers that sanitize
// engine diagnostics before surfacing them.
type StartError struct {
	Message string
	Output  string
}

func (e *StartError) Error() string { return e.Message }

type process struct {
	cmd    *exec.Cmd
	done   chan struct{}
	output *Buffer

	mu      sync.Mutex
	waitErr error
}

type Process struct {
	cfg       Config
	workDir   string
	proc      *process
	secret    string
	ctrlURL   string
	closeOnce sync.Once
	closeErr  error
}

// Start writes config.yaml into a private temp directory, launches the binary
// and waits for the controller to answer /version. lifeCtx controls the child
// process (cancel kills it); readyCtx bounds only the readiness wait.
// EmbeddedKernel is the Binary value that selects the built-in kernel.
const EmbeddedKernel = "embedded"

// IsEmbeddedKernel reports whether bin selects the built-in kernel.
func IsEmbeddedKernel(bin string) bool {
	value := strings.ToLower(strings.TrimSpace(bin))
	return value == "" || value == EmbeddedKernel
}

func resolveBinary(bin string) (string, []string, error) {
	value := strings.ToLower(strings.TrimSpace(bin))
	if value == "" || value == EmbeddedKernel {
		exe, err := os.Executable()
		if err != nil {
			return "", nil, fmt.Errorf("resolve own executable: %w", err)
		}
		return exe, []string{"kernel"}, nil
	}
	if _, err := exec.LookPath(bin); err != nil {
		return "", nil, fmt.Errorf("engine binary %q: %w", bin, err)
	}
	return bin, nil, nil
}

func Start(lifeCtx, readyCtx context.Context, cfg Config, configData []byte) (*Process, error) {
	if len(configData) == 0 {
		return nil, errors.New("runtime: config is empty")
	}
	if lifeCtx == nil {
		lifeCtx = context.Background()
	}
	if readyCtx == nil {
		readyCtx = lifeCtx
	}
	if cfg.StartupTimeout <= 0 {
		cfg.StartupTimeout = DefaultStartupTimeout
	}
	if cfg.StopGrace <= 0 {
		cfg.StopGrace = DefaultStopGrace
	}
	if cfg.LogLimit <= 0 {
		cfg.LogLimit = DefaultLogLimit
	}
	if cfg.TempPrefix == "" {
		cfg.TempPrefix = "haomesh-engine-*"
	}
	parent := cfg.WorkDir
	if parent == "" {
		parent = os.TempDir()
	}
	binary, prefixArgs, err := resolveBinary(cfg.Binary)
	if err != nil {
		return nil, err
	}
	workDir, err := os.MkdirTemp(parent, cfg.TempPrefix)
	if err != nil {
		return nil, fmt.Errorf("create work dir: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(workDir)
		}
	}()

	configPath := filepath.Join(workDir, "config.yaml")
	if err := os.WriteFile(configPath, configData, 0o600); err != nil {
		return nil, fmt.Errorf("write config: %w", err)
	}

	args := append(append([]string{}, prefixArgs...), "-d", workDir, "-f", configPath)
	cmd := exec.CommandContext(lifeCtx, binary, args...)
	if cfg.Env != nil {
		cmd.Env = cfg.Env
	}
	output := NewBuffer(cfg.LogLimit)
	cmd.Stdout = output
	cmd.Stderr = output
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start engine: %w", err)
	}
	child := &process{cmd: cmd, done: make(chan struct{}), output: output}
	go func() {
		err := cmd.Wait()
		child.mu.Lock()
		child.waitErr = err
		child.mu.Unlock()
		close(child.done)
	}()

	p := &Process{
		cfg:     cfg,
		workDir: workDir,
		proc:    child,
		secret:  cfg.Secret,
	}
	if cfg.ControllerAddr != "" {
		p.ctrlURL = "http://" + cfg.ControllerAddr
	}
	if err := p.waitReady(readyCtx); err != nil {
		_ = p.Close()
		return nil, err
	}
	cleanup = false
	return p, nil
}

func (p *Process) waitReady(ctx context.Context) error {
	if p.ctrlURL == "" {
		return nil
	}
	deadline := time.Now().Add(p.cfg.StartupTimeout)
	for {
		select {
		case <-p.proc.done:
			return &StartError{
				Message: fmt.Sprintf("engine exited before the controller became ready: %v", p.proc.err()),
				Output:  p.proc.output.String(),
			}
		default:
		}
		if time.Now().After(deadline) {
			return &StartError{
				Message: fmt.Sprintf("controller did not become ready within %s", p.cfg.StartupTimeout),
				Output:  p.proc.output.String(),
			}
		}
		if p.get(ctx, "/version") == nil {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("startup canceled: %w", err)
		}
		time.Sleep(readinessPollInterval)
	}
}

func (p *Process) get(ctx context.Context, path string) error {
	reqCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, p.ctrlURL+path, nil)
	if err != nil {
		return err
	}
	p.Authorize(req)
	resp, err := p.client().Do(req)
	if err != nil {
		return err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("controller returned HTTP %d", resp.StatusCode)
	}
	return nil
}

// Authorize adds the controller bearer token when one was configured.
func (p *Process) Authorize(req *http.Request) {
	if p != nil && p.secret != "" {
		req.Header.Set("Authorization", "Bearer "+p.secret)
	}
}

// ControllerURL returns http://host:port, or "" when no controller was set.
func (p *Process) ControllerURL() string {
	if p == nil {
		return ""
	}
	return p.ctrlURL
}

func (p *Process) client() *http.Client {
	if p.cfg.Client != nil {
		return p.cfg.Client
	}
	return http.DefaultClient
}

// Done closes when the child process exits.
func (p *Process) Done() <-chan struct{} {
	if p == nil || p.proc == nil {
		closed := make(chan struct{})
		close(closed)
		return closed
	}
	return p.proc.done
}

// Err returns the child wait error after Done is closed.
func (p *Process) Err() error {
	if p == nil || p.proc == nil {
		return nil
	}
	return p.proc.err()
}

// Output returns the bounded and unsanitized tail of child stdout/stderr.
// Callers must sanitize it before logging or returning it.
func (p *Process) Output() string {
	if p == nil || p.proc == nil {
		return ""
	}
	return p.proc.output.String()
}

// Close stops the child, waits up to StopGrace, kills it if necessary and
// removes the private work directory. It is idempotent.
func (p *Process) Close() error {
	if p == nil {
		return nil
	}
	p.closeOnce.Do(func() {
		if p.proc != nil {
			_ = p.proc.cmd.Process.Signal(syscall.SIGTERM)
			select {
			case <-p.proc.done:
			case <-time.After(p.cfg.StopGrace):
				_ = p.proc.cmd.Process.Kill()
				<-p.proc.done
			}
		}
		if p.workDir != "" {
			p.closeErr = os.RemoveAll(p.workDir)
			p.workDir = ""
		}
	})
	return p.closeErr
}

func (p *process) err() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.waitErr
}

// Buffer keeps the last max bytes written by the child process.
type Buffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func NewBuffer(max int) *Buffer {
	if max <= 0 {
		max = DefaultLogLimit
	}
	return &Buffer{max: max}
}

func (b *Buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > b.max {
		b.buf = b.buf[len(b.buf)-b.max:]
	}
	return len(p), nil
}

func (b *Buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.Clone(string(b.buf))
}

// FreeLoopbackPort allocates a currently free loopback TCP port.
func FreeLoopbackPort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("unexpected listener address")
	}
	return addr.Port, nil
}

// RandomHex returns n random bytes hex-encoded without a trailing newline.
func RandomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// SafeEnv returns a minimal child environment for untrusted engine processes.
func SafeEnv() []string {
	allowed := []string{"PATH", "HOME", "TMPDIR", "TEMP", "TMP", "LANG", "LC_ALL", "TZ", "SystemRoot"}
	out := make([]string, 0, len(allowed))
	for _, key := range allowed {
		if value, ok := os.LookupEnv(key); ok {
			out = append(out, key+"="+value)
		}
	}
	return out
}
