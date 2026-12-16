import { request } from "./client"
import type { AuthUser } from "./auth"

export interface SystemSettings {
  siteName: string
  siteIcon: string
  sessionTtlHours: number
  totpEnabled: boolean
  loginKeyEnabled: boolean
}

export interface UpdateSystemSettingsInput {
  siteName: string
  siteIcon: string
  sessionTtlHours: number
}

export interface UpdateAccountInput {
  currentPassword: string
  email: string
  displayName: string
  newPassword?: string
}

export interface UpdateAccountResult {
  user: AuthUser
  passwordChanged: boolean
}

export interface TOTPSetupResult {
  secret: string
  otpauthUrl: string
}

export interface SystemBackupPayload {
  version: number
  exportedAt: string
  kind?: string
  settings?: {
    siteName: string
    siteIcon: string
    sessionTtlHours: number
  }
  sources?: unknown[]
  hosts?: unknown[]
  tagRules?: unknown[]
  detectionTargets?: unknown[]
  routeRuleSets?: unknown[]
  routeRules?: unknown[]
  templates?: unknown[]
}

export interface RestoreSystemBackupInput {
  backup: SystemBackupPayload
  includeBranding: boolean
  includeSources: boolean
  includeHosts: boolean
  includeTagRules: boolean
  includeDetectionTargets: boolean
  includeRouting: boolean
  includeTemplates: boolean
}

export interface RestoreSystemBackupResult {
  ok: boolean
  stats: {
    imported: number
    updated: number
    skipped: number
    failed?: number
    errors?: string[]
  }
}

export function getSystemSettings(): Promise<SystemSettings> {
  return request("/api/v1/system/settings")
}

export function updateSystemSettings(input: UpdateSystemSettingsInput): Promise<SystemSettings> {
  return request("/api/v1/system/settings", {
    method: "PUT",
    body: JSON.stringify(input),
  })
}

export function updateAccount(input: UpdateAccountInput): Promise<UpdateAccountResult> {
  return request("/api/v1/auth/account", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export function revokeOtherSessions(): Promise<{ ok: boolean }> {
  return request("/api/v1/auth/sessions/revoke-others", {
    method: "POST",
    body: JSON.stringify({}),
  })
}

export function setupTOTP(): Promise<TOTPSetupResult> {
  return request("/api/v1/auth/totp/setup", {
    method: "POST",
    body: JSON.stringify({}),
  })
}

export function enableTOTP(input: {
  currentPassword: string
  secret: string
  code: string
}): Promise<{ ok: boolean }> {
  return request("/api/v1/auth/totp/enable", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export function disableTOTP(input: {
  currentPassword: string
  code: string
}): Promise<{ ok: boolean }> {
  return request("/api/v1/auth/totp/disable", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export function rotateLoginKey(currentPassword: string): Promise<{
  key: string
  loginKeyEnabled: boolean
}> {
  return request("/api/v1/auth/login-key/rotate", {
    method: "POST",
    body: JSON.stringify({ currentPassword }),
  })
}

export function disableLoginKey(currentPassword: string): Promise<{
  loginKeyEnabled: boolean
}> {
  return request("/api/v1/auth/login-key", {
    method: "DELETE",
    body: JSON.stringify({ currentPassword }),
  })
}

export function fetchSystemBackup(): Promise<SystemBackupPayload> {
  return request("/api/v1/system/backup")
}

export function restoreSystemBackup(
  input: RestoreSystemBackupInput,
): Promise<RestoreSystemBackupResult> {
  return request("/api/v1/system/restore", {
    method: "POST",
    body: JSON.stringify(input),
  })
}
