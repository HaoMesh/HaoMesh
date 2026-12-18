import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import type {
  KeyboardEvent as ReactKeyboardEvent,
  MouseEvent as ReactMouseEvent,
} from "react"

import { copyToClipboard } from "@/lib/clipboard"
import {
  appendNodeQueryToken,
  nodeCellMenuModel,
  type NodeCellMenuEntry,
} from "@/lib/node-cell-filter"
import type { NodeCellMenuAction } from "@/components/node-cell-menu"
import type { ProxyNode } from "@/lib/api"
import type { NodeColumnKey } from "@/lib/node-columns"
import type { CellMenuState, NodeView } from "@/pages/nodes/node-query-helpers"

export type CopyNotice = "Copied to clipboard" | "Copy failed" | null

export interface PendingCellFocus {
  nodeId: string
  column: NodeColumnKey
  row: number
}

export interface CellMenuController {
  cellMenu: CellMenuState | null
  cellMenuModel: ReturnType<typeof nodeCellMenuModel> | null
  copyNotice: CopyNotice
  pendingCellFocusRef: React.RefObject<PendingCellFocus | null>
  closeCellMenu: (restoreFocus: boolean) => void
  handleCellMenuAction: (
    action: NodeCellMenuAction,
    entry: NodeCellMenuEntry,
  ) => Promise<void>
  handleCellContextMenu: (
    event: ReactMouseEvent<HTMLDivElement>,
    column: NodeColumnKey,
    node: ProxyNode,
    row: number,
  ) => void
  handleCellMenuKeyDown: (
    event: ReactKeyboardEvent<HTMLDivElement>,
    column: NodeColumnKey,
    node: ProxyNode,
    row: number,
  ) => void
}

export interface CellMenuOptions {
  effectiveView: NodeView | "cards" | "table" | string
  query: string
  stopSearchTimer: () => void
  setQuery: (next: string) => void
  setAppliedQuery: (next: string) => void
  applyFilter: (next: string) => void
  onFilterChange: (key: "unlockStatus", value: string) => void
}

/**
 * Right-click / Shift+F10 cell menu: state, clipboard copy notice, and the
 * Filter/Exclude actions that rewrite the query. Lifted out of the nodes page
 * so the page keeps only list orchestration.
 */
export function useCellMenu(options: CellMenuOptions): CellMenuController {
  const {
    effectiveView,
    query,
    stopSearchTimer,
    setQuery,
    setAppliedQuery,
    applyFilter,
    onFilterChange,
  } = options
  const [cellMenu, setCellMenu] = useState<CellMenuState | null>(null)
  const [copyNotice, setCopyNotice] = useState<CopyNotice>(null)
  const pendingCellFocusRef = useRef<PendingCellFocus | null>(null)

  // A menu opened in the table view must not survive a switch to cards. Derive
  // it during render instead of clearing it from an effect.
  const tableCellMenu = effectiveView === "table" ? cellMenu : null

  useEffect(() => {
    if (!copyNotice) return
    const handle = window.setTimeout(() => setCopyNotice(null), 2500)
    return () => window.clearTimeout(handle)
  }, [copyNotice])

  const copyCellValue = useCallback(async (value: string) => {
    try {
      await copyToClipboard(value)
      setCopyNotice("Copied to clipboard")
    } catch {
      setCopyNotice("Copy failed")
    }
  }, [])

  const closeCellMenu = useCallback(
    (restoreFocus: boolean) => {
      const current = cellMenu
      setCellMenu(null)
      if (restoreFocus && current?.returnFocus?.isConnected) {
        const target = current.returnFocus
        window.requestAnimationFrame(() => {
          if (target.isConnected) target.focus()
        })
      }
    },
    [cellMenu],
  )

  const handleCellMenuAction = useCallback(
    async (action: NodeCellMenuAction, entry: NodeCellMenuEntry) => {
      if (!cellMenu) return
      if (action === "copy") {
        // Await the clipboard write (including the legacy textarea fallback)
        // before the menu closes; the fallback briefly moves focus to its
        // textarea, so restoring the cell afterwards must come last.
        if (entry.copyable && entry.copy) await copyCellValue(entry.copy)
        return
      }
      // Filter/Exclude reload the list (or a loaded-row filter re-renders it).
      // Remember where the menu was opened and let the post-load effect put
      // keyboard focus back on that cell.
      pendingCellFocusRef.current = {
        nodeId: cellMenu.node.id,
        column: cellMenu.column,
        row: cellMenu.row,
      }
      if (action === "filter" && entry.unlockStatus) {
        onFilterChange("unlockStatus", entry.unlockStatus)
        return
      }
      if (!entry.token) return
      const next = appendNodeQueryToken(query, entry.token, action === "exclude")
      stopSearchTimer()
      setQuery(next)
      setAppliedQuery(next)
      applyFilter(next)
    },
    [
      applyFilter,
      cellMenu,
      copyCellValue,
      onFilterChange,
      query,
      setAppliedQuery,
      setQuery,
      stopSearchTimer,
    ],
  )

  const openCellMenu = useCallback(
    (
      x: number,
      y: number,
      column: NodeColumnKey,
      node: ProxyNode,
      row: number,
      returnFocus: HTMLElement | null,
    ) => {
      if (column === "select" || column === "actions") return
      if (!nodeCellMenuModel(column, node)) return
      setCellMenu({ x, y, column, node, row, returnFocus })
    },
    [],
  )

  const handleCellContextMenu = useCallback(
    (
      event: ReactMouseEvent<HTMLDivElement>,
      column: NodeColumnKey,
      node: ProxyNode,
      row: number,
    ) => {
      if (effectiveView !== "table") return
      if (column === "select" || column === "actions") return
      event.preventDefault()
      event.stopPropagation()
      openCellMenu(event.clientX, event.clientY, column, node, row, event.currentTarget)
    },
    [effectiveView, openCellMenu],
  )

  const handleCellMenuKeyDown = useCallback(
    (
      event: ReactKeyboardEvent<HTMLDivElement>,
      column: NodeColumnKey,
      node: ProxyNode,
      row: number,
    ) => {
      const isMenuKey =
        event.key === "ContextMenu" || (event.shiftKey && event.key === "F10")
      if (!isMenuKey) return
      if (effectiveView !== "table") return
      if (column === "select" || column === "actions") return
      event.preventDefault()
      event.stopPropagation()
      const rect = event.currentTarget.getBoundingClientRect()
      openCellMenu(
        rect.left + Math.min(rect.width, 48),
        rect.top + rect.height / 2,
        column,
        node,
        row,
        event.currentTarget,
      )
    },
    [effectiveView, openCellMenu],
  )

  const cellMenuModel = useMemo(
    () =>
      tableCellMenu
        ? nodeCellMenuModel(tableCellMenu.column, tableCellMenu.node)
        : null,
    [tableCellMenu],
  )

  return {
    cellMenu: tableCellMenu,
    cellMenuModel,
    copyNotice,
    pendingCellFocusRef,
    closeCellMenu,
    handleCellMenuAction,
    handleCellContextMenu,
    handleCellMenuKeyDown,
  }
}
