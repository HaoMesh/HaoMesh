package tier

import (
	"math"
	"testing"
	"time"
)

const day = 24 * time.Hour

var testNow = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

func testConfig() Config {
	cfg := DefaultConfig()
	cfg.ProbeJitter = 0 // deterministic NextProbeIn for assertions
	return cfg
}

// healthy returns a fully observed node whose data would promote upward.
func healthy(t Tier) WindowStats {
	return WindowStats{
		CurrentTier:         t,
		ProbeCount72h:       144,
		SuccessCount72h:     144,
		Availability72h:     1,
		ProbeCount7d:        672,
		SuccessCount7d:      672,
		Availability7d:      1,
		SampleCount:         672,
		ConsecutiveFailures: 0,
		LastProbeOK:         true,
		TierAge:             30 * day,
		NodeAge:             30 * day,
		P50Latency:          80 * time.Millisecond,
		P95Latency:          120 * time.Millisecond,
		Jitter:              5 * time.Millisecond,
		ThroughputBps:       20_000_000,
	}
}

func withShortAvailability(s WindowStats, availability float64) WindowStats {
	s.Availability72h = availability
	s.SuccessCount72h = int(availability * float64(s.ProbeCount72h))
	return s
}

func withLongAvailability(s WindowStats, availability float64) WindowStats {
	s.Availability7d = availability
	s.SuccessCount7d = int(availability * float64(s.ProbeCount7d))
	return s
}

func withDeadSignals(s WindowStats) WindowStats {
	s.ConsecutiveFailures = 10
	s.FailureStreak = 24 * time.Hour
	s.LastProbeOK = false
	return s
}

func deadStats(deadAge time.Duration, failures int) WindowStats {
	s := healthy(Dead)
	s.LastProbeOK = false
	s.DeadAge = deadAge
	s.ConsecutiveFailures = failures
	return s
}

func TestEvaluateTransitions(t *testing.T) {
	cfg := testConfig()

	tests := []struct {
		name       string
		stats      WindowStats
		wantTier   Tier
		wantChange bool
		wantReason string
	}{
		{
			name:       "probation to good",
			stats:      healthy(Probation),
			wantTier:   Good,
			wantChange: true,
			wantReason: reasonPromotionGood,
		},
		{
			name:       "probation to good at exact availability boundary",
			stats:      withShortAvailability(healthy(Probation), 0.80),
			wantTier:   Good,
			wantChange: true,
			wantReason: reasonPromotionGood,
		},
		{
			name:       "probation to flaky",
			stats:      withShortAvailability(healthy(Probation), 0.50),
			wantTier:   Flaky,
			wantChange: true,
			wantReason: reasonDowngradeFlaky,
		},
		{
			name:       "probation to flaky at exact lower boundary",
			stats:      withShortAvailability(healthy(Probation), 0.30),
			wantTier:   Flaky,
			wantChange: true,
			wantReason: reasonDowngradeFlaky,
		},
		{
			name:       "probation below flaky band keeps tier",
			stats:      withShortAvailability(healthy(Probation), 0.20),
			wantTier:   Probation,
			wantChange: false,
			wantReason: reasonNoTransition,
		},
		{
			name:       "probation to dead",
			stats:      withDeadSignals(withShortAvailability(healthy(Probation), 0.0)),
			wantTier:   Dead,
			wantChange: true,
			wantReason: reasonDeadConsecutiveFailures,
		},
		{
			name:       "good to core",
			stats:      healthy(Good),
			wantTier:   Core,
			wantChange: true,
			wantReason: reasonPromotionCore,
		},
		{
			name:       "good to flaky",
			stats:      withShortAvailability(healthy(Good), 0.50),
			wantTier:   Flaky,
			wantChange: true,
			wantReason: reasonDowngradeFlaky,
		},
		{
			name:       "good stays when between bands and below core availability",
			stats:      withLongAvailability(withShortAvailability(healthy(Good), 0.85), 0.90),
			wantTier:   Good,
			wantChange: false,
			wantReason: reasonNoTransition,
		},
		{
			name:       "good to dead outranks flaky downgrade",
			stats:      withDeadSignals(withShortAvailability(healthy(Good), 0.50)),
			wantTier:   Dead,
			wantChange: true,
			wantReason: reasonDeadConsecutiveFailures,
		},
		{
			name:       "core to good",
			stats:      withShortAvailability(healthy(Core), 0.90),
			wantTier:   Good,
			wantChange: true,
			wantReason: reasonDowngradeCoreGood,
		},
		{
			name:       "core to good at exact 80 percent boundary",
			stats:      withShortAvailability(healthy(Core), 0.80),
			wantTier:   Good,
			wantChange: true,
			wantReason: reasonDowngradeCoreGood,
		},
		{
			name:       "core to flaky",
			stats:      withShortAvailability(healthy(Core), 0.50),
			wantTier:   Flaky,
			wantChange: true,
			wantReason: reasonDowngradeFlaky,
		},
		{
			name:       "core stays at exact 95 percent boundary",
			stats:      withShortAvailability(healthy(Core), 0.95),
			wantTier:   Core,
			wantChange: false,
			wantReason: reasonNoTransition,
		},
		{
			name:       "core to dead",
			stats:      withDeadSignals(withShortAvailability(healthy(Core), 0.50)),
			wantTier:   Dead,
			wantChange: true,
			wantReason: reasonDeadConsecutiveFailures,
		},
		{
			name:       "flaky to probation recovery",
			stats:      withShortAvailability(healthy(Flaky), 0.95),
			wantTier:   Probation,
			wantChange: true,
			wantReason: reasonRecoverySignal,
		},
		{
			name:       "flaky recovery below 95 percent boundary",
			stats:      withShortAvailability(healthy(Flaky), 0.949),
			wantTier:   Flaky,
			wantChange: false,
			wantReason: reasonNoTransition,
		},
		{
			name:       "flaky stays in band",
			stats:      withShortAvailability(healthy(Flaky), 0.50),
			wantTier:   Flaky,
			wantChange: false,
			wantReason: reasonNoTransition,
		},
		{
			name:       "flaky to dead",
			stats:      withDeadSignals(withShortAvailability(healthy(Flaky), 0.50)),
			wantTier:   Dead,
			wantChange: true,
			wantReason: reasonDeadConsecutiveFailures,
		},
		{
			name:       "dead recovers on successful health check",
			stats:      func() WindowStats { s := deadStats(5*day, 10); s.LastProbeOK = true; return s }(),
			wantTier:   Probation,
			wantChange: true,
			wantReason: reasonDeadRecovered,
		},
		{
			name:       "dead archives after 30 days",
			stats:      deadStats(30*day, 10),
			wantTier:   Archived,
			wantChange: true,
			wantReason: reasonDeadArchiveWindowMet,
		},
		{
			name:       "dead recovery wins over archival",
			stats:      func() WindowStats { s := deadStats(31*day, 10); s.LastProbeOK = true; return s }(),
			wantTier:   Probation,
			wantChange: true,
			wantReason: reasonDeadRecovered,
		},
		{
			name:       "dead waits on backoff",
			stats:      deadStats(5*day, 10),
			wantTier:   Dead,
			wantChange: false,
			wantReason: reasonDeadBackoff,
		},
		{
			name:       "archived never promotes automatically",
			stats:      healthy(Archived),
			wantTier:   Archived,
			wantChange: false,
			wantReason: reasonArchivedNoAutoPromotion,
		},
		{
			name: "death not sustained for a full day",
			stats: func() WindowStats {
				s := withLongAvailability(withShortAvailability(healthy(Good), 0.85), 0.90)
				s.ConsecutiveFailures = 10
				s.FailureStreak = 24*time.Hour - time.Nanosecond
				s.LastProbeOK = false
				return s
			}(),
			wantTier:   Good,
			wantChange: false,
			wantReason: reasonNoTransition,
		},
		{
			name: "death needs ten consecutive failures",
			stats: func() WindowStats {
				s := withLongAvailability(withShortAvailability(healthy(Good), 0.85), 0.90)
				s.ConsecutiveFailures = 9
				s.FailureStreak = 25 * time.Hour
				s.LastProbeOK = false
				return s
			}(),
			wantTier:   Good,
			wantChange: false,
			wantReason: reasonNoTransition,
		},
		{
			name: "last successful probe vetoes death",
			stats: func() WindowStats {
				s := withLongAvailability(withShortAvailability(healthy(Good), 0.85), 0.90)
				s.ConsecutiveFailures = 10
				s.FailureStreak = 25 * time.Hour
				s.LastProbeOK = true
				return s
			}(),
			wantTier:   Good,
			wantChange: false,
			wantReason: reasonNoTransition,
		},
		{
			name:       "unknown tier is left alone",
			stats:      WindowStats{CurrentTier: Tier("mystery")},
			wantTier:   Tier("mystery"),
			wantChange: false,
			wantReason: reasonUnknownTier,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Evaluate(cfg, testNow, tt.stats)
			if got.Tier != tt.wantTier {
				t.Fatalf("tier = %q, want %q (reason %q)", got.Tier, tt.wantTier, got.Reason)
			}
			if got.Changed != tt.wantChange {
				t.Fatalf("changed = %v, want %v (reason %q)", got.Changed, tt.wantChange, got.Reason)
			}
			if got.Reason != tt.wantReason {
				t.Fatalf("reason = %q, want %q", got.Reason, tt.wantReason)
			}
		})
	}
}

func TestPromotionGuards(t *testing.T) {
	cfg := testConfig()

	tests := []struct {
		name       string
		stats      WindowStats
		wantTier   Tier
		wantReason string
	}{
		{
			name: "probation blocked by too few samples",
			stats: func() WindowStats {
				s := healthy(Probation)
				s.ProbeCount72h = 5
				s.SuccessCount72h = 5
				s.Availability72h = 1
				return s
			}(),
			wantTier:   Probation,
			wantReason: reasonPromotionBlockedSamples,
		},
		{
			name: "probation blocked by short window coverage",
			stats: func() WindowStats {
				s := healthy(Probation)
				s.NodeAge = 71 * time.Hour
				return s
			}(),
			wantTier:   Probation,
			wantReason: reasonPromotionBlockedWindow,
		},
		{
			name: "probation blocked by dwell",
			stats: func() WindowStats {
				s := healthy(Probation)
				s.TierAge = cfg.ProbationDwell - time.Nanosecond
				return s
			}(),
			wantTier:   Probation,
			wantReason: reasonPromotionBlockedDwell,
		},
		{
			name: "probation promotes at exact dwell boundary",
			stats: func() WindowStats {
				s := healthy(Probation)
				s.TierAge = cfg.ProbationDwell
				return s
			}(),
			wantTier:   Good,
			wantReason: reasonPromotionGood,
		},
		{
			name: "good blocked by too few long samples",
			stats: func() WindowStats {
				s := healthy(Good)
				s.ProbeCount7d = 10
				s.SuccessCount7d = 10
				s.Availability7d = 1
				return s
			}(),
			wantTier:   Good,
			wantReason: reasonPromotionBlockedSamples,
		},
		{
			name: "good blocked by long window coverage",
			stats: func() WindowStats {
				s := healthy(Good)
				s.NodeAge = 6 * day
				return s
			}(),
			wantTier:   Good,
			wantReason: reasonPromotionBlockedWindow,
		},
		{
			name: "good blocked by dwell",
			stats: func() WindowStats {
				s := healthy(Good)
				s.TierAge = cfg.GoodDwell - time.Nanosecond
				return s
			}(),
			wantTier:   Good,
			wantReason: reasonPromotionBlockedDwell,
		},
		{
			name: "good blocked by p95 latency",
			stats: func() WindowStats {
				s := healthy(Good)
				s.P95Latency = cfg.CoreMaxP95Latency + time.Millisecond
				return s
			}(),
			wantTier:   Good,
			wantReason: reasonPromotionBlockedLatency,
		},
		{
			name: "good blocked by unknown latency",
			stats: func() WindowStats {
				s := healthy(Good)
				s.P95Latency = 0
				return s
			}(),
			wantTier:   Good,
			wantReason: reasonPromotionBlockedLatency,
		},
		{
			name: "good promotes at exact latency boundary",
			stats: func() WindowStats {
				s := healthy(Good)
				s.P95Latency = cfg.CoreMaxP95Latency
				return s
			}(),
			wantTier:   Core,
			wantReason: reasonPromotionCore,
		},
		{
			name: "good promotes at exact dwell boundary",
			stats: func() WindowStats {
				s := healthy(Good)
				s.TierAge = cfg.GoodDwell
				return s
			}(),
			wantTier:   Core,
			wantReason: reasonPromotionCore,
		},
		{
			name: "flaky recovery blocked by too few samples",
			stats: func() WindowStats {
				s := withShortAvailability(healthy(Flaky), 0.95)
				s.ProbeCount72h = 5
				s.SuccessCount72h = 5
				return s
			}(),
			wantTier:   Flaky,
			wantReason: reasonPromotionBlockedSamples,
		},
		{
			name: "flaky recovery blocked by short window coverage",
			stats: func() WindowStats {
				s := withShortAvailability(healthy(Flaky), 0.95)
				s.NodeAge = 71 * time.Hour
				return s
			}(),
			wantTier:   Flaky,
			wantReason: reasonPromotionBlockedWindow,
		},
		{
			name: "flaky recovery blocked by dwell",
			stats: func() WindowStats {
				s := withShortAvailability(healthy(Flaky), 0.95)
				s.TierAge = cfg.FlakyDwell - time.Nanosecond
				return s
			}(),
			wantTier:   Flaky,
			wantReason: reasonPromotionBlockedDwell,
		},
		{
			name: "flaky recovers at exact dwell boundary",
			stats: func() WindowStats {
				s := withShortAvailability(healthy(Flaky), 0.95)
				s.TierAge = cfg.FlakyDwell
				return s
			}(),
			wantTier:   Probation,
			wantReason: reasonRecoverySignal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Evaluate(cfg, testNow, tt.stats)
			if got.Tier != tt.wantTier {
				t.Fatalf("tier = %q, want %q", got.Tier, tt.wantTier)
			}
			wantChange := tt.stats.CurrentTier != tt.wantTier
			if got.Changed != wantChange {
				t.Fatalf("changed = %v, want %v", got.Changed, wantChange)
			}
			if got.Reason != tt.wantReason {
				t.Fatalf("reason = %q, want %q", got.Reason, tt.wantReason)
			}
		})
	}
}

func TestAvailabilityRequiresWindowCounts(t *testing.T) {
	cfg := testConfig()

	// Availability is derived from counts when the fraction is omitted.
	s := healthy(Probation)
	s.Availability72h = 0
	s.ProbeCount72h = 100
	s.SuccessCount72h = 85
	if got := Evaluate(cfg, testNow, s); got.Tier != Good {
		t.Fatalf("derived availability: tier = %q, want %q", got.Tier, Good)
	}

	// An availability fraction without probe counts is not enough evidence.
	s = healthy(Probation)
	s.ProbeCount72h = 0
	s.SuccessCount72h = 0
	s.Availability72h = 1
	got := Evaluate(cfg, testNow, s)
	if got.Tier != Probation || got.Changed {
		t.Fatalf("missing counts: tier = %q changed = %v, want probation unchanged", got.Tier, got.Changed)
	}
}

func TestDeathThresholdsDisabledWhenZero(t *testing.T) {
	cfg := testConfig()
	cfg.DeadConsecutiveFailures = 0
	cfg.DeadSustainDuration = 0

	s := withLongAvailability(withShortAvailability(healthy(Good), 0.85), 0.90)
	s.ConsecutiveFailures = 100
	s.FailureStreak = 100 * day
	s.LastProbeOK = false

	got := Evaluate(cfg, testNow, s)
	if got.Tier != Good || got.Changed {
		t.Fatalf("tier = %q changed = %v, want good unchanged", got.Tier, got.Changed)
	}
}

func TestNextProbeIn(t *testing.T) {
	cfg := testConfig()

	tests := []struct {
		name  string
		stats WindowStats
		want  time.Duration
	}{
		{"core stays", healthy(Core), 5 * time.Minute},
		{"good stays", withLongAvailability(withShortAvailability(healthy(Good), 0.85), 0.90), 15 * time.Minute},
		{"probation stays", withShortAvailability(healthy(Probation), 0.20), 30 * time.Minute},
		{"flaky stays", withShortAvailability(healthy(Flaky), 0.50), 6 * time.Hour},
		{"probation promotes", healthy(Probation), 15 * time.Minute},
		{"good promotes", healthy(Good), 5 * time.Minute},
		{"flaky recovers", withShortAvailability(healthy(Flaky), 0.95), 30 * time.Minute},
		{"death transition uses backoff", withDeadSignals(withShortAvailability(healthy(Good), 0.50)), 24 * time.Hour},
		{"dead backoff 2d", deadStats(5*day, 11), 2 * day},
		{"dead backoff 4d", deadStats(5*day, 12), 4 * day},
		{"dead backoff capped at 7d", deadStats(5*day, 13), 7 * day},
		{"dead backoff stays capped", deadStats(5*day, 20), 7 * day},
		{"dead recovers", func() WindowStats { s := deadStats(5*day, 10); s.LastProbeOK = true; return s }(), 30 * time.Minute},
		{"dead archives", deadStats(30*day, 10), 0},
		{"archived has no probe", healthy(Archived), 0},
		{"unknown tier has no probe", WindowStats{CurrentTier: Tier("mystery")}, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Evaluate(cfg, testNow, tt.stats)
			if got.NextProbeIn != tt.want {
				t.Fatalf("next probe in %s, want %s (tier %q, reason %q)", got.NextProbeIn, tt.want, got.Tier, got.Reason)
			}
		})
	}
}

func TestProbeJitterWithinBounds(t *testing.T) {
	cfg := DefaultConfig() // 10% jitter

	got := Evaluate(cfg, testNow, healthy(Core))
	lower := time.Duration(float64(cfg.CoreProbeInterval) * (1 - cfg.ProbeJitter))
	upper := time.Duration(float64(cfg.CoreProbeInterval) * (1 + cfg.ProbeJitter))
	if got.NextProbeIn < lower || got.NextProbeIn > upper {
		t.Fatalf("core jitter = %s, want within [%s, %s]", got.NextProbeIn, lower, upper)
	}

	got = Evaluate(cfg, testNow, deadStats(5*day, 10))
	if got.NextProbeIn < cfg.DeadProbeMinInterval || got.NextProbeIn > cfg.DeadProbeMaxInterval {
		t.Fatalf("dead jitter = %s, want within [%s, %s]",
			got.NextProbeIn, cfg.DeadProbeMinInterval, cfg.DeadProbeMaxInterval)
	}
}

func TestNoOscillation(t *testing.T) {
	cfg := testConfig()

	// A Good node just below the Flaky ceiling is downgraded immediately.
	s := withShortAvailability(healthy(Good), 0.79)
	got := Evaluate(cfg, testNow, s)
	if got.Tier != Flaky {
		t.Fatalf("step 1 tier = %q, want flaky", got.Tier)
	}

	// It recovers immediately, but the Flaky dwell prevents a bounce back.
	s.CurrentTier = Flaky
	s.TierAge = time.Minute
	s = withShortAvailability(s, 0.95)
	got = Evaluate(cfg, testNow, s)
	if got.Tier != Flaky || got.Reason != reasonPromotionBlockedDwell {
		t.Fatalf("step 2 tier = %q reason = %q, want flaky blocked by dwell", got.Tier, got.Reason)
	}

	// After the Flaky dwell it can only reach Probation, not Good directly.
	s.TierAge = cfg.FlakyDwell
	got = Evaluate(cfg, testNow, s)
	if got.Tier != Probation {
		t.Fatalf("step 3 tier = %q, want probation", got.Tier)
	}

	// Probation has its own dwell before Good.
	s.CurrentTier = Probation
	s.TierAge = time.Minute
	got = Evaluate(cfg, testNow, s)
	if got.Tier != Probation || got.Reason != reasonPromotionBlockedDwell {
		t.Fatalf("step 4 tier = %q reason = %q, want probation blocked by dwell", got.Tier, got.Reason)
	}

	s.TierAge = cfg.ProbationDwell
	got = Evaluate(cfg, testNow, s)
	if got.Tier != Good {
		t.Fatalf("step 5 tier = %q, want good", got.Tier)
	}

	// A fresh drop still downgrades fast; only promotions are slow.
	s.CurrentTier = Good
	s.TierAge = time.Minute
	s = withShortAvailability(s, 0.79)
	got = Evaluate(cfg, testNow, s)
	if got.Tier != Flaky {
		t.Fatalf("step 6 tier = %q, want flaky (fast downgrade)", got.Tier)
	}
}

func TestScorePerfect(t *testing.T) {
	cfg := testConfig()
	s := healthy(Core)
	s.P95Latency = cfg.LatencyBest
	s.Jitter = cfg.JitterBest
	s.ThroughputBps = cfg.ThroughputBest
	s.NodeAge = cfg.AgeFull

	if got := Score(cfg, s); got != 100 {
		t.Fatalf("score = %v, want 100", got)
	}
}

func TestScoreWorst(t *testing.T) {
	cfg := testConfig()
	s := WindowStats{
		ProbeCount72h:   100,
		SuccessCount72h: 0,
		Availability72h: 0,
		P95Latency:      2 * time.Second,
		Jitter:          time.Second,
		ThroughputBps:   1,
		NodeAge:         time.Nanosecond,
	}

	got := Score(cfg, s)
	if got < 0 || got > 1e-6 {
		t.Fatalf("score = %v, want near 0", got)
	}
}

func TestScoreMissingDataIsNeutral(t *testing.T) {
	cfg := testConfig()
	s := WindowStats{
		ProbeCount72h:   100,
		SuccessCount72h: 50,
		Availability72h: 0.5,
		// P95Latency, Jitter, ThroughputBps and NodeAge are all missing.
	}

	// 0.5 availability = 20 points; four neutral factors = 30 points.
	if got := Score(cfg, s); math.Abs(got-50) > 1e-9 {
		t.Fatalf("score = %v, want 50", got)
	}
}

func TestScoreAvailabilityWindowPreference(t *testing.T) {
	cfg := testConfig()

	shortOnly := WindowStats{
		ProbeCount72h:   100,
		SuccessCount72h: 100,
		Availability72h: 1,
	}
	if got := Score(cfg, shortOnly); math.Abs(got-70) > 1e-9 {
		t.Fatalf("72h fallback score = %v, want 70", got)
	}

	both := WindowStats{
		ProbeCount72h:   100,
		SuccessCount72h: 100,
		Availability72h: 1,
		ProbeCount7d:    100,
		SuccessCount7d:  50,
		Availability7d:  0.5,
	}
	if got := Score(cfg, both); math.Abs(got-50) > 1e-9 {
		t.Fatalf("7d preference score = %v, want 50", got)
	}
}

func TestScoreBounds(t *testing.T) {
	cfg := testConfig()

	cases := []WindowStats{
		{},
		{
			ProbeCount72h:   100,
			SuccessCount72h: 200,
			Availability72h: 2,
			P95Latency:      -time.Second,
			Jitter:          -time.Second,
			ThroughputBps:   -1,
			NodeAge:         -time.Second,
		},
		{
			ProbeCount7d:   10,
			SuccessCount7d: 0,
			Availability7d: 0,
			P95Latency:     time.Hour,
			Jitter:         time.Hour,
			ThroughputBps:  1 << 62,
			NodeAge:        1000 * day,
		},
		{
			Availability72h: -1,
		},
	}

	for i, s := range cases {
		got := Score(cfg, s)
		if got < 0 || got > 100 {
			t.Fatalf("case %d score = %v, want within [0,100]", i, got)
		}
	}
}

func TestScoreDoesNotChangeTier(t *testing.T) {
	cfg := testConfig()
	s := healthy(Good)

	before := Evaluate(cfg, testNow, s)
	_ = Score(cfg, s)
	after := Evaluate(cfg, testNow, s)

	if before != after {
		t.Fatalf("evaluate changed after score: before %+v after %+v", before, after)
	}
	if s.CurrentTier != Good {
		t.Fatalf("input tier changed to %q", s.CurrentTier)
	}
}

func TestScoreWeightsNormalized(t *testing.T) {
	cfg := testConfig()
	cfg.ScoreWeightAvailability = 1
	cfg.ScoreWeightLatency = 1
	cfg.ScoreWeightJitter = 1
	cfg.ScoreWeightThroughput = 1
	cfg.ScoreWeightAge = 1

	s := healthy(Core)
	s.P95Latency = cfg.LatencyBest
	s.Jitter = cfg.JitterBest
	s.ThroughputBps = cfg.ThroughputBest
	s.NodeAge = cfg.AgeFull

	if got := Score(cfg, s); got != 100 {
		t.Fatalf("score with normalized weights = %v, want 100", got)
	}
}

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()

	intervals := []struct {
		name string
		got  time.Duration
		want time.Duration
	}{
		{"core light", cfg.CoreProbeInterval, 5 * time.Minute},
		{"core speed", cfg.CoreSpeedtestInterval, day},
		{"good", cfg.GoodProbeInterval, 15 * time.Minute},
		{"probation", cfg.ProbationProbeInterval, 30 * time.Minute},
		{"flaky", cfg.FlakyProbeInterval, 6 * time.Hour},
		{"dead min", cfg.DeadProbeMinInterval, day},
		{"dead max", cfg.DeadProbeMaxInterval, 7 * day},
		{"short window", cfg.ShortWindow, 72 * time.Hour},
		{"long window", cfg.LongWindow, 7 * day},
		{"dead sustain", cfg.DeadSustainDuration, 24 * time.Hour},
		{"archive", cfg.ArchiveAfterDead, 30 * day},
	}
	for _, tt := range intervals {
		if tt.got != tt.want {
			t.Errorf("%s = %s, want %s", tt.name, tt.got, tt.want)
		}
	}

	if cfg.GoodAvailability != 0.80 ||
		cfg.CoreAvailability != 0.95 ||
		cfg.FlakyMinAvailability != 0.30 ||
		cfg.FlakyMaxAvailability != 0.80 {
		t.Errorf("availability thresholds = %v/%v/%v/%v, want 0.80/0.95/0.30/0.80",
			cfg.GoodAvailability, cfg.CoreAvailability,
			cfg.FlakyMinAvailability, cfg.FlakyMaxAvailability)
	}
	if cfg.DeadConsecutiveFailures != 10 {
		t.Errorf("dead failures = %d, want 10", cfg.DeadConsecutiveFailures)
	}
	if cfg.ProbeJitter != 0.10 {
		t.Errorf("jitter = %v, want 0.10", cfg.ProbeJitter)
	}

	for _, d := range []struct {
		name string
		got  time.Duration
	}{
		{"probation dwell", cfg.ProbationDwell},
		{"good dwell", cfg.GoodDwell},
		{"core dwell", cfg.CoreDwell},
		{"flaky dwell", cfg.FlakyDwell},
	} {
		if d.got <= 0 {
			t.Errorf("%s = %s, want positive", d.name, d.got)
		}
	}

	weightSum := cfg.ScoreWeightAvailability +
		cfg.ScoreWeightLatency +
		cfg.ScoreWeightJitter +
		cfg.ScoreWeightThroughput +
		cfg.ScoreWeightAge
	if weightSum != 100 {
		t.Errorf("score weight sum = %v, want 100", weightSum)
	}

	probeIntervals := []struct {
		tier Tier
		want time.Duration
	}{
		{Core, 5 * time.Minute},
		{Good, 15 * time.Minute},
		{Probation, 30 * time.Minute},
		{Flaky, 6 * time.Hour},
		{Dead, day},
		{Archived, 0},
		{Tier("unknown"), 0},
	}
	for _, tt := range probeIntervals {
		if got := cfg.ProbeInterval(tt.tier); got != tt.want {
			t.Errorf("ProbeInterval(%q) = %s, want %s", tt.tier, got, tt.want)
		}
	}
}

func TestTierValues(t *testing.T) {
	tiers := map[Tier]string{
		Core:      "core",
		Good:      "good",
		Probation: "probation",
		Flaky:     "flaky",
		Dead:      "dead",
		Archived:  "archived",
	}
	for tier, want := range tiers {
		if string(tier) != want {
			t.Errorf("tier %q = %q, want %q", tier, string(tier), want)
		}
	}
}
