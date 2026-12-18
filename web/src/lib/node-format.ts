import type {
  NodeIpType,
  ProxyNode,
  SourceCategory,
  SourceKind,
  TagOrigin,
} from "@/lib/api"
import { getActiveLanguage, t } from "@/lib/i18n"
import { COUNTRY_COORDS } from "@/lib/geo-regions"

/**
 * Human-readable node label prioritizing note, then "<sourcePrefix>-<alias>" (or source name)
 * so every surface presents a clean, unique node label.
 */
export function nodePrimaryLabel(node: ProxyNode): string {
  const note = node.note?.trim()
  if (note) {
    return note
  }

  const prefix =
    node.primarySource?.namePrefix?.trim() ||
    node.sources?.[0]?.namePrefix?.trim() ||
    node.primarySource?.name?.trim() ||
    node.sources?.[0]?.name?.trim() ||
    ""
  const base =
    node.alias?.trim() ||
    node.sourceName?.trim() ||
    node.displayName?.trim()

  if (!base) {
    return `${node.server}:${node.port}`
  }

  if (prefix && !base.startsWith(prefix)) {
    return `${prefix}-${base}`
  }
  return base
}

export function nodeSecondaryAlias(node: ProxyNode): string {
  return (
    node.alias?.trim() ||
    node.sourceName?.trim() ||
    node.displayName?.trim() ||
    ""
  )
}

/**
 * Formatting helpers shared by the node table renderers and the detail dialog.
 *
 * Everything here is pure except the label helpers, which call t() at render
 * time (never at module scope) so a language switch re-renders with the new
 * dictionary.
 */

/** Latency thresholds in milliseconds. This is the single place to tune the
 * green/red latency treatment; the table always pairs the colour with an icon
 * and a title, never colour alone. */
export const LATENCY_THRESHOLDS = {
  fastMs: 200,
  slowMs: 600,
} as const

export type LatencyTone = "none" | "fast" | "normal" | "slow"

export function latencyTone(value?: number): LatencyTone {
  if (value == null) return "none"
  if (value <= LATENCY_THRESHOLDS.fastMs) return "fast"
  if (value > LATENCY_THRESHOLDS.slowMs) return "slow"
  return "normal"
}

export function countryLabel(code?: string) {
  const value = (code ?? "").trim().toUpperCase()
  if (!value) return ""
  if (value.length !== 2) return value
  const geo = COUNTRY_COORDS[value]
  const name = geo
    ? getActiveLanguage() === "zh"
      ? geo.zhName
      : geo.name
    : value
  try {
    const flag = String.fromCodePoint(
      ...[...value].map((char) => 0x1f1e6 + char.charCodeAt(0) - 65),
    )
    return `${flag} ${name}`
  } catch {
    return name
  }
}

export function formatLatency(value?: number | null) {
  return value == null ? "—" : `${value} ms`
}

export function formatSpeed(value?: number) {
  if (value == null || value <= 0) return "—"
  const mbps = value / 1_000_000
  return `${mbps >= 10 ? mbps.toFixed(0) : mbps.toFixed(1)} Mbps`
}

export function formatDate(value: string) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString()
}

export const RELATIVE_UNITS: ReadonlyArray<[Intl.RelativeTimeFormatUnit, number]> = [
  ["year", 31_536_000],
  ["month", 2_592_000],
  ["day", 86_400],
  ["hour", 3_600],
  ["minute", 60],
]

export function formatRelativeTime(
  value: string | undefined,
  formatter: Intl.RelativeTimeFormat,
) {
  if (!value) return "—"
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return "—"
  const diffSeconds = Math.round((date.getTime() - Date.now()) / 1000)
  for (const [unit, seconds] of RELATIVE_UNITS) {
    if (Math.abs(diffSeconds) >= seconds) {
      return formatter.format(Math.round(diffSeconds / seconds), unit)
    }
  }
  return formatter.format(diffSeconds, "second")
}

export function unlockStatusKey(value?: string) {
  return value === "granted" || value === "partial" || value === "blocked"
    ? value
    : "unknown"
}

export function sourceKindLabel(kind: SourceKind) {
  switch (kind) {
    case "subscription_url":
      return t("Subscription")
    case "file":
      return t("File")
    case "api":
      return t("API")
    case "manual":
      return t("Manual")
    default:
      return String(kind)
  }
}

export function sourceCategoryLabel(category: SourceCategory) {
  switch (category) {
    case "paid_subscription":
      return t("Paid subscription")
    case "public_free":
      return t("Public free")
    case "wild":
      return t("Wild")
    case "transparent":
      return t("Transparent")
    case "unclassified":
      return t("Unclassified")
    default:
      return String(category)
  }
}

/** Source category shown in the table/menu, falling back to the primary source. */
export function nodeSourceCategory(node: ProxyNode): SourceCategory | undefined {
  return (
    node.sourceCategory ??
    node.primarySource?.category ??
    node.sources?.find((source) => source.active)?.category ??
    node.sources?.[0]?.category
  )
}

export function ipTypeLabel(value?: NodeIpType) {
  switch (value) {
    case "residential":
      return t("Residential")
    case "datacenter":
      return t("Datacenter")
    case "mobile":
      return t("Mobile")
    default:
      return "—"
  }
}

export function tagOriginLabel(origin: TagOrigin) {
  switch (origin) {
    case "manual":
      return t("Manual")
    case "rule":
      return t("Rule")
    case "auto":
      return t("Auto")
    case "system":
      return t("System")
    default:
      return String(origin)
  }
}

const SYSTEM_TAG_PREFIXES = ["proto:", "vis:", "trust:", "tier:", "src:"]

export function isSystemTag(tag: string) {
  return SYSTEM_TAG_PREFIXES.some((prefix) => tag.startsWith(prefix))
}

export function visibleTags(tags?: string[]) {
  return (tags ?? []).filter((tag) => !isSystemTag(tag))
}

export interface NodeTagEntry {
  key: string
  origin: TagOrigin | null
}

export function tagEntries(node: ProxyNode): NodeTagEntry[] {
  const details = (node.tagDetails ?? []).filter((item) => !isSystemTag(item.key))
  if (details.length > 0) {
    return details.map((item) => ({ key: item.key, origin: item.origin as TagOrigin | null }))
  }
  return visibleTags(node.tags).map((key) => ({ key, origin: null }))
}

export function isPastDate(value: string) {
  const time = new Date(value).getTime()
  return !Number.isNaN(time) && time < Date.now()
}

/**
 * Timestamp shown by the "Last checked" column and used by its sort key.
 *
 * `lastCheckedAt` only covers completed or failed checks (the server's
 * last_checked), while `lastInspectionAt` is stamped as soon as an inspection
 * starts. `lastInspectionAt` is deliberately not a fallback: a pending/running
 * inspection would make the node look checked again. The API omits
 * `lastCheckedAt` when there is no completed check (omitempty), so an undefined
 * field cannot be distinguished from an old payload; the safe fallback is the
 * probe timestamp only.
 */
export function nodeLastCheckedAt(node: ProxyNode): string | undefined {
  return node.lastCheckedAt ?? node.lastProbeAt
}

// docs/design/source-health.md §3.4: ≤14 days is a warning, ≤3 days is critical.
export const SOURCE_EXPIRY_WINDOW_MS = 14 * 24 * 60 * 60 * 1000
export const SOURCE_EXPIRY_CRITICAL_MS = 3 * 24 * 60 * 60 * 1000

export type ExpiryUrgency = "none" | "expiring" | "critical" | "expired"

/**
 * Classifies an expiry timestamp for the shared "expiring soon" treatment.
 * Expiring means inside the warning window but not yet past the deadline;
 * critical narrows that to the last few days. An invalid or missing timestamp
 * has no urgency.
 */
export function expiryUrgency(
  value: string | undefined,
  now = Date.now(),
  windowMs = SOURCE_EXPIRY_WINDOW_MS,
  criticalMs = SOURCE_EXPIRY_CRITICAL_MS,
): ExpiryUrgency {
  if (!value) return "none"
  const time = new Date(value).getTime()
  if (Number.isNaN(time)) return "none"
  if (time <= now) return "expired"
  if (time <= now + Math.min(criticalMs, windowMs)) return "critical"
  if (time <= now + windowMs) return "expiring"
  return "none"
}

/** Whole days until expiry, rounded up; null for missing/invalid values. */
export function expiryDaysRemaining(
  value: string | undefined,
  now = Date.now(),
): number | null {
  if (!value) return null
  const time = new Date(value).getTime()
  if (Number.isNaN(time)) return null
  return Math.ceil((time - now) / 86_400_000)
}

/**
 * True when the node has an active source whose expiry is inside the warning
 * window (already expired counts as well). Used by the "Source expiring" quick
 * filter, which runs on loaded rows only.
 */
export function isSourceExpiringSoon(
  node: ProxyNode,
  now = Date.now(),
  windowMs = SOURCE_EXPIRY_WINDOW_MS,
): boolean {
  return (node.sources ?? []).some((source) => {
    if (!source.active || !source.expiresAt) return false
    return expiryUrgency(source.expiresAt, now, windowMs) !== "none"
  })
}
