// Package runtime also contains the reconciler that turns desired state from
// the control plane into supervised Mihomo processes.
package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"nodehub/internal/notify"
	"nodehub/internal/secret"
	"nodehub/internal/tenancy"
)

// Manager reconciles runtime_bindings into per-pool Mihomo processes. It is
// designed for one gateway process; a second concurrent gateway would compete
// for the same pool listen ports. Multi-instance leasing belongs to P7.
type Manager struct {
	cfg      Config
	state    Store
	box      *secret.Box
	logger   *slog.Logger
	notifier *notify.Notifier

	mu      sync.Mutex
	running map[string]*instance
	health  map[string]time.Time
}

type instance struct {
	key       string
	bindingID string
	versionID string
	poolID    string
	process   *Process
	base      []byte
	pool      Pool
	usage     *UsageTracker
	totals    map[string]int64
	usageDay  string
}

// NewManager builds a reconciler with the same NODE_SECRET_KEY used by ingest,
// pools and shares. An empty/invalid key fails before the daemon starts.
// Webhook delivery is configured independently through WEBHOOK_* variables;
// when unset it is completely disabled.
func NewManager(cfg Config, box *secret.Box, state Store, logger *slog.Logger) (*Manager, error) {
	if state == nil {
		return nil, errors.New("runtime: state store is required")
	}
	if box == nil {
		return nil, errors.New("runtime: config secret box is required")
	}
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.StartupTimeout <= 0 {
		cfg.StartupTimeout = DefaultStartupTimeout
	}
	if cfg.StopGrace <= 0 {
		cfg.StopGrace = DefaultStopGrace
	}
	return &Manager{
		cfg:      cfg,
		state:    state,
		box:      box,
		logger:   logger,
		notifier: notify.New(notify.Config{}, logger),
		running:  make(map[string]*instance),
		health:   make(map[string]time.Time),
	}, nil
}

// SetNotifier replaces the event sink. Passing nil restores a no-op sink.
func (m *Manager) SetNotifier(n *notify.Notifier) {
	if n == nil {
		n = notify.New(notify.Config{}, m.logger)
	}
	m.notifier = n
}

// Run reconciles immediately and then on the configured poll interval until
// ctx is canceled.
func (m *Manager) Run(ctx context.Context, poll time.Duration) error {
	if poll <= 0 {
		poll = 2 * time.Second
	}
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	for {
		if err := m.Reconcile(ctx); err != nil && !errors.Is(err, context.Canceled) {
			m.logger.Error("gateway reconcile", "error", err)
		}
		if err := m.pollUsage(ctx); err != nil && !errors.Is(err, context.Canceled) {
			m.logger.Error("gateway usage poll", "error", err)
		}
		select {
		case <-ctx.Done():
			m.Close()
			return nil
		case <-ticker.C:
		}
	}
}

// RunOnce is useful for smoke tests and a cron-style deployment.
func (m *Manager) RunOnce(ctx context.Context) error {
	return m.Reconcile(ctx)
}

// Reconcile loads pending/active bindings and applies them. It intentionally
// scans active bindings too, so a restart of the gateway process restores
// running gateways from the last active config version.
func (m *Manager) Reconcile(ctx context.Context) error {
	repo := m.state
	bindings, err := repo.ListRuntimeBindingsForReconcile(ctx)
	if err != nil {
		return fmt.Errorf("runtime: list bindings: %w", err)
	}
	for _, b := range bindings {
		if err := m.reconcileBinding(ctx, repo, b); err != nil {
			m.logger.Error("gateway binding", "binding_id", b.ID, "pool_id", b.ResourceID, "error", err)
			m.notifier.Publish(ctx, notify.EventGatewayError, b.ResourceID,
				"binding reconcile failed: "+truncateError(err.Error()))
		}
	}
	m.reapMissing(ctx, bindings)
	return nil
}

func (m *Manager) reconcileBinding(ctx context.Context, repo Store, b Binding) error {
	if b.ResourceType != ResourceTypePool {
		return nil
	}
	scope := tenancy.Scope{TenantID: b.TenantID}
	key := bindingKey(b.TenantID, b.ResourceType, b.ResourceID)

	if b.Status == StatusPending {
		if b.DesiredAction == ActionStop {
			m.stop(key)
			return repo.MarkRuntimeStopped(ctx, b.ID)
		}
		return m.applyBinding(ctx, repo, b, key, scope)
	}

	// Active binding: restore it if this gateway process has no live child.
	m.mu.Lock()
	inst := m.running[key]
	last := m.health[key]
	m.mu.Unlock()
	if inst != nil {
		if err := inst.process.Health(ctx); err != nil {
			m.logger.Warn("gateway process unhealthy; restarting", "pool_id", b.ResourceID, "error", err)
			m.stop(key)
		} else {
			if time.Since(last) >= 30*time.Second {
				if err := repo.MarkRuntimeHealth(ctx, b.ID); err == nil {
					m.mu.Lock()
					m.health[key] = time.Now()
					m.mu.Unlock()
				}
			}
			return nil
		}
	}
	return m.applyBinding(ctx, repo, b, key, scope)
}

func (m *Manager) applyBinding(ctx context.Context, repo Store, b Binding, key string, scope tenancy.Scope) error {
	if b.ConfigVersionID == "" {
		return fmt.Errorf("runtime: binding %s has no target config version", b.ID)
	}
	pool, err := m.state.GetPool(ctx, scope, b.ResourceID)
	if err != nil {
		_ = repo.MarkRuntimeError(ctx, b.ID, "pool not found")
		return fmt.Errorf("runtime: load pool: %w", err)
	}
	if !pool.Enabled {
		m.stop(key)
		if err := repo.MarkRuntimeStopped(ctx, b.ID); err != nil {
			return err
		}
		return nil
	}

	cv, err := repo.GetConfigVersion(ctx, scope, b.ConfigVersionID)
	if err != nil {
		_ = repo.MarkRuntimeError(ctx, b.ID, "config version not found")
		return fmt.Errorf("runtime: load config version: %w", err)
	}
	plaintext, err := m.box.Open(cv.ContentCiphertext, cv.ContentNonce,
		secret.ConfigVersionAssociatedData(cv.TenantID, cv.ID), cv.KeyVersion)
	if err != nil {
		_ = repo.MarkRuntimeError(ctx, b.ID, "config decrypt failed")
		return fmt.Errorf("runtime: decrypt config version: %w", err)
	}
	sum := sha256.Sum256(plaintext)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), cv.Checksum) {
		_ = repo.MarkRuntimeError(ctx, b.ID, "config checksum mismatch")
		return errors.New("runtime: config checksum mismatch")
	}

	if err := Preflight(ctx, m.cfg, plaintext); err != nil {
		_ = repo.MarkRuntimeError(ctx, b.ID, truncateError(err.Error()))
		return err
	}

	// Stop only after preflight succeeds. Prefer a controller reload so the
	// listener stays up; fall back to the same-port controlled restart.
	m.mu.Lock()
	previous := m.running[key]
	m.mu.Unlock()
	if previous != nil {
		if err := previous.process.Reload(ctx, plaintext); err == nil {
			runtimeID := fmt.Sprintf("mihomo:%d", previous.process.PID())
			if err := repo.MarkRuntimeActive(ctx, b.ID, runtimeID, cv.ID); err != nil {
				_ = repo.MarkRuntimeError(ctx, b.ID, "runtime activation failed")
				return fmt.Errorf("runtime: activate binding after reload: %w", err)
			}
			m.mu.Lock()
			refreshInstanceAfterReload(previous, b.ID, cv.ID, pool, plaintext)
			m.running[key] = previous
			m.health[key] = time.Now()
			m.mu.Unlock()
			m.logger.Info("gateway runtime reloaded", "pool_id", pool.ID, "version", cv.Version, "runtime_id", runtimeID)
			m.notifier.Publish(ctx, notify.EventGatewayActive, pool.ID, "runtime reloaded for version "+strconv.Itoa(cv.Version))
			return nil
		} else {
			m.logger.Warn("gateway reload failed; restarting", "pool_id", pool.ID, "error", err)
		}
	}
	m.stop(key)
	m.mu.Lock()
	delete(m.running, key)
	m.mu.Unlock()

	started, err := Start(ctx, m.cfg, StartOptions{
		PoolID:   pool.ID,
		PoolName: pool.Name,
		BaseYAML: plaintext,
	})
	if err != nil {
		_ = repo.MarkRuntimeError(ctx, b.ID, truncateError(err.Error()))
		m.restorePrevious(ctx, repo, b, key, pool, previous, err)
		return err
	}
	runtimeID := fmt.Sprintf("mihomo:%d", started.PID())
	if err := repo.MarkRuntimeActive(ctx, b.ID, runtimeID, cv.ID); err != nil {
		_ = started.Stop(m.cfg.StopGrace)
		_ = repo.MarkRuntimeError(ctx, b.ID, "runtime activation failed")
		return fmt.Errorf("runtime: activate binding: %w", err)
	}
	m.mu.Lock()
	m.running[key] = &instance{
		key:       key,
		bindingID: b.ID,
		versionID: cv.ID,
		poolID:    pool.ID,
		process:   started,
		base:      plaintext,
		pool:      pool,
		usage:     NewUsageTracker(),
		totals:    m.loadUsageTotals(ctx, scope, pool.ID),
		usageDay:  time.Now().UTC().Format("2006-01-02"),
	}
	m.health[key] = time.Now()
	m.mu.Unlock()
	m.logger.Info("gateway runtime active", "pool_id", pool.ID, "version", cv.Version, "runtime_id", runtimeID)
	m.notifier.Publish(ctx, notify.EventGatewayActive, pool.ID, "runtime active for version "+strconv.Itoa(cv.Version))
	return nil
}

func (m *Manager) loadUsageTotals(ctx context.Context, scope tenancy.Scope, poolID string) map[string]int64 {
	totals := make(map[string]int64)
	rows, err := m.state.GetUsageToday(ctx, scope, poolID)
	if err != nil {
		m.logger.Warn("gateway usage load failed", "pool_id", poolID, "error", err)
		return totals
	}
	for _, row := range rows {
		totals[row.Username] = row.TotalBytes()
	}
	return totals
}

// pollUsage reads active connections from each controller, records byte deltas,
// closes connections that exceed the configured approximate rate, and stops a
// pool listener when its daily quota is exhausted.
func (m *Manager) pollUsage(ctx context.Context) error {
	m.mu.Lock()
	instances := make([]*instance, 0, len(m.running))
	for _, inst := range m.running {
		instances = append(instances, inst)
	}
	m.mu.Unlock()
	if len(instances) == 0 {
		return nil
	}
	for _, inst := range instances {
		conns, err := inst.process.Connections(ctx)
		if err != nil {
			m.logger.Warn("gateway connections read failed", "pool_id", inst.poolID, "error", err)
			continue
		}
		day := time.Now().UTC().Format("2006-01-02")
		if inst.usageDay != day {
			inst.usage = NewUsageTracker()
			inst.totals = make(map[string]int64)
			inst.usageDay = day
		}
		deltas, rateViolations, closed := inst.usage.Observe(conns, inst.pool.RateLimitBPS)
		scope := tenancy.Scope{TenantID: inst.pool.TenantID}
		now := time.Now()
		for _, c := range conns {
			username := strings.TrimSpace(c.Metadata.InboundUser)
			if username == "" {
				username = "unknown"
			}
			var started *time.Time
			if c.Start != "" {
				if t, err := time.Parse(time.RFC3339, c.Start); err == nil {
					started = &t
				}
			}
			if err := m.state.UpsertConnection(ctx, scope, inst.poolID, ConnectionInput{
				ConnectionID: c.ID, Username: username, StartedAt: started,
				UploadBytes: c.Upload, DownloadBytes: c.Download, LastSeenAt: now,
			}); err != nil {
				m.logger.Warn("gateway connection log failed", "pool_id", inst.poolID, "error", err)
			}
		}
		for _, c := range closed {
			if err := m.state.CloseConnection(ctx, scope, inst.poolID, c.ID, c.Upload, c.Download, now); err != nil {
				m.logger.Warn("gateway connection close log failed", "pool_id", inst.poolID, "error", err)
			}
		}
		for _, delta := range deltas {
			if err := m.state.AddUsage(ctx, scope, inst.poolID, delta.Username,
				delta.UploadBytes, delta.DownloadBytes, delta.NewConnections); err != nil {
				m.logger.Warn("gateway usage write failed", "pool_id", inst.poolID, "error", err)
			}
			inst.totals[delta.Username] += delta.UploadBytes + delta.DownloadBytes
		}
		for _, id := range rateViolations {
			if err := inst.process.CloseConnection(ctx, id); err != nil {
				m.logger.Warn("gateway rate close failed", "pool_id", inst.poolID, "error", err)
			} else {
				m.logger.Warn("gateway rate limit closed connection", "pool_id", inst.poolID, "connection_id", id)
			}
		}
		if inst.pool.DailyQuotaBytes <= 0 {
			continue
		}
		for username, total := range inst.totals {
			if total < inst.pool.DailyQuotaBytes {
				continue
			}
			for _, c := range conns {
				if strings.TrimSpace(c.Metadata.InboundUser) == username {
					_ = inst.process.CloseConnection(ctx, c.ID)
					_ = m.state.CloseConnection(ctx, scope, inst.poolID, c.ID, c.Upload, c.Download, now)
				}
			}
			m.stop(inst.key)
			if err := m.state.MarkRuntimeQuotaExceeded(ctx, inst.bindingID,
				"daily quota exceeded for "+username); err != nil {
				m.logger.Warn("gateway quota mark failed", "pool_id", inst.poolID, "error", err)
			}
			m.notifier.Publish(ctx, notify.EventGatewayQuotaExceeded, inst.poolID,
				"daily quota exceeded for "+username)
			m.logger.Warn("gateway daily quota exhausted", "pool_id", inst.poolID, "username", username)
			break
		}
	}
	return nil
}

// restorePrevious restarts the last known-good instance after a failed apply.
// It keeps the gateway available while reporting the failed desired version as
// an error; the operator can retry or roll back explicitly.
func (m *Manager) restorePrevious(ctx context.Context, repo Store, b Binding, key string, pool Pool, previous *instance, cause error) {
	if previous == nil || previous.versionID == "" || len(previous.base) == 0 {
		return
	}
	restored, err := Start(ctx, m.cfg, StartOptions{
		PoolID:   pool.ID,
		PoolName: pool.Name,
		BaseYAML: previous.base,
	})
	if err != nil {
		m.logger.Error("gateway previous version restore failed", "pool_id", pool.ID, "error", err)
		return
	}
	runtimeID := fmt.Sprintf("mihomo:%d", restored.PID())
	if err := repo.MarkRuntimeActive(ctx, b.ID, runtimeID, previous.versionID); err != nil {
		_ = restored.Stop(m.cfg.StopGrace)
		m.logger.Error("gateway previous version activate failed", "pool_id", pool.ID, "error", err)
		return
	}
	m.mu.Lock()
	m.running[key] = &instance{
		key:       key,
		bindingID: b.ID,
		versionID: previous.versionID,
		poolID:    pool.ID,
		process:   restored,
		base:      previous.base,
		pool:      previous.pool,
		usage:     NewUsageTracker(),
		totals:    previous.totals,
		usageDay:  previous.usageDay,
	}
	m.health[key] = time.Now()
	m.mu.Unlock()
	m.logger.Warn("gateway restored previous version", "pool_id", pool.ID, "version_id", previous.versionID,
		"failed_apply", truncateError(cause.Error()))
}

func (m *Manager) reapMissing(ctx context.Context, bindings []Binding) {
	seen := make(map[string]struct{}, len(bindings))
	for _, b := range bindings {
		seen[bindingKey(b.TenantID, b.ResourceType, b.ResourceID)] = struct{}{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, inst := range m.running {
		if _, ok := seen[key]; ok {
			continue
		}
		_ = inst.process.Stop(m.cfg.StopGrace)
		delete(m.running, key)
		delete(m.health, key)
	}
}

func (m *Manager) stop(key string) {
	m.mu.Lock()
	inst := m.running[key]
	delete(m.running, key)
	delete(m.health, key)
	m.mu.Unlock()
	if inst != nil {
		_ = inst.process.Stop(m.cfg.StopGrace)
	}
}

// Close stops every child process. It is safe to call multiple times.
func (m *Manager) Close() {
	m.mu.Lock()
	instances := make([]*instance, 0, len(m.running))
	for _, inst := range m.running {
		instances = append(instances, inst)
	}
	m.running = make(map[string]*instance)
	m.health = make(map[string]time.Time)
	m.mu.Unlock()
	for _, inst := range instances {
		_ = inst.process.Stop(m.cfg.StopGrace)
	}
}

func refreshInstanceAfterReload(inst *instance, bindingID, versionID string, pool Pool, plaintext []byte) {
	inst.bindingID = bindingID
	inst.versionID = versionID
	inst.poolID = pool.ID
	inst.pool = pool
	inst.base = append([]byte(nil), plaintext...)
}

func bindingKey(tenantID, resourceType, resourceID string) string {
	return tenantID + "|" + resourceType + "|" + resourceID
}

func truncateError(s string) string {
	s = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(s))
	if len(s) > 1024 {
		return s[:1024]
	}
	return s
}
