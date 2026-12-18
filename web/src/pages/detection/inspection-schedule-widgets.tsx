import { Loader2, Pencil, Play, Trash2 } from "lucide-react"

import { Button } from "@/components/ui/button"
import { IconTooltip } from "@/components/ui/icon-tooltip"

import { useEffect, useState } from "react"

import { cn } from "@/lib/utils"
import { t } from "@/lib/i18n"
import type { InspectionSchedule } from "@/lib/api"
import { formatCountdown } from "./inspection-helpers"

export function ScheduleSwitch({
  schedule,
  busy,
  onToggle,
}: {
  schedule: InspectionSchedule
  busy: boolean
  onToggle: (enabled: boolean) => void
}) {
  return (
    <div className="flex items-center gap-2">
      <button
        type="button"
        role="switch"
        aria-checked={schedule.enabled}
        aria-label={t("Toggle schedule {name}", { name: schedule.name })}
        disabled={busy}
        onClick={() => onToggle(!schedule.enabled)}
        className={cn(
          "relative inline-flex h-6 w-11 shrink-0 items-center rounded-full border transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/50 disabled:opacity-60",
          schedule.enabled
            ? "border-primary bg-primary"
            : "border-border bg-muted",
        )}
      >
        <span
          aria-hidden="true"
          className={cn(
            "size-4 rounded-full bg-card shadow-sm transition-transform",
            schedule.enabled ? "translate-x-[22px]" : "translate-x-[3px]",
          )}
        />
      </button>
      <span className="text-xs text-ink-2">
        {schedule.enabled ? t("Enabled") : t("Disabled")}
      </span>
    </div>
  )
}

/**
 * Live countdown to a schedule's next run. It keeps its own one-second clock
 * so only this small line re-renders while the clock ticks; at the deadline it
 * switches to a "due now" hint until the scheduler creates the batch and the
 * schedule's nextRunAt is refreshed.
 */
export function ScheduleCountdown({ nextRunAt }: { nextRunAt?: string }) {
  const target = nextRunAt ? Date.parse(nextRunAt) : Number.NaN
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!Number.isFinite(target)) return
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [target])
  if (!Number.isFinite(target)) return null
  const remaining = target - now
  if (remaining <= 0) {
    return (
      <span className="text-status-warning">
        {t("Due now, waiting for the scheduler")}
      </span>
    )
  }
  return (
    <span>
      {t("Runs in {countdown}", { countdown: formatCountdown(remaining) })}
    </span>
  )
}

/**
 * Node inspection batches and schedules. The parent owns the selected batch
 * id so the selection survives tab switches through the URL.
 */

export function ScheduleActions({
  schedule,
  busy,
  onRun,
  onEdit,
  onDelete,
}: {
  schedule: InspectionSchedule
  busy: boolean
  onRun: () => void
  onEdit: () => void
  onDelete: () => void
}) {
  return (
    <div className="flex shrink-0 flex-nowrap items-center gap-1">
      <Button
        variant="ghost"
        size="sm"
        onClick={onRun}
        disabled={busy}
        aria-busy={busy}
      >
        {busy ? (
          <Loader2 className="size-4 animate-spin" />
        ) : (
          <Play className="size-4" />
        )}
        {t("Run now")}
      </Button>
      <IconTooltip label={t("Edit")}>
        <Button
          variant="ghost"
          size="icon-xs"
          onClick={onEdit}
          aria-label={t("Edit {name}", { name: schedule.name })}
        >
          <Pencil className="size-3.5" />
        </Button>
      </IconTooltip>
      <IconTooltip label={t("Delete")}>
        <Button
          variant="ghost"
          size="icon-xs"
          onClick={onDelete}
          aria-label={t("Delete {name}", { name: schedule.name })}
        >
          <Trash2 className="size-3.5" />
        </Button>
      </IconTooltip>
    </div>
  )
}
