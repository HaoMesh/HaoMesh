import type {
  KeyboardEvent as ReactKeyboardEvent,
  MouseEvent as ReactMouseEvent,
} from "react"

import { NodeCell } from "@/components/node-cells"
import type { ProxyNode } from "@/lib/api"
import { cn } from "@/lib/utils"
import type { NodeCellContext, NodeColumnDef, NodeColumnKey } from "@/lib/node-columns"
import { NODE_ROW_HEIGHT } from "@/pages/nodes/node-query-helpers"

export interface NodeColumnLayout {
  template: string
  minWidth: number
  count: number
  columns: ReadonlyArray<NodeColumnDef>
}

export interface NodeTableRowProps {
  node: ProxyNode
  nodeIndex: number
  rowKey: string
  flatIndex: number
  start: number
  columnLayout: NodeColumnLayout
  selected: boolean
  inspected: boolean
  rovingCell: { row: number; column: NodeColumnKey } | null
  toggling: boolean
  relativeFormatter: Intl.RelativeTimeFormat
  onToggleSelected: (nodeId: string, checked: boolean) => void
  onOpen: (node: ProxyNode, index: number) => void
  onProbe: (node: ProxyNode) => void
  onTag: (node: ProxyNode) => void
  onToggleEnabled: (node: ProxyNode) => void
  onCellFocus: (row: number, column: NodeColumnKey) => void
  onCellContextMenu: (
    event: ReactMouseEvent<HTMLDivElement>,
    column: NodeColumnKey,
    node: ProxyNode,
    row: number,
  ) => void
  onCellNavigationKeyDown: (
    event: ReactKeyboardEvent<HTMLDivElement>,
    row: number,
    column: NodeColumnKey,
  ) => void
  onCellMenuKeyDown: (
    event: ReactKeyboardEvent<HTMLDivElement>,
    column: NodeColumnKey,
    node: ProxyNode,
    row: number,
  ) => void
}

/**
 * One virtualized node row of the data grid: zebra striping, selection and
 * inspection highlight, roving tab stop and the per-column cell menu hooks.
 */
export function NodeTableRow({
  node,
  nodeIndex,
  rowKey,
  flatIndex,
  start,
  columnLayout,
  selected,
  inspected,
  rovingCell,
  toggling,
  relativeFormatter,
  onToggleSelected,
  onOpen,
  onProbe,
  onTag,
  onToggleEnabled,
  onCellFocus,
  onCellContextMenu,
  onCellNavigationKeyDown,
  onCellMenuKeyDown,
}: NodeTableRowProps) {
  const ctx: NodeCellContext = {
    selected,
    toggling,
    relativeFormatter,
    onToggleSelected: (checked) => onToggleSelected(node.id, checked),
    onOpen: () => onOpen(node, nodeIndex),
    onProbe: () => onProbe(node),
    onTag: () => onTag(node),
    onToggleEnabled: () => onToggleEnabled(node),
  }
  return (
    <div
      key={rowKey}
      role="row"
      aria-rowindex={flatIndex + 2}
      aria-selected={selected}
      data-node-index={nodeIndex}
      data-inspected={inspected ? "true" : undefined}
      onClick={() => onOpen(node, nodeIndex)}
      className={cn(
        "group t-color absolute top-0 left-0 grid w-full cursor-pointer items-center border-b border-hairline text-sm",
        selected
          ? "bg-accent"
          : inspected
            ? "bg-muted/80"
            : nodeIndex % 2 === 1
              ? "bg-sunken/45 hover:bg-hover/55"
              : "bg-surface hover:bg-hover/55",
      )}
      style={{
        transform: `translateY(${start}px)`,
        height: `${NODE_ROW_HEIGHT}px`,
        gridTemplateColumns: columnLayout.template,
        minWidth: `${columnLayout.minWidth}px`,
      }}
    >
      {selected || inspected ? (
        <span
          className="absolute inset-y-0 left-0 z-[2] w-0.5 bg-primary"
          aria-hidden="true"
        />
      ) : null}
      {columnLayout.columns.map((column, index) => {
        const isRovingCell =
          rovingCell != null &&
          rovingCell.row === nodeIndex &&
          rovingCell.column === column.key
        return (
          <div
            key={column.key}
            role={column.key === "node" ? "rowheader" : "cell"}
            data-column-key={column.key}
            aria-colindex={index + 1}
            className={cn(
              "flex min-w-0 items-center px-3",
              column.align === "right" && "justify-end text-right",
              column.align === "center" && "justify-center",
            )}
            tabIndex={isRovingCell ? 0 : -1}
            onFocus={(event) => {
              if (event.target !== event.currentTarget) return
              onCellFocus(nodeIndex, column.key)
            }}
            onContextMenu={(event) =>
              onCellContextMenu(event, column.key, node, nodeIndex)
            }
            onClick={
              column.key === "select" || column.key === "actions"
                ? (event) => event.stopPropagation()
                : undefined
            }
            onKeyDown={(event) => {
              if (column.key === "select") {
                if (event.key === "x" || event.key === "X") {
                  event.preventDefault()
                  ctx.onToggleSelected(!selected)
                }
              }
              onCellNavigationKeyDown(event, nodeIndex, column.key)
              onCellMenuKeyDown(event, column.key, node, nodeIndex)
            }}
          >
            <NodeCell column={column.key} node={node} ctx={ctx} />
          </div>
        )
      })}
    </div>
  )
}
