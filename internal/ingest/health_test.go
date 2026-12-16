package ingest

import (
	"math/rand"
	"testing"
	"time"
)

func TestEffectiveInterval(t *testing.T) {
	cases := []struct {
		sec  int
		want time.Duration
	}{
		{sec: 0, want: SourceMinInterval},
		{sec: 60, want: SourceMinInterval},
		{sec: 300, want: SourceMinInterval},
		{sec: 301, want: 301 * time.Second},
		{sec: 3600, want: time.Hour},
	}
	for _, tc := range cases {
		if got := effectiveInterval(tc.sec); got != tc.want {
			t.Errorf("effectiveInterval(%d) = %v, want %v", tc.sec, got, tc.want)
		}
	}
}

func TestBackoffExponentAndSchedule(t *testing.T) {
	cases := []struct {
		failures int
		exp      int
		backoff  time.Duration
	}{
		{failures: 0, exp: 0, backoff: SourceMinInterval},
		{failures: 1, exp: 1, backoff: 2 * SourceMinInterval},
		{failures: 5, exp: 5, backoff: 32 * SourceMinInterval},
		{failures: 7, exp: 7, backoff: 38400 * time.Second},
		{failures: 10, exp: 7, backoff: 38400 * time.Second},
		{failures: 100, exp: 7, backoff: 38400 * time.Second},
	}
	for _, tc := range cases {
		if got := backoffExponent(tc.failures); got != tc.exp {
			t.Errorf("backoffExponent(%d) = %d, want %d", tc.failures, got, tc.exp)
		}
		if got := scheduledBackoff(300, tc.failures); got != tc.backoff {
			t.Errorf("scheduledBackoff(300,%d) = %v, want %v", tc.failures, got, tc.backoff)
		}
	}
	if got := scheduledBackoff(3600, 6); got != SourceMaxBackoff {
		t.Errorf("scheduledBackoff(3600,6) = %v, want 24h", got)
	}
}

func TestJitterBounds(t *testing.T) {
	d := time.Hour
	cases := []struct {
		rng  float64
		want time.Duration
	}{
		{rng: 0, want: 54 * time.Minute},
		{rng: 0.5, want: time.Hour},
		{rng: 0.999999, want: 66*time.Minute - 720*time.Microsecond},
		{rng: -1, want: 54 * time.Minute},
		{rng: 2, want: 66*time.Minute - 720*time.Microsecond},
	}
	for _, tc := range cases {
		got := jitter(d, tc.rng)
		if got < 54*time.Minute || got > 66*time.Minute {
			t.Errorf("jitter(%v, %v) = %v outside +/-10%%", d, tc.rng, got)
		}
		if tc.rng >= 0 && tc.rng < 1 && got != tc.want {
			t.Errorf("jitter(%v, %v) = %v, want %v", d, tc.rng, got, tc.want)
		}
	}
	for i := 0; i < 1000; i++ {
		got := jitter(d, rand.Float64())
		if got < 54*time.Minute || got > 66*time.Minute {
			t.Fatalf("random jitter out of bounds: %v", got)
		}
	}
}

func TestHealthStateAndSoftPause(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	recent := now.Add(-time.Minute)
	stale := now.Add(-25 * time.Hour)
	cases := []struct {
		name     string
		failures int
		last     *time.Time
		want     string
		paused   bool
	}{
		{name: "never fetched", failures: 0, last: nil, want: "active", paused: false},
		{name: "healthy", failures: 0, last: &recent, want: "active", paused: false},
		{name: "one failure", failures: 1, last: &recent, want: "couldNotFetch", paused: false},
		{name: "cooling", failures: 5, last: &recent, want: "cooling", paused: false},
		{name: "paused stale", failures: 10, last: &stale, want: "paused", paused: true},
		{name: "paused never succeeded", failures: 10, last: nil, want: "paused", paused: true},
		{name: "many failures recent success", failures: 10, last: &recent, want: "cooling", paused: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := healthState(tc.failures, tc.last, now); got != tc.want {
				t.Errorf("healthState = %q, want %q", got, tc.want)
			}
			if got := isSoftPaused(tc.failures, tc.last, now); got != tc.paused {
				t.Errorf("isSoftPaused = %t, want %t", got, tc.paused)
			}
		})
	}
}

func TestSourceDue(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	recent := now.Add(-time.Minute)
	justDue := now.Add(-300 * time.Second)
	stale := now.Add(-25 * time.Hour)
	cases := []struct {
		name     string
		last     *time.Time
		interval int
		failures int
		success  *time.Time
		rng      float64
		want     bool
	}{
		{name: "never fetched", last: nil, interval: 3600, want: true},
		{name: "not due", last: &recent, interval: 3600, rng: 0.5, want: false},
		{name: "due with jitter low", last: &justDue, interval: 300, rng: 0, want: true},
		{name: "not due with jitter high", last: &justDue, interval: 300, rng: 1, want: false},
		{name: "soft paused", last: &stale, interval: 3600, failures: 10, success: &stale, want: false},
		{name: "failure backoff not due", last: &recent, interval: 300, failures: 3, success: &recent, rng: 0.5, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sourceDue(tc.last, tc.interval, tc.failures, tc.success, now, tc.rng); got != tc.want {
				t.Errorf("sourceDue = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestNextFetchAtNeverFetchedIsZero(t *testing.T) {
	now := time.Now()
	if got := nextFetchAt(nil, 3600, 0, now, 0.5); !got.IsZero() {
		t.Fatalf("next fetch for never-fetched source = %v, want zero", got)
	}
}
