package ingest

import (
	"math"
	"strings"
	"time"

	"haomesh/internal/schedule"
)

// Health policy constants follow the fully-decided source-health design
// (docs/design/source-health.md): pure computation, no persisted health state.
const (
	SourceMinInterval        = 300 * time.Second
	SourceDefaultInterval    = time.Hour
	SourceCooldownFailures   = 5
	SourcePauseFailures      = 10
	SourcePauseStale         = 24 * time.Hour
	SourceMaxBackoffExponent = 7 // min(3600*2^7,24h) == 24h ceiling
	SourceMaxBackoff         = 24 * time.Hour
	SourceJitterRatio        = 0.1
)

// RefreshTrigger distinguishes an administrator-initiated refresh from the
// scheduler. Manual refreshes skip the 15s debounce and the computed schedule,
// but never skip SSRF / size / redirect protection or enabled=false.
type RefreshTrigger string

const (
	RefreshManual    RefreshTrigger = "manual"
	RefreshScheduled RefreshTrigger = "scheduler"
)

func effectiveInterval(refreshIntervalSec int) time.Duration {
	interval := time.Duration(refreshIntervalSec) * time.Second
	if interval < SourceMinInterval {
		return SourceMinInterval
	}
	return interval
}

// backoffExponent is the capped exponent used for failure backoff. n is the
// consecutive failure count; success resets it to zero.
func backoffExponent(consecutiveFailures int) int {
	if consecutiveFailures <= 0 {
		return 0
	}
	if consecutiveFailures > SourceMaxBackoffExponent {
		return SourceMaxBackoffExponent
	}
	return consecutiveFailures
}

// scheduledBackoff returns min(effectiveInterval*2^n, 24h).
func scheduledBackoff(refreshIntervalSec, consecutiveFailures int) time.Duration {
	interval := effectiveInterval(refreshIntervalSec)
	n := backoffExponent(consecutiveFailures)
	if n >= 30 {
		return SourceMaxBackoff
	}
	backoff := float64(interval) * math.Pow(2, float64(n))
	if backoff >= float64(SourceMaxBackoff) || backoff <= 0 {
		return SourceMaxBackoff
	}
	return time.Duration(backoff)
}

// jitter applies a +/-10% symmetric jitter around a positive duration. The
// result is clamped to [0.9*d, 1.1*d] for any rng in [0,1).
func jitter(d time.Duration, rng float64) time.Duration {
	if rng < 0 {
		rng = 0
	} else if rng >= 1 {
		rng = math.Nextafter(1, 0)
	}
	factor := 1 - SourceJitterRatio + (2 * SourceJitterRatio * rng)
	return time.Duration(float64(d) * factor)
}

// HealthState is the exported form of healthState for API response mapping.
func HealthState(consecutiveFailures int, lastSuccessAt *time.Time, now time.Time) string {
	return healthState(consecutiveFailures, lastSuccessAt, now)
}

// NextFetchAt is the exported form of nextFetchAt for API response mapping.
func NextFetchAt(lastFetchAt *time.Time, refreshIntervalSec, consecutiveFailures int, now time.Time, rng float64) time.Time {
	return nextFetchAt(lastFetchAt, refreshIntervalSec, consecutiveFailures, now, rng)
}

// healthState is derived, never persisted:
//
//	paused  - soft pause: >=10 consecutive failures and no success for 24h
//	cooling - >=5 consecutive failures
//	failed  - last attempt failed but is not yet cooling
//	active  - healthy / never fetched; couldNotFetch is the API spelling of failed
func healthState(consecutiveFailures int, lastSuccessAt *time.Time, now time.Time) string {
	if consecutiveFailures >= SourcePauseFailures && staleSuccess(lastSuccessAt, now, SourcePauseStale) {
		return "paused"
	}
	if consecutiveFailures >= SourceCooldownFailures {
		return "cooling"
	}
	if consecutiveFailures > 0 {
		return "couldNotFetch"
	}
	return "active"
}

func staleSuccess(lastSuccessAt *time.Time, now time.Time, threshold time.Duration) bool {
	if lastSuccessAt == nil {
		return true
	}
	return now.Sub(*lastSuccessAt) >= threshold
}

// nextFetchAt computes the jittered due time. A source that has never been
// fetched is due immediately (zero jitter). Failures use exponential backoff
// with the same +/-10% jitter; success uses the effective interval.
func nextFetchAt(lastFetchAt *time.Time, refreshIntervalSec, consecutiveFailures int, now time.Time, rng float64) time.Time {
	if lastFetchAt == nil {
		return time.Time{}
	}
	base := scheduledBackoff(refreshIntervalSec, consecutiveFailures)
	if consecutiveFailures == 0 {
		base = effectiveInterval(refreshIntervalSec)
	}
	return now.Add(lastFetchAt.Sub(now) + jitter(base, rng))
}

// sourceDue reports whether a scheduled refresh is due. A soft-paused source
// is skipped unless forced (manual refresh), and a source with an in-flight
// manual fetch remains protected by the single-flight lock.
func sourceDue(lastFetchAt *time.Time, refreshIntervalSec, consecutiveFailures int, lastSuccessAt *time.Time, now time.Time, rng float64) bool {
	if isSoftPaused(consecutiveFailures, lastSuccessAt, now) {
		return false
	}
	if lastFetchAt == nil {
		return true
	}
	due := nextFetchAt(lastFetchAt, refreshIntervalSec, consecutiveFailures, now, rng)
	return !now.Before(due)
}

// sourceDueWithCron applies a cron override when configured. The cron is
// evaluated in UTC against the last fetch time; an invalid expression falls
// back to the interval schedule.
func sourceDueWithCron(lastFetchAt *time.Time, refreshIntervalSec, consecutiveFailures int, lastSuccessAt *time.Time, now time.Time, rng float64, cronSpec string) bool {
	if strings.TrimSpace(cronSpec) != "" {
		if isSoftPaused(consecutiveFailures, lastSuccessAt, now) {
			return false
		}
		if lastFetchAt == nil {
			return true
		}
		next, err := schedule.NextCron(cronSpec, *lastFetchAt)
		if err == nil && !next.IsZero() {
			return !now.Before(next)
		}
	}
	return sourceDue(lastFetchAt, refreshIntervalSec, consecutiveFailures, lastSuccessAt, now, rng)
}

// isSoftPaused is the scheduler gate: >=10 consecutive failures and no success
// in 24h. Manual refresh can still fetch a soft-paused source and accumulate
// recovery evidence.
func isSoftPaused(consecutiveFailures int, lastSuccessAt *time.Time, now time.Time) bool {
	return consecutiveFailures >= SourcePauseFailures && staleSuccess(lastSuccessAt, now, SourcePauseStale)
}
