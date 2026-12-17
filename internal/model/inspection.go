package model

import (
	"encoding/json"
	"time"
)

// Inspection is one tenant-owned, multi-check snapshot of a node. There is at
// most one row per (tenant, node): later runs update it in place, so ID stays
// stable for the node. Results is the structured report keyed by check id;
// Checks is the requested id list in request order. Results and CompletedAt
// keep the last successful run's report even when the latest run failed. Raw
// IP/UA values are not persisted here.
type Inspection struct {
	ID          string
	TenantID    string
	NodeID      string
	RunID       string
	Checks      []string
	Results     map[string]json.RawMessage
	Status      string
	CreatedAt   time.Time
	CompletedAt *time.Time
}

// InspectionJob is one persisted batch. Progress counts are aggregated from
// inspection_job_items on every read, so they always match the item table.
type InspectionJob struct {
	ID              string
	TenantID        string
	Name            string
	ScopeExpression string
	Checks          []string
	Total           int
	Queued          int
	Running         int
	Completed       int
	Failed          int
	Skipped         int
	Cancelled       int
	Status          string
	CreatedAt       time.Time
	StartedAt       *time.Time
	FinishedAt      *time.Time
}

// InspectionJobItem is one node in a batch. NodeName/NodeServer are joined
// from nodes for display only; execution uses NodeID and the job's checks.
type InspectionJobItem struct {
	ID           int64
	JobID        string
	NodeID       string
	NodeName     string
	NodeServer   string
	Status       string
	InspectionID *string
	RunID        *string
	ErrorCode    *string
	ErrorMessage *string
	CreatedAt    time.Time
	StartedAt    *time.Time
	FinishedAt   *time.Time
}

// ClaimedInspectionItem carries the job's checks and the node's primary source
// category/id so the queue can serialize paid subscriptions to avoid airport
// anti-abuse rate limits while running free/wild pools concurrently.
type ClaimedInspectionItem struct {
	InspectionJobItem
	Checks         []string
	SourceID       string
	SourceCategory string
	// JobConcurrency is the batch's own limit; zero means use the tenant policy.
	JobConcurrency int
}

// InspectionSchedule is a recurring batch definition. Names are unique per
// tenant, case-insensitively.
type InspectionSchedule struct {
	ID              string
	TenantID        string
	Name            string
	ScopeExpression string
	Checks          []string
	IntervalSec     int
	Concurrency     int
	Enabled         bool
	LastRunAt       *time.Time
	NextRunAt       *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// CreateInspectionJobInput carries the batch creation request.
type CreateInspectionJobInput struct {
	Name    string
	Scope   string
	NodeIDs []string
	Checks  []string
	// Concurrency overrides the tenant policy for this batch only.
	Concurrency int
}

// CreateInspectionScheduleInput carries the recurring-schedule creation request.
type CreateInspectionScheduleInput struct {
	Name            string
	ScopeExpression string
	Checks          []string
	IntervalSec     int
	Concurrency     int
	Enabled         bool
}

// UpdateInspectionScheduleInput carries optional schedule PATCH fields.
type UpdateInspectionScheduleInput struct {
	Name            *string
	ScopeExpression *string
	Checks          *[]string
	IntervalSec     *int
	Concurrency     *int
	Enabled         *bool
}

// DueInspectionScheduleRun is the outcome of one atomically claimed schedule.
// Err reports a job creation failure that still advanced the schedule (today
// only ErrJobLimit); Job is nil exactly when Err is set.
type DueInspectionScheduleRun struct {
	Schedule InspectionSchedule
	Job      *InspectionJob
	Err      error
}

// InspectionPolicy controls tenant-level anti-risk-control concurrency and
// strict real-usability connectivity checks (avoiding false-positive latency).
type InspectionPolicy struct {
	TenantID string
	// Concurrency is the tenant-wide limit applied to every node alike; the
	// per-source paid/free tiers are gone.
	Concurrency        int
	NodeIntervalMs     int
	PaidConcurrency    int
	PaidIntervalMs     int
	FreeConcurrency    int
	StrictConnectivity bool
	GoogleVerifyURL    string
	PayloadVerifyURL   string
	PresetID           string
	SourceLabel        string
	SourceURL          string
	UpdatedAt          time.Time
}

// InspectionPolicyPreset is a curated concurrency configuration profile.
type InspectionPolicyPreset struct {
	ID                 string
	Name               string
	Description        string
	Concurrency        int
	NodeIntervalMs     int
	PaidConcurrency    int
	PaidIntervalMs     int
	FreeConcurrency    int
	StrictConnectivity bool
	GoogleVerifyURL    string
	PayloadVerifyURL   string
	SourceLabel        string
	SourceURL          string
}

// UpsertInspectionPolicyInput carries the tenant-level policy write request.
type UpsertInspectionPolicyInput struct {
	Concurrency        int
	NodeIntervalMs     int
	PaidConcurrency    int
	PaidIntervalMs     int
	FreeConcurrency    int
	StrictConnectivity bool
	GoogleVerifyURL    string
	PayloadVerifyURL   string
	PresetID           string
	SourceLabel        string
	SourceURL          string
}
