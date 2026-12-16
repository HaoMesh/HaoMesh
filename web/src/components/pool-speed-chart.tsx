import { useEffect, useMemo, useRef, useState } from "react"
import { ArrowDown, ArrowUp, Radio } from "lucide-react"

import { getPoolUsage, type PoolUsage } from "@/lib/api"
import { useI18n } from "@/lib/i18n"
import { cn } from "@/lib/utils"

interface SpeedSample {
  at: number
  upBps: number
  downBps: number
  activeConnections: number
}

const MAX_SAMPLES = 24

function formatRate(bytesPerSec: number): string {
  if (!Number.isFinite(bytesPerSec) || bytesPerSec <= 0) return "0 B/s"
  const units = ["B/s", "KB/s", "MB/s", "GB/s"]
  let value = bytesPerSec
  let idx = 0
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024
    idx += 1
  }
  return `${value.toFixed(idx === 0 || value >= 10 ? 0 : 1)} ${units[idx]}`
}

function formatVolume(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B"
  const units = ["B", "KB", "MB", "GB", "TB"]
  let value = bytes
  let idx = 0
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024
    idx += 1
  }
  return `${value.toFixed(idx === 0 || value >= 10 ? 0 : 1)} ${units[idx]}`
}

export function PoolSpeedChart({
  poolId,
  liveRefresh,
  reloadKey,
}: {
  poolId: string
  liveRefresh: boolean
  reloadKey: number
}) {
  const { t } = useI18n()
  const [samples, setSamples] = useState<SpeedSample[]>([])
  const [latestUsage, setLatestUsage] = useState<PoolUsage | null>(null)
  const prevRef = useRef<{ at: number; up: number; down: number } | null>(null)

  useEffect(() => {
    let active = true
    getPoolUsage(poolId)
      .then((usage) => {
        if (!active) return
        const now = Date.now()
        setLatestUsage(usage)
        const prev = prevRef.current
        let upBps = 0
        let downBps = 0
        if (prev && now > prev.at) {
          const dtSec = (now - prev.at) / 1000
          upBps = Math.max(0, (usage.uploadBytes - prev.up) / dtSec)
          downBps = Math.max(0, (usage.downloadBytes - prev.down) / dtSec)
        }
        prevRef.current = {
          at: now,
          up: usage.uploadBytes,
          down: usage.downloadBytes,
        }
        setSamples((current) => [
          ...current.slice(-(MAX_SAMPLES - 1)),
          {
            at: now,
            upBps,
            downBps,
            activeConnections: usage.activeConnections,
          },
        ])
      })
      .catch(() => {
        // Usage chart is auxiliary; connection list already surfaces API failures.
      })
    return () => {
      active = false
    }
  }, [poolId, reloadKey])

  const chart = useMemo(() => {
    const width = 560
    const height = 88
    const padX = 8
    const padY = 8
    const usableW = width - padX * 2
    const usableH = height - padY * 2
    const maxBps = Math.max(
      1024,
      ...samples.map((s) => Math.max(s.upBps, s.downBps)),
    )

    const buildPaths = (selector: (s: SpeedSample) => number) => {
      if (samples.length < 2) return { line: "", area: "" }
      const pts = samples.map((s, idx) => {
        const x = padX + (idx / (samples.length - 1)) * usableW
        const y =
          padY + usableH - Math.min(1, selector(s) / maxBps) * usableH
        return { x: Math.round(x * 10) / 10, y: Math.round(y * 10) / 10 }
      })
      const line = pts
        .map((p, i) => `${i === 0 ? "M" : "L"} ${p.x} ${p.y}`)
        .join(" ")
      const area = `${line} L ${pts[pts.length - 1].x} ${height - padY} L ${pts[0].x} ${height - padY} Z`
      return { line, area }
    }

    return {
      width,
      height,
      padY,
      maxBps,
      down: buildPaths((s) => s.downBps),
      up: buildPaths((s) => s.upBps),
    }
  }, [samples])

  const latest = samples[samples.length - 1]

  return (
    <div className="rounded-xl border border-border bg-muted/20 p-3 space-y-2.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2 text-xs font-medium text-foreground">
          <Radio
            className={cn(
              "size-3.5",
              liveRefresh ? "text-status-success" : "text-muted-foreground",
            )}
            aria-hidden="true"
          />
          <span>{t("Live throughput monitor")}</span>
          <span className="font-mono text-[11px] font-normal text-muted-foreground">
            {liveRefresh ? t("3s live polling") : t("Paused")}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-3 font-mono text-xs tabular-nums">
          <span className="inline-flex items-center gap-1 text-primary">
            <ArrowDown className="size-3.5" aria-hidden="true" />
            <span>{formatRate(latest?.downBps ?? 0)}</span>
          </span>
          <span className="inline-flex items-center gap-1 text-status-success">
            <ArrowUp className="size-3.5" aria-hidden="true" />
            <span>{formatRate(latest?.upBps ?? 0)}</span>
          </span>
          {latestUsage ? (
            <span className="text-muted-foreground">
              {t("Today {total}", { total: formatVolume(latestUsage.totalBytes) })}
            </span>
          ) : null}
        </div>
      </div>

      <div className="rounded-lg border border-border bg-card p-2">
        <svg
          viewBox={`0 0 ${chart.width} ${chart.height}`}
          className="h-[88px] w-full overflow-visible"
          role="img"
          aria-label={t("Live upload and download throughput chart")}
        >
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
            strokeDasharray="3 4"
          />
          <text
            x={chart.width - 10}
            y="16"
            textAnchor="end"
            className="fill-muted-foreground font-mono text-[9px]"
          >
            {formatRate(chart.maxBps)}
          </text>

          {chart.down.area ? (
            <path d={chart.down.area} className="fill-primary/12" />
          ) : null}
          {chart.up.area ? (
            <path d={chart.up.area} className="fill-status-success/12" />
          ) : null}
          {chart.down.line ? (
            <path
              d={chart.down.line}
              fill="none"
              className="stroke-primary"
              strokeWidth="1.75"
              strokeLinecap="round"
              strokeLinejoin="round"
            />
          ) : null}
          {chart.up.line ? (
            <path
              d={chart.up.line}
              fill="none"
              className="stroke-status-success"
              strokeWidth="1.5"
              strokeLinecap="round"
              strokeLinejoin="round"
            />
          ) : null}
        </svg>

        {samples.length < 2 ? (
          <p className="mt-1 text-center text-[11px] text-muted-foreground">
            {liveRefresh
              ? t("Collecting live throughput samples every 3s…")
              : t("Enable Live (3s) to stream real-time upload/download throughput curves.")}
          </p>
        ) : null}
      </div>
    </div>
  )
}
