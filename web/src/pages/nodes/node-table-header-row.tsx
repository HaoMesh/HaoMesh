import type { PointerEvent as ReactPointerEvent, RefObject } from "react"

import { Checkbox } from "@/components/ui/checkbox"
import { NodeSortHeader } from "@/components/node-cells"
import { cn } from "@/lib/utils"
import { t } from "@/lib/i18n"
import {
  NODE_COLUMN_MAX_WIDTH,
  type NodeColumnKey,
  type NodeSortKey,
  type SortState,
} from "@/lib/node-columns"
import type { ColumnResizeState } from "@/pages/nodes/node-query-helpers"
import type { NodeColumnLayout } from "@/pages/nodes/node-table-row"

export interface NodeTableHeaderRowProps {
  rowRef: RefObject<HTMLDivElement | null>
  columnLayout: NodeColumnLayout
  sort: SortState
  onSort: (key: NodeSortKey) => void
  resize: ColumnResizeState | null
  columnPixelWidth: (index: number) => number
  startColumnResize: (
    event: ReactPointerEvent<HTMLDivElement>,
    key: NodeColumnKey,
    width: number,
  ) => void
  moveColumnResize: (event: ReactPointerEvent<HTMLDivElement>) => void
  endColumnResize: (event: ReactPointerEvent<HTMLDivElement>) => void
  nudgeColumnWidth: (key: NodeColumnKey, delta: number, baseWidth: number) => void
  allSelected: boolean
  someSelected: boolean
  onToggleAll: (checked: boolean) => void
}

/**
 * Sticky header row of the virtualized node table: sortable column labels,
 * select-all checkbox and the column resize handles with their drag guide.
 */
export function NodeTableHeaderRow({
  rowRef,
  columnLayout,
  sort,
  onSort,
  resize,
  columnPixelWidth,
  startColumnResize,
  moveColumnResize,
  endColumnResize,
  nudgeColumnWidth,
  allSelected,
  someSelected,
  onToggleAll,
}: NodeTableHeaderRowProps) {
  return (
  <div
    ref={rowRef}
    role="row"
    aria-rowindex={1}
    className="sticky top-0 z-10 grid h-10 items-center border-b border-hairline bg-sunken/90 text-xs font-medium text-fg-secondary"
    style={{
    gridTemplateColumns: columnLayout.template,
    minWidth: `${columnLayout.minWidth}px`,
    }}
  >
    {columnLayout.columns.map((column, index) => {
      const resizing = resize?.key === column.key
      return (
        <span
          key={column.key}
          role="columnheader"
          data-column-key={column.key}
          aria-colindex={index + 1}
          aria-sort={
            column.sortKey
              ? sort.key === column.sortKey
                ? sort.dir === "asc"
                  ? "ascending"
                  : "descending"
                : "none"
              : undefined
          }
          className={cn(
            "relative flex min-w-0 items-center px-3",
            column.align === "right" && "justify-end text-right",
            column.align === "center" && "justify-center",
            resizing && "bg-muted",
          )}
        >
          {column.key === "select" ? (
            <Checkbox
              checked={allSelected ? true : someSelected ? "indeterminate" : false}
              onCheckedChange={(checked) => onToggleAll(checked === true)}
              aria-label={t("Select all loaded nodes")}
            />
          ) : (
            <NodeSortHeader column={column} sort={sort} onSort={onSort} />
          )}
          <div
            role="separator"
            aria-orientation="vertical"
            aria-label={t("Resize {name} column", {
              name: t(column.label),
            })}
            aria-valuenow={Math.round(columnPixelWidth(index))}
            aria-valuemin={column.minWidth}
            aria-valuemax={NODE_COLUMN_MAX_WIDTH}
            title={t(
              "Drag to resize. Arrow keys adjust by 8px, Shift + arrows by 32px.",
            )}
            tabIndex={0}
            className={cn(
              "absolute inset-y-0 right-0 z-30 w-2 cursor-col-resize touch-none select-none outline-none",
              "after:absolute after:inset-y-1 after:right-0 after:w-px after:bg-border after:transition-colors",
              "hover:after:bg-primary focus-visible:after:bg-primary",
              resizing && "after:bg-primary",
            )}
            onPointerDown={(event) =>
              startColumnResize(
                event,
                column.key,
                columnPixelWidth(index),
              )
            }
            onPointerMove={moveColumnResize}
            onPointerUp={endColumnResize}
            onPointerCancel={endColumnResize}
            onClick={(event) => event.stopPropagation()}
            onKeyDown={(event) => {
              if (
                event.key !== "ArrowLeft" &&
                event.key !== "ArrowRight"
              ) {
                return
              }
              event.preventDefault()
              event.stopPropagation()
              const step = event.shiftKey ? 32 : 8
              nudgeColumnWidth(
                column.key,
                event.key === "ArrowRight" ? step : -step,
                columnPixelWidth(index),
              )
            }}
          />
          {resizing ? (
            <span
              aria-hidden="true"
              className="pointer-events-none absolute top-full right-0 z-40 mt-1 rounded bg-foreground px-1.5 py-0.5 font-mono text-[10px] tabular-nums text-background shadow"
            >
              {resize.width}px
            </span>
          ) : null}
        </span>
      )
    })}
  </div>
  )
}
