package model

import "time"

// TierTransition is one persisted node tier change.
type TierTransition struct {
	ID          int64
	TenantID    string
	NodeID      string
	FromTier    string
	ToTier      string
	Reason      string
	WindowStart *time.Time
	WindowEnd   *time.Time
	CreatedAt   time.Time
}

// TierCount is one tier's node count in the probe overview.
type TierCount struct {
	Tier  string
	Count int
}

// ScheduleStateCount is one probe schedule state's row count.
type ScheduleStateCount struct {
	State string
	Count int
}

// ProbeOverview is the aggregate probe health snapshot for one tenant.
type ProbeOverview struct {
	TierCounts        []TierCount
	ScheduleStates    []ScheduleStateCount
	DueCount          int
	QueueLagSeconds   int
	Probes24h         int
	SuccessRate24h    float64
	P95LatencyMS      *float64
	RecentResults     []ProbeResult
	RecentTransitions []TierTransition
}
