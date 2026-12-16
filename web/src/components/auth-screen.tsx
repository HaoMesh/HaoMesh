import { useCallback, useEffect, useState, type FormEvent } from "react"
import { Loader2, RefreshCw, ShieldCheck } from "lucide-react"

import { SiteLogoMark } from "@/components/site-logo"
import { Button } from "@/components/ui/button"
import { Field } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  ApiError,
  getAuthCaptcha,
  login,
  loginWithSecretKey,
  setupAdmin,
  type AuthStatus,
  type CaptchaChallenge,
} from "@/lib/api"
import { useI18n } from "@/lib/i18n"
import { LanguageToggle } from "@/components/ui/language-toggle"
import { ThemeToggle } from "@/components/ui/theme-toggle"

interface AuthScreenProps {
  status: AuthStatus
  onAuthenticated: () => Promise<void> | void
}

/**
 * Full-screen first-run setup or sign-in. It is rendered by AuthProvider before
 * the console mounts, so no protected page ever renders without a session.
 */
export function AuthScreen({ status, onAuthenticated }: AuthScreenProps) {
  const { t } = useI18n()
  const setup = status.needsSetup
  const siteName = status.siteName || "HaoMesh"
  const [authMode, setAuthMode] = useState<"password" | "key">("password")
  const [email, setEmail] = useState("")
  const [password, setPassword] = useState("")
  const [secretKey, setSecretKey] = useState("")
  const [confirm, setConfirm] = useState("")
  const [displayName, setDisplayName] = useState("")
  const [totpCode, setTotpCode] = useState("")
  const [totpPrompt, setTotpPrompt] = useState(Boolean(status.totpEnabled))
  const [captcha, setCaptcha] = useState<CaptchaChallenge | null>(null)
  const [captchaCode, setCaptchaCode] = useState("")
  const [captchaLoading, setCaptchaLoading] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const loadCaptcha = useCallback(async () => {
    setCaptchaLoading(true)
    try {
      const challenge = await getAuthCaptcha()
      setCaptcha(challenge)
    } catch {
      setCaptcha(null)
    } finally {
      setCaptchaLoading(false)
    }
  }, [])

  useEffect(() => {
    if (setup) {
      return
    }
    queueMicrotask(() => {
      setCaptchaCode("")
      void loadCaptcha()
    })
  }, [setup, authMode, loadCaptcha])

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setError(null)
    const cleanCaptcha = captchaCode.trim()
    if (!setup) {
      if (!captcha?.captchaId || !cleanCaptcha) {
        setError(t("Verification code is required"))
        return
      }
    }
    if (!setup && authMode === "key") {
      const trimmedKey = secretKey.trim()
      if (!trimmedKey) {
        setError(t("Access key is required"))
        return
      }
      setSubmitting(true)
      try {
        await loginWithSecretKey(
          trimmedKey,
          totpCode.trim() || undefined,
          captcha?.captchaId,
          cleanCaptcha,
        )
        await onAuthenticated()
      } catch (err) {
        setCaptchaCode("")
        void loadCaptcha()
        if (err instanceof ApiError && err.code === "totp_required") {
          setTotpPrompt(true)
          setError(t("Please enter the 6-digit two-factor authentication code."))
        } else if (err instanceof ApiError && err.code === "invalid_captcha") {
          setError(t("Invalid or expired verification code."))
        } else if (err instanceof ApiError && err.status === 429) {
          setError(t("Too many attempts. Wait a few minutes before signing in again."))
        } else {
          setError(err instanceof Error ? err.message : t("Sign-in failed"))
        }
      } finally {
        setSubmitting(false)
      }
      return
    }
    const trimmedEmail = email.trim()
    if (!trimmedEmail || !password) {
      setError(t("Email and password are required"))
      return
    }
    if (setup) {
      if (password !== confirm) {
        setError(t("Passwords do not match"))
        return
      }
      if (password.length < 10) {
        setError(t("Password must be at least 10 characters"))
        return
      }
    }
    setSubmitting(true)
    try {
      if (setup) {
        await setupAdmin({ email: trimmedEmail, password, displayName: displayName.trim() })
      } else {
        await login(
          trimmedEmail,
          password,
          totpCode.trim() || undefined,
          captcha?.captchaId,
          cleanCaptcha,
        )
      }
      await onAuthenticated()
    } catch (err) {
      if (!setup) {
        setCaptchaCode("")
        void loadCaptcha()
      }
      if (err instanceof ApiError && err.code === "totp_required") {
        setTotpPrompt(true)
        setError(t("Please enter the 6-digit two-factor authentication code."))
      } else if (err instanceof ApiError && err.code === "invalid_captcha") {
        setError(t("Invalid or expired verification code."))
      } else if (err instanceof ApiError && err.status === 429) {
        setError(t("Too many attempts. Wait a few minutes before signing in again."))
      } else {
        setError(err instanceof Error ? err.message : t("Sign-in failed"))
      }
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="flex min-h-screen flex-col bg-app">
      <div className="flex items-center justify-between px-6 py-4">
        <div className="flex items-center gap-2">
          <SiteLogoMark siteIcon={status.siteIcon} className="size-7" />
          <span className="text-[13px] font-semibold tracking-[-0.011em] text-fg">{siteName}</span>
        </div>
        <div className="flex items-center gap-1">
          <LanguageToggle />
          <ThemeToggle />
        </div>
      </div>

      <div className="flex flex-1 items-center justify-center px-6 pb-16">
        <div className="w-full max-w-sm">
          <div className="mb-6 space-y-2">
            <span className="inline-flex size-10 items-center justify-center rounded-lg border border-hairline bg-sunken text-fg">
              <ShieldCheck className="size-5" aria-hidden="true" />
            </span>
            <h1 className="text-base font-semibold tracking-[-0.011em] text-fg">
              {setup
                ? t("Create the administrator account")
                : `${t("Sign in")} · ${siteName}`}
            </h1>
            <p className="text-[13px] text-fg-secondary">
              {setup
                ? t("This is the first run. Create the account that will manage this deployment.")
                : t("Use the administrator email and password for this deployment.")}
            </p>
          </div>

          {!setup && status.loginKeyEnabled ? (
            <div className="mb-4 grid grid-cols-2 gap-1 rounded-lg border border-hairline bg-sunken p-1 text-xs">
              <button
                type="button"
                onClick={() => {
                  setAuthMode("password")
                  setError(null)
                }}
                className={
                  authMode === "password"
                    ? "rounded-md bg-surface py-1.5 font-medium text-fg shadow-xs"
                    : "rounded-md py-1.5 text-fg-secondary hover:text-fg"
                }
              >
                {t("Password sign in")}
              </button>
              <button
                type="button"
                onClick={() => {
                  setAuthMode("key")
                  setError(null)
                }}
                className={
                  authMode === "key"
                    ? "rounded-md bg-surface py-1.5 font-medium text-fg shadow-xs"
                    : "rounded-md py-1.5 text-fg-secondary hover:text-fg"
                }
              >
                {t("Access key sign in")}
              </button>
            </div>
          ) : null}

          <form onSubmit={(event) => void submit(event)} className="space-y-4">
            {!setup && authMode === "key" ? (
              <Field label={t("Master access key")} htmlFor="auth-secret-key">
                <Input
                  id="auth-secret-key"
                  type="password"
                  placeholder="nh_login_..."
                  value={secretKey}
                  onChange={(event) => setSecretKey(event.target.value)}
                  className="font-mono text-xs"
                  autoFocus
                  required
                />
              </Field>
            ) : (
              <>
                <Field label={t("Email")} htmlFor="auth-email">
                  <Input
                    id="auth-email"
                    type="email"
                    value={email}
                    onChange={(event) => setEmail(event.target.value)}
                    autoComplete="username"
                    autoFocus
                    required
                  />
                </Field>
                {setup ? (
                  <Field label={t("Display name (optional)")} htmlFor="auth-name">
                    <Input
                      id="auth-name"
                      value={displayName}
                      onChange={(event) => setDisplayName(event.target.value)}
                      autoComplete="name"
                    />
                  </Field>
                ) : null}
                <Field label={t("Password")} htmlFor="auth-password">
                  <Input
                    id="auth-password"
                    type="password"
                    value={password}
                    onChange={(event) => setPassword(event.target.value)}
                    autoComplete={setup ? "new-password" : "current-password"}
                    required
                  />
                </Field>
              </>
            )}
            {setup ? (
              <Field label={t("Confirm password")} htmlFor="auth-confirm">
                <Input
                  id="auth-confirm"
                  type="password"
                  value={confirm}
                  onChange={(event) => setConfirm(event.target.value)}
                  autoComplete="new-password"
                  required
                />
              </Field>
            ) : (
              <>
                {totpPrompt ? (
                  <Field label={t("Two-factor code (TOTP)")} htmlFor="auth-totp">
                    <Input
                      id="auth-totp"
                      inputMode="numeric"
                      maxLength={6}
                      placeholder="000000"
                      value={totpCode}
                      onChange={(event) => setTotpCode(event.target.value.replace(/\D/g, "").slice(0, 6))}
                      autoComplete="one-time-code"
                      className="font-mono tracking-widest"
                      autoFocus
                    />
                  </Field>
                ) : null}
                <Field label={t("Verification code")} htmlFor="auth-captcha">
                  <div className="flex items-center gap-2">
                    <Input
                      id="auth-captcha"
                      maxLength={6}
                      placeholder={t("Enter verification code")}
                      value={captchaCode}
                      onChange={(event) =>
                        setCaptchaCode(event.target.value.replace(/[^a-zA-Z0-9]/g, "").toUpperCase().slice(0, 6))
                      }
                      autoComplete="off"
                      className="font-mono uppercase tracking-widest"
                      required
                    />
                    <button
                      type="button"
                      onClick={() => void loadCaptcha()}
                      disabled={captchaLoading}
                      title={t("Refresh verification code")}
                      aria-label={t("Refresh verification code")}
                      className="group relative flex h-8 w-[120px] shrink-0 items-center justify-center overflow-hidden rounded-md border border-hairline bg-surface transition-colors hover:border-ring focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring"
                    >
                      {captcha?.image ? (
                        <img
                          src={captcha.image}
                          alt={t("Verification code")}
                          className="h-full w-full object-cover"
                        />
                      ) : (
                        <span className="flex items-center gap-1 text-[11px] text-fg-muted">
                          <RefreshCw className={`size-3 ${captchaLoading ? "animate-spin" : ""}`} />
                          {t("Refresh")}
                        </span>
                      )}
                    </button>
                  </div>
                </Field>
              </>
            )}

            {error ? (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            ) : null}

            <Button type="submit" className="w-full" disabled={submitting} aria-busy={submitting}>
              {submitting ? <Loader2 className="size-4 animate-spin" /> : <ShieldCheck className="size-4" />}
              {submitting
                ? t("Please wait…")
                : setup
                  ? t("Create account")
                  : t("Sign in")}
            </Button>
          </form>

          {setup ? (
            <p className="mt-4 text-xs text-muted-foreground">
              {t("After this account exists, the public setup entry closes permanently.")}
            </p>
          ) : null}
        </div>
      </div>
    </div>
  )
}
