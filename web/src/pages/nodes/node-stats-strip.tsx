import { Loader2 } from "lucide-react"

import { Button } from "@/components/ui/button"
import { MetricsStrip, type MetricItem } from "@/components/ui/metrics-strip"
import type { NodeStats } from "@/lib/api"
import { t } from "@/lib/i18n"
import { nodeCountLabel } from "@/pages/nodes/node-query-helpers"

function statValue(value: number | undefined): string {
  return value == null ? "—" : value.toLocaleString()
}

export interface NodeStatsStripProps {
  stats: NodeStats | null | undefined
  loading: boolean
  error: string | null
  onRetry: () => void
  totalCount: number | null
}

/**
 * The compact stats block above the node list: one MetricsStrip row plus the
 * error line and filtered-catalog note. Extracted from nodes-page so the page
 * keeps only list logic.
 */
export function NodeStatsStrip({ stats, loading, error, onRetry, totalCount }: NodeStatsStripProps) {
  const items: MetricItem[] = [
    { key: "enabled", label: t("Valid nodes"), value: statValue(stats?.enabled), hint: t("Enabled") },
    { key: "healthy", label: t("Healthy nodes"), value: statValue(stats?.healthy), hint: t("Last probe OK"), tone: "success" },
    { key: "unavailable", label: t("Unavailable"), value: statValue(stats?.unavailable), hint: t("Probe failed or dead/archived"), tone: "danger" },
    { key: "pending", label: t("Pending check"), value: statValue(stats?.pending), hint: t("Never probed"), tone: "warning" },
    { key: "noConclusion", label: t("No conclusion"), value: statValue(stats?.noConclusion), hint: t("Probed but no verdict") },
  ]
  return (
    <div className="space-y-2">
      <MetricsStrip busy={loading} items={items} />
      {error ? (
        <div role="alert" className="flex flex-wrap items-center gap-2 text-xs text-destructive">
          <span>
            {t("Failed to load node statistics")}: {error}
          </span>
          <Button variant="ghost" size="xs" onClick={onRetry} disabled={loading} aria-busy={loading}>
            {loading ? <Loader2 className="size-3 animate-spin" /> : null}
            {t("Retry")}
          </Button>
        </div>
      ) : null}
      <p className="text-xs text-muted-foreground">
        {t("Counted over the full filtered catalog ({nodes}).", {
          nodes: nodeCountLabel(totalCount),
        })}
      </p>
    </div>
  )
}
