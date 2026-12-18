import { useEffect, useRef, useState } from "react"
import type { KeyboardEvent as ReactKeyboardEvent } from "react"

import type { QuickFilterId } from "@/lib/node-columns"
import {
  EMPTY_RANGE_STATE,
  NODE_RANGE_KEYS,
  normalizeRangeState,
  rangeStateApplicable,
  rangeStateFromFilters,
  sanitizeRangeInput,
  type NodeFilterState,
  type NodeRangeKey,
  type NodeRangeState,
} from "@/pages/nodes/node-query-helpers"

export interface NodeRangeFilterOptions {
  filters: NodeFilterState
  setFilters: (next: NodeFilterState) => void
  filtersRef: React.RefObject<NodeFilterState>
  query: string
  quickRef: React.RefObject<ReadonlySet<QuickFilterId>>
  /** Re-runs the list query; called after a draft commits. */
  applyFilter: (
    value: string,
    nextFilters?: NodeFilterState,
    nextQuick?: ReadonlySet<QuickFilterId>,
  ) => void
}

export interface NodeRangeFilterController {
  rangeState: NodeRangeState
  rangeStateRef: React.RefObject<NodeRangeState>
  applyRangeState: (nextState: NodeRangeState) => void
  clearRangeField: (key: NodeRangeKey) => void
  resetRangeState: () => void
  handleRangeInput: (key: NodeRangeKey, raw: string) => void
  flushRangeApply: () => void
  handleRangeKeyDown: (event: ReactKeyboardEvent<HTMLInputElement>) => void
  handleRangeChoice: (key: NodeRangeKey, value: string) => void
}

/**
 * Range-filter draft state and its debounced commit. Drafts never reach the
 * list query until they validate; clearing one bound removes only that token.
 * Extracted from the nodes page so the page keeps only list orchestration.
 */
export function useNodeRangeFilters({
  filters,
  setFilters,
  filtersRef,
  query,
  quickRef,
  applyFilter,
}: NodeRangeFilterOptions): NodeRangeFilterController {
  const [rangeState, setRangeState] = useState<NodeRangeState>(() =>
    rangeStateFromFilters(filters),
  )
  const rangeStateRef = useRef(rangeState)
  const rangeTimerRef = useRef<number | null>(null)

  // Keep the ref in sync after render; handlers also write it directly when
  // they change the draft so a debounced commit cannot read a stale draft.
  useEffect(() => {
    rangeStateRef.current = rangeState
  }, [rangeState])

  const cancelRangeApply = () => {
    if (rangeTimerRef.current !== null) {
      window.clearTimeout(rangeTimerRef.current)
      rangeTimerRef.current = null
    }
  }

  useEffect(
    () => () => {
      if (rangeTimerRef.current !== null) {
        window.clearTimeout(rangeTimerRef.current)
      }
    },
    [],
  )

  const applyRangeState = (nextState: NodeRangeState) => {
    if (!rangeStateApplicable(nextState)) return
    const normalized = normalizeRangeState(nextState)
    rangeStateRef.current = normalized
    setRangeState(normalized)
    const current = filtersRef.current
    const next = { ...current, ...normalized }
    if (NODE_RANGE_KEYS.every((key) => current[key] === next[key])) return
    filtersRef.current = next
    setFilters(next)
    applyFilter(query, next, quickRef.current)
  }

  // Clearing one bound removes only that token, even while another draft is
  // invalid: "clear input removes token" must not depend on the whole form.
  const clearRangeField = (key: NodeRangeKey) => {
    cancelRangeApply()
    const nextDraft = { ...rangeStateRef.current, [key]: "" }
    rangeStateRef.current = nextDraft
    setRangeState(nextDraft)
    const current = filtersRef.current
    if (!current[key]) return
    const next = { ...current, [key]: "" }
    filtersRef.current = next
    setFilters(next)
    applyFilter(query, next, quickRef.current)
  }

  const resetRangeState = () => {
    cancelRangeApply()
    rangeStateRef.current = EMPTY_RANGE_STATE
    setRangeState(EMPTY_RANGE_STATE)
  }

  const scheduleRangeApply = () => {
    cancelRangeApply()
    rangeTimerRef.current = window.setTimeout(() => {
      rangeTimerRef.current = null
      applyRangeState(rangeStateRef.current)
    }, 400)
  }

  const handleRangeInput = (key: NodeRangeKey, raw: string) => {
    const value = sanitizeRangeInput(key, raw)
    if (!value) {
      clearRangeField(key)
      return
    }
    const nextDraft = { ...rangeStateRef.current, [key]: value }
    rangeStateRef.current = nextDraft
    setRangeState(nextDraft)
    cancelRangeApply()
    if (!rangeStateApplicable(nextDraft)) return
    scheduleRangeApply()
  }

  const flushRangeApply = () => {
    cancelRangeApply()
    applyRangeState(rangeStateRef.current)
  }

  const handleRangeKeyDown = (event: ReactKeyboardEvent<HTMLInputElement>) => {
    if (event.key === "Enter") {
      event.preventDefault()
      flushRangeApply()
    }
  }

  const handleRangeChoice = (key: NodeRangeKey, value: string) => {
    const nextDraft = { ...rangeStateRef.current, [key]: value }
    rangeStateRef.current = nextDraft
    setRangeState(nextDraft)
    cancelRangeApply()
    applyRangeState(nextDraft)
  }

  return {
    rangeState,
    rangeStateRef,
    applyRangeState,
    clearRangeField,
    resetRangeState,
    handleRangeInput,
    flushRangeApply,
    handleRangeKeyDown,
    handleRangeChoice,
  }
}
