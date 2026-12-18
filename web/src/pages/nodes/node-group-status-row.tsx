import { Loader2 } from "lucide-react"
import type { ReactNode } from "react"

import { Button } from "@/components/ui/button"
import { t } from "@/lib/i18n"
import type { NodeGroupDimension } from "@/lib/api"
import {
  GROUP_STATUS_HEIGHT,
  nodeGroupValueLabel,
  type NodeGroupRowsState,
} from "@/pages/nodes/node-query-helpers"

export interface NodeGroupStatusRowProps {
  groupKey: string
  rowKey: string
  flatIndex: number
  start: number
  template: string
  minWidth: number
  colCount: number
  groupBy: NodeGroupDimension | ""
  state?: NodeGroupRowsState
  loadedRows: number
  onRetryFirstPage: (groupKey: string) => void
  onRetryLoadMore: (groupKey: string) => void
  onLoadMore: (groupKey: string, focusAfterLoad?: boolean) => void
}

/**
 * Status row inside a grouped table: loading, retry, empty or load-more for one
 * group bucket. Extracted from the nodes page so the page keeps list
 * orchestration only.
 */
export function NodeGroupStatusRow({
  groupKey,
  rowKey,
  flatIndex,
  start,
  template,
  minWidth,
  colCount,
  groupBy,
  state,
  loadedRows,
  onRetryFirstPage,
  onRetryLoadMore,
  onLoadMore,
}: NodeGroupStatusRowProps) {
  const label = groupBy ? nodeGroupValueLabel(groupBy as NodeGroupDimension, groupKey) : groupKey
  const loading = !state || state.loading
  let content: ReactNode = null
  if (loading && loadedRows === 0) {
    content = (
      <span role="status" className="inline-flex items-center gap-2">
        <Loader2 className="size-3.5 animate-spin" aria-hidden="true" />
        {t("Loading group…")}
      </span>
    )
  } else if (state?.error && loadedRows === 0) {
    content = (
      <span className="flex min-w-0 flex-wrap items-center gap-2">
        <span role="alert" className="min-w-0 truncate text-destructive">
          {state.error}
        </span>
        <Button
          variant="outline"
          size="xs"
          data-group-retry={groupKey}
          onClick={() => onRetryFirstPage(groupKey)}
        >
          {t("Retry")}
        </Button>
      </span>
    )
  } else if (loadedRows === 0) {
    content = (
      <span className="text-muted-foreground">
        {state && state.rows.length > 0
          ? t("No loaded nodes in this group")
          : t("No nodes in this group")}
      </span>
    )
  } else if (state?.error) {
    content = (
      <span className="flex min-w-0 flex-wrap items-center gap-2">
        <span role="alert" className="min-w-0 truncate text-destructive">
          {state.error}
        </span>
        <Button
          variant="outline"
          size="xs"
          data-group-retry={groupKey}
          onClick={() => onRetryLoadMore(groupKey)}
        >
          {t("Retry")}
        </Button>
      </span>
    )
  } else if (state?.loadingMore || state?.nextCursor) {
    content = (
      <Button
        variant="outline"
        size="xs"
        data-group-load-more={groupKey}
        onClick={() => onLoadMore(groupKey, true)}
        disabled={state.loadingMore}
        aria-busy={state.loadingMore}
        aria-label={t("Load more in {group}", { group: label })}
      >
        {state.loadingMore ? (
          <Loader2 className="size-3.5 animate-spin" aria-hidden="true" />
        ) : null}
        {t("Load more")}
      </Button>
    )
  }
  return (
    <div
      key={rowKey}
      role="row"
      aria-rowindex={flatIndex + 2}
      className="absolute top-0 left-0 grid w-full border-b border-border bg-card"
      style={{
        transform: `translateY(${start}px)`,
        height: `${GROUP_STATUS_HEIGHT}px`,
        gridTemplateColumns: template,
        minWidth: `${minWidth}px`,
      }}
    >
      <div
        role="cell"
        aria-colspan={colCount}
        className="col-span-full flex min-w-0 items-center px-6 text-xs"
      >
        {content}
      </div>
    </div>
  )
}
