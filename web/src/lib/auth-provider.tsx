import { Fragment, useCallback, useEffect, useMemo, useState, type ReactNode } from "react"
import { Loader2 } from "lucide-react"

import { AuthScreen } from "@/components/auth-screen"
import {
  AUTH_REQUIRED_EVENT,
  getAuthStatus,
  logout as logoutRequest,
  type AuthStatus,
} from "@/lib/api"
import { t as translateNow, useI18n } from "@/lib/i18n"
import { AuthContext, type AuthContextValue } from "./auth-store"

/**
 * AuthProvider gates the console on the server-side session. It asks
 * /auth/status on boot; with no account it renders first-run setup, with no
 * session it renders sign-in, and only an authenticated response mounts the
 * app. A 401 from any request (expired or revoked session) re-runs the check.
 *
 * The session check runs exactly once per mount: async paths use the
 * module-level `translateNow` (stable identity) so the boot effect never
 * depends on the reactive `t` from `useI18n()` and language switches cannot
 * re-trigger `/auth/status`. Only the rendered JSX uses the reactive `t`.
 */
export function AuthProvider({ children }: { children: ReactNode }) {
  const { lang, t } = useI18n()
  const [status, setStatus] = useState<AuthStatus | null>(null)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(async () => {
    try {
      const next = await getAuthStatus()
      setStatus(next)
      setError(null)
    } catch (err) {
      setError(err instanceof Error ? err.message : translateNow("Could not reach the control plane"))
    }
  }, [])

  useEffect(() => {
    let cancelled = false
    void (async () => {
      try {
        const next = await getAuthStatus()
        if (cancelled) return
        setStatus(next)
        setError(null)
      } catch (err) {
        if (cancelled) return
        setError(
          err instanceof Error ? err.message : translateNow("Could not reach the control plane"),
        )
      }
    })()
    return () => {
      cancelled = true
    }
  }, [])

  useEffect(() => {
    const onAuthRequired = () => {
      setStatus((current) => (current ? { ...current, authenticated: false } : current))
    }
    window.addEventListener(AUTH_REQUIRED_EVENT, onAuthRequired)
    return () => window.removeEventListener(AUTH_REQUIRED_EVENT, onAuthRequired)
  }, [])

  const logout = useCallback(async () => {
    try {
      await logoutRequest()
    } finally {
      setStatus((current) => (current ? { ...current, authenticated: false } : current))
    }
  }, [])

  const siteIcon = status?.siteIcon ?? ""

  useEffect(() => {
    const trimmed = siteIcon.trim()
    let link = document.querySelector<HTMLLinkElement>("link[rel~='icon']")
    if (!trimmed) {
      if (link && link.dataset.haomeshCustom === "1") {
        link.remove()
      }
      return
    }
    if (!link) {
      link = document.createElement("link")
      link.rel = "icon"
      document.head.appendChild(link)
    }
    link.dataset.haomeshCustom = "1"
    if (
      trimmed.startsWith("data:image/") ||
      trimmed.startsWith("http://") ||
      trimmed.startsWith("https://")
    ) {
      link.href = trimmed
    } else {
      const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><text y="52" font-size="48">${trimmed.replace(/[<>&"]/g, "")}</text></svg>`
      link.href = `data:image/svg+xml,${encodeURIComponent(svg)}`
    }
  }, [siteIcon])

  const value = useMemo<AuthContextValue | null>(() => {
    if (!status?.authenticated || !status.user || !status.tenant) return null
    return {
      user: status.user,
      tenant: status.tenant,
      role: status.role ?? "member",
      siteName: status.siteName || "HaoMesh",
      siteIcon: status.siteIcon ?? "",
      totpEnabled: Boolean(status.totpEnabled),
      logout,
      refresh: load,
    }
  }, [status, logout, load])

  if (error && !status) {
    return (
      <div className="grid min-h-screen place-items-center bg-background px-6">
        <div className="max-w-md space-y-3 text-center">
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
          <button
            type="button"
            onClick={() => void load()}
            className="text-sm font-medium text-primary underline underline-offset-4"
          >
            {t("Retry")}
          </button>
        </div>
      </div>
    )
  }

  if (!status) {
    return (
      <div className="grid min-h-screen place-items-center bg-background" role="status" aria-live="polite">
        <Loader2 className="size-6 animate-spin text-muted-foreground" aria-hidden="true" />
        <span className="sr-only">{t("Loading")}</span>
      </div>
    )
  }

  if (!value) {
    return <AuthScreen status={status} onAuthenticated={load} />
  }

  return (
    <AuthContext.Provider value={value}>
      <Fragment key={lang}>{children}</Fragment>
    </AuthContext.Provider>
  )
}
