import { lazy, Suspense, useCallback, useEffect, useRef, useState } from "react"
import {
  CalendarClock,
  ClipboardCheck,
  FileText,
  RefreshCw,
  SlidersHorizontal,
  Tags,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { PageHeader } from "@/components/ui/page-header"
import { Skeleton } from "@/components/ui/skeleton"
import {
  listDetectionTargets,
  listInspectionJobs,
  listInspectionSchedules,
} from "@/lib/api"
import { useI18n } from "@/lib/i18n"
import { choiceParam, textParam, useUrlState } from "@/lib/use-url-state"
import { cn } from "@/lib/utils"

const InspectionCenter = lazy(() =>
  import("@/pages/detection/inspection-center").then((m) => ({
    default: m.InspectionCenter,
  })),
)
const DetectionTargetsPanel = lazy(() =>
  import("@/components/detection-targets-panel").then((m) => ({
    default: m.DetectionTargetsPanel,
  })),
)
const TagRulesPage = lazy(() =>
  import("@/pages/tag-rules-page").then((m) => ({
    default: m.TagRulesPage,
  })),
)

function DetectionTabFallback() {
  return (
    <div className="space-y-4" aria-busy="true">
      <Skeleton className="h-10 w-full" />
      <Skeleton className="h-56 w-full" />
    </div>
  )
}

const DETECTION_TABS = ["tasks", "tags", "logs", "targets"] as const
type DetectionTab = (typeof DETECTION_TABS)[number]

interface DetectionOverviewStats {
  activeJobs: number
  totalJobs: number
  enabledSchedules: number
  totalSchedules: number
  totalTargets: number
}

export function DetectionPage() {
  const { t } = useI18n()
  const [urlState, setUrlState] = useUrlState("detection", {
    dtab: choiceParam(DETECTION_TABS, "tasks"),
    job: textParam(),
    new: textParam(),
    draftQ: textParam(),
  })
  const [stats, setStats] = useState<DetectionOverviewStats>({
    activeJobs: 0,
    totalJobs: 0,
    enabledSchedules: 0,
    totalSchedules: 0,
    totalTargets: 0,
  })
  const [refreshing, setRefreshing] = useState(false)
  const [summaryError, setSummaryError] = useState(false)
  const clearedInitialFlags = useRef(false)

  const loadSummary = useCallback(async () => {
    setRefreshing(true)
    try {
      const [jobsRes, schedRes, targetRes] = await Promise.allSettled([
        listInspectionJobs({ limit: 50 }),
        listInspectionSchedules(),
        listDetectionTargets(),
      ])
      const jobs =
        jobsRes.status === "fulfilled" ? (jobsRes.value.jobs ?? []) : []
      const schedules =
        schedRes.status === "fulfilled"
          ? (schedRes.value.schedules ?? [])
          : []
      const cats =
        targetRes.status === "fulfilled" ? targetRes.value.categories : undefined
      const totalTargets = cats
        ? (cats.unlock?.length ?? 0) +
          (cats.region?.length ?? 0) +
          (cats.ip_profile?.length ?? 0) +
          (cats.latency?.length ?? 0)
        : 0
      setStats({
        activeJobs: jobs.filter(
          (j) => j.status === "queued" || j.status === "running",
        ).length,
        totalJobs: jobs.length,
        enabledSchedules: schedules.filter((s) => s.enabled).length,
        totalSchedules: schedules.length,
        totalTargets,
      })
      setSummaryError(
        jobsRes.status === "rejected" ||
          schedRes.status === "rejected" ||
          targetRes.status === "rejected",
      )
    } finally {
      setRefreshing(false)
    }
  }, [])

  // Consume one-shot deep-link flags after the child has mounted with them, so
  // closing a dialog does not reopen it on the next visit.
  useEffect(() => {
    if (clearedInitialFlags.current) return
    if (urlState.new !== "1" && !urlState.draftQ) return
    clearedInitialFlags.current = true
    const timer = window.setTimeout(() => setUrlState({ new: "", draftQ: "" }), 0)
    return () => window.clearTimeout(timer)
  }, [urlState.new, urlState.draftQ, setUrlState])

  // Keep the summary fresh when switching tabs (child mutations become visible
  // the next time the operator looks at the header).
  useEffect(() => {
    queueMicrotask(() => void loadSummary())
  }, [urlState.dtab, loadSummary])

  const tabs: Array<{
    id: DetectionTab
    label: string
    icon: typeof ClipboardCheck
    count?: number
    highlight?: boolean
  }> = [
    {
      id: "tasks",
      label: "Detection policies",
      icon: ClipboardCheck,
      count: stats.totalSchedules > 0 ? stats.totalSchedules : undefined,
    },
    {
      id: "tags",
      label: "Classification & tags",
      icon: Tags,
    },
    {
      id: "logs",
      label: "Detection logs",
      icon: FileText,
      count: stats.activeJobs > 0 ? stats.activeJobs : stats.totalJobs || undefined,
      highlight: stats.activeJobs > 0,
    },
    {
      id: "targets",
      label: "Detection targets",
      icon: SlidersHorizontal,
      count: stats.totalTargets > 0 ? stats.totalTargets : undefined,
    },
  ]

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("Detection")}
        description={t(
          "Run one-click speed, IP, and unlock checks, schedule auto-detection policies, and review execution logs.",
        )}
        actions={
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => void loadSummary()}
            disabled={refreshing}
          >
            <RefreshCw
              className={cn("size-3.5", refreshing && "animate-spin")}
              aria-hidden="true"
            />
            {t("Refresh")}
          </Button>
        }
      />

      {/* Flat Linear/OpenStatus-style 1px hairline metric strip (zero card boxes) */}
      <div className="grid grid-cols-2 border-y border-border/70 sm:grid-cols-4 sm:divide-x sm:divide-border/70">
        <div className="flex flex-col gap-1 px-4 py-3 first:pl-1">
          <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
            <span
              className={cn(
                "size-1.5 rounded-full",
                stats.activeJobs > 0
                  ? "bg-status-info"
                  : "bg-status-success",
              )}
              aria-hidden="true"
            />
            {t("Running tasks")}
          </span>
          <div className="flex items-baseline gap-2">
            <span className="font-mono text-2xl font-semibold tabular-nums tracking-tight text-foreground">
              {stats.activeJobs}
            </span>
            <span className="truncate text-[11px] text-muted-foreground">
              {stats.activeJobs > 0
                ? t("Executing in background")
                : t("Idle · ready to run")}
            </span>
          </div>
        </div>

        <div className="flex flex-col gap-1 px-4 py-3">
          <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
            <CalendarClock className="size-3 text-muted-foreground/80" aria-hidden="true" />
            {t("Auto policies")}
          </span>
          <div className="flex items-baseline gap-2">
            <span className="font-mono text-2xl font-semibold tabular-nums tracking-tight text-foreground">
              {stats.enabledSchedules}
              <span className="text-sm font-normal text-muted-foreground">
                /{stats.totalSchedules}
              </span>
            </span>
            <span className="truncate text-[11px] text-muted-foreground">
              {t("Enabled / total schedules")}
            </span>
          </div>
        </div>

        <div className="flex flex-col gap-1 border-t border-border/70 px-4 py-3 sm:border-t-0">
          <span className="text-xs text-muted-foreground">
            {t("Recent check logs")}
          </span>
          <div className="flex items-baseline gap-2">
            <span className="font-mono text-2xl font-semibold tabular-nums tracking-tight text-foreground">
              {stats.totalJobs}
            </span>
            <span className="truncate text-[11px] text-muted-foreground">
              {t("Latest 50 runs")}
            </span>
          </div>
        </div>

        <div className="flex flex-col gap-1 border-t border-border/70 px-4 py-3 sm:border-t-0">
          <span className="text-xs text-muted-foreground">
            {t("Check endpoints")}
          </span>
          <div className="flex items-baseline gap-2">
            <span className="font-mono text-2xl font-semibold tabular-nums tracking-tight text-foreground">
              {stats.totalTargets}
            </span>
            <span className="truncate text-[11px] text-muted-foreground">
              {t("Unlock · Region · IP · Latency")}
            </span>
          </div>
        </div>
      </div>

      {/* Linear / GitHub style flat underline navigation tabs */}
      <div className="space-y-6">
        <div
          role="tablist"
          aria-label={t("Detection sections")}
          className="flex items-center gap-6 border-b border-border/80"
        >
          {tabs.map((tab) => {
            const Icon = tab.icon
            const active = urlState.dtab === tab.id
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => setUrlState({ dtab: tab.id })}
                className={cn(
                  "-mb-px inline-flex items-center gap-2 border-b-2 pb-2.5 text-sm font-medium transition-colors",
                  active
                    ? "border-primary text-foreground"
                    : "border-transparent text-muted-foreground hover:border-border hover:text-foreground",
                )}
              >
                <Icon className="size-4 shrink-0" aria-hidden="true" />
                <span>{t(tab.label)}</span>
                {tab.count !== undefined ? (
                  <span
                    className={cn(
                      "rounded-full px-1.5 py-0.5 font-mono text-[11px] leading-none tabular-nums",
                      tab.highlight
                        ? "badge-info"
                        : active
                          ? "bg-primary/10 text-primary"
                          : "bg-muted text-muted-foreground",
                    )}
                  >
                    {tab.count}
                  </span>
                ) : null}
              </button>
            )
          })}
        </div>

        {summaryError ? (
          <div
            role="alert"
            className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-status-warning/40 bg-status-warning/10 px-3 py-2 text-xs text-status-warning"
          >
            <span>{t("Some detection summary data could not be loaded.")}</span>
            <Button variant="outline" size="xs" onClick={() => void loadSummary()} disabled={refreshing}>
              {t("Retry")}
            </Button>
          </div>
        ) : null}

        <Suspense fallback={<DetectionTabFallback />}>
          {urlState.dtab === "tasks" ? (
            <InspectionCenter
              section="tasks"
              jobId={urlState.job}
              active
              onSelectJob={(job) => setUrlState({ job })}
              onOpenLogs={(job) => setUrlState({ dtab: "logs", job })}
              initialCreateOpen={urlState.new === "1"}
              initialScope={urlState.draftQ}
              onMutated={() => void loadSummary()}
            />
          ) : urlState.dtab === "logs" ? (
            <InspectionCenter
              section="logs"
              jobId={urlState.job}
              active
              onSelectJob={(job) => setUrlState({ job })}
              initialCreateOpen={urlState.new === "1"}
              initialScope={urlState.draftQ}
              onMutated={() => void loadSummary()}
            />
          ) : urlState.dtab === "tags" ? (
            <TagRulesPage embedded />
          ) : (
            <DetectionTargetsPanel />
          )}
        </Suspense>
      </div>
    </div>
  )
}
