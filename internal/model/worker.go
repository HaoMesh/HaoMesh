package model

import "time"

const (
	// PlatformVantageID is the single platform observation point.
	PlatformVantageID = "00000000-0000-0000-0000-0000000000a1"
	// SourceCategoryPaidSubscription marks paid subscription sources.
	SourceCategoryPaidSubscription = "paid_subscription"
)

// Tenant is one tenant record.
type Tenant struct {
	ID        string
	Name      string
	Slug      string
	Status    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ProbeTarget is the joined node/schedule row handed to a probe worker.
type ProbeTarget struct {
	NodeID              string
	TenantID            string
	Protocol            string
	Server              string
	Port                int
	Tier                string
	TrustClass          string
	Visibility          string
	SourceID            string
	SourceCategory      string
	NoSpeedtest         bool
	ProbeTrafficBudget  *int64
	Attempts            int
	ConsecutiveFailures int
	LeasedUntil         time.Time
}

// DetectionTarget is one configured unlock/detection check.
type DetectionTarget struct {
	Name         string `json:"name"`
	URL          string `json:"url"`
	ExpectMarker string `json:"expectMarker,omitempty"`
}

// DetectionPlan is a tenant-owned detection specification.
type DetectionPlan struct {
	ID              string
	TenantID        string
	Name            string
	ScopeExpression string
	Targets         []DetectionTarget
	IntervalSec     int
	Enabled         bool
	LastRunAt       *time.Time
	NextRunAt       *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// DetectionResult is one (node,target) observation.
type DetectionResult struct {
	ID         string
	TenantID   string
	PlanID     string
	NodeID     string
	NodeName   string
	NodeServer string
	Target     string
	Status     string
	Evidence   string
	HTTPStatus *int
	DurationMS int
	ProbedAt   time.Time
}

// NodeDetectionResult is the latest observation enriched with plan metadata.
type NodeDetectionResult struct {
	DetectionResult
	PlanName  string
	TargetURL string
}

// NodeDetectionPlanStatus pairs a plan with whether a node matches its scope.
type NodeDetectionPlanStatus struct {
	Plan        DetectionPlan
	MatchesNode bool
}

// CreateDetectionPlanInput carries a new detection plan.
type CreateDetectionPlanInput struct {
	Name            string
	ScopeExpression string
	Targets         []DetectionTarget
	IntervalSec     int
	Enabled         bool
}

// UpdateDetectionPlanInput is a partial plan update.
type UpdateDetectionPlanInput struct {
	Name            *string
	ScopeExpression *string
	Targets         *[]DetectionTarget
	IntervalSec     *int
	Enabled         *bool
}

// ProbeWindowStats aggregates probe outcomes used for tier decisions.
type ProbeWindowStats struct {
	NodeID              string
	Tier                string
	TierChangedAt       time.Time
	LastProbeAt         *time.Time
	LastProbeOK         *bool
	FailureStreak       time.Duration
	NodeAge             time.Duration
	P95Latency          time.Duration
	ProbeCount72h       int
	SuccessCount72h     int
	Availability72h     float64
	ProbeCount7d        int
	SuccessCount7d      int
	Availability7d      float64
	SampleCount         int
	ConsecutiveFailures int
}
