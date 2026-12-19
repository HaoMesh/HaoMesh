import { useCallback, useEffect, useMemo, useState, type FormEvent } from "react"
import {
  AlertTriangle,
  Boxes,
  Clock3,
  Database,
  Eye,
  FileUp,
  KeyRound,
  Layers,
  Link2,
  Loader2,
  Lock,
  Pencil,
  Plus,
  Radar,
  RefreshCw,
  Search,
  ShieldAlert,
  Trash2,
  Upload,
} from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Card,
  CardContent,
} from "@/components/ui/card"
import { Checkbox } from "@/components/ui/checkbox"
import { Field } from "@/components/ui/field"
import { PageHeader } from "@/components/ui/page-header"
import { IconTooltip } from "@/components/ui/icon-tooltip"
import { Progress } from "@/components/ui/progress"
import { StatCard } from "@/components/ui/stat-card"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { Switch } from "@/components/ui/switch"
import { Textarea } from "@/components/ui/textarea"
import { SourceLogo } from "@/components/source-logo"
import { SourceOptionsFields } from "@/components/source-options-fields"
import {
  createSourceOptionsDraft,
  sourceHeadersObject,
  sourceNameReplacements,
  type SourceOptionsDraft,
} from "@/components/source-options-helpers"
import { TrustBadge } from "@/components/node-badges"
import { formatBytes } from "@/lib/format"
import { t } from "@/lib/i18n"
import { expiryDaysRemaining, expiryUrgency } from "@/lib/node-format"
import { buildHash, choiceParam, textParam, useUrlState } from "@/lib/use-url-state"
import { cn } from "@/lib/utils"
import {
  backfillSourceCountry,
  createSource,
  deleteSource,
  importSource,
  listIngestErrors,
  listSources,
  refreshSource,
  updateSource,
  type CreateSourceInput,
  type IngestError,
  type IngestResult,
  type Source,
  type SourceCategory,
  type SourceKind,
  type TrustClass,
  type Visibility,
} from "@/lib/api"
import { readCacheStale } from "@/lib/api/cache"
import { useProgressiveCount } from "@/lib/use-progressive-count"

const KIND_LABELS: Record<SourceKind, string> = {
  manual: "Manual",
  subscription_url: "Subscription",
  file: "File",
  api: "API",
}

const SOURCE_STATUS_FILTERS = [
  "all",
  "enabled",
  "disabled",
  "errors",
] as const
type SourceStatusFilter = (typeof SOURCE_STATUS_FILTERS)[number]

const SOURCE_KIND_FILTERS = [
  "all",
  "subscription_url",
  "file",
  "api",
  "manual",
] as const
type SourceKindFilter = (typeof SOURCE_KIND_FILTERS)[number]

const SOURCE_CATEGORY_FILTERS = [
  "all",
  "paid_subscription",
  "public_free",
  "wild",
  "transparent",
  "unclassified",
] as const
type SourceCategoryFilter = (typeof SOURCE_CATEGORY_FILTERS)[number]

const SOURCE_TABS = [
  "subscriptions",
  "selfhosted",
  "wild",
  "transparent",
  "all",
] as const
type SourceTab = (typeof SOURCE_TABS)[number]

// Free pools scraped from the open internet split into two categories:
// public_free / wild (the high-anonymity "wild-caught" batch) and transparent
// (proxies that add X-Forwarded-For / Via). They stay apart everywhere in the
// Sources workspace so transparent nodes never mix with the high-anonymity ones.
function isWildCategory(category: SourceCategory): boolean {
  return category === "public_free" || category === "wild"
}

function isTransparentCategory(category: SourceCategory): boolean {
  return category === "transparent"
}

/** Anything scraped from the open internet: wild/high-anonymity or transparent. */
function isFreePoolCategory(category: SourceCategory): boolean {
  return isWildCategory(category) || isTransparentCategory(category)
}

interface SourcePreset {
  id: "paid_sub" | "free_sub" | "free_import" | "manual_import" | "transparent_import"
  label: string
  description: string
  kind: SourceKind
  category: SourceCategory
  trustClass: TrustClass
}

const SOURCE_PRESETS: SourcePreset[] = [
  {
    id: "paid_sub",
    label: "Paid airport subscription",
    description: "Reliable paid subscription URL with scheduled sync.",
    kind: "subscription_url",
    category: "paid_subscription",
    trustClass: "T1",
  },
  {
    id: "free_sub",
    label: "Free public subscription",
    description: "Internet free subscription URL, isolated from paid pools.",
    kind: "subscription_url",
    category: "public_free",
    trustClass: "T3",
  },
  {
    id: "free_import",
    label: "Wild / free node list",
    description: "Pasted or uploaded unstable free nodes, excluded from public shares.",
    kind: "manual",
    category: "wild",
    trustClass: "T4",
  },
  {
    id: "manual_import",
    label: "Manual / file import",
    description: "Self-hosted or curated private nodes pasted or uploaded locally.",
    kind: "manual",
    category: "unclassified",
    trustClass: "T2",
  },
  {
    id: "transparent_import",
    label: "Transparent proxy list",
    description: "Transparent proxies that reveal the upstream hop through X-Forwarded-For / Via; kept apart from high-anonymity free nodes.",
    kind: "manual",
    category: "transparent",
    trustClass: "T4",
  },
]

function presetForTab(tab: SourceTab): SourcePreset {
  switch (tab) {
    case "selfhosted":
      return SOURCE_PRESETS[3]
    case "transparent":
      return SOURCE_PRESETS[4]
    case "wild":
      return SOURCE_PRESETS[1]
    default:
      return SOURCE_PRESETS[0]
  }
}

function sourceCategoryLabel(category: SourceCategory) {
  switch (category) {
    case "paid_subscription":
      return t("Paid subscription")
    case "public_free":
      return t("Public free")
    case "wild":
      return t("Wild")
    case "transparent":
      return t("Transparent")
    case "unclassified":
      return t("Unclassified")
    default:
      return String(category)
  }
}

function formatDate(value?: string) {
  if (!value) return t("Never")
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString()
}

function parseProbeBudgetBytes(raw: string): { valid: boolean; bytes: number } {
  const trimmed = raw.trim()
  if (!trimmed) return { valid: true, bytes: 0 }
  const mb = Number(trimmed)
  if (!Number.isFinite(mb) || mb < 0) return { valid: false, bytes: 0 }
  return { valid: true, bytes: Math.round(mb * 1024 * 1024) }
}

function formatProbeBudgetMb(bytes?: number | null): string {
  if (!bytes || bytes <= 0) return ""
  return String(Math.round((bytes / (1024 * 1024)) * 1000) / 1000)
}

function ProbeBudgetField({
  id,
  value,
  valid,
  onChange,
}: {
  id: string
  value: string
  valid: boolean
  onChange: (value: string) => void
}) {
  return (
    <Field label={t("Daily probe traffic budget (MB)")} htmlFor={id}>
      <Input
        id={id}
        type="number"
        min={0}
        step="any"
        inputMode="decimal"
        value={value}
        onChange={(event) => onChange(event.target.value)}
        placeholder={t("Unlimited")}
        aria-invalid={!valid}
      />
      <p className="text-xs text-muted-foreground">
        {t("Daily UTC probe bandwidth limit; leave blank or 0 for unlimited.")}
      </p>
    </Field>
  )
}

const HOUR_MS = 60 * 60 * 1000

function currentTimeMs() {
  return Date.now()
}

type WarningSeverity = "warning" | "critical"

interface SourceWarning {
  id: string
  severity: WarningSeverity
  label: string
  detail: string
}

function parseDate(value?: string) {
  if (!value) return null
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? null : date
}

function formatDuration(valueMs: number) {
  const minutes = Math.max(0, Math.round(valueMs / (60 * 1000)))
  if (minutes < 60) return `${minutes}m`
  const hours = Math.round(minutes / 60)
  if (hours < 48) return `${hours}h`
  return `${Math.round(hours / 24)}d`
}

function computeSourceWarnings(source: Source, now: number): SourceWarning[] {
  const warnings: SourceWarning[] = []
  const entryCount = source.latestEntryCount ?? 0

  if (entryCount > 0) {
    const yieldRatio = source.deliveryYield
    if (yieldRatio !== undefined && Number.isFinite(yieldRatio) && yieldRatio * 100 < 10) {
      warnings.push({
        id: "low-yield",
        severity: "warning",
        label: t("Low yield · {percent}%", { percent: Math.round(Math.max(0, yieldRatio) * 100) }),
        detail: t("Delivery yield is below 10% across {count} entries.", { count: entryCount.toLocaleString() }),
      })
    }

    if (source.kind === "subscription_url" && source.enabled && source.scheduleEnabled) {
      const refreshMs = Math.max((source.refreshIntervalSec ?? 0) * 1000, 0)
      const staleAfterMs = Math.max(refreshMs * 3, 3 * HOUR_MS)
      const lastSuccess = parseDate(source.lastSuccessAt)
      if (!lastSuccess || now - lastSuccess.getTime() > staleAfterMs) {
        warnings.push({
          id: "stale-success",
          severity: "warning",
          label: t("Sync overdue"),
          detail: lastSuccess
            ? t("Last successful sync was {duration} ago (expected within {threshold}).", {
                duration: formatDuration(now - lastSuccess.getTime()),
                threshold: formatDuration(staleAfterMs),
              })
            : t("No successful refresh has been recorded yet."),
        })
      }
    }
  }

  const expiry = expiryUrgency(source.expiresAt, now)
  if (expiry === "expired") {
    warnings.push({
      id: "expired",
      severity: "critical",
      label: t("Expired"),
      detail: t("Subscription expired {duration} ago.", {
        duration: formatDuration(now - new Date(source.expiresAt ?? "").getTime()),
      }),
    })
  } else if (expiry === "critical" || expiry === "expiring") {
    const remainingDays = expiryDaysRemaining(source.expiresAt, now) ?? 1
    warnings.push({
      id: "expiring",
      // docs/design/source-health.md §3.4: ≤3 days is critical, ≤14 days warning.
      severity: expiry === "critical" ? "critical" : "warning",
      label:
        remainingDays <= 1
          ? t("Expires in 1 day")
          : t("Expires in {days} days", { days: remainingDays }),
      detail: t("Subscription expires {date}.", { date: formatDate(source.expiresAt) }),
    })
  }

  const errorCount = source.latestErrorCount ?? 0
  if (errorCount > 0) {
    warnings.push({
      id: "parse-errors",
      severity: "warning",
      label: t("{count} parse errors", { count: errorCount.toLocaleString() }),
      detail: t("{count} entries were rejected in the latest snapshot.", { count: errorCount.toLocaleString() }),
    })
  }

  const failures = source.consecutiveFailures ?? 0
  if (failures >= 3) {
    warnings.push({
      id: "cooling",
      severity: "warning",
      label: t("Cooling"),
      detail: t("{count} consecutive refresh failures. Advisory only; no automatic pause is applied.", { count: failures }),
    })
  }

  return warnings.sort((a, b) =>
    a.severity === b.severity ? 0 : a.severity === "critical" ? -1 : 1,
  )
}

function HealthBadge({ source }: { source: Source }) {
  const state = source.healthState ?? "active"
  const labels: Record<typeof state, string> = {
    active: t("active"),
    cooling: t("cooling"),
    paused: t("paused by policy"),
    couldNotFetch: t("could not fetch"),
  }
  const className =
    state === "active"
      ? "badge-success"
      : state === "cooling"
        ? "badge-warning"
        : "badge-danger"
  return (
    <Badge variant="outline" className={className} title={t("Health: {state}", { state: labels[state] })}>
      {state === "paused" || state === "cooling" ? <Clock3 aria-hidden="true" /> : null}
      {labels[state]}
    </Badge>
  )
}

export function SourcesPage() {
  // Paint the previous payload first, then revalidate, so returning to the page
  // never shows an empty table while the list is in flight.
  const [sources, setSources] = useState<Source[]>(
    () => readCacheStale<{ sources: Source[] }>("/api/v1/sources")?.sources ?? [],
  )
  const [loading, setLoading] = useState(
    () => readCacheStale<{ sources: Source[] }>("/api/v1/sources") === undefined,
  )
  const [error, setError] = useState<string | null>(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [importSource, setImportSource] = useState<Source | null>(null)
  const [errorsSource, setErrorsSource] = useState<Source | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Source | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [togglingId, setTogglingId] = useState<string | null>(null)
  const [refreshingAll, setRefreshingAll] = useState(false)
  const [refreshAllNotice, setRefreshAllNotice] = useState<string | null>(null)
  const [actionError, setActionError] = useState<string | null>(null)
  const [urlState, setUrlState] = useUrlState("sources", {
    stab: choiceParam(SOURCE_TABS, "subscriptions"),
    q: textParam(),
    status: choiceParam(SOURCE_STATUS_FILTERS, "all"),
    kind: choiceParam(SOURCE_KIND_FILTERS, "all"),
    category: choiceParam(SOURCE_CATEGORY_FILTERS, "all"),
    source: textParam(),
    new: textParam(),
  })

  useEffect(() => {
    if (urlState.new !== "1") return
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setCreateOpen(true)
      setUrlState({ new: "" })
    })
    return () => {
      active = false
    }
  }, [urlState.new, setUrlState])
  const editSource = urlState.source
    ? (sources.find((source) => source.id === urlState.source) ?? null)
    : null

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const data = await listSources()
      setSources(data.sources ?? [])
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to load sources"))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    let active = true
    queueMicrotask(() => {
      if (!active) return
      void load()
    })
    return () => {
      active = false
    }
  }, [load])

  const handleDeleteSource = async (source: Source) => {
    setDeleting(true)
    setActionError(null)
    try {
      const res = await deleteSource(source.id)
      setDeleteTarget(null)
      if (res.orphanNodesRemoved > 0) {
        setRefreshAllNotice(
          t("Deleted source \"{name}\" and removed {count} orphaned nodes.", {
            name: source.name,
            count: res.orphanNodesRemoved,
          }),
        )
      }
      await load()
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to delete source"))
    } finally {
      setDeleting(false)
    }
  }

  // The per-source switch toggles the source's `enabled` flag. A disabled
  // source is skipped by the scheduler and its nodes leave node management;
  // switching it back on restores both, so the row flips optimistically and
  // rolls back if the PATCH fails.
  const handleToggleSource = async (source: Source, enabled: boolean) => {
    setTogglingId(source.id)
    setActionError(null)
    setSources((prev) => prev.map((item) => (item.id === source.id ? { ...item, enabled } : item)))
    try {
      await updateSource(source.id, { enabled })
    } catch (err) {
      setSources((prev) => prev.map((item) => (item.id === source.id ? { ...item, enabled: source.enabled } : item)))
      setActionError(err instanceof Error ? err.message : t("Failed to update source"))
    } finally {
      setTogglingId(null)
    }
  }

  const stats = useMemo(() => {
    const subscriptionCount = sources.filter((s) => s.kind === "subscription_url").length
    const paidCount = sources.filter((s) => s.category === "paid_subscription").length
    const wildCount = sources.filter((s) => isWildCategory(s.category)).length
    const transparentCount = sources.filter((s) => isTransparentCategory(s.category)).length
    // Self-hosted = everything that is neither a subscription URL nor a free
    // pool scraped from the open internet.
    const selfhostedCount = sources.filter(
      (s) => s.kind !== "subscription_url" && !isFreePoolCategory(s.category),
    ).length
    const failing = sources.filter((s) => Boolean(s.lastError)).length
    return {
      total: sources.length,
      subscriptionCount,
      paidCount,
      wildCount,
      transparentCount,
      selfhostedCount,
      failing,
    }
  }, [sources])

  const tabMatches = useCallback(
    (source: Source) => {
      switch (urlState.stab) {
        case "subscriptions":
          return source.kind === "subscription_url"
        case "selfhosted":
          return source.kind !== "subscription_url" && !isFreePoolCategory(source.category)
        case "wild":
          return source.kind !== "subscription_url" && isWildCategory(source.category)
        case "transparent":
          return source.kind !== "subscription_url" && isTransparentCategory(source.category)
        case "all":
        default:
          return true
      }
    },
    [urlState.stab],
  )

  const filteredSources = useMemo(() => {
    const needle = urlState.q.trim().toLocaleLowerCase()
    return sources.filter((source) => {
      if (!tabMatches(source)) return false
      if (urlState.status === "enabled" && !source.enabled) return false
      if (urlState.status === "disabled" && source.enabled) return false
      if (urlState.status === "errors" && !source.lastError) return false
      if (urlState.kind !== "all" && source.kind !== urlState.kind) return false
      if (urlState.category !== "all" && source.category !== urlState.category) {
        return false
      }
      if (needle) {
        const haystack = `${source.name} ${source.url ?? ""} ${source.note ?? ""} ${source.groupName ?? ""}`.toLocaleLowerCase()
        if (!haystack.includes(needle)) return false
      }
      return true
    })
  }, [sources, tabMatches, urlState])

  const visibleSourceCount = useProgressiveCount(filteredSources.length)

  const hasSourceFilters =
    urlState.q.trim() !== "" ||
    urlState.status !== "all" ||
    urlState.kind !== "all" ||
    urlState.category !== "all"

  const handleRefreshAll = async () => {
    const targets = sources.filter(
      (s) => s.kind === "subscription_url" && s.enabled,
    )
    if (targets.length === 0 || refreshingAll) return
    setRefreshingAll(true)
    setActionError(null)
    setRefreshAllNotice(null)
    let okCount = 0
    let skippedCooldown = 0
    let failCount = 0
    for (const source of targets) {
      try {
        await refreshSource(source.id)
        okCount += 1
      } catch (err) {
        const msg = err instanceof Error ? err.message : ""
        if (msg.includes("429") || msg.toLowerCase().includes("cooldown")) {
          skippedCooldown += 1
        } else {
          failCount += 1
        }
      }
    }
    setRefreshingAll(false)
    setRefreshAllNotice(
      t("Refreshed {ok} of {total} URL sources ({cooldown} on cooldown, {failed} failed).", {
        ok: okCount,
        total: targets.length,
        cooldown: skippedCooldown,
        failed: failCount,
      }),
    )
    void load()
  }

  const clearSourceFilters = () => {
    setUrlState({ q: "", status: "all", kind: "all", category: "all" })
  }

  const refreshableUrlCount = useMemo(
    () => sources.filter((s) => s.kind === "subscription_url" && s.enabled).length,
    [sources],
  )

  const existingGroups = useMemo(() => {
    const seen = new Set<string>()
    const out: string[] = []
    for (const item of sources) {
      const group = item.groupName?.trim()
      if (!group || seen.has(group)) continue
      seen.add(group)
      out.push(group)
    }
    return out
  }, [sources])

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("Sources")}
        description={t("Subscriptions, files and manual imports that feed the node catalog.")}
        actions={
          <>
            <Button variant="outline" size="sm" asChild>
              <a href="#tokens">
                <KeyRound className="size-4" />
                {t("API tokens")}
              </a>
            </Button>
            {refreshableUrlCount > 0 ? (
              <Button
                variant="outline"
                size="sm"
                onClick={() => void handleRefreshAll()}
                disabled={refreshingAll || loading}
                aria-busy={refreshingAll}
              >
                <RefreshCw className={cn("size-4", refreshingAll && "animate-spin")} />
                {refreshingAll ? t("Refreshing all…") : t("Refresh all")}
              </Button>
            ) : null}
            <Button
              variant="outline"
              size="sm"
              onClick={() => void load()}
              disabled={loading}
              aria-busy={loading}
            >
              <RefreshCw className={cn("size-4", loading && "animate-spin")} />
              {t("Refresh")}
            </Button>
            <Button size="sm" onClick={() => setCreateOpen(true)}>
              <Plus className="size-4" />
              {t("New source")}
            </Button>
          </>
        }
      />
      {refreshAllNotice ? (
        <p role="status" aria-live="polite" className="text-sm text-status-success">
          {refreshAllNotice}
        </p>
      ) : null}

      <div className="grid grid-cols-2 gap-3 xl:grid-cols-5">
        <StatCard icon={Database} label={t("Total sources")} value={stats.total} />
        <StatCard icon={Lock} label={t("Paid subscriptions")} value={stats.paidCount} />
        <StatCard icon={ShieldAlert} label={t("Wild sources")} value={stats.wildCount} />
        <StatCard icon={Eye} label={t("Transparent sources")} value={stats.transparentCount} />
        <StatCard icon={AlertTriangle} label={t("With errors")} value={stats.failing} />
      </div>

      <Tabs
        value={urlState.stab}
        onValueChange={(value) => {
          const next = value as SourceTab
          setUrlState({ stab: next, kind: "all", category: "all" })
        }}
        className="space-y-4"
      >
        <div className="flex flex-wrap items-center justify-between gap-3">
          <TabsList aria-label={t("Source workspace sections")}>
            <TabsTrigger value="subscriptions">
              <Link2 className="size-4" aria-hidden="true" />
              {t("Subscription URLs")}
              <span className="ml-1 rounded bg-muted px-1.5 py-0.5 font-mono text-[11px] tabular-nums text-muted-foreground">
                {stats.subscriptionCount}
              </span>
            </TabsTrigger>
            <TabsTrigger value="selfhosted">
              <FileUp className="size-4" aria-hidden="true" />
              {t("Self-hosted")}
              <span className="ml-1 rounded bg-muted px-1.5 py-0.5 font-mono text-[11px] tabular-nums text-muted-foreground">
                {stats.selfhostedCount}
              </span>
            </TabsTrigger>
            <TabsTrigger value="wild">
              <ShieldAlert className="size-4" aria-hidden="true" />
              {t("Wild")}
              <span className="ml-1 rounded bg-muted px-1.5 py-0.5 font-mono text-[11px] tabular-nums text-muted-foreground">
                {stats.wildCount}
              </span>
            </TabsTrigger>
            <TabsTrigger value="transparent">
              <Eye className="size-4" aria-hidden="true" />
              {t("Transparent")}
              <span className="ml-1 rounded bg-muted px-1.5 py-0.5 font-mono text-[11px] tabular-nums text-muted-foreground">
                {stats.transparentCount}
              </span>
            </TabsTrigger>
            <TabsTrigger value="all">
              <Database className="size-4" aria-hidden="true" />
              {t("All sources")}
              <span className="ml-1 rounded bg-muted px-1.5 py-0.5 font-mono text-[11px] tabular-nums text-muted-foreground">
                {stats.total}
              </span>
            </TabsTrigger>
          </TabsList>
          {urlState.stab === "wild" || urlState.stab === "transparent" ? (
            <div className="flex flex-wrap items-center gap-2">
              <Button variant="outline" size="sm" asChild>
                <a
                  href={buildHash("nodes", {
                    q:
                      urlState.stab === "transparent"
                        ? "srccat:transparent"
                        : "srccat:public_free OR srccat:wild",
                  })}
                >
                  <Boxes className="size-4" />
                  {urlState.stab === "transparent" ? t("View nodes") : t("View free nodes")}
                </a>
              </Button>
              {urlState.stab === "wild" ? (
                <Button variant="outline" size="sm" asChild>
                  <a href={buildHash("detection", { dtab: "tasks", new: "1", draftQ: "srccat:public_free OR srccat:wild" })}>
                    <Radar className="size-4" />
                    {t("Inspect free nodes")}
                  </a>
                </Button>
              ) : null}
            </div>
          ) : null}
        </div>

        {urlState.stab === "wild" ? (
          <div className="flex items-start gap-2.5 rounded-lg border border-warn/30 bg-warn-soft/50 px-3.5 py-2.5 text-xs text-foreground">
            <ShieldAlert className="mt-0.5 size-4 shrink-0 text-status-warning" aria-hidden="true" />
            <p className="leading-relaxed">
              {t("Free public and wild internet sources are managed separately from paid airport subscriptions. Unstable nodes remain tagged with their source category (public_free / wild) for isolated probing and routing.")}
            </p>
          </div>
        ) : null}
        {urlState.stab === "transparent" ? (
          <div className="flex items-start gap-2.5 rounded-lg border border-warn/30 bg-warn-soft/50 px-3.5 py-2.5 text-xs text-foreground">
            <Eye className="mt-0.5 size-4 shrink-0 text-status-warning" aria-hidden="true" />
            <p className="leading-relaxed">
              {t("Transparent proxies belong to their own category (transparent), separate from high-anonymity free nodes: they add X-Forwarded-For / Via headers that reveal the upstream hop.")}
            </p>
          </div>
        ) : null}
      </Tabs>

      {sources.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-card px-3 py-2">
          <div className="relative min-w-48 flex-1 sm:max-w-xs">
            <Search
              className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground"
              aria-hidden="true"
            />
            <Input
              value={urlState.q}
              onChange={(event) => setUrlState({ q: event.target.value })}
              placeholder={t("Search sources…")}
              aria-label={t("Search sources")}
              className="pl-9"
            />
          </div>
          <Select
            value={urlState.status}
            onValueChange={(value) =>
              setUrlState({ status: value as SourceStatusFilter })
            }
          >
            <SelectTrigger className="w-40" aria-label={t("Filter by status")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t("All statuses")}</SelectItem>
              <SelectItem value="enabled">{t("Enabled")}</SelectItem>
              <SelectItem value="disabled">{t("Disabled")}</SelectItem>
              <SelectItem value="errors">{t("With errors")}</SelectItem>
            </SelectContent>
          </Select>
          {urlState.stab !== "subscriptions" && urlState.stab !== "selfhosted" ? (
            <Select
              value={urlState.kind}
              onValueChange={(value) =>
                setUrlState({ kind: value as SourceKindFilter })
              }
            >
              <SelectTrigger className="w-44" aria-label={t("Filter by type")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">{t("All types")}</SelectItem>
                <SelectItem value="subscription_url">{t("Subscription URL")}</SelectItem>
                <SelectItem value="file">{t("File")}</SelectItem>
                <SelectItem value="api">{t("API")}</SelectItem>
                <SelectItem value="manual">{t("Manual")}</SelectItem>
              </SelectContent>
            </Select>
          ) : null}
          {urlState.stab !== "transparent" ? (
            <Select
              value={urlState.category}
              onValueChange={(value) =>
                setUrlState({ category: value as SourceCategoryFilter })
              }
            >
              <SelectTrigger className="w-44" aria-label={t("Filter by source category")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">{t("All categories")}</SelectItem>
                <SelectItem value="paid_subscription">{t("Paid subscription")}</SelectItem>
                <SelectItem value="public_free">{t("Public free")}</SelectItem>
                <SelectItem value="wild">{t("Wild")}</SelectItem>
                <SelectItem value="transparent">{t("Transparent")}</SelectItem>
                <SelectItem value="unclassified">{t("Unclassified")}</SelectItem>
              </SelectContent>
            </Select>
          ) : null}
          <span className="ml-auto text-xs text-muted-foreground">
            {t("Showing {shown} of {total}", {
              shown: filteredSources.length,
              total: sources.length,
            })}
          </span>
          {hasSourceFilters ? (
            <Button variant="ghost" size="sm" onClick={clearSourceFilters}>
              {t("Clear filters")}
            </Button>
          ) : null}
        </div>
      ) : null}

      {actionError ? (
        <p role="alert" className="text-sm text-destructive">{actionError}</p>
      ) : null}

      {error ? (
        <Card role="alert" className="border-destructive/30 bg-destructive/5">
          <CardContent className="flex flex-col gap-3 p-6 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex items-start gap-3">
              <AlertTriangle className="mt-0.5 size-5 text-destructive" />
              <div>
                <p className="font-medium">{t("Could not load sources")}</p>
                <p className="text-sm text-muted-foreground">{error}</p>
              </div>
            </div>
            <Button variant="outline" onClick={() => void load()}>
              {t("Retry")}
            </Button>
          </CardContent>
        </Card>
      ) : null}

      {loading ? (
        <div className="space-y-2 rounded-lg border border-border bg-card p-4" aria-busy="true">
          <span role="status" className="sr-only">
            {t("Loading…")}
          </span>
          <Skeleton className="h-12 w-full" />
          <Skeleton className="h-12 w-full" />
          <Skeleton className="h-12 w-full" />
        </div>
      ) : sources.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-4 rounded-lg border border-hairline bg-sunken/40 px-6 py-12 text-center">
          <div className="flex size-12 items-center justify-center rounded-full bg-muted">
            <Database className="size-6 text-muted-foreground" />
          </div>
          <div>
            <p className="text-lg font-medium">{t("No sources yet")}</p>
            <p className="mt-1 max-w-md text-sm text-muted-foreground">
              {t("Add a subscription URL or paste a share-link list to start building the canonical node catalog.")}
            </p>
          </div>
          <Button onClick={() => setCreateOpen(true)}>
            <Plus className="size-4" />
            {t("Add your first source")}
          </Button>
        </div>
      ) : filteredSources.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-4 rounded-lg border border-hairline bg-sunken/40 px-6 py-12 text-center">
            <p className="text-sm font-medium">
              {hasSourceFilters
                ? t("No sources match the current filters.")
                : urlState.stab === "subscriptions"
                  ? t("No subscription URL sources yet.")
                  : urlState.stab === "selfhosted"
                    ? t("No self-hosted sources yet.")
                    : urlState.stab === "wild"
                      ? t("No wild sources yet.")
                      : urlState.stab === "transparent"
                        ? t("No transparent sources yet.")
                        : t("No sources match the current filters.")}
            </p>
            <div className="flex flex-wrap items-center justify-center gap-2">
              {hasSourceFilters ? (
                <Button variant="outline" size="sm" onClick={clearSourceFilters}>
                  {t("Clear filters")}
                </Button>
              ) : (
                <Button size="sm" onClick={() => setCreateOpen(true)}>
                  <Plus className="size-4" />
                  {t("New source")}
                </Button>
              )}
            </div>
          </div>
      ) : (
        <div className="overflow-x-auto rounded-lg border border-border bg-card">
          <table className="w-full border-collapse text-left text-xs" aria-label={t("Sources")}>
            <thead>
              <tr className="border-b border-border bg-muted/30 text-[11px] font-medium text-muted-foreground">
                <th className="px-3.5 py-2.5">{t("Source & classification")}</th>
                <th className="px-3.5 py-2.5">{t("Nodes & traffic")}</th>
                <th className="px-3.5 py-2.5">{t("Sync & health")}</th>
                <th className="px-3.5 py-2.5 text-right">{t("Actions")}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border/70">
              {filteredSources.slice(0, visibleSourceCount).map((source) => (
                <SourceRow
                  key={source.id}
                  source={source}
                  onImport={() => setImportSource(source)}
                  onEdit={() => setUrlState({ source: source.id })}
                  onDelete={() => setDeleteTarget(source)}
                  onErrors={() => setErrorsSource(source)}
                  onToggleEnabled={(enabled) => void handleToggleSource(source, enabled)}
                  toggling={togglingId === source.id}
                  onRefresh={async () => {
                    const result = await refreshSource(source.id)
                    await load()
                    return result
                  }}
                />
              ))}
            </tbody>
          </table>
        </div>
      )}

      <DeleteSourceDialog
        source={deleteTarget}
        deleting={deleting}
        onClose={() => setDeleteTarget(null)}
        onConfirm={() => (deleteTarget ? void handleDeleteSource(deleteTarget) : undefined)}
      />

      <CreateSourceDialog
        open={createOpen}
        defaultPreset={presetForTab(urlState.stab)}
        existingGroups={existingGroups}
        onOpenChange={setCreateOpen}
        onCreated={(warning) => {
          setCreateOpen(false)
          if (warning) setActionError(warning)
          void load()
        }}
      />
      <ImportDialog
        source={importSource}
        onClose={() => setImportSource(null)}
        onImported={() => void load()}
        onViewErrors={(target) => {
          setImportSource(null)
          setErrorsSource(target)
        }}
      />
      <IngestErrorsDialog source={errorsSource} onClose={() => setErrorsSource(null)} />
      <EditSourceDialog
        key={editSource?.id ?? "edit-source"}
        source={editSource}
        existingGroups={existingGroups}
        onClose={() => setUrlState({ source: "" })}
        onSaved={() => {
          setUrlState({ source: "" })
          void load()
        }}
      />
    </div>
  )
}

function SourceRow({
  source,
  onImport,
  onEdit,
  onDelete,
  onErrors,
  onRefresh,
  onToggleEnabled,
  toggling,
}: {
  source: Source
  onImport: () => void
  onEdit: () => void
  onDelete: () => void
  onErrors: () => void
  onRefresh: () => Promise<IngestResult>
  onToggleEnabled: (enabled: boolean) => void
  toggling: boolean
}) {
  const [refreshing, setRefreshing] = useState(false)
  const [refreshMessage, setRefreshMessage] = useState<string | null>(null)
  const [refreshError, setRefreshError] = useState<string | null>(null)
  const warnings = useMemo(() => computeSourceWarnings(source, currentTimeMs()), [source])
  const expiryInfo = useMemo(() => {
    if (!source.expiresAt) return null
    const now = currentTimeMs()
    const urgency = expiryUrgency(source.expiresAt, now)
    const days = expiryDaysRemaining(source.expiresAt, now)
    return { urgency, days }
  }, [source.expiresAt])

  const quotaPct =
    source.quotaBytes && source.usedBytes != null
      ? Math.max(0, Math.min(100, Math.round((source.usedBytes / source.quotaBytes) * 100)))
      : null

  const handleRefresh = async () => {
    setRefreshing(true)
    setRefreshMessage(null)
    setRefreshError(null)
    try {
      const result = await onRefresh()
      setRefreshMessage(
        result.notModified
          ? t("Not modified (ETag)")
          : t("Fetched {nodes} nodes · {errors} errors", {
              nodes: result.nodes,
              errors: result.errors,
            }),
      )
    } catch (err) {
      setRefreshError(err instanceof Error ? err.message : t("Refresh failed"))
    } finally {
      setRefreshing(false)
    }
  }

  return (
    <tr className="transition-colors odd:bg-transparent even:bg-muted/[0.07] hover:bg-muted/20">
      <td className="px-3.5 py-3 align-top">
        <div className="flex items-start gap-2.5">
          <SourceLogo
            logo={source.logo}
            fallback={
              source.kind === "subscription_url" ? (
                <Link2 className="size-3.5" aria-hidden="true" />
              ) : (
                <Layers className="size-3.5" aria-hidden="true" />
              )
            }
            className="mt-0.5 size-7"
          />
          <div className="min-w-0 space-y-1">
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="font-medium text-foreground">{source.name}</span>
              <Badge variant={source.enabled ? "default" : "outline"} className="h-5 px-1.5 text-[10px]">
                {source.enabled ? t("enabled") : t("disabled")}
              </Badge>
              <Badge
                variant="outline"
                className={cn(
                  "h-5 px-1.5 text-[10px]",
                  isFreePoolCategory(source.category)
                    ? "badge-warning"
                    : source.category === "paid_subscription"
                      ? "border-primary/30 bg-primary/5 text-primary"
                      : "",
                )}
              >
                {sourceCategoryLabel(source.category)}
              </Badge>
              <TrustBadge value={source.trustClass} />
              {source.groupName ? (
                <Badge variant="outline" className="h-5 border-border bg-muted/30 px-1.5 text-[10px]">
                  {source.groupName}
                </Badge>
              ) : null}
            </div>
            <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px] text-muted-foreground">
              <span>{t(KIND_LABELS[source.kind])}</span>
              {source.note ? (
                <>
                  <span>·</span>
                  <span className="max-w-sm truncate" title={source.note}>
                    {source.note}
                  </span>
                </>
              ) : null}
              {source.probeTrafficBudgetBytes || source.noSpeedtest ? (
                <>
                  <span>·</span>
                  <span>
                    {t("Probe budget")}:{" "}
                    {source.probeTrafficBudgetBytes ? formatBytes(source.probeTrafficBudgetBytes) : t("unlimited")}
                    {source.noSpeedtest ? ` (${t("speed test disabled")})` : ""}
                  </span>
                </>
              ) : null}
            </div>
            {warnings.length > 0 ? (
              <div className="flex flex-wrap gap-1 pt-0.5" aria-label={t("Source advisories")}>
                {warnings.map((warning) => (
                  <Badge
                    key={warning.id}
                    variant="outline"
                    className={cn(
                      "h-5 gap-1 px-1.5 text-[10px]",
                      warning.severity === "critical" ? "badge-danger" : "badge-warning",
                    )}
                    title={warning.detail}
                  >
                    <AlertTriangle className="size-3" aria-hidden="true" />
                    {warning.label}
                  </Badge>
                ))}
              </div>
            ) : null}
          </div>
        </div>
      </td>

      <td className="px-3.5 py-3 align-top">
        <div className="space-y-1.5">
          <div className="flex items-center gap-2">
            <a
              href={buildHash("nodes", { src: source.id })}
              className="inline-flex items-center gap-1 font-mono text-xs font-medium text-foreground underline-offset-4 hover:text-primary hover:underline tabular-nums"
            >
              <Boxes className="size-3.5 text-muted-foreground" aria-hidden="true" />
              {source.activeSightings ?? source.latestEntryCount ?? 0}
            </a>
            {source.latestErrorCount ? (
              <button
                type="button"
                onClick={onErrors}
                className="inline-flex items-center gap-1 rounded bg-destructive/10 px-1.5 py-0.5 text-[10px] font-medium text-destructive hover:bg-destructive/20"
              >
                <AlertTriangle className="size-3" aria-hidden="true" />
                {t("Errors ({count})", { count: source.latestErrorCount })}
              </button>
            ) : null}
          </div>

          {source.quotaBytes && source.usedBytes != null && quotaPct != null ? (
            <div className="w-40 space-y-1">
              <div className="flex items-center justify-between text-[11px] tabular-nums text-muted-foreground">
                <span>
                  {formatBytes(source.usedBytes)} / {formatBytes(source.quotaBytes)}
                </span>
                <span className="font-mono">{quotaPct}%</span>
              </div>
              <Progress
                value={Math.max(2, quotaPct)}
                className={cn(
                  "h-1",
                  source.usedBytes >= source.quotaBytes
                    ? "[&_[data-slot=progress-indicator]]:bg-status-danger"
                    : source.usedBytes / source.quotaBytes >= 0.8
                      ? "[&_[data-slot=progress-indicator]]:bg-status-warning"
                      : "[&_[data-slot=progress-indicator]]:bg-status-success",
                )}
              />
            </div>
          ) : null}

          {expiryInfo ? (
            <div
              className={cn(
                "text-[11px] tabular-nums",
                expiryInfo.urgency === "expired" || expiryInfo.urgency === "critical"
                  ? "font-medium text-status-danger"
                  : expiryInfo.urgency === "expiring"
                    ? "font-medium text-status-warning"
                    : "text-muted-foreground",
              )}
            >
              {expiryInfo.days == null
                ? formatDate(source.expiresAt)
                : expiryInfo.days < 0
                  ? t("Expired")
                  : expiryInfo.days <= 1
                    ? t("Expires in 1 day")
                    : t("Expires in {days} days", { days: expiryInfo.days })}
            </div>
          ) : null}
        </div>
      </td>

      <td className="px-3.5 py-3 align-top">
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-1.5">
            <HealthBadge source={source} />
            <span className="text-[11px] text-muted-foreground">
              {source.lastSuccessAt
                ? formatDate(source.lastSuccessAt)
                : t("Never")}
            </span>
          </div>
          {source.kind === "subscription_url" ? (
            <div className="text-[11px] text-muted-foreground">
              {t("Next fetch")}: {formatDate(source.nextFetchAt)}
            </div>
          ) : (
            <div className="text-[11px] text-muted-foreground">
              {source.lastFetchAt
                ? t("Fetched {date}", { date: formatDate(source.lastFetchAt) })
                : t("Not fetched")}
            </div>
          )}
          {source.lastError ? (
            <p
              className="line-clamp-2 max-w-md rounded bg-destructive/10 px-2 py-1 text-[11px] text-destructive"
              title={source.lastError}
            >
              {source.consecutiveFailures
                ? t("{count} consecutive failures: {error}", {
                    count: source.consecutiveFailures,
                    error: source.lastError,
                  })
                : source.lastError}
            </p>
          ) : null}
          <div aria-live="polite" aria-atomic="true">
            {refreshError ? (
              <p className="text-[11px] text-destructive">{refreshError}</p>
            ) : refreshMessage ? (
              <p className="text-[11px] text-status-success">{refreshMessage}</p>
            ) : null}
          </div>
        </div>
      </td>

      <td className="px-3.5 py-3 text-right align-top">
        <div className="inline-flex items-center justify-end gap-1">
          <IconTooltip
            label={
              source.enabled
                ? t("Disable {name}", { name: source.name })
                : t("Enable {name}", { name: source.name })
            }
          >
            <Switch
              checked={source.enabled}
              disabled={toggling}
              onCheckedChange={onToggleEnabled}
              aria-label={t("Enable {name}", { name: source.name })}
              aria-busy={toggling}
              className="mr-1"
            />
          </IconTooltip>
          {source.url ? (
            <IconTooltip label={t("Fetch now")}>
              <Button
                variant="outline"
                size="icon-sm"
                onClick={() => void handleRefresh()}
                disabled={refreshing}
                aria-label={t("Fetch now")}
                aria-busy={refreshing}
              >
                {refreshing ? (
                  <Loader2 className="size-4 animate-spin" />
                ) : (
                  <RefreshCw className="size-4" />
                )}
              </Button>
            </IconTooltip>
          ) : null}
          {source.kind !== "subscription_url" ? (
            <IconTooltip label={t("Import")}>
              <Button
                variant="outline"
                size="icon-sm"
                onClick={onImport}
                aria-label={t("Import")}
              >
                <Upload className="size-4" />
              </Button>
            </IconTooltip>
          ) : null}
          <IconTooltip label={t("View nodes")}>
            <Button variant="ghost" size="icon-sm" asChild aria-label={t("View nodes")}>
              <a href={buildHash("nodes", { src: source.id })}>
                <Boxes className="size-4" />
              </a>
            </Button>
          </IconTooltip>
          <IconTooltip label={t("Edit")}>
            <Button variant="ghost" size="icon-sm" onClick={onEdit} aria-label={t("Edit")}>
              <Pencil className="size-4" />
            </Button>
          </IconTooltip>
          <IconTooltip label={t("Delete source")}>
            <Button
              variant="ghost"
              size="icon-sm"
              className="text-muted-foreground hover:text-destructive"
              onClick={onDelete}
              aria-label={t("Delete source")}
            >
              <Trash2 className="size-4" />
            </Button>
          </IconTooltip>
        </div>
      </td>
    </tr>
  )
}

function DeleteSourceDialog({
  source,
  deleting,
  onClose,
  onConfirm,
}: {
  source: Source | null
  deleting: boolean
  onClose: () => void
  onConfirm: () => void
}) {
  return (
    <Dialog open={Boolean(source)} onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>{t("Delete source")}</DialogTitle>
          <DialogDescription>
            {t("Permanently delete source \"{name}\"? Its fetch history, sightings, and nodes that belong exclusively to this source will be removed.", {
              name: source?.name ?? "",
            })}
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose} disabled={deleting}>
            {t("Cancel")}
          </Button>
          <Button
            type="button"
            variant="destructive"
            onClick={onConfirm}
            disabled={deleting}
            aria-busy={deleting}
          >
            {deleting ? <Loader2 className="size-4 animate-spin" /> : <Trash2 className="size-4" />}
            {t("Delete permanently")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function IngestErrorsDialog({
  source,
  onClose,
}: {
  source: Source | null
  onClose: () => void
}) {
  const [errors, setErrors] = useState<IngestError[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!source) return
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setLoading(true)
      setError(null)
      listIngestErrors({ sourceId: source.id, limit: 50 })
        .then((data) => {
          if (active) setErrors(data.errors ?? [])
        })
        .catch((err: unknown) => {
          if (active) setError(err instanceof Error ? err.message : t("Failed to load errors"))
        })
        .finally(() => {
          if (active) setLoading(false)
        })
    })
    return () => {
      active = false
    }
  }, [source])

  return (
    <Dialog open={Boolean(source)} onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("Ingest errors · {name}", { name: source?.name ?? "" })}</DialogTitle>
          <DialogDescription>
            {t("Rejected entries keep their raw payload so a failed parse can be reproduced.")}
          </DialogDescription>
        </DialogHeader>
        <div className="max-h-[28rem] space-y-2 overflow-auto py-4">
          {loading ? (
            <div className="space-y-2" aria-busy="true">
              {Array.from({ length: 4 }).map((_, index) => (
                <Skeleton key={index} className="h-16 w-full" />
              ))}
              <span role="status" className="sr-only">
                {t("Loading…")}
              </span>
            </div>
          ) : error ? (
            <p className="text-sm text-destructive">{error}</p>
          ) : errors.length === 0 ? (
            <p className="py-8 text-center text-sm text-muted-foreground">
              {t("No rejected entries for this source.")}
            </p>
          ) : (
            errors.map((entry) => (
              <div key={entry.id} className="rounded-lg border bg-muted/30 p-3 text-xs">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <Badge variant="outline" className="font-mono text-destructive">
                    {entry.errorCode}
                  </Badge>
                  <span className="text-muted-foreground">{formatDate(entry.occurredAt)}</span>
                </div>
                <p className="mt-2">{entry.errorMessage}</p>
                <pre className="mt-2 max-h-32 overflow-auto whitespace-pre-wrap break-all rounded-md bg-background/70 p-2 font-mono text-xs text-muted-foreground">
                  {entry.rawEntry || "(empty payload)"}
                </pre>
              </div>
            ))
          )}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t("Close")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function CreateSourceDialog({
  open,
  defaultPreset,
  existingGroups,
  onOpenChange,
  onCreated,
}: {
  open: boolean
  defaultPreset: SourcePreset
  existingGroups: string[]
  onOpenChange: (open: boolean) => void
  onCreated: (warning?: string) => void
}) {
  const [presetId, setPresetId] = useState<SourcePreset["id"]>(defaultPreset.id)
  const [name, setName] = useState("")
  const [namePrefix, setNamePrefix] = useState("")
  const [kind, setKind] = useState<SourceKind>(defaultPreset.kind)
  const [trustClass, setTrustClass] = useState<TrustClass>(defaultPreset.trustClass)
  const [category, setCategory] = useState<SourceCategory>(defaultPreset.category)
  const [visibility, setVisibility] = useState<Visibility>("public")
  const [url, setUrl] = useState("")
  const [options, setOptions] = useState<SourceOptionsDraft>(() => createSourceOptionsDraft())
  const [noSpeedtest, setNoSpeedtest] = useState(false)
  const [probeBudgetMb, setProbeBudgetMb] = useState("")
  const [fetchNow, setFetchNow] = useState(true)
  const [initialContent, setInitialContent] = useState("")
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const budget = parseProbeBudgetBytes(probeBudgetMb)

  const applyPreset = useCallback((preset: SourcePreset) => {
    setPresetId(preset.id)
    setKind(preset.kind)
    setCategory(preset.category)
    setTrustClass(preset.trustClass)
  }, [])

  useEffect(() => {
    if (!open) return
    let active = true
    queueMicrotask(() => {
      if (!active) return
      applyPreset(defaultPreset)
    })
    return () => {
      active = false
    }
  }, [open, defaultPreset, applyPreset])

  const reset = () => {
    setName("")
    applyPreset(defaultPreset)
    setVisibility("public")
    setUrl("")
    setOptions(createSourceOptionsDraft())
    setNoSpeedtest(false)
    setProbeBudgetMb("")
    setFetchNow(true)
    setInitialContent("")
    setError(null)
  }

  const handleOpenChange = (next: boolean) => {
    if (!next) reset()
    onOpenChange(next)
  }

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (!name.trim()) return
    const interval = Number(options.refreshInterval)
    if (
      kind === "subscription_url" &&
      (!Number.isInteger(interval) || interval < 60 || interval > 2_592_000)
    ) {
      setError(t("Refresh interval must be between 60 and 2592000 seconds"))
      return
    }
    if (kind === "subscription_url" && !url.trim()) {
      setError(t("Subscription URL is required"))
      return
    }
    if (!budget.valid) {
      setError(t("Probe traffic budget must be 0 or greater"))
      return
    }
    setSaving(true)
    setError(null)
    const input: CreateSourceInput = {
      name: name.trim(),
      namePrefix: namePrefix.trim() || undefined,
      kind,
      visibility,
      trustClass,
      category,
      noSpeedtest,
      probeTrafficBudgetBytes: budget.bytes > 0 ? budget.bytes : undefined,
      url: kind === "subscription_url" ? url.trim() : undefined,
      refreshIntervalSec: kind === "subscription_url" ? interval : undefined,
      refreshCron: kind === "subscription_url" && options.refreshCron.trim() ? options.refreshCron.trim() : undefined,
      scheduleEnabled: kind === "subscription_url" ? options.scheduleEnabled : undefined,
      userAgent: kind === "subscription_url" && options.userAgent.trim() ? options.userAgent.trim() : undefined,
      headers: kind === "subscription_url" ? sourceHeadersObject(options.headers) : undefined,
      note: options.note.trim() || undefined,
      nameFilter: options.nameFilter.trim() || undefined,
      nameExclude: options.nameExclude.trim() || undefined,
      protocolAllow: options.protocolAllow,
      protocolDeny: options.protocolDeny,
      logo: options.logo || undefined,
      groupName: options.groupName.trim() || undefined,
      parseUsage: options.parseUsage,
      insecureTls: options.insecureTls,
      recheckAfterRefresh: options.recheckAfterRefresh,
      autoCountry: options.autoCountry,
      nameReplacements: sourceNameReplacements(options.nameReplacements),
      uniqueNames: options.uniqueNames,
      proxyNodeId: options.useProxy ? options.proxyNodeId.trim() : undefined,
    }
    try {
      const created = await createSource(input)
      let warning: string | undefined
      if (kind === "subscription_url" && fetchNow) {
        try {
          await refreshSource(created.id)
        } catch (err) {
          warning = t("Source created, but initial fetch failed: {message}", {
            message: err instanceof Error ? err.message : t("Refresh failed"),
          })
        }
      } else if (kind !== "subscription_url" && initialContent.trim()) {
        try {
          await importSource(created.id, initialContent.trim())
        } catch (err) {
          warning = t("Source created, but initial import failed: {message}", {
            message: err instanceof Error ? err.message : t("Import failed"),
          })
        }
      }
      reset()
      onCreated(warning)
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to create source"))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent>
        <form onSubmit={(event) => void handleSubmit(event)}>
          <DialogHeader>
            <DialogTitle>{t("New source")}</DialogTitle>
            <DialogDescription>
              {t("A source groups nodes from one subscription, file or manual import.")}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-5">
            <div className="space-y-2">
              <p className="text-xs font-medium text-muted-foreground">
                {t("Quick source profile")}
              </p>
              <div className="grid gap-2 sm:grid-cols-2">
                {SOURCE_PRESETS.map((preset) => {
                  const selected = presetId === preset.id
                  return (
                    <button
                      key={preset.id}
                      type="button"
                      onClick={() => applyPreset(preset)}
                      aria-pressed={selected}
                      className={cn(
                        "rounded-lg border p-2.5 text-left transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/50",
                        selected
                          ? "border-primary bg-primary/5"
                          : "border-border hover:bg-muted/50",
                      )}
                    >
                      <p className="text-xs font-semibold text-foreground">{t(preset.label)}</p>
                      <p className="mt-0.5 text-[11px] leading-snug text-muted-foreground">
                        {t(preset.description)}
                      </p>
                    </button>
                  )
                })}
              </div>
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Name")} htmlFor="source-name">
                <Input
                  id="source-name"
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                  placeholder={t("My airport subscription")}
                  autoFocus
                />
              </Field>
              <Field
                label={t("Node name prefix (optional)")}
                htmlFor="source-name-prefix"
                hint={t("Prepended to generated node display names; leave blank to use the source name. Use unique names below to disambiguate duplicates.")}
              >
                <Input
                  id="source-name-prefix"
                  value={namePrefix}
                  onChange={(event) => setNamePrefix(event.target.value)}
                  placeholder={t("e.g. KJK or ✈")}
                />
              </Field>
            </div>
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
              <Field label={t("Kind")} htmlFor="source-kind">
                <Select value={kind} onValueChange={(value) => setKind(value as SourceKind)}>
                  <SelectTrigger id="source-kind" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="manual">{t("Manual")}</SelectItem>
                    <SelectItem value="subscription_url">{t("Subscription URL")}</SelectItem>
                    <SelectItem value="file">{t("File")}</SelectItem>
                    <SelectItem value="api">{t("API")}</SelectItem>
                  </SelectContent>
                </Select>
              </Field>
              <Field label={t("Trust class")} htmlFor="source-trust">
                <Select
                  value={trustClass}
                  onValueChange={(value) => setTrustClass(value as TrustClass)}
                >
                  <SelectTrigger id="source-trust" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="T0">{t("T0 · Own infrastructure")}</SelectItem>
                    <SelectItem value="T1">{t("T1 · Paid subscription")}</SelectItem>
                    <SelectItem value="T2">{t("T2 · Trusted group")}</SelectItem>
                    <SelectItem value="T3">{t("T3 · Curated public")}</SelectItem>
                    <SelectItem value="T4">{t("T4 · Untrusted public")}</SelectItem>
                  </SelectContent>
                </Select>
              </Field>
              <Field label={t("Source category")} htmlFor="source-category">
                <Select
                  value={category}
                  onValueChange={(value) => setCategory(value as SourceCategory)}
                >
                  <SelectTrigger id="source-category" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="unclassified">{t("Unclassified")}</SelectItem>
                    <SelectItem value="paid_subscription">{t("Paid subscription")}</SelectItem>
                    <SelectItem value="public_free">{t("Public free")}</SelectItem>
                    <SelectItem value="wild">{t("Wild")}</SelectItem>
                    <SelectItem value="transparent">{t("Transparent")}</SelectItem>
                  </SelectContent>
                </Select>
              </Field>
              <Field label={t("Visibility")} htmlFor="source-visibility">
                <Select
                  value={visibility}
                  onValueChange={(value) => setVisibility(value as Visibility)}
                >
                  <SelectTrigger id="source-visibility" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="public">{t("public")}</SelectItem>
                    <SelectItem value="private">{t("private")}</SelectItem>
                  </SelectContent>
                </Select>
              </Field>
            </div>
            <p className="text-[11px] text-muted-foreground">
              {t("Share links only include public nodes. Private nodes stay visible to administrators only.")}
            </p>
            {kind === "subscription_url" ? (
              <Field label={t("Subscription URL")} htmlFor="source-url">
                <Input
                  id="source-url"
                  value={url}
                  onChange={(event) => setUrl(event.target.value)}
                  placeholder="https://provider.example/sub"
                  inputMode="url"
                />
              </Field>
            ) : null}
            <SourceOptionsFields
              draft={options}
              onChange={setOptions}
              showSchedule={kind === "subscription_url"}
              subscriptionUrl={kind === "subscription_url" ? url : undefined}
              existingGroups={existingGroups}
            />
            <ProbeBudgetField
              id="source-probe-budget"
              value={probeBudgetMb}
              valid={budget.valid}
              onChange={setProbeBudgetMb}
            />
            <div className="flex flex-wrap gap-x-6 gap-y-2">
              {kind === "subscription_url" ? (
                <label htmlFor="source-fetch-now" className="flex min-h-10 cursor-pointer items-center gap-2 text-sm">
                  <Checkbox
                    id="source-fetch-now"
                    checked={fetchNow}
                    onCheckedChange={(checked) => setFetchNow(checked === true)}
                  />
                  {t("Fetch immediately after creation")}
                </label>
              ) : null}
              <label htmlFor="source-no-speedtest" className="flex min-h-10 cursor-pointer items-center gap-2 text-sm">
                <Checkbox
                  id="source-no-speedtest"
                  checked={noSpeedtest}
                  onCheckedChange={(checked) => setNoSpeedtest(checked === true)}
                />
                {t("No speed test")}
              </label>
            </div>
            {kind === "subscription_url" ? (
              <p className="flex items-start gap-2 rounded-md bg-warn-soft px-3 py-2 text-xs text-status-warning">
                <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
                {t("URL sources can be refreshed from the source card. Fetching uses ETag/Last-Modified, SSRF protection and a 20 MB cap.")}
              </p>
            ) : (
              <Field label={t("Initial nodes to import (optional)")} htmlFor="source-initial-content">
                <Textarea
                  id="source-initial-content"
                  value={initialContent}
                  onChange={(event) => setInitialContent(event.target.value)}
                  placeholder="vless://... / Clash YAML / sing-box JSON / base64"
                  className="min-h-24 font-mono text-xs"
                  spellCheck={false}
                />
              </Field>
            )}
            {error ? (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            ) : null}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => handleOpenChange(false)}>
              {t("Cancel")}
            </Button>
            <Button
              type="submit"
              disabled={saving || !name.trim() || !budget.valid || (kind === "subscription_url" && !url.trim())}
              aria-busy={saving}
            >
              {saving ? <Loader2 className="size-4 animate-spin" /> : <Plus className="size-4" />}
              {t("Create source")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function EditSourceDialog({
  source,
  existingGroups,
  onClose,
  onSaved,
}: {
  source: Source | null
  existingGroups: string[]
  onClose: () => void
  onSaved: () => void
}) {
  const [name, setName] = useState(source?.name ?? "")
  const [kind, setKind] = useState<SourceKind>(source?.kind ?? "manual")
  const [namePrefix, setNamePrefix] = useState(source?.namePrefix ?? "")
  const [trustClass, setTrustClass] = useState<TrustClass>(source?.trustClass ?? "T2")
  const [category, setCategory] = useState<SourceCategory>(source?.category ?? "unclassified")
  const [visibility, setVisibility] = useState<Visibility>(
    source?.visibility === "public" ? "public" : "private",
  )
  const [url, setUrl] = useState(source?.url ?? "")
  const [options, setOptions] = useState<SourceOptionsDraft>(() =>
    createSourceOptionsDraft(source ?? {}),
  )
  const [enabled, setEnabled] = useState(source?.enabled ?? true)
  const [noSpeedtest, setNoSpeedtest] = useState(source?.noSpeedtest ?? false)
  const [probeBudgetMb, setProbeBudgetMb] = useState(formatProbeBudgetMb(source?.probeTrafficBudgetBytes))
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [backfillBusy, setBackfillBusy] = useState(false)
  const [backfillNotice, setBackfillNotice] = useState<string | null>(null)

  const budget = parseProbeBudgetBytes(probeBudgetMb)

  const handleBackfillCountry = async () => {
    if (!source || backfillBusy) return
    setBackfillBusy(true)
    setBackfillNotice(null)
    try {
      const result = await backfillSourceCountry(source.id)
      setBackfillNotice(t("Backfilled {count} nodes.", { count: result.updated }))
    } catch (err) {
      setBackfillNotice(err instanceof Error ? err.message : t("Backfill failed"))
    } finally {
      setBackfillBusy(false)
    }
  }

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (!source) return
    const interval = Number(options.refreshInterval)
    if (source.kind === "subscription_url") {
      if (!Number.isInteger(interval) || interval < 60 || interval > 2_592_000) {
        setError(t("Refresh interval must be between 60 and 2592000 seconds"))
        return
      }
      if (!url.trim()) {
        setError(t("Subscription URL is required"))
        return
      }
    }
    if (!budget.valid) {
      setError(t("Probe traffic budget must be 0 or greater"))
      return
    }
    setSaving(true)
    setError(null)
    try {
      await updateSource(source.id, {
        name: name.trim(),
        kind,
        namePrefix: namePrefix.trim(),
        visibility,
        trustClass,
        category,
        url: source.kind === "subscription_url" ? url.trim() : undefined,
        refreshIntervalSec: interval,
      refreshCron: options.refreshCron.trim(),
        scheduleEnabled: options.scheduleEnabled,
        userAgent: options.userAgent.trim(),
        headers: sourceHeadersObject(options.headers),
        note: options.note,
        nameFilter: options.nameFilter.trim(),
        nameExclude: options.nameExclude.trim(),
        protocolAllow: options.protocolAllow,
        protocolDeny: options.protocolDeny,
        logo: options.logo,
        groupName: options.groupName.trim(),
        parseUsage: options.parseUsage,
        insecureTls: options.insecureTls,
        recheckAfterRefresh: options.recheckAfterRefresh,
        autoCountry: options.autoCountry,
        nameReplacements: sourceNameReplacements(options.nameReplacements),
        uniqueNames: options.uniqueNames,
        proxyNodeId: options.useProxy ? options.proxyNodeId.trim() : "",
        enabled,
        noSpeedtest,
        probeTrafficBudgetBytes: budget.bytes,
      })
      onSaved()
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to update source"))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={Boolean(source)} onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent>
        <form onSubmit={(event) => void handleSubmit(event)}>
          <DialogHeader>
            <DialogTitle>{t("Edit source")}</DialogTitle>
            <DialogDescription>
              {t("Update the source configuration. You can switch the source kind.")}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-5">
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Name")} htmlFor="edit-source-name">
                <Input
                  id="edit-source-name"
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                  autoFocus
                />
              </Field>
              <Field
                label={t("Node name prefix (optional)")}
                htmlFor="edit-source-name-prefix"
                hint={t("Prepended to generated node display names; leave blank to use the source name. Use unique names below to disambiguate duplicates.")}
              >
                <Input
                  id="edit-source-name-prefix"
                  value={namePrefix}
                  onChange={(event) => setNamePrefix(event.target.value)}
                  placeholder={t("e.g. KJK or ✈")}
                />
              </Field>
            </div>
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
              <Field label={t("Kind")} htmlFor="edit-source-kind">
                <Select value={kind} onValueChange={(value) => setKind(value as SourceKind)}>
                  <SelectTrigger id="edit-source-kind" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="manual">{t("Manual")}</SelectItem>
                    <SelectItem value="subscription_url">{t("Subscription URL")}</SelectItem>
                    <SelectItem value="file">{t("File")}</SelectItem>
                    <SelectItem value="api">{t("API")}</SelectItem>
                  </SelectContent>
                </Select>
              </Field>
              <Field label={t("Trust class")} htmlFor="edit-source-trust">
                <Select
                  value={trustClass}
                  onValueChange={(value) => setTrustClass(value as TrustClass)}
                >
                  <SelectTrigger id="edit-source-trust" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="T0">{t("T0 · Own infrastructure")}</SelectItem>
                    <SelectItem value="T1">{t("T1 · Paid subscription")}</SelectItem>
                    <SelectItem value="T2">{t("T2 · Trusted group")}</SelectItem>
                    <SelectItem value="T3">{t("T3 · Curated public")}</SelectItem>
                    <SelectItem value="T4">{t("T4 · Untrusted public")}</SelectItem>
                  </SelectContent>
                </Select>
              </Field>
              <Field label={t("Source category")} htmlFor="edit-source-category">
                <Select
                  value={category}
                  onValueChange={(value) => setCategory(value as SourceCategory)}
                >
                  <SelectTrigger id="edit-source-category" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="unclassified">{t("Unclassified")}</SelectItem>
                    <SelectItem value="paid_subscription">{t("Paid subscription")}</SelectItem>
                    <SelectItem value="public_free">{t("Public free")}</SelectItem>
                    <SelectItem value="wild">{t("Wild")}</SelectItem>
                    <SelectItem value="transparent">{t("Transparent")}</SelectItem>
                  </SelectContent>
                </Select>
              </Field>
              <Field label={t("Visibility")} htmlFor="edit-source-visibility">
                <Select
                  value={visibility}
                  onValueChange={(value) => setVisibility(value as Visibility)}
                >
                  <SelectTrigger id="edit-source-visibility" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="public">{t("public")}</SelectItem>
                    <SelectItem value="private">{t("private")}</SelectItem>
                  </SelectContent>
                </Select>
              </Field>
            </div>
            <p className="text-[11px] text-muted-foreground">
              {t("Share links only include public nodes. Private nodes stay visible to administrators only.")}
            </p>
            {kind === "subscription_url" ? (
              <Field label={t("Subscription URL")} htmlFor="edit-source-url">
                <Input
                  id="edit-source-url"
                  value={url}
                  onChange={(event) => setUrl(event.target.value)}
                  inputMode="url"
                />
              </Field>
            ) : null}
            <SourceOptionsFields
              draft={options}
              onChange={setOptions}
              lastFetchAt={source?.lastFetchAt}
              showSchedule={kind === "subscription_url"}
              subscriptionUrl={kind === "subscription_url" ? url : undefined}
              existingGroups={existingGroups}
              onBackfillCountry={() => void handleBackfillCountry()}
              backfillBusy={backfillBusy}
              backfillNotice={backfillNotice}
            />
            <ProbeBudgetField
              id="edit-source-probe-budget"
              value={probeBudgetMb}
              valid={budget.valid}
              onChange={setProbeBudgetMb}
            />
            <div className="flex flex-wrap gap-x-6 gap-y-2">
              <label htmlFor="edit-source-enabled" className="flex min-h-11 cursor-pointer items-center gap-2 text-sm">
                <Checkbox
                  id="edit-source-enabled"
                  checked={enabled}
                  onCheckedChange={(checked) => setEnabled(checked === true)}
                />
                {t("Enabled")}
              </label>
              <label htmlFor="edit-source-no-speedtest" className="flex min-h-11 cursor-pointer items-center gap-2 text-sm">
                <Checkbox
                  id="edit-source-no-speedtest"
                  checked={noSpeedtest}
                  onCheckedChange={(checked) => setNoSpeedtest(checked === true)}
                />
                {t("No speed test")}
              </label>
            </div>
            <p className="text-xs text-muted-foreground">
              {t("Disabled sources are not refreshed and their nodes are hidden from node management.")}
            </p>
            {error ? (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            ) : null}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t("Cancel")}
            </Button>
            <Button type="submit" disabled={saving || !name.trim() || !budget.valid} aria-busy={saving}>
              {saving ? <Loader2 className="size-4 animate-spin" /> : <Pencil className="size-4" />}
              {t("Save changes")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function ImportDialog({
  source,
  onClose,
  onImported,
  onViewErrors,
}: {
  source: Source | null
  onClose: () => void
  onImported: () => void
  onViewErrors: (source: Source) => void
}) {
  const [content, setContent] = useState("")
  const [importing, setImporting] = useState(false)
  const [result, setResult] = useState<IngestResult | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setContent("")
      setResult(null)
      setError(null)
    })
    return () => {
      active = false
    }
  }, [source?.id])

  const handleImport = async () => {
    if (!source || !content.trim()) return
    setImporting(true)
    setError(null)
    setResult(null)
    try {
      const data = await importSource(source.id, content)
      setResult(data)
      onImported()
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Import failed"))
    } finally {
      setImporting(false)
    }
  }

  return (
    <Dialog open={Boolean(source)} onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("Import into {name}", { name: source?.name ?? "" })}</DialogTitle>
          <DialogDescription>
            {t("Paste share links, Clash YAML, sing-box JSON, a base64 list or SIP008.")}
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4 py-4">
          <div className="space-y-2">
            <label htmlFor="source-import-content" className="text-sm font-medium">
              {t("Share links / config")}
            </label>
            <Textarea
              id="source-import-content"
              value={content}
              onChange={(event) => setContent(event.target.value)}
              placeholder={t("vless://uuid@host:443?security=tls&type=ws#node\n...\n\nor a Clash config with proxies:")}
              className="min-h-56 font-mono text-xs"
              spellCheck={false}
              aria-describedby="source-import-help"
            />
            <p id="source-import-help" className="text-xs text-muted-foreground">
              {t("Accepts share links, Clash YAML, sing-box JSON, a base64 list or SIP008.")}
            </p>
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
            <span>{t("Private sources taint every imported node as private.")}</span>
            <span>{t("{count} chars", { count: content.length.toLocaleString() })}</span>
          </div>
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
          {result ? (
            <div className="rounded-lg border bg-muted/40 p-4" aria-live="polite">
              <div className="flex flex-wrap gap-4 text-sm">
                <span>
                  <span className="font-semibold tabular-nums">{result.nodes}</span> {t("nodes")}
                </span>
                <span>
                  <span className="font-semibold tabular-nums">{result.sightings}</span> {t("sightings")}
                </span>
                <span className={result.errors > 0 ? "text-status-warning" : ""}>
                  <span className="font-semibold tabular-nums">{result.errors}</span> {t("errors")}
                </span>
                <span className="text-muted-foreground">{t("format: {format}", { format: result.format })}</span>
              </div>
              {result.errors > 0 && source ? (
                <div className="mt-2 flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
                  <span>{t("Rejected entries are available in the ingest-errors API.")}</span>
                  <Button
                    type="button"
                    variant="outline"
                    size="xs"
                    onClick={() => onViewErrors(source)}
                  >
                    <AlertTriangle className="size-3.5" />
                    {t("View rejected entries")}
                  </Button>
                </div>
              ) : null}
            </div>
          ) : null}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t("Close")}
          </Button>
          <Button
            onClick={() => void handleImport()}
            disabled={importing || !content.trim()}
            aria-busy={importing}
          >
            {importing ? <Loader2 className="size-4 animate-spin" /> : <Upload className="size-4" />}
            {t("Import")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
