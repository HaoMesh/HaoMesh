package ingest

import (
	"context"
	"errors"
	"log/slog"
	"math/rand"
	"sort"
	"sync"
	"time"

	"haomesh/internal/config"
	"haomesh/internal/notify"
	"haomesh/internal/tenancy"
)

// dueSource carries only the fields the scheduler needs to decide whether a
// source is due. It is produced by a SourceLister, allowing deterministic unit
// tests without a database.
type DueSource struct {
	ID                  string
	TenantID            string
	URL                 string
	Enabled             bool
	ScheduleDisabled    bool
	RefreshIntervalSec  int
	RefreshCron         string
	LastFetchAt         *time.Time
	LastSuccessAt       *time.Time
	ConsecutiveFailures int
}

// SourceLister lists enabled sources across tenants.
type SourceLister interface {
	ListEnabledSources(ctx context.Context) ([]DueSource, error)
}

// RefreshFunc performs one fetch. It is a function field so single-flight and
// batch limits can be unit tested without network I/O.
type RefreshFunc func(ctx context.Context, scope tenancy.Scope, sourceID string) error

// Scheduler scans due sources periodically. It keeps process-local single
// flight per (tenant,source); cross-process coordination remains a P7 concern.
type Scheduler struct {
	cfg      config.Config
	lister   SourceLister
	refresh  RefreshFunc
	logger   *slog.Logger
	notifier *notify.Notifier
	rng      func() float64

	inflightMu sync.Mutex
	inflight   map[string]bool
}

func NewScheduler(cfg config.Config, lister SourceLister, svc *Service, logger *slog.Logger, notifier *notify.Notifier) *Scheduler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Scheduler{
		cfg:    cfg,
		lister: lister,
		refresh: func(ctx context.Context, scope tenancy.Scope, sourceID string) error {
			_, err := svc.RefreshSourceScheduled(ctx, scope, sourceID)
			return err
		},
		logger:   logger,
		notifier: notifier,
		rng:      func() float64 { return rand.Float64() },
	}
}

// Run blocks until ctx is cancelled, running a pass immediately and then
// every SourceRefillIntervalSec.
func (s *Scheduler) Run(ctx context.Context) {
	interval := s.cfg.SourceRefillInterval
	if interval <= 0 {
		interval = time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	s.RunOnce(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.RunOnce(ctx)
		}
	}
}

// RunOnce scans all active tenants, computes due time in memory, applies the
// per-round batch cap and refreshes with bounded concurrency.
func (s *Scheduler) RunOnce(ctx context.Context) {
	all, err := s.lister.ListEnabledSources(ctx)
	if err != nil {
		s.logger.Error("list source refresh candidates", "error", err)
		return
	}
	now := time.Now()
	due := make([]DueSource, 0, len(all))
	for _, source := range all {
		if source.ScheduleDisabled {
			continue
		}
		if isSoftPaused(source.ConsecutiveFailures, source.LastSuccessAt, now) {
			s.logger.Warn("source soft-paused; scheduler skipped",
				"tenant_id", source.TenantID, "source_id", source.ID,
				"consecutive_failures", source.ConsecutiveFailures)
			continue
		}
		if !sourceDueWithCron(source.LastFetchAt, source.RefreshIntervalSec,
			source.ConsecutiveFailures, source.LastSuccessAt, now, s.rng(), source.RefreshCron) {
			continue
		}
		due = append(due, source)
	}
	// Stable order avoids starvation when the batch cap is reached.
	sort.SliceStable(due, func(i, j int) bool {
		if due[i].TenantID != due[j].TenantID {
			return due[i].TenantID < due[j].TenantID
		}
		return due[i].ID < due[j].ID
	})
	batch := s.cfg.SourceSchedulerBatch
	if batch <= 0 {
		batch = 50
	}
	if len(due) > batch {
		due = due[:batch]
	}
	concurrency := s.cfg.SourceSchedulerConcurrency
	if concurrency <= 0 {
		concurrency = 4
	}

	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for _, source := range due {
		source := source
		key := source.TenantID + ":" + source.ID
		s.inflightMu.Lock()
		if s.inflight == nil {
			s.inflight = make(map[string]bool)
		}
		if s.inflight[key] {
			s.inflightMu.Unlock()
			s.logger.Debug("source refresh already in flight; skipped", "tenant_id", source.TenantID, "source_id", source.ID)
			continue
		}
		s.inflight[key] = true
		s.inflightMu.Unlock()

		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				s.inflightMu.Lock()
				delete(s.inflight, key)
				s.inflightMu.Unlock()
			}()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			err := s.refresh(ctx, tenancy.Scope{TenantID: source.TenantID}, source.ID)
			if err == nil {
				return
			}
			if errors.Is(err, ErrSourceDisabled) || errors.Is(err, ErrRefreshCooldown) {
				return
			}
			s.logger.Error("scheduled source refresh failed",
				"tenant_id", source.TenantID, "source_id", source.ID, "error", err)
			if s.notifier != nil {
				s.notifier.Publish(ctx, notify.EventSourceRefreshFailed, source.ID,
					"scheduled source refresh failed")
			}
		}()
	}
	wg.Wait()
}
