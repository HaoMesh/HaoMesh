import { request } from "./client"

export type SourceKind = "subscription_url" | "file" | "api" | "manual"
export type SourceCategory = "paid_subscription" | "public_free" | "wild" | "transparent" | "unclassified"
export type Visibility = "private" | "public"
export type TrustClass = "T0" | "T1" | "T2" | "T3" | "T4"
export type TagOrigin = "system" | "auto" | "rule" | "manual"
export type NodeIpType = "residential" | "datacenter" | "mobile"

export interface NodeTransport {
  type?: string
  path?: string
  host?: string
  serviceName?: string
}

export interface NodeSecurity {
  type?: string
  sni?: string
  fingerprint?: string
  publicKey?: string
  shortId?: string
  alpn?: string[]
  insecure?: boolean
}

export interface NodeMux {
  enabled?: boolean
  protocol?: string
  maxStreams?: number
}

export interface NodeTagDetail {
  key: string
  origin: TagOrigin
  confidence: number | null
}

export interface NodeSourceRef {
  id: string
  name: string
  namePrefix?: string
  /** Original node name in the source payload. */
  nameInSource?: string
  kind: SourceKind
  category: SourceCategory
  expiresAt: string | null
  active: boolean
  lastSeenAt: string
}

export interface NodePrimarySource {
  id: string
  name: string
  namePrefix?: string
  kind: SourceKind
  category: SourceCategory
  expiresAt: string | null
}

export interface NameReplacement {
  pattern: string
  replacement: string
}

export interface Source {
  id: string
  name: string
  namePrefix?: string
  kind: SourceKind
  category: SourceCategory
  url?: string
  visibility: Visibility
  trustClass: TrustClass
  refreshIntervalSec: number
  refreshCron?: string
  scheduleEnabled: boolean
  userAgent?: string
  headers?: Record<string, string>
  note?: string
  nameFilter?: string
  nameExclude?: string
  protocolAllow?: string[]
  protocolDeny?: string[]
  logo?: string
  groupName?: string
  parseUsage: boolean
  insecureTls: boolean
  recheckAfterRefresh: boolean
  autoCountry: boolean
  nameReplacements?: NameReplacement[]
  uniqueNames: boolean
  proxyNodeId?: string
  enabled: boolean
  archivedAt?: string
  lastFetchAt?: string
  lastSuccessAt?: string
  lastError?: string
  consecutiveFailures?: number
  quotaBytes?: number
  usedBytes?: number
  expiresAt?: string
  latestEntryCount?: number
  latestErrorCount?: number
  activeSightings?: number
  deliveryYield?: number
  probeTrafficBudgetBytes?: number
  noSpeedtest?: boolean
  healthState?: "active" | "cooling" | "paused" | "couldNotFetch"
  nextFetchAt?: string
  fetchSuccessRate24h?: number
}

export interface ProxyNode {
  id: string
  protocol: string
  server: string
  port: number
  displayName: string
  /** User-editable display alias (D-048). Omitted when unset. */
  alias?: string
  /** User-editable note shown in place of the address. Omitted when unset. */
  note?: string
  /** Primary source's original node name; list fallback between alias and displayName. */
  sourceName?: string
  visibility: Visibility
  trustClass: TrustClass
  tier: string
  score: number
  enabled: boolean
  lastSeenAt: string
  sourceCategory?: SourceCategory
  lastProbeOk?: boolean
  lastProbeAt?: string
  /** Latest completed check of any kind: max(probe time, inspection time). */
  lastCheckedAt?: string
  tags?: string[]
  transport?: NodeTransport
  security?: NodeSecurity
  mux?: NodeMux
  extra?: Record<string, string>
  dialerProxyNodeId?: string
  tagDetails?: NodeTagDetail[]
  sources?: NodeSourceRef[]
  primarySource?: NodePrimarySource | null
  ipType?: NodeIpType
  asn?: number
  city?: string
  region?: string
  consecutiveFailures?: number
  nextProbeAt?: string
  lastSuccessAt?: string
  latencyMs?: number
  throughputBps?: number
  country?: string
  exitIp?: string
  probeLevel?: number
  unlockStatus?: "granted" | "partial" | "blocked" | "unknown" | string
  inspectionUnlockStatus?: "granted" | "partial" | "blocked" | "unknown" | string
  inspectionGranted?: number
  inspectionTotal?: number
  lastInspectionId?: string
  lastInspectionAt?: string
  lastInspectionStatus?: "pending" | "running" | "completed" | "failed"
}

export interface IngestResult {
  sourceId: string
  snapshotId: string
  format: string
  nodes: number
  sightings: number
  errors: number
  notModified?: boolean
}

export interface IngestError {
  id: number
  sourceId: string
  rawEntry: string
  errorCode: string
  errorMessage: string
  occurredAt: string
}

export interface NodePage {
  nodes: ProxyNode[]
  nextCursor: string
  /** Present on the first page when the request used total=1. */
  total?: number
}

/** Server-side counters over the full q-filtered tenant catalog. */
export interface NodeStats {
  total: number
  enabled: number
  healthy: number
  unavailable: number
  pending: number
  noConclusion: number
  private: number
  public: number
}

export interface NodeFacetValue {
  value: string
  count: number
}

/** Server-side node grouping dimensions accepted by /nodes/groups. */
export type NodeGroupDimension =
  | "tier"
  | "protocol"
  | "trust"
  | "visibility"
  | "source_category"
  | "country"
  | "enabled"

export interface NodeGroupCount {
  /** Dimension value. Country uses "" for nodes without a measured country. */
  key: string
  count: number
}

/** Per-value counts for one grouping dimension over the q-filtered catalog. */
export interface NodeGroups {
  groups: NodeGroupCount[]
  /** Sum of all group counts, i.e. the q-filtered node total. */
  total: number
}

/** Value counts per dimension over the full q-filtered tenant catalog. */
export interface NodeFacets {
  protocol: NodeFacetValue[]
  trustClass: NodeFacetValue[]
  tier: NodeFacetValue[]
  visibility: NodeFacetValue[]
  enabled: NodeFacetValue[]
  sourceCategory: NodeFacetValue[]
  reachability: NodeFacetValue[]
  country: NodeFacetValue[]
}

export type ProbeTier = "core" | "good" | "probation" | "flaky" | "dead" | "archived"

export interface ProbeSummary {
  nodes: number
  scheduled: number
  leased: number
  due: number
  queueLagSeconds: number
  probes24h: number
  successRate24h: number
  p95LatencyMs: number
}

export interface ProbeTierCount {
  tier: ProbeTier
  count: number
}

export interface ProbeResult {
  id: number
  nodeId: string
  level: number
  ok: boolean
  latencyMs: number | null
  jitterMs?: number
  throughputBps?: number
  exitIp?: string
  country?: string
  asn?: number
  ipType?: string
  durationMs?: number
  errorCode: string
  errorMessage?: string
  probedAt: string
}

export interface ProbeTransition {
  nodeId: string
  fromTier: ProbeTier
  toTier: ProbeTier
  reason: string
  createdAt: string
}

export interface ProbeOverview {
  summary: ProbeSummary
  tiers: ProbeTierCount[]
  recent: ProbeResult[]
  transitions: ProbeTransition[]
}

export interface ProbeSourceBudget {
  sourceId: string
  name: string
  noSpeedtest: boolean
  limitBytes: number | null
  usedBytes: number
}

export interface ProbeBudget {
  globalBytes: number
  globalLimitBytes: number
  sources: ProbeSourceBudget[]
}

export interface SavedQuery {
  id: string
  name: string
  expression: string
  createdAt: string
  updatedAt: string
}

export function tagNode(id: string, add: string[], remove: string[]): Promise<{ ok: boolean }> {
  return request(`/api/v1/nodes/${encodeURIComponent(id)}/tags`, {
    method: "POST",
    body: JSON.stringify({ add, remove }),
  })
}

export interface UpdateNodeInput {
  enabled?: boolean
  /** Empty string clears the alias to NULL. */
  alias?: string
  /** Empty string clears the note to NULL. */
  note?: string
  // Endpoint edits recompute identity and re-seal credentials on the server.
  protocol?: string
  server?: string
  port?: number
  transport?: NodeTransport
  security?: NodeSecurity
  mux?: NodeMux
  extra?: Record<string, string>
  dialerProxyNodeId?: string
  // Credentials are write-only; omit a field to keep it unchanged.
  method?: string
  uuid?: string
  username?: string
  password?: string
  flow?: string
}

/**
 * Partial node update (D-048). At least one field is required. Alias and note
 * are presentation metadata only; the backend validates length and control
 * characters and returns invalid_alias / invalid_note with a message.
 */
export function updateNode(id: string, input: UpdateNodeInput): Promise<ProxyNode> {
  return request(`/api/v1/nodes/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(input),
  })
}

export function updateNodeEnabled(id: string, enabled: boolean): Promise<ProxyNode> {
  return updateNode(id, { enabled })
}

export function updateNodesEnabled(nodeIds: string[], enabled: boolean): Promise<{ ok: boolean; nodes: number }> {
  return request("/api/v1/nodes/enabled", {
    method: "POST",
    body: JSON.stringify({ nodeIds, enabled }),
  })
}

export function bulkTagNodes(
  nodeIds: string[],
  add: string[],
  remove: string[],
): Promise<{ ok: boolean; nodes: number }> {
  return request("/api/v1/nodes/tags", {
    method: "POST",
    body: JSON.stringify({ nodeIds, add, remove }),
  })
}

export function listSavedQueries(): Promise<{ queries: SavedQuery[] }> {
  return request("/api/v1/saved-queries")
}

export function listNodes(params: {
  q?: string
  limit?: number
  cursor?: string
  sort?: string
  dir?: "asc" | "desc"
  sort2?: string
  dir2?: "asc" | "desc"
  total?: boolean
  /** Optional grouping dimension. Must be paired with `group`. */
  groupBy?: NodeGroupDimension
  /** Group value; "" is the unknown-country bucket. */
  group?: string
}): Promise<NodePage> {
  const search = new URLSearchParams()
  if (params.q) search.set("q", params.q)
  if (params.limit) search.set("limit", String(params.limit))
  if (params.cursor) search.set("cursor", params.cursor)
  if (params.sort) search.set("sort", params.sort)
  if (params.dir) search.set("dir", params.dir)
  if (params.sort2) {
    search.set("sort2", params.sort2)
    if (params.dir2) search.set("dir2", params.dir2)
  }
  if (params.total) search.set("total", "1")
  if (params.groupBy) {
    search.set("groupBy", params.groupBy)
    // group="" is meaningful (unknown country), so presence matters, not truthiness.
    if (params.group !== undefined) search.set("group", params.group)
  }
  const suffix = search.toString()
  return request(`/api/v1/nodes${suffix ? `?${suffix}` : ""}`)
}

export function getNodeStats(q = ""): Promise<NodeStats> {
  const search = new URLSearchParams()
  if (q) search.set("q", q)
  const suffix = search.toString()
  return request(`/api/v1/nodes/stats${suffix ? `?${suffix}` : ""}`)
}

export function getNodeFacets(q = ""): Promise<NodeFacets> {
  const search = new URLSearchParams()
  if (q) search.set("q", q)
  const suffix = search.toString()
  return request(`/api/v1/nodes/facets${suffix ? `?${suffix}` : ""}`)
}

export function listNodeGroups(params: {
  q?: string
  groupBy: NodeGroupDimension
}): Promise<NodeGroups> {
  const search = new URLSearchParams({ groupBy: params.groupBy })
  if (params.q) search.set("q", params.q)
  return request(`/api/v1/nodes/groups?${search.toString()}`)
}

export function getNode(id: string): Promise<ProxyNode> {
  return request(`/api/v1/nodes/${encodeURIComponent(id)}`)
}

export function listNodeProbes(nodeId: string, limit = 30): Promise<{ probes: ProbeResult[] }> {
  const search = new URLSearchParams({ nodeId, limit: String(limit) })
  return request(`/api/v1/probes?${search.toString()}`)
}

export function listIngestErrors(params: {
  sourceId?: string
  limit?: number
} = {}): Promise<{ errors: IngestError[] }> {
  const search = new URLSearchParams()
  if (params.sourceId) search.set("sourceId", params.sourceId)
  if (params.limit) search.set("limit", String(params.limit))
  const suffix = search.toString()
  return request(`/api/v1/ingest-errors${suffix ? `?${suffix}` : ""}`)
}

export function getProbeOverview(): Promise<ProbeOverview> {
  return request("/api/v1/probes/overview")
}

export function getProbeBudget(): Promise<ProbeBudget> {
  return request("/api/v1/probes/budget")
}

export interface NodeGroup {
  id: string
  name: string
  color: string
  sortOrder: number
  nodeCount: number
  createdAt: string
  updatedAt: string
}

export interface CreateNodeGroupInput {
  name: string
  color?: string
  sortOrder?: number
}

export interface UpdateNodeGroupInput {
  name?: string
  color?: string
  sortOrder?: number
}

export function listManualNodeGroups(): Promise<{ groups: NodeGroup[] }> {
  return request("/api/v1/node-groups")
}

export function createManualNodeGroup(input: CreateNodeGroupInput): Promise<NodeGroup> {
  return request("/api/v1/node-groups", { method: "POST", body: JSON.stringify(input) })
}

export function updateManualNodeGroup(id: string, input: UpdateNodeGroupInput): Promise<NodeGroup> {
  return request(`/api/v1/node-groups/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(input),
  })
}

export function deleteManualNodeGroup(id: string): Promise<void> {
  return request(`/api/v1/node-groups/${encodeURIComponent(id)}`, { method: "DELETE" })
}

export function listNodeGroupMembers(id: string): Promise<{ nodeIds: string[] }> {
  return request(`/api/v1/node-groups/${encodeURIComponent(id)}/members`)
}

export function mutateManualNodeGroupMembers(
  id: string,
  nodeIds: string[],
  action: "add" | "remove",
): Promise<{ ok: boolean; nodes: number }> {
  return request(`/api/v1/node-groups/${encodeURIComponent(id)}/members`, {
    method: "POST",
    body: JSON.stringify({ nodeIds, action }),
  })
}

export interface BulkMutateNodeInput {
  nodeIds: string[]
  delete?: boolean
  groupId?: string
  visibility?: Visibility
  trustClass?: TrustClass
  country?: string
  dialerProxyNodeId?: string
  sourceId?: string
  tagsAdd?: string[]
  tagsRemove?: string[]
}

export function bulkMutateNodes(input: BulkMutateNodeInput): Promise<{ ok: boolean; nodes: number }> {
  return request("/api/v1/nodes/bulk", { method: "POST", body: JSON.stringify(input) })
}
