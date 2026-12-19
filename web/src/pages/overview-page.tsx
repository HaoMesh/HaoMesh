import { useCallback, useEffect, useMemo, useState } from "react"
import {
  Activity,
  AlertTriangle,
  ArrowRight,
  Boxes,
  CheckCircle2,
  Database,
  Globe2,
  MapPin,
  RefreshCw,
  Share2,
  ShieldCheck,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import {
  Card,
  CardContent,
} from "@/components/ui/card"
import { PageHeader } from "@/components/ui/page-header"
import { StatCard } from "@/components/ui/stat-card"
import { readCacheStale } from "@/lib/api/cache"
import { withTimeout } from "@/lib/async"
import { countryLabel } from "@/lib/node-format"
import { cn } from "@/lib/utils"
import { useI18n } from "@/lib/i18n"
import {
  getNodeFacets,
  listPoolOverview,
  getProbeOverview,
  listInspectionJobs,
  listInspectionSchedules,
  listPools,
  listShares,
  listSources,
  type InspectionJob,
  type InspectionSchedule,
  type NodeFacets,
  type Pool,
  type PoolRuntimeStatus,
  type PoolUsage,
  type ProbeOverview,
  type Share,
  type Source,
} from "@/lib/api"

function activityErrorMessage(reason: unknown) {
  return reason instanceof Error ? reason.message : String(reason)
}

function formatTraffic(bytes: number) {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B"
  const units = ["B", "KB", "MB", "GB", "TB"]
  let amount = bytes
  let index = 0
  while (amount >= 1024 && index < units.length - 1) {
    amount /= 1024
    index += 1
  }
  return `${amount.toFixed(index === 0 || amount >= 10 ? 0 : 1)} ${units[index]}`
}

export function OverviewPage() {
  const { t } = useI18n()
  // Paint the previous dashboard first, then revalidate. Every counter here is
  // a list the response cache already holds, so returning to the page shows the
  // last figures instead of a full skeleton.
  const [sources, setSources] = useState<Source[]>(
    () => readCacheStale<{ sources: Source[] }>("/api/v1/sources")?.sources ?? [],
  )
  const [overview, setOverview] = useState<ProbeOverview | null>(
    () => readCacheStale<ProbeOverview>("/api/v1/probes/overview") ?? null,
  )
  const [nodeFacets, setNodeFacets] = useState<NodeFacets | null>(
    () => readCacheStale<NodeFacets>("/api/v1/nodes/facets") ?? null,
  )
  const [pools, setPools] = useState<Pool[]>(
    () => readCacheStale<{ pools: Pool[] }>("/api/v1/pools")?.pools ?? [],
  )
  const [poolRuntime, setPoolRuntime] = useState<Record<string, PoolRuntimeStatus>>({})
  const [poolUsage, setPoolUsage] = useState<Record<string, PoolUsage>>({})
  const [shares, setShares] = useState<Share[]>(
    () => readCacheStale<{ shares: Share[] }>("/api/v1/shares")?.shares ?? [],
  )
  const [schedules, setSchedules] = useState<InspectionSchedule[]>([])
  const [jobs, setJobs] = useState<InspectionJob[] | null>(null)
  const [loading, setLoading] = useState(
    () => readCacheStale<{ sources: Source[] }>("/api/v1/sources") === undefined,
  )
  const [loadError, setLoadError] = useState<string | null>(null)
  const [nowMs, setNowMs] = useState(() => Date.now())

  const load = useCallback(async () => {
    setLoading(true)
    setLoadError(null)
    setNowMs(Date.now())
    const [
      sourcesRes,
      overviewRes,
      facetsRes,
      poolsRes,
      sharesRes,
      schedulesRes,
      jobsRes,
    ] = await Promise.allSettled([
      withTimeout(listSources(), 5_000, t("Request timed out")),
      withTimeout(getProbeOverview(), 5_000, t("Request timed out")),
      withTimeout(getNodeFacets(), 5_000, t("Request timed out")),
      withTimeout(listPools(), 5_000, t("Request timed out")),
      withTimeout(listShares(), 5_000, t("Request timed out")),
      withTimeout(listInspectionSchedules(), 5_000, t("Request timed out")),
      withTimeout(listInspectionJobs({ limit: 20 }), 5_000, t("Request timed out")),
    ] as const)

    if (sourcesRes.status === "fulfilled") setSources(sourcesRes.value.sources ?? [])
    if (overviewRes.status === "fulfilled") {
      setOverview(overviewRes.value)
    }
    if (facetsRes.status === "fulfilled") setNodeFacets(facetsRes.value)
    if (poolsRes.status === "fulfilled") {
      const loadedPools = poolsRes.value.pools ?? []
      setPools(loadedPools)
      // One overview call carries every pool's runtime and usage; the previous
      // loop issued two requests per pool.
      void withTimeout(listPoolOverview(), 6_000, t("Request timed out"))
        .then((overview) => {
          const nextRt: Record<string, PoolRuntimeStatus> = {}
          const nextUs: Record<string, PoolUsage> = {}
          for (const pool of loadedPools) {
            const entry = overview.pools?.[pool.id]
            if (entry?.runtime) nextRt[pool.id] = entry.runtime
            if (entry?.usage) nextUs[pool.id] = entry.usage
          }
          setPoolRuntime(nextRt)
          setPoolUsage(nextUs)
        })
        .catch(() => {
          setPoolRuntime({})
          setPoolUsage({})
        })
    }
    if (sharesRes.status === "fulfilled") setShares(sharesRes.value.shares ?? [])
    if (schedulesRes.status === "fulfilled") setSchedules(schedulesRes.value.schedules ?? [])
    if (jobsRes.status === "fulfilled") {
      setJobs(jobsRes.value.jobs ?? [])
    } else {
      setJobs(null)
    }

    const pageFailure = [
      sourcesRes,
      overviewRes,
      poolsRes,
      sharesRes,
      schedulesRes,
    ].find((result) => result.status === "rejected")
    if (pageFailure && pageFailure.status === "rejected") {
      setLoadError(activityErrorMessage(pageFailure.reason))
    }
    setLoading(false)
  }, [t])

  useEffect(() => {
    queueMicrotask(() => void load())
  }, [load])

  const stats = useMemo(() => {
    const failingSources = sources.filter(
      (source) => Boolean(source.lastError) || source.healthState === "couldNotFetch",
    ).length
    const freeSources = sources.filter(
      (source) =>
        source.category === "public_free" ||
        source.category === "wild" ||
        source.category === "transparent",
    ).length
    const paidSources = sources.length - freeSources
    const activeShares = shares.filter((share) => {
      if (share.revokedAt) return false
      if (!share.expiresAt) return true
      return new Date(share.expiresAt).getTime() > nowMs
    }).length
    const expiringShares = shares.filter((share) => {
      if (share.revokedAt || !share.expiresAt) return false
      const msLeft = new Date(share.expiresAt).getTime() - nowMs
      return msLeft > 0 && msLeft <= 7 * 24 * 60 * 60 * 1000
    }).length
    const enabledPools = pools.filter((pool) => pool.enabled).length
    const activeGateways = pools.filter((pool) => poolRuntime[pool.id]?.status === "active").length
    const errorGateways = pools.filter((pool) => poolRuntime[pool.id]?.status === "error").length
    const totalGatewayBytes = Object.values(poolUsage).reduce(
      (sum, item) => sum + (item.totalBytes ?? 0),
      0,
    )
    const enabledPlans = schedules.filter((schedule) => schedule.enabled).length
    const activeInspections = (jobs ?? []).filter(
      (job) => job.status === "running" || job.status === "queued",
    ).length
    return {
      nodes: overview?.summary.nodes ?? 0,
      scheduled: overview?.summary.scheduled ?? 0,
      due: overview?.summary.due ?? 0,
      probes24h: overview?.summary.probes24h ?? 0,
      successRate: overview?.summary.successRate24h ?? 0,
      p95: overview?.summary.p95LatencyMs ?? 0,
      sourceTotal: sources.length,
      paidSources,
      freeSources,
      failingSources,
      poolTotal: pools.length,
      enabledPools,
      activeGateways,
      errorGateways,
      totalGatewayBytes,
      shareTotal: shares.length,
      activeShares,
      expiringShares,
      planTotal: schedules.length,
      enabledPlans,
      activeInspections,
    }
  }, [jobs, nowMs, overview, schedules, pools, poolRuntime, poolUsage, shares, sources])

  const reachabilityCounts = useMemo(() => {
    const map = new Map<string, number>()
    for (const item of nodeFacets?.reachability ?? []) {
      map.set(item.value, item.count)
    }
    return map
  }, [nodeFacets])
  const assetPartition = useMemo(() => {
    let mainstream = 0
    let free = 0
    let transparent = 0
    for (const item of nodeFacets?.sourceCategory ?? []) {
      if (item.value === "public_free" || item.value === "wild") {
        free += item.count
      } else if (item.value === "transparent") {
        transparent += item.count
      } else {
        mainstream += item.count
      }
    }
    return { mainstream, free, transparent }
  }, [nodeFacets])
  const mapAudit = useMemo(() => {
    const regionEntries = (nodeFacets?.country ?? [])
      .filter((item) => item.value.trim() && item.count > 0)
      .sort((a, b) => b.count - a.count || a.value.localeCompare(b.value))
    const located = regionEntries.reduce((sum, item) => sum + item.count, 0)
    const total = overview?.summary.nodes ?? stats.nodes
    return {
      located,
      regions: regionEntries.length,
      unlocated: Math.max(0, total - located),
      top: regionEntries[0],
      reachable: reachabilityCounts.get("ok") ?? 0,
      percent: total > 0 ? Math.round((located / total) * 100) : 0,
    }
  }, [nodeFacets, overview, reachabilityCounts, stats.nodes])

  const attentionItems = useMemo(() => {
    const items: Array<{
      key: string
      tone: "danger" | "warning" | "info"
      label: string
      href: string
    }> = []
    if (stats.failingSources > 0) {
      items.push({
        key: "failing-sources",
        tone: "danger",
        label: t("{count} source sync failures", { count: stats.failingSources }),
        href: "#sources?status=errors",
      })
    }
    if (stats.errorGateways > 0) {
      items.push({
        key: "error-gateways",
        tone: "danger",
        label: t("{count} gateway errors", { count: stats.errorGateways }),
        href: "#delivery?tab=pools",
      })
    }
    if (stats.expiringShares > 0) {
      items.push({
        key: "expiring-shares",
        tone: "warning",
        label: t("{count} shares expiring within 7d", { count: stats.expiringShares }),
        href: "#shares?status=expiring",
      })
    }
    if (stats.due > 0) {
      items.push({
        key: "due-probes",
        tone: "warning",
        label: t("{count} nodes due for probe", { count: stats.due }),
        href: "#detection?dtab=tasks",
      })
    }
    if (stats.activeInspections > 0) {
      items.push({
        key: "active-inspections",
        tone: "info",
        label: t("{count} inspection batches active", { count: stats.activeInspections }),
        href: "#detection-logs",
      })
    }
    return items
  }, [stats, t])

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("Dashboard")}
        description={t("Mainstream vs. free pool health, actionable issues, and control-plane activity.")}
        actions={
          <Button variant="outline" size="sm" onClick={() => void load()} disabled={loading} aria-busy={loading}>
            <RefreshCw className={cn("size-4", loading && "animate-spin")} />
            {t("Refresh")}
          </Button>
        }
      />

      {loadError ? (
        <Card role="alert" className="border-destructive/30 bg-destructive/5">
          <CardContent className="flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex items-start gap-3">
              <AlertTriangle className="mt-0.5 size-5 text-destructive" />
              <div>
                <p className="font-medium">{t("Could not load")}</p>
                <p className="text-sm text-muted-foreground">{loadError}</p>
              </div>
            </div>
            <Button variant="outline" onClick={() => void load()}>
              {t("Retry")}
            </Button>
          </CardContent>
        </Card>
      ) : null}

      {/* Attention & System Health Strip */}
      {!loadError && (!loading || overview) ? (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-hairline bg-surface px-3.5 py-2.5 text-xs">
          <div className="flex flex-wrap items-center gap-2">
            {attentionItems.length === 0 ? (
              <span className="inline-flex items-center gap-1.5 font-medium text-status-success">
                <CheckCircle2 className="size-4 shrink-0" aria-hidden="true" />
                <span>{t("All control-plane systems healthy")}</span>
              </span>
            ) : (
              <>
                <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
                  <AlertTriangle className="size-3.5 text-status-warning" aria-hidden="true" />
                  <span>{t("Attention needed")}</span>
                </span>
                {attentionItems.map((item) => (
                  <a
                    key={item.key}
                    href={item.href}
                    className={cn(
                      "inline-flex items-center gap-1.5 rounded-[4px] border px-2 py-0.5 font-medium t-color hover:bg-hover",
                      item.tone === "danger"
                        ? "border-[var(--red-border)] bg-surface text-status-danger"
                        : item.tone === "warning"
                          ? "border-[var(--amber-border)] bg-surface text-status-warning"
                          : "border-hairline bg-surface text-fg",
                    )}
                  >
                    <span
                      className={cn(
                        "size-1.5 rounded-full",
                        item.tone === "danger"
                          ? "bg-status-danger"
                          : item.tone === "warning"
                            ? "bg-status-warning"
                            : "bg-primary",
                      )}
                      aria-hidden="true"
                    />
                    <span>{item.label}</span>
                  </a>
                ))}
              </>
            )}
          </div>
          <div className="flex items-center gap-3 text-muted-foreground">
            <a href="#detection?dtab=tasks" className="hover:text-foreground hover:underline">
              {t("Run node inspection")}
            </a>
            <a href="#delivery?tab=shares" className="hover:text-foreground hover:underline">
              {t("Manage shares")}
            </a>
          </div>
        </div>
      ) : null}

      {/* 4-Stage End-to-End Control Plane Pipeline */}
      <div className="grid grid-cols-1 divide-y divide-hairline overflow-hidden rounded-lg border border-hairline bg-surface sm:grid-cols-2 sm:divide-x xl:grid-cols-4 xl:divide-x xl:divide-y-0">
        <a
          href="#sources"
          className="group flex flex-col justify-between p-4 t-color hover:bg-hover/40"
        >
          <div className="flex items-center justify-between gap-2">
            <span className="inline-flex items-center gap-2 text-xs font-medium text-muted-foreground">
              <span className="grid size-6 place-items-center rounded-md bg-inset text-fg-secondary">
                <Database className="size-3.5" aria-hidden="true" />
              </span>
              {t("1 · Sources")}
            </span>
            <span
              className={cn(
                "size-2 rounded-full",
                stats.failingSources > 0 ? "bg-status-danger" : "bg-status-success",
              )}
              aria-hidden="true"
            />
          </div>
          <div className="mt-3 flex items-baseline justify-between gap-2">
            <span className="text-2xl font-semibold tabular-nums text-foreground">
              {stats.sourceTotal.toLocaleString()}
            </span>
            <span className="text-xs text-muted-foreground">
              {t("{paid} paid · {free} free", {
                paid: stats.paidSources,
                free: stats.freeSources,
              })}
            </span>
          </div>
          <p className="mt-1.5 truncate text-xs text-muted-foreground">
            {stats.failingSources > 0
              ? t("{count} recent fetch failures", { count: stats.failingSources })
              : t("All feeds syncing cleanly")}
          </p>
        </a>

        <a
          href="#nodes"
          className="group flex flex-col justify-between p-4 t-color hover:bg-hover/40"
        >
          <div className="flex items-center justify-between gap-2">
            <span className="inline-flex items-center gap-2 text-xs font-medium text-muted-foreground">
              <span className="grid size-6 place-items-center rounded-md bg-inset text-fg-secondary">
                <Boxes className="size-3.5" aria-hidden="true" />
              </span>
              {t("2 · Node catalog")}
            </span>
            <ArrowRight className="size-3.5 text-muted-foreground group-hover:text-fg" aria-hidden="true" />
          </div>
          <div className="mt-3 flex items-baseline justify-between gap-2">
            <span className="text-2xl font-semibold tabular-nums text-foreground">
              {stats.nodes.toLocaleString()}
            </span>
            <span className="text-xs text-muted-foreground">
              {t("{main} stable · {free} free · {transparent} transparent", {
                main: assetPartition.mainstream.toLocaleString(),
                free: assetPartition.free.toLocaleString(),
                transparent: assetPartition.transparent.toLocaleString(),
              })}
            </span>
          </div>
          <p className="mt-1.5 truncate text-xs text-muted-foreground">
            {t("{reachable} reachable · {due} due", {
              reachable: (reachabilityCounts.get("ok") ?? 0).toLocaleString(),
              due: stats.due.toLocaleString(),
            })}
          </p>
        </a>

        <a
          href="#detection?dtab=tasks"
          className="group flex flex-col justify-between p-4 t-color hover:bg-hover/40"
        >
          <div className="flex items-center justify-between gap-2">
            <span className="inline-flex items-center gap-2 text-xs font-medium text-muted-foreground">
              <span className="grid size-6 place-items-center rounded-md bg-inset text-fg-secondary">
                <ShieldCheck className="size-3.5" aria-hidden="true" />
              </span>
              {t("3 · Detection")}
            </span>
            <span
              className={cn(
                "size-2 rounded-full",
                stats.activeInspections > 0
                  ? "bg-primary"
                  : stats.probes24h > 0
                    ? "bg-status-success"
                    : "bg-muted-foreground/40",
              )}
              aria-hidden="true"
            />
          </div>
          <div className="mt-3 flex items-baseline justify-between gap-2">
            <span className="text-2xl font-semibold tabular-nums text-foreground">
              {stats.probes24h > 0 ? `${Math.round(stats.successRate * 100)}%` : `${stats.enabledPlans}`}
            </span>
            <span className="text-xs text-muted-foreground">
              {stats.probes24h > 0
                ? t("p95 {ms} ms", { ms: stats.p95.toFixed(0) })
                : t("unlock plans")}
            </span>
          </div>
          <p className="mt-1.5 truncate text-xs text-muted-foreground">
            {t("{probes} probes/24h · {plans} unlock plans", {
              probes: stats.probes24h.toLocaleString(),
              plans: stats.enabledPlans,
            })}
          </p>
        </a>

        <a
          href="#pools"
          className="group flex flex-col justify-between p-4 t-color hover:bg-hover/40"
        >
          <div className="flex items-center justify-between gap-2">
            <span className="inline-flex items-center gap-2 text-xs font-medium text-muted-foreground">
              <span className="grid size-6 place-items-center rounded-md bg-inset text-fg-secondary">
                <Share2 className="size-3.5" aria-hidden="true" />
              </span>
              {t("4 · Delivery & gateway")}
            </span>
            <span
              className={cn(
                "size-2 rounded-full",
                stats.errorGateways > 0
                  ? "bg-status-danger"
                  : stats.activeGateways > 0
                    ? "bg-status-success"
                    : "bg-muted-foreground/40",
              )}
              aria-hidden="true"
            />
          </div>
          <div className="mt-3 flex items-baseline justify-between gap-2">
            <span className="text-2xl font-semibold tabular-nums text-foreground">
              {stats.activeShares + stats.activeGateways}
            </span>
            <span className="text-xs text-muted-foreground">
              {t("{gateways} gateways · {shares} shares", {
                gateways: stats.activeGateways,
                shares: stats.activeShares,
              })}
            </span>
          </div>
          <p className="mt-1.5 truncate text-xs text-muted-foreground">
            {stats.poolTotal > 0
              ? t("{traffic} today · {pools} pools", {
                  traffic: formatTraffic(stats.totalGatewayBytes),
                  pools: stats.poolTotal,
                })
              : t("{active} of {total} shares active", {
                  active: stats.activeShares,
                  total: stats.shareTotal,
                })}
          </p>
        </a>
      </div>

      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard
          icon={Globe2}
          label={t("Regions covered")}
          value={mapAudit.regions}
          hint={
            mapAudit.top
              ? t("Top region: {country} · {count} nodes", {
                  country: countryLabel(mapAudit.top.value.toUpperCase()),
                  count: mapAudit.top.count,
                })
              : t("No node region located yet")
          }
          href="#node-map"
          compact
        />
        <StatCard
          icon={MapPin}
          label={t("Located nodes")}
          value={mapAudit.located}
          hint={t("{percent}% of node catalog", { percent: mapAudit.percent })}
          href="#node-map"
          compact
        />
        <StatCard
          icon={MapPin}
          label={t("Unlocated nodes")}
          value={mapAudit.unlocated}
          hint={t("Missing country telemetry")}
          href="#node-map"
          compact
        />
        <StatCard
          icon={Activity}
          label={t("Reachable nodes")}
          value={mapAudit.reachable}
          hint={t("Succeeded on the last probe")}
          href="#node-map"
          compact
        />
      </div>
    </div>
  )
}
