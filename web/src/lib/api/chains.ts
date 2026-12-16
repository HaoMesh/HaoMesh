import { request } from "./client"
import type { TrustClass } from "./nodes"

export type ChainRole = "entry" | "relay" | "exit"

export interface ChainHop {
  id: string
  position: number
  role: ChainRole
  expression: string
}

export interface Chain {
  id: string
  name: string
  enabled: boolean
  hops: ChainHop[]
  createdAt: string
  updatedAt: string
}

export interface CreateChainInput {
  name: string
  enabled?: boolean
  hops: Array<{ expression: string }>
}

export interface UpdateChainInput {
  name?: string
  enabled?: boolean
  hops?: Array<{ expression: string }>
}

export interface ChainPreviewHop {
  position: number
  role: ChainRole
  expression: string
  nodeId: string
  nodeName: string
  server: string
  port: number
  trustClass: TrustClass
  tier: string
}

export interface ChainPreview {
  content: string
  nodeCount: number
  trustClass: TrustClass
  hops: ChainPreviewHop[]
}

export type ChainHealthStatus = "healthy" | "degraded" | "unknown" | "unhealthy"

export interface ChainHealthHop {
  position: number
  role: ChainRole
  expression: string
  nodeId: string
  nodeName: string
  server: string
  port: number
  trustClass: TrustClass
  tier: string
  status: ChainHealthStatus
  probeOk?: boolean
  lastProbeAt?: string
  latencyMs?: number
  errorCode?: string
}

export interface ChainProbe {
  id: string
  status: "pending" | "running" | "success" | "failed"
  testUrl: string
  requestedAt: string
  startedAt?: string
  finishedAt?: string
  latencyMs?: number
  errorCode?: string
  errorMessage?: string
}

export interface ChainHealth {
  chainId: string
  name: string
  status: ChainHealthStatus
  trustClass: TrustClass
  hops: ChainHealthHop[]
  activeProbe?: ChainProbe
}

export function listChains(): Promise<{ chains: Chain[] }> {
  return request("/api/v1/chains")
}

export function createChain(input: CreateChainInput): Promise<Chain> {
  return request("/api/v1/chains", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export function updateChain(id: string, input: UpdateChainInput): Promise<Chain> {
  return request(`/api/v1/chains/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(input),
  })
}

export function deleteChain(id: string): Promise<{ ok: boolean }> {
  return request(`/api/v1/chains/${encodeURIComponent(id)}`, { method: "DELETE" })
}

export function previewChain(id: string): Promise<ChainPreview> {
  return request(`/api/v1/chains/${encodeURIComponent(id)}/preview`, { cache: "no-store" })
}

export function getChainHealth(id: string): Promise<ChainHealth> {
  return request(`/api/v1/chains/${encodeURIComponent(id)}/health`, { cache: "no-store" })
}

export function runChainProbe(id: string): Promise<ChainProbe> {
  return request(`/api/v1/chains/${encodeURIComponent(id)}/probe`, { method: "POST" })
}
