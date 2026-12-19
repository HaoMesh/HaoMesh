import { request } from "./client"

export type APITokenScope =
  | "sources:read"
  | "sources:write"
  | "nodes:read"
  | "nodes:write"
  | "detection:read"
  | "detection:write"
  | "routing:read"
  | "routing:write"
  | "shares:read"
  | "shares:write"
  | "pools:read"
  | "pools:write"
  | "admin:all"

export interface APIToken {
  id: string
  name: string
  tokenPrefix: string
  scopes: APITokenScope[]
  expiresAt?: string
  lastUsedAt?: string
  createdAt: string
  revokedAt?: string
  recoverable?: boolean
}

export interface CreateAPITokenInput {
  name: string
  scopes: APITokenScope[]
  expiresInDays?: number
}

export function listApiTokens(): Promise<{ tokens: APIToken[]; availableScopes: string[] }> {
  return request("/api/v1/api-tokens")
}

export function createApiToken(
  input: CreateAPITokenInput,
): Promise<{ token: APIToken; plaintext: string }> {
  return request("/api/v1/api-tokens", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export function revokeApiToken(id: string): Promise<APIToken> {
  return request(`/api/v1/api-tokens/${encodeURIComponent(id)}/revoke`, {
    method: "POST",
  })
}

export function deleteApiToken(id: string): Promise<{ deleted: boolean }> {
  return request(`/api/v1/api-tokens/${encodeURIComponent(id)}`, {
    method: "DELETE",
  })
}

export interface UpdateAPITokenInput {
  name?: string
  scopes?: APITokenScope[]
  expiresAt?: string
  clearExpiresAt?: boolean
}

export function revealApiToken(id: string): Promise<{ plaintext: string }> {
  return request(`/api/v1/api-tokens/${encodeURIComponent(id)}/secret`)
}

export function updateApiToken(id: string, input: UpdateAPITokenInput): Promise<{ token: APIToken }> {
  return request(`/api/v1/api-tokens/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(input),
  })
}

export function rotateApiToken(id: string): Promise<{ token: APIToken; plaintext: string }> {
  return request(`/api/v1/api-tokens/${encodeURIComponent(id)}/rotate`, { method: "POST" })
}
