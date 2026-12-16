package ingest

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"nodehub/internal/config"
	"nodehub/internal/store"
)

type stubLister struct {
	sources []DueSource
}

func (l stubLister) ListEnabledSources(context.Context) ([]DueSource, error) {
	return l.sources, nil
}

func dueFixture(n int) []DueSource {
	out := make([]DueSource, n)
	now := time.Now()
	for i := range out {
		out[i] = DueSource{
			ID:                  string(rune('a' + i)),
			TenantID:            "11111111-1111-1111-1111-111111111111",
			URL:                 "https://example.test/sub",
			Enabled:             true,
			RefreshIntervalSec:  300,
			LastFetchAt:         &now,
			ConsecutiveFailures: 0,
		}
		out[i].LastFetchAt = func() *time.Time { t := now.Add(-time.Hour); return &t }()
	}
	return out
}

func newTestScheduler(lister SourceLister, refresh RefreshFunc) *Scheduler {
	return &Scheduler{
		cfg: config.Config{
			SourceSchedulerBatch:       50,
			SourceSchedulerConcurrency: 4,
		},
		lister:   lister,
		refresh:  refresh,
		logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		rng:      func() float64 { return 0.5 },
		inflight: make(map[string]bool),
	}
}

func TestSchedulerBatchLimitAndConcurrency(t *testing.T) {
	var calls atomic.Int64
	var active atomic.Int64
	var maxActive atomic.Int64
	refresh := func(ctx context.Context, scope store.TenantScope, sourceID string) error {
		calls.Add(1)
		cur := active.Add(1)
		for {
			old := maxActive.Load()
			if cur <= old || maxActive.CompareAndSwap(old, cur) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
		active.Add(-1)
		return nil
	}
	s := newTestScheduler(stubLister{sources: dueFixture(120)}, refresh)
	s.cfg.SourceSchedulerBatch = 7
	s.cfg.SourceSchedulerConcurrency = 2
	s.RunOnce(context.Background())
	if got := calls.Load(); got != 7 {
		t.Fatalf("refresh calls = %d, want batch cap 7", got)
	}
	if got := maxActive.Load(); got > 2 {
		t.Fatalf("peak concurrency = %d, want <= 2", got)
	}
}

func TestSchedulerSingleFlight(t *testing.T) {
	var calls atomic.Int64
	release := make(chan struct{})
	started := make(chan struct{}, 2)
	var once sync.Once
	refresh := func(ctx context.Context, scope store.TenantScope, sourceID string) error {
		calls.Add(1)
		once.Do(func() { close(started) })
		<-release
		return nil
	}
	s := newTestScheduler(stubLister{sources: dueFixture(1)}, refresh)
	done := make(chan struct{})
	go func() {
		s.RunOnce(context.Background())
		close(done)
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("first refresh did not start")
	}
	// A second pass must skip the source already in flight.
	s.RunOnce(context.Background())
	if got := calls.Load(); got != 1 {
		t.Fatalf("refresh calls during in-flight pass = %d, want 1", got)
	}
	close(release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("first pass did not finish")
	}
}

func TestSchedulerSkipsSoftPausedSource(t *testing.T) {
	var calls atomic.Int64
	now := time.Now().Add(-48 * time.Hour)
	last := now
	sources := []DueSource{{
		ID:                  "paused",
		TenantID:            "11111111-1111-1111-1111-111111111111",
		URL:                 "https://example.test/sub",
		Enabled:             true,
		RefreshIntervalSec:  3600,
		LastFetchAt:         &now,
		LastSuccessAt:       &last,
		ConsecutiveFailures: SourcePauseFailures,
	}}
	s := newTestScheduler(stubLister{sources: sources}, func(context.Context, store.TenantScope, string) error {
		calls.Add(1)
		return nil
	})
	s.RunOnce(context.Background())
	if got := calls.Load(); got != 0 {
		t.Fatalf("soft-paused source was refreshed %d times", got)
	}
}

func TestSchedulerPublishesFailure(t *testing.T) {
	var calls atomic.Int64
	s := newTestScheduler(stubLister{sources: dueFixture(1)}, func(context.Context, store.TenantScope, string) error {
		calls.Add(1)
		return errors.New("fetch failed")
	})
	s.RunOnce(context.Background())
	if got := calls.Load(); got != 1 {
		t.Fatalf("refresh calls = %d, want 1", got)
	}
}

func TestSchedulerFailureBackoffEscalates(t *testing.T) {
	if failures := backoffExponent(0); failures != 0 {
		t.Fatalf("initial exponent = %d", failures)
	}
	if a, b := scheduledBackoff(300, 1), scheduledBackoff(300, 2); a >= b {
		t.Fatalf("backoff did not increase: %v -> %v", a, b)
	}
	if a, b := scheduledBackoff(300, 6), scheduledBackoff(300, 7); a >= b {
		t.Fatalf("backoff did not increase before cap: %v -> %v", a, b)
	}
	if got := scheduledBackoff(300, 20); got != 38400*time.Second {
		t.Fatalf("backoff cap = %v, want %v", got, 38400*time.Second)
	}
}
