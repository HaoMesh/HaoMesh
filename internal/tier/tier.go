// Package tier implements HaoMesh's node quality tier state machine and
// 0-100 score.
//
// The package is pure: it performs no I/O, has no external dependencies, and
// never mutates its input. Callers aggregate probe results into WindowStats
// (for example from probe_results and probe_schedule) and persist the returned
// Decision. Tier ages, node age and the failure streak must be supplied by the
// caller and must describe the same instant as now.
//
// Design priority is safety first: death and downgrades are evaluated before
// promotions, and a node may leave a higher tier as soon as enough samples
// cross a documented threshold. Promotions are deliberately slower: they need
// a full observation window, a minimum sample count and a minimum dwell time
// in the current tier. See README.md in this directory for the full rationale
// and the assumptions behind values that DOMAIN-MODEL leaves unspecified.
package tier

import "time"

// Tier is a node quality tier. The string values are the canonical
// representation used by the API and database.
type Tier string

const (
	// Core is a stable, high-quality node. Core probes run a light check every
	// five minutes; the daily speed test is scheduled separately.
	Core Tier = "core"
	// Good is a reliable node suitable for pools and failover.
	Good Tier = "good"
	// Probation is a new node or a recovering node; it is only eligible for
	// test pools.
	Probation Tier = "probation"
	// Flaky is intermittently available and is not usable by default.
	Flaky Tier = "flaky"
	// Dead is failed and is probed on a 1-7 day backoff.
	Dead Tier = "dead"
	// Archived retains only the node identity hash for deduplication. It is
	// never promoted automatically.
	Archived Tier = "archived"
)

// Config contains every threshold and duration used by Evaluate and Score.
// Use DefaultConfig for the initial values from DOMAIN-MODEL 7.5/7.6; all
// values are configurable so tuning does not require a code change.
type Config struct {
	// Probe cadence. Archived nodes are not probed; ProbeInterval returns 0
	// for Archived. Dead backoff uses DeadProbeMinInterval through
	// DeadProbeMaxInterval.
	CoreProbeInterval      time.Duration // light L0/L1 check
	CoreSpeedtestInterval  time.Duration // L3 speed test, scheduled independently
	GoodProbeInterval      time.Duration
	ProbationProbeInterval time.Duration
	FlakyProbeInterval     time.Duration
	DeadProbeMinInterval   time.Duration
	DeadProbeMaxInterval   time.Duration

	// Observation windows.
	ShortWindow time.Duration // 72h availability window
	LongWindow  time.Duration // 7d availability window

	// Availability thresholds, expressed as fractions in [0,1].
	GoodAvailability            float64 // Probation -> Good
	CoreAvailability            float64 // Good -> Core
	FlakyMinAvailability        float64 // lower edge of the Flaky band
	FlakyMaxAvailability        float64 // upper edge of the Flaky band (exclusive)
	FlakyRecoveryAvailability   float64 // Flaky -> Probation short+long window recovery threshold
	FlakyRecoveryMinLongSamples int     // minimum 7d samples before Flaky can recover

	// Minimum samples required before a window can drive a promotion. Window
	// counts (not SampleCount) are used for this gate.
	MinShortSamples int
	MinLongSamples  int

	// Core promotion requires a tail-latency check. A zero P95Latency in
	// WindowStats means "not measured" and blocks promotion; Score, by
	// contrast, treats missing latency as neutral.
	CoreMaxP95Latency time.Duration

	// Death and archival.
	DeadConsecutiveFailures int
	DeadSustainDuration     time.Duration
	ArchiveAfterDead        time.Duration

	// Minimum dwell in a tier before promotion. Dwell gates promotions only;
	// downgrades and death are immediate. Dead has no dwell, per DOMAIN-MODEL.
	ProbationDwell time.Duration
	GoodDwell      time.Duration
	CoreDwell      time.Duration // reserved for a future tier above Core
	FlakyDwell     time.Duration

	// ProbeJitter is the maximum fractional spread applied to NextProbeIn,
	// for example 0.10 for +/-10%. Zero disables jitter.
	ProbeJitter float64

	// Score weights. They are normalized to 100 points by Score, so callers
	// may use any positive scale.
	ScoreWeightAvailability float64
	ScoreWeightLatency      float64
	ScoreWeightJitter       float64
	ScoreWeightThroughput   float64
	ScoreWeightAge          float64

	// Score neutral factor used when throughput, jitter, age or latency is
	// missing. DefaultConfig uses 0.5 (half credit).
	NeutralFactor float64

	// Score normalization ranges. Latency and jitter are better when lower;
	// throughput is better when higher. Latency scoring uses P95, not P50.
	LatencyBest     time.Duration
	LatencyWorst    time.Duration
	JitterBest      time.Duration
	JitterWorst     time.Duration
	ThroughputWorst int64 // bits per second
	ThroughputBest  int64 // bits per second
	AgeFull         time.Duration
}

// DefaultConfig returns the initial tier and score configuration described by
// DOMAIN-MODEL 7.5-7.7. Values not fixed by that document (sample minimums,
// dwell times, score ranges) are documented assumptions in README.md.
func DefaultConfig() Config {
	const day = 24 * time.Hour

	return Config{
		CoreProbeInterval:      5 * time.Minute,
		CoreSpeedtestInterval:  day,
		GoodProbeInterval:      15 * time.Minute,
		ProbationProbeInterval: 30 * time.Minute,
		FlakyProbeInterval:     6 * time.Hour,
		DeadProbeMinInterval:   day,
		DeadProbeMaxInterval:   7 * day,

		ShortWindow: 72 * time.Hour,
		LongWindow:  7 * day,

		GoodAvailability:            0.80,
		CoreAvailability:            0.95,
		FlakyMinAvailability:        0.30,
		FlakyMaxAvailability:        0.80,
		FlakyRecoveryAvailability:   0.95,
		FlakyRecoveryMinLongSamples: 12,

		MinShortSamples: 12,
		MinLongSamples:  48,

		CoreMaxP95Latency: 400 * time.Millisecond,

		DeadConsecutiveFailures: 10,
		DeadSustainDuration:     24 * time.Hour,
		ArchiveAfterDead:        30 * day,

		ProbationDwell: time.Hour,
		GoodDwell:      6 * time.Hour,
		CoreDwell:      day,
		FlakyDwell:     6 * time.Hour,

		ProbeJitter: 0.10,

		ScoreWeightAvailability: 40,
		ScoreWeightLatency:      25,
		ScoreWeightJitter:       15,
		ScoreWeightThroughput:   10,
		ScoreWeightAge:          10,

		NeutralFactor: 0.5,

		LatencyBest:     100 * time.Millisecond,
		LatencyWorst:    1000 * time.Millisecond,
		JitterBest:      10 * time.Millisecond,
		JitterWorst:     200 * time.Millisecond,
		ThroughputWorst: 1_000_000,  // 1 Mbps
		ThroughputBest:  50_000_000, // 50 Mbps
		AgeFull:         7 * day,
	}
}

// WindowStats is the pre-aggregated probe evidence for one node at one instant.
//
// Availability72h/Availability7d may be supplied directly; when they are zero
// and window probe counts are non-zero, Evaluate derives availability from the
// success counts. Evaluate requires ProbeCount72h/ProbeCount7d to be non-zero
// before using a window, so missing counts never silently look like failures.
type WindowStats struct {
	CurrentTier Tier

	ProbeCount72h   int
	SuccessCount72h int
	Availability72h float64

	ProbeCount7d   int
	SuccessCount7d int
	Availability7d float64

	// SampleCount is the total number of probe samples available to the
	// caller. It is informational; transition gates use the explicit window
	// counts above.
	SampleCount int

	ConsecutiveFailures int
	// FailureStreak is the elapsed time of the current failure streak, i.e.
	// time since the last successful probe. It is required to enforce the
	// "10 consecutive failures sustained for at least 24h" death rule; the
	// counts alone cannot prove duration.
	FailureStreak time.Duration
	LastProbeOK   bool

	TierAge time.Duration
	DeadAge time.Duration

	P50Latency    time.Duration
	P95Latency    time.Duration
	Jitter        time.Duration
	ThroughputBps int64
	NodeAge       time.Duration
}

// Decision is the outcome of Evaluate.
type Decision struct {
	// Tier is the tier the node should be in after this evaluation.
	Tier Tier
	// Changed is true when Tier differs from WindowStats.CurrentTier.
	Changed bool
	// Reason is a stable snake_case code suitable for tier_transition.reason.
	Reason string
	// NextProbeIn is the delay until the next probe. It is zero for Archived.
	NextProbeIn time.Duration
}

// Reason codes returned by Evaluate.
const (
	reasonNoTransition            = "no_transition"
	reasonUnknownTier             = "unknown_tier"
	reasonArchivedNoAutoPromotion = "archived_no_auto_promotion"

	reasonPromotionGood  = "promotion_good_availability_met"
	reasonPromotionCore  = "promotion_core_availability_met"
	reasonRecoverySignal = "recovery_signal"

	reasonPromotionBlockedSamples = "promotion_blocked_samples"
	reasonPromotionBlockedWindow  = "promotion_blocked_window"
	reasonPromotionBlockedDwell   = "promotion_blocked_dwell"
	reasonPromotionBlockedLatency = "promotion_blocked_latency"

	reasonDowngradeFlaky    = "downgrade_flaky_availability"
	reasonDowngradeCoreGood = "downgrade_core_to_good"

	reasonDeadConsecutiveFailures = "dead_consecutive_failures"
	reasonDeadRecovered           = "dead_recovered"
	reasonDeadArchiveWindowMet    = "dead_archive_window_met"
	reasonDeadBackoff             = "dead_backoff"
)

// ProbeInterval returns the base scheduling interval for t. Dead returns the
// minimum backoff; Evaluate computes the actual exponential backoff from the
// failure count. Archived returns zero because it is never probed.
func (c Config) ProbeInterval(t Tier) time.Duration {
	switch t {
	case Core:
		return c.CoreProbeInterval
	case Good:
		return c.GoodProbeInterval
	case Probation:
		return c.ProbationProbeInterval
	case Flaky:
		return c.FlakyProbeInterval
	case Dead:
		return c.DeadProbeMinInterval
	case Archived:
		return 0
	default:
		return 0
	}
}

// Evaluate computes the next tier for a node.
//
// Evaluation order is deliberate:
//  1. Archived never changes automatically.
//  2. Dead recovers on a successful health check, or archives after the
//     configured dead age. Recovery wins over archival.
//  3. Sustained death (>=10 failures over >=24h) overrides softer transitions.
//  4. Downgrades are applied immediately when the 72h window crosses a band.
//  5. Promotions/recovery are applied only when samples, window coverage and
//     minimum dwell all permit them.
func Evaluate(cfg Config, now time.Time, s WindowStats) Decision {
	switch s.CurrentTier {
	case Archived:
		return Decision{
			Tier:   Archived,
			Reason: reasonArchivedNoAutoPromotion,
		}
	case Dead:
		return evaluateDead(cfg, now, s)
	case Core, Good, Probation, Flaky:
		return evaluateActive(cfg, now, s)
	default:
		return Decision{
			Tier:        s.CurrentTier,
			Reason:      reasonUnknownTier,
			NextProbeIn: cfg.ProbeInterval(s.CurrentTier),
		}
	}
}

func evaluateActive(cfg Config, now time.Time, s WindowStats) Decision {
	// Sustained death is the strongest signal and wins over every band-based
	// decision. A successful last probe always vetoes death, even if the
	// caller's counters are inconsistent.
	if cfg.DeadConsecutiveFailures > 0 &&
		cfg.DeadSustainDuration > 0 &&
		s.ConsecutiveFailures >= cfg.DeadConsecutiveFailures &&
		s.FailureStreak >= cfg.DeadSustainDuration &&
		!s.LastProbeOK {
		return Decision{
			Tier:        Dead,
			Changed:     true,
			Reason:      reasonDeadConsecutiveFailures,
			NextProbeIn: deadProbeIn(cfg, now, s),
		}
	}

	shortAvail, shortSamples, shortOK := shortWindow(s)
	if shortOK {
		// Flaky covers 30-80% of the 72h window. Below 30% the node either
		// meets the death rule above or keeps its tier; the tier table does
		// not define a lower band.
		if isFlakyBand(cfg, shortAvail) && s.CurrentTier != Flaky {
			return move(cfg, now, s, Flaky, reasonDowngradeFlaky)
		}
		// Core falls back to Good when it can no longer sustain 95% over 72h
		// but is still above the Flaky band. This mirrors DOMAIN-MODEL 7.6.
		if s.CurrentTier == Core &&
			shortAvail >= cfg.FlakyMaxAvailability &&
			shortAvail < cfg.CoreAvailability {
			return move(cfg, now, s, Good, reasonDowngradeCoreGood)
		}
	}

	// Slow upgrades and recovery. Dwell and window coverage apply here only;
	// downgrades above are deliberately immediate.
	switch s.CurrentTier {
	case Probation:
		longAvail, longSamples, longOK := longWindow(s)
		if shortOK && shortAvail >= cfg.GoodAvailability &&
			longOK && longAvail >= cfg.GoodAvailability {
			if shortSamples < cfg.MinShortSamples || longSamples < cfg.MinLongSamples {
				return stay(cfg, now, s, reasonPromotionBlockedSamples)
			}
			if s.NodeAge < cfg.ShortWindow {
				return stay(cfg, now, s, reasonPromotionBlockedWindow)
			}
			if s.TierAge < cfg.ProbationDwell {
				return stay(cfg, now, s, reasonPromotionBlockedDwell)
			}
			return move(cfg, now, s, Good, reasonPromotionGood)
		}

	case Good:
		longAvail, longSamples, longOK := longWindow(s)
		if longOK && longAvail >= cfg.CoreAvailability {
			if longSamples < cfg.MinLongSamples {
				return stay(cfg, now, s, reasonPromotionBlockedSamples)
			}
			if s.NodeAge < cfg.LongWindow {
				return stay(cfg, now, s, reasonPromotionBlockedWindow)
			}
			if s.TierAge < cfg.GoodDwell {
				return stay(cfg, now, s, reasonPromotionBlockedDwell)
			}
			// Core is the highest tier: do not promote without measured
			// latency evidence. Score treats missing latency neutrally, but
			// tier promotion fails closed because measurement is the truth.
			if cfg.CoreMaxP95Latency > 0 &&
				(s.P95Latency <= 0 || s.P95Latency > cfg.CoreMaxP95Latency) {
				return stay(cfg, now, s, reasonPromotionBlockedLatency)
			}
			return move(cfg, now, s, Core, reasonPromotionCore)
		}

	case Flaky:
		// A flaky node must first recover to Probation, then wait out the
		// Probation dwell before it can be promoted to Good. Recovery requires
		// both a high 72h signal and a durable 7d signal; a short lucky burst
		// must not immediately trigger another downgrade. This is the main
		// anti-oscillation guard.
		longAvail, longSamples, longOK := longWindow(s)
		if shortOK && longOK &&
			shortAvail >= cfg.FlakyRecoveryAvailability &&
			longAvail >= cfg.FlakyRecoveryAvailability {
			if shortSamples < cfg.MinShortSamples || longSamples < cfg.FlakyRecoveryMinLongSamples {
				return stay(cfg, now, s, reasonPromotionBlockedSamples)
			}
			if s.NodeAge < cfg.ShortWindow {
				return stay(cfg, now, s, reasonPromotionBlockedWindow)
			}
			if s.TierAge < cfg.FlakyDwell {
				return stay(cfg, now, s, reasonPromotionBlockedDwell)
			}
			return move(cfg, now, s, Probation, reasonRecoverySignal)
		}
	}

	return stay(cfg, now, s, reasonNoTransition)
}

func evaluateDead(cfg Config, now time.Time, s WindowStats) Decision {
	// Dead has no dwell. A single successful health check returns the node to
	// Probation; it must then re-earn Good and Core through the normal
	// promotion path.
	if s.LastProbeOK {
		return Decision{
			Tier:        Probation,
			Changed:     true,
			Reason:      reasonDeadRecovered,
			NextProbeIn: probeIn(cfg, now, s, Probation, cfg.ProbeInterval(Probation)),
		}
	}

	// Recovery takes priority over archival: a dead node that just answered
	// is not archived even if it has been dead for the archive window.
	if cfg.ArchiveAfterDead > 0 && s.DeadAge >= cfg.ArchiveAfterDead {
		return Decision{
			Tier:    Archived,
			Changed: true,
			Reason:  reasonDeadArchiveWindowMet,
		}
	}

	return Decision{
		Tier:        Dead,
		Reason:      reasonDeadBackoff,
		NextProbeIn: deadProbeIn(cfg, now, s),
	}
}

// shortWindow returns the 72h availability and sample count. Availability is
// derived from counts when the caller did not supply the fraction.
func shortWindow(s WindowStats) (availability float64, samples int, ok bool) {
	if s.ProbeCount72h <= 0 {
		return 0, 0, false
	}
	a := s.Availability72h
	if a <= 0 {
		a = float64(s.SuccessCount72h) / float64(s.ProbeCount72h)
	}
	return clamp01(a), s.ProbeCount72h, true
}

// longWindow returns the 7d availability and sample count.
func longWindow(s WindowStats) (availability float64, samples int, ok bool) {
	if s.ProbeCount7d <= 0 {
		return 0, 0, false
	}
	a := s.Availability7d
	if a <= 0 {
		a = float64(s.SuccessCount7d) / float64(s.ProbeCount7d)
	}
	return clamp01(a), s.ProbeCount7d, true
}

func isFlakyBand(cfg Config, availability float64) bool {
	return availability >= cfg.FlakyMinAvailability &&
		availability < cfg.FlakyMaxAvailability
}

func move(cfg Config, now time.Time, s WindowStats, to Tier, reason string) Decision {
	return Decision{
		Tier:        to,
		Changed:     to != s.CurrentTier,
		Reason:      reason,
		NextProbeIn: probeIn(cfg, now, s, to, cfg.ProbeInterval(to)),
	}
}

func stay(cfg Config, now time.Time, s WindowStats, reason string) Decision {
	return Decision{
		Tier:        s.CurrentTier,
		Reason:      reason,
		NextProbeIn: probeIn(cfg, now, s, s.CurrentTier, cfg.ProbeInterval(s.CurrentTier)),
	}
}

func probeIn(cfg Config, now time.Time, s WindowStats, t Tier, base time.Duration) time.Duration {
	if base <= 0 {
		return 0
	}
	return applyJitter(cfg, now, s, t, base)
}

// deadProbeIn computes exponential backoff for a dead node: 1d, 2d, 4d, 7d
// (capped), starting at the failure threshold. Jitter is applied but clamped
// to the configured 1-7 day range.
func deadProbeIn(cfg Config, now time.Time, s WindowStats) time.Duration {
	minInterval := cfg.DeadProbeMinInterval
	maxInterval := cfg.DeadProbeMaxInterval
	if minInterval < 0 {
		minInterval = 0
	}
	if maxInterval < minInterval {
		maxInterval = minInterval
	}

	d := applyJitter(cfg, now, s, Dead, deadBackoff(cfg, s.ConsecutiveFailures))
	if d < minInterval {
		d = minInterval
	}
	if maxInterval > 0 && d > maxInterval {
		d = maxInterval
	}
	return d
}

func deadBackoff(cfg Config, failures int) time.Duration {
	minInterval := cfg.DeadProbeMinInterval
	maxInterval := cfg.DeadProbeMaxInterval
	if minInterval < 0 {
		minInterval = 0
	}
	if maxInterval < minInterval {
		maxInterval = minInterval
	}
	if minInterval == 0 {
		return 0
	}

	// Failures 10..13 map to 1d, 2d, 4d, 7d. Beyond 13 stays at the cap.
	extra := failures - cfg.DeadConsecutiveFailures
	if extra < 0 {
		extra = 0
	}
	if extra > 3 {
		extra = 3
	}

	d := minInterval
	for i := 0; i < extra; i++ {
		if d > maxInterval/2 {
			return maxInterval
		}
		d *= 2
	}
	if d > maxInterval {
		return maxInterval
	}
	return d
}

// applyJitter deterministically spreads probes. No RNG is used so the same
// inputs always produce the same schedule, which keeps tests reproducible.
// Without a node identifier, nodes evaluated at the same instant share an
// offset; the scheduler is responsible for per-node spread if needed.
func applyJitter(cfg Config, now time.Time, s WindowStats, t Tier, base time.Duration) time.Duration {
	if base <= 0 || cfg.ProbeJitter <= 0 {
		return base
	}
	jitter := cfg.ProbeJitter
	if jitter > 1 {
		jitter = 1
	}

	x := uint64(now.UnixNano())
	x ^= uint64(s.ProbeCount72h) * 0x9e3779b97f4a7c15
	x ^= uint64(s.ConsecutiveFailures) * 0xbf58476d1ce4e5b9
	x ^= uint64(len(t)) * 0x94d049bb133111eb
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	x ^= x >> 31

	// Fraction in [-1, 1] with roughly 1e-6 resolution.
	fraction := float64(x%1_000_001)/500_000.0 - 1.0
	factor := 1.0 + jitter*fraction
	if factor < 0 {
		factor = 0
	}
	return time.Duration(float64(base) * factor)
}

// Score returns a 0-100 quality score independent of tier. Availability is
// preferred over 7d (falling back to 72h) because the score ranks nodes inside
// a tier. Missing latency, jitter, throughput or age receives the configured
// neutral factor instead of zero.
//
// A zero value is the "not measured" sentinel for P95Latency, Jitter,
// ThroughputBps and NodeAge. A genuinely zero jitter therefore receives neutral
// credit rather than full credit; callers that can distinguish the two should
// populate the field only when a measurement exists.
//
// Score never changes tier and has no side effects.
func Score(cfg Config, s WindowStats) float64 {
	neutral := cfg.NeutralFactor
	if neutral < 0 {
		neutral = 0
	}
	if neutral > 1 {
		neutral = 1
	}

	availabilityFactor := neutral
	if availability, ok := scoreAvailability(s); ok {
		availabilityFactor = availability
	}

	latencyFactor := neutral
	if s.P95Latency > 0 {
		latencyFactor = inverseScale(
			float64(s.P95Latency),
			float64(cfg.LatencyBest),
			float64(cfg.LatencyWorst),
		)
	}

	jitterFactor := neutral
	if s.Jitter > 0 {
		jitterFactor = inverseScale(
			float64(s.Jitter),
			float64(cfg.JitterBest),
			float64(cfg.JitterWorst),
		)
	}

	throughputFactor := neutral
	if s.ThroughputBps > 0 {
		throughputFactor = positiveScale(
			float64(s.ThroughputBps),
			float64(cfg.ThroughputWorst),
			float64(cfg.ThroughputBest),
		)
	}

	ageFactor := neutral
	if s.NodeAge > 0 {
		if cfg.AgeFull > 0 {
			ageFactor = clamp01(float64(s.NodeAge) / float64(cfg.AgeFull))
		} else {
			ageFactor = 1
		}
	}

	weights := [...]struct {
		weight float64
		factor float64
	}{
		{cfg.ScoreWeightAvailability, availabilityFactor},
		{cfg.ScoreWeightLatency, latencyFactor},
		{cfg.ScoreWeightJitter, jitterFactor},
		{cfg.ScoreWeightThroughput, throughputFactor},
		{cfg.ScoreWeightAge, ageFactor},
	}

	var weightSum, valueSum float64
	for _, w := range weights {
		if w.weight <= 0 {
			continue
		}
		weightSum += w.weight
		valueSum += w.weight * w.factor
	}
	if weightSum <= 0 {
		return 0
	}

	score := valueSum / weightSum * 100
	if score < 0 {
		return 0
	}
	if score > 100 {
		return 100
	}
	return score
}

// scoreAvailability prefers the 7d window, then 72h. It can use an explicit
// availability fraction even without counts; unlike Evaluate it does not gate
// on sample count.
func scoreAvailability(s WindowStats) (float64, bool) {
	if s.ProbeCount7d > 0 {
		a := s.Availability7d
		if a <= 0 {
			a = float64(s.SuccessCount7d) / float64(s.ProbeCount7d)
		}
		return clamp01(a), true
	}
	if s.ProbeCount72h > 0 {
		a := s.Availability72h
		if a <= 0 {
			a = float64(s.SuccessCount72h) / float64(s.ProbeCount72h)
		}
		return clamp01(a), true
	}
	if s.Availability7d > 0 {
		return clamp01(s.Availability7d), true
	}
	if s.Availability72h > 0 {
		return clamp01(s.Availability72h), true
	}
	return 0, false
}

// inverseScale maps a lower-is-better value to [0,1]: best or better = 1,
// worst or worse = 0, linear in between.
func inverseScale(value, best, worst float64) float64 {
	if value <= best {
		return 1
	}
	if worst <= best || value >= worst {
		return 0
	}
	return 1 - (value-best)/(worst-best)
}

// positiveScale maps a higher-is-better value to [0,1]: best or better = 1,
// worst or worse = 0, linear in between.
func positiveScale(value, worst, best float64) float64 {
	if value >= best {
		return 1
	}
	if best <= worst || value <= worst {
		return 0
	}
	return (value - worst) / (best - worst)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
