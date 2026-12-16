import { useEffect, useMemo, useState } from "react"
import { Activity, Gauge } from "lucide-react"

import { Skeleton } from "@/components/ui/skeleton"
import { listNodeProbes, type ProbeResult, type ProxyNode } from "@/lib/api"
import { useI18n } from "@/lib/i18n"
import { formatLatency, formatRelativeTime, formatSpeed } from "@/lib/node-format"
import { cn } from "@/lib/utils"

function latencyGrade(ms?: number | null, lastOk?: boolean | null) {
  if (lastOk === false) {
    return {
      label: "Unreachable",
      barClass: "bg-status-danger",
      textClass: "text-status-danger",
      badgeClass: "border-status-danger/30 bg-status-danger/10 text-status-danger",
      fillPct: 12,
    }
  }
  if (ms == null || !Number.isFinite(ms) || ms <= 0) {
    return {
      label: "Not measured",
      barClass: "bg-muted-foreground/30",
      textClass: "text-muted-foreground",
      badgeClass: "border-border bg-muted/50 text-muted-foreground",
      fillPct: 0,
    }
  }
  if (ms < 100) {
    return {
      label: "Ultra fast",
      barClass: "bg-status-success",
      textClass: "text-status-success",
      badgeClass: "border-status-success/30 bg-status-success/10 text-status-success",
      fillPct: 95,
    }
  }
  if (ms < 220) {
    return {
      label: "Fast",
      barClass: "bg-primary",
      textClass: "text-primary",
      badgeClass: "border-primary/30 bg-primary/10 text-primary",
      fillPct: 76,
    }
  }
  if (ms < 450) {
    return {
      label: "Moderate",
      barClass: "bg-status-warning",
      textClass: "text-status-warning",
      badgeClass: "border-status-warning/30 bg-status-warning/10 text-status-warning",
      fillPct: 48,
    }
  }
  return {
    label: "Slow",
    barClass: "bg-status-danger",
    textClass: "text-status-danger",
    badgeClass: "border-status-danger/30 bg-status-danger/10 text-status-danger",
    fillPct: 24,
  }
}

export function LatencyQualityBar({
  latencyMs,
  lastProbeOk,
  className,
}: {
  latencyMs?: number | null
  lastProbeOk?: boolean | null
  className?: string
}) {
  const { t } = useI18n()
  const grade = latencyGrade(latencyMs, lastProbeOk)
  return (
    <div
      className={cn("h-1 w-full overflow-hidden rounded-full bg-muted", className)}
      role="img"
      aria-label={t("Latency quality: {grade}", { grade: t(grade.label) })}
    >
      <div
        className={cn("h-full rounded-full", grade.barClass)}
        style={{ width: `${grade.fillPct}%` }}
      />
    </div>
  )
}

function percentile(sorted: number[], p: number): number | null {
  if (sorted.length === 0) return null
  const idx = Math.min(sorted.length - 1, Math.max(0, Math.ceil((p / 100) * sorted.length) - 1))
  return sorted[idx]
}

export function LatencySparklineCard({ node }: { node: ProxyNode }) {
  const { lang, t } = useI18n()
  const [probes, setProbes] = useState<ProbeResult[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [hoveredIdx, setHoveredIdx] = useState<number | null>(null)
  const relativeFormatter = useMemo(
    () =>
      new Intl.RelativeTimeFormat(lang === "zh" ? "zh-CN" : "en", {
        numeric: "auto",
      }),
    [lang],
  )

  useEffect(() => {
    let active = true
    listNodeProbes(node.id, 24)
      .then((data) => {
        if (!active) return
        setProbes(data.probes ?? [])
        setError(null)
      })
      .catch((err: unknown) => {
        if (!active) return
        setError(err instanceof Error ? err.message : t("Failed to load probe history"))
      })
      .finally(() => {
        if (active) setLoading(false)
      })
    return () => {
      active = false
    }
  }, [node.id, t])

  // Oldest -> newest for left-to-right timeline plotting.
  const series = useMemo(() => [...probes].reverse(), [probes])

  const summary = useMemo(() => {
    const okProbes = series.filter((item) => item.ok)
    const latencies = okProbes
      .map((item) => item.latencyMs)
      .filter((ms): ms is number => typeof ms === "number" && Number.isFinite(ms) && ms > 0)
      .sort((a, b) => a - b)
    const speeds = okProbes
      .map((item) => item.throughputBps)
      .filter((bps): bps is number => typeof bps === "number" && Number.isFinite(bps) && bps > 0)
    return {
      total: series.length,
      okCount: okProbes.length,
      passRate: series.length > 0 ? Math.round((okProbes.length / series.length) * 100) : null,
      p50: percentile(latencies, 50),
      p95: percentile(latencies, 95),
      peakBps: speeds.length > 0 ? Math.max(...speeds) : null,
      maxMs: latencies.length > 0 ? Math.max(100, ...latencies) : 500,
    }
  }, [series])

  const grade = latencyGrade(node.latencyMs ?? summary.p50, node.lastProbeOk)

  const chart = useMemo(() => {
    const width = 320
    const height = 74
    const padX = 10
    const padY = 10
    const usableW = width - padX * 2
    const usableH = height - padY * 2
    const count = series.length
    const points = series.map((probe, idx) => {
      const x =
        count <= 1
          ? width / 2
          : padX + (idx / (count - 1)) * usableW
      const ms = probe.ok && typeof probe.latencyMs === "number" && probe.latencyMs > 0
        ? probe.latencyMs
        : null
      const y =
        ms != null
          ? padY + usableH - Math.min(1, ms / summary.maxMs) * usableH
          : height - padY
      return { idx, x: Math.round(x * 10) / 10, y: Math.round(y * 10) / 10, ms, probe }
    })

    const okPoints = points.filter((p) => p.ms != null)
    const linePath =
      okPoints.length > 1
        ? okPoints.map((p, i) => `${i === 0 ? "M" : "L"} ${p.x} ${p.y}`).join(" ")
        : ""
    const areaPath =
      okPoints.length > 1
        ? `${linePath} L ${okPoints[okPoints.length - 1].x} ${height - padY} L ${okPoints[0].x} ${height - padY} Z`
        : ""

    return { width, height, padY, points, linePath, areaPath }
  }, [series, summary.maxMs])

  const inspectedPoint =
    hoveredIdx != null ? chart.points[hoveredIdx] ?? null : chart.points[chart.points.length - 1] ?? null

  return (
    <section className="rounded-lg border border-border bg-muted/20 p-3 space-y-2.5">
      <div className="flex items-center justify-between gap-2">
        <h3 className="flex items-center gap-1.5 text-sm font-semibold">
          <Activity className="size-4 text-primary" aria-hidden="true" />
          <span>{t("Latency & stability")}</span>
        </h3>
        <span
          className={cn(
            "inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-medium",
            grade.badgeClass,
          )}
        >
          <Gauge className="size-3" aria-hidden="true" />
          <span>{t(grade.label)}</span>
        </span>
      </div>

      <LatencyQualityBar latencyMs={node.latencyMs ?? summary.p50} lastProbeOk={node.lastProbeOk} />

      {loading ? (
        <div className="space-y-2" aria-busy="true">
          <Skeleton className="h-[74px] w-full rounded-md" />
          <div className="grid grid-cols-4 gap-1.5">
            {Array.from({ length: 4 }).map((_, i) => (
              <Skeleton key={i} className="h-10 w-full rounded-md" />
            ))}
          </div>
        </div>
      ) : error ? (
        <p className="text-xs text-destructive">{error}</p>
      ) : series.length === 0 ? (
        <p className="rounded-md border border-hairline bg-card/60 px-3 py-4 text-center text-xs text-muted-foreground">
          {t("No probe history recorded yet. Run a probe or inspection to plot latency trends.")}
        </p>
      ) : (
        <>
          <div className="rounded-md border border-border bg-card p-2">
            <svg
              viewBox={`0 0 ${chart.width} ${chart.height}`}
              className="h-[74px] w-full overflow-visible"
              role="img"
              aria-label={t("Latency sparkline across the last {count} probes", {
                count: series.length,
              })}
            >
              {/* Baseline & midpoint guides */}
              <line
                x1="8"
                y1={chart.height - chart.padY}
                x2={chart.width - 8}
                y2={chart.height - chart.padY}
                className="stroke-border"
                strokeWidth="0.75"
              />
              <line
                x1="8"
                y1={chart.height / 2}
                x2={chart.width - 8}
                y2={chart.height / 2}
                className="stroke-border/60"
                strokeWidth="0.75"
                strokeDasharray="2 3"
              />

              {chart.areaPath ? (
                <path d={chart.areaPath} className="fill-primary/10" />
              ) : null}
              {chart.linePath ? (
                <path
                  d={chart.linePath}
                  fill="none"
                  className="stroke-primary"
                  strokeWidth="1.75"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              ) : null}

              {chart.points.map((pt) => {
                const isActive = hoveredIdx === pt.idx
                const dotColor = !pt.probe.ok
                  ? "fill-status-danger stroke-card"
                  : pt.ms != null && pt.ms < 120
                    ? "fill-status-success stroke-card"
                    : pt.ms != null && pt.ms < 300
                      ? "fill-primary stroke-card"
                      : "fill-status-warning stroke-card"
                return (
                  <g
                    key={pt.probe.id}
                    onMouseEnter={() => setHoveredIdx(pt.idx)}
                    onMouseLeave={() => setHoveredIdx(null)}
                    className="cursor-pointer"
                  >
                    <circle cx={pt.x} cy={pt.y} r="7" className="fill-transparent" />
                    <circle
                      cx={pt.x}
                      cy={pt.y}
                      r={isActive ? 4.2 : 2.7}
                      className={cn(dotColor)}
                      strokeWidth="1.2"
                    />
                  </g>
                )
              })}
            </svg>

            {/* Uptime Kuma-style Heartbeat Blocks linked to sparkline hover */}
            <div className="mt-2 flex items-center gap-1" aria-label={t("Probe heartbeat strip")}>
              {chart.points.map((pt) => {
                const isActive = hoveredIdx === pt.idx
                const pillClass = !pt.probe.ok
                  ? "bg-status-danger"
                  : pt.ms != null && pt.ms < 120
                    ? "bg-status-success"
                    : pt.ms != null && pt.ms < 300
                      ? "bg-primary"
                      : "bg-status-warning"
                return (
                  <button
                    key={`hb-${pt.probe.id}`}
                    type="button"
                    onMouseEnter={() => setHoveredIdx(pt.idx)}
                    onMouseLeave={() => setHoveredIdx(null)}
                    onFocus={() => setHoveredIdx(pt.idx)}
                    onBlur={() => setHoveredIdx(null)}
                    className={cn(
                      "h-3.5 flex-1 rounded-[3px] transition-transform outline-none focus-visible:ring-2 focus-visible:ring-ring",
                      pillClass,
                      isActive ? "scale-y-125 opacity-100" : "opacity-80 hover:opacity-100",
                    )}
                    title={`L${pt.probe.level} · ${pt.probe.ok ? formatLatency(pt.probe.latencyMs) : pt.probe.errorCode || t("Failed")}`}
                    aria-label={`L${pt.probe.level} ${pt.probe.ok ? formatLatency(pt.probe.latencyMs) : t("Failed")}`}
                  />
                )
              })}
            </div>

            {inspectedPoint ? (
              <div className="mt-1 flex flex-wrap items-center justify-between gap-2 border-t border-border/60 pt-1.5 text-[11px] text-muted-foreground">
                <span className="inline-flex items-center gap-1.5 font-mono">
                  <span
                    className={cn(
                      "size-1.5 rounded-full",
                      inspectedPoint.probe.ok ? "bg-status-success" : "bg-status-danger",
                    )}
                    aria-hidden="true"
                  />
                  <span className="uppercase">L{inspectedPoint.probe.level}</span>
                  <span>
                    {inspectedPoint.probe.ok
                      ? formatLatency(inspectedPoint.probe.latencyMs)
                      : inspectedPoint.probe.errorCode || t("Failed")}
                  </span>
                  {inspectedPoint.probe.throughputBps ? (
                    <span>· {formatSpeed(inspectedPoint.probe.throughputBps)}</span>
                  ) : null}
                </span>
                <span className="tabular-nums">
                  {formatRelativeTime(inspectedPoint.probe.probedAt, relativeFormatter)}
                </span>
              </div>
            ) : null}
          </div>

          <div className="grid grid-cols-2 gap-1.5 sm:grid-cols-4">
            {[
              {
                label: t("Pass rate"),
                value: summary.passRate != null ? `${summary.passRate}%` : "—",
                sub: `${summary.okCount}/${summary.total}`,
              },
              {
                label: t("Median"),
                value: summary.p50 != null ? `${summary.p50} ms` : "—",
              },
              {
                label: t("P95"),
                value: summary.p95 != null ? `${summary.p95} ms` : "—",
              },
              {
                label: t("Peak speed"),
                value: summary.peakBps != null ? formatSpeed(summary.peakBps) : "—",
              },
            ].map((item) => (
              <div
                key={item.label}
                className="rounded-md border border-border bg-card px-2 py-1.5"
              >
                <p className="text-[10px] text-muted-foreground">{item.label}</p>
                <p className="mt-0.5 truncate font-mono text-xs font-semibold tabular-nums text-foreground">
                  {item.value}
                </p>
                {item.sub ? (
                  <p className="font-mono text-[10px] tabular-nums text-muted-foreground">
                    {item.sub}
                  </p>
                ) : null}
              </div>
            ))}
          </div>
        </>
      )}
    </section>
  )
}
