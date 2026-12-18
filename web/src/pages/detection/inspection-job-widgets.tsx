import type { Ref } from "react"
import { Loader2, XCircle } from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import type { InspectionJob } from "@/lib/api"
import { formatDateTime } from "@/lib/format"
import { t } from "@/lib/i18n"
import { StatusBadge } from "./inspection-status-badge"
import {
  formatDuration,
  isActiveJob,
  progressDone,
  progressPercent,
} from "./inspection-format"

export function RunningBatchStrip({
  jobs,
  lastFinishedAt,
  titleRef,
  busyAction,
  onView,
  onCancel,
}: {
  jobs: InspectionJob[]
  lastFinishedAt?: string
  titleRef?: Ref<HTMLDivElement>
  busyAction: string | null
  onView: (id: string) => void
  onCancel: (job: InspectionJob, returnFocus: HTMLElement | null) => void
}) {
  const activeJobs = jobs.filter(isActiveJob)

  return (
    <section
      className="min-w-0"
      role="region"
      aria-label={t("Running batches")}
    >
      {activeJobs.length === 0 ? (
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/60 pb-3 text-xs text-muted-foreground">
          <div className="flex items-center gap-2">
            <span className="size-1.5 rounded-full bg-status-success" aria-hidden="true" />
            <span
              ref={titleRef}
              tabIndex={-1}
              className="font-medium text-foreground outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              {t("Running batches")}
            </span>
            <span>·</span>
            <span>{t("No batches running")}</span>
          </div>
          {lastFinishedAt ? (
            <span className="font-mono text-[11px] tabular-nums">
              {t("last completed {time}", {
                time: formatDateTime(lastFinishedAt),
              })}
            </span>
          ) : null}
        </div>
      ) : (
        <div className="space-y-2 border-b border-border/70 pb-4">
          <div className="flex items-center gap-2 text-xs font-medium text-foreground">
            <span className="size-2 rounded-full bg-status-info" aria-hidden="true" />
            <h2
              ref={titleRef}
              tabIndex={-1}
              className="outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              {t("Running batches")} ({activeJobs.length})
            </h2>
          </div>
          <ul className="divide-y divide-border/60 border-y border-border/70">
            {activeJobs.map((job) => {
              const busy = busyAction === `cancel:${job.id}`
              return (
                <li key={job.id} className="space-y-2 py-3">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span
                      className="min-w-0 flex-1 truncate text-sm font-medium"
                      title={job.name}
                    >
                      {job.name}
                    </span>
                    <StatusBadge status={job.status} />
                  </div>
                  <JobProgress job={job} />
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-mono text-xs text-ink-2">
                      {t("Elapsed")}{" "}
                      {formatDuration(
                        job.startedAt ?? job.createdAt,
                        job.finishedAt,
                      )}
                    </span>
                    <div className="ml-auto flex flex-wrap items-center gap-2">
                      <Button
                        variant="ghost"
                        size="xs"
                        onClick={() => onView(job.id)}
                      >
                        {t("View")}
                      </Button>
                      {job.queued > 0 ? (
                        <Button
                          variant="ghost"
                          size="xs"
                          onClick={(event) =>
                            onCancel(job, event.currentTarget)
                          }
                          disabled={busy}
                          aria-busy={busy}
                          className="text-destructive hover:text-destructive"
                        >
                          {busy ? (
                            <Loader2 className="size-3.5 animate-spin" />
                          ) : (
                            <XCircle className="size-3.5" />
                          )}
                          {t("Cancel not started")}
                        </Button>
                      ) : null}
                    </div>
                  </div>
                </li>
              )
            })}
          </ul>
        </div>
      )}
    </section>
  )
}

// Per-item outliers only. Completed items are already implied by the progress
// bar's done/total, so repeating them here just collides with the job status
// badge of the same name.
const JOB_COUNT_BADGES = [
  { key: "running", label: "Running", className: "badge-info" },
  { key: "queued", label: "Queued", className: "badge-warning" },
  { key: "failed", label: "Failed", className: "badge-danger" },
  { key: "skipped", label: "Skipped", className: "badge-warning" },
  { key: "cancelled", label: "Cancelled", className: "border-hairline text-muted-foreground" },
] as const satisfies ReadonlyArray<{
  key: keyof InspectionJob
  label: string
  className: string
}>

export function JobCounts({ job }: { job: InspectionJob }) {
  const present = JOB_COUNT_BADGES.map((item) => ({
    ...item,
    value: typeof job[item.key] === "number" ? (job[item.key] as number) : 0,
  })).filter((item) => item.value > 0)
  if (present.length === 0) return null
  return (
    <ul aria-label={t("Item status counts")} className="flex flex-wrap items-center gap-1">
      {present.map((item) => (
        <li key={item.key}>
          <Badge variant="outline" className={item.className}>
            {t(item.label)}
            <span className="font-mono tabular-nums">{item.value}</span>
          </Badge>
        </li>
      ))}
    </ul>
  )
}

export function JobProgress({
  job,
  label = "Progress",
}: {
  job: InspectionJob
  label?: string
}) {
  const done = progressDone(job)
  const percent = progressPercent(job)
  return (
    <div className="space-y-1">
      <div className="flex flex-wrap items-center justify-between gap-x-2 text-xs text-ink-2">
        <span>{t(label)}</span>
        <span className="font-mono tabular-nums">
          {done} / {job.total} · {percent === null ? "—" : `${percent}%`}
        </span>
      </div>
      <div
        role="progressbar"
        aria-label={t("Batch progress for {name}", { name: job.name })}
        aria-valuenow={done}
        aria-valuemin={0}
        aria-valuemax={Math.max(job.total, 1)}
        className="h-1.5 overflow-hidden rounded-full bg-muted"
      >
        <div
          className="h-full rounded-full bg-primary transition-[width] duration-300"
          style={{ width: `${percent ?? 0}%` }}
        />
      </div>
      <JobCounts job={job} />
    </div>
  )
}
