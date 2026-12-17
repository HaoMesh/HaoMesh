import { request } from "./client"
import type { TrustClass } from "./nodes"

export type PoolStrategy = "select" | "url-test" | "fallback" | "load-balance"

export type PoolLBStrategy =
  | ""
  | "sticky-sessions"
  | "consistent-hashing"
  | "round-robin"

export interface Pool {
  id: string
  name: string
  expression: string
  savedQueryId?: string
  strategy: PoolStrategy
  lbStrategy?: PoolLBStrategy
  routeRuleSetId?: string
  minTrustClass: TrustClass
  maxNodes: number
  dailyQuotaBytes: number
  rateLimitBps: number
  listenAddr: string
  listenPort: number
  enabled: boolean
  username?: string
  hasCustomPassword?: boolean
  createdAt: string
  updatedAt: string
}

export interface CreatePoolInput {
  name: string
  expression?: string
  savedQueryId?: string
  strategy: PoolStrategy
  lbStrategy?: PoolLBStrategy
  routeRuleSetId?: string
  minTrustClass: TrustClass
  maxNodes?: number
  dailyQuotaBytes: number
  rateLimitBps: number
  listenAddr?: string
  listenPort: number
  enabled?: boolean
  username?: string
  password?: string
}

export interface UpdatePoolInput {
  name?: string
  expression?: string
  savedQueryId?: string
  strategy?: PoolStrategy
  lbStrategy?: PoolLBStrategy
  routeRuleSetId?: string
  minTrustClass?: TrustClass
  maxNodes?: number
  listenAddr?: string
  listenPort?: number
  enabled?: boolean
  username?: string
  password?: string
}

export interface PoolPreview {
  content: string
  username: string
  password: string
  nodeCount: number
  strategy: string
  listenAddr: string
  listenPort: number
}

export interface PoolCredentials {
  username: string
  password: string
}

export type PoolRuntimeState = "pending" | "active" | "stopped" | "error" | "stopping"
export type PoolRuntimeAction = "apply" | "rollback" | "stop"

export interface PoolRuntimeStatus {
  poolId: string
  status: PoolRuntimeState
  desiredAction: PoolRuntimeAction | ""
  configVersionId?: string
  version: number
  checksum?: string
  runtimeId?: string
  lastError?: string
  lastHealthAt?: string
  updatedAt?: string
}

export interface PoolRuntimeEvent {
  id: string
  poolId: string
  poolName: string
  engine: string
  action: PoolRuntimeAction
  status: PoolRuntimeState
  configVersionId: string
  version: number
  runtimeId: string
  message: string
  occurredAt: string
}

export interface PoolUsageUser {
  username: string
  uploadBytes: number
  downloadBytes: number
  totalBytes: number
  connections: number
}

export interface PoolUsage {
  poolId: string
  date: string
  dailyQuotaBytes: number
  rateLimitBps: number
  uploadBytes: number
  downloadBytes: number
  totalBytes: number
  connections: number
  activeConnections: number
  remainingBytes: number | null
  exhausted: boolean
  users: PoolUsageUser[]
}

export interface PoolConnectionLog {
  connectionId: string
  username: string
  startedAt?: string
  lastSeenAt: string
  endedAt?: string
  uploadBytes: number
  downloadBytes: number
  totalBytes: number
  active: boolean
}

export function listPools(): Promise<{ pools: Pool[] }> {
  return request("/api/v1/pools")
}

export function createPool(input: CreatePoolInput): Promise<Pool> {
  return request("/api/v1/pools", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export function updatePool(id: string, input: UpdatePoolInput): Promise<Pool> {
  return request(`/api/v1/pools/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(input),
  })
}

export function deletePool(id: string): Promise<{ ok: boolean }> {
  return request(`/api/v1/pools/${encodeURIComponent(id)}`, { method: "DELETE" })
}

export function updatePoolLimits(
  id: string,
  input: { dailyQuotaBytes: number; rateLimitBps: number },
): Promise<Pool> {
  return request(`/api/v1/pools/${encodeURIComponent(id)}/limits`, {
    method: "PATCH",
    body: JSON.stringify(input),
  })
}

export function previewPool(id: string): Promise<PoolPreview> {
  return request(`/api/v1/pools/${encodeURIComponent(id)}/preview`)
}

export function getPoolCredentials(id: string): Promise<PoolCredentials> {
  return request(`/api/v1/pools/${encodeURIComponent(id)}/credentials`, { cache: "no-store" })
}

export function getPoolRuntime(id: string): Promise<PoolRuntimeStatus> {
  return request(`/api/v1/pools/${encodeURIComponent(id)}/runtime`, { cache: "no-store" })
}

export interface PoolOverviewEntry {
  pool: Pool | null
  runtime: PoolRuntimeStatus | null
  usage: PoolUsage | null
}

/** Runtime and today's usage for every pool in one round trip. */
export function listPoolOverview(): Promise<{ pools: Record<string, PoolOverviewEntry> }> {
  return request(`/api/v1/pools/overview`, { cache: "no-store" })
}

export function listPoolRuntimeEvents(params?: {
  poolId?: string
  limit?: number
}): Promise<{ events: PoolRuntimeEvent[] }> {
  const search = new URLSearchParams()
  if (params?.poolId) search.set("poolId", params.poolId)
  if (params?.limit) search.set("limit", String(params.limit))
  const qs = search.toString()
  return request(`/api/v1/pools/runtime/events${qs ? `?${qs}` : ""}`, { cache: "no-store" })
}

export function getPoolUsage(id: string): Promise<PoolUsage> {
  return request(`/api/v1/pools/${encodeURIComponent(id)}/usage`, { cache: "no-store" })
}

export function listPoolConnections(
  id: string,
  limit = 50,
): Promise<{ connections: PoolConnectionLog[] }> {
  const search = new URLSearchParams({ limit: String(limit) })
  return request(
    `/api/v1/pools/${encodeURIComponent(id)}/connections?${search.toString()}`,
    { cache: "no-store" },
  )
}

export function applyPoolRuntime(id: string): Promise<PoolRuntimeStatus> {
  return request(`/api/v1/pools/${encodeURIComponent(id)}/runtime/apply`, {
    method: "POST",
  })
}

export function rollbackPoolRuntime(id: string): Promise<PoolRuntimeStatus> {
  return request(`/api/v1/pools/${encodeURIComponent(id)}/runtime/rollback`, {
    method: "POST",
  })
}

export function stopPoolRuntime(id: string): Promise<PoolRuntimeStatus> {
  return request(`/api/v1/pools/${encodeURIComponent(id)}/runtime/stop`, {
    method: "POST",
  })
}
