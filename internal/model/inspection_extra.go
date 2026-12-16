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

// DefaultInspectionPolicy returns the balanced anti-risk tenant default.
func DefaultInspectionPolicy(tenantID string) InspectionPolicy {
	return InspectionPolicy{
		TenantID:           tenantID,
		PaidConcurrency:    1,
		PaidIntervalMs:     800,
		FreeConcurrency:    8,
		StrictConnectivity: true,
		GoogleVerifyURL:    "https://www.google.com/generate_204",
		PayloadVerifyURL:   "https://www.cloudflare.com/cdn-cgi/trace",
		PresetID:           "balanced-anti-risk",
		SourceLabel:        "beck-8/subs-check",
		SourceURL:          "https://github.com/beck-8/subs-check",
	}
}

// BuiltinInspectionPolicyPresets returns recommended profiles synthesized from
// active open-source proxy checker repositories (subs-check, sublinkPro, Mihomo).
func BuiltinInspectionPolicyPresets() []InspectionPolicyPreset {
	return []InspectionPolicyPreset{
		{
			ID:                 "balanced-anti-risk",
			Name:               "推荐 · 订阅单节点防风控 + 免费并发 + Google 防假阳性",
			Description:        "付费机场订阅同源严格单节点串行（间隔 800ms）防封号限流；免费/打野节点 8 并发快速筛活；严格校验 204 状态码 + Google 真实 HTTPS + Cloudflare 载荷。",
			PaidConcurrency:    1,
			PaidIntervalMs:     800,
			FreeConcurrency:    8,
			StrictConnectivity: true,
			GoogleVerifyURL:    "https://www.google.com/generate_204",
			PayloadVerifyURL:   "https://www.cloudflare.com/cdn-cgi/trace",
			SourceLabel:        "beck-8/subs-check",
			SourceURL:          "https://github.com/beck-8/subs-check",
		},
		{
			ID:                 "subs-check-fast",
			Name:               "subs-check · 免费/打野高速洗池（20 并发）",
			Description:        "适合大批量免费公开池与野生节点快速测活，免费/打野提升至 20 并发；付费订阅依然保持同源单节点串行（间隔 500ms）防风控。",
			PaidConcurrency:    1,
			PaidIntervalMs:     500,
			FreeConcurrency:    20,
			StrictConnectivity: true,
			GoogleVerifyURL:    "https://www.google.com/generate_204",
			PayloadVerifyURL:   "https://www.cloudflare.com/cdn-cgi/trace",
			SourceLabel:        "beck-8/subs-check",
			SourceURL:          "https://github.com/beck-8/subs-check",
		},
		{
			ID:                 "sublinkpro-conservative",
			Name:               "sublinkPro · 高敏机场保守防风控（1.5s 间隔）",
			Description:        "面向严格审计/限设备数机场：付费订阅同源单节点串行且节点间冷却 1500ms，免费/打野 6 并发，全程开启 Google 真实连通性校验。",
			PaidConcurrency:    1,
			PaidIntervalMs:     1500,
			FreeConcurrency:    6,
			StrictConnectivity: true,
			GoogleVerifyURL:    "https://www.google.com/generate_204",
			PayloadVerifyURL:   "https://www.cloudflare.com/cdn-cgi/trace",
			SourceLabel:        "ZeroDeng01/sublinkPro",
			SourceURL:          "https://github.com/ZeroDeng01/sublinkPro",
		},
	}
}
