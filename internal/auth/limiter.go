package auth

import (
	"sync"
	"time"
)

const (
	// LimiterMaxFailures is the number of failed attempts allowed per key
	// inside one window before further attempts are rejected.
	LimiterMaxFailures = 5
	// LimiterWindow is how long a failure streak is remembered.
	LimiterWindow = 15 * time.Minute
)

type failureEntry struct {
	count   int
	firstAt time.Time
	lastAt  time.Time
}

// Limiter is a single-process, in-memory login throttle keyed by caller-chosen
// strings (normalized email and client IP). It is deliberately simple: the MVP
// control plane runs as one API process. A multi-instance deployment must move
// this state to a shared store.
type Limiter struct {
	mu      sync.Mutex
	entries map[string]*failureEntry
	now     func() time.Time
	max     int
	window  time.Duration
}

// NewLimiter builds a limiter with the package defaults.
func NewLimiter() *Limiter {
	return &Limiter{
		entries: make(map[string]*failureEntry),
		now:     time.Now,
		max:     LimiterMaxFailures,
		window:  LimiterWindow,
	}
}

// Allow reports whether an attempt for key may proceed. When it is rejected,
// retryAfter is the remaining time in the current window.
func (l *Limiter) Allow(key string) (allowed bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.entries[key]
	if !ok {
		return true, 0
	}
	now := l.now()
	if now.Sub(entry.firstAt) >= l.window {
		delete(l.entries, key)
		return true, 0
	}
	if entry.count < l.max {
		return true, 0
	}
	return false, l.window - now.Sub(entry.firstAt)
}

// Fail records one failed attempt for key.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	entry, ok := l.entries[key]
	if !ok || now.Sub(entry.firstAt) >= l.window {
		l.entries[key] = &failureEntry{count: 1, firstAt: now, lastAt: now}
		return
	}
	entry.count++
	entry.lastAt = now
}

// Reset clears the streak for key; call it after a successful login.
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// Sweep removes expired entries. Call it periodically to bound memory when
// many distinct keys are attempted.
func (l *Limiter) Sweep() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for key, entry := range l.entries {
		if now.Sub(entry.firstAt) >= l.window {
			delete(l.entries, key)
		}
	}
}
