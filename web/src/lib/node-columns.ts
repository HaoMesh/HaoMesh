/**
 * Single source of truth for the node table columns (D-048/D-049 P0 frontend).
 *
 * The metadata here drives the header, the grid template, the column picker,
 * the URL `cols` parameter, aria-colcount and the responsive priority rule.
 * Cell rendering lives in components/node-cells.tsx because a .ts file cannot
 * import React types without pulling JSX into a non-React module.
 */

export type NodeSortKey =
  | "endpoint"
  | "country"
  | "protocol"
  | "latency"
  | "speed"
  | "unlock"
  | "unlockCount"
  | "trust"
  | "tier"
  | "lastSeen"
  | "name"
  | "score"
  | "lastChecked"
  | "reachability"

export type SortDirection = "asc" | "desc"

export interface SortState {
  key: NodeSortKey | null
  dir: SortDirection
  key2?: NodeSortKey | null
  dir2?: SortDirection
}

export type NodeColumnGroup = "identity" | "network" | "quality" | "source" | "probe"

export type NodeColumnKey =
  | "select"
  | "node"
  | "country"
  | "protocol"
  | "latency"
  | "speed"
  | "score"
  | "tier"
  | "trust"
  | "unlockSummary"
  | "visibility"
  | "tags"
  | "enabled"
  | "sourceKind"
  | "sourceCategory"
  | "ipType"
  | "asn"
  | "location"
  | "exitIp"
  | "reachable"
  | "lastChecked"
  | "failures"
  | "probeLevel"
  | "nextProbe"
  | "inspectionStatus"
  | "lastSeen"
  | "actions"

export interface NodeColumnDef {
  key: NodeColumnKey
  /** English source text; render through t(). */
  label: string
  group: NodeColumnGroup
  defaultVisible: boolean
  /** Required columns cannot be hidden from the picker. */
  required?: boolean
  /** Pinned columns keep their fixed leading position and cannot be reordered. */
  pinned?: boolean
  /** 1 = always shown on the table breakpoint, 2 = hidden below 1280, 3 = hidden below 1440. */
  priority: 1 | 2 | 3
  /** CSS grid track value. */
  width: string
  /** Numeric minimum used to size the horizontal scroll area. */
  minWidth: number
  align: "left" | "right" | "center"
  sortKey?: NodeSortKey
  exportField?: string
}

export const NODE_COLUMNS: readonly NodeColumnDef[] = [
  {
    key: "select",
    label: "Select",
    group: "identity",
    defaultVisible: true,
    required: true,
    pinned: true,
    priority: 1,
    width: "40px",
    minWidth: 40,
    align: "center",
  },
  {
    key: "node",
    label: "Node",
    group: "identity",
    defaultVisible: true,
    required: true,
    pinned: true,
    priority: 1,
    width: "minmax(170px,3fr)",
    minWidth: 170,
    align: "left",
    sortKey: "endpoint",
    exportField: "name",
  },
  {
    key: "country",
    label: "Country",
    group: "network",
    defaultVisible: true,
    priority: 2,
    width: "72px",
    minWidth: 72,
    align: "left",
    sortKey: "country",
    exportField: "country",
  },
  {
    key: "protocol",
    label: "Protocol",
    group: "identity",
    defaultVisible: true,
    priority: 1,
    width: "90px",
    minWidth: 90,
    align: "left",
    sortKey: "protocol",
    exportField: "protocol",
  },
  {
    key: "latency",
    label: "Latency",
    group: "quality",
    defaultVisible: true,
    priority: 1,
    width: "84px",
    minWidth: 84,
    align: "right",
    sortKey: "latency",
    exportField: "latencyMs",
  },
  {
    key: "speed",
    label: "Speed",
    group: "quality",
    defaultVisible: true,
    priority: 3,
    width: "84px",
    minWidth: 84,
    align: "right",
    sortKey: "speed",
    exportField: "throughputBps",
  },
  {
    key: "score",
    label: "Score",
    group: "quality",
    defaultVisible: true,
    priority: 2,
    width: "96px",
    minWidth: 96,
    align: "right",
    sortKey: "score",
    exportField: "score",
  },
  {
    key: "tier",
    label: "Tier",
    group: "quality",
    defaultVisible: true,
    priority: 1,
    width: "72px",
    minWidth: 72,
    align: "left",
    sortKey: "tier",
    exportField: "tier",
  },
  {
    key: "trust",
    label: "Trust",
    group: "quality",
    defaultVisible: true,
    priority: 1,
    width: "80px",
    minWidth: 80,
    align: "left",
    sortKey: "trust",
    exportField: "trustClass",
  },
  {
    key: "unlockSummary",
    label: "Unlock",
    group: "probe",
    defaultVisible: true,
    priority: 2,
    width: "108px",
    minWidth: 108,
    align: "left",
    sortKey: "unlockCount",
    exportField: "inspectionGranted",
  },
  {
    key: "visibility",
    label: "Visibility",
    group: "identity",
    defaultVisible: true,
    priority: 1,
    width: "80px",
    minWidth: 80,
    align: "left",
    exportField: "visibility",
  },
  {
    key: "tags",
    label: "Tags",
    group: "identity",
    defaultVisible: false,
    priority: 3,
    width: "minmax(150px,2fr)",
    minWidth: 150,
    align: "left",
    exportField: "tags",
  },
  {
    key: "enabled",
    label: "Enabled",
    group: "identity",
    defaultVisible: false,
    priority: 3,
    width: "84px",
    minWidth: 84,
    align: "left",
    exportField: "enabled",
  },
  {
    key: "sourceKind",
    label: "Added via",
    group: "source",
    defaultVisible: false,
    priority: 3,
    width: "108px",
    minWidth: 108,
    align: "left",
    exportField: "primarySource.kind",
  },
  {
    key: "sourceCategory",
    label: "Source category",
    group: "source",
    defaultVisible: false,
    priority: 3,
    width: "128px",
    minWidth: 128,
    align: "left",
    exportField: "sourceCategory",
  },
  {
    key: "ipType",
    label: "IP type",
    group: "network",
    defaultVisible: false,
    priority: 3,
    width: "88px",
    minWidth: 88,
    align: "left",
    exportField: "ipType",
  },
  {
    key: "asn",
    label: "ASN",
    group: "network",
    defaultVisible: false,
    priority: 3,
    width: "84px",
    minWidth: 84,
    align: "right",
    exportField: "asn",
  },
  {
    key: "location",
    label: "City / Region",
    group: "network",
    defaultVisible: false,
    priority: 3,
    width: "140px",
    minWidth: 140,
    align: "left",
    exportField: "city",
  },
  {
    key: "exitIp",
    label: "Exit IP",
    group: "network",
    defaultVisible: false,
    priority: 3,
    width: "124px",
    minWidth: 124,
    align: "left",
    exportField: "exitIp",
  },
  {
    key: "reachable",
    label: "Reachable",
    group: "probe",
    defaultVisible: false,
    priority: 3,
    width: "96px",
    minWidth: 96,
    align: "left",
    sortKey: "reachability",
    exportField: "lastProbeOk",
  },
  {
    key: "lastChecked",
    label: "Last checked",
    group: "probe",
    defaultVisible: false,
    priority: 3,
    width: "108px",
    minWidth: 108,
    align: "left",
    sortKey: "lastChecked",
    exportField: "lastInspectionAt",
  },
  {
    key: "failures",
    label: "Failures",
    group: "probe",
    defaultVisible: false,
    priority: 3,
    width: "96px",
    minWidth: 96,
    align: "right",
    exportField: "consecutiveFailures",
  },
  {
    key: "probeLevel",
    label: "Probe level",
    group: "probe",
    defaultVisible: false,
    priority: 3,
    width: "88px",
    minWidth: 88,
    align: "left",
    exportField: "probeLevel",
  },
  {
    key: "nextProbe",
    label: "Next probe",
    group: "probe",
    defaultVisible: false,
    priority: 3,
    width: "112px",
    minWidth: 112,
    align: "left",
    exportField: "nextProbeAt",
  },
  {
    key: "inspectionStatus",
    label: "Inspection status",
    group: "probe",
    defaultVisible: false,
    priority: 3,
    width: "116px",
    minWidth: 116,
    align: "left",
    exportField: "lastInspectionStatus",
  },
  {
    key: "lastSeen",
    label: "Last seen",
    group: "source",
    defaultVisible: true,
    priority: 3,
    width: "96px",
    minWidth: 96,
    align: "left",
    sortKey: "lastSeen",
    exportField: "lastSeenAt",
  },
  {
    key: "actions",
    label: "Actions",
    group: "identity",
    defaultVisible: true,
    required: true,
    priority: 1,
    width: "76px",
    minWidth: 76,
    align: "right",
  },
]

export const NODE_COLUMN_BY_KEY = Object.fromEntries(
  NODE_COLUMNS.map((column) => [column.key, column]),
) as Record<NodeColumnKey, NodeColumnDef>

/**
 * Frontend sort key -> server sort parameter. Every exposed key is ordered by
 * the backend; the loaded window is never re-sorted client-side. The P2-derived
 * keys map to the maintained metric columns: country/latency are served
 * directly, speed as `throughput`, unlock as `unlock` (rank) and unlockCount as
 * `unlock_count` (granted). The API projects those same maintained values onto
 * inspectionUnlockStatus/Granted/Total, so the order, the Unlock cell and the
 * export always agree.
 */
export const SERVER_SORT_KEYS: Partial<Record<NodeSortKey, string>> = {
  endpoint: "endpoint",
  country: "country",
  protocol: "protocol",
  latency: "latency",
  speed: "throughput",
  unlock: "unlock",
  unlockCount: "unlock_count",
  trust: "trust",
  tier: "tier",
  lastSeen: "last_seen",
  name: "name",
  score: "score",
  lastChecked: "last_checked",
  reachability: "reachability",
}

/** Filter value vocabularies shared by the URL and cell menus. */
export const NODE_PROTOCOLS: string[] = [
  "http",
  "socks5",
  "ss",
  "vmess",
  "vless",
  "trojan",
  "hysteria2",
  "tuic",
  "anytls",
]

export const NODE_TRUSTS: string[] = ["T0", "T1", "T2", "T3", "T4"]

export const NODE_TIERS: string[] = [
  "core",
  "good",
  "probation",
  "flaky",
  "dead",
  "archived",
]

export const NODE_UNLOCK_STATES = [
  "granted",
  "partial",
  "blocked",
  "unknown",
] as const

export const NODE_SOURCE_CATEGORIES: string[] = [
  "paid_subscription",
  "public_free",
  "wild",
  "unclassified",
]

/** User-resized column widths, in pixels, keyed by column. */
export type NodeColumnWidths = Partial<Record<NodeColumnKey, number>>

export const NODE_COLUMN_WIDTHS_STORAGE_KEY = "haomesh:node-column-widths:v1"
export const NODE_COLUMN_MAX_WIDTH = 640
const PIXEL_TRACK = /^(\d+(?:\.\d+)?)px$/

function clampWidth(width: number, minWidth: number) {
  return Math.min(NODE_COLUMN_MAX_WIDTH, Math.max(minWidth, Math.round(width)))
}

/**
 * Numeric fallback for a column that still renders its registry CSS track
 * (including `fr` units). The table only switches a column to a fixed pixel
 * track after the user resizes it, so this value is used solely to seed the
 * first resize step and as an aria fallback before the browser has laid out
 * and measured the actual track width.
 */
export function defaultNodeColumnWidth(column: NodeColumnDef): number {
  const match = PIXEL_TRACK.exec(column.width)
  return clampWidth(match ? Number(match[1]) : column.minWidth, column.minWidth)
}

/** User-resized pixel width, or null while the column uses its CSS track. */
export function nodeColumnPixelWidth(
  column: NodeColumnDef,
  widths: NodeColumnWidths,
): number | null {
  const stored = widths[column.key]
  if (typeof stored !== "number" || !Number.isFinite(stored)) return null
  return clampWidth(stored, column.minWidth)
}

/** Parses persisted widths; corrupt JSON and unknown keys are ignored. */
export function parseNodeColumnWidths(raw: string | null | undefined): NodeColumnWidths {
  if (!raw) return {}
  let data: unknown
  try {
    data = JSON.parse(raw)
  } catch {
    return {}
  }
  if (typeof data !== "object" || data === null || Array.isArray(data)) return {}
  const widths: NodeColumnWidths = {}
  for (const [key, value] of Object.entries(data)) {
    if (!isNodeColumnKey(key)) continue
    if (typeof value !== "number" || !Number.isFinite(value)) continue
    widths[key] = clampWidth(value, NODE_COLUMN_BY_KEY[key].minWidth)
  }
  return widths
}

export function loadNodeColumnWidths(): NodeColumnWidths {
  if (typeof window === "undefined") return {}
  try {
    return parseNodeColumnWidths(window.localStorage.getItem(NODE_COLUMN_WIDTHS_STORAGE_KEY))
  } catch {
    return {}
  }
}

export function saveNodeColumnWidths(widths: NodeColumnWidths) {
  if (typeof window === "undefined") return
  try {
    if (Object.keys(widths).length === 0) {
      window.localStorage.removeItem(NODE_COLUMN_WIDTHS_STORAGE_KEY)
    } else {
      window.localStorage.setItem(NODE_COLUMN_WIDTHS_STORAGE_KEY, JSON.stringify(widths))
    }
  } catch {
    // Storage can be unavailable in private or embedded contexts.
  }
}

export const NODE_COLUMN_GROUPS: ReadonlyArray<{
  id: NodeColumnGroup
  label: string
}> = [
  { id: "identity", label: "Identity" },
  { id: "network", label: "Network" },
  { id: "quality", label: "Quality" },
  { id: "source", label: "Source" },
  { id: "probe", label: "Probe" },
]

export interface NodeColumnPreferences {
  visible: Set<NodeColumnKey>
  /** Explicitly shown columns survive responsive priority hiding. */
  forced: Set<NodeColumnKey>
  /**
   * Display order of the reorderable columns. Pinned select/node are never
   * stored here: they always render at positions 1 and 2. Keys missing from
   * the list are merged back in at their registry position (hidden columns
   * included), so a partial list never moves an unmentioned column.
   */
  order: NodeColumnKey[]
}

export function isPinnedNodeColumn(key: NodeColumnKey): boolean {
  return NODE_COLUMN_BY_KEY[key].pinned === true
}

/** Registry order of every reorderable column (select/node excluded). */
export function defaultNodeColumnOrder(): NodeColumnKey[] {
  return NODE_COLUMNS.filter((column) => !column.pinned).map(
    (column) => column.key,
  )
}

/**
 * Normalizes a stored order: unknown and duplicate keys are ignored, pinned
 * keys are dropped (the table always places them first) and known keys the
 * list is missing are merged back in at their registry position. The last part
 * matters for partial lists (legacy `cols` deltas): appending
 * unmentioned columns would move a column the user shows later to the end, and
 * would turn a delta list such as `tags` into "tags first".
 */
export function normalizeNodeColumnOrder(
  raw: readonly unknown[],
): NodeColumnKey[] {
  const requested: NodeColumnKey[] = []
  const requestedSet = new Set<NodeColumnKey>()
  for (const value of raw) {
    if (typeof value !== "string" || !isNodeColumnKey(value)) continue
    if (NODE_COLUMN_BY_KEY[value].pinned || requestedSet.has(value)) continue
    requestedSet.add(value)
    requested.push(value)
  }
  const registry = NODE_COLUMNS.filter((column) => !column.pinned)
  const registryIndex = new Map<NodeColumnKey, number>(
    registry.map((column, index) => [column.key, index]),
  )
  // Unmentioned keys stay in registry order, but only up to the registry
  // position of the next mentioned key. This reconstructs the registry order
  // for delta lists while preserving a custom order for the mentioned keys.
  const unmentioned = registry
    .filter((column) => !requestedSet.has(column.key))
    .map((column) => column.key)
  const order: NodeColumnKey[] = []
  let next = 0
  for (const key of requested) {
    const position = registryIndex.get(key) ?? 0
    while (
      next < unmentioned.length &&
      (registryIndex.get(unmentioned[next]) ?? 0) < position
    ) {
      order.push(unmentioned[next])
      next += 1
    }
    order.push(key)
  }
  while (next < unmentioned.length) {
    order.push(unmentioned[next])
    next += 1
  }
  return order
}

/**
 * Full key sequence used for rendering metadata: pinned select/node first,
 * then the saved order, then any registry key the order is missing.
 */
export function orderedNodeColumnKeys(
  prefs: NodeColumnPreferences,
): NodeColumnKey[] {
  const keys: NodeColumnKey[] = []
  const seen = new Set<NodeColumnKey>()
  for (const column of NODE_COLUMNS) {
    if (!column.pinned) continue
    seen.add(column.key)
    keys.push(column.key)
  }
  for (const key of prefs.order) {
    if (!isNodeColumnKey(key) || seen.has(key)) continue
    if (NODE_COLUMN_BY_KEY[key].pinned) continue
    seen.add(key)
    keys.push(key)
  }
  for (const column of NODE_COLUMNS) {
    if (seen.has(column.key)) continue
    seen.add(column.key)
    keys.push(column.key)
  }
  return keys
}

/**
 * Swaps two reorderable columns in the stored order. The picker passes the
 * adjacent visible column as the target, so hidden columns between the two do
 * not make an Up/Down action look like a no-op.
 */
export function swapNodeColumnOrder(
  prefs: NodeColumnPreferences,
  key: NodeColumnKey,
  target: NodeColumnKey,
): NodeColumnPreferences {
  if (key === target || isPinnedNodeColumn(key) || isPinnedNodeColumn(target)) {
    return prefs
  }
  const order = orderedNodeColumnKeys(prefs)
  const from = order.indexOf(key)
  const to = order.indexOf(target)
  if (from < 0 || to < 0) return prefs
  ;[order[from], order[to]] = [order[to], order[from]]
  return { ...prefs, order: normalizeNodeColumnOrder(order) }
}

export function defaultColumnPreferences(): NodeColumnPreferences {
  const visible = new Set<NodeColumnKey>()
  for (const column of NODE_COLUMNS) {
    if (column.defaultVisible) visible.add(column.key)
  }
  return {
    visible,
    forced: new Set(),
    order: defaultNodeColumnOrder(),
  }
}

export function isNodeColumnKey(value: string): value is NodeColumnKey {
  return Object.prototype.hasOwnProperty.call(NODE_COLUMN_BY_KEY, value)
}

/**
 * `cols` accepts a token list:
 *   - a bare key        shows that column (legacy links also used bare keys)
 *   - `+key`            forces a default column to stay visible at narrow widths
 *   - `-key`            hides a default column
 * Unknown keys are ignored. Required columns are always visible.
 *
 * Token order is only the display order for a full sequence. A full sequence
 * always carries the bare required anchor (today `actions`); legacy delta
 * lists (`tags`, `+speed`, `-country`, ...) never did, so their tokens must
 * not imply a position. Otherwise a compact `cols=tags` link would put Tags
 * before Country on reload.
 */
export function parseColumnParam(raw: string): NodeColumnPreferences {
  const prefs = defaultColumnPreferences()
  const ordered: NodeColumnKey[] = []
  let orderBearing = false
  const markOrder = (key: NodeColumnKey) => {
    if (!ordered.includes(key)) ordered.push(key)
  }
  for (const rawToken of raw.split(",")) {
    const token = rawToken.trim()
    if (!token) continue
    const prefix = token[0]
    const force = prefix === "+"
    const hide = prefix === "-"
    const keyText = force || hide ? token.slice(1) : token
    if (!isNodeColumnKey(keyText)) continue
    const column = NODE_COLUMN_BY_KEY[keyText]
    if (column.required) {
      // Required columns cannot be hidden. A bare required non-pinned token
      // doubles as the marker of a full display sequence.
      if (!hide) {
        if (!column.pinned) orderBearing = true
        markOrder(keyText)
      }
      continue
    }
    if (hide) {
      prefs.visible.delete(keyText)
      prefs.forced.delete(keyText)
      continue
    }
    prefs.visible.add(keyText)
    if (force || !column.defaultVisible) prefs.forced.add(keyText)
    markOrder(keyText)
  }
  prefs.order = normalizeNodeColumnOrder(orderBearing ? ordered : [])
  return prefs
}

export function serializeColumnParam(
  prefs: NodeColumnPreferences,
): string | null {
  const visibleOrdered = orderedNodeColumnKeys(prefs)
    .map((key) => NODE_COLUMN_BY_KEY[key])
    .filter(
      (column) =>
        !column.pinned &&
        (column.required || prefs.visible.has(column.key)),
    )
  const registryVisible = NODE_COLUMNS.filter(
    (column) =>
      !column.pinned && (column.required || prefs.visible.has(column.key)),
  )
  const customOrder =
    visibleOrdered.length !== registryVisible.length ||
    visibleOrdered.some(
      (column, index) => column.key !== registryVisible[index].key,
    )
  // A visible token (a bare addition, a forced column, or a reordered
  // sequence) is only unambiguous when the whole visible sequence is written
  // out. The bare required `actions` token anchors that sequence. Delta tokens
  // are reserved for the compact hide-only form, which carries no position.
  const needsVisibleTokens =
    customOrder ||
    visibleOrdered.some(
      (column) =>
        !column.required &&
        (!column.defaultVisible || prefs.forced.has(column.key)),
    )
  const tokens: string[] = []
  if (needsVisibleTokens) {
    for (const column of visibleOrdered) {
      if (column.required) tokens.push(column.key)
      else if (column.defaultVisible) {
        tokens.push(prefs.forced.has(column.key) ? `+${column.key}` : column.key)
      } else {
        tokens.push(column.key)
      }
    }
    for (const column of NODE_COLUMNS) {
      if (column.pinned || column.required || !column.defaultVisible) continue
      if (!prefs.visible.has(column.key)) tokens.push(`-${column.key}`)
    }
  } else {
    for (const column of NODE_COLUMNS) {
      if (column.pinned || column.required || !column.defaultVisible) continue
      if (!prefs.visible.has(column.key)) tokens.push(`-${column.key}`)
    }
  }
  return tokens.length > 0 ? tokens.join(",") : null
}

export const NODE_COLUMN_ORDER_STORAGE_KEY = "haomesh:node-column-order:v1"
export const NODE_COLUMN_PREFERENCES_STORAGE_KEY = "haomesh:node-column-preferences:v1"

/**
 * Parses the complete persisted column preferences (visibility, forced
 * responsive overrides and order). Unknown keys are ignored, required columns
 * are always visible and pinned columns are excluded from the stored order.
 * Returns null for missing/corrupt payloads so callers can fall back to the
 * legacy order-only key or defaults.
 */
export function parseNodeColumnPreferences(
  raw: string | null | undefined,
): NodeColumnPreferences | null {
  if (!raw) return null
  let data: unknown
  try {
    data = JSON.parse(raw)
  } catch {
    return null
  }
  if (typeof data !== "object" || data === null || Array.isArray(data)) return null
  const record = data as Record<string, unknown>
  if (!Array.isArray(record.visible)) return null
  const visible = new Set<NodeColumnKey>()
  for (const value of record.visible) {
    if (typeof value === "string" && isNodeColumnKey(value)) visible.add(value)
  }
  for (const column of NODE_COLUMNS) {
    if (column.required) visible.add(column.key)
  }
  const forced = new Set<NodeColumnKey>()
  if (Array.isArray(record.forced)) {
    for (const value of record.forced) {
      if (typeof value !== "string" || !isNodeColumnKey(value)) continue
      const column = NODE_COLUMN_BY_KEY[value]
      if (!column.required && visible.has(value)) forced.add(value)
    }
  }
  const order = Array.isArray(record.order)
    ? normalizeNodeColumnOrder(record.order)
    : defaultNodeColumnOrder()
  return { visible, forced, order }
}

export function serializeNodeColumnPreferences(
  prefs: NodeColumnPreferences,
): string {
  return JSON.stringify({
    visible: NODE_COLUMNS.filter(
      (column) => column.required || prefs.visible.has(column.key),
    ).map((column) => column.key),
    forced: NODE_COLUMNS.filter(
      (column) =>
        !column.required &&
        prefs.visible.has(column.key) &&
        prefs.forced.has(column.key),
    ).map((column) => column.key),
    order: normalizeNodeColumnOrder(prefs.order),
  })
}

export function loadNodeColumnPreferences(): NodeColumnPreferences | null {
  if (typeof window === "undefined") return null
  try {
    return parseNodeColumnPreferences(
      window.localStorage.getItem(NODE_COLUMN_PREFERENCES_STORAGE_KEY),
    )
  } catch {
    return null
  }
}

export function saveNodeColumnPreferences(prefs: NodeColumnPreferences) {
  if (typeof window === "undefined") return
  try {
    window.localStorage.setItem(
      NODE_COLUMN_PREFERENCES_STORAGE_KEY,
      serializeNodeColumnPreferences(prefs),
    )
  } catch {
    // Storage can be unavailable in private or embedded contexts.
  }
}

/** Parses the persisted order; corrupt JSON and unknown keys are ignored. */
export function parseNodeColumnOrder(
  raw: string | null | undefined,
): NodeColumnKey[] | null {
  if (!raw) return null
  let data: unknown
  try {
    data = JSON.parse(raw)
  } catch {
    return null
  }
  if (!Array.isArray(data)) return null
  return normalizeNodeColumnOrder(data)
}

export function loadNodeColumnOrder(): NodeColumnKey[] | null {
  if (typeof window === "undefined") return null
  try {
    return parseNodeColumnOrder(
      window.localStorage.getItem(NODE_COLUMN_ORDER_STORAGE_KEY),
    )
  } catch {
    return null
  }
}

export function saveNodeColumnOrder(order: readonly NodeColumnKey[]) {
  if (typeof window === "undefined") return
  try {
    window.localStorage.setItem(
      NODE_COLUMN_ORDER_STORAGE_KEY,
      JSON.stringify(order),
    )
  } catch {
    // Storage can be unavailable in private or embedded contexts.
  }
}

/** Applies a browser-stored order to fresh default preferences. */
export function applyNodeColumnOrder(
  prefs: NodeColumnPreferences,
  order: readonly NodeColumnKey[] | null,
): NodeColumnPreferences {
  if (!order) return prefs
  return { ...prefs, order: normalizeNodeColumnOrder(order) }
}

/**
 * Priority is applied to the viewport: at >=1440 all, 1280-1439 hides priority
 * 3, 1024-1279 keeps priority 1 only. Columns the user explicitly enabled are
 * kept even when their priority would hide them; the table then scrolls
 * horizontally instead of silently dropping the user's choice.
 *
 * The result follows the saved column order; pinned select/node always lead.
 */
export function effectiveNodeColumns(
  prefs: NodeColumnPreferences,
  maxPriority: 1 | 2 | 3,
): NodeColumnDef[] {
  return orderedNodeColumnKeys(prefs)
    .map((key) => NODE_COLUMN_BY_KEY[key])
    .filter(
      (column) =>
        column.required ||
        (prefs.visible.has(column.key) &&
          (column.priority <= maxPriority || prefs.forced.has(column.key))),
    )
}

export type QuickFilterId =
  | "healthy"
  | "unreachable"
  | "unprobed"
  | "expiring"
  | "public"
  | "disabled"

export interface QuickFilterDef {
  id: QuickFilterId
  label: string
  /** Server query token; absent means the filter runs on loaded rows only. */
  token?: string
  loadedOnly: boolean
}

export const QUICK_FILTERS: readonly QuickFilterDef[] = [
  {
    id: "healthy",
    label: "Healthy",
    token: "(tier:core OR tier:good)",
    loadedOnly: false,
  },
  {
    id: "unreachable",
    label: "Unreachable",
    token: "tier:dead",
    loadedOnly: false,
  },
  {
    id: "unprobed",
    label: "Not probed",
    token: "probe:unknown",
    loadedOnly: false,
  },
  {
    id: "expiring",
    label: "Source expiring (loaded)",
    loadedOnly: true,
  },
  {
    id: "public",
    label: "Public",
    token: "vis:public",
    loadedOnly: false,
  },
  {
    id: "disabled",
    label: "Disabled",
    token: "enabled:false",
    loadedOnly: false,
  },
]

const QUICK_FILTER_IDS = new Set<string>(QUICK_FILTERS.map((item) => item.id))

export function parseQuickParam(raw: string): Set<QuickFilterId> {
  const result = new Set<QuickFilterId>()
  for (const token of raw.split(",")) {
    const id = token.trim()
    if (QUICK_FILTER_IDS.has(id)) result.add(id as QuickFilterId)
  }
  return result
}

export function serializeQuickParam(quick: ReadonlySet<QuickFilterId>): string | null {
  const tokens = QUICK_FILTERS.filter((item) => quick.has(item.id)).map((item) => item.id)
  return tokens.length > 0 ? tokens.join(",") : null
}

/** Appends the server-backed quick filters to the composed query. */
export function quickFilterTokens(quick: ReadonlySet<QuickFilterId>): string[] {
  return QUICK_FILTERS.filter(
    (item) => item.token != null && quick.has(item.id),
  ).map((item) => item.token as string)
}

/**
 * True when `OR` appears as an operator token outside every pair of
 * parentheses. Mirrors the backend lexer (internal/query/query.go): words are
 * split on whitespace and parentheses, and AND/OR/NOT are case-insensitive.
 */
function hasTopLevelQueryOr(expression: string): boolean {
  let depth = 0
  let word = ""
  const flushWord = () => {
    const isOr = depth === 0 && word.toUpperCase() === "OR"
    word = ""
    return isOr
  }
  for (const char of expression) {
    if (char === "(") {
      if (flushWord()) return true
      depth += 1
    } else if (char === ")") {
      if (flushWord()) return true
      depth = Math.max(0, depth - 1)
    } else if (/\s/.test(char)) {
      if (flushWord()) return true
    } else {
      word += char
    }
  }
  return flushWord()
}

/**
 * Groups a raw q expression before it is ANDed with another term.
 *
 * The query language parses AND tighter than OR, so appending `AND <term>`
 * to `a OR b` would otherwise only constrain the `b` branch. Expressions
 * without a top-level OR are returned unchanged so ordinary queries keep
 * their original spelling.
 */
export function groupNodeQuery(expression: string): string {
  const trimmed = expression.trim()
  if (!trimmed) return ""
  return hasTopLevelQueryOr(trimmed) ? `(${trimmed})` : trimmed
}

/** Context handed to every cell renderer. Callbacks are row-scoped closures. */
export interface NodeCellContext {
  selected: boolean
  toggling: boolean
  relativeFormatter: Intl.RelativeTimeFormat
  onToggleSelected: (checked: boolean) => void
  onOpen: () => void
  onProbe: () => void
  onTag: () => void
  onToggleEnabled: () => void
}
