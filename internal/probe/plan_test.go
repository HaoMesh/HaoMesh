package probe

import (
	"reflect"
	"testing"
)

func unlimited() BudgetAllowance {
	return BudgetAllowance{Unlimited: true}
}

func limited(bytes int64) BudgetAllowance {
	return BudgetAllowance{RemainingBytes: bytes}
}

func allLevels() []int {
	return []int{LevelL0, LevelL1, LevelL2, LevelL3}
}

func estimate(l1, l2, l3 int64) LevelEstimates {
	return LevelEstimates{L1: l1, L2: l2, L3: l3}
}

func decisionFor(t *testing.T, plan ProbePlan, level int) PlannedLevel {
	t.Helper()
	for _, decision := range plan.Levels {
		if decision.Level == level {
			return decision
		}
	}
	t.Fatalf("level %d not present in plan: %+v", level, plan.Levels)
	return PlannedLevel{}
}

func allowedLevels(plan ProbePlan) []int {
	out := make([]int, len(plan.AllowedLevels))
	copy(out, plan.AllowedLevels)
	return out
}

func TestBuildPlanL0AlwaysAllowed(t *testing.T) {
	tests := []struct {
		name string
		in   PlanInput
	}{
		{
			name: "exhausted budget, dead tier, no speedtest",
			in: PlanInput{
				Tier:            "dead",
				TrustClass:      "T1",
				NoSpeedtest:     true,
				Location:        LocationWorker,
				RequestedLevels: []int{LevelL0},
				Estimates:       estimate(100, 200, 300),
				SourceBudget:    limited(0),
				GlobalBudget:    limited(0),
			},
		},
		{
			name: "T4 in sandbox with no budget",
			in: PlanInput{
				Tier:            "archived",
				TrustClass:      "T4",
				NoSpeedtest:     true,
				Location:        LocationSandbox,
				RequestedLevels: []int{LevelL0},
				SourceBudget:    limited(0),
				GlobalBudget:    limited(0),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := BuildPlan(tt.in)
			decision := decisionFor(t, plan, LevelL0)
			if !decision.Allowed || decision.SkipReason != "" {
				t.Fatalf("L0 must always be allowed, got %+v", decision)
			}
			if decision.ReserveBytes != 0 || plan.ReserveBytes != 0 || plan.BudgetDegraded {
				t.Fatalf("L0 must not consume budget or degrade: %+v", plan)
			}
		})
	}
}

func TestBuildPlanLocationIsolation(t *testing.T) {
	tests := []struct {
		name      string
		trust     string
		location  ExecutionLocation
		tier      string
		allowT4L3 bool
		want      map[int]string // level -> skip reason; absent means allowed
	}{
		{
			name:     "T0 worker runs all levels",
			trust:    "T0",
			location: LocationWorker,
			tier:     "good",
			want:     map[int]string{},
		},
		{
			name:     "T2 sandbox runs all levels",
			trust:    "T2",
			location: LocationSandbox,
			tier:     "core",
			want:     map[int]string{},
		},
		{
			name:     "T3 worker is refused at every level",
			trust:    "T3",
			location: LocationWorker,
			tier:     "core",
			want: map[int]string{
				LevelL0: ErrorCodeIsolationRequired,
				LevelL1: ErrorCodeIsolationRequired,
				LevelL2: ErrorCodeIsolationRequired,
				LevelL3: ErrorCodeIsolationRequired,
			},
		},
		{
			name:     "T3 sandbox runs all levels",
			trust:    "T3",
			location: LocationSandbox,
			tier:     "core",
			want:     map[int]string{},
		},
		{
			name:     "T4 sandbox runs L0-L2 and disables L3 by default",
			trust:    "T4",
			location: LocationSandbox,
			tier:     "core",
			want:     map[int]string{LevelL3: ErrorCodeLevelDisabled},
		},
		{
			name:      "T4 sandbox L3 explicitly enabled",
			trust:     "T4",
			location:  LocationSandbox,
			tier:      "core",
			allowT4L3: true,
			want:      map[int]string{},
		},
		{
			name:     "lowercase trust still requires sandbox",
			trust:    "t3",
			location: LocationWorker,
			tier:     "core",
			want: map[int]string{
				LevelL0: ErrorCodeIsolationRequired,
				LevelL1: ErrorCodeIsolationRequired,
				LevelL2: ErrorCodeIsolationRequired,
				LevelL3: ErrorCodeIsolationRequired,
			},
		},
		{
			name:     "unknown trust fails closed in worker",
			trust:    "T9",
			location: LocationWorker,
			tier:     "core",
			want: map[int]string{
				LevelL0: ErrorCodeIsolationRequired,
				LevelL1: ErrorCodeIsolationRequired,
				LevelL2: ErrorCodeIsolationRequired,
				LevelL3: ErrorCodeIsolationRequired,
			},
		},
		{
			name:     "unknown trust in sandbox still disables L3",
			trust:    "T9",
			location: LocationSandbox,
			tier:     "core",
			want:     map[int]string{LevelL3: ErrorCodeLevelDisabled},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := BuildPlan(PlanInput{
				Tier:            tt.tier,
				TrustClass:      tt.trust,
				Location:        tt.location,
				RequestedLevels: allLevels(),
				Estimates:       estimate(100, 200, 300),
				SourceBudget:    unlimited(),
				GlobalBudget:    unlimited(),
				AllowT4L3:       tt.allowT4L3,
			})
			if len(plan.Levels) != 4 {
				t.Fatalf("want 4 decisions, got %+v", plan.Levels)
			}
			for _, decision := range plan.Levels {
				wantReason, wantDenied := tt.want[decision.Level]
				if wantDenied {
					if decision.Allowed || decision.SkipReason != wantReason {
						t.Errorf("level %d: want denied %q, got %+v", decision.Level, wantReason, decision)
					}
				} else if !decision.Allowed || decision.SkipReason != "" {
					t.Errorf("level %d: want allowed, got %+v", decision.Level, decision)
				}
			}
		})
	}
}

func TestBuildPlanNoSpeedtest(t *testing.T) {
	plan := BuildPlan(PlanInput{
		Tier:            "core",
		TrustClass:      "T1",
		NoSpeedtest:     true,
		Location:        LocationWorker,
		RequestedLevels: allLevels(),
		Estimates:       estimate(100, 200, 300),
		SourceBudget:    unlimited(),
		GlobalBudget:    unlimited(),
	})

	if got := allowedLevels(plan); !reflect.DeepEqual(got, []int{LevelL0, LevelL1, LevelL2}) {
		t.Fatalf("no_speedtest should keep L0-L2, got %v", got)
	}
	l3 := decisionFor(t, plan, LevelL3)
	if l3.Allowed || l3.SkipReason != ErrorCodeNoSpeedtestSkipped {
		t.Fatalf("L3 want %q, got %+v", ErrorCodeNoSpeedtestSkipped, l3)
	}
	if plan.ReserveBytes != 300 {
		t.Fatalf("reserve should exclude L3 estimate, got %d", plan.ReserveBytes)
	}
	if plan.ReserveByLevel[LevelL3] != 0 {
		t.Fatalf("L3 must not be reserved, got %d", plan.ReserveByLevel[LevelL3])
	}
	if plan.BudgetDegraded {
		t.Fatal("no_speedtest is a policy skip, not budget degradation")
	}

	withSpeed := BuildPlan(PlanInput{
		Tier:            "core",
		TrustClass:      "T1",
		NoSpeedtest:     false,
		Location:        LocationWorker,
		RequestedLevels: allLevels(),
		Estimates:       estimate(100, 200, 300),
		SourceBudget:    unlimited(),
		GlobalBudget:    unlimited(),
	})
	if !withSpeed.Allowed(LevelL3) {
		t.Fatalf("L3 should be allowed when speed tests are enabled: %+v", withSpeed.Levels)
	}

	// no_speedtest is reported even when the source would otherwise be
	// eligible for an explicitly enabled T4 speed test.
	t4 := BuildPlan(PlanInput{
		Tier:            "core",
		TrustClass:      "T4",
		NoSpeedtest:     true,
		Location:        LocationSandbox,
		RequestedLevels: []int{LevelL3},
		SourceBudget:    unlimited(),
		GlobalBudget:    unlimited(),
		AllowT4L3:       true,
	})
	if got := decisionFor(t, t4, LevelL3); got.SkipReason != ErrorCodeNoSpeedtestSkipped {
		t.Fatalf("want %q, got %+v", ErrorCodeNoSpeedtestSkipped, got)
	}
}

func TestBuildPlanL3Policy(t *testing.T) {
	tests := []struct {
		name      string
		tier      string
		trust     string
		minTier   string
		allowT4L3 bool
		want      bool
		reason    string
	}{
		{name: "core tier", tier: "core", trust: "T1", want: true},
		{name: "good tier", tier: "good", trust: "T1", want: true},
		{name: "probation tier", tier: "probation", trust: "T1", want: false, reason: ErrorCodeLevelDisabled},
		{name: "flaky tier", tier: "flaky", trust: "T1", want: false, reason: ErrorCodeLevelDisabled},
		{name: "dead tier", tier: "dead", trust: "T1", want: false, reason: ErrorCodeLevelDisabled},
		{name: "empty tier fails closed", tier: "", trust: "T1", want: false, reason: ErrorCodeLevelDisabled},
		{name: "unknown tier fails closed", tier: "great", trust: "T1", want: false, reason: ErrorCodeLevelDisabled},
		{name: "probation minimum", tier: "probation", trust: "T1", minTier: "probation", want: true},
		{name: "core minimum excludes good", tier: "good", trust: "T1", minTier: "core", want: false, reason: ErrorCodeLevelDisabled},
		{name: "unknown minimum fails closed", tier: "core", trust: "T1", minTier: "great", want: false, reason: ErrorCodeLevelDisabled},
		{name: "T4 default disabled", tier: "core", trust: "T4", want: false, reason: ErrorCodeLevelDisabled},
		{name: "T4 explicitly enabled", tier: "core", trust: "T4", allowT4L3: true, want: true},
		{name: "unknown trust disabled", tier: "core", trust: "T9", allowT4L3: true, want: false, reason: ErrorCodeLevelDisabled},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := BuildPlan(PlanInput{
				Tier:            tt.tier,
				TrustClass:      tt.trust,
				Location:        LocationSandbox,
				RequestedLevels: []int{LevelL3},
				Estimates:       estimate(100, 200, 300),
				SourceBudget:    unlimited(),
				GlobalBudget:    unlimited(),
				L3MinTier:       tt.minTier,
				AllowT4L3:       tt.allowT4L3,
			})
			decision := decisionFor(t, plan, LevelL3)
			if decision.Allowed != tt.want {
				t.Fatalf("allowed=%v want %v (%+v)", decision.Allowed, tt.want, decision)
			}
			if !tt.want && decision.SkipReason != tt.reason {
				t.Fatalf("skip reason %q want %q", decision.SkipReason, tt.reason)
			}
		})
	}
}

func TestBuildPlanBudget(t *testing.T) {
	tests := []struct {
		name        string
		source      BudgetAllowance
		global      BudgetAllowance
		estimates   LevelEstimates
		requested   []int
		wantAllow   []int
		wantReserve int64
		wantByLevel [4]int64
		wantDegrade bool
	}{
		{
			name:        "unlimited budgets allow every level",
			source:      unlimited(),
			global:      unlimited(),
			estimates:   estimate(100, 200, 300),
			requested:   allLevels(),
			wantAllow:   allLevels(),
			wantReserve: 600,
			wantByLevel: [4]int64{0, 100, 200, 300},
		},
		{
			name:        "finite budget exactly covers the plan",
			source:      limited(600),
			global:      unlimited(),
			estimates:   estimate(100, 200, 300),
			requested:   allLevels(),
			wantAllow:   allLevels(),
			wantReserve: 600,
			wantByLevel: [4]int64{0, 100, 200, 300},
		},
		{
			name:        "one byte short degrades L3 only",
			source:      limited(599),
			global:      unlimited(),
			estimates:   estimate(100, 200, 300),
			requested:   allLevels(),
			wantAllow:   []int{LevelL0, LevelL1, LevelL2},
			wantReserve: 300,
			wantByLevel: [4]int64{0, 100, 200, 0},
			wantDegrade: true,
		},
		{
			name:        "global budget constrains while source is unlimited",
			source:      unlimited(),
			global:      limited(250),
			estimates:   estimate(100, 200, 300),
			requested:   allLevels(),
			wantAllow:   []int{LevelL0, LevelL1},
			wantReserve: 100,
			wantByLevel: [4]int64{0, 100, 0, 0},
			wantDegrade: true,
		},
		{
			name:        "source budget constrains while global is unlimited",
			source:      limited(250),
			global:      unlimited(),
			estimates:   estimate(100, 200, 300),
			requested:   allLevels(),
			wantAllow:   []int{LevelL0, LevelL1},
			wantReserve: 100,
			wantByLevel: [4]int64{0, 100, 0, 0},
			wantDegrade: true,
		},
		{
			name:        "zero finite budgets leave L0 only",
			source:      limited(0),
			global:      limited(0),
			estimates:   estimate(100, 200, 300),
			requested:   allLevels(),
			wantAllow:   []int{LevelL0},
			wantReserve: 0,
			wantByLevel: [4]int64{},
			wantDegrade: true,
		},
		{
			name:        "zero estimate is affordable even at zero budget",
			source:      limited(0),
			global:      limited(0),
			estimates:   estimate(0, 200, 300),
			requested:   allLevels(),
			wantAllow:   []int{LevelL0, LevelL1},
			wantReserve: 0,
			wantByLevel: [4]int64{},
			wantDegrade: true,
		},
		{
			name:        "budget exhaustion does not affect L0",
			source:      limited(0),
			global:      unlimited(),
			estimates:   estimate(100, 200, 300),
			requested:   []int{LevelL0},
			wantAllow:   []int{LevelL0},
			wantReserve: 0,
			wantByLevel: [4]int64{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := BuildPlan(PlanInput{
				Tier:            "core",
				TrustClass:      "T1",
				Location:        LocationWorker,
				RequestedLevels: tt.requested,
				Estimates:       tt.estimates,
				SourceBudget:    tt.source,
				GlobalBudget:    tt.global,
			})

			if got := allowedLevels(plan); !reflect.DeepEqual(got, tt.wantAllow) {
				t.Fatalf("allowed levels %v want %v", got, tt.wantAllow)
			}
			if plan.ReserveBytes != tt.wantReserve {
				t.Fatalf("reserve bytes %d want %d", plan.ReserveBytes, tt.wantReserve)
			}
			if plan.ReserveByLevel != tt.wantByLevel {
				t.Fatalf("reserve by level %v want %v", plan.ReserveByLevel, tt.wantByLevel)
			}
			if plan.BudgetDegraded != tt.wantDegrade {
				t.Fatalf("budget degraded %v want %v", plan.BudgetDegraded, tt.wantDegrade)
			}

			// Any requested metered level that did not fit must carry the
			// budget code; L0 never does.
			for _, level := range tt.requested {
				if level == LevelL0 {
					continue
				}
				decision := decisionFor(t, plan, level)
				if !decision.Allowed && decision.SkipReason == ErrorCodeProbeBudgetExhausted {
					if decision.ReserveBytes != 0 {
						t.Fatalf("skipped level %d reserved bytes", level)
					}
				}
			}
		})
	}
}

func TestBuildPlanRequestedLevels(t *testing.T) {
	base := PlanInput{
		Tier:         "core",
		TrustClass:   "T1",
		Location:     LocationWorker,
		Estimates:    estimate(100, 200, 300),
		SourceBudget: unlimited(),
		GlobalBudget: unlimited(),
	}

	t.Run("no requested levels", func(t *testing.T) {
		plan := BuildPlan(base)
		if len(plan.Levels) != 0 || len(plan.AllowedLevels) != 0 || plan.ReserveBytes != 0 {
			t.Fatalf("empty request should produce an empty plan: %+v", plan)
		}
	})

	t.Run("duplicates are removed and levels sorted", func(t *testing.T) {
		in := base
		in.RequestedLevels = []int{LevelL2, LevelL1, LevelL1, LevelL0, LevelL3}
		plan := BuildPlan(in)
		got := make([]int, 0, len(plan.Levels))
		for _, decision := range plan.Levels {
			got = append(got, decision.Level)
		}
		if !reflect.DeepEqual(got, allLevels()) {
			t.Fatalf("decision order %v want %v", got, allLevels())
		}
		if plan.ReserveBytes != 600 {
			t.Fatalf("duplicate L1 must be charged once, reserve=%d", plan.ReserveBytes)
		}
	})

	t.Run("invalid levels are disabled", func(t *testing.T) {
		in := base
		in.RequestedLevels = []int{-1, 4}
		plan := BuildPlan(in)
		for _, level := range []int{-1, 4} {
			decision := decisionFor(t, plan, level)
			if decision.Allowed || decision.SkipReason != ErrorCodeLevelDisabled {
				t.Fatalf("invalid level %d: %+v", level, decision)
			}
		}
		if plan.ReserveBytes != 0 {
			t.Fatalf("invalid levels must not reserve, got %d", plan.ReserveBytes)
		}
	})

	t.Run("partial request reports only requested levels", func(t *testing.T) {
		in := base
		in.RequestedLevels = []int{LevelL1, LevelL3}
		plan := BuildPlan(in)
		if got := allowedLevels(plan); !reflect.DeepEqual(got, []int{LevelL1, LevelL3}) {
			t.Fatalf("allowed %v", got)
		}
		if plan.Allowed(LevelL0) {
			t.Fatal("unrequested L0 must not appear allowed")
		}
		if plan.ReserveBytes != 400 {
			t.Fatalf("reserve %d want 400", plan.ReserveBytes)
		}
	})
}

func TestBuildPlanDoesNotMutateInput(t *testing.T) {
	in := PlanInput{
		Tier:            "good",
		TrustClass:      "T1",
		NoSpeedtest:     true,
		Location:        LocationWorker,
		RequestedLevels: []int{LevelL3, LevelL1, LevelL0, LevelL1},
		Estimates:       estimate(100, 200, 300),
		SourceBudget:    limited(250),
		GlobalBudget:    limited(150),
		L3MinTier:       "good",
	}
	want := in
	want.RequestedLevels = append([]int(nil), in.RequestedLevels...)

	plan := BuildPlan(in)

	if !reflect.DeepEqual(in, want) {
		t.Fatalf("input mutated:\n got %#v\nwant %#v", in, want)
	}
	if !reflect.DeepEqual(in.RequestedLevels, []int{LevelL3, LevelL1, LevelL0, LevelL1}) {
		t.Fatalf("requested levels mutated: %v", in.RequestedLevels)
	}

	// A plan contains only allow/skip decisions. Every denied level carries
	// one of the stable skip codes, never a quality-failure code.
	stable := map[string]bool{
		ErrorCodeNoSpeedtestSkipped:   true,
		ErrorCodeProbeBudgetExhausted: true,
		ErrorCodeIsolationRequired:    true,
		ErrorCodeLevelDisabled:        true,
	}
	for _, decision := range plan.Levels {
		if !decision.Allowed {
			if !stable[decision.SkipReason] {
				t.Fatalf("level %d has unstable skip reason %q", decision.Level, decision.SkipReason)
			}
		}
	}
}

func TestLevelEstimatesBytes(t *testing.T) {
	est := LevelEstimates{L0: 999, L1: 100, L2: -1, L3: 300}
	tests := map[int]int64{
		LevelL0: 0,
		LevelL1: 100,
		LevelL2: 0,
		LevelL3: 300,
		99:      0,
	}
	for level, want := range tests {
		if got := est.Bytes(level); got != want {
			t.Errorf("Bytes(%d)=%d want %d", level, got, want)
		}
	}
}

func TestProbePlanLookups(t *testing.T) {
	plan := BuildPlan(PlanInput{
		Tier:            "dead",
		TrustClass:      "T1",
		NoSpeedtest:     true,
		Location:        LocationWorker,
		RequestedLevels: []int{LevelL0, LevelL3},
		SourceBudget:    unlimited(),
		GlobalBudget:    unlimited(),
	})
	if !plan.Allowed(LevelL0) {
		t.Fatal("L0 should be allowed")
	}
	if plan.SkipReason(LevelL0) != "" {
		t.Fatalf("allowed level must have empty reason, got %q", plan.SkipReason(LevelL0))
	}
	if plan.Allowed(LevelL3) {
		t.Fatal("L3 should be skipped")
	}
	if got := plan.SkipReason(LevelL3); got != ErrorCodeNoSpeedtestSkipped {
		t.Fatalf("skip reason %q want %q", got, ErrorCodeNoSpeedtestSkipped)
	}
	if plan.Allowed(LevelL1) || plan.SkipReason(LevelL1) != "" {
		t.Fatal("unrequested level must not be reported as allowed or skipped")
	}
}
