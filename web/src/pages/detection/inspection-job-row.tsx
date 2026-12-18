import type { RefObject } from "react"
import { Loader2, Trash2 } from "lucide-react"

import { Button } from "@/components/ui/button"
import { IconTooltip } from "@/components/ui/icon-tooltip"

import { cn } from "@/lib/utils"
import { t } from "@/lib/i18n"
import { formatDateTime } from "@/lib/format"
import type { InspectionJob } from "@/lib/api"
import { formatDuration, isActiveJob } from "./inspection-format"
import { StatusBadge } from "./inspection-status-badge"
import { JobProgress } from "./inspection-job-widgets"

export interface InspectionJobRowProps {
  job: InspectionJob
  selected: boolean
  jobButtonRefs: RefObject<Map<string, HTMLButtonElement>>
  onSelect: (jobId: string) => void
  busyAction: string | null
  onRequestDelete: (job: InspectionJob) => void
}

/** One row of the detection batch list. */
export function InspectionJobRow({
  job,
  selected,
  jobButtonRefs,
  busyAction,
  onSelect,
  onRequestDelete,
}: InspectionJobRowProps) {
  const canDelete = !isActiveJob(job)
  return (
                      <li key={job.id} className="group flex items-stretch even:bg-sunken/35 hover:bg-hover/40 t-color">
                        <button
                          ref={(element) => {
                            if (element) {
                              jobButtonRefs.current.set(job.id, element)
                            } else {
                              jobButtonRefs.current.delete(job.id)
                            }
                          }}
                          type="button"
                          aria-pressed={selected}
                          onClick={() => onSelect(job.id)}
                          className={cn(
                            "min-w-0 flex-1 border-l-2 px-3 py-2.5 text-left transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring",
                            selected
                              ? "border-l-primary bg-primary/6"
                              : "border-l-transparent hover:bg-muted/35",
                          )}
                        >
                          <div className="flex items-center justify-between gap-2">
                            <span
                              className="min-w-0 flex-1 truncate text-sm font-medium"
                              title={job.name}
                            >
                              {job.name}
                            </span>
                            <span className="shrink-0">
                              <StatusBadge status={job.status} />
                            </span>
                          </div>
                          <div className="mt-1.5">
                            <JobProgress job={job} />
                          </div>
                          <div className="mt-1 flex flex-wrap gap-x-3 gap-y-0.5 font-mono text-[11px] text-muted-foreground">
                            <span>{formatDateTime(job.createdAt)}</span>
                            <span>
                              {t("Duration")}{" "}
                              {formatDuration(
                                job.startedAt ?? job.createdAt,
                                job.finishedAt,
                              )}
                            </span>
                          </div>
                        </button>
                        {canDelete ? (
                          <div className="flex items-center pr-2">
                            <IconTooltip label={t("Delete this detection log")}>
                              <span className="inline-flex">
                                <Button
                                  type="button"
                                  variant="ghost"
                                  size="icon"
                                  className="size-7 text-muted-foreground opacity-60 transition-opacity hover:bg-destructive/10 hover:text-destructive group-hover:opacity-100"
                                  aria-label={t("Delete detection log {name}", { name: job.name })}
                                  disabled={busyAction !== null}
                                  onClick={(e) => {
                                    e.stopPropagation()
                                    onRequestDelete(job)
                                  }}
                                >
                                  {busyAction === `delete:${job.id}` ? (
                                    <Loader2 className="size-3.5 animate-spin" />
                                  ) : (
                                    <Trash2 className="size-3.5" />
                                  )}
                                </Button>
                              </span>
                            </IconTooltip>
                          </div>
                        ) : null}
                      </li>
  )
}
