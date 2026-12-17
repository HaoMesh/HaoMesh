import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type Ref,
} from "react"
import {
  AlertTriangle,
  CalendarClock,
  Clock3,
  Gauge,
  Loader2,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Search,
  RotateCcw,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  XCircle,
} from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  ConfirmDialog,
  type ConfirmRequest,
} from "@/components/ui/confirm-dialog"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { IconTooltip } from "@/components/ui/icon-tooltip"
import { Input } from "@/components/ui/input"
import { DetectionScopePicker } from "@/components/detection-scope-picker"
import { InspectionStatusBadge } from "@/components/ui/inspection-status-badge"
import {
  cancelInspectionJob,
  cleanupInspectionJobs,
  createInspectionJob,
  deleteInspectionJob,
  deleteInspectionSchedule,
  getInspectionJob,
  getNodeStats,
  listInspectionJobs,
  listInspectionSchedules,
  listNodeInspectionRuns,
  listNodeInspections,
  runInspectionSchedule,
  updateInspectionSchedule,
  type Inspection,
  type InspectionCheckId,
  type InspectionItemStatus,
  type InspectionJob,
  type InspectionJobDetail,
  type InspectionJobItem,
  type InspectionJobStatus,
  type InspectionSchedule,
} from "@/lib/api"
import {
  inspectionCheckLabel,
} from "@/lib/inspection-checks"
import { formatDateTime } from "@/lib/format"
import { t } from "@/lib/i18n"
import { toast } from "sonner"
import { useInspectionEvents } from "@/lib/use-inspection-events"
import { useProgressiveCount } from "@/lib/use-progressive-count"
import { buildHash } from "@/lib/use-url-state"
import { cn } from "@/lib/utils"
import { JobCreateDialog } from "./inspection-dialogs"
import { ScheduleEditor } from "./schedule-editor"
import { defaultBatchTime, inspectionErrorMessage } from "./inspection-helpers"

const AUTO_REFRESH_MS = 3000
const ITEM_PAGE_SIZE = 100
// Backend cap per request; item offsets are supported up to 1e6.
const MAX_ITEM_REQUEST = 500
const JOBS_PAGE_SIZE = 50
const MAX_JOBS_REQUEST = 200
// The running strip asks for queued and running batches directly instead of
// deriving them from the status-filtered Batches list.
const ACTIVE_JOBS_LIMIT = 50
const MAX_NAME_LENGTH = 128

const JOB_STATUS_FILTERS = [
  "all",
  "queued",
  "running",
  "completed",
  "partial",
  "failed",
  "cancelled",
] as const
type JobStatusFilter = (typeof JOB_STATUS_FILTERS)[number]

type InspectionStatusValue = InspectionJobStatus | InspectionItemStatus

type QuickProfile = "full" | "speed" | "unlock"

// One definition drives the mode pills, their check counts and the job payload,
// so a mode can never advertise a count it does not run.
const QUICK_PROFILES: ReadonlyArray<{
  id: QuickProfile
  label: string
  description: string
  checks: InspectionCheckId[]
}> = [
  {
    id: "full",
    label: "Full check",
    description:
      "Latency, exit geo, IP fraud/residential profile, and AI/streaming unlocks.",
    checks: [
      "connectivity",
      "geolocation",
      "ip_properties",
      "ai_unlock",
      "multi_geo",
      "cloudflare",
    ],
  },
  {
    id: "speed",
    label: "Latency & region check",
    description:
      "Quick real-traffic latency measurement and exit country/city lookup.",
    checks: ["connectivity", "geolocation"],
  },
  {
    id: "unlock",
    label: "Unlock & IP quality check",
    description: "Verify OpenAI/Netflix/Claude unlock status and IP purity score.",
    checks: ["ai_unlock", "ip_properties", "geolocation"],
  },
]

const QUICK_PROFILE_ICONS: Record<QuickProfile, typeof Sparkles> = {
  full: Sparkles,
  speed: Gauge,
  unlock: ShieldCheck,
}

const STATUS_META: Record<
  InspectionStatusValue,
  { label: string; className: string }
> = {
  queued: { label: "Queued", className: "badge-warning" },
  running: { label: "Running", className: "badge-info" },
  completed: { label: "Completed", className: "badge-success" },
  partial: { label: "Partially completed", className: "badge-warning" },
  failed: { label: "Failed", className: "badge-danger" },
  skipped: { label: "Skipped", className: "badge-warning" },
  cancelled: { label: "Cancelled", className: "border-border text-ink-2" },
}

function isActiveStatus(status: InspectionStatusValue) {
  return status === "queued" || status === "running"
}

function isActiveJob(job: InspectionJob) {
  return isActiveStatus(job.status)
}

/** Merge the queued and running lists into one newest-first active snapshot. */
function mergeActiveJobs(
  queued: InspectionJob[] = [],
  running: InspectionJob[] = [],
): InspectionJob[] {
  const byId = new Map<string, InspectionJob>()
  for (const job of [...running, ...queued]) {
    if (isActiveJob(job)) byId.set(job.id, job)
  }
  return [...byId.values()].sort(
    (a, b) => new Date(b.createdAt).getTime() - new Date(a.createdAt).getTime(),
  )
}

function progressDone(job: InspectionJob) {
  return job.completed + job.failed + job.skipped + job.cancelled
}

function progressPercent(job: InspectionJob): number | null {
  if (job.total <= 0) return null
  return Math.min(100, Math.round((progressDone(job) / job.total) * 100))
}

function formatDuration(start?: string, end?: string) {
  if (!start) return "—"
  const startMs = new Date(start).getTime()
  if (Number.isNaN(startMs)) return "—"
  const endMs = end ? new Date(end).getTime() : Date.now()
  const seconds = Math.max(0, Math.floor((endMs - startMs) / 1000))
  if (seconds < 60) return t("{seconds}s", { seconds })
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) {
    return t("{minutes}m {seconds}s", { minutes, seconds: seconds % 60 })
  }
  const hours = Math.floor(minutes / 60)
  return t("{hours}h {minutes}m", { hours, minutes: minutes % 60 })
}

function retryJobName(name: string) {
  const suffix = t(" (retry)")
  const limit = MAX_NAME_LENGTH - suffix.length
  return `${name.slice(0, Math.max(1, limit))}${suffix}`
}

async function collectFailedNodeIds(job: InspectionJob) {
  const nodeIds: string[] = []
  for (
    let offset = 0;
    offset < job.total && nodeIds.length < job.failed;
    offset += MAX_ITEM_REQUEST
  ) {
    const page = await getInspectionJob(job.id, {
      itemLimit: MAX_ITEM_REQUEST,
      itemOffset: offset,
    })
    for (const item of page.items) {
      if (item.status === "failed") nodeIds.push(item.nodeId)
    }
    if (page.items.length === 0) break
  }
  return nodeIds
}

function StatusBadge({ status }: { status: InspectionStatusValue }) {
  const meta = STATUS_META[status] ?? {
    label: status,
    className: "border-border text-ink-2",
  }
  return (
    <Badge variant="outline" className={meta.className}>
      {t(meta.label)}
    </Badge>
  )
}

function inspectionDataText(data: unknown): string {
  if (typeof data === "string") return data
  try {
    return JSON.stringify(data, null, 2) ?? String(data)
  } catch {
    return String(data)
  }
}

/**
 * Read-only inspection result for one batch item. Results are fetched on demand
 * from the node inspection history (latest 5) instead of loading every result
 * of the whole batch. A node has one inspection row whose id is stable across
 * runs (each run only replaces run_id), so the item's run_id is the only
 * reliable identity when deciding whether the row belongs to this item.
 */
function ItemInspectionDialog({
  request,
  onClose,
}: {
  request: { item: InspectionJobItem; trigger: HTMLElement } | null
  onClose: () => void
}) {
  // DialogContent's modal close handler prevents the default restore and only
  // focuses a DialogTrigger, which this table button is not. Remember the
  // trigger explicitly so Esc/close returns focus to the row it came from.
  const returnFocusRef = useRef<HTMLElement | null>(null)
  useEffect(() => {
    if (request) returnFocusRef.current = request.trigger
  }, [request])

  return (
    <Dialog
      open={request !== null}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <DialogContent
        onCloseAutoFocus={(event) => {
          const target = returnFocusRef.current
          if (!target?.isConnected) return
          event.preventDefault()
          target.focus()
        }}
      >
        {request ? (
          <ItemInspectionDialogBody
            key={request.item.id}
            item={request.item}
            onClose={onClose}
          />
        ) : null}
      </DialogContent>
    </Dialog>
  )
}

function ItemInspectionDialogBody({
  item,
  onClose,
}: {
  item: InspectionJobItem
  onClose: () => void
}) {
  const [inspections, setInspections] = useState<Inspection[] | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [reloadKey, setReloadKey] = useState(0)
  const resultsHeadingId = useId()

  useEffect(() => {
    let cancelled = false
    queueMicrotask(() => {
      if (cancelled) return
      setLoading(true)
      setError(null)
      setInspections(null)
    })
    Promise.all([
      listNodeInspectionRuns(item.nodeId, 50),
      listNodeInspections(item.nodeId, 1),
    ])
      .then(([runsData, latestData]) => {
        if (cancelled) return
        const merged: Inspection[] = []
        const seenRuns = new Set<string>()
        for (const run of runsData.runs ?? []) {
          merged.push(run)
          if (run.runId) seenRuns.add(run.runId)
        }
        for (const row of latestData.inspections ?? []) {
          if (!row.runId || !seenRuns.has(row.runId)) {
            merged.push(row)
          }
        }
        setInspections(merged)
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(
            inspectionErrorMessage(
              err,
              t("Failed to load inspection results"),
            ),
          )
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [item.nodeId, reloadKey])

  // A node inspection row id is stable across runs; the backend only replaces
  // run_id when a later run overwrites it. Match the item's recorded run first
  // so a later run's report can never pass as this item's result. The id match
  // only chooses which row to show when there is no usable run id; it never
  // suppresses the overwrite warning.
  const runMatched =
    item.runId && inspections
      ? inspections.find((candidate) => candidate.runId === item.runId)
      : undefined
  const idMatched =
    item.inspectionId && inspections
      ? inspections.find(
          (candidate) =>
            candidate.id === item.inspectionId ||
            candidate.inspectionId === item.inspectionId,
        )
      : undefined
  const inspection = !inspections || inspections.length === 0
    ? null
    : runMatched ?? idMatched ?? inspections[0]
  const isFallback =
    inspection !== null &&
    (!item.runId || inspection.runId !== item.runId)
  // D-047: a failed run only updates status, so results/completed_at still
  // belong to the last successful run. Never present them as this run's result.
  const hasResults =
    inspection !== null &&
    inspection.results !== undefined &&
    Object.keys(inspection.results).length > 0
  const retainedResults =
    inspection !== null && inspection.status === "failed" && hasResults
  const failedWithoutResults =
    inspection !== null && inspection.status === "failed" && !hasResults
  // A failed run keeps the previous successful run's results while replacing
  // checks with the failed run's list. Render retained results by their own
  // keys so a check missing from the failed run is not hidden.
  const resultCheckIds: string[] = retainedResults
    ? Object.keys(inspection.results ?? {})
    : (inspection?.checks ?? [])
  const retainedAt = retainedResults
    ? formatDateTime(inspection.completedAt)
    : ""

  return (
    <>
      <DialogHeader>
        <div className="flex min-w-0 flex-wrap items-center gap-2 pr-8">
          <DialogTitle className="min-w-0 break-words">
            {item.nodeName || item.nodeId}
          </DialogTitle>
          <StatusBadge status={item.status} />
        </div>
        <DialogDescription className="break-all font-mono text-xs">
          {item.nodeServer || item.nodeId}
        </DialogDescription>
      </DialogHeader>

      <dl className="grid grid-cols-1 gap-x-4 gap-y-2 text-xs sm:grid-cols-2">
        <div className="min-w-0">
          <dt className="text-ink-2">{t("Error")}</dt>
          <dd className="mt-0.5 break-words">
            {item.errorCode || item.errorMessage ? (
              <>
                {item.errorCode ? (
                  <span className="font-mono">{item.errorCode}</span>
                ) : null}
                {item.errorCode && item.errorMessage ? (
                  <span className="text-ink-2"> · </span>
                ) : null}
                {item.errorMessage}
              </>
            ) : (
              "—"
            )}
          </dd>
        </div>
        <div className="min-w-0">
          <dt className="text-ink-2">{t("Run ID")}</dt>
          <dd className="mt-0.5 break-all font-mono">{item.runId || "—"}</dd>
        </div>
        <div className="min-w-0">
          <dt className="text-ink-2">{t("Started")}</dt>
          <dd className="mt-0.5 break-words">{formatDateTime(item.startedAt)}</dd>
        </div>
        <div className="min-w-0">
          <dt className="text-ink-2">{t("Finished")}</dt>
          <dd className="mt-0.5 break-words">{formatDateTime(item.finishedAt)}</dd>
        </div>
      </dl>

      {loading ? (
        <p role="status" className="text-sm text-ink-2">
          {t("Loading inspection results…")}
        </p>
      ) : error ? (
        <div className="space-y-2">
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
          <Button
            variant="outline"
            size="sm"
            onClick={() => setReloadKey((current) => current + 1)}
          >
            {t("Retry")}
          </Button>
        </div>
      ) : !inspection ? (
        <p className="rounded-lg border border-hairline px-3 py-4 text-sm text-ink-2">
          {t(
            "This item has no available inspection result. It may have been skipped, failed, or overwritten by a later run.",
          )}
        </p>
      ) : (
        <>
          {isFallback ? (
            <p className="badge-warning flex items-start gap-2 rounded-md px-3 py-2 text-xs">
              <AlertTriangle
                className="mt-0.5 size-3.5 shrink-0"
                aria-hidden="true"
              />
              <span>
                {t(
                  "The result for this batch item was overwritten by a later run. Showing the node's latest result.",
                )}
              </span>
            </p>
          ) : null}

          {retainedResults ? (
            <p className="badge-warning flex items-start gap-2 rounded-md px-3 py-2 text-xs">
              <AlertTriangle
                className="mt-0.5 size-3.5 shrink-0"
                aria-hidden="true"
              />
              <span>
                {t(
                  "This run failed. Showing the last successful result, completed at {time}.",
                  { time: formatDateTime(inspection.completedAt) },
                )}
              </span>
            </p>
          ) : null}

          <section aria-labelledby={resultsHeadingId} className="space-y-2">
            <h3 id={resultsHeadingId} className="text-sm font-semibold">
              {t("Inspection results")}
            </h3>
            <p className="text-xs text-ink-2">
              {retainedResults
                ? t("Retained results · completed {time}", {
                    time: retainedAt,
                  })
                : t("Inspection run {runId} · started {time}", {
                    runId: inspection.runId,
                    time: formatDateTime(inspection.createdAt),
                  })}
            </p>
            {failedWithoutResults ? (
              <p className="rounded-lg border border-hairline px-3 py-4 text-sm text-ink-2">
                {t("This run failed and there are no results to show.")}
              </p>
            ) : resultCheckIds.length === 0 ? (
              <p className="text-sm text-ink-2">
                {t("No inspection checks recorded for this run.")}
              </p>
            ) : (
              <ul className="space-y-2">
                {resultCheckIds.map((checkId) => {
                  const result = inspection.results?.[checkId]
                  const data = result?.data
                  return (
                    <li
                      key={checkId}
                      className="rounded-lg border border-border/60 p-3"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <span className="text-sm font-medium">
                          {t(inspectionCheckLabel(checkId))}
                        </span>
                        {result ? (
                          <InspectionStatusBadge status={result.status} />
                        ) : (
                          <span className="text-xs text-ink-2">
                            {t("Not checked in this run")}
                          </span>
                        )}
                      </div>
                      {result?.evidence?.trim() ? (
                        <p className="mt-2 whitespace-pre-wrap break-words text-xs text-ink-2">
                          {result.evidence}
                        </p>
                      ) : null}
                      {data !== undefined && data !== null ? (
                        <details className="group mt-2">
                          <summary className="w-fit cursor-pointer rounded-sm text-xs font-medium text-primary underline-offset-4 outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring/50">
                            <span className="group-open:hidden">
                              {t("Show data")}
                            </span>
                            <span className="hidden group-open:inline">
                              {t("Hide data")}
                            </span>
                          </summary>
                          <pre className="mt-1 max-h-40 overflow-auto whitespace-pre-wrap break-all rounded-md bg-muted/60 p-2 font-mono text-[11px] leading-relaxed">
                            {inspectionDataText(data)}
                          </pre>
                        </details>
                      ) : null}
                    </li>
                  )
                })}
              </ul>
            )}
          </section>
        </>
      )}

      <DialogFooter showCloseButton>
        <Button
          variant="outline"
          onClick={() => setReloadKey((current) => current + 1)}
          disabled={loading}
          aria-busy={loading}
          aria-label={t("Refresh inspection results")}
        >
          <RefreshCw
            className={cn("size-4", loading && "animate-spin")}
            aria-hidden="true"
          />
          {t("Refresh")}
        </Button>
        <Button asChild variant="outline">
          <a
            href={buildHash("nodes", { node: item.nodeId })}
            aria-label={t("Open node details")}
            onClick={onClose}
          >
            {t("Open node details")}
          </a>
        </Button>
      </DialogFooter>
    </>
  )
}

/**
 * Always-visible summary of queued/running batches. The parent fetches the
 * active batches directly (status=queued and status=running) rather than
 * deriving them from the status-filtered Batches list, so a filter can never
 * hide an active batch or stop the 3s polling loop while one exists.
 */
function RunningBatchStrip({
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

function JobCounts({ job }: { job: InspectionJob }) {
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

function JobProgress({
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

function ScheduleSwitch({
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

function scheduleIntervalLabel(intervalSec: number) {
  if (intervalSec % 60 === 0) {
    return t("{minutes} min", { minutes: intervalSec / 60 })
  }
  return t("{seconds} s", { seconds: intervalSec })
}

/**
 * Node inspection batches and schedules. The parent owns the selected batch
 * id so the selection survives tab switches through the URL.
 */
export function InspectionCenter({
  jobId,
  active,
  section = "all",
  onSelectJob,
  onOpenLogs,
  initialCreateOpen = false,
  initialScope = "",
  onMutated,
}: {
  jobId: string
  active: boolean
  section?: "tasks" | "logs" | "all"
  onSelectJob: (id: string) => void
  onOpenLogs?: (id: string) => void
  initialCreateOpen?: boolean
  initialScope?: string
  onMutated?: () => void
}) {
  const showTasks = section === "all" || section === "tasks"
  const showLogs = section === "all" || section === "logs"
  const [jobs, setJobs] = useState<InspectionJob[]>([])
  const [jobsLoading, setJobsLoading] = useState(true)
  const [jobsLoadingMore, setJobsLoadingMore] = useState(false)
  const [jobsHasMore, setJobsHasMore] = useState(false)
  const [jobsError, setJobsError] = useState<string | null>(null)
  // The Batches card can be server-filtered, but the running strip must always
  // see every queued/running batch. This snapshot is fetched directly by
  // status (queued + running) and never derived from the filtered list.
  const [activeJobs, setActiveJobs] = useState<InspectionJob[]>([])
  const [jobStatusFilter, setJobStatusFilter] =
    useState<JobStatusFilter>("all")
  const [logQuery, setLogQuery] = useState("")
  const visibleJobs = useMemo(() => {
    const needle = logQuery.trim().toLocaleLowerCase()
    if (!needle) return jobs
    return jobs.filter(
      (job) =>
        job.name.toLocaleLowerCase().includes(needle) ||
        job.id.toLocaleLowerCase().includes(needle),
    )
  }, [jobs, logQuery])
  const visibleJobCount = useProgressiveCount(visibleJobs.length)
  const [detail, setDetail] = useState<InspectionJobDetail | null>(null)
  const [detailLoading, setDetailLoading] = useState(false)
  const [itemsLoadingMore, setItemsLoadingMore] = useState(false)
  const [detailError, setDetailError] = useState<{
    jobId: string
    message: string
  } | null>(null)
  const [schedules, setSchedules] = useState<InspectionSchedule[]>([])
  const [schedulesLoading, setSchedulesLoading] = useState(true)
  const [schedulesError, setSchedulesError] = useState<string | null>(null)
  const [notice, setNotice] = useState<string | null>(null)
  const [actionError, setActionError] = useState<string | null>(null)
  const [createOpen, setCreateOpen] = useState(initialCreateOpen)
  const [createInitialScope, setCreateInitialScope] = useState(initialScope)
  const [quickScope, setQuickScope] = useState(initialScope || "enabled:true")
  const [quickProfile, setQuickProfile] = useState<"full" | "speed" | "unlock">("full")
  const [quickRunning, setQuickRunning] = useState(false)
  const [scheduleEditorOpen, setScheduleEditorOpen] = useState(false)
  const [scheduleInitialScope, setScheduleInitialScope] = useState("")
  const [editingSchedule, setEditingSchedule] =
    useState<InspectionSchedule | null>(null)
  const [busyAction, setBusyAction] = useState<string | null>(null)
  const [confirmRequest, setConfirmRequest] = useState<ConfirmRequest | null>(
    null,
  )
  const [focusJobId, setFocusJobId] = useState<string | null>(null)
  const [detailRequest, setDetailRequest] = useState<{
    item: InspectionJobItem
    trigger: HTMLElement
  } | null>(null)

  const jobIdRef = useRef(jobId)
  useEffect(() => {
    jobIdRef.current = jobId
  }, [jobId])

  useEffect(() => {
    if (!initialCreateOpen && !initialScope) return
    let active = true
    queueMicrotask(() => {
      if (!active) return
      if (initialScope) setCreateInitialScope(initialScope)
      if (initialCreateOpen) setCreateOpen(true)
    })
    return () => {
      active = false
    }
  }, [initialCreateOpen, initialScope])
  const jobsRef = useRef<InspectionJob[]>([])
  useEffect(() => {
    jobsRef.current = jobs
  }, [jobs])
  const jobStatusFilterRef = useRef<JobStatusFilter>("all")
  const detailRef = useRef<InspectionJobDetail | null>(null)
  useEffect(() => {
    detailRef.current = detail
  }, [detail])
  const jobsSeqRef = useRef(0)
  const activeJobsSeqRef = useRef(0)
  const detailSeqRef = useRef(0)
  const jobsLoadingMoreRef = useRef(false)
  const itemsLoadingMoreRef = useRef(false)
  const autoSelectedRef = useRef(false)
  const detailTitleRef = useRef<HTMLHeadingElement | null>(null)
  const stripTitleRef = useRef<HTMLDivElement | null>(null)
  const newScheduleButtonRef = useRef<HTMLButtonElement | null>(null)
  const scheduleSectionRef = useRef<HTMLElement | null>(null)
  const jobButtonRefs = useRef(new Map<string, HTMLButtonElement>())

  // Independent of the Batches status filter: the running strip and polling
  // read queued + running directly, so switching to completed/failed can never
  // hide an active batch or stop the loop.
  const loadActiveJobs = useCallback(async () => {
    const seq = ++activeJobsSeqRef.current
    try {
      const result = await listInspectionJobs({
        status: "queued,running",
        limit: ACTIVE_JOBS_LIMIT * 2,
      })
      if (seq !== activeJobsSeqRef.current) return
      const active = result.jobs ?? []
      setActiveJobs(
        mergeActiveJobs(
          active.filter((job) => job.status === "queued"),
          active.filter((job) => job.status === "running"),
        ),
      )
    } catch {
      // Keep the last snapshot. A failed active-list request must not make the
      // strip claim there is nothing running; the next poll retries.
    }
  }, [])

  const loadJobs = useCallback(
    async (
      silent = false,
      append = false,
      options: { status?: JobStatusFilter; replace?: boolean } = {},
    ) => {
      const status = options.status ?? jobStatusFilterRef.current
      const replace = options.replace ?? false
      const seq = ++jobsSeqRef.current
      const loadedCount = jobsRef.current.length
      const limit = append
        ? JOBS_PAGE_SIZE
        : silent
          ? Math.min(Math.max(loadedCount, JOBS_PAGE_SIZE), MAX_JOBS_REQUEST)
          : JOBS_PAGE_SIZE
      const offset = append ? loadedCount : 0

      if (append) {
        jobsLoadingMoreRef.current = true
        setJobsLoadingMore(true)
      } else if (!silent) {
        setJobsLoading(true)
      }
      try {
        const data = await listInspectionJobs({
          limit,
          offset,
          ...(status === "all" ? {} : { status }),
        })
        if (seq !== jobsSeqRef.current) return
        const incoming = data.jobs ?? []
        setJobs((current) => {
          if (append) {
            const seen = new Set(current.map((job) => job.id))
            return [
              ...current,
              ...incoming.filter((job) => !seen.has(job.id)),
            ]
          }
          // A server-side status filter is authoritative: do not carry rows
          // from a previous filter or from a status that no longer matches.
          if (status !== "all" || replace) return incoming
          const seen = new Set(incoming.map((job) => job.id))
          const preserved = current.filter((job) => !seen.has(job.id))
          return [...incoming, ...preserved]
        })
        if (append || !silent) {
          setJobsHasMore(incoming.length >= JOBS_PAGE_SIZE)
        }
        setJobsError(null)
      } catch (err) {
        if (seq !== jobsSeqRef.current) return
        const message =
          err instanceof Error
            ? err.message
            : t("Failed to load inspection batches")
        if (append) {
          setActionError(message)
        } else if (!silent) {
          setJobsError(message)
        }
      } finally {
        if (append) {
          jobsLoadingMoreRef.current = false
          setJobsLoadingMore(false)
        } else if (!silent) {
          setJobsLoading(false)
        }
      }
    },
    [],
  )

  const loadDetail = useCallback(
    async (
      id: string,
      options: { silent?: boolean; merge?: boolean; reloadAll?: boolean } = {},
    ) => {
      if (!id) {
        setDetail(null)
        setDetailError(null)
        setDetailLoading(false)
        return
      }
      const silent = options.silent ?? false
      const merge = options.merge ?? false
      const reloadAll = options.reloadAll ?? false
      const seq = ++detailSeqRef.current
      const loadedRows =
        detailRef.current?.id === id ? detailRef.current.items.length : 0
      const itemLimit =
        merge || reloadAll
          ? Math.min(Math.max(loadedRows, ITEM_PAGE_SIZE), MAX_ITEM_REQUEST)
          : ITEM_PAGE_SIZE

      if (!silent) setDetailLoading(true)
      try {
        let data = await getInspectionJob(id, {
          itemLimit,
          itemOffset: 0,
        })
        if (seq !== detailSeqRef.current || jobIdRef.current !== id) return
        if (reloadAll && loadedRows > data.items.length) {
          // Explicit Refresh refreshes every row the user has expanded, not
          // just the first page the 3s polling loop covers. Sequential 500-row
          // pages keep the request count proportional to what is on screen.
          const items = [...data.items]
          for (
            let offset = data.items.length;
            offset < loadedRows;
            offset += MAX_ITEM_REQUEST
          ) {
            const page = await getInspectionJob(id, {
              itemLimit: Math.min(MAX_ITEM_REQUEST, loadedRows - offset),
              itemOffset: offset,
            })
            if (seq !== detailSeqRef.current || jobIdRef.current !== id) return
            items.push(...page.items)
            if (page.items.length === 0) break
          }
          data = { ...data, items }
          setDetail(data)
        } else if (merge) {
          setDetail((current) => {
            if (!current || current.id !== id) return data
            // Keep rows beyond the refreshed first page; polling must never
            // shrink a list the user already expanded.
            const seen = new Set(data.items.map((item) => item.id))
            const preserved = current.items.filter(
              (item) => !seen.has(item.id),
            )
            return { ...data, items: [...data.items, ...preserved] }
          })
        } else {
          setDetail(data)
        }
        setDetailError(null)
      } catch (err) {
        if (seq !== detailSeqRef.current || jobIdRef.current !== id) return
        if (!silent) {
          setDetailError({
            jobId: id,
            message:
              err instanceof Error ? err.message : t("Failed to load batch"),
          })
        }
      } finally {
        if (!silent) setDetailLoading(false)
      }
    },
    [],
  )

  const loadMoreDetail = useCallback(async (id: string) => {
    const current = detailRef.current
    if (!current || current.id !== id) return
    const offset = current.items.length
    if (offset >= current.total) return
    const seq = ++detailSeqRef.current
    itemsLoadingMoreRef.current = true
    setItemsLoadingMore(true)
    try {
      const data = await getInspectionJob(id, {
        itemLimit: ITEM_PAGE_SIZE,
        itemOffset: offset,
      })
      if (seq !== detailSeqRef.current || jobIdRef.current !== id) return
      setDetail((previous) => {
        if (!previous || previous.id !== id) return previous
        const seen = new Set(previous.items.map((item) => item.id))
        const appended = data.items.filter((item) => !seen.has(item.id))
        return { ...data, items: [...previous.items, ...appended] }
      })
      setDetailError(null)
    } catch (err) {
      if (seq === detailSeqRef.current && jobIdRef.current === id) {
        setActionError(
          inspectionErrorMessage(err, t("Failed to load more items")),
        )
      }
    } finally {
      itemsLoadingMoreRef.current = false
      setItemsLoadingMore(false)
    }
  }, [])

  const loadSchedules = useCallback(async (silent = false) => {
    if (!silent) setSchedulesLoading(true)
    try {
      const data = await listInspectionSchedules()
      setSchedules(data.schedules ?? [])
      setSchedulesError(null)
    } catch (err) {
      if (!silent) {
        setSchedulesError(
          err instanceof Error ? err.message : t("Failed to load schedules"),
        )
      }
    } finally {
      if (!silent) setSchedulesLoading(false)
    }
  }, [])

  useEffect(() => {
    let active = true
    queueMicrotask(() => {
      if (!active) return
      void loadJobs()
      void loadActiveJobs()
      void loadSchedules()
    })
    return () => {
      active = false
    }
  }, [loadJobs, loadActiveJobs, loadSchedules])

  // First load without a job parameter selects the newest batch, matching the
  // existing unlock-plan behavior. A deep link keeps its explicit selection.
  useEffect(() => {
    if (jobId || autoSelectedRef.current) return
    const first = jobs[0]
    if (!first) return
    autoSelectedRef.current = true
    onSelectJob(first.id)
  }, [jobId, jobs, onSelectJob])

  useEffect(() => {
    detailSeqRef.current += 1
    itemsLoadingMoreRef.current = false
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setItemsLoadingMore(false)
      // Drop the previous batch immediately so its name, status, and actions can
      // never be shown or triggered while the new detail request is in flight.
      setDetail(null)
      setDetailError(null)
      if (!jobId) {
        setDetailLoading(false)
        return
      }
      setDetailLoading(true)
      void loadDetail(jobId)
    })
    return () => {
      active = false
    }
  }, [jobId, loadDetail])

  // Focus a freshly created batch link once the create dialog has closed. The
  // short delay lets Radix restore focus to the dialog trigger first.
  useEffect(() => {
    if (!focusJobId || createOpen) return
    let cancelled = false
    let attempts = 0
    const attempt = () => {
      if (cancelled) return
      const target = jobButtonRefs.current.get(focusJobId)
      if (target?.isConnected) {
        target.focus()
        setFocusJobId(null)
        return
      }
      if (attempts < 20) {
        attempts += 1
        window.setTimeout(attempt, 50)
        return
      }
      detailTitleRef.current?.focus()
      setFocusJobId(null)
    }
    const timer = window.setTimeout(attempt, 180)
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [focusJobId, createOpen, jobs])

  // Render and act only on a detail that belongs to the batch selected in the
  // URL, even during the render before the effect above runs.
  const selectedDetail = detail && detail.id === jobId ? detail : null
  // A page of results is 100 rows across ten columns; painting the first screen
  // and appending the rest keeps the batch switch responsive.
  const visibleItemCount = useProgressiveCount(selectedDetail?.items.length ?? 0)
  const selectedDetailError =
    detailError && detailError.jobId === jobId ? detailError.message : null
  // The strip always reflects the unfiltered active snapshot, never the
  // status-filtered Batches list. The last-completed hint may come from the
  // visible list; it is secondary information only.
  const lastFinishedAt = jobs.reduce<string | undefined>((latest, job) => {
    if (!job.finishedAt) return latest
    if (!latest) return job.finishedAt
    return new Date(job.finishedAt).getTime() > new Date(latest).getTime()
      ? job.finishedAt
      : latest
  }, undefined)
  const listHasActive = activeJobs.some(isActiveJob)
  const selectedHasActive = selectedDetail
    ? isActiveJob(selectedDetail)
    : false
  const hasActive = listHasActive || selectedHasActive

  // Polling only runs while this tab is visible. It stops as soon as no batch
  // is queued or running; a finished batch never keeps the loop alive.
  useEffect(() => {
    if (!active || !hasActive) return
    let stopped = false
    let timer: number | null = null

    const tick = async () => {
      if (stopped) return
      if (document.visibilityState === "visible") {
        const selectedId = jobIdRef.current
        const tasks: Array<Promise<void>> = [loadActiveJobs()]
        if (!jobsLoadingMoreRef.current) tasks.push(loadJobs(true))
        if (selectedId && !itemsLoadingMoreRef.current) {
          tasks.push(loadDetail(selectedId, { silent: true, merge: true }))
        }
        await Promise.all(tasks)
      }
      if (!stopped) timer = window.setTimeout(tick, AUTO_REFRESH_MS)
    }

    const handleVisibility = () => {
      if (stopped || document.visibilityState !== "visible") return
      if (timer !== null) window.clearTimeout(timer)
      void tick()
    }

    timer = window.setTimeout(tick, AUTO_REFRESH_MS)
    document.addEventListener("visibilitychange", handleVisibility)
    return () => {
      stopped = true
      if (timer !== null) window.clearTimeout(timer)
      document.removeEventListener("visibilitychange", handleVisibility)
    }
  }, [active, hasActive, loadActiveJobs, loadJobs, loadDetail])

  // Terminal batch states are announced from the event stream rather than from
  // the polled list, so the toast fires once per real transition instead of on
  // every reconcile.
  const announceJobOutcome = (status: string) => {
    switch (status) {
      case "completed":
        toast.success(t("Inspection batch finished"))
        return
      case "partial":
        toast.warning(t("Inspection batch finished with errors"))
        return
      case "failed":
        toast.error(t("Inspection batch failed"))
        return
      case "cancelled":
        toast.info(t("Inspection batch cancelled"))
        return
      default:
        return
    }
  }

  // The stream refreshes the batch list, running strip and open detail as soon
  // as an item finishes. Polling above still reconciles when it is unavailable.
  useInspectionEvents(
    (event) => {
      if (!active) return
      if (event.type === "inspection.job" && event.status) {
        announceJobOutcome(event.status)
      }
      if (document.visibilityState !== "visible") return
      if (event.type === "inspection.schedule") {
        void loadSchedules(true)
        return
      }
      void loadActiveJobs()
      if (!jobsLoadingMoreRef.current) void loadJobs(true)
      const selectedId = jobIdRef.current
      if (selectedId && !itemsLoadingMoreRef.current) {
        void loadDetail(selectedId, { silent: true, merge: true })
      }
    },
    { enabled: active },
  )

  const selectJob = (id: string) => {
    setActionError(null)
    setNotice(null)
    onSelectJob(id)
  }

  const changeJobStatusFilter = (status: JobStatusFilter) => {
    if (status === jobStatusFilter) return
    // Update the ref in the same tick so a polling request cannot re-issue the
    // previous filter while this list request is in flight.
    jobStatusFilterRef.current = status
    setJobStatusFilter(status)
    setActionError(null)
    setNotice(null)
    // The running strip and polling use their own active snapshot; only the
    // Batches list is affected by this filter.
    void loadJobs(false, false, { status, replace: true })
  }

  const handleJobCreated = (job: InspectionJob) => {
    setActionError(null)
    setNotice(t('Detection task "{name}" started.', { name: job.name }))
    if (section === "tasks" && onOpenLogs) {
      onOpenLogs(job.id)
    } else {
      onSelectJob(job.id)
    }
    setFocusJobId(job.id)
    void loadJobs(true)
    void loadActiveJobs()
    onMutated?.()
  }

  const handleCancelQueued = (
    job: InspectionJob,
    returnFocus: HTMLElement | null = detailTitleRef.current,
  ) => {
    setConfirmRequest({
      title: t('Cancel queued items in "{name}"?', { name: job.name }),
      description: t(
        "Only queued items are cancelled. Items already running continue to completion.",
      ),
      confirmLabel: t("Cancel not started"),
      destructive: false,
      returnFocus,
      action: () => void performCancelQueued(job),
    })
  }

  const performCancelQueued = async (job: InspectionJob) => {
    const cancelledSelected = jobIdRef.current === job.id
    setBusyAction(`cancel:${job.id}`)
    setActionError(null)
    setNotice(null)
    try {
      const updated = await cancelInspectionJob(job.id)
      // Reload the server-filtered list and the independent active snapshot
      // instead of patching one row: under a "Queued" filter the cancelled
      // batch must disappear immediately, and the strip must drop jobs that
      // are no longer active.
      await Promise.all([
        loadJobs(false, false, {
          status: jobStatusFilterRef.current,
          replace: true,
        }),
        loadActiveJobs(),
        cancelledSelected
          ? loadDetail(updated.id, { merge: true })
          : Promise.resolve(),
      ])
      setNotice(t("Queued items cancelled."))
      // The confirm dialog's trigger may be gone after the reload, so move
      // focus to a stable heading instead of letting it fall to <body>.
      window.requestAnimationFrame(() => {
        const target = cancelledSelected
          ? detailTitleRef.current
          : stripTitleRef.current
        target?.focus()
      })
    } catch (err) {
      setActionError(
        inspectionErrorMessage(err, t("Failed to cancel batch")),
      )
    } finally {
      setBusyAction(null)
    }
  }

  const performDeleteJob = async (job: InspectionJob) => {
    const deletedSelected = jobIdRef.current === job.id
    setBusyAction(`delete:${job.id}`)
    setActionError(null)
    setNotice(null)
    try {
      await deleteInspectionJob(job.id)
      if (deletedSelected) {
        selectJob("")
      }
      await Promise.all([
        loadJobs(false, false, {
          status: jobStatusFilterRef.current,
          replace: true,
        }),
        loadActiveJobs(),
      ])
      onMutated?.()
      setNotice(t('Deleted detection log "{name}".', { name: job.name }))
    } catch (err) {
      setActionError(
        inspectionErrorMessage(err, t("Failed to delete detection log")),
      )
    } finally {
      setBusyAction(null)
    }
  }

  const requestDeleteJob = (job: InspectionJob) => {
    setConfirmRequest({
      title: t('Delete detection log "{name}"?', { name: job.name }),
      description: t("The batch and its node item records are removed permanently; node state is unchanged."),
      confirmLabel: t("Confirm delete"),
      destructive: true,
      returnFocus: document.activeElement instanceof HTMLElement ? document.activeElement : null,
      action: () => void performDeleteJob(job),
    })
  }

  const performCleanupJobs = async (mode: "finished" | "failed") => {
    setBusyAction(`cleanup:${mode}`)
    setActionError(null)
    setNotice(null)
    try {
      const res = await cleanupInspectionJobs(mode)
      selectJob("")
      await Promise.all([
        loadJobs(false, false, {
          status: jobStatusFilterRef.current,
          replace: true,
        }),
        loadActiveJobs(),
      ])
      onMutated?.()
      setNotice(
        res.deleted > 0
          ? t("Cleanup removed {count} detection log records.", { count: res.deleted })
          : t("There are no historical detection logs to clean up."),
      )
    } catch (err) {
      setActionError(
        inspectionErrorMessage(err, t("Failed to clean up detection logs")),
      )
    } finally {
      setBusyAction(null)
    }
  }

  const requestCleanupJobs = (mode: "finished" | "failed") => {
    const isFailedOnly = mode === "failed"
    setConfirmRequest({
      title: isFailedOnly
        ? t("Clean up failed and cancelled logs?")
        : t("Clear all finished detection logs?"),
      description: isFailedOnly
        ? t("Failed, partially failed and cancelled batch records are removed; running batches are unaffected.")
        : t("All completed, partially failed, failed and cancelled batch records are removed; running batches are unaffected."),
      confirmLabel: isFailedOnly ? t("Clean up failed logs") : t("Clear log history"),
      destructive: true,
      returnFocus: document.activeElement instanceof HTMLElement ? document.activeElement : null,
      action: () => void performCleanupJobs(mode),
    })
  }

  const handleRetryFailed = async (job: InspectionJob) => {
    if (jobIdRef.current !== job.id) return
    setBusyAction(`retry:${job.id}`)
    setActionError(null)
    setNotice(null)
    try {
      const nodeIds = await collectFailedNodeIds(job)
      if (nodeIds.length === 0) {
        setNotice(t("No failed items to retry."))
        return
      }
      const created = await createInspectionJob({
        name: retryJobName(job.name),
        nodeIds,
        checks: job.checks,
      })
      setNotice(
        t('Retry batch "{name}" created.', { name: created.name }),
      )
      onSelectJob(created.id)
      setFocusJobId(created.id)
      void loadJobs(true)
      void loadActiveJobs()
      onMutated?.()
    } catch (err) {
      setActionError(
        inspectionErrorMessage(err, t("Failed to retry failed items")),
      )
    } finally {
      setBusyAction(null)
    }
  }

  const handleRunSchedule = async (schedule: InspectionSchedule) => {
    setBusyAction(`run:${schedule.id}`)
    setActionError(null)
    setNotice(null)
    try {
      const result = await runInspectionSchedule(schedule.id)
      setSchedules((current) =>
        current.map((item) =>
          item.id === result.schedule.id ? result.schedule : item,
        ),
      )
      setNotice(t('Detection task "{name}" started.', { name: result.job.name }))
      onMutated?.()
      if (section === "tasks" && onOpenLogs) {
        onOpenLogs(result.job.id)
      } else {
        onSelectJob(result.job.id)
      }
      setFocusJobId(result.job.id)
      void loadJobs(true)
      void loadActiveJobs()
    } catch (err) {
      setActionError(
        inspectionErrorMessage(err, t("Failed to run schedule")),
      )
    } finally {
      setBusyAction(null)
    }
  }

  const handleToggleSchedule = async (
    schedule: InspectionSchedule,
    enabled: boolean,
  ) => {
    setBusyAction(`toggle:${schedule.id}`)
    setActionError(null)
    setNotice(null)
    try {
      const updated = await updateInspectionSchedule(schedule.id, { enabled })
      setSchedules((current) =>
        current.map((item) => (item.id === updated.id ? updated : item)),
      )
      setNotice(t("Schedule updated."))
      onMutated?.()
    } catch (err) {
      setActionError(
        inspectionErrorMessage(err, t("Failed to update schedule")),
      )
    } finally {
      setBusyAction(null)
    }
  }

  const handleDeleteSchedule = (schedule: InspectionSchedule) => {
    setConfirmRequest({
      title: t('Delete "{name}"?', { name: schedule.name }),
      description: t(
        "The schedule and its future runs are removed. Existing batches are kept.",
      ),
      confirmLabel: t("Delete schedule"),
      returnFocus: newScheduleButtonRef.current,
      action: () => void performDeleteSchedule(schedule),
    })
  }

  const performDeleteSchedule = async (schedule: InspectionSchedule) => {
    setActionError(null)
    setNotice(null)
    try {
      await deleteInspectionSchedule(schedule.id)
      setSchedules((current) =>
        current.filter((item) => item.id !== schedule.id),
      )
      setNotice(t("Schedule deleted."))
      onMutated?.()
    } catch (err) {
      setActionError(
        inspectionErrorMessage(err, t("Failed to delete schedule")),
      )
    }
  }

  const openCreateSchedule = (prefillScope = "") => {
    setEditingSchedule(null)
    setScheduleInitialScope(prefillScope)
    setScheduleEditorOpen(true)
    requestAnimationFrame(() => {
      scheduleSectionRef.current?.scrollIntoView({
        behavior: "smooth",
        block: "nearest",
      })
    })
  }

  const openEditSchedule = (schedule: InspectionSchedule) => {
    setEditingSchedule(schedule)
    setScheduleInitialScope("")
    setScheduleEditorOpen(true)
    requestAnimationFrame(() => {
      scheduleSectionRef.current?.scrollIntoView({
        behavior: "smooth",
        block: "nearest",
      })
    })
  }

  const handleScheduleSaved = (
    schedule: InspectionSchedule,
    created: boolean,
  ) => {
    setScheduleEditorOpen(false)
    setEditingSchedule(null)
    setSchedules((current) =>
      created
        ? [...current, schedule]
        : current.map((item) => (item.id === schedule.id ? schedule : item)),
    )
    setActionError(null)
    setNotice(created ? t("Schedule created.") : t("Schedule updated."))
    void loadSchedules(true)
    onMutated?.()
  }

  const refreshAll = () => {
    void loadJobs()
    void loadActiveJobs()
    void loadSchedules()
    const selectedId = jobIdRef.current
    if (selectedId) void loadDetail(selectedId, { reloadAll: true })
  }

  const loadMoreItems = () => {
    const current = detailRef.current
    if (!current || current.id !== jobIdRef.current) return
    void loadMoreDetail(current.id)
  }

  const [quickMatchCount, setQuickMatchCount] = useState<number | null>(null)
  const [quickMatchLoading, setQuickMatchLoading] = useState(false)

  useEffect(() => {
    if (!showTasks || !active) return
    let alive = true
    const timer = window.setTimeout(() => {
      setQuickMatchLoading(true)
      getNodeStats(quickScope.trim() || "enabled:true")
        .then((res) => {
          if (alive) setQuickMatchCount(res.total)
        })
        .catch(() => {
          if (alive) setQuickMatchCount(null)
        })
        .finally(() => {
          if (alive) setQuickMatchLoading(false)
        })
    }, 180)
    return () => {
      alive = false
      window.clearTimeout(timer)
    }
  }, [quickScope, showTasks, active])

  const handleQuickRun = async () => {
    const scopeExpr = quickScope.trim() || "enabled:true"
    const profile = QUICK_PROFILES.find((item) => item.id === quickProfile) ?? QUICK_PROFILES[0]
    setQuickRunning(true)
    setActionError(null)
    setNotice(null)
    try {
      const created = await createInspectionJob({
        name: `${t(profile.label)} · ${defaultBatchTime()}`,
        scope: scopeExpr,
        checks: profile.checks,
      })
      handleJobCreated(created)
    } catch (err) {
      setActionError(inspectionErrorMessage(err, t("Failed to create batch")))
    } finally {
      setQuickRunning(false)
    }
  }

  return (
    <div className="min-w-0 space-y-5">
      {showLogs ? (
        <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
          <p className="text-sm text-ink-2">
            {t("Every detection run is logged here with per-node status, error details, and retry actions.")}
          </p>
          <div className="flex flex-wrap gap-2">
            <Button
              variant="outline"
              size="sm"
              onClick={refreshAll}
              disabled={jobsLoading}
              aria-busy={jobsLoading}
            >
              <RefreshCw className={cn("size-4", jobsLoading && "animate-spin")} />
              {t("Refresh")}
            </Button>
            <Button variant="outline" size="sm" onClick={() => setCreateOpen(true)}>
              <Plus className="size-4" />
              {t("Run detection")}
            </Button>
          </div>
        </div>
      ) : null}

      {showTasks ? (
        <section className="space-y-3 border-b border-border/70 pb-5">
          {/* Primary CTA and mode pills front-and-center */}
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex flex-wrap items-center gap-3">
              <h2 className="flex items-center gap-2 text-sm font-semibold text-foreground">
                <Sparkles className="size-4 text-primary" aria-hidden="true" />
                {t("One-click node check")}
              </h2>
              <div
                role="group"
                aria-label={t("Check mode:")}
                className="inline-flex flex-wrap items-center rounded-lg bg-muted/60 p-0.5 text-xs"
              >
                {QUICK_PROFILES.map((mode) => {
                  const ModeIcon = QUICK_PROFILE_ICONS[mode.id]
                  const activeMode = quickProfile === mode.id
                  return (
                    <button
                      key={mode.id}
                      type="button"
                      aria-pressed={activeMode}
                      onClick={() => setQuickProfile(mode.id)}
                      className={cn(
                        "inline-flex items-center gap-1.5 rounded-md px-2.5 py-1.5 font-medium transition-colors",
                        activeMode
                          ? "bg-background text-foreground shadow-[var(--shadow-sm)]"
                          : "text-muted-foreground hover:text-foreground",
                      )}
                    >
                      <ModeIcon
                        className={cn(
                          "size-3.5",
                          activeMode ? "text-primary" : "text-muted-foreground",
                        )}
                        aria-hidden="true"
                      />
                      <span>{t(mode.label)}</span>
                      <span className="font-mono text-[10px] opacity-65">
                        ({mode.checks.length})
                      </span>
                    </button>
                  )
                })}
              </div>
              <Button
                type="button"
                size="default"
                className="h-9 px-4 font-semibold"
                disabled={quickRunning}
                aria-busy={quickRunning}
                onClick={() => void handleQuickRun()}
              >
                {quickRunning ? (
                  <Loader2 className="size-4 animate-spin" />
                ) : (
                  <Play className="size-4" />
                )}
                {t("Start check now")}
              </Button>
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => {
                  setCreateInitialScope(quickScope.trim() || "enabled:true")
                  setCreateOpen(true)
                }}
              >
                <SlidersHorizontal className="size-4" />
                {t("Custom checks")}
              </Button>
            </div>
          </div>

          <p className="text-xs text-muted-foreground">
            {t(
              (QUICK_PROFILES.find((item) => item.id === quickProfile) ?? QUICK_PROFILES[0])
                .description,
            )}
          </p>

          <details className="rounded-lg border border-hairline bg-sunken/40 px-3 py-2">
            <summary className="flex cursor-pointer flex-wrap items-center gap-x-2.5 gap-y-1 text-xs text-muted-foreground select-none">
              <SlidersHorizontal className="size-3.5" aria-hidden="true" />
              <span className="font-medium text-foreground">
                {t("Scope & concurrency settings")}
              </span>
              <span className="font-mono text-[11px]">
                {quickMatchLoading
                  ? t("Counting…")
                  : quickMatchCount !== null
                    ? t("Matched {count} nodes", { count: quickMatchCount })
                    : t("Up to 5,000 nodes")}
              </span>
              {quickScope.trim() !== "" && quickScope.trim() !== "enabled:true" ? (
                <code className="rounded bg-muted/70 px-1.5 py-0.5 font-mono text-[11px] text-foreground">
                  {quickScope.trim()}
                </code>
              ) : null}
            </summary>

            <div className="space-y-3 pt-3">
              <DetectionScopePicker
                flat
                value={quickScope}
                onChange={setQuickScope}
              />

              <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                <Button
                  type="button"
                  variant="ghost"
                  size="xs"
                  className="ml-auto"
                  onClick={() => openCreateSchedule(quickScope.trim() || "enabled:true")}
                >
                  <CalendarClock className="size-3.5" />
                  {t("Schedule for scope")}
                </Button>
              </div>

            </div>
          </details>
        </section>
      ) : null}

      {actionError ? (
        <p role="alert" className="text-sm text-destructive">
          {actionError}
        </p>
      ) : null}
      {notice ? (
        <p role="status" aria-live="polite" className="text-sm text-status-success">
          {notice}
        </p>
      ) : null}

      {!(showTasks && !showLogs) || activeJobs.length > 0 ? (
        <RunningBatchStrip
          jobs={activeJobs}
          lastFinishedAt={lastFinishedAt}
          titleRef={stripTitleRef}
          busyAction={busyAction}
          onView={(id) => (section === "tasks" && onOpenLogs ? onOpenLogs(id) : selectJob(id))}
          onCancel={handleCancelQueued}
        />
      ) : null}

      {showLogs ? (
      <div className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-border/70 bg-muted/20 px-4 py-2.5">
          <div className="flex flex-wrap items-center gap-4 text-xs">
            <span className="text-muted-foreground">
              {t("Loaded batches")} <strong className="font-mono text-foreground">{jobs.length}</strong>
            </span>
            <span className="text-muted-foreground">
              {t("Running")} <strong className="font-mono text-status-warning">{jobs.filter(isActiveJob).length}</strong>
            </span>
            <span className="text-muted-foreground">
              {t("Completed")} <strong className="font-mono text-status-success">{jobs.filter((j) => j.status === "completed").length}</strong>
            </span>
            <span className="text-muted-foreground">
              {t("Failed / cancelled")} <strong className="font-mono text-status-danger">{jobs.filter((j) => j.status === "failed" || j.status === "partial" || j.status === "cancelled").length}</strong>
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-7 px-2.5 text-xs"
              disabled={busyAction !== null || jobs.every(isActiveJob)}
              onClick={() => requestCleanupJobs("failed")}
            >
              {busyAction === "cleanup:failed" ? (
                <Loader2 className="mr-1.5 size-3.5 animate-spin" />
              ) : (
                <Trash2 className="mr-1.5 size-3.5 text-muted-foreground" />
              )}
              {t("Clean up failed logs")}
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-7 px-2.5 text-xs text-destructive hover:bg-destructive/10 hover:text-destructive"
              disabled={busyAction !== null || jobs.every(isActiveJob)}
              onClick={() => requestCleanupJobs("finished")}
            >
              {busyAction === "cleanup:finished" ? (
                <Loader2 className="mr-1.5 size-3.5 animate-spin" />
              ) : (
                <Trash2 className="mr-1.5 size-3.5" />
              )}
              {t("Clear log history")}
            </Button>
          </div>
        </div>

      <div className="grid min-w-0 gap-6 xl:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]">
        {/* Left flat hairline log list */}
        <div className="min-w-0 space-y-3 xl:border-r xl:border-border/70 xl:pr-6">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-sm font-semibold text-foreground">{t("Detection logs")}</h2>
            <div className="relative w-full sm:max-w-xs">
              <Search
                className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground"
                aria-hidden="true"
              />
              <Input
                value={logQuery}
                onChange={(event) => setLogQuery(event.target.value)}
                placeholder={t("Search batches…")}
                aria-label={t("Search batches")}
                className="h-8 pl-9 text-xs"
              />
            </div>
            <div
              role="group"
              aria-label={t("Filter logs by status")}
              className="flex flex-wrap gap-1"
            >
              {JOB_STATUS_FILTERS.map((status) => {
                const selected = jobStatusFilter === status
                return (
                  <button
                    key={status}
                    type="button"
                    aria-pressed={selected}
                    onClick={() => changeJobStatusFilter(status)}
                    className={cn(
                      "rounded-md px-2 py-0.5 text-xs transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring",
                      selected
                        ? "bg-primary/12 font-medium text-primary"
                        : "text-muted-foreground hover:bg-muted/60 hover:text-foreground",
                    )}
                  >
                    {status === "all" ? t("All") : t(STATUS_META[status].label)}
                  </button>
                )
              })}
            </div>
          </div>

          <div>
            {jobsError && jobs.length > 0 ? (
              <p role="alert" className="mb-2 text-sm text-destructive">
                {jobsError}
              </p>
            ) : null}
            {jobsLoading && jobs.length === 0 ? (
              <p role="status" className="py-6 text-sm text-ink-2">
                {t("Loading batches…")}
              </p>
            ) : jobsError && jobs.length === 0 ? (
              <div className="space-y-2 py-4">
                <p role="alert" className="text-sm text-destructive">
                  {jobsError}
                </p>
                <Button variant="outline" size="sm" onClick={() => void loadJobs()}>
                  {t("Retry")}
                </Button>
              </div>
            ) : jobs.length === 0 ? (
              <div className="space-y-3 border-y border-hairline py-8 text-center">
                <p className="text-sm text-ink-2">
                  {jobStatusFilter === "all"
                    ? t("No inspection batches yet. Create one to inspect nodes.")
                    : t("No batches match this status filter.")}
                </p>
                {jobStatusFilter === "all" ? (
                  <Button size="sm" onClick={() => setCreateOpen(true)}>
                    <Plus className="size-4" />{t("New batch")}</Button>
                ) : (
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => changeJobStatusFilter("all")}
                  >
                    {t("Clear filter")}
                  </Button>
                )}
              </div>
            ) : (
              <>
                {visibleJobs.length === 0 ? (
                  <p className="border-y border-hairline py-6 text-center text-sm text-muted-foreground">
                    {t("No batches match the search.")}
                  </p>
                ) : null}
                <ul
                  aria-label={t("Batches")}
                  className="divide-y divide-border/60 border-y border-border/70"
                >
                  {visibleJobs.slice(0, visibleJobCount).map((job) => {
                    const selected = job.id === jobId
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
                          onClick={() => selectJob(job.id)}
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
                                    requestDeleteJob(job)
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
                  })}
                </ul>
                {jobsHasMore ? (
                  <Button
                    variant="ghost"
                    size="sm"
                    className="mt-2 w-full"
                    onClick={() => void loadJobs(false, true)}
                    disabled={jobsLoadingMore}
                    aria-busy={jobsLoadingMore}
                  >
                    {jobsLoadingMore ? (
                      <Loader2 className="size-4 animate-spin" />
                    ) : (
                      <Plus className="size-4" />
                    )}
                    {t("Load more batches")}
                  </Button>
                ) : null}
              </>
            )}
          </div>
        </div>

        {/* Right flat hairline log detail pane */}
        <div className="min-w-0 space-y-3">
          <div className="flex min-w-0 items-center justify-between gap-2 border-b border-border/70 pb-2.5">
            <h2
              ref={detailTitleRef}
              tabIndex={selectedDetail ? -1 : undefined}
              className="min-w-0 flex-1 truncate text-sm font-semibold text-foreground outline-none focus-visible:ring-2 focus-visible:ring-ring"
              title={selectedDetail?.name}
            >
              {selectedDetail?.name ?? t("Log details")}
            </h2>
            {selectedDetail ? (
              <div className="flex shrink-0 items-center gap-2">
                <StatusBadge status={selectedDetail.status} />
                {!isActiveJob(selectedDetail) ? (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="h-7 px-2 text-xs text-destructive hover:bg-destructive/10 hover:text-destructive"
                    disabled={busyAction !== null}
                    onClick={() => requestDeleteJob(selectedDetail)}
                  >
                    {busyAction === `delete:${selectedDetail.id}` ? (
                      <Loader2 className="mr-1 size-3.5 animate-spin" />
                    ) : (
                      <Trash2 className="mr-1 size-3.5" />
                    )}
                    {t("Delete")}
                  </Button>
                ) : null}
              </div>
            ) : null}
          </div>
          <div className="min-w-0">
            {!jobId ? (
              <p className="text-sm text-ink-2">
                {t("Select a batch to view its items.")}
              </p>
            ) : detailLoading && !selectedDetail ? (
              <p role="status" className="text-sm text-ink-2">
                {t("Loading batch…")}
              </p>
            ) : selectedDetailError ? (
              <div className="space-y-2">
                <p role="alert" className="text-sm text-destructive">
                  {selectedDetailError}
                </p>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => void loadDetail(jobId)}
                >
                  {t("Retry")}
                </Button>
              </div>
            ) : selectedDetail ? (
              <div className="min-w-0 space-y-3">
                <JobProgress job={selectedDetail} />
                <dl className="grid grid-cols-2 gap-x-3 gap-y-2 text-xs sm:grid-cols-4">
                  <div>
                    <dt className="text-ink-2">{t("Total")}</dt>
                    <dd className="font-mono tabular-nums">
                      {selectedDetail.total}
                    </dd>
                  </div>
                  <div>
                    <dt className="text-ink-2">{t("Created")}</dt>
                    <dd>{formatDateTime(selectedDetail.createdAt)}</dd>
                  </div>
                  <div>
                    <dt className="text-ink-2">{t("Started")}</dt>
                    <dd>{formatDateTime(selectedDetail.startedAt)}</dd>
                  </div>
                  <div>
                    <dt className="text-ink-2">{t("Finished")}</dt>
                    <dd>{formatDateTime(selectedDetail.finishedAt)}</dd>
                  </div>
                </dl>
                <div className="space-y-1 text-xs">
                  <p className="break-all text-ink-2">
                    <span className="font-medium text-foreground">{t("Scope")}:</span>{" "}
                    <span className="font-mono">
                      {selectedDetail.scopeExpression || "—"}
                    </span>
                  </p>
                  <p className="text-ink-2">
                    <span className="font-medium text-foreground">{t("Checks")}:</span>{" "}
                    {selectedDetail.checks.length > 0
                      ? selectedDetail.checks
                          .map((id) => t(inspectionCheckLabel(id)))
                          .join(", ")
                      : "—"}
                  </p>
                </div>
                <div className="flex flex-wrap gap-2">
                  {selectedDetail.queued > 0 ? (
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => handleCancelQueued(selectedDetail)}
                      disabled={busyAction === `cancel:${selectedDetail.id}`}
                      aria-busy={busyAction === `cancel:${selectedDetail.id}`}
                    >
                      {busyAction === `cancel:${selectedDetail.id}` ? (
                        <Loader2 className="size-4 animate-spin" />
                      ) : (
                        <XCircle className="size-4" />
                      )}
                      {t("Cancel not started")}
                    </Button>
                  ) : null}
                  {selectedDetail.failed > 0 ? (
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => void handleRetryFailed(selectedDetail)}
                      disabled={busyAction === `retry:${selectedDetail.id}`}
                      aria-busy={busyAction === `retry:${selectedDetail.id}`}
                    >
                      {busyAction === `retry:${selectedDetail.id}` ? (
                        <Loader2 className="size-4 animate-spin" />
                      ) : (
                        <RotateCcw className="size-4" />
                      )}
                      {t("Retry failed items")}
                    </Button>
                  ) : null}
                </div>

                {selectedDetail.items.length === 0 ? (
                  <p className="rounded-lg border border-hairline px-3 py-6 text-center text-sm text-ink-2">
                    {t("No items in this batch.")}
                  </p>
                ) : (
                  <div
                    role="region"
                    tabIndex={0}
                    aria-label={t("Batch items")}
                    className="max-h-[420px] min-w-0 overflow-auto rounded-lg border outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
                  >
                    <table className="w-full min-w-[640px] table-fixed text-left text-sm">
                      <caption className="sr-only">{t("Batch items")}</caption>
                      <thead className="nh-table-head sticky top-0 z-[1] bg-sunken/90">
                        <tr>
                          <th scope="col" className="w-[18%] px-3 py-2 font-medium">
                            {t("Node")}
                          </th>
                          <th scope="col" className="w-[9%] px-3 py-2 font-medium">
                            {t("Status")}
                          </th>
                          <th scope="col" className="w-[18%] px-3 py-2 font-medium">
                            {t("Error")}
                          </th>
                          <th scope="col" className="w-[12%] px-3 py-2 font-medium">
                            {t("Link")}
                          </th>
                          <th scope="col" className="w-[15%] px-3 py-2 font-medium">
                            {t("Started")}
                          </th>
                          <th scope="col" className="w-[15%] px-3 py-2 font-medium">
                            {t("Finished")}
                          </th>
                          <th scope="col" className="w-[13%] px-3 py-2 font-medium">
                            {t("Details")}
                          </th>
                        </tr>
                      </thead>
                      <tbody>
                        {selectedDetail.items.slice(0, visibleItemCount).map((item) => (
                          <tr
                            key={item.id}
                            className="nh-table-row border-b border-hairline align-top last:border-0 t-color"
                          >
                            <td className="min-w-0 px-3 py-2">
                              <p
                                className="truncate text-xs font-medium"
                                title={item.nodeName || item.nodeId}
                              >
                                {item.nodeName || item.nodeId}
                              </p>
                              <p
                                className="truncate font-mono text-[10px] text-ink-2"
                                title={item.nodeServer || undefined}
                              >
                                {item.nodeServer || "—"}
                              </p>
                            </td>
                            <td className="px-3 py-2">
                              <StatusBadge status={item.status} />
                            </td>
                            <td className="min-w-0 px-3 py-2 text-xs text-ink-2">
                              {item.errorCode ? (
                                <p
                                  className="truncate font-mono text-[11px]"
                                  title={item.errorCode}
                                >
                                  {item.errorCode}
                                </p>
                              ) : null}
                              {item.errorMessage ? (
                                <p
                                  className="line-clamp-2 break-words"
                                  title={item.errorMessage}
                                >
                                  {item.errorMessage}
                                </p>
                              ) : !item.errorCode ? (
                                "—"
                              ) : null}
                            </td>
                            <td className="px-2 py-2">
                              <a
                                href={buildHash("nodes", { node: item.nodeId })}
                                className="inline-block max-w-full truncate text-xs text-primary underline-offset-4 hover:underline"
                                aria-label={t("View node {name}", {
                                  name: item.nodeName || item.nodeId,
                                })}
                              >
                                {t("View node")}
                              </a>
                            </td>
                            <td className="px-3 py-2 text-xs text-ink-2">
                              <span className="block break-words">
                                {formatDateTime(item.startedAt)}
                              </span>
                            </td>
                            <td className="px-3 py-2 text-xs text-ink-2">
                              <span className="block break-words">
                                {formatDateTime(item.finishedAt)}
                              </span>
                            </td>
                            <td className="px-3 py-2">
                              <Button
                                variant="outline"
                                size="sm"
                                aria-label={t(
                                  "View inspection details for {name}",
                                  { name: item.nodeName || item.nodeId },
                                )}
                                onClick={(event) =>
                                  setDetailRequest({
                                    item,
                                    trigger: event.currentTarget,
                                  })
                                }
                              >
                                {t("Details")}
                              </Button>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
                <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-ink-2">
                  <span>
                    {t("Showing {shown} of {total} items", {
                      shown: selectedDetail.items.length,
                      total: selectedDetail.total,
                    })}
                  </span>
                  {selectedDetail.items.length < selectedDetail.total ? (
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={loadMoreItems}
                      disabled={itemsLoadingMore}
                      aria-busy={itemsLoadingMore}
                    >
                      {itemsLoadingMore ? (
                        <Loader2 className="size-4 animate-spin" />
                      ) : (
                        <Plus className="size-4" />
                      )}
                      {t("Load more items")}
                    </Button>
                  ) : null}
                </div>
              </div>
            ) : (
              <p className="py-6 text-sm text-ink-2">
                {t("Select a batch to view its items.")}
              </p>
            )}
          </div>
        </div>
      </div>
      </div>
      ) : null}

      {showTasks ? (
        <section ref={scheduleSectionRef} className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-baseline gap-2.5">
              <h2 className="flex items-center gap-2 text-sm font-semibold text-foreground">
                <CalendarClock className="size-4 text-primary" aria-hidden="true" />
                {t("Scheduled detection policies")}
                <span className="font-mono text-xs font-normal text-muted-foreground">
                  ({schedules.length})
                </span>
              </h2>
              <span className="text-xs text-muted-foreground">
                {t("Run latency, unlock, or IP checks automatically on a fixed schedule.")}
              </span>
            </div>
            <Button
              ref={newScheduleButtonRef}
              size="sm"
              variant="outline"
              onClick={() => openCreateSchedule()}
              disabled={scheduleEditorOpen}
            >
              <Plus className="size-4" />
              {t("New schedule")}
            </Button>
          </div>

          {scheduleEditorOpen ? (
            <ScheduleEditor
              key={editingSchedule?.id ?? "new-schedule"}
              schedule={editingSchedule}
              initialScope={scheduleInitialScope}
              onCancel={() => {
                setScheduleEditorOpen(false)
                setEditingSchedule(null)
                setScheduleInitialScope("")
              }}
              onSaved={handleScheduleSaved}
            />
          ) : null}

          {schedulesLoading ? (
            <p role="status" className="py-6 text-sm text-ink-2">
              {t("Loading schedules…")}
            </p>
          ) : schedulesError ? (
            <div className="flex items-center justify-between gap-3 border-y border-destructive/30 bg-destructive/5 px-3 py-3">
              <p role="alert" className="text-sm text-destructive">
                {schedulesError}
              </p>
              <Button
                variant="outline"
                size="sm"
                onClick={() => void loadSchedules()}
              >
                {t("Retry")}
              </Button>
            </div>
          ) : schedules.length === 0 ? (
            <div className="flex flex-col items-center justify-center gap-2 border-y border-hairline py-10 text-center">
              <CalendarClock className="size-6 text-muted-foreground/50" aria-hidden="true" />
              <p className="text-sm font-medium text-foreground">
                {t("No scheduled detection policies yet")}
              </p>
              <p className="max-w-md text-xs text-muted-foreground">
                {t("Create a schedule to automatically refresh node latency, region, and unlock status.")}
              </p>
              <Button
                size="sm"
                variant="ghost"
                onClick={() => openCreateSchedule()}
                className="mt-1 text-primary hover:text-primary"
              >
                <Plus className="size-4" />
                {t("New schedule")}
              </Button>
            </div>
          ) : (
            <ul
              aria-label={t("Inspection schedules")}
              className="divide-y divide-border/60 border-y border-border/70"
            >
              {schedules.map((schedule) => (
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
                        onToggle={(enabled) =>
                          void handleToggleSchedule(schedule, enabled)
                        }
                      />
                    </div>
                    <div className="min-w-0 flex-1 space-y-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <button
                          type="button"
                          onClick={() => openEditSchedule(schedule)}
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
                          {scheduleIntervalLabel(schedule.intervalSec)}
                        </span>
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
                    </div>
                    <ScheduleActions
                      schedule={schedule}
                      busy={busyAction === `run:${schedule.id}`}
                      onRun={() => void handleRunSchedule(schedule)}
                      onEdit={() => openEditSchedule(schedule)}
                      onDelete={() => handleDeleteSchedule(schedule)}
                    />
                  </div>
                </li>
              ))}
            </ul>
          )}
        </section>
      ) : null}

      <JobCreateDialog
        open={createOpen}
        initialScope={createInitialScope}
        onOpenChange={(next) => {
          setCreateOpen(next)
          if (!next) setCreateInitialScope("")
        }}
        onCreated={handleJobCreated}
      />
      <ConfirmDialog
        request={confirmRequest}
        onOpenChange={(open) => {
          if (!open) setConfirmRequest(null)
        }}
      />
      <ItemInspectionDialog
        request={detailRequest}
        onClose={() => setDetailRequest(null)}
      />
    </div>
  )
}

function ScheduleActions({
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
