import { useEffect, useId, useRef, useState } from "react"
import { AlertTriangle, RefreshCw } from "lucide-react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { InspectionStatusBadge } from "@/components/ui/inspection-status-badge"
import {
  listNodeInspectionRuns,
  listNodeInspections,
  type Inspection,
  type InspectionJobItem,
} from "@/lib/api"
import { formatDateTime } from "@/lib/format"
import { t } from "@/lib/i18n"
import { inspectionCheckLabel } from "@/lib/inspection-checks"
import { buildHash } from "@/lib/use-url-state"
import { cn } from "@/lib/utils"
import { inspectionDataText } from "./inspection-format"
import { inspectionErrorMessage } from "./inspection-helpers"
import { StatusBadge } from "./inspection-status-badge"

export function ItemInspectionDialog({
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
