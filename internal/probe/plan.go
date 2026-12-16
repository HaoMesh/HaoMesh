package probe

import (
	"sort"
	"strings"
)

// Probe planning is deliberately a pure decision layer: it has no database,
// network or clock dependencies. The worker supplies the owner-source and
// global budget remaining bytes it knows about, together with the levels it
// would like to run, and receives the levels that may actually run plus the
// bytes it should reserve before each one.
//
// A plan never mutates node quality. Levels skipped for budget, isolation,
// no_speedtest or policy are skipped observations; the worker must not feed
// them into consecutive failures or tier transitions.

// Additional stable skip codes produced by BuildPlan. They have the same
// meaning as probe Result error codes so a future worker can persist them
// directly. ErrorCodeIsolationRequired already lives in probe.go.
const (
	// ErrorCodeNoSpeedtestSkipped marks L3 skipped because the owner source
	// opted out of speed tests. It is a skip, not a quality failure.
	ErrorCodeNoSpeedtestSkipped = "no_speedtest_skipped"
	// ErrorCodeProbeBudgetExhausted marks a level skipped before dialing
	// because the source or global probe budget could not cover its estimate.
	// The node keeps its current quality and tier.
	ErrorCodeProbeBudgetExhausted = "probe_budget_exhausted"
	// ErrorCodeLevelDisabled marks a requested level that policy does not
	// permit: an unknown level, L3 for T4 unless explicitly enabled, or L3
	// below the configured minimum tier.
	ErrorCodeLevelDisabled = "level_disabled"
)

// DefaultL3MinTier is the minimum node tier for L3 when PlanInput.L3MinTier is
// empty. L3 needs a meaningful throughput measurement, so probation and lower
// tiers do not run it by default.
const DefaultL3MinTier = "good"

// ExecutionLocation is where the caller intends to run the probe. T3/T4
// targets may only be probed in the sandbox; the planner fails closed for any
// other location.
type ExecutionLocation string

const (
	LocationWorker  ExecutionLocation = "worker"
	LocationSandbox ExecutionLocation = "sandbox"
)

// BudgetAllowance is the remaining budget for one scope. Unlimited bypasses
// the scope; otherwise RemainingBytes is the number of bytes still available.
// A finite zero or negative value means the scope is exhausted. Configuring a
// zero limit as "unlimited" is the caller's responsibility (it should set
// Unlimited instead).
type BudgetAllowance struct {
	Unlimited      bool
	RemainingBytes int64
}

// LevelEstimates holds the conservative per-probe byte estimates used for
// budget admission. L0 is accepted for completeness but is never charged:
// L0 has no application payload and is always allowed without budget.
type LevelEstimates struct {
	L0 int64
	L1 int64
	L2 int64
	L3 int64
}

// Bytes returns the billable estimate for level. L0 and unknown levels cost
// zero; negative estimates are treated as zero.
func (e LevelEstimates) Bytes(level int) int64 {
	var n int64
	switch level {
	case LevelL0:
		return 0
	case LevelL1:
		n = e.L1
	case LevelL2:
		n = e.L2
	case LevelL3:
		n = e.L3
	default:
		return 0
	}
	if n < 0 {
		return 0
	}
	return n
}

// PlannedLevel is the decision for one requested probe level.
type PlannedLevel struct {
	Level        int
	Allowed      bool
	SkipReason   string
	ReserveBytes int64
}

// ProbePlan is the pure outcome of BuildPlan. Levels contains one entry for
// each distinct requested level in ascending order, including denied levels.
type ProbePlan struct {
	Levels         []PlannedLevel
	AllowedLevels  []int
	ReserveBytes   int64
	ReserveByLevel [4]int64
	// BudgetDegraded is true when at least one level was skipped because the
	// remaining budget could not cover its estimate. The node must be treated
	// as degraded, never as failed.
	BudgetDegraded bool
}

// BuildPlan decides which requested probe levels may run for one node. It is
// pure: it does not read configuration, the database, the network or the
// clock, and it never mutates its input.
func BuildPlan(in PlanInput) ProbePlan {
	levels := normalizeLevels(in.RequestedLevels)
	plan := ProbePlan{
		Levels:        make([]PlannedLevel, 0, len(levels)),
		AllowedLevels: make([]int, 0, len(levels)),
	}

	trust := normalizeTrust(in.TrustClass)
	minRank, minRankOK := l3MinRank(in.L3MinTier)
	allowance := budgetAllowance{source: in.SourceBudget, global: in.GlobalBudget}

	for _, level := range levels {
		decision := PlannedLevel{Level: level}
		switch {
		case level < LevelL0 || level > LevelL3:
			decision.SkipReason = ErrorCodeLevelDisabled
		case trust.requiresSandbox() && !isSandbox(in.Location):
			// T3/T4 (and unknown trust) never run in the control plane. The
			// location gate applies to L0 as well: a worker-side dial is the
			// exact network path the sandbox exists to remove.
			decision.SkipReason = ErrorCodeIsolationRequired
		case level == LevelL0:
			// L0 is near-zero bytes and is the liveness signal, so it is never
			// disabled by budget, tier or no_speedtest.
			decision.Allowed = true
		case level == LevelL3 && in.NoSpeedtest:
			decision.SkipReason = ErrorCodeNoSpeedtestSkipped
		case level == LevelL3 && !l3Allowed(trust, in.Tier, minRank, minRankOK, in.AllowT4L3):
			decision.SkipReason = ErrorCodeLevelDisabled
		default:
			estimate := in.Estimates.Bytes(level)
			if !allowance.canReserve(estimate) {
				decision.SkipReason = ErrorCodeProbeBudgetExhausted
				plan.BudgetDegraded = true
				break
			}
			allowance.reserve(estimate)
			decision.Allowed = true
			decision.ReserveBytes = estimate
			plan.ReserveByLevel[level] = estimate
			plan.ReserveBytes += estimate
		}

		plan.Levels = append(plan.Levels, decision)
		if decision.Allowed {
			plan.AllowedLevels = append(plan.AllowedLevels, level)
		}
	}

	return plan
}

// PlanInput is the full pure input for BuildPlan. Tier and TrustClass are the
// stored string values ("core"/"good"/... and "T0".."T4").
type PlanInput struct {
	Tier       string
	TrustClass string
	// NoSpeedtest is the owner source's opt-out. It only skips L3.
	NoSpeedtest bool
	Location    ExecutionLocation
	// RequestedLevels is the set the caller wants to consider, normally built
	// from the enabled-level configuration. Duplicates are removed and the
	// levels are evaluated in ascending order so a budget shortfall degrades
	// to lower levels instead of failing the node. An empty list requests
	// nothing (in particular, L0 is not implied).
	RequestedLevels []int
	Estimates       LevelEstimates
	SourceBudget    BudgetAllowance
	GlobalBudget    BudgetAllowance
	// L3MinTier overrides DefaultL3MinTier. An unrecognized value disables L3
	// (fail closed) rather than silently falling back.
	L3MinTier string
	// AllowT4L3 explicitly enables L3 for T4. It is false by default; even
	// when true, no_speedtest and the minimum tier still apply.
	AllowT4L3 bool
}

// Allowed reports whether level is both requested and allowed.
func (p ProbePlan) Allowed(level int) bool {
	for _, decision := range p.Levels {
		if decision.Level == level {
			return decision.Allowed
		}
	}
	return false
}

// SkipReason returns the stable skip code for a requested level, or an empty
// string when the level is allowed or was not requested.
func (p ProbePlan) SkipReason(level int) string {
	for _, decision := range p.Levels {
		if decision.Level == level {
			return decision.SkipReason
		}
	}
	return ""
}

type budgetAllowance struct {
	source BudgetAllowance
	global BudgetAllowance
}

func (b *budgetAllowance) canReserve(bytes int64) bool {
	if bytes <= 0 {
		return true
	}
	if !b.source.Unlimited && b.source.RemainingBytes < bytes {
		return false
	}
	if !b.global.Unlimited && b.global.RemainingBytes < bytes {
		return false
	}
	return true
}

func (b *budgetAllowance) reserve(bytes int64) {
	if bytes <= 0 {
		return
	}
	if !b.source.Unlimited {
		b.source.RemainingBytes -= bytes
	}
	if !b.global.Unlimited {
		b.global.RemainingBytes -= bytes
	}
}

type trustClass int

const (
	trustUnknown trustClass = iota
	trustT0
	trustT1
	trustT2
	trustT3
	trustT4
)

func normalizeTrust(s string) trustClass {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "T0":
		return trustT0
	case "T1":
		return trustT1
	case "T2":
		return trustT2
	case "T3":
		return trustT3
	case "T4":
		return trustT4
	default:
		return trustUnknown
	}
}

func (t trustClass) requiresSandbox() bool {
	switch t {
	case trustT3, trustT4, trustUnknown:
		return true
	default:
		return false
	}
}

func isSandbox(location ExecutionLocation) bool {
	return strings.EqualFold(string(location), string(LocationSandbox))
}

// l3Allowed applies the non-budget L3 policy: trust and minimum tier.
func l3Allowed(trust trustClass, tier string, minRank int, minRankOK bool, allowT4L3 bool) bool {
	switch trust {
	case trustT3:
		// Curated public sources may speed test when requested.
	case trustT4:
		if !allowT4L3 {
			return false
		}
	case trustT0, trustT1, trustT2:
		// Allowed subject to tier.
	default:
		// Unknown trust fails closed.
		return false
	}

	if !minRankOK {
		return false
	}
	rank, ok := tierRank(tier)
	return ok && rank >= minRank
}

// l3MinRank resolves the configured minimum tier. Empty means the documented
// default; an unknown tier name disables L3 instead of guessing.
func l3MinRank(name string) (int, bool) {
	if strings.TrimSpace(name) == "" {
		name = DefaultL3MinTier
	}
	return tierRank(name)
}

func tierRank(name string) (int, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "archived":
		return 0, true
	case "dead":
		return 1, true
	case "flaky":
		return 2, true
	case "probation":
		return 3, true
	case "good":
		return 4, true
	case "core":
		return 5, true
	default:
		return 0, false
	}
}

// normalizeLevels removes duplicates and sorts ascending. Invalid levels are
// kept so BuildPlan can report them as level_disabled deterministically.
func normalizeLevels(levels []int) []int {
	if len(levels) == 0 {
		return nil
	}
	seen := make(map[int]struct{}, len(levels))
	out := make([]int, 0, len(levels))
	for _, level := range levels {
		if _, ok := seen[level]; ok {
			continue
		}
		seen[level] = struct{}{}
		out = append(out, level)
	}
	sort.Ints(out)
	return out
}
