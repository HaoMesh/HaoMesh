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

// DefaultInspectionPolicy returns the tenant default: one concurrency limit for
// every node, plus strict real-connectivity verification.
func DefaultInspectionPolicy(tenantID string) InspectionPolicy {
	return InspectionPolicy{
		TenantID:           tenantID,
		Concurrency:        DefaultConcurrency,
		NodeIntervalMs:     0,
		StrictConnectivity: true,
		GoogleVerifyURL:    "https://www.google.com/generate_204",
		PayloadVerifyURL:   "https://www.cloudflare.com/cdn-cgi/trace",
		PresetID:           "balanced-anti-risk",
		SourceLabel:        "beck-8/subs-check",
		SourceURL:          "https://github.com/beck-8/subs-check",
	}
}

// BuiltinInspectionPolicyPresets returns recommended concurrency profiles. All
// nodes are treated alike; the presets differ only in how many run at once and
// how long they wait between runs.
func BuiltinInspectionPolicyPresets() []InspectionPolicyPreset {
	return []InspectionPolicyPreset{
		{
			ID:                 "balanced-anti-risk",
			Name:               "推荐 · 统一 2 并发 + Google 防假阳性",
			Description:        "所有节点一视同仁，同时检测 2 个，节点间不额外等待。适合日常维护：既能较快出结果，又不会对订阅源造成突发流量。",
			Concurrency:        2,
			NodeIntervalMs:     0,
			StrictConnectivity: true,
			GoogleVerifyURL:    "https://www.google.com/generate_204",
			PayloadVerifyURL:   "https://www.cloudflare.com/cdn-cgi/trace",
			SourceLabel:        "beck-8/subs-check",
			SourceURL:          "https://github.com/beck-8/subs-check",
		},
		{
			ID:                 "subs-check-fast",
			Name:               "高速 · 统一 8 并发",
			Description:        "适合大批量公开池快速筛活：同时检测 8 个节点。订阅源较多或节点量很大时使用，注意个别机场可能对并发敏感。",
			Concurrency:        8,
			NodeIntervalMs:     0,
			StrictConnectivity: true,
			GoogleVerifyURL:    "https://www.google.com/generate_204",
			PayloadVerifyURL:   "https://www.cloudflare.com/cdn-cgi/trace",
			SourceLabel:        "beck-8/subs-check",
			SourceURL:          "https://github.com/beck-8/subs-check",
		},
		{
			ID:                 "sublinkpro-conservative",
			Name:               "保守 · 统一 1 并发（1s 间隔）",
			Description:        "面向严格审计或限设备数的机场：同一时间只检测 1 个节点，且每次之间冷却 1000ms。最慢，但最不容易触发风控。",
			Concurrency:        1,
			NodeIntervalMs:     1000,
			StrictConnectivity: true,
			GoogleVerifyURL:    "https://www.google.com/generate_204",
			PayloadVerifyURL:   "https://www.cloudflare.com/cdn-cgi/trace",
			SourceLabel:        "ZeroDeng01/sublinkPro",
			SourceURL:          "https://github.com/ZeroDeng01/sublinkPro",
		},
	}
}
