import { useEffect, useRef, useState } from "react"
import { Activity, Loader2 } from "lucide-react"

import {
  listInspectionJobs,
  listInspectionSchedules,
  type InspectionJob,
} from "@/lib/api"
import { t } from "@/lib/i18n"
import { useInspectionEvents } from "@/lib/use-inspection-events"
import { buildHash } from "@/lib/use-url-state"
import { cn } from "@/lib/utils"

interface TaskSnapshot {
  activeJob: InspectionJob | null
  activeCount: number
  scheduleCount: number
}

export function GlobalTaskPill() {
  const [snapshot, setSnapshot] = useState<TaskSnapshot>({
    activeJob: null,
    activeCount: 0,
    scheduleCount: 0,
  })
  const pollNowRef = useRef<() => void>(() => {})
  const streamConnectedRef = useRef(false)

  // Stream events refresh the pill immediately; the polling loop below stays
  // as the fallback when the stream is unavailable.
  useInspectionEvents(() => pollNowRef.current(), {
    onConnectionChange: (connected) => {
      streamConnectedRef.current = connected
    },
  })

  useEffect(() => {
    let active = true
    let timer: number | null = null

    const poll = async () => {
      if (document.hidden) {
        timer = window.setTimeout(() => void poll(), 15_000)
        return
      }
      try {
        const [runningRes, queuedRes, schedRes] = await Promise.allSettled([
          listInspectionJobs({ status: "running", limit: 10 }),
          listInspectionJobs({ status: "queued", limit: 10 }),
          listInspectionSchedules(),
        ])
        if (!active) return
        const running =
          runningRes.status === "fulfilled" ? (runningRes.value.jobs ?? []) : []
        const queued =
          queuedRes.status === "fulfilled" ? (queuedRes.value.jobs ?? []) : []
        const schedules =
          schedRes.status === "fulfilled"
            ? (schedRes.value.schedules ?? []).filter((item) => item.enabled)
            : []
        const activeJob = running[0] ?? queued[0] ?? null
        const activeCount = running.length + queued.length
        setSnapshot({
          activeJob,
          activeCount,
          scheduleCount: schedules.length,
        })
        // Polling is only a fallback for the stream: back off when it is live.
        const streamConnected = streamConnectedRef.current
        const nextDelay =
          activeCount > 0
            ? streamConnected
              ? 15_000
              : 4_000
            : streamConnected
              ? 45_000
              : 25_000
        timer = window.setTimeout(() => void poll(), nextDelay)
      } catch {
        if (!active) return
        timer = window.setTimeout(() => void poll(), 25_000)
      }
    }

    pollNowRef.current = () => {
      if (!active) return
      if (timer !== null) {
        window.clearTimeout(timer)
        timer = null
      }
      void poll()
    }

    void poll()
    const onVisibility = () => {
      if (!document.hidden) {
        if (timer !== null) window.clearTimeout(timer)
        void poll()
      }
    }
    document.addEventListener("visibilitychange", onVisibility)
    return () => {
      active = false
      pollNowRef.current = () => {}
      if (timer !== null) window.clearTimeout(timer)
      document.removeEventListener("visibilitychange", onVisibility)
    }
  }, [])

  const { activeJob, activeCount, scheduleCount } = snapshot
  // The batch list and its detail live in the detection log tab.
  const href = activeJob
    ? buildHash("detection", { dtab: "logs", job: activeJob.id })
    : "#detection?dtab=tasks"

  if (activeJob) {
    const done =
      activeJob.completed +
      activeJob.failed +
      activeJob.skipped +
      activeJob.cancelled
    const total = activeJob.total
    return (
      <a
        href={href}
        title={activeJob.name}
        className={cn(
          "hidden items-center gap-1.5 rounded-[5px] border border-hairline bg-surface px-2 py-1 text-xs font-medium text-fg no-underline t-color sm:inline-flex",
          "hover:bg-hover",
        )}
      >
        <Loader2 className="size-3 animate-spin shrink-0" aria-hidden="true" />
        <span className="tabular-nums">
          {total > 0
            ? t("Checking {done}/{total}", { done, total })
            : t("Checking…")}
        </span>
        {activeCount > 1 ? (
          <span className="font-mono text-[11px] text-fg-tertiary">
            +{activeCount - 1}
          </span>
        ) : null}
      </a>
    )
  }

  return (
    <a
      href={href}
      className="hidden items-center gap-1.5 rounded-[5px] border border-hairline bg-sunken px-2 py-1 text-xs text-fg-secondary no-underline t-color hover:bg-hover hover:text-fg lg:inline-flex"
    >
      <Activity className="size-3 shrink-0" aria-hidden="true" />
      <span>
        {scheduleCount > 0
          ? t("Idle · {count} schedules", { count: scheduleCount })
          : t("Detection idle")}
      </span>
    </a>
  )
}
