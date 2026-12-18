import { request, requestText } from "./client.ts"

export interface AuthUser {
  id: string
  email: string
  displayName: string
  lastLoginAt?: string
}

export interface AuthTenant {
  id: string
  name: string
  slug: string
}

export interface AuthStatus {
  needsSetup: boolean
  authenticated: boolean
  user?: AuthUser
  tenant?: AuthTenant
  role?: string
  siteName?: string
  siteIcon?: string
  totpEnabled?: boolean
  loginKeyEnabled?: boolean
}

export function getAuthStatus(): Promise<AuthStatus> {
  return request("/api/v1/auth/status")
}

export function setupAdmin(input: {
  email: string
  password: string
  displayName?: string
}): Promise<AuthStatus> {
  return request("/api/v1/auth/setup", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export interface CaptchaChallenge {
  captchaId: string
  image: string
}

export function getAuthCaptcha(): Promise<CaptchaChallenge> {
  // Captcha challenges are single-use and consumed on the first verify. Serving
  // one from the 30s read cache hands back a dead id, so every retry fails and
  // the refresh button paints the same image. Always ask the server.
  return request("/api/v1/auth/captcha", { cache: "no-store" })
}

export function login(
  email: string,
  password: string,
  totpCode?: string,
  captchaId?: string,
  captchaCode?: string,
): Promise<AuthStatus> {
  const payload: Record<string, string> = { email, password }
  if (totpCode) payload.totpCode = totpCode
  if (captchaId) payload.captchaId = captchaId
  if (captchaCode) payload.captchaCode = captchaCode
  return request("/api/v1/auth/login", {
    method: "POST",
    body: JSON.stringify(payload),
  })
}

export function loginWithSecretKey(
  secretKey: string,
  totpCode?: string,
  captchaId?: string,
  captchaCode?: string,
): Promise<AuthStatus> {
  const payload: Record<string, string> = { secretKey }
  if (totpCode) payload.totpCode = totpCode
  if (captchaId) payload.captchaId = captchaId
  if (captchaCode) payload.captchaCode = captchaCode
  return request("/api/v1/auth/login-key", {
    method: "POST",
    body: JSON.stringify(payload),
  })
}

export async function logout(): Promise<void> {
  await requestText("/api/v1/auth/logout", { method: "POST" })
}
