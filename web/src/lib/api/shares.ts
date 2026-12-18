import { request, requestText } from "./client"

export type ShareFormat = "auto" | "clash" | "singbox" | "surge" | "base64" | "links" | "v2ray" | "stash" | "surfboard" | "loon" | "quantumultx" | "egern"
export type ShareSelectionMode = "manual" | "dynamic" | "hybrid"

export interface Share {
  id: string
  name: string
  format: ShareFormat
  expression: string
  savedQueryId?: string
  templateId?: string
  formatTemplates?: Record<string, string>
  selectionMode?: ShareSelectionMode
  selectedNodeIds?: string[]
  excludeRegex?: string
  includeRegex?: string
  deduplicate?: boolean
  onlyHealthy?: boolean
  maxLatencyMs?: number
  nameTemplate?: string
  nodeScript?: string
  chainIds?: string[]
  tokenPrefix: string
  expiresAt?: string
  revokedAt?: string
  lastAccessedAt?: string
  accessCount: number
  maxNodes: number
  maxDevices: number
  allowPaid: boolean
  activeDevices24h: number
  createdAt: string
  updatedAt: string
}

export interface ShareAccessLog {
  id: number
  accessedAt: string
  remoteHash?: string
  status: number
  nodeCount: number
  bytes: number
  clientKind?: string
  docEtag?: string
  format?: string
  nodeNames?: string[]
}

export interface ShareSnapshotDiff {
  hasSnapshot: boolean
  upToDate: boolean
  currentEtag: string
  currentNodeCount: number
  snapshotId?: number
  snapshotEtag?: string
  snapshotNodeCount?: number
  snapshotClientKind?: string
  snapshotFormat?: string
  snapshotAt?: string
  addedNodes: string[]
  removedNodes: string[]
  unchangedCount: number
}

export interface CreateShareInput {
  name: string
  expression?: string
  savedQueryId?: string
  templateId?: string
  formatTemplates?: Record<string, string>
  selectionMode?: ShareSelectionMode
  selectedNodeIds?: string[]
  excludeRegex?: string
  includeRegex?: string
  deduplicate?: boolean
  onlyHealthy?: boolean
  maxLatencyMs?: number
  nameTemplate?: string
  nodeScript?: string
  chainIds?: string[]
  format: ShareFormat
  expiresInDays?: number
  maxNodes?: number
  maxDevices?: number
  allowPaid?: boolean
}

export interface UpdateShareInput {
  name?: string
  format?: ShareFormat
  expiresAt?: string | null
  savedQueryId?: string
  expression?: string
  templateId?: string
  formatTemplates?: Record<string, string>
  selectionMode?: ShareSelectionMode
  selectedNodeIds?: string[]
  excludeRegex?: string
  includeRegex?: string
  deduplicate?: boolean
  onlyHealthy?: boolean
  maxLatencyMs?: number
  nameTemplate?: string
  nodeScript?: string
  chainIds?: string[]
  maxNodes?: number
  maxDevices?: number
  allowPaid?: boolean
}

// The API flattens the updated share next to the one-time token; the token is
// never included in list/preview responses.
export interface ShareTokenResult extends Share {
  token: string
  path: string
}

export type CreateShareResult = ShareTokenResult
export type RotateShareTokenResult = ShareTokenResult

export function listShares(): Promise<{ shares: Share[] }> {
  return request("/api/v1/shares")
}

export function listShareAccessLogs(id: string, limit = 100): Promise<{ accesses: ShareAccessLog[] }> {
  return request(`/api/v1/shares/${encodeURIComponent(id)}/access-logs?limit=${limit}`)
}

export function getShareDiff(id: string, accessLogId?: number): Promise<ShareSnapshotDiff> {
  const qs = accessLogId ? `?accessLogId=${accessLogId}` : ""
  return request(`/api/v1/shares/${encodeURIComponent(id)}/diff${qs}`)
}

export function createShare(input: CreateShareInput): Promise<CreateShareResult> {
  return request("/api/v1/shares", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export function updateShare(id: string, input: UpdateShareInput): Promise<Share> {
  return request(`/api/v1/shares/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(input),
  })
}

export function deleteShare(id: string): Promise<{ ok: boolean }> {
  return request(`/api/v1/shares/${encodeURIComponent(id)}`, { method: "DELETE" })
}

export function revokeShare(id: string): Promise<{ ok: boolean }> {
  return request(`/api/v1/shares/${encodeURIComponent(id)}/revoke`, { method: "POST" })
}

export function rotateShareToken(id: string): Promise<RotateShareTokenResult> {
  return request(`/api/v1/shares/${encodeURIComponent(id)}/rotate-token`, {
    method: "POST",
  })
}

export function previewShare(id: string, format?: ShareFormat): Promise<string> {
  const query = format && format !== "auto" ? `?format=${encodeURIComponent(format)}` : ""
  return requestText(`/api/v1/shares/${encodeURIComponent(id)}/preview${query}`)
}

export interface ShareDevice {
  deviceHash: string
  label: string
  createdAt: string
}

export function listShareDevices(shareId: string): Promise<{ devices: ShareDevice[] }> {
  return request(`/api/v1/shares/${encodeURIComponent(shareId)}/devices`)
}

export function addShareDevice(shareId: string, deviceHash: string, label: string): Promise<{ ok: boolean }> {
  return request(`/api/v1/shares/${encodeURIComponent(shareId)}/devices`, {
    method: "POST",
    body: JSON.stringify({ deviceHash, label }),
  })
}

export function deleteShareDevice(shareId: string, deviceHash: string): Promise<void> {
  return request(`/api/v1/shares/${encodeURIComponent(shareId)}/devices/${encodeURIComponent(deviceHash)}`, {
    method: "DELETE",
  })
}
