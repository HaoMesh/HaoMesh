import { useCallback, useEffect, useState } from "react"
import { Activity, Lock, RefreshCw, ShieldAlert } from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import {
  getRoutingAnalytics,
  type PolicyGroupHealthStat,
  type RoutingAnalyticsSummary,
} from "@/lib/api"
import { useI18n } from "@/lib/i18n"
import { cn } from "@/lib/utils"

function statusDotClass(status: PolicyGroupHealthStat["status"]): string {
  switch (status) {
    case "ok":
    case "direct":
      return "bg-status-success"
    case "degraded":
      return "bg-status-warning"
    case "fail_closed_reject":
    case "reject":
    case "empty":
      return "bg-status-danger"
  }
}

export function RoutingAnalyticsStrip({
  templateId,
  onSelectGroup,
}: {
  templateId?: string
  onSelectGroup?: (groupName: string) => void
}) {
  const { t } = useI18n()
  const [data, setData] = useState<RoutingAnalyticsSummary | null>(null)
  const [loading, setLoading] = useState(false)
  const [selectedId, setSelectedId] = useState<string | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const next = await getRoutingAnalytics(templateId)
      setData(next)
    } catch {
      // Non-blocking telemetry panel
    } finally {
      setLoading(false)
    }
  }, [templateId])

  useEffect(() => {
    let active = true
    queueMicrotask(() => {
      if (!active) return
      void load()
    })
    return () => {
      active = false
    }
  }, [load])

  if (!data && loading) {
    return null
  }
  if (!data) {
    return null
  }

  const selectedGroup = data.groups.find((g) => g.id === selectedId) ?? null

  return (
    <Card className="p-3.5 shadow-none">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-3 text-xs">
          <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
            <Activity className="size-3.5 text-primary" aria-hidden="true" />
            {t("Routing & Fail-Closed health")}
          </span>
          <span className="font-mono text-[11px] tabular-nums text-muted-foreground">
            {t("Groups")}:{" "}
            <strong className="text-foreground">
              {data.healthyGroups}/{data.totalGroups}
            </strong>
          </span>
          <span className="font-mono text-[11px] tabular-nums text-muted-foreground">
            {t("Rules")}: <strong className="text-foreground">{data.enabledRules}</strong>
          </span>
          {data.failClosedTriggeredCount > 0 ? (
            <Badge variant="outline" className="badge-danger text-[10px]">
              <ShieldAlert className="mr-1 size-3" aria-hidden="true" />
              {t("Fail-Closed active")}: {data.failClosedTriggeredCount}
            </Badge>
          ) : (
            <Badge variant="outline" className="badge-success text-[10px]">
              {t("Fail-Closed standby")} · 0 {t("blocked")}
            </Badge>
          )}
          {data.riskBlockedNodes > 0 ? (
            <Badge variant="outline" className="badge-warning text-[10px]">
              {t("Risk-blocked quarantined")}: {data.riskBlockedNodes}
            </Badge>
          ) : null}
        </div>
        <Button
          type="button"
          variant="ghost"
          size="xs"
          disabled={loading}
          onClick={() => void load()}
        >
          <RefreshCw className={cn("size-3.5", loading && "animate-spin")} aria-hidden="true" />
          {t("Refresh")}
        </Button>
      </div>

      {data.groups.length > 0 ? (
        <div className="mt-2.5 flex flex-wrap gap-1.5">
          {data.groups.map((g) => {
            const active = selectedId === g.id
            return (
              <button
                key={g.id}
                type="button"
                onClick={() => {
                  setSelectedId(active ? null : g.id)
                  onSelectGroup?.(g.name)
                }}
                className={cn(
                  "inline-flex items-center gap-1.5 rounded-md border px-2 py-1 text-[11px] transition-colors",
                  active
                    ? "border-primary bg-primary/10 text-foreground"
                    : "border-hairline bg-sunken/40 text-muted-foreground hover:border-border hover:text-foreground",
                )}
              >
                <span
                  className={cn("size-1.5 shrink-0 rounded-full", statusDotClass(g.status))}
                  aria-hidden="true"
                />
                <span className="font-medium text-foreground">{g.name}</span>
                {g.pinNodeId || g.pinChainId ? (
                  <Lock className="size-2.5 text-primary" aria-hidden="true" />
                ) : null}
                <span className="font-mono text-[10px] tabular-nums">
                  {g.status === "direct"
                    ? "DIRECT"
                    : g.status === "reject"
                      ? "REJECT"
                      : g.status === "fail_closed_reject"
                        ? "0 · REJECT"
                        : `${g.healthyCount}/${g.totalMatched}`}
                </span>
                {g.ruleCount > 0 ? (
                  <span className="text-[10px] opacity-70">· {g.ruleCount}R</span>
                ) : null}
              </button>
            )
          })}
        </div>
      ) : null}

      {selectedGroup ? (
        <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2 border-t border-hairline pt-2 text-[11px] text-muted-foreground">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-medium text-foreground">{selectedGroup.name}</span>
            <span className="font-mono">
              {selectedGroup.type}
              {selectedGroup.strategy ? ` (${selectedGroup.strategy})` : ""}
            </span>
            {selectedGroup.boundAccount ? (
              <Badge variant="outline" className="text-[10px]">
                {t("Account")}: {selectedGroup.boundAccount}
              </Badge>
            ) : null}
            {selectedGroup.riskBlockedCount > 0 ? (
              <span className="text-status-warning">
                {t("Quarantined")}: {selectedGroup.riskBlockedCount}
              </span>
            ) : null}
          </div>
          <div className="truncate font-mono text-[11px]">
            {selectedGroup.status === "fail_closed_reject"
              ? t("Zero healthy exits; Fail-Closed REJECT active.")
              : selectedGroup.sampleNodes.length > 0
                ? `${t("Exits")}: ${selectedGroup.sampleNodes.join(", ")}`
                : "—"}
          </div>
        </div>
      ) : null}
    </Card>
  )
}
