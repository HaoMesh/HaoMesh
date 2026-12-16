package auth

import (
	"fmt"
	"testing"
	"time"
)

func TestLimiterWithCustomBudget(t *testing.T) {
	limiter := NewLimiterWith(2, time.Minute)
	limiter.now = func() time.Time { return time.Unix(1_700_000_000, 0) }
	key := "captcha|127.0.0.1"
	for i := range 2 {
		if ok, _ := limiter.Allow(key); !ok {
			t.Fatalf("attempt %d blocked before the budget was exhausted", i+1)
		}
		limiter.Fail(key)
	}
	if ok, retry := limiter.Allow(key); ok || retry <= 0 {
		t.Fatalf("attempt over budget allowed=%v retry=%v, want blocked with retry", ok, retry)
	}
}

func TestLimiterWithFallsBackToDefaults(t *testing.T) {
	limiter := NewLimiterWith(0, -time.Second)
	if limiter.max != 1 {
		t.Fatalf("max = %d, want 1", limiter.max)
	}
	if limiter.window != LimiterWindow {
		t.Fatalf("window = %v, want %v", limiter.window, LimiterWindow)
	}
}

func TestLimiterResetClearsStreak(t *testing.T) {
	limiter := NewLimiterWith(1, time.Minute)
	limiter.now = func() time.Time { return time.Unix(1_700_000_000, 0) }
	key := "k"
	limiter.Fail(key)
	if ok, _ := limiter.Allow(key); ok {
		t.Fatal("expected key to be blocked after one failure with budget 1")
	}
	limiter.Reset(key)
	if ok, _ := limiter.Allow(key); !ok {
		t.Fatal("expected Reset to clear the streak")
	}
}

func TestLimiterBoundsEntryMap(t *testing.T) {
	limiter := NewLimiter()
	for i := range limiterMaxEntries + 50 {
		limiter.Fail(fmt.Sprintf("key-%d", i))
	}
	limiter.mu.Lock()
	n := len(limiter.entries)
	limiter.mu.Unlock()
	if n > limiterMaxEntries {
		t.Fatalf("entries = %d, want <= %d", n, limiterMaxEntries)
	}
}
