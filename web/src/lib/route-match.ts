/**
 * Pure route-rule field helpers: match-value validation/normalization and the
 * badge/label mapping used by the routing page. Free of app imports so the
 * rules can be unit-tested directly.
 */

import { isValidCidr, isValidHostname } from "./net-validate.ts"

export type RouteMatchTypeLike =
  | "domain"
  | "domain_suffix"
  | "ip_cidr"
  | "port"
  | "geoip"
  | "geosite"
  | "source"

export const MATCH_TYPE_LABELS: Record<RouteMatchTypeLike, string> = {
  domain: "domain",
  domain_suffix: "suffix",
  ip_cidr: "CIDR",
  port: "port",
  geoip: "geoip",
  geosite: "geosite",
  source: "source",
}

export const TARGET_STRATEGY_SHORT_LABELS: Record<string, string | undefined> = {
  "url-test": "URL test",
  "sticky-sessions": "Sticky sessions",
  "consistent-hashing": "Consistent hashing",
  "round-robin": "Round robin",
  fallback: "Fallback",
  select: "Manual select",
}

export function targetStrategyShortLabel(strategy: string): string {
  return TARGET_STRATEGY_SHORT_LABELS[strategy] ?? strategy
}

export function isValidPortValue(value: string): boolean {
  if (!/^\d{1,5}$/.test(value)) return false
  const port = Number(value)
  return port >= 1 && port <= 65535
}

/** True when the typed match value is well formed for the given match type. */
export function matchValueValid(type: RouteMatchTypeLike, value: string): boolean {
  if (!value) return false
  switch (type) {
    case "domain":
    case "domain_suffix":
      return isValidHostname(value)
    case "ip_cidr":
    case "source":
      return isValidCidr(value)
    case "port":
      return isValidPortValue(value)
    case "geoip":
      return /^[A-Za-z]{2}$/.test(value)
    case "geosite":
      return /^[A-Za-z0-9._-]+$/.test(value) && value.length <= 128
    default:
      return false
  }
}

/** Canonical spelling before the value reaches the API. */
export function normalizeMatchValue(type: RouteMatchTypeLike, raw: string): string {
  const value = raw.trim()
  if (type === "domain" || type === "domain_suffix" || type === "geosite") {
    return value.toLowerCase()
  }
  if (type === "geoip") return value.toUpperCase()
  return value
}

export function matchTypeLabel(type: RouteMatchTypeLike): string {
  return MATCH_TYPE_LABELS[type] ?? type
}

/** Badge classes for a rule target type. */
export function targetClassNames(targetType: string): string {
  if (targetType === "group") return "badge-success"
  if (targetType === "pool" || targetType === "chain" || targetType === "proxy") {
    return "badge-accent"
  }
  if (targetType === "nodes") return "badge-info"
  if (targetType === "tag") return "badge-warning"
  if (targetType === "reject") return "badge-danger"
  return "badge-info"
}

/** Badge classes for a route apply (pool runtime) status. */
export function applyStatusClass(status: string): string {
  switch (status) {
    case "active":
      return "badge-success"
    case "pending":
    case "stopping":
      return "badge-warning"
    case "error":
      return "badge-danger"
    default:
      return "border-border text-muted-foreground"
  }
}