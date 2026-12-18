import { ChevronRight, Loader2 } from "lucide-react"

import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"
import { t } from "@/lib/i18n"
import type { ProxyNode } from "@/lib/api"
import type { NodeGroupRowsState } from "@/pages/nodes/node-query-helpers"
import { NodeCardGrid } from "@/pages/nodes/node-card-grid"

export interface NodeGroupCardSectionProps {
  groupKey: string
  label: string
  count: number
  expanded: boolean
  rows: ProxyNode[]
  state: NodeGroupRowsState | undefined
  revealIndex: number
  selected: ReadonlySet<string>
  inspectedId: string | null
  inspectorOpen: boolean
  onToggleGroup: (groupKey: string) => void
  onRetryFirstPage: (groupKey: string) => void
  onRetryLoadMore: (groupKey: string) => void
  onLoadMore: (groupKey: string, focusAfterLoad?: boolean) => void
  onToggleSelected: (id: string, checked: boolean) => void
  onOpen: (node: ProxyNode, index?: number) => void
  onProbe: (node: ProxyNode) => void
  onTag: (node: ProxyNode) => void
  onToggleEnabled: (node: ProxyNode) => void
}

/**
 * One collapsible group bucket of the card view: header with count, loading /
 * error / empty states, the card grid, and the group's load-more footer.
 */
export function NodeGroupCardSection({
  groupKey,
  label,
  count,
  expanded,
  rows,
  state,
  revealIndex,
  selected,
  inspectedId,
  inspectorOpen,
  onToggleGroup,
  onRetryFirstPage,
  onRetryLoadMore,
  onLoadMore,
  onToggleSelected,
  onOpen,
  onProbe,
  onTag,
  onToggleEnabled,
}: NodeGroupCardSectionProps) {
  const loadingFirst = !state || (state.loading && rows.length === 0)
  return (
    <section data-node-group-key={groupKey} aria-label={`${t("Group")}: ${label}`}>
      <button
        type="button"
        aria-expanded={expanded}
        data-node-group-toggle
        data-group-key={groupKey}
        onClick={() => onToggleGroup(groupKey)}
        className="flex w-full min-w-0 flex-wrap items-center gap-2 px-3 py-2 text-left outline-none hover:bg-muted/50 focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
      >
        <span className="sr-only">{t(expanded ? "Collapse group" : "Expand group")}</span>
        <ChevronRight
          className={cn(
            "size-4 shrink-0 text-muted-foreground transition-transform",
            expanded && "rotate-90",
          )}
          aria-hidden="true"
        />
        <span className="min-w-0 flex-1 truncate text-sm font-medium">{label}</span>
        <span className="shrink-0 rounded-full bg-background px-2 py-0.5 text-xs tabular-nums text-muted-foreground">
          {count.toLocaleString()}
        </span>
      </button>
      {expanded ? (
        <div>
          {loadingFirst ? (
            <div
              role="status"
              className="flex items-center gap-2 px-4 py-6 text-xs text-muted-foreground"
              aria-busy="true"
            >
              <Loader2 className="size-3.5 animate-spin" aria-hidden="true" />
              {t("Loading group…")}
            </div>
          ) : state?.error && rows.length === 0 ? (
            <div role="alert" className="flex flex-wrap items-center gap-2 px-4 py-6 text-xs">
              <span className="min-w-0 break-words text-destructive">{state.error}</span>
              <Button
                variant="outline"
                size="xs"
                data-group-retry={groupKey}
                onClick={() => onRetryFirstPage(groupKey)}
              >
                {t("Retry")}
              </Button>
            </div>
          ) : rows.length === 0 ? (
            <p className="px-4 py-6 text-center text-xs text-muted-foreground">
              {state && state.rows.length > 0
                ? t("No loaded nodes in this group")
                : t("No nodes in this group")}
            </p>
          ) : (
            <>
              <NodeCardGrid
                nodes={rows}
                selected={selected as Set<string>}
                inspectedId={inspectedId}
                inspectorOpen={inspectorOpen}
                revealIndex={revealIndex >= 0 ? revealIndex : null}
                onToggleSelected={onToggleSelected}
                onOpen={onOpen}
                onProbe={onProbe}
                onTag={onTag}
                onToggleEnabled={onToggleEnabled}
                onNearEnd={() => onLoadMore(groupKey)}
                ariaLabel={`${label} — ${t("Node cards")}`}
                embedded
              />
              {state?.error ? (
                <div className="flex flex-wrap items-center justify-center gap-2 border-t border-border px-4 py-3 text-xs">
                  <span role="alert" className="min-w-0 break-words text-destructive">
                    {state.error}
                  </span>
                  <Button
                    variant="outline"
                    size="sm"
                    data-group-retry={groupKey}
                    onClick={() => onRetryLoadMore(groupKey)}
                  >
                    {t("Retry")}
                  </Button>
                </div>
              ) : state?.nextCursor || state?.loadingMore ? (
                <div className="flex justify-center border-t border-border px-4 py-3">
                  <Button
                    variant="outline"
                    size="sm"
                    data-group-load-more={groupKey}
                    onClick={() => onLoadMore(groupKey, true)}
                    disabled={state?.loadingMore}
                    aria-busy={state?.loadingMore}
                    aria-label={t("Load more in {group}", { group: label })}
                  >
                    {state?.loadingMore ? (
                      <Loader2 className="size-4 animate-spin" aria-hidden="true" />
                    ) : null}
                    {t("Load more")}
                  </Button>
                </div>
              ) : null}
            </>
          )}
        </div>
      ) : null}
    </section>
  )
}