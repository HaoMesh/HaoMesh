/**
 * Pure formatting helpers for proxy pools: listen address, client host, quota
 * and rate text, usage percentage and the runtime badge. Free of app imports
 * (callers inject the "unlimited" label) so they can be unit-tested directly.
 */

export const POOL_STATUS_FILTERS = [
  "all",
  "enabled",
  "disabled",
  "active",
  "error",
  "stopped",
] as const

export type PoolStatusFilter = (typeof POOL_STATUS_FILTERS)[number]

export const MANUAL_QUERY = "__manual"
export const DEFAULT_RULE_SET = "__default_rule_set"
export const TRUST_OPTIONS = ["T0", "T1", "T2", "T3", "T4"] as const
export const CONNECTION_LIMIT_OPTIONS = [20, 50, 100] as const

export const STRATEGY_OPTIONS: Array<{ value: string; label: string }> = [
  { value: "url-test", label: "URL test · lowest latency" },
  { value: "fallback", label: "Fallback" },
  { value: "load-balance", label: "Load balance" },
  { value: "select", label: "Manual select" },
]

export const LB_STRATEGY_OPTIONS: Array<{ value: string; label: string }> = [
  { value: "sticky-sessions", label: "Sticky sessions (anti-risk)" },
  { value: "consistent-hashing", label: "Consistent hashing" },
  { value: "round-robin", label: "Round robin" },
]

/** `addr:port`, defaulting the bind address to 0.0.0.0. */
export function formatListen(addr: string, port: number): string {
  return `${addr?.trim() || "0.0.0.0"}:${port}`
}

/** The address a client should dial: loopback when the pool binds to any. */
export function clientConnectHost(addr?: string): string {
  const trimmed = addr?.trim()
  if (!trimmed || trimmed === "0.0.0.0" || trimmed === "::" || trimmed === "[::]") {
    return "127.0.0.1"
  }
  return trimmed
}

/** Byte quota as GiB text; `unlimited` is injected by the caller for 0/invalid. */
export function formatQuota(bytes: number, unlimited: string): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return unlimited
  const gib = bytes / 1024 ** 3
  return `${gib.toLocaleString(undefined, { maximumFractionDigits: 2 })} GiB`
}

/** Bit-rate limit as Mbps text; `unlimited` is injected for 0/invalid. */
export function formatRate(bps: number, unlimited: string): string {
  if (!Number.isFinite(bps) || bps <= 0) return unlimited
  const mbps = (bps * 8) / 1_000_000
  return `${mbps.toLocaleString(undefined, { maximumFractionDigits: 2 })} Mbps`
}

/** Daily-quota usage clamped to 0..100; no quota means 0%. */
export function usagePercent(usage: { totalBytes: number; dailyQuotaBytes: number }): number {
  if (!Number.isFinite(usage.dailyQuotaBytes) || usage.dailyQuotaBytes <= 0) return 0
  return Math.min(100, Math.max(0, (usage.totalBytes / usage.dailyQuotaBytes) * 100))
}

/** Error text from an unknown reason, falling back when it is not an Error. */
export function errorMessage(reason: unknown, fallback: string): string {
  return reason instanceof Error ? reason.message : fallback
}

/** Rule-set name by id, or the id prefix when the set is unknown. */
export function ruleSetLabel(
  ruleSets: ReadonlyArray<{ id: string; name: string }>,
  id?: string,
): string {
  if (!id) return ""
  return ruleSets.find((rs) => rs.id === id)?.name ?? id.slice(0, 8)
}

export type RuntimeBadge = {
  label: string
  className: string
  spinning?: boolean
}

/** Badge label/class for one pool runtime status. */
export function runtimeBadge(runtime?: { status?: string }): RuntimeBadge {
  switch (runtime?.status) {
    case "active":
      return { label: "running", className: "badge-success" }
    case "pending":
      return { label: "pending", className: "badge-warning", spinning: true }
    case "stopping":
      return { label: "stopping", className: "badge-warning", spinning: true }
    case "error":
      return { label: "error", className: "badge-danger" }
    case "stopped":
      return { label: "stopped", className: "border-border text-muted-foreground" }
    default:
      return { label: "unknown", className: "border-border text-muted-foreground" }
  }
}