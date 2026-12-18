import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react"
import {
  CalendarClock,
  Loader2,
  Plus,
  RefreshCw,
  RotateCcw,
  SlidersHorizontal,
  Trash2,
  XCircle,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import {
  ConfirmDialog,
  type ConfirmRequest,
} from "@/components/ui/confirm-dialog"

import {
  cancelInspectionJob,
  cleanupInspectionJobs,
  createInspectionJob,
  deleteInspectionJob,
  deleteInspectionSchedule,
  getInspectionJob,

  listInspectionJobs,
  listInspectionSchedules,
  runInspectionSchedule,
  updateInspectionSchedule,
  type InspectionJob,
  type InspectionJobDetail,
  type InspectionJobItem,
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
import {
  inspectionErrorMessage,
} from "./inspection-helpers"

import {
  collectFailedNodeIds,
  AUTO_REFRESH_MS,
  ITEM_PAGE_SIZE,
  MAX_ITEM_REQUEST,
  JOBS_PAGE_SIZE,
  MAX_JOBS_REQUEST,
  ACTIVE_JOBS_LIMIT,
  isActiveJob,
  mergeActiveJobs,
  retryJobName,
  type JobStatusFilter,
} from "@/pages/detection/inspection-format"
import { StatusBadge } from "@/pages/detection/inspection-status-badge"
import { ItemInspectionDialog } from "@/pages/detection/item-inspection-dialog"
import { JobProgress, RunningBatchStrip } from "@/pages/detection/inspection-job-widgets"
import { ScheduleRow } from "@/pages/detection/schedule-row"
import { BatchFilterBar } from "@/pages/detection/batch-filter-bar"
import { InspectionJobRow } from "@/pages/detection/inspection-job-row"

export function InspectionCenter({
  jobId,
  active,
  section,
  onSelectJob,
  onOpenLogs,
  initialCreateOpen = false,
  initialScope = "",
  onMutated,
}: {
  jobId: string
  active: boolean
  section: "tasks" | "logs"
  onSelectJob: (id: string) => void
  onOpenLogs?: (id: string) => void
  initialCreateOpen?: boolean
  initialScope?: string
  onMutated?: () => void
}) {
  const showTasks = section === "tasks"
  const showLogs = section === "logs"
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
      // A due schedule just created its batch and advanced next_run_at.
      if (event.type === "inspection.job" && event.scheduleId) {
        void loadSchedules(true)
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

  const openCreateSchedule = () => {
    setEditingSchedule(null)
    setScheduleInitialScope("")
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

  return (
    <div className="min-w-0 space-y-5">
      {showLogs ? (
        <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-end">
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
        <div className="flex flex-wrap items-center justify-between gap-2">
          <p className="text-sm text-ink-2">
            {t("Run a batch of checks across the nodes in scope, or schedule them to repeat.")}
          </p>
          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                setCreateInitialScope("enabled:true")
                setCreateOpen(true)
              }}
            >
              <SlidersHorizontal className="size-4" />
              {t("Custom checks")}
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => setCreateOpen(true)}
            >
              <Plus className="size-4" />
              {t("Run detection")}
            </Button>
          </div>
        </div>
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

      {showLogs || activeJobs.length > 0 ? (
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
          <BatchFilterBar
            query={logQuery}
            onQueryChange={setLogQuery}
            statusFilter={jobStatusFilter}
            onStatusFilterChange={changeJobStatusFilter}
          />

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
                  {visibleJobs.slice(0, visibleJobCount).map((job) => (
                    <InspectionJobRow
                      key={job.id}
                      job={job}
                      selected={job.id === jobId}
                      jobButtonRefs={jobButtonRefs}
                      busyAction={busyAction}
                      onSelect={selectJob}
                      onRequestDelete={requestDeleteJob}
                    />
                  ))}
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
        <section
          ref={scheduleSectionRef}
          className="space-y-3 rounded-xl border border-line bg-sunken/60 p-4"
        >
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
                <ScheduleRow
                  key={schedule.id}
                  schedule={schedule}
                  busyAction={busyAction}
                  onToggle={(item, enabled) => void handleToggleSchedule(item, enabled)}
                  onOpenEdit={openEditSchedule}
                  onRun={(item) => void handleRunSchedule(item)}
                  onDelete={handleDeleteSchedule}
                />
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
