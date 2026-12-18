import { useCallback, useEffect, useRef, useState } from "react"
import type { PointerEvent as ReactPointerEvent, RefObject } from "react"

import {
  NODE_COLUMN_BY_KEY,
  loadNodeColumnWidths,
  nodeColumnPixelWidth,
  saveNodeColumnWidths,
  type NodeColumnKey,
  type NodeColumnWidths,
} from "@/lib/node-columns"
import {
  clampNodeColumnWidth,
  type ColumnResizeState,
} from "@/pages/nodes/node-query-helpers"

export interface ColumnResizeController {
  columnWidths: NodeColumnWidths
  columnResize: ColumnResizeState | null
  startColumnResize: (
    event: ReactPointerEvent<HTMLDivElement>,
    key: NodeColumnKey,
    width: number,
  ) => void
  moveColumnResize: (event: ReactPointerEvent<HTMLDivElement>) => void
  endColumnResize: (event: ReactPointerEvent<HTMLDivElement>) => void
  nudgeColumnWidth: (key: NodeColumnKey, delta: number, baseWidth: number) => void
  resetColumnWidths: () => void
}

/**
 * Column width state, persistence and the pointer drag that resizes a header
 * track. Lifted out of the nodes page so the resize bookkeeping is testable and
 * the page keeps only list logic.
 */
export function useColumnResize(
  parentRef: RefObject<HTMLDivElement | null>,
): ColumnResizeController {
  const [columnWidths, setColumnWidths] = useState<NodeColumnWidths>(
    loadNodeColumnWidths,
  )
  const [columnResize, setColumnResize] = useState<ColumnResizeState | null>(null)
  const columnResizeRef = useRef<ColumnResizeState | null>(null)

  useEffect(() => {
    saveNodeColumnWidths(columnWidths)
  }, [columnWidths])

  const pointerContentX = useCallback(
    (clientX: number) => {
      const parent = parentRef.current
      if (!parent) return clientX
      return clientX - parent.getBoundingClientRect().left + parent.scrollLeft
    },
    [parentRef],
  )

  const startColumnResize = useCallback(
    (
      event: ReactPointerEvent<HTMLDivElement>,
      key: NodeColumnKey,
      width: number,
    ) => {
      if (event.pointerType === "mouse" && event.button !== 0) return
      event.preventDefault()
      event.stopPropagation()
      const next: ColumnResizeState = {
        key,
        pointerId: event.pointerId,
        startX: event.clientX,
        startWidth: width,
        width,
        guideX: pointerContentX(event.clientX),
      }
      columnResizeRef.current = next
      setColumnResize(next)
      try {
        event.currentTarget.setPointerCapture(event.pointerId)
      } catch {
        // Pointer capture can fail for synthetic or already-released pointers.
      }
    },
    [pointerContentX],
  )

  const moveColumnResize = useCallback(
    (event: ReactPointerEvent<HTMLDivElement>) => {
      const current = columnResizeRef.current
      if (!current || current.pointerId !== event.pointerId) return
      event.preventDefault()
      event.stopPropagation()
      const width = clampNodeColumnWidth(
        current.startWidth + event.clientX - current.startX,
        current.key,
      )
      const next = {
        ...current,
        width,
        guideX: pointerContentX(event.clientX),
      }
      columnResizeRef.current = next
      setColumnResize(next)
      setColumnWidths((widths) => ({ ...widths, [current.key]: width }))
    },
    [pointerContentX],
  )

  const endColumnResize = useCallback(
    (event: ReactPointerEvent<HTMLDivElement>) => {
      const current = columnResizeRef.current
      if (!current || current.pointerId !== event.pointerId) return
      columnResizeRef.current = null
      setColumnResize(null)
      try {
        event.currentTarget.releasePointerCapture(event.pointerId)
      } catch {
        // The browser may have released the pointer already.
      }
    },
    [],
  )

  const nudgeColumnWidth = useCallback(
    (key: NodeColumnKey, delta: number, baseWidth: number) => {
      setColumnWidths((widths) => {
        const current =
          nodeColumnPixelWidth(NODE_COLUMN_BY_KEY[key], widths) ?? baseWidth
        const next = clampNodeColumnWidth(current + delta, key)
        return { ...widths, [key]: next }
      })
    },
    [],
  )

  const resetColumnWidths = useCallback(() => setColumnWidths({}), [])

  return {
    columnWidths,
    columnResize,
    startColumnResize,
    moveColumnResize,
    endColumnResize,
    nudgeColumnWidth,
    resetColumnWidths,
  }
}
