import { ChevronRight } from "lucide-react"

import { cn } from "@/lib/utils"
import { t } from "@/lib/i18n"
import { GROUP_HEADER_HEIGHT } from "@/pages/nodes/node-query-helpers"

export interface NodeGroupHeaderRowProps {
  rowKey: string
  groupKey: string
  label: string
  count: number
  expanded: boolean
  flatIndex: number
  start: number
  template: string
  minWidth: number
  colCount: number
  onToggle: (groupKey: string) => void
}

/**
 * Header row of one group bucket inside the virtualized node table: the
 * expand/collapse button, the group label and its node count.
 */
export function NodeGroupHeaderRow({
  rowKey,
  groupKey,
  label,
  count,
  expanded,
  flatIndex,
  start,
  template,
  minWidth,
  colCount,
  onToggle,
}: NodeGroupHeaderRowProps) {
  return (
    <div
      key={rowKey}
      role="row"
      aria-rowindex={flatIndex + 2}
      className="absolute top-0 left-0 grid w-full border-b border-border bg-muted/50"
      style={{
        transform: `translateY(${start}px)`,
        height: `${GROUP_HEADER_HEIGHT}px`,
        gridTemplateColumns: template,
        minWidth: `${minWidth}px`,
      }}
    >
      <div
        role="cell"
        aria-colspan={colCount}
        className="col-span-full flex min-w-0 items-center"
      >
        <button
          type="button"
          aria-expanded={expanded}
          data-node-group-toggle
          data-group-key={groupKey}
          onClick={() => onToggle(groupKey)}
          className="flex h-full w-full min-w-0 items-center gap-2 px-3 text-left text-sm font-medium outline-none hover:bg-muted/70 focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
        >
          <span className="sr-only">
            {t(expanded ? "Collapse group" : "Expand group")}
          </span>
          <ChevronRight
            className={cn(
              "size-4 shrink-0 text-muted-foreground transition-transform",
              expanded && "rotate-90",
            )}
            aria-hidden="true"
          />
          <span className="min-w-0 truncate">{label}</span>
          <span className="shrink-0 rounded-full bg-background px-2 py-0.5 text-xs tabular-nums text-muted-foreground">
            {count.toLocaleString()}
          </span>
        </button>
      </div>
    </div>
  )
}
