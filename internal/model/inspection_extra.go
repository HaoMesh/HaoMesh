package model

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	MaxInspectionJobNameLen          = 128
	MaxInspectionScopeLen            = 2000
	MaxInspectionJobNodes            = 5000
	MaxActiveInspectionJobs          = 20
	MinInspectionScheduleIntervalSec = 300
	DefaultInspectionJobPageLimit    = 50
	MaxInspectionJobPageLimit        = 200
	DefaultInspectionJobItemLimit    = 100
	MaxInspectionJobItemLimit        = 500
	MaxInspectionChecks              = 10

	InspectionStatusPending   = "pending"
	InspectionStatusRunning   = "running"
	InspectionStatusCompleted = "completed"
	InspectionStatusFailed    = "failed"

	InspectionJobStatusQueued    = "queued"
	InspectionJobStatusRunning   = "running"
	InspectionJobStatusCompleted = "completed"
	InspectionJobStatusPartial   = "partial"
	InspectionJobStatusFailed    = "failed"
	InspectionJobStatusCancelled = "cancelled"

	InspectionItemStatusQueued    = "queued"
	InspectionItemStatusRunning   = "running"
	InspectionItemStatusCompleted = "completed"
	InspectionItemStatusFailed    = "failed"
	InspectionItemStatusSkipped   = "skipped"
	InspectionItemStatusCancelled = "cancelled"
)

// DefaultInspectionStaleAfter is the defensive fallback for a non-positive
// stale threshold. The API passes the configured INSPECTION_STALE_SEC value.
const DefaultInspectionStaleAfter = 15 * time.Minute

// Sentinel errors let the API map validation and conflict failures to stable
// HTTP codes instead of exposing SQL text.
var (
	ErrInvalidInspectionPolicy = errors.New("invalid inspection policy")
	ErrInvalidJob              = errors.New("invalid inspection job")
	ErrInvalidSchedule         = errors.New("invalid inspection schedule")
	ErrInvalidScope            = errors.New("invalid inspection scope")
	ErrInvalidNodes            = errors.New("invalid inspection nodes")
	ErrTooManyNodes            = errors.New("too many inspection nodes")
	ErrJobLimit                = errors.New("inspection job limit reached")
)

// NormalizeInspectionChecks validates and de-duplicates check ids while
// preserving request order. Unknown ids are rejected before any network work.
func NormalizeInspectionChecks(ids []string, allowed map[string]struct{}) ([]string, error) {
	if len(ids) == 0 || len(ids) > MaxInspectionChecks {
		return nil, fmt.Errorf("inspection requires 1 to %d checks", MaxInspectionChecks)
	}
	out := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			return nil, errors.New("inspection check id must not be empty")
		}
		if _, ok := allowed[id]; !ok {
			return nil, fmt.Errorf("unknown inspection check %q", id)
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, nil
}

// DefaultConcurrency is how many nodes a tenant checks at once when nothing
// else is configured. Two keeps a subscription from seeing a burst while still
// finishing a large batch in reasonable time.
const DefaultConcurrency = 2

// DefaultInspectionPolicy returns the tenant default concurrency.
func DefaultInspectionPolicy(tenantID string) InspectionPolicy {
	return InspectionPolicy{
		TenantID:    tenantID,
		Concurrency: DefaultConcurrency,
	}
}

