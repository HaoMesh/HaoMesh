import { request } from "./client"

export type DetectionStatus = "granted" | "blocked" | "unknown"

export interface DetectionTarget {
  name: string
  url: string
  expectMarker?: string
}

export interface DetectionPlan {
  id: string
  name: string
  scopeExpression: string
  targets: DetectionTarget[]
  intervalSec: number
  enabled: boolean
  lastRunAt?: string
  nextRunAt?: string
  createdAt: string
  updatedAt: string
}

export interface DetectionResult {
  id: string
  planId?: string
  planName?: string
  nodeId: string
  nodeName?: string
  nodeServer?: string
  target: string
  url?: string
  status: DetectionStatus
  evidence: string
  httpStatus?: number
  durationMs: number
  probedAt: string
}

export interface NodeDetectionPlan extends DetectionPlan {
  matchesNode: boolean
}

// --- Node inspection (ip.cx style, see docs/design/node-inspection.md) ---

export type InspectionCheckId =
  | "ip_properties"
  | "geolocation"
  | "multi_geo"
  | "local_network"
  | "connectivity"
  | "ai_unlock"
  | "webrtc_leak"
  | "dns_leak"
  | "cloudflare"
  | "cdn_hit"

export type InspectionCheckStatus = "ok" | "blocked" | "unknown" | "error"
export type InspectionStatus = "pending" | "running" | "completed" | "failed"

export type InspectionData = Record<string, unknown> | unknown[] | string | number | boolean | null

export interface InspectionCheckResult {
  status: InspectionCheckStatus
  data?: InspectionData
  evidence?: string
}

export interface Inspection {
  id: string
  /** Same value as id; returned by the async 202 contract. */
  inspectionId?: string
  nodeId: string
  runId: string
  status: InspectionStatus
  checks: InspectionCheckId[]
  results?: Record<string, InspectionCheckResult>
  createdAt: string
  completedAt?: string
}

export function listNodeInspections(
  nodeId: string,
  limit = 20,
): Promise<{ inspections: Inspection[] }> {
  const search = new URLSearchParams({ limit: String(limit) })
  return request(
    `/api/v1/nodes/${encodeURIComponent(nodeId)}/inspections?${search.toString()}`,
    { cache: "no-store" },
  )
}

export function listNodeInspectionRuns(
  nodeId: string,
  limit = 20,
): Promise<{ runs: Inspection[] }> {
  const search = new URLSearchParams({ limit: String(limit) })
  return request(
    `/api/v1/nodes/${encodeURIComponent(nodeId)}/inspection-runs?${search.toString()}`,
    { cache: "no-store" },
  )
}

export function listDetectionPlans(): Promise<{ plans: DetectionPlan[] }> {
  return request("/api/v1/detection-plans")
}

export function runDetectionPlan(id: string): Promise<DetectionPlan> {
  return request(`/api/v1/detection-plans/${encodeURIComponent(id)}/run`, { method: "POST" })
}

export function listNodeDetectionResults(nodeId: string): Promise<{
  results: DetectionResult[]
  plans: NodeDetectionPlan[]
}> {
  return request(`/api/v1/nodes/${encodeURIComponent(nodeId)}/detection-results`, {
    cache: "no-store",
  })
}

// --- Inspection center: batch queue and schedules (docs/design/inspection-center.md) ---

export type InspectionJobStatus =
  | "queued"
  | "running"
  | "completed"
  | "partial"
  | "failed"
  | "cancelled"

export type InspectionItemStatus =
  | "queued"
  | "running"
  | "completed"
  | "failed"
  | "skipped"
  | "cancelled"

export interface InspectionJob {
  id: string
  name: string
  scopeExpression: string
  checks: InspectionCheckId[]
  total: number
  queued: number
  running: number
  completed: number
  failed: number
  skipped: number
  cancelled: number
  status: InspectionJobStatus
  createdAt: string
  startedAt?: string
  finishedAt?: string
}

export interface InspectionJobItem {
  id: number
  nodeId: string
  nodeName: string
  nodeServer: string
  status: InspectionItemStatus
  inspectionId?: string
  runId?: string
  errorCode?: string
  errorMessage?: string
  createdAt: string
  startedAt?: string
  finishedAt?: string
}

export interface InspectionJobDetail extends InspectionJob {
  items: InspectionJobItem[]
}

export interface CreateInspectionJobInput {
  name: string
  scope?: string
  nodeIds?: string[]
  checks: InspectionCheckId[]
}

export interface InspectionSchedule {
  id: string
  name: string
  scopeExpression: string
  checks: InspectionCheckId[]
  intervalSec: number
  enabled: boolean
  lastRunAt?: string
  nextRunAt?: string
  createdAt: string
  updatedAt: string
}

export interface CreateInspectionScheduleInput {
  name: string
  scopeExpression: string
  checks: InspectionCheckId[]
  intervalSec?: number
  enabled?: boolean
}

export type UpdateInspectionScheduleInput = Partial<CreateInspectionScheduleInput>

export interface RunInspectionScheduleResult {
  job: InspectionJob
  schedule: InspectionSchedule
}

export function listInspectionJobs(params?: {
  limit?: number
  offset?: number
  status?: InspectionJobStatus
}): Promise<{ jobs: InspectionJob[] }> {
  const search = new URLSearchParams()
  if (params?.limit != null) search.set("limit", String(params.limit))
  if (params?.offset != null) search.set("offset", String(params.offset))
  if (params?.status) search.set("status", params.status)
  const query = search.toString()
  return request(`/api/v1/inspection-jobs${query ? `?${query}` : ""}`, {
    cache: "no-store",
  })
}

export function createInspectionJob(
  input: CreateInspectionJobInput,
): Promise<InspectionJob> {
  return request("/api/v1/inspection-jobs", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export function getInspectionJob(
  id: string,
  params?: { itemLimit?: number; itemOffset?: number },
): Promise<InspectionJobDetail> {
  const search = new URLSearchParams()
  if (params?.itemLimit != null) search.set("itemLimit", String(params.itemLimit))
  if (params?.itemOffset != null) search.set("itemOffset", String(params.itemOffset))
  const query = search.toString()
  return request(
    `/api/v1/inspection-jobs/${encodeURIComponent(id)}${query ? `?${query}` : ""}`,
    { cache: "no-store" },
  )
}

export function cancelInspectionJob(id: string): Promise<InspectionJob> {
  return request(
    `/api/v1/inspection-jobs/${encodeURIComponent(id)}/cancel`,
    { method: "POST" },
  )
}

export function deleteInspectionJob(id: string): Promise<{ deleted: boolean }> {
  return request(`/api/v1/inspection-jobs/${encodeURIComponent(id)}`, {
    method: "DELETE",
  })
}

export function cleanupInspectionJobs(
  mode: "finished" | "failed" = "finished",
): Promise<{ deleted: number }> {
  return request("/api/v1/inspection-jobs/cleanup", {
    method: "POST",
    body: JSON.stringify({ mode }),
  })
}

export function listInspectionSchedules(): Promise<{
  schedules: InspectionSchedule[]
}> {
  return request("/api/v1/inspection-schedules", { cache: "no-store" })
}

export function createInspectionSchedule(
  input: CreateInspectionScheduleInput,
): Promise<InspectionSchedule> {
  return request("/api/v1/inspection-schedules", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export function updateInspectionSchedule(
  id: string,
  input: UpdateInspectionScheduleInput,
): Promise<InspectionSchedule> {
  return request(`/api/v1/inspection-schedules/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(input),
  })
}

export function deleteInspectionSchedule(id: string): Promise<{ ok: boolean }> {
  return request(`/api/v1/inspection-schedules/${encodeURIComponent(id)}`, {
    method: "DELETE",
  })
}

export function runInspectionSchedule(
  id: string,
): Promise<RunInspectionScheduleResult> {
  return request(
    `/api/v1/inspection-schedules/${encodeURIComponent(id)}/run`,
    { method: "POST" },
  )
}

export type DetectionTargetCategory = "unlock" | "region" | "ip_profile" | "latency"

export interface DetectionTargetConfig {
  id: string
  category: DetectionTargetCategory
  name: string
  endpoint: string
  expectMarker?: string
  enabled: boolean
  sortOrder: number
  builtin: boolean
  sourceLabel?: string
  sourceUrl?: string
  sourceSyncedAt?: string
  updatedAt?: string
  tagSlug?: string
  matchDomains?: string[]
}

export interface DetectionTargetsResponse {
  categories: Record<DetectionTargetCategory, DetectionTargetConfig[]>
  usingBuiltin: Record<DetectionTargetCategory, boolean>
}

export function listDetectionTargets(): Promise<DetectionTargetsResponse> {
  return request("/api/v1/detection-targets")
}

export function createDetectionTarget(input: {
  category: DetectionTargetCategory
  name: string
  endpoint: string
  expectMarker?: string
  enabled?: boolean
  sortOrder?: number
  tagSlug?: string
  matchDomains?: string[]
}): Promise<DetectionTargetConfig> {
  return request("/api/v1/detection-targets", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export function updateDetectionTarget(
  id: string,
  input: {
    name?: string
    endpoint?: string
    expectMarker?: string
    enabled?: boolean
    sortOrder?: number
    tagSlug?: string
    matchDomains?: string[]
  },
): Promise<DetectionTargetConfig> {
  return request(`/api/v1/detection-targets/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(input),
  })
}

export function deleteDetectionTarget(id: string): Promise<void> {
  return request(`/api/v1/detection-targets/${encodeURIComponent(id)}`, {
    method: "DELETE",
  })
}

export function resetDetectionTargets(category: DetectionTargetCategory): Promise<void> {
  return request("/api/v1/detection-targets/reset", {
    method: "POST",
    body: JSON.stringify({ category }),
  })
}

export interface GenerateDetectionTargetRouteInput {
  name: string
  endpoint?: string
  tagSlug?: string
  matchDomains?: string[]
  ruleSetId?: string
  targetStrategy?: string
  priority?: number
  createPolicyGroup?: boolean
  policyGroupName?: string
  failClosed?: boolean
}

export interface GenerateDetectionTargetRouteResult {
  tagKey: string
  created: number
  updated: number
  rules: Array<{ id: string; name: string }>
  policyGroupCreated?: boolean
  policyGroupName?: string
}

export function generateDetectionTargetRoute(
  input: GenerateDetectionTargetRouteInput,
): Promise<GenerateDetectionTargetRouteResult> {
  return request("/api/v1/detection-targets/generate-route", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export type UpstreamPresetDomain =
  | "templates"
  | "routing"
  | "hosts"
  | "detection_targets"
  | "tag_rules"
  | "all"

export interface UpstreamPreset {
  id: string
  domain: Exclude<UpstreamPresetDomain, "all">
  category?: DetectionTargetCategory
  name: string
  description: string
  sourceLabel: string
  sourceUrl: string
  upstreamRawUrl?: string
  itemCount: number
}

export type UpstreamCompareSourceMode = "builtin" | "url" | "paste"

export interface SyncUpstreamPresetInput {
  domain: UpstreamPresetDomain
  presetId?: string
  category?: DetectionTargetCategory
  itemName?: string
  itemNames?: string[]
  ruleSetId?: string
  mode?: "add" | "replace"
  templateId?: string
  sourceMode?: UpstreamCompareSourceMode
  customUrl?: string
  customContent?: string
}

export interface SyncUpstreamPresetResult {
  domain: string
  presetId?: string
  itemName?: string
  mode: "remote" | "builtin" | "custom"
  imported: number
  updated: number
  syncedAt: string
  message: string
}

export interface DiffUpstreamPresetInput {
  domain: "routing" | "templates"
  presetId?: string
  ruleSetId?: string
  templateId?: string
  sourceMode?: UpstreamCompareSourceMode
  customUrl?: string
  customContent?: string
}

export type DiffUpstreamItemStatus = "added" | "modified" | "unchanged"

export interface DiffUpstreamItem {
  key: string
  name: string
  presetId?: string
  sourceLabel?: string
  sourceUrl?: string
  status: DiffUpstreamItemStatus
  diffSummary?: string
  upstream?: Record<string, unknown>
  current?: Record<string, unknown>
}

export interface DiffUpstreamSummary {
  added: number
  modified: number
  unchanged: number
}

export interface DiffUpstreamPresetResult {
  domain: string
  ruleSetId?: string
  mode: "remote" | "builtin" | "custom"
  detectedFormat?: string
  items: DiffUpstreamItem[]
  summary: DiffUpstreamSummary
  checkedAt: string
}

export function listUpstreamPresets(
  domain?: UpstreamPresetDomain,
): Promise<{ presets: UpstreamPreset[] }> {
  const qs = domain ? `?domain=${encodeURIComponent(domain)}` : ""
  return request(`/api/v1/upstream-presets${qs}`)
}

export function syncUpstreamPreset(
  input: SyncUpstreamPresetInput,
): Promise<SyncUpstreamPresetResult> {
  return request("/api/v1/upstream-presets/sync", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export function diffUpstreamPresets(
  input: DiffUpstreamPresetInput,
): Promise<DiffUpstreamPresetResult> {
  return request("/api/v1/upstream-presets/diff", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export interface InspectionPolicy {
  paidConcurrency: number
  paidIntervalMs: number
  freeConcurrency: number
  strictConnectivity: boolean
  googleVerifyUrl: string
  payloadVerifyUrl: string
  presetId: string
  sourceLabel?: string
  sourceUrl?: string
  updatedAt?: string
}

export interface InspectionPolicyPreset {
  id: string
  name: string
  description: string
  paidConcurrency: number
  paidIntervalMs: number
  freeConcurrency: number
  strictConnectivity: boolean
  googleVerifyUrl: string
  payloadVerifyUrl: string
  sourceLabel: string
  sourceUrl: string
}

export interface UpdateInspectionPolicyInput {
  presetId?: string
  paidConcurrency?: number
  paidIntervalMs?: number
  freeConcurrency?: number
  strictConnectivity?: boolean
  googleVerifyUrl?: string
  payloadVerifyUrl?: string
  sourceLabel?: string
  sourceUrl?: string
}

export function getInspectionPolicy(): Promise<{
  policy: InspectionPolicy
  presets: InspectionPolicyPreset[]
}> {
  return request("/api/v1/inspection-policy")
}

export function updateInspectionPolicy(
  input: UpdateInspectionPolicyInput,
): Promise<{
  policy: InspectionPolicy
  presets: InspectionPolicyPreset[]
}> {
  return request("/api/v1/inspection-policy", {
    method: "PUT",
    body: JSON.stringify(input),
  })
}

export interface NodeUnlockCheckResult {
  inspection: unknown
  checkedTargets: string[]
}

export function checkNodeUnlockTargets(
  nodeId: string,
  targets?: string[],
): Promise<NodeUnlockCheckResult> {
  return request(`/api/v1/nodes/${encodeURIComponent(nodeId)}/unlock-check`, {
    method: "POST",
    body: JSON.stringify({ targets: targets ?? [] }),
  })
}
