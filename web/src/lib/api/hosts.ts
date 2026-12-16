import { request } from "./client"

export type HostScope = "global" | "pool" | "share"

export interface Host {
  id: string
  hostname: string
  ip: string
  resolver?: string
  scope: HostScope
  scopeId?: string
  enabled: boolean
  note: string
  sourceLabel?: string
  sourceUrl?: string
  sourceSyncedAt?: string
  createdAt: string
  updatedAt: string
}

export interface CreateHostInput {
  hostname: string
  ip: string
  resolver?: string
  scope: HostScope
  scopeId?: string
  enabled?: boolean
  note?: string
  sourceLabel?: string
  sourceUrl?: string
}

export function listHosts(): Promise<{ hosts: Host[] }> {
  return request("/api/v1/hosts")
}

export function createHost(input: CreateHostInput): Promise<Host> {
  return request("/api/v1/hosts", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export interface UpdateHostInput {
  hostname?: string
  ip?: string
  resolver?: string
  scope?: HostScope
  scopeId?: string
  enabled?: boolean
  note?: string
  sourceLabel?: string
  sourceUrl?: string
}

export interface TestHostDoHResult {
  ok: boolean
  resolver: string
  domain: string
  latencyMs: number
  httpStatus: number
  rcode: number
  ips: string[]
  hasHttpsRecord: boolean
  hasEch: boolean
  error?: string
}

export function testHostDoH(input: {
  resolver: string
  domain?: string
}): Promise<TestHostDoHResult> {
  return request("/api/v1/hosts/test-doh", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export function updateHost(id: string, input: UpdateHostInput): Promise<Host> {
  return request(`/api/v1/hosts/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(input),
  })
}

export function deleteHost(id: string): Promise<{ ok: boolean }> {
  return request(`/api/v1/hosts/${encodeURIComponent(id)}`, { method: "DELETE" })
}
