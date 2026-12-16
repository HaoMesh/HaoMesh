import { useEffect, useState } from "react"
import {
  Boxes,
  Eye,
  Gauge,
  Globe2,
  Layers,
  ListFilter,
  Power,
  ShieldCheck,
  type LucideIcon,
} from "lucide-react"

import type {
  NodeFacetValue,
  NodeGroupCount,
  NodeGroupDimension,
  ProxyNode,
  SourceCategory,
} from "@/lib/api"
import { t } from "@/lib/i18n"
import { countryLabel, sourceCategoryLabel } from "@/lib/node-format"
import {
  NODE_COLUMN_BY_KEY,
  NODE_COLUMN_MAX_WIDTH,
  NODE_PROTOCOLS as PROTOCOLS,
  NODE_TIERS as TIERS,
  NODE_TRUSTS as TRUSTS,
  NODE_UNLOCK_STATES as UNLOCK_STATES,
  SERVER_SORT_KEYS,
  applyNodeColumnOrder,
  defaultColumnPreferences,
  groupNodeQuery,
  loadNodeColumnOrder,
  loadNodeColumnPreferences,
  parseColumnParam,
  parseQuickParam,
  quickFilterTokens,
  type NodeColumnKey,
  type NodeSortKey,
  type QuickFilterId,
  type SortDirection,
  type SortState,
} from "@/lib/node-columns"

export const ALL_VALUE = "__all"
export const GROUP_BY_NONE = "__none"

export type AssetPerspective = "all" | "mainstream" | "free"

export const PROMOTED_MAINSTREAM_TAG = "promoted:mainstream"
export const ROLE_RELAY_TAG = "role:relay"
export const ROLE_LANDING_TAG = "role:landing"
export const MAINSTREAM_PERSPECTIVE_QUERY =
  "srccat:paid_subscription OR srccat:unclassified OR promoted:mainstream"
export const FREE_POOL_PERSPECTIVE_QUERY = "srccat:public_free OR srccat:wild"

export function hasNodeTag(node: ProxyNode, tagKey: string): boolean {
  if ((node.tags ?? []).includes(tagKey)) return true
  return (node.tagDetails ?? []).some((detail) => detail.key === tagKey)
}

export function isFreeOrWildNode(node: ProxyNode): boolean {
  return (
    node.sourceCategory === "public_free" ||
    node.sourceCategory === "wild" ||
    node.primarySource?.category === "public_free" ||
    node.primarySource?.category === "wild"
  )
}

export function hasPromotedMainstreamTag(node: ProxyNode): boolean {
  if ((node.tags ?? []).includes(PROMOTED_MAINSTREAM_TAG)) return true
  return (node.tagDetails ?? []).some(
    (detail) => detail.key === PROMOTED_MAINSTREAM_TAG,
  )
}

export function stripOuterParens(expr: string): string {
  const trimmed = expr.trim()
  if (trimmed.startsWith("(") && trimmed.endsWith(")")) {
    return trimmed.slice(1, -1).trim()
  }
  return trimmed
}

export function stripPerspectiveClause(rawQuery: string): string {
  const trimmed = rawQuery.trim()
  if (!trimmed) return ""
  const clauses = [MAINSTREAM_PERSPECTIVE_QUERY, FREE_POOL_PERSPECTIVE_QUERY]
  for (const clause of clauses) {
    if (trimmed === clause || stripOuterParens(trimmed) === clause) {
      return ""
    }
    const grouped = `(${clause})`
    if (trimmed.startsWith(`${grouped} AND `)) {
      return trimmed.slice(`${grouped} AND `.length).trim()
    }
    if (trimmed.endsWith(` AND ${grouped}`)) {
      return trimmed.slice(0, -` AND ${grouped}`.length).trim()
    }
  }
  return trimmed
}

export function applyPerspectiveToQuery(
  rawQuery: string,
  perspective: AssetPerspective,
): string {
  const base = stripPerspectiveClause(rawQuery)
  if (perspective === "all") {
    if (/^(?:srccat|sourcecategory):[^\s()]+$/i.test(base)) {
      return ""
    }
    return base
  }
  const clause =
    perspective === "mainstream"
      ? MAINSTREAM_PERSPECTIVE_QUERY
      : FREE_POOL_PERSPECTIVE_QUERY
  if (!base) return clause
  return `(${clause}) AND ${groupNodeQuery(base)}`
}

export function detectAssetPerspective(
  rawQuery: string,
  sourceCategory: string,
): AssetPerspective {
  const trimmed = rawQuery.trim()
  if (
    trimmed === FREE_POOL_PERSPECTIVE_QUERY ||
    trimmed.includes(FREE_POOL_PERSPECTIVE_QUERY)
  ) {
    return "free"
  }
  if (
    trimmed === MAINSTREAM_PERSPECTIVE_QUERY ||
    trimmed.includes(MAINSTREAM_PERSPECTIVE_QUERY)
  ) {
    return "mainstream"
  }
  if (sourceCategory === "public_free" || sourceCategory === "wild") {
    return "free"
  }
  if (sourceCategory === "paid_subscription" || sourceCategory === "unclassified") {
    return "mainstream"
  }
  return "all"
}

// Reachability facet values returned by /nodes/facets.
export const REACHABILITY_FACETS = [
  { value: "ok", label: "Reachable" },
  { value: "failed", label: "Probe failed" },
  { value: "unknown", label: "Not probed" },
] as const

export interface NodeFilterState {
  protocol: string
  visibility: string
  trust: string
  tier: string
  sourceCategory: string
  reachability: string
  country: string
  unlockStatus: string
  // P2-C range filters. They are kept as text, separate from the raw q
  // expression, and appended as their own AND tokens by composeQuery.
  latencyMin: string
  latencyMax: string
  minSpeedMbps: string
  minScore: string
  minUnlockCount: string
  lastSeenWithin: string
  lastCheckedWithin: string
}

export type NodeRangeKey =
  | "latencyMin"
  | "latencyMax"
  | "minSpeedMbps"
  | "minScore"
  | "minUnlockCount"
  | "lastSeenWithin"
  | "lastCheckedWithin"

export type NodeRangeState = Pick<NodeFilterState, NodeRangeKey>

export const NODE_RANGE_KEYS: readonly NodeRangeKey[] = [
  "latencyMin",
  "latencyMax",
  "minSpeedMbps",
  "minScore",
  "minUnlockCount",
  "lastSeenWithin",
  "lastCheckedWithin",
]

export const LAST_SEEN_WITHIN = ["24h", "7d", "30d", "90d"] as const
export const LAST_CHECKED_WITHIN = ["24h", "7d", "30d"] as const

// Bound enough for the backend int32 range columns; the UI only needs
// practical latencies and counts.
export const RANGE_INTEGER_MAX = 2_147_483_647

export const EMPTY_FILTERS: NodeFilterState = {
  protocol: "",
  visibility: "",
  trust: "",
  tier: "",
  sourceCategory: "",
  reachability: "",
  country: "",
  unlockStatus: "",
  latencyMin: "",
  latencyMax: "",
  minSpeedMbps: "",
  minScore: "",
  minUnlockCount: "",
  lastSeenWithin: "",
  lastCheckedWithin: "",
}

export const EMPTY_RANGE_STATE: NodeRangeState = {
  latencyMin: "",
  latencyMax: "",
  minSpeedMbps: "",
  minScore: "",
  minUnlockCount: "",
  lastSeenWithin: "",
  lastCheckedWithin: "",
}

/** Server grouping dimensions, in toolbar order. */
export const NODE_GROUP_DIMENSIONS: readonly NodeGroupDimension[] = [
  "tier",
  "protocol",
  "trust",
  "visibility",
  "source_category",
  "country",
  "enabled",
]

export const GROUP_BY_OPTIONS: ReadonlyArray<{
  value: NodeGroupDimension | ""
  label: string
  icon?: LucideIcon
}> = [
  { value: "", label: "No grouping", icon: ListFilter },
  { value: "tier", label: "Tier", icon: Gauge },
  { value: "protocol", label: "Protocol", icon: Boxes },
  { value: "trust", label: "Trust", icon: ShieldCheck },
  { value: "visibility", label: "Visibility", icon: Eye },
  { value: "source_category", label: "Source category", icon: Layers },
  { value: "country", label: "Country", icon: Globe2 },
  { value: "enabled", label: "Enabled", icon: Power },
]

/** Rows loaded for one expanded group. `nextCursor` is the group's keyset. */
export interface NodeGroupRowsState {
  rows: ProxyNode[]
  nextCursor: string
  loading: boolean
  loadingMore: boolean
  error: string | null
}

/**
 * One flattened table item. Group headers and their status/load-more footer are
 * virtualized together with node rows so a single scroller covers every group.
 */
export type GroupedTableItem =
  | { kind: "group"; key: string; group: NodeGroupCount; expanded: boolean }
  | { kind: "node"; key: string; node: ProxyNode; nodeIndex: number }
  | { kind: "status"; key: string; groupKey: string }

export const NODE_ROW_HEIGHT = 48
export const GROUP_HEADER_HEIGHT = 44
export const GROUP_STATUS_HEIGHT = 56

export function nodeGroupValueLabel(
  dimension: NodeGroupDimension,
  key: string,
): string {
  switch (dimension) {
    case "tier":
      return key ? t(key) : t("Unknown")
    case "protocol":
      return key || t("Unknown")
    case "trust":
      return key || t("Unknown")
    case "visibility":
      return key === "private"
        ? t("Private")
        : key === "public"
          ? t("Public")
          : key || t("Unknown")
    case "source_category":
      return key ? sourceCategoryLabel(key as SourceCategory) : t("Unknown")
    case "country":
      return key ? countryLabel(key) : t("Unknown country")
    case "enabled":
      return key === "true" ? t("Enabled") : t("Disabled")
  }
}

/**
 * Finds a group control by data attribute. Both the table row group and the
 * stacked card sections render groups, so focus restoration cannot rely on a
 * single container. Group keys are compared as data (a key can be "", the
 * unknown-country bucket) instead of being interpolated into a selector.
 */
export function findGroupElement(attribute: string, key: string) {
  const elements = document.querySelectorAll<HTMLElement>(`[${attribute}]`)
  for (const element of elements) {
    if (element.getAttribute(attribute) === key) return element
  }
  return null
}

export function rangeStateFromFilters(filters: NodeFilterState): NodeRangeState {
  return {
    latencyMin: filters.latencyMin,
    latencyMax: filters.latencyMax,
    minSpeedMbps: filters.minSpeedMbps,
    minScore: filters.minScore,
    minUnlockCount: filters.minUnlockCount,
    lastSeenWithin: filters.lastSeenWithin,
    lastCheckedWithin: filters.lastCheckedWithin,
  }
}

/** Mbps text to integer bps, or null when the value is unusable. */
export function mbpsToBps(value: string): number | null {
  if (!value.trim()) return null
  const mbps = Number(value)
  if (!Number.isFinite(mbps) || mbps < 0) return null
  const bps = Math.round(mbps * 1_000_000)
  return Number.isSafeInteger(bps) ? bps : null
}

/** Strips a Mbps draft to digits, one dot and at most six decimals. */
export function sanitizeSpeedText(raw: string): string {
  const negative = raw.trimStart().startsWith("-")
  let cleaned = raw.replace(/[^\d.]/g, "")
  const dot = cleaned.indexOf(".")
  if (dot >= 0) {
    const whole = cleaned.slice(0, dot) || "0"
    const fraction = cleaned
      .slice(dot + 1)
      .replace(/\./g, "")
      .slice(0, 6)
    cleaned = `${whole}.${fraction}`
  }
  if (!/\d/.test(cleaned)) return negative ? "-" : ""
  return (negative ? "-" : "") + cleaned.slice(0, 12)
}

/** Canonical Mbps text: no leading/trailing zeros and at most six decimals. */
export function normalizeSpeedText(value: string): string {
  return String(Number(value))
}

export const RANGE_INTEGER_DRAFT = /^\d{1,9}$/
// A trailing decimal point is a typeable intermediate state, not an error.
export const RANGE_SPEED_DRAFT = /^\d{1,12}(\.\d{0,6})?$/
export const RANGE_SPEED_COMPLETE = /^\d{1,12}(\.\d{1,6})?$/

export function isRangeIntegerDraft(value: string): boolean {
  return value === "" || RANGE_INTEGER_DRAFT.test(value)
}

export type NodeRangeField =
  | "latencyMin"
  | "latencyMax"
  | "minSpeedMbps"
  | "minScore"
  | "minUnlockCount"

export interface NodeRangeDraftError {
  field: NodeRangeField
  message: string
}

export const RANGE_ORDER_MESSAGE =
  "Minimum latency must be less than or equal to maximum latency."
export const RANGE_SCORE_MESSAGE = "Score must be between 0 and 100."
export const RANGE_INTEGER_MESSAGE = "Enter a whole number."
export const RANGE_SPEED_MESSAGE = "Enter a non-negative speed in Mbps."

/** Field-level draft errors; each input marks itself invalid from this list. */
export function rangeDraftErrors(state: NodeRangeState): NodeRangeDraftError[] {
  const errors: NodeRangeDraftError[] = []
  for (const field of [
    "latencyMin",
    "latencyMax",
    "minScore",
    "minUnlockCount",
  ] as const) {
    if (!isRangeIntegerDraft(state[field])) {
      errors.push({ field, message: RANGE_INTEGER_MESSAGE })
    }
  }
  if (state.minSpeedMbps && !RANGE_SPEED_DRAFT.test(state.minSpeedMbps)) {
    errors.push({ field: "minSpeedMbps", message: RANGE_SPEED_MESSAGE })
  } else if (
    state.minSpeedMbps &&
    RANGE_SPEED_COMPLETE.test(state.minSpeedMbps) &&
    mbpsToBps(state.minSpeedMbps) === null
  ) {
    // Values whose bps form exceeds a safe integer would silently drop the
    // throughput token on apply; reject them while the user can still fix it.
    errors.push({ field: "minSpeedMbps", message: RANGE_SPEED_MESSAGE })
  }
  if (
    isRangeIntegerDraft(state.latencyMin) &&
    isRangeIntegerDraft(state.latencyMax) &&
    state.latencyMin &&
    state.latencyMax &&
    Number(state.latencyMin) > Number(state.latencyMax)
  ) {
    errors.push(
      { field: "latencyMin", message: RANGE_ORDER_MESSAGE },
      { field: "latencyMax", message: RANGE_ORDER_MESSAGE },
    )
  }
  if (
    isRangeIntegerDraft(state.minScore) &&
    state.minScore &&
    Number(state.minScore) > 100
  ) {
    errors.push({ field: "minScore", message: RANGE_SCORE_MESSAGE })
  }
  return errors
}

/** A draft applies only when every field is complete and no error is showing. */
export function rangeStateApplicable(state: NodeRangeState): boolean {
  if (rangeDraftErrors(state).length > 0) return false
  // "1." is a typeable intermediate state; defer until a decimal digit lands.
  if (state.minSpeedMbps.endsWith(".")) return false
  return true
}

/** Collapses leading zeros and trailing decimals before applying. */
export function normalizeRangeState(state: NodeRangeState): NodeRangeState {
  const integer = (value: string) =>
    value && Number.isSafeInteger(Number(value)) ? String(Number(value)) : ""
  const speed =
    state.minSpeedMbps && RANGE_SPEED_COMPLETE.test(state.minSpeedMbps)
      ? normalizeSpeedText(state.minSpeedMbps)
      : ""
  return {
    latencyMin: integer(state.latencyMin),
    latencyMax: integer(state.latencyMax),
    minSpeedMbps: speed,
    minScore: integer(state.minScore),
    minUnlockCount: integer(state.minUnlockCount),
    lastSeenWithin: state.lastSeenWithin,
    lastCheckedWithin: state.lastCheckedWithin,
  }
}

/** Keeps numeric drafts typeable. Whole-number fields keep the raw text so a
 * pasted "1.5" stays visible and invalid instead of silently becoming 15. */
export function sanitizeRangeInput(key: NodeRangeKey, raw: string): string {
  if (key === "lastSeenWithin" || key === "lastCheckedWithin") return raw
  if (key === "minSpeedMbps") return sanitizeSpeedText(raw)
  return raw.slice(0, 12)
}

export function rangeIntegerParam(raw: string | null): string {
  const value = (raw ?? "").trim()
  if (!/^\d{1,9}$/.test(value)) return ""
  const parsed = Number(value)
  if (!Number.isSafeInteger(parsed) || parsed > RANGE_INTEGER_MAX) return ""
  return String(parsed)
}

export function rangeSpeedParam(raw: string | null): string {
  // Same cleaning as the input: over-precise URLs are normalized to six
  // decimals instead of dropping the filter entirely.
  const value = sanitizeSpeedText(raw ?? "")
  if (!value || !RANGE_SPEED_COMPLETE.test(value)) return ""
  const normalized = normalizeSpeedText(value)
  return mbpsToBps(normalized) == null ? "" : normalized
}

export function rangeChoiceParam<T extends string>(
  raw: string | null,
  allowed: readonly T[],
): T | "" {
  return raw && (allowed as readonly string[]).includes(raw) ? (raw as T) : ""
}

/** AND tokens for the applied range state; empty fields contribute nothing. */
export function rangeFilterTokens(filters: NodeFilterState): string[] {
  const terms: string[] = []
  if (filters.latencyMin) terms.push(`latency:>=${filters.latencyMin}`)
  if (filters.latencyMax) terms.push(`latency:<=${filters.latencyMax}`)
  const bps = mbpsToBps(filters.minSpeedMbps)
  if (bps != null) terms.push(`throughput:>=${bps}`)
  if (filters.minScore) terms.push(`score:>=${filters.minScore}`)
  if (filters.minUnlockCount) {
    terms.push(`unlock_count:>=${filters.minUnlockCount}`)
  }
  if (filters.lastSeenWithin) terms.push(`last_seen:>${filters.lastSeenWithin}`)
  if (filters.lastCheckedWithin) {
    terms.push(`last_checked:>${filters.lastCheckedWithin}`)
  }
  return terms
}

export interface ActiveChip {
  key: string
  label: string
  value?: string
  /** Localized summary shown instead of the raw query syntax. */
  displayValue?: string
  mono?: boolean
  /** Facet or loaded-row count shown next to the value. */
  count?: number
  /** Where the count comes from, used as the chip tooltip. */
  countScope?: "full" | "loaded"
  onRemove: () => void
}

export function composeQuery(
  raw: string,
  filters: NodeFilterState,
  quick: ReadonlySet<QuickFilterId> = new Set(),
) {
  const terms: string[] = []
  if (filters.protocol) terms.push(`proto:${filters.protocol}`)
  if (filters.visibility) terms.push(`vis:${filters.visibility}`)
  if (filters.trust) terms.push(`trust:${filters.trust}`)
  if (filters.tier) terms.push(`tier:${filters.tier}`)
  if (filters.sourceCategory) terms.push(`srccat:${filters.sourceCategory}`)
  if (filters.reachability) terms.push(`probe:${filters.reachability}`)
  if (filters.country) terms.push(`country:${filters.country.toLowerCase()}`)
  terms.push(...quickFilterTokens(quick), ...rangeFilterTokens(filters))
  // AND binds tighter than OR, so a raw expression with a top-level OR must
  // be grouped before the filter terms can constrain the whole expression.
  const rawQuery = groupNodeQuery(raw)
  if (!rawQuery) return terms.join(" AND ")
  if (terms.length === 0) return rawQuery
  return [rawQuery, ...terms].join(" AND ")
}

export function nodeSourceLabel(node: ProxyNode) {
  const suffix = `-${node.protocol}-${node.server}:${node.port}`
  const name = node.displayName || ""
  if (name.endsWith(suffix)) return name.slice(0, -suffix.length)
  return name || t("Unnamed node")
}


export function useMediaQuery(query: string) {
  const [matches, setMatches] = useState(() => typeof window !== "undefined" && window.matchMedia(query).matches)
  useEffect(() => {
    const media = window.matchMedia(query)
    const sync = () => setMatches(media.matches)
    sync()
    media.addEventListener("change", sync)
    return () => media.removeEventListener("change", sync)
  }, [query])
  return matches
}

/** Maps the UI sort state to list query parameters; empty means server default. */
export function serverSortParams(sort: SortState): {
  sort?: string
  dir?: "asc" | "desc"
  sort2?: string
  dir2?: "asc" | "desc"
} {
  const out: {
    sort?: string
    dir?: "asc" | "desc"
    sort2?: string
    dir2?: "asc" | "desc"
  } = {}
  const serverKey = sort.key ? SERVER_SORT_KEYS[sort.key] : undefined
  if (serverKey) {
    out.sort = serverKey
    out.dir = sort.dir
  }
  const effectivePrimary = serverKey ?? "last_seen"
  const secondaryKey = sort.key2 ? SERVER_SORT_KEYS[sort.key2] : undefined
  if (secondaryKey && secondaryKey !== effectivePrimary) {
    out.sort2 = secondaryKey
    out.dir2 = sort.dir2 ?? "desc"
  }
  return out
}

/** True when two sort states request the same server ordering. */
export function sameServerSort(a: SortState, b: SortState): boolean {
  const left = serverSortParams(a)
  const right = serverSortParams(b)
  return (
    left.sort === right.sort &&
    left.dir === right.dir &&
    left.sort2 === right.sort2 &&
    left.dir2 === right.dir2
  )
}

/** Count for one facet value. Absent and zero values are not rendered. */
export function facetCount(
  buckets: NodeFacetValue[] | undefined,
  value: string,
): number | undefined {
  if (!buckets) return undefined
  // Country facets are normalized to uppercase by the API while the URL keeps
  // its existing lowercase-friendly semantics; compare without case so a
  // selected region chip and its dropdown row always find their bucket.
  const needle = value.toLowerCase()
  const bucket = buckets.find((item) => item.value.toLowerCase() === needle)
  return bucket ? bucket.count : undefined
}

export function sumFacetCounts(
  buckets: NodeFacetValue[] | undefined,
  values: string[],
): number | undefined {
  if (!buckets) return undefined
  let found = false
  let total = 0
  for (const value of values) {
    const count = facetCount(buckets, value)
    if (count == null) continue
    found = true
    total += count
  }
  return found ? total : undefined
}

/** Appends " · N" only when the facet actually has rows, never " · 0". */
export function facetCountSuffix(count: number | undefined): string {
  return count != null && count > 0 ? ` · ${count}` : ""
}

/**
 * Unlock sorts are ordered by the server over the maintained metric columns.
 * The API projects those same values onto inspectionUnlockStatus/Granted/Total,
 * so the table order, the Unlock cell and the export stay consistent, including
 * NULLS LAST for nodes without an ai_unlock report.
 */
export const SORT_OPTIONS: ReadonlyArray<{
  value: string
  key: NodeSortKey | null
  dir: SortDirection
  label: string
}> = [
  { value: "default", key: null, dir: "desc", label: "Default order" },
  { value: "name:asc", key: "name", dir: "asc", label: "Name A→Z" },
  { value: "name:desc", key: "name", dir: "desc", label: "Name Z→A" },
  { value: "score:desc", key: "score", dir: "desc", label: "Score high→low" },
  { value: "score:asc", key: "score", dir: "asc", label: "Score low→high" },
  { value: "latency:asc", key: "latency", dir: "asc", label: "Latency fast→slow" },
  { value: "latency:desc", key: "latency", dir: "desc", label: "Latency slow→fast" },
  { value: "speed:desc", key: "speed", dir: "desc", label: "Speed fast→slow" },
  { value: "speed:asc", key: "speed", dir: "asc", label: "Speed slow→fast" },
  { value: "country:asc", key: "country", dir: "asc", label: "Country A→Z" },
  { value: "country:desc", key: "country", dir: "desc", label: "Country Z→A" },
  { value: "lastChecked:desc", key: "lastChecked", dir: "desc", label: "Last checked new→old" },
  { value: "lastChecked:asc", key: "lastChecked", dir: "asc", label: "Last checked old→new" },
  { value: "reachability:asc", key: "reachability", dir: "asc", label: "Reachability reachable first" },
  { value: "reachability:desc", key: "reachability", dir: "desc", label: "Reachability unreachable first" },
  { value: "unlock:asc", key: "unlock", dir: "asc", label: "Unlock granted→blocked" },
  { value: "unlock:desc", key: "unlock", dir: "desc", label: "Unlock blocked→granted" },
  { value: "unlockCount:desc", key: "unlockCount", dir: "desc", label: "Unlock most→least" },
  { value: "unlockCount:asc", key: "unlockCount", dir: "asc", label: "Unlock least→most" },
]

export const SORT_KEY_LABELS: Record<NodeSortKey, string> = {
  endpoint: "Node",
  country: "Country",
  protocol: "Protocol",
  latency: "Latency",
  speed: "Speed",
  unlock: "Unlock",
  unlockCount: "Unlock",
  trust: "Trust",
  tier: "Tier",
  lastSeen: "Last seen",
  name: "Name",
  score: "Score",
  lastChecked: "Last checked",
  reachability: "Reachable",
}

export function sortStateValue(sort: SortState) {
  return sort.key ? `${sort.key}:${sort.dir}` : "default"
}

export type NodeView = "table" | "cards"

export interface CellMenuState {
  x: number
  y: number
  column: NodeColumnKey
  node: ProxyNode
  /** Row index where the menu was opened; used to restore grid focus. */
  row: number
  returnFocus: HTMLElement | null
}

export interface ColumnResizeState {
  key: NodeColumnKey
  pointerId: number
  startX: number
  startWidth: number
  width: number
  /** Pointer position in table content coordinates, used for the guide line. */
  guideX: number
}

export function clampNodeColumnWidth(width: number, column: NodeColumnKey) {
  const minWidth = NODE_COLUMN_BY_KEY[column].minWidth
  return Math.min(NODE_COLUMN_MAX_WIDTH, Math.max(minWidth, Math.round(width)))
}

/** "1 node" / "N nodes" in English; "N 个节点" in Chinese. */
export function nodeCountLabel(count: number | null | undefined) {
  if (count == null) return "—"
  return count === 1
    ? t("1 node")
    : t("{count} nodes", { count: count.toLocaleString() })
}

/** Human-readable summary for simple attribute/range queries; null keeps raw syntax. */
export function describeNodeQuery(raw: string): string | null {
  let mapped = 0
  const describeToken = (token: string): string | null => {
    const match = token.match(/^([a-z_]+):([^\s()]+)$/i)
    if (!match) return null
    const namespace = match[1].toLowerCase()
    const value = match[2]
    const pick = (text: string) => {
      mapped += 1
      return text
    }
    switch (namespace) {
      case "latency": {
        const range = value.match(/^(>=|<=|>|<|=)(\d+)$/)
        return range ? pick(`${t("Latency")} ${range[1]} ${range[2]}ms`) : null
      }
      case "score": {
        const range = value.match(/^(>=|<=|>|<|=)(\d+)$/)
        return range ? pick(`${t("Score")} ${range[1]} ${range[2]}`) : null
      }
      case "unlock_count": {
        const range = value.match(/^(>=|<=|>|<|=)(\d+)$/)
        return range
          ? pick(`${t("Unlock count")} ${range[1]} ${range[2]}`)
          : null
      }
      case "probe": {
        const labels: Record<string, string> = {
          ok: t("Healthy"),
          failed: t("Unreachable"),
          unknown: t("Not probed"),
        }
        const label = labels[value.toLowerCase()]
        return label ? pick(`${t("Probe")} ${label}`) : null
      }
      case "vis": {
        const label =
          value.toLowerCase() === "private"
            ? t("Private")
            : value.toLowerCase() === "public"
              ? t("Public")
              : ""
        return label ? pick(label) : null
      }
      case "trust":
        return pick(`${t("Trust")} ${value}`)
      case "tier":
        return pick(`${t("Tier")} ${value}`)
      case "srccat":
        return pick(sourceCategoryLabel(value as SourceCategory))
      case "country":
        return pick(countryLabel(value))
      case "proto":
        return pick(`${t("Protocol")} ${value}`)
      case "enabled":
        return pick(value === "true" ? t("Enabled") : t("Disabled"))
      case "promoted":
        return value === "mainstream" ? pick(t("Promoted to mainstream")) : null
      case "last_seen":
        return pick(`${t("Last seen")} ${value}`)
      case "last_checked":
        return pick(`${t("Last checked")} ${value}`)
      default:
        return null
    }
  }

  const rendered: string[] = []
  for (const token of raw.trim().split(/\s+/)) {
    const upper = token.toUpperCase()
    if (upper === "AND") {
      rendered.push(t("AND"))
      continue
    }
    if (upper === "OR") {
      rendered.push(t("OR"))
      continue
    }
    if (upper === "NOT") {
      rendered.push(t("NOT"))
      continue
    }
    const described = describeToken(token)
    if (described == null) {
      rendered.push(token)
      continue
    }
    const previous = rendered[rendered.length - 1]
    if (
      rendered.length > 0 &&
      previous !== t("AND") &&
      previous !== t("OR") &&
      previous !== t("NOT")
    ) {
      rendered.push(t("AND"))
    }
    rendered.push(described)
  }
  if (mapped === 0) return null
  return rendered.join(" ")
}

/** Translate the common query-compile errors the API returns. */
export function nodeQueryErrorMessage(err: unknown, fallback = t("Failed to load nodes")): string {
  const raw = err instanceof Error ? err.message : ""
  if (!raw) return fallback
  const detail = raw.replace(/^invalid query:\s*/i, "")
  const unexpected = detail.match(/^unexpected token "(.*)"$/)
  if (unexpected) {
    return t('Invalid query: unexpected token "{token}"', {
      token: unexpected[1],
    })
  }
  if (detail === "missing closing parenthesis") {
    return t("Invalid query: missing closing parenthesis")
  }
  return detail === raw ? raw : t("Invalid query: {detail}", { detail })
}

export const SORT_KEYS: NodeSortKey[] = [
  "endpoint",
  "country",
  "protocol",
  "latency",
  "speed",
  "unlock",
  "unlockCount",
  "trust",
  "tier",
  "lastSeen",
  "name",
  "score",
  "lastChecked",
  "reachability",
]

// Reads the deep-linked node id from the hash. Returns "" on every other page.
export function nodeIdFromHash() {
  const hash = window.location.hash.replace(/^#/, "")
  if (!hash.startsWith("nodes")) return ""
  const queryIndex = hash.indexOf("?")
  return new URLSearchParams(
    queryIndex >= 0 ? hash.slice(queryIndex + 1) : "",
  ).get("node") ?? ""
}

export const NODE_SOURCE_ID_PATTERN =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

export function readNodesState() {
  const hash = window.location.hash.replace(/^#/, "")
  const queryIndex = hash.indexOf("?")
  const params = new URLSearchParams(queryIndex >= 0 ? hash.slice(queryIndex + 1) : "")
  const protocol = params.get("proto") ?? ""
  const visibility = params.get("vis") ?? ""
  const trust = params.get("trust") ?? ""
  const tier = params.get("tier") ?? ""
  const sourceCategory = params.get("srccat") ?? ""
  const reachability = (params.get("probe") ?? params.get("reachability") ?? "").trim().toLowerCase()
  const country = (params.get("country") ?? "").trim().toUpperCase()
  const unlockStatus = params.get("unlock") ?? ""
  const sortParam = params.get("sort") as NodeSortKey | null
  const key: NodeSortKey | null =
    sortParam && SORT_KEYS.includes(sortParam) ? sortParam : null
  const dirParam = params.get("dir")
  const dir: SortDirection =
    dirParam === "asc"
      ? "asc"
      : dirParam === "desc"
        ? "desc"
        : key === "lastSeen"
          ? "desc"
          : "asc"
  const sort2Param = params.get("sort2") as NodeSortKey | null
  const rawKey2: NodeSortKey | null =
    sort2Param && SORT_KEYS.includes(sort2Param) ? sort2Param : null
  const key2 = rawKey2 && rawKey2 !== (key ?? "lastSeen") ? rawKey2 : null
  const dir2Param = params.get("dir2")
  const dir2: SortDirection | undefined = key2
    ? dir2Param === "asc" || dir2Param === "desc"
      ? dir2Param
      : "desc"
    : undefined
  const colsParam = params.get("cols")
  const viewParam = params.get("view")
  // The source page links here with ?src=<id>. The query language namespace is
  // `src:` (internal/query/query.go), so fold a valid id into the raw query.
  const srcParam = (params.get("src") ?? params.get("source") ?? "").trim()
  const src = NODE_SOURCE_ID_PATTERN.test(srcParam) ? srcParam : ""
  const rawQuery = params.get("q") ?? ""
  const groupByParam = params.get("groupBy") ?? ""
  const groupBy: NodeGroupDimension | "" = (
    NODE_GROUP_DIMENSIONS as readonly string[]
  ).includes(groupByParam)
    ? (groupByParam as NodeGroupDimension)
    : ""
  // Range filters round-trip through short hash parameters. Invalid values
  // are dropped, and a URL with min > max falls back to no latency bound
  // instead of applying a query the dialog would reject.
  let latencyMin = rangeIntegerParam(params.get("lmin"))
  let latencyMax = rangeIntegerParam(params.get("lmax"))
  if (
    latencyMin &&
    latencyMax &&
    Number(latencyMin) > Number(latencyMax)
  ) {
    latencyMin = ""
    latencyMax = ""
  }
  const minScoreParam = rangeIntegerParam(params.get("smin"))
  const minScore =
    minScoreParam && Number(minScoreParam) <= 100 ? minScoreParam : ""
  return {
    query: src
      ? [groupNodeQuery(rawQuery), `src:${src}`].filter(Boolean).join(" AND ")
      : rawQuery,
    node: params.get("node") ?? "",
    filters: {
      protocol: PROTOCOLS.includes(protocol) ? protocol : "",
      visibility: visibility === "private" || visibility === "public" ? visibility : "",
      trust: TRUSTS.includes(trust) ? trust : "",
      tier: TIERS.includes(tier) ? tier : "",
      sourceCategory: ["paid_subscription", "public_free", "wild", "unclassified"].includes(
        sourceCategory,
      )
        ? sourceCategory
        : "",
      reachability:
        reachability === "ok" || reachability === "failed" || reachability === "unknown"
          ? reachability
          : "",
      country: country.length <= 8 ? country : "",
      unlockStatus: UNLOCK_STATES.includes(
        unlockStatus as (typeof UNLOCK_STATES)[number],
      )
        ? unlockStatus
        : "",
      latencyMin,
      latencyMax,
      minSpeedMbps: rangeSpeedParam(params.get("spd")),
      minScore,
      minUnlockCount: rangeIntegerParam(params.get("umin")),
      lastSeenWithin: rangeChoiceParam(params.get("seen"), LAST_SEEN_WITHIN),
      lastCheckedWithin: rangeChoiceParam(
        params.get("checked"),
        LAST_CHECKED_WITHIN,
      ),
    } satisfies NodeFilterState,
    sort: { key, dir, key2, dir2 } satisfies SortState,
    columns:
      colsParam != null
        ? parseColumnParam(colsParam)
        : (loadNodeColumnPreferences() ??
          applyNodeColumnOrder(
            defaultColumnPreferences(),
            loadNodeColumnOrder(),
          )),
    quick: parseQuickParam(params.get("quick") ?? ""),
    view: viewParam === "table" || viewParam === "cards" ? (viewParam as NodeView) : ("" as const),
    groupBy,
  }
}
