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

export { facetCount, facetCountSuffix, sumFacetCounts } from "@/lib/node-facets"


import {
  mbpsToBps,
  rangeIntegerParam,
  rangeSpeedParam,
} from "@/lib/node-range"
import { composeNodeQuery } from "@/lib/node-query"
import { clampWidth } from "@/lib/node-sort"

export {
  FREE_POOL_PERSPECTIVE_QUERY,
  MAINSTREAM_PERSPECTIVE_QUERY,
  TRANSPARENT_PERSPECTIVE_QUERY,
  applyPerspectiveToQuery,
  detectAssetPerspective,
  stripOuterParens,
  stripPerspectiveClause,
  type AssetPerspective,
} from "@/lib/asset-perspective"

export {
  RANGE_INTEGER_MAX,
  RANGE_INTEGER_MESSAGE,
  RANGE_ORDER_MESSAGE,
  RANGE_SCORE_MESSAGE,
  RANGE_SPEED_MESSAGE,
  isRangeIntegerDraft,
  normalizeRangeState,
  rangeDraftErrors,
  rangeStateApplicable,
  sanitizeRangeInput,
  type NodeRangeDraftError,
  type NodeRangeField,
} from "@/lib/node-range"

export { sameServerSort, serverSortParams, sortStateValue } from "@/lib/node-sort"


export const ALL_VALUE = "__all"
export const GROUP_BY_NONE = "__none"

export const PROMOTED_MAINSTREAM_TAG = "promoted:mainstream"
export const ROLE_RELAY_TAG = "role:relay"
export const ROLE_LANDING_TAG = "role:landing"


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
  return composeNodeQuery(raw, terms)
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

/** Count for one facet value. Absent and zero values are not rendered. */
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
  return clampWidth(width, NODE_COLUMN_BY_KEY[column].minWidth, NODE_COLUMN_MAX_WIDTH)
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
