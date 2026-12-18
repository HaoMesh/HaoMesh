import { Clock3 } from "lucide-react"

import { buildHash } from "@/lib/use-url-state"
import { formatDateTime } from "@/lib/format"
import { inspectionCheckLabel } from "@/lib/inspection-checks"

import { cn } from "@/lib/utils"
import { t } from "@/lib/i18n"
import type { InspectionSchedule } from "@/lib/api"
import { describeInterval } from "./inspection-helpers"
import {
  ScheduleActions,
  ScheduleCountdown,
  ScheduleSwitch,
} from "./inspection-schedule-widgets"

export interface ScheduleRowProps {
  schedule: InspectionSchedule
  busyAction: string | null
  onToggle: (schedule: InspectionSchedule, enabled: boolean) => void
  onOpenEdit: (schedule: InspectionSchedule) => void
  onRun: (schedule: InspectionSchedule) => void
  onDelete: (schedule: InspectionSchedule) => void
}

/** One row of the schedule list: switch, name, interval, sweep progress, actions. */
export function ScheduleRow({
  schedule,
  busyAction,
  onToggle,
  onOpenEdit,
  onRun,
  onDelete,
}: ScheduleRowProps) {
  return (
                <li
                  key={schedule.id}
                  className={cn(
                    "flex flex-col gap-3 px-2 py-3.5 transition-colors hover:bg-muted/25 lg:flex-row lg:items-center lg:justify-between",
                    !schedule.enabled && "opacity-65",
                  )}
                >
                  <div className="flex min-w-0 flex-1 items-start gap-3">
                    <div className="pt-0.5">
                      <ScheduleSwitch
                        schedule={schedule}
                        busy={busyAction === `toggle:${schedule.id}`}
                        onToggle={(enabled) => onToggle(schedule, enabled)}
                      />
                    </div>
                    <div className="min-w-0 flex-1 space-y-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <button
                          type="button"
                          onClick={() => onOpenEdit(schedule)}
                          className="max-w-full cursor-pointer truncate text-left text-sm font-medium text-foreground transition-colors hover:text-primary"
                          title={t("Edit schedule: {name}", { name: schedule.name })}
                        >
                          {schedule.name}
                        </button>
                        {schedule.enabled ? null : (
                          <span className="inline-flex items-center rounded bg-status-warning/10 px-1.5 py-0.5 text-[11px] font-medium text-status-warning">
                            {t("Paused")}
                          </span>
                        )}
                        <span className="inline-flex items-center gap-1 rounded bg-muted px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground">
                          <Clock3 className="size-3" aria-hidden="true" />
                          {describeInterval(schedule.intervalSec)}
                        </span>
                        {schedule.enabled && schedule.sweeping ? (
                          <span
                            className="inline-flex items-center gap-1 rounded bg-primary/10 px-1.5 py-0.5 font-mono text-[11px] text-primary"
                            title={t("Rolling sweep in progress: {done} nodes dispatched this pass, {size} per wave.", {
                              done: schedule.sweepDone ?? 0,
                              size: schedule.waveSize ?? 2000,
                            })}
                          >
                            {t("Sweeping · {done}", { done: schedule.sweepDone ?? 0 })}
                          </span>
                        ) : null}
                        {schedule.scopeExpression &&
                        schedule.scopeExpression.trim() !== "" &&
                        schedule.scopeExpression.trim() !== "enabled:true" ? (
                          <a
                            href={buildHash("nodes", { q: schedule.scopeExpression })}
                            className="max-w-xs truncate font-mono text-[11px] text-primary/90 hover:underline"
                            title={schedule.scopeExpression}
                          >
                            {schedule.scopeExpression}
                          </a>
                        ) : null}
                      </div>
                      <div className="flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
                        {(schedule.checks ?? []).map((chk) => (
                          <span
                            key={chk}
                            className="rounded bg-muted/60 px-1.5 py-0.5 text-[11px] text-foreground/80"
                          >
                            {t(inspectionCheckLabel(chk))}
                          </span>
                        ))}
                      </div>
                    </div>
                  </div>

                  <div className="flex flex-wrap items-center justify-between gap-4 pl-12 lg:justify-end lg:pl-0">
                    <div className="space-y-0.5 text-right font-mono text-[11px] text-muted-foreground">
                      <p>
                        {t("Last run")}: {formatDateTime(schedule.lastRunAt)}
                      </p>
                      <p>
                        {t("Next run")}:{" "}
                        {schedule.enabled ? formatDateTime(schedule.nextRunAt) : "—"}
                      </p>
                      {schedule.enabled && schedule.nextRunAt && !schedule.sweeping ? (
                        <p className="tabular-nums text-status-warning">
                          <ScheduleCountdown nextRunAt={schedule.nextRunAt} />
                        </p>
                      ) : null}
                    </div>
                    <ScheduleActions
                      schedule={schedule}
                      busy={busyAction === `run:${schedule.id}`}
                      onRun={() => onRun(schedule)}
                      onEdit={() => onOpenEdit(schedule)}
                      onDelete={() => onDelete(schedule)}
                    />
                  </div>
                </li>
  )
}
