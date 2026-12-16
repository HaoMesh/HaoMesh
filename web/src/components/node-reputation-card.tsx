import { useMemo, useState } from "react"
import { Check, Copy, Eye, EyeOff, Loader2, Radar } from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import type { Inspection, ProxyNode } from "@/lib/api"
import { copyToClipboard } from "@/lib/clipboard"
import { useI18n } from "@/lib/i18n"
import { cn } from "@/lib/utils"

function maskHost(host: string): string {
  const trimmed = host.trim()
  if (!trimmed) return "—"
  const ipv4Parts = trimmed.split(".")
  if (ipv4Parts.length === 4 && ipv4Parts.every((p) => /^\d{1,3}$/.test(p))) {
    return `${ipv4Parts[0]}.***.***.${ipv4Parts[3]}`
  }
  if (trimmed.length <= 6) return `${trimmed.slice(0, 2)}***`
  return `${trimmed.slice(0, 3)}***${trimmed.slice(-4)}`
}

function asRecord(value: unknown): Record<string, unknown> | null {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null
}

function extractNumber(rec: Record<string, unknown> | null, keys: string[]): number | null {
  if (!rec) return null
  for (const key of keys) {
    const val = rec[key]
    if (typeof val === "number" && Number.isFinite(val)) return val
    if (typeof val === "string" && val.trim() !== "") {
      const parsed = Number(val)
      if (Number.isFinite(parsed)) return parsed
    }
  }
  return null
}

function extractIpType(
  inspection: Inspection | null,
): "residential" | "datacenter" | "unknown" {
  const ip = asRecord(inspection?.results?.ip_properties?.data)
  const risk = asRecord(inspection?.results?.ip_risk?.data)
  const legacyIp = asRecord(inspection?.results?.ip_info?.data)
  for (const rec of [ip, risk, legacyIp]) {
    if (!rec) continue
    if (rec.isResidential === true || rec.is_residential === true) return "residential"
    if (rec.isResidential === false || rec.is_residential === false) return "datacenter"
    const raw = String(rec.type ?? rec.ipType ?? rec.ip_type ?? "").toLowerCase()
    if (raw.includes("res") || raw.includes("isp") || raw.includes("home")) {
      return "residential"
    }
    if (raw.includes("data") || raw.includes("host") || raw.includes("dc") || raw.includes("cloud")) {
      return "datacenter"
    }
  }
  return "unknown"
}

function extractUnlockRatio(inspection: Inspection | null): {
  unlocked: number
  total: number
} | null {
  const ai = asRecord(inspection?.results?.ai_unlock?.data)
  if (!ai) return null
  const granted = extractNumber(ai, ["granted", "unlocked", "okCount"])
  const total = extractNumber(ai, ["total", "count"])
  if (granted !== null && total !== null && total > 0) {
    return { unlocked: granted, total }
  }
  const services = asRecord(ai.services) ?? ai
  let unlocked = 0
  let counted = 0
  for (const [k, v] of Object.entries(services)) {
    if (k === "checkedAt" || k === "summary" || k === "reachable" || k === "total" || k === "granted") continue
    if (typeof v === "boolean") {
      counted += 1
      if (v) unlocked += 1
    } else if (typeof v === "string") {
      counted += 1
      const low = v.toLowerCase()
      if (low === "ok" || low === "granted" || low === "unlocked" || low === "yes") {
        unlocked += 1
      }
    } else {
      const sub = asRecord(v)
      if (sub && ("ok" in sub || "status" in sub || "unlocked" in sub)) {
        counted += 1
        const st = String(sub.status ?? "").toLowerCase()
        if (
          sub.ok === true ||
          sub.unlocked === true ||
          st === "ok" ||
          st === "granted" ||
          st === "unlocked"
        ) {
          unlocked += 1
        }
      }
    }
  }
  return counted > 0 ? { unlocked, total: counted } : null
}

function extractInspectionLatency(inspection: Inspection | null): number | null {
  return extractNumber(asRecord(inspection?.results?.connectivity?.data), [
    "avgLatencyMs",
    "latencyMs",
  ])
}

function reputationMeta(score: number) {
  if (score >= 75) {
    return { label: "Trusted", badgeClass: "badge-success", textClass: "text-status-success" }
  }
  if (score >= 50) {
    return { label: "Fair", badgeClass: "badge-good", textClass: "text-primary" }
  }
  if (score >= 25) {
    return { label: "Caution", badgeClass: "badge-warning", textClass: "text-status-warning" }
  }
  return { label: "High risk", badgeClass: "badge-danger", textClass: "text-status-danger" }
}

export function NodeReputationCard({
  node,
  inspection,
  running,
  onRunInspection,
  onOpenUnlocks,
}: {
  node: ProxyNode
  inspection: Inspection | null
  running: boolean
  onRunInspection: () => void
  onOpenUnlocks: () => void
}) {
  const { t } = useI18n()
  const [revealAddr, setRevealAddr] = useState(false)
  const [copiedAddr, setCopiedAddr] = useState(false)

  const fraudScore = useMemo(() => {
    const risk = asRecord(inspection?.results?.ip_risk?.data)
    const ip = asRecord(inspection?.results?.ip_info?.data)
    const val =
      extractNumber(risk, ["fraudScore", "fraud_score", "riskScore", "risk_score"]) ??
      extractNumber(ip, ["fraudScore", "fraud_score"])
    return val !== null ? Math.round(Math.min(100, Math.max(0, val))) : null
  }, [inspection])

  const reputationScore = useMemo(() => {
    if (fraudScore !== null) return Math.max(0, Math.min(100, 100 - fraudScore))
    return Math.round(Math.max(0, Math.min(100, node.score)))
  }, [fraudScore, node.score])

  const meta = reputationMeta(reputationScore)
  const ipType = useMemo(() => extractIpType(inspection), [inspection])
  const unlockRatio = useMemo(() => extractUnlockRatio(inspection), [inspection])
  const inspectionLatency = useMemo(() => extractInspectionLatency(inspection), [inspection])
  const displayLatency = node.latencyMs ?? inspectionLatency

  const aiBlockedProviders = useMemo(() => {
    const ai = asRecord(inspection?.results?.ai_unlock?.data)
    const per = asRecord(ai?.perProvider)
    if (!per) return [] as Array<{ name: string; reason: string }>
    const out: Array<{ name: string; reason: string }> = []
    for (const [name, rawEntry] of Object.entries(per)) {
      const entry = asRecord(rawEntry)
      if (!entry) continue
      if (String(entry.status ?? "").toLowerCase() === "blocked") {
        out.push({
          name,
          reason: String(entry.riskReason ?? entry.evidence ?? "Blocked"),
        })
      }
    }
    return out
  }, [inspection])

  const hasRiskBlockedTag = useMemo(
    () => (node.tags ?? []).some((k) => k.toLowerCase() === "flag:risk_blocked"),
    [node.tags],
  )

  const fullAddress = `${node.server}:${node.port}`
  const displayAddress = revealAddr ? fullAddress : `${maskHost(node.server)}:${node.port}`

  const handleCopyAddress = async () => {
    try {
      await copyToClipboard(fullAddress)
      setCopiedAddr(true)
      window.setTimeout(() => setCopiedAddr(false), 1800)
    } catch {
      // Clipboard may be restricted in non-HTTPS contexts.
    }
  }

  const ringRadius = 15
  const ringCircumference = 2 * Math.PI * ringRadius
  const ringPct = unlockRatio ? unlockRatio.unlocked / unlockRatio.total : 0
  const ringDashOffset = ringCircumference * (1 - ringPct)

  return (
    <section className="space-y-3 rounded-lg border border-hairline bg-surface p-3.5 shadow-none">
      {/* Reputation & score header */}
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <p className="text-xs font-medium text-muted-foreground">
            {fraudScore !== null ? t("Address reputation") : t("Node quality score")}
          </p>
          <div className="mt-1 flex items-center gap-2">
            <span
              className={cn(
                "size-2 rounded-full",
                node.lastProbeOk === true
                  ? "bg-status-success"
                  : node.lastProbeOk === false
                    ? "bg-status-danger"
                    : "bg-muted-foreground/50",
              )}
              aria-hidden="true"
            />
            <span
              className={cn(
                "text-xs font-medium",
                node.lastProbeOk === true
                  ? "text-status-success"
                  : node.lastProbeOk === false
                    ? "text-status-danger"
                    : "text-muted-foreground",
              )}
            >
              {node.lastProbeOk === true
                ? t("Healthy")
                : node.lastProbeOk === false
                  ? t("Unreachable")
                  : t("Not probed")}
            </span>
            {displayLatency != null && displayLatency > 0 ? (
              <span className="font-mono text-xs tabular-nums text-foreground">
                · {Math.round(displayLatency)} ms
              </span>
            ) : null}
          </div>
        </div>

        <div className="flex items-center gap-2">
          <div className="text-right">
            <div className="flex items-baseline justify-end gap-1.5">
              <span className="font-mono text-2xl font-bold leading-none tabular-nums text-foreground">
                {reputationScore}
              </span>
              <Badge variant="outline" className={cn("text-[10px]", meta.badgeClass)}>
                {t(meta.label)}
              </Badge>
            </div>
          </div>
        </div>
      </div>

      {/* 0-100 color spectrum bar */}
      <div className="space-y-1">
        <div className="relative h-2 w-full rounded-full bg-muted">
          <div className="flex size-full overflow-hidden rounded-full">
            <div className="flex-1 bg-status-danger/80" />
            <div className="flex-1 bg-status-warning/80" />
            <div className="flex-1 bg-status-success/80" />
          </div>
          <span
            className="absolute top-1/2 h-3.5 w-1 -translate-x-1/2 -translate-y-1/2 rounded-full bg-foreground ring-2 ring-card"
            style={{ left: `${Math.max(2, Math.min(98, reputationScore))}%` }}
            aria-hidden="true"
          />
        </div>
        <div className="flex items-center justify-between text-[10px] text-muted-foreground tabular-nums">
          <span>{t("0 High risk")}</span>
          <span>25</span>
          <span>50</span>
          <span>75</span>
          <span>{t("100 Trusted")}</span>
        </div>
      </div>

      {/* Health Drill warning if latency is healthy yet AI/unlock returned risk block */}
      {aiBlockedProviders.length > 0 || hasRiskBlockedTag ? (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs">
          <div className="min-w-0 flex-1 space-y-0.5">
            <p className="font-medium text-destructive">
              {t("Health drill: risk-blocked quarantine active")}
            </p>
            <p className="text-[11px] text-muted-foreground">
              {aiBlockedProviders.length > 0
                ? aiBlockedProviders.map((p) => `${p.name} (${p.reason})`).join(" · ")
                : t("Capability tags for failed providers were automatically stripped.")}
            </p>
          </div>
          <Button
            type="button"
            variant="outline"
            size="xs"
            onClick={onOpenUnlocks}
          >
            {t("Inspect unlocks")}
          </Button>
        </div>
      ) : null}

      {/* Quick risk + unlock summary row */}
      <div className="grid grid-cols-3 gap-2">
        <div className="rounded-lg border border-border/70 bg-muted/20 px-2.5 py-2">
          <p className="text-[10px] text-muted-foreground">{t("IP type")}</p>
          <p className="mt-1">
            <Badge
              variant="outline"
              className={cn(
                "text-[10px]",
                ipType === "residential"
                  ? "badge-success"
                  : ipType === "datacenter"
                    ? "border-border text-foreground"
                    : "border-border text-muted-foreground",
              )}
            >
              {ipType === "residential"
                ? t("Residential IP")
                : ipType === "datacenter"
                  ? t("Datacenter IP")
                  : t("Not checked")}
            </Badge>
          </p>
        </div>

        <div className="rounded-lg border border-border/70 bg-muted/20 px-2.5 py-2">
          <p className="text-[10px] text-muted-foreground">{t("Fraud score")}</p>
          <p className="mt-1 font-mono text-xs font-semibold tabular-nums text-foreground">
            {fraudScore !== null ? (
              <span
                className={
                  fraudScore >= 60
                    ? "text-status-danger"
                    : fraudScore >= 30
                      ? "text-status-warning"
                      : "text-status-success"
                }
              >
                {fraudScore} / 100
              </span>
            ) : (
              <span className="font-sans font-normal text-muted-foreground">
                {t("Not checked")}
              </span>
            )}
          </p>
        </div>

        <button
          type="button"
          onClick={onOpenUnlocks}
          className="flex items-center gap-2 rounded-lg border border-border/70 bg-muted/20 px-2.5 py-1.5 text-left transition-colors hover:border-primary/40 hover:bg-muted/40"
        >
          <svg
            width="36"
            height="36"
            viewBox="0 0 36 36"
            className="shrink-0 -rotate-90"
            aria-hidden="true"
          >
            <circle
              cx="18"
              cy="18"
              r={ringRadius}
              fill="none"
              stroke="currentColor"
              strokeWidth="3.5"
              className="text-muted"
            />
            {unlockRatio ? (
              <circle
                cx="18"
                cy="18"
                r={ringRadius}
                fill="none"
                stroke="currentColor"
                strokeWidth="3.5"
                strokeDasharray={ringCircumference}
                strokeDashoffset={ringDashOffset}
                strokeLinecap="round"
                className={
                  ringPct >= 0.7
                    ? "text-status-success"
                    : ringPct >= 0.4
                      ? "text-status-warning"
                      : "text-status-danger"
                }
              />
            ) : null}
          </svg>
          <div className="min-w-0">
            <p className="text-[10px] text-muted-foreground">{t("Unlocks")}</p>
            <p className="font-mono text-xs font-semibold tabular-nums text-foreground">
              {unlockRatio ? `${unlockRatio.unlocked}/${unlockRatio.total}` : "—"}
            </p>
          </div>
        </button>
      </div>

      {/* Masked connection address + run full check */}
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border/70 bg-muted/20 px-2.5 py-2">
        <div className="min-w-0 flex-1">
          <p className="text-[10px] text-muted-foreground">{t("Connection address")}</p>
          <p className="truncate font-mono text-xs font-medium text-foreground" title={revealAddr ? fullAddress : undefined}>
            {displayAddress}
          </p>
        </div>
        <div className="flex shrink-0 items-center gap-1">
          <Button
            type="button"
            variant="ghost"
            size="xs"
            onClick={() => setRevealAddr((cur) => !cur)}
          >
            {revealAddr ? (
              <EyeOff className="size-3.5" aria-hidden="true" />
            ) : (
              <Eye className="size-3.5" aria-hidden="true" />
            )}
            {revealAddr ? t("Hide") : t("Show")}
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="xs"
            onClick={() => void handleCopyAddress()}
          >
            {copiedAddr ? (
              <Check className="size-3.5 text-status-success" aria-hidden="true" />
            ) : (
              <Copy className="size-3.5" aria-hidden="true" />
            )}
            {copiedAddr ? t("Copied") : t("Copy")}
          </Button>
          <Button
            type="button"
            variant="outline"
            size="xs"
            onClick={onRunInspection}
            disabled={running}
            aria-busy={running}
          >
            {running ? (
              <Loader2 className="size-3.5 animate-spin" aria-hidden="true" />
            ) : (
              <Radar className="size-3.5" aria-hidden="true" />
            )}
            {t("Run check")}
          </Button>
        </div>
      </div>
    </section>
  )
}
