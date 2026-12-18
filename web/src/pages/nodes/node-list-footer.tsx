import { Loader2 } from "lucide-react"

import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"
import { t } from "@/lib/i18n"
import { listShowingCounts, type ListShowingInput } from "@/lib/node-list-format"

export interface NodeListFooterProps extends ListShowingInput {
  /** Applied query expression, echoed after the counts. */
  query: string
  copyNotice: "Copied to clipboard" | "Copy failed" | null
  sorting: boolean
  loadMoreError: string | null
  loadingMore: boolean
  hasMore: boolean
  onLoadMore: () => void
}

/**
 * Footer under the node list: copy/sort status, "Showing X of Y" counts and the
 * load-more / retry affordance.
 */
export function NodeListFooter({
  grouped,
  groupsLoading,
  loading,
  shown,
  loaded,
  total,
  query,
  copyNotice,
  sorting,
  loadMoreError,
  loadingMore,
  hasMore,
  onLoadMore,
}: NodeListFooterProps) {
  const counts = listShowingCounts({ grouped, groupsLoading, loading, shown, loaded, total })
  return (
    <div className="flex flex-col gap-2 border-t bg-muted/20 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
      <p className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        {copyNotice ? (
          <span
            role="status"
            aria-live="polite"
            className={cn(
              "inline-flex items-center gap-1",
              copyNotice === "Copy failed" ? "text-destructive" : "text-status-success",
            )}
          >
            {t(copyNotice)}
          </span>
        ) : null}
        {sorting ? (
          <span role="status" className="inline-flex items-center gap-1">
            <Loader2 className="size-3 animate-spin" aria-hidden="true" />
            {t("Sorting…")}
          </span>
        ) : null}
        <span>
          {counts.loadedOnly
            ? t("Showing {shown} of {total} (loaded only)", { shown: counts.shown, total: counts.total })
            : t("Showing {shown} of {total}", { shown: counts.shown, total: counts.total })}
          {query ? ` ${t("for {query}", { query })}` : ""}
        </span>
      </p>
      <div className="flex flex-wrap items-center justify-end gap-2">
        {loadMoreError ? (
          <div className="flex min-w-0 items-center gap-2">
            <span
              role="alert"
              className="max-w-80 truncate text-xs text-destructive"
              title={loadMoreError}
            >
              {loadMoreError}
            </span>
            <Button
              variant="outline"
              size="sm"
              onClick={onLoadMore}
              disabled={loadingMore}
              aria-busy={loadingMore}
            >
              {loadingMore ? <Loader2 className="size-4 animate-spin" /> : null}
              {t("Retry")}
            </Button>
          </div>
        ) : hasMore ? (
          <Button
            variant="outline"
            size="sm"
            onClick={onLoadMore}
            disabled={loadingMore || loading}
            aria-busy={loadingMore}
          >
            {loadingMore ? <Loader2 className="size-4 animate-spin" /> : null}
            {t("Load more")}
          </Button>
        ) : null}
      </div>
    </div>
  )
}