import { useCallback, useEffect, useState, type FormEvent } from "react"
import {
  Check,
  ChevronDown,
  ChevronUp,
  Loader2,
  Shield,
  SlidersHorizontal,
  Zap,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Field } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  getInspectionPolicy,
  updateInspectionPolicy,
  type InspectionPolicy,
  type InspectionPolicyPreset,
} from "@/lib/api"
import { useI18n } from "@/lib/i18n"
import { cn } from "@/lib/utils"

/**
 * Flat 1px-hairline bar showing and configuring HaoMesh's anti-risk-control
 * tiered concurrency (paid subscriptions serialized vs free/wild parallel) and
 * strict real-connectivity verification (Google 204 + Cloudflare payload).
 */
export function InspectionPolicyBar() {
  const { t } = useI18n()
  const [policy, setPolicy] = useState<InspectionPolicy | null>(null)
  const [presets, setPresets] = useState<InspectionPolicyPreset[]>([])
  const [expanded, setExpanded] = useState(false)
  const [saving, setSaving] = useState(false)
  const [applyingPresetId, setApplyingPresetId] = useState<string | null>(null)
  const [notice, setNotice] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  // Editable draft values when expanded
  const [concurrency, setConcurrency] = useState("2")
  const [nodeIntervalMs, setNodeIntervalMs] = useState("0")
  const [strictConnectivity, setStrictConnectivity] = useState(true)
  const [googleVerifyUrl, setGoogleVerifyUrl] = useState(
    "https://www.google.com/generate_204",
  )
  const [payloadVerifyUrl, setPayloadVerifyUrl] = useState(
    "https://www.cloudflare.com/cdn-cgi/trace",
  )

  const syncDraft = useCallback((p: InspectionPolicy) => {
    setConcurrency(String(p.concurrency ?? 2))
    setNodeIntervalMs(String(p.nodeIntervalMs ?? 0))
    setStrictConnectivity(p.strictConnectivity)
    setGoogleVerifyUrl(p.googleVerifyUrl || "")
    setPayloadVerifyUrl(p.payloadVerifyUrl || "")
  }, [])

  const load = useCallback(async () => {
    try {
      const data = await getInspectionPolicy()
      setPolicy(data.policy)
      setPresets(data.presets ?? [])
      syncDraft(data.policy)
    } catch {
      // Non-fatal: keep inspection center usable even if settings load fails.
    }
  }, [syncDraft])

  useEffect(() => {
    queueMicrotask(() => void load())
  }, [load])

  const handleApplyPreset = async (preset: InspectionPolicyPreset) => {
    setApplyingPresetId(preset.id)
    setError(null)
    setNotice(null)
    try {
      const res = await updateInspectionPolicy({ presetId: preset.id })
      setPolicy(res.policy)
      setPresets(res.presets ?? presets)
      syncDraft(res.policy)
      setNotice(
        t('Applied "{name}" ({source}).', {
          name: preset.name,
          source: preset.sourceLabel,
        }),
      )
    } catch (err) {
      setError(
        err instanceof Error ? err.message : t("Failed to save detection policy"),
      )
    } finally {
      setApplyingPresetId(null)
    }
  }

  const handleSaveCustom = async (event: FormEvent) => {
    event.preventDefault()
    setSaving(true)
    setError(null)
    setNotice(null)
    try {
      const res = await updateInspectionPolicy({
        presetId: "custom",
        concurrency: Math.min(32, Math.max(1, Number(concurrency) || 2)),
        nodeIntervalMs: Math.min(15000, Math.max(0, Number(nodeIntervalMs) || 0)),
        strictConnectivity,
        googleVerifyUrl: googleVerifyUrl.trim(),
        payloadVerifyUrl: payloadVerifyUrl.trim(),
      })
      setPolicy(res.policy)
      syncDraft(res.policy)
      setNotice(t("Detection concurrency and usability policy saved."))
    } catch (err) {
      setError(
        err instanceof Error ? err.message : t("Failed to save detection policy"),
      )
    } finally {
      setSaving(false)
    }
  }

  if (!policy) return null

  return (
    <section className="space-y-3 border-b border-border/70 pb-5">
      {/* Compact clickable summary row */}
      <div
        role="button"
        tabIndex={0}
        aria-expanded={expanded}
        aria-controls={expanded ? "inspection-policy-tuning" : undefined}
        onClick={() => setExpanded((v) => !v)}
        onKeyDown={(e) => {
          if (e.target !== e.currentTarget) return
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault()
            setExpanded((v) => !v)
          }
        }}
        className="flex cursor-pointer flex-wrap items-center justify-between gap-3 rounded-md px-1 py-1.5 transition-colors hover:bg-muted/40 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/50"
      >
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-xs">
          <span className="inline-flex items-center gap-1.5 font-semibold text-foreground">
            <Shield className="size-3.5 text-primary" aria-hidden="true" />
            {t("Concurrency & real-usability policy")}
          </span>
          <span className="inline-flex items-center gap-1 text-muted-foreground">
            <Zap className="size-3.5 text-status-info" aria-hidden="true" />
            {t("Concurrency")}:
            <strong className="font-mono text-foreground">
              {t("{count} concurrent", { count: policy.concurrency ?? 2 })}
            </strong>
            {(policy.nodeIntervalMs ?? 0) > 0 ? (
              <span className="font-mono text-[11px] opacity-80">
                · {policy.nodeIntervalMs}ms
              </span>
            ) : null}
          </span>
          <span className="inline-flex items-center gap-1 text-muted-foreground">
            {t("Real Google check")}:
            <strong
              className={cn(
                "font-medium",
                policy.strictConnectivity
                  ? "text-status-success"
                  : "text-status-warning",
              )}
            >
              {policy.strictConnectivity
                ? t("Strict 204 + Google HTTPS (anti-false-positive)")
                : t("Basic HTTP")}
            </strong>
          </span>
        </div>

        <Button
          type="button"
          variant="ghost"
          size="xs"
          onClick={(e) => {
            e.stopPropagation()
            setExpanded((v) => !v)
          }}
          aria-expanded={expanded}
          aria-controls={expanded ? "inspection-policy-tuning" : undefined}
          className="shrink-0"
        >
          <SlidersHorizontal className="size-3.5" aria-hidden="true" />
          {expanded ? t("Collapse tuning") : t("Tune policy")}
          {expanded ? (
            <ChevronUp className="size-3" aria-hidden="true" />
          ) : (
            <ChevronDown className="size-3" aria-hidden="true" />
          )}
        </Button>
      </div>

      {notice ? (
        <p role="status" className="flex items-center gap-1.5 text-xs text-status-success">
          <Check className="size-3.5 shrink-0" aria-hidden="true" />
          <span>{notice}</span>
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="text-xs text-destructive">
          {error}
        </p>
      ) : null}

      {/* Expandable preset picker + custom tuning form */}
      {expanded ? (
        <form
          id="inspection-policy-tuning"
          onSubmit={(e) => void handleSaveCustom(e)}
          className="space-y-3 border-t border-border/60 pt-3"
        >
          <div className="flex flex-wrap items-center gap-1.5 text-xs">
            <span className="text-[11px] text-muted-foreground">
              {t("Recommended profiles")}:
            </span>
            {presets.map((preset) => {
              const active = policy.presetId === preset.id
              const busy = applyingPresetId === preset.id
              return (
                <button
                  key={preset.id}
                  type="button"
                  title={preset.description}
                  disabled={applyingPresetId !== null || saving}
                  onClick={() => void handleApplyPreset(preset)}
                  className={cn(
                    "inline-flex items-center gap-1 rounded-md border px-2 py-1 text-[11px] font-medium transition-colors",
                    active
                      ? "border-primary bg-primary/10 text-primary"
                      : "border-border/80 bg-muted/20 text-foreground hover:bg-muted/50",
                  )}
                >
                  {busy ? (
                    <Loader2 className="size-3 animate-spin" aria-hidden="true" />
                  ) : active ? (
                    <Check className="size-3" aria-hidden="true" />
                  ) : null}
                  <span>{preset.name}</span>
                </button>
              )
            })}
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <Field
              label={t("Nodes checked at once")}
              htmlFor="policy-concurrency"
              hint={t("Applies to every node alike. 2 is a safe default.")}
            >
              <Input
                id="policy-concurrency"
                type="number"
                min={1}
                max={32}
                value={concurrency}
                onChange={(e) => setConcurrency(e.target.value)}
              />
            </Field>
            <Field
              label={t("Pause between nodes (ms)")}
              htmlFor="policy-node-interval"
              hint={t("Extra cooldown after each node finishes. 0 disables it.")}
            >
              <Input
                id="policy-node-interval"
                type="number"
                min={0}
                max={15000}
                step={100}
                value={nodeIntervalMs}
                onChange={(e) => setNodeIntervalMs(e.target.value)}
              />
            </Field>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <Field
              label={t("Google real-connectivity URL")}
              htmlFor="policy-google-url"
              hint={t("Strictly requires HTTP 204 with empty body and blocks /sorry redirects.")}
            >
              <Input
                id="policy-google-url"
                type="url"
                value={googleVerifyUrl}
                onChange={(e) => setGoogleVerifyUrl(e.target.value)}
                className="font-mono text-xs"
              />
            </Field>
            <Field
              label={t("HTTPS payload verification URL")}
              htmlFor="policy-payload-url"
              hint={t("Verifies real TLS payload delivery (e.g. Cloudflare trace with ip=).")}
            >
              <Input
                id="policy-payload-url"
                type="url"
                value={payloadVerifyUrl}
                onChange={(e) => setPayloadVerifyUrl(e.target.value)}
                className="font-mono text-xs"
              />
            </Field>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-3">
            <label className="flex cursor-pointer items-center gap-2 text-xs font-medium text-foreground">
              <Checkbox
                checked={strictConnectivity}
                onCheckedChange={(v) => setStrictConnectivity(v === true)}
              />
              <span>
                {t(
                  "Enable strict anti-false-positive check (reject 302 redirects, hijacked 200 pages, and gstatic-only exits)",
                )}
              </span>
            </label>
            <Button type="submit" size="xs" disabled={saving}>
              {saving ? (
                <Loader2 className="size-3.5 animate-spin" aria-hidden="true" />
              ) : (
                <Check className="size-3.5" aria-hidden="true" />
              )}
              {t("Save policy")}
            </Button>
          </div>
        </form>
      ) : null}
    </section>
  )
}
