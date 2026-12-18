package api

import "haomesh/internal/model"

// builtinInspectionSchedules are the starter recurring inspections seeded for
// the default tenant. Every one ships switched off (Enabled=false, no
// next_run_at) so nothing runs until the operator turns it on in
// 检测中心 › 定时检测. Checks are ids from inspection.AllowedCheckIDs(); scopes
// are node query expressions over the catalog (see internal/query).
//
// Concurrency is sized for the catalog this deployment actually holds
// (≈12k enabled nodes): latency-only passes on the big pools run at 8, the
// provider-facing checks that hit third-party APIs stay at 4.
func builtinInspectionSchedules() []model.CreateInspectionScheduleInput {
	return []model.CreateInspectionScheduleInput{
		{
			// Reachability and latency of every enabled node: the lightweight
			// heartbeat that keeps list latency fresh.
			Name:            "节点延迟巡检",
			ScopeExpression: "enabled:true",
			Checks:          []string{"connectivity"},
			IntervalSec:     6 * 3600,
			Concurrency:     8,
		},
		{
			// AI unlock regions drift as providers change policy; recheck twice a day.
			Name:            "AI 解锁复检",
			ScopeExpression: "enabled:true",
			Checks:          []string{"ai_unlock"},
			IntervalSec:     12 * 3600,
			Concurrency:     4,
		},
		{
			// Exit IP profile, geolocation and the Cloudflare-facing echo are
			// stable enough for a daily refresh.
			Name:            "出口画像巡检",
			ScopeExpression: "enabled:true",
			Checks:          []string{"ip_properties", "geolocation", "multi_geo", "local_network"},
			IntervalSec:     24 * 3600,
			Concurrency:     4,
		},
		{
			// The wild-caught (high-anonymity) free pool churns fastest: probe
			// reachability plus the Cloudflare / CDN routing hints.
			Name:            "打野池深度巡检",
			ScopeExpression: "enabled:true AND (srccat:public_free OR srccat:wild)",
			Checks:          []string{"connectivity", "cloudflare", "cdn_hit"},
			IntervalSec:     12 * 3600,
			Concurrency:     8,
		},
		{
			// Transparent proxies are their own category; a daily latency pass
			// keeps them graded without mixing them into the wild-pool run.
			Name:            "透明池延迟巡检",
			ScopeExpression: "enabled:true AND srccat:transparent",
			Checks:          []string{"connectivity"},
			IntervalSec:     24 * 3600,
			Concurrency:     8,
		},
	}
}
