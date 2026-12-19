import { useCallback, useEffect, useMemo, useState } from "react"
import { Activity, AlertTriangle, Globe2, MapPin, RefreshCw } from "lucide-react"

import { NodeGlobeCard } from "@/components/node-globe-card"
import { Button } from "@/components/ui/button"
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card"
import { PageHeader } from "@/components/ui/page-header"
import { StatCard } from "@/components/ui/stat-card"
import { readCacheStale } from "@/lib/api/cache"
import { withTimeout } from "@/lib/async"
import { useI18n } from "@/lib/i18n"
import { countryLabel } from "@/lib/node-format"
import {
  getNodeFacets,
  getProbeOverview,
  type NodeFacets,
  type ProbeOverview,
} from "@/lib/api"

function sumCounts(items: Array<{ value: string; count: number }> | undefined) {
  return (items ?? []).reduce((sum, item) => sum + (item.value.trim() ? item.count : 0), 0)
}

export function NodeMapPage() {
  const { t } = useI18n()
  const [facets, setFacets] = useState<NodeFacets | null>(
    () => readCacheStale<NodeFacets>("/api/v1/nodes/facets") ?? null,
  )
  const [overview, setOverview] = useState<ProbeOverview | null>(
    () => readCacheStale<ProbeOverview>("/api/v1/probes/overview") ?? null,
  )
  const [loading, setLoading] = useState(() => readCacheStale<NodeFacets>("/api/v1/nodes/facets") === undefined)
  const [error, setError] = useState<string | null>(null)
  const [{ refreshedAt, nowMs }, setClock] = useState(() => ({ refreshedAt: 0, nowMs: Date.now() }))

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    const [facetsRes, overviewRes] = await Promise.allSettled([
      withTimeout(getNodeFacets(), 5_000, t("Request timed out")),
      withTimeout(getProbeOverview(), 5_000, t("Request timed out")),
    ])
    if (facetsRes.status === "fulfilled") setFacets(facetsRes.value)
    if (overviewRes.status === "fulfilled") setOverview(overviewRes.value)
    const failed = facetsRes.status === "rejected" ? facetsRes : overviewRes.status === "rejected" ? overviewRes : null
    if (failed) {
      setError(failed.reason instanceof Error ? failed.reason.message : String(failed.reason))
    }
    setClock({ refreshedAt: Date.now(), nowMs: Date.now() })
    setLoading(false)
  }, [t])

  useEffect(() => {
    queueMicrotask(() => void load())
  }, [load])

  useEffect(() => {
    if (!refreshedAt) return
    const timer = window.setInterval(() => setClock((current) => ({ ...current, nowMs: Date.now() })), 30_000)
    return () => window.clearInterval(timer)
  }, [refreshedAt])

  const countries = useMemo(() => facets?.country ?? [], [facets])
  const located = useMemo(() => sumCounts(facets?.country), [facets])
  const totalNodes = overview?.summary.nodes ?? located
  const unlocated = Math.max(0, totalNodes - located)
  const regions = useMemo(
    () => countries.filter((item) => item.value.trim() && item.count > 0).length,
    [countries],
  )
  const reachable = useMemo(
    () => (facets?.reachability ?? []).find((item) => item.value === "ok")?.count ?? 0,
    [facets],
  )
  const topRegions = useMemo(
    () =>
      [...countries]
        .filter((item) => item.value.trim() && item.count > 0)
        .sort((a, b) => b.count - a.count || a.value.localeCompare(b.value))
        .slice(0, 8),
    [countries],
  )
  const protocols = useMemo(
    () =>
      [...(facets?.protocol ?? [])]
        .filter((item) => item.count > 0)
        .sort((a, b) => b.count - a.count || a.value.localeCompare(b.value))
        .slice(0, 8),
    [facets],
  )
  const maxRegion = topRegions[0]?.count ?? 1
  const maxProtocol = protocols[0]?.count ?? 1
  const percentLocated = totalNodes > 0 ? Math.round((located / totalNodes) * 100) : 0

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("Node map")}
        description={t("Explore where nodes are located across the globe. Drag to rotate, scroll to zoom, hover a country for its node count.")}
        actions={
          <div className="flex items-center gap-2">
            {refreshedAt > 0 ? (
              <span className="hidden text-[11px] text-muted-foreground sm:inline" data-now={nowMs}>
                {nowMs - refreshedAt < 60_000
                  ? t("Updated just now")
                  : t("Updated {minutes} min ago", { minutes: Math.floor((nowMs - refreshedAt) / 60_000) })}
              </span>
            ) : null}
            <Button variant="outline" size="sm" onClick={() => void load()} disabled={loading} aria-busy={loading}>
              <RefreshCw className={loading ? "size-4 animate-spin" : "size-4"} />
              {t("Refresh")}
            </Button>
          </div>
        }
      />

      {error ? (
        <Card role="alert" className="border-destructive/30 bg-destructive/5">
          <CardContent className="flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex items-start gap-3">
              <AlertTriangle className="mt-0.5 size-5 text-destructive" />
              <div>
                <p className="font-medium">{t("Could not load")}</p>
                <p className="text-sm text-muted-foreground">{error}</p>
              </div>
            </div>
            <Button variant="outline" onClick={() => void load()}>
              {t("Retry")}
            </Button>
          </CardContent>
        </Card>
      ) : null}

      <NodeGlobeCard large countries={countries} totalNodes={totalNodes} />

      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard
          icon={Globe2}
          label={t("Regions covered")}
          value={regions}
          hint={
            topRegions[0]
              ? t("Top region: {country} · {count} nodes", {
                  country: countryLabel(topRegions[0].value.toUpperCase()),
                  count: topRegions[0].count,
                })
              : t("No node region located yet")
          }
          compact
        />
        <StatCard
          icon={MapPin}
          label={t("Located nodes")}
          value={located}
          hint={t("{percent}% of node catalog", { percent: percentLocated })}
          compact
        />
        <StatCard
          icon={MapPin}
          label={t("Unlocated nodes")}
          value={unlocated}
          hint={t("Missing country telemetry")}
          compact
        />
        <StatCard
          icon={Activity}
          label={t("Reachable nodes")}
          value={reachable}
          hint={t("Succeeded on the last probe")}
          compact
        />
      </div>

      <div className="grid gap-4 xl:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("Top regions")}</CardTitle>
            <CardDescription>{t("Node countries sorted by node count")}</CardDescription>
          </CardHeader>
          <CardContent className="space-y-2.5">
            {topRegions.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t("No node region located yet")}</p>
            ) : (
              topRegions.map((item) => {
                const code = item.value.toUpperCase()
                const width = Math.max(2, Math.round((item.count / maxRegion) * 100))
                return (
                  <div key={item.value} className="space-y-1">
                    <div className="flex items-center justify-between gap-2 text-xs">
                      <span className="truncate font-medium text-foreground">{countryLabel(code)}</span>
                      <span className="font-mono tabular-nums text-muted-foreground">{item.count}</span>
                    </div>
                    <div className="h-1.5 overflow-hidden rounded-full bg-inset">
                      <div className="h-full rounded-full bg-accent-link" style={{ width: `${width}%` }} />
                    </div>
                  </div>
                )
              })
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("Protocol mix")}</CardTitle>
            <CardDescription>{t("Nodes grouped by proxy protocol")}</CardDescription>
          </CardHeader>
          <CardContent className="space-y-2.5">
            {protocols.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t("No nodes yet")}</p>
            ) : (
              protocols.map((item) => {
                const width = Math.max(2, Math.round((item.count / maxProtocol) * 100))
                return (
                  <div key={item.value} className="space-y-1">
                    <div className="flex items-center justify-between gap-2 text-xs">
                      <span className="truncate font-medium text-foreground">{item.value.toUpperCase()}</span>
                      <span className="font-mono tabular-nums text-muted-foreground">{item.count}</span>
                    </div>
                    <div className="h-1.5 overflow-hidden rounded-full bg-inset">
                      <div className="h-full rounded-full bg-[var(--green-9)]" style={{ width: `${width}%` }} />
                    </div>
                  </div>
                )
              })
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  )
}