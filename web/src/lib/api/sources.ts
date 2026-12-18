import { request } from "./client"
import type { IngestResult, NameReplacement, Source, SourceCategory, SourceKind, TrustClass, Visibility } from "./nodes"

export interface CreateSourceInput {
  name: string
  namePrefix?: string
  kind: SourceKind
  url?: string
  visibility: Visibility
  trustClass: TrustClass
  category?: SourceCategory
  refreshIntervalSec?: number
  refreshCron?: string
  scheduleEnabled?: boolean
  userAgent?: string
  headers?: Record<string, string>
  note?: string
  nameFilter?: string
  nameExclude?: string
  protocolAllow?: string[]
  protocolDeny?: string[]
  logo?: string
  groupName?: string
  parseUsage?: boolean
  insecureTls?: boolean
  recheckAfterRefresh?: boolean
  autoCountry?: boolean
  nameReplacements?: NameReplacement[]
  uniqueNames?: boolean
  proxyNodeId?: string
  enabled?: boolean
  noSpeedtest?: boolean
  probeTrafficBudgetBytes?: number
}

export type UpdateSourceInput = Partial<CreateSourceInput>

export function listSources(): Promise<{ sources: Source[] }> {
  return request("/api/v1/sources")
}

export function createSource(input: CreateSourceInput): Promise<Source> {
  return request("/api/v1/sources", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export function updateSource(id: string, input: UpdateSourceInput): Promise<Source> {
  return request(`/api/v1/sources/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(input),
  })
}

export function deleteSource(id: string): Promise<{ deleted: boolean; orphanNodesRemoved: number }> {
  return request(`/api/v1/sources/${encodeURIComponent(id)}`, {
    method: "DELETE",
  })
}

export function importSource(id: string, content: string): Promise<IngestResult> {
  return request(`/api/v1/sources/${encodeURIComponent(id)}/import`, {
    method: "POST",
    body: JSON.stringify({ content }),
  })
}

export function refreshSource(id: string): Promise<IngestResult> {
  return request(`/api/v1/sources/${encodeURIComponent(id)}/refresh`, {
    method: "POST",
  })
}

export function backfillSourceCountry(id: string): Promise<{ updated: number }> {
  return request(`/api/v1/sources/${encodeURIComponent(id)}/backfill-country`, { method: "POST" })
}

export function fetchSourceFavicon(url: string): Promise<{ logo: string; sourceUrl: string }> {
  return request("/api/v1/sources/fetch-favicon", {
    method: "POST",
    body: JSON.stringify({ url }),
  })
}
