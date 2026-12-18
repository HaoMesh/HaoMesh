import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type FormEvent, type KeyboardEvent as ReactKeyboardEvent, type MouseEvent as ReactMouseEvent } from "react"
import { useVirtualizer } from "@tanstack/react-virtual"
import {
  AlertTriangle,
  Cable,
  ListFilter,
  Zap,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { ConfirmDialog, type ConfirmRequest } from "@/components/ui/confirm-dialog"
import { PageHeader } from "@/components/ui/page-header"
import { Skeleton } from "@/components/ui/skeleton"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { NodeCellMenu } from "@/components/node-cell-menu"
import { NodeColumnPicker } from "@/components/node-column-picker"
import { groupValueLabel, loadedCountLabel, statValue } from "@/lib/node-list-format"
import { NodeGroupError } from "@/pages/nodes/node-group-error"
import { NodeGroupStatusRow } from "@/pages/nodes/node-group-status-row"
import { NodeGroupHeaderRow } from "@/pages/nodes/node-group-header-row"
import { NodeTableRow } from "@/pages/nodes/node-table-row"
import { NodeListToolbar } from "@/pages/nodes/node-list-toolbar"
import { NodeListCounts } from "@/pages/nodes/node-list-counts"
import { NodeTableHeaderRow } from "@/pages/nodes/node-table-header-row"
import { NodeGroupCardSection } from "@/pages/nodes/node-group-card-section"
import { NodeQueryHelpDialog } from "@/pages/nodes/node-query-help-dialog"
import { NodeSearchForm } from "@/pages/nodes/node-search-form"
import { NodeListFooter } from "@/pages/nodes/node-list-footer"
import { NodeInspectorPanel } from "@/pages/nodes/node-inspector-panel"
import { useNodeRangeFilters } from "@/pages/nodes/use-node-range-filters"
import { NodeFiltersDialog } from "@/pages/nodes/node-filters-dialog"
import { NodeStatsStrip } from "@/pages/nodes/node-stats-strip"
import { useColumnResize } from "@/pages/nodes/use-column-resize"
import { useCellMenu } from "@/pages/nodes/use-cell-menu"
import { DataTableShell } from "@/components/ui/data-table-shell"
import { NodeBulkActions } from "@/pages/nodes/node-bulk-actions"
import { NodeQuickFilters } from "@/pages/nodes/node-quick-filters"
import { NodeActiveChips } from "@/pages/nodes/node-active-chips"
import { rangeChipDescriptors } from "@/pages/nodes/node-filter-chips"
import { NodeDisplayEditDialog } from "@/components/node-display-dialog"
import { NodeGroupsDialog } from "@/components/node-groups-dialog"
import { NodeBulkEditDialog } from "@/components/node-bulk-edit-dialog"
import { cn } from "@/lib/utils"
import {
  bulkMutateNodes,
  getNode,
  getNodeFacets,
  getNodeStats,
  listNodeGroups,
  listNodes,
  tagNode,
  updateNodeEnabled,
  updateNodesEnabled,
  type NodeFacets,
  type NodeGroupCount,
  type NodeGroupDimension,
  type NodeStats,
  type ProxyNode,
  type SourceCategory,
} from "@/lib/api"
import { t, useI18n } from "@/lib/i18n"
import { buildHash } from "@/lib/use-url-state"
import {
  countryLabel,
  isSourceExpiringSoon,
  sourceCategoryLabel,
  unlockStatusKey,
} from "@/lib/node-format"
import {
  NODE_COLUMNS,
  QUICK_FILTERS,
  defaultColumnPreferences,
  defaultNodeColumnOrder,
  defaultNodeColumnWidth,
  effectiveNodeColumns,
  groupNodeQuery,
  nodeColumnPixelWidth,
  saveNodeColumnPreferences,
  serializeColumnParam,
  serializeQuickParam,
  swapNodeColumnOrder,
  type NodeColumnKey,
  type NodeColumnPreferences,
  type NodeSortKey,
  type QuickFilterId,
  type SortDirection,
  type SortState,
} from "@/lib/node-columns"
import {
  appendNodeQueryToken,
} from "@/lib/node-cell-filter"
import {
  NodeCardGrid,
  NodeCardSkeletons,
  NodeEmptyState,
  type NodeEmptyKind,
} from "@/pages/nodes/node-card-grid"
import {
  EMPTY_FILTERS,
  GROUP_HEADER_HEIGHT,
  GROUP_STATUS_HEIGHT,
  NODE_ROW_HEIGHT,
  PROMOTED_MAINSTREAM_TAG,
  REACHABILITY_FACETS,
  SORT_KEYS,
  SORT_KEY_LABELS,
  SORT_OPTIONS,
  applyPerspectiveToQuery,
  composeQuery,
  describeNodeQuery,
  detectAssetPerspective,
  facetCount,
  findGroupElement,
  nodeGroupValueLabel,
  nodeIdFromHash,
  nodeQueryErrorMessage,
  rangeDraftErrors,
  readNodesState,
  sameServerSort,
  serverSortParams,
  sortStateValue,
  stripPerspectiveClause,
  sumFacetCounts,
  useMediaQuery,
  type ActiveChip,
  type AssetPerspective,
  type GroupedTableItem,
  type NodeFilterState,
  type NodeGroupRowsState,
  type NodeView,
} from "@/pages/nodes/node-query-helpers"

const ProbeHistoryDialog = lazy(() =>
  import("@/pages/nodes/node-dialogs").then((m) => ({
    default: m.ProbeHistoryDialog,
  })),
)
const TagDialog = lazy(() =>
  import("@/pages/nodes/node-dialogs").then((m) => ({
    default: m.TagDialog,
  })),
)
const BulkTagDialog = lazy(() =>
  import("@/pages/nodes/node-dialogs").then((m) => ({
    default: m.BulkTagDialog,
  })),
)
const LazyJobCreateDialog = lazy(() =>
  import("@/pages/detection/inspection-dialogs").then((m) => ({
    default: m.JobCreateDialog,
  })),
)

export function NodesPage() {
  const [initialState] = useState(() => readNodesState())
  const [query, setQuery] = useState(initialState.query)
  const [appliedQuery, setAppliedQuery] = useState(initialState.query.trim())
  const [filter, setFilter] = useState({
    q: composeQuery(initialState.query, initialState.filters, initialState.quick),
    stamp: 0,
  })
  const [nodes, setNodes] = useState<ProxyNode[]>([])
  const [nextCursor, setNextCursor] = useState("")
  const [total, setTotal] = useState<number | null>(null)
  // Server-side row grouping. groupBuckets/groupRows are independent of the
  // ungrouped list state so clearing groupBy restores the exact HEAD behavior.
  const [groupBy, setGroupBy] = useState<NodeGroupDimension | "">(
    initialState.groupBy,
  )
  const [groupBuckets, setGroupBuckets] = useState<NodeGroupCount[]>([])
  const [groupTotal, setGroupTotal] = useState<number | null>(null)
  const [groupsLoading, setGroupsLoading] = useState(() =>
    Boolean(initialState.groupBy),
  )
  const [groupsError, setGroupsError] = useState<string | null>(null)
  const [groupsRetry, setGroupsRetry] = useState(0)
  const [expandedGroups, setExpandedGroups] = useState<Set<string>>(new Set())
  const [groupRows, setGroupRows] = useState<
    Record<string, NodeGroupRowsState>
  >({})
  const [nodeStats, setNodeStats] = useState<NodeStats | null>(null)
  const [nodeFacets, setNodeFacets] = useState<NodeFacets | null>(null)
  const [statsLoading, setStatsLoading] = useState(true)
  const [statsError, setStatsError] = useState<string | null>(null)
  const [statsRetry, setStatsRetry] = useState(0)
  const [loading, setLoading] = useState(true)
  // Server-key sorting re-fetches the first page but keeps the current table
  // mounted, so keyboard focus stays on the header button. Full loads
  // (query/filter changes) still use `loading` and the skeleton.
  const [sorting, setSorting] = useState(false)
  const [loadingMore, setLoadingMore] = useState(false)
  const [loadMoreError, setLoadMoreError] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [tagTarget, setTagTarget] = useState<ProxyNode | null>(null)
  const [probeTarget, setProbeTarget] = useState<ProxyNode | null>(null)
  const [queueTargets, setQueueTargets] = useState<string[]>([])
  const [queueOpen, setQueueOpen] = useState(false)
  const [queueNotice, setQueueNotice] = useState<{
    id: string
    name: string
    total: number
  } | null>(null)
  const [detailTarget, setDetailTarget] = useState<ProxyNode | null>(null)
  const [displayEditTarget, setDisplayEditTarget] = useState<ProxyNode | null>(null)
  const [nodeParam, setNodeParam] = useState(initialState.node)
  const [revealIndex, setRevealIndex] = useState<number | null>(null)
  const [togglingNodeId, setTogglingNodeId] = useState<string | null>(null)
  const [promotingNodeId, setPromotingNodeId] = useState<string | null>(null)
  const [promoteError, setPromoteError] = useState<string | null>(null)
  const [updatingRoleTag, setUpdatingRoleTag] = useState<string | null>(null)
  const nodesRef = useRef<ProxyNode[]>([])
  const displayNodesRef = useRef<ProxyNode[]>([])
  const detailRef = useRef<ProxyNode | null>(null)
  const groupByRef = useRef(groupBy)
  groupByRef.current = groupBy
  const expandedGroupsRef = useRef(expandedGroups)
  expandedGroupsRef.current = expandedGroups
  // True only while the user has explicitly collapsed the last open group.
  // A q/filter or count reload must not force the first group back open in
  // that case; expanding any group or switching dimensions clears the intent.
  const manualCollapseAllRef = useRef(false)
  const groupRowsRef = useRef(groupRows)
  groupRowsRef.current = groupRows
  // Group requests are versioned: a q/dimension/sort change invalidates every
  // in-flight group page, and each group additionally tracks its own sequence
  // so a slow first page cannot append over a newer load-more (or vice versa).
  const groupFetchTokenRef = useRef(0)
  const groupVersionRef = useRef(0)
  const groupRefreshTokenRef = useRef(0)
  const groupRowTokensRef = useRef(new Map<string, number>())
  // Load more / Retry unload or disable the button that started the request.
  // Record which group should receive focus once its page settles.
  const groupFocusRequestRef = useRef<{
    groupKey: string
    previousCount: number
    kind: "load-more" | "retry"
  } | null>(null)
  // The whole-groups error banner's Retry also unmounts itself. "start" waits
  // for the reload to be observed, "settle" waits for its result.
  const groupsFocusRequestRef = useRef<"start" | "settle" | null>(null)
  const groupPrevRef = useRef<{
    groupBy: NodeGroupDimension | ""
    filter: { q: string; stamp: number }
    sort: SortState
    retry: number
  } | null>(null)
  const groupDeepLinkRef = useRef("")
  // Set by a cell-menu Filter/Exclude action. The filtered query reloads the
  // table (the original cell unmounts), so focus is restored after the new
  // rows land instead of to a disconnected element.
  const [bulkToggle, setBulkToggle] = useState<"enable" | "disable" | null>(null)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [bulkOpen, setBulkOpen] = useState(false)
  const [groupsOpen, setGroupsOpen] = useState(false)
  const [bulkEditOpen, setBulkEditOpen] = useState(false)
  // Roving tab stop for the data grid: only this cell is Tab-reachable, and
  // arrow keys move the cursor across columns and rows (WAI-ARIA grid).
  const [cellCursor, setCellCursor] = useState<{
    row: number
    column: NodeColumnKey
  } | null>(null)
  const [confirmRequest, setConfirmRequest] = useState<ConfirmRequest | null>(null)
  const [filters, setFilters] = useState<NodeFilterState>(initialState.filters)
  // Drafts for the numeric/select range inputs. A draft is applied only when
  // it validates, so a min > max pair can show an inline error while the
  // previous applied range stays in the list query.
  const [filtersOpen, setFiltersOpen] = useState(false)
  // Live-region state for the filter dialog: filters apply without closing the
  // dialog, so the dialog itself has to announce loading/completion.
  const [filterStatus, setFilterStatus] = useState<"idle" | "loading" | "done">("idle")
  const [sort, setSort] = useState<SortState>(initialState.sort)
  const [columnPrefs, setColumnPrefs] = useState<NodeColumnPreferences>(
    initialState.columns,
  )
  // Actual rendered track widths are measured after layout, so resizing starts
  // from the real track width instead of the registry's default.
  const [measuredColumnWidths, setMeasuredColumnWidths] = useState<
    Partial<Record<NodeColumnKey, number>>
  >({})
  const [columnsOpen, setColumnsOpen] = useState(false)
  const [queryHelpOpen, setQueryHelpOpen] = useState(false)
  const filtersTriggerRef = useRef<HTMLButtonElement>(null)
  const chipRemoveRefs = useRef(new Map<string, HTMLButtonElement>())
  const [quick, setQuick] = useState<Set<QuickFilterId>>(initialState.quick)
  const [view, setView] = useState<NodeView | "">(initialState.view)
  const { lang } = useI18n()
  const relativeFormatter = useMemo(
    () => new Intl.RelativeTimeFormat(lang, { numeric: "auto" }),
    [lang],
  )
  const parentRef = useRef<HTMLDivElement>(null)
  const {
    columnWidths,
    columnResize,
    startColumnResize,
    moveColumnResize,
    endColumnResize,
    nudgeColumnWidth,
    resetColumnWidths,
  } = useColumnResize(parentRef)
  const loadMoreSentinelRef = useRef<HTMLDivElement>(null)
  const loadMoreRef = useRef<(() => void) | null>(null)
  const headerRowRef = useRef<HTMLDivElement>(null)
  const appliedQueryRef = useRef(initialState.query.trim())
  const searchTimerRef = useRef<number | null>(null)
  const filtersRef = useRef(filters)
  filtersRef.current = filters
  const quickRef = useRef(quick)
  quickRef.current = quick
  const loadingMoreRef = useRef(false)
  const queryTokenRef = useRef(0)
  const statsTokenRef = useRef(0)
  const sortRef = useRef(sort)
  sortRef.current = sort
  const filterRef = useRef(filter)
  filterRef.current = filter
  // Only responses for the currently applied filter stamp may update totals or
  // rows; a request that started before a q change must not leak its numbers.
  const filterStampRef = useRef(filter.stamp)
  filterStampRef.current = filter.stamp
  // A keyset cursor is bound to the server ordering that produced it, so Load
  // more must replay the sort params of the active page sequence.
  const pageSortRef = useRef(serverSortParams(sort))
  // Distinguishes reload triggers: only a q/filter change or a change of the
  // server ordering fetches; loading more pages has its own path.
  const previousLoadRef = useRef<{
    filter: { q: string; stamp: number }
    sort: SortState
    groupBy: NodeGroupDimension | ""
  } | null>(null)

  const loadFirstPage = useCallback(
    async (q: string, stamp: number, options?: { preserveRows?: boolean }) => {
      const token = ++queryTokenRef.current
      const preserveRows = options?.preserveRows ?? false
      loadingMoreRef.current = false
      if (preserveRows) {
        setSorting(true)
      } else {
        setLoading(true)
        // A new q/filter load replaces the result set, so a lingering
        // "Sorting…" status from an older request must not survive it.
        setSorting(false)
        // A new q starts a new result set; the previous total must not be
        // paired with the incoming one, even for a retry of the same q.
        setTotal(null)
      }
      setError(null)
      setLoadMoreError(null)
      // A sort or filter change starts a new keyset sequence; never reuse the
      // previous cursor for the next page.
      setNextCursor("")
      const requestSort = serverSortParams(sortRef.current)
      pageSortRef.current = requestSort
      try {
        const data = await listNodes({
          q,
          limit: 50,
          total: true,
          ...requestSort,
        })
        if (token !== queryTokenRef.current || stamp !== filterStampRef.current) return
        setNodes(data.nodes ?? [])
        setNextCursor(data.nextCursor ?? "")
        setTotal(typeof data.total === "number" ? data.total : null)
        const deepLinkId = nodeIdFromHash()
        if (deepLinkId) {
          const linked = (data.nodes ?? []).find((item) => item.id === deepLinkId)
          if (linked) {
            setDetailTarget(linked)
            setNodeParam(linked.id)
          } else {
            getNode(deepLinkId)
              .then((fetched) => {
                setDetailTarget(fetched)
                setNodeParam(fetched.id)
              })
              .catch(() => {
                // Blocked or deleted nodes return 404; drop the dead deep link.
                setNodeParam("")
              })
          }
        }
      } catch (err) {
        if (token !== queryTokenRef.current || stamp !== filterStampRef.current) return
        setError(nodeQueryErrorMessage(err))
        // A failed sort keeps the already-visible rows (and focus) in place;
        // the error banner offers an explicit retry.
        if (!preserveRows) {
          setNodes([])
          setNextCursor("")
          setTotal(null)
        }
      } finally {
        if (token === queryTokenRef.current && stamp === filterStampRef.current) {
          setLoading(false)
          setSorting(false)
        }
      }
    },
    [],
  )

  // Loads one page for a group. Group pages are independent: a q/dimension/sort
  // change bumps groupVersionRef so stale responses are dropped, and each
  // group's own sequence prevents a slow first page from landing over a newer
  // load-more. Limits follow the group contract (50 rows per page).
  const loadGroupPage = useCallback(async (key: string, cursor: string) => {
    const dimension = groupByRef.current
    if (!dimension) return
    const version = groupVersionRef.current
    const sequence = (groupRowTokensRef.current.get(key) ?? 0) + 1
    groupRowTokensRef.current.set(key, sequence)
    const loadingMore = Boolean(cursor)
    setGroupRows((current) => {
      const previous = current[key]
      return {
        ...current,
        [key]: {
          rows: loadingMore ? (previous?.rows ?? []) : [],
          nextCursor: loadingMore ? (previous?.nextCursor ?? "") : "",
          loading: true,
          loadingMore,
          error: null,
        },
      }
    })
    try {
      const data = await listNodes({
        q: filterRef.current.q,
        limit: 50,
        total: false,
        groupBy: dimension,
        group: key,
        cursor: cursor || undefined,
        ...serverSortParams(sortRef.current),
      })
      if (
        groupVersionRef.current !== version ||
        groupByRef.current !== dimension ||
        groupRowTokensRef.current.get(key) !== sequence
      ) {
        return
      }
      setGroupRows((current) => {
        const previous = current[key]
        if (!previous) return current
        const incoming = data.nodes ?? []
        return {
          ...current,
          [key]: {
            rows: loadingMore ? [...previous.rows, ...incoming] : incoming,
            nextCursor: data.nextCursor ?? "",
            loading: false,
            loadingMore: false,
            error: null,
          },
        }
      })
    } catch (err) {
      if (
        groupVersionRef.current !== version ||
        groupByRef.current !== dimension ||
        groupRowTokensRef.current.get(key) !== sequence
      ) {
        return
      }
      setGroupRows((current) => {
        const previous = current[key]
        if (!previous) return current
        return {
          ...current,
          [key]: {
            ...previous,
            loading: false,
            loadingMore: false,
            error:
              err instanceof Error
                ? err.message
                : t("Failed to load group nodes"),
          },
        }
      })
    }
  }, [])

  // Enable/disable changes membership of the "enabled" dimension, so the
  // cached counts and rows go stale. Reload counts and every open group's
  // first page without tearing the grouped view down: surviving groups keep
  // their expansion (and the selected set is untouched), vanished groups are
  // dropped, and an empty expansion reopens the first group unless the user
  // explicitly collapsed everything.
  const refreshEnabledGroups = useCallback(async () => {
    const dimension = groupByRef.current
    if (dimension !== "enabled") return
    const stamp = filterStampRef.current
    const q = filterRef.current.q
    const token = ++groupRefreshTokenRef.current
    try {
      const data = await listNodeGroups({ q, groupBy: dimension })
      if (
        token !== groupRefreshTokenRef.current ||
        groupByRef.current !== dimension ||
        stamp !== filterStampRef.current ||
        q !== filterRef.current.q
      ) {
        return
      }
      const groups = data.groups ?? []
      const keys = new Set(groups.map((group) => group.key))
      const surviving = [...expandedGroupsRef.current].filter((key) =>
        keys.has(key),
      )
      const nextExpanded =
        groups.length > 0 &&
        surviving.length === 0 &&
        !manualCollapseAllRef.current
          ? [groups[0].key]
          : surviving
      groupVersionRef.current += 1
      setGroupBuckets(groups)
      setGroupTotal(typeof data.total === "number" ? data.total : null)
      setGroupsError(null)
      setExpandedGroups(new Set(nextExpanded))
      setGroupRows((current) => {
        const next: Record<string, NodeGroupRowsState> = {}
        for (const [key, state] of Object.entries(current)) {
          if (keys.has(key)) next[key] = state
        }
        return next
      })
      for (const key of nextExpanded) void loadGroupPage(key, "")
    } catch (err) {
      if (
        token !== groupRefreshTokenRef.current ||
        groupByRef.current !== dimension ||
        stamp !== filterStampRef.current ||
        q !== filterRef.current.q
      ) {
        return
      }
      setGroupsError(
        err instanceof Error ? err.message : t("Failed to load node groups"),
      )
    }
  }, [loadGroupPage])

  // Group counts are fetched on q/filter/dimension changes only. A sort change
  // keeps the counts and only reloads the expanded groups' first page.
  useEffect(() => {
    const previous = groupPrevRef.current
    groupPrevRef.current = { groupBy, filter, sort, retry: groupsRetry }
    if (!groupBy) {
      groupFetchTokenRef.current += 1
      groupVersionRef.current += 1
      groupRefreshTokenRef.current += 1
      setGroupBuckets([])
      setGroupTotal(null)
      setGroupRows({})
      setExpandedGroups(new Set())
      setGroupsError(null)
      setGroupsLoading(false)
      return
    }
    const dimensionChanged = !previous || previous.groupBy !== groupBy
    if (dimensionChanged) manualCollapseAllRef.current = false
    const filterChanged = !previous || previous.filter !== filter
    const retryChanged = Boolean(previous && previous.retry !== groupsRetry)
    const sortChanged =
      Boolean(previous) &&
      !dimensionChanged &&
      !filterChanged &&
      !retryChanged &&
      !sameServerSort(previous.sort, sort)
    if (sortChanged) {
      // Counts stay valid; invalidate in-flight group pages and reload the open
      // groups with the new ordering. A groups request that was already running
      // (e.g. an initial load) is allowed to land; it uses the current sort.
      groupVersionRef.current += 1
      setGroupRows({})
      setGroupsError(null)
      setLoading(false)
      for (const key of expandedGroupsRef.current) void loadGroupPage(key, "")
      return
    }
    if (!dimensionChanged && !filterChanged && !retryChanged) return

    const token = ++groupFetchTokenRef.current
    ++groupVersionRef.current
    ++groupRefreshTokenRef.current
    setGroupsLoading(true)
    setGroupsError(null)
    setLoading(false)
    setError(null)
    setGroupBuckets([])
    setGroupTotal(null)
    setGroupRows({})
    if (dimensionChanged) setExpandedGroups(new Set())
    listNodeGroups({ q: filter.q, groupBy })
      .then((data) => {
        if (
          token !== groupFetchTokenRef.current ||
          groupByRef.current !== groupBy
        ) {
          return
        }
        const groups = data.groups ?? []
        const keys = new Set(groups.map((group) => group.key))
        // Keep the user's expansion for keys that still exist. When none
        // survive (first load, retry, or a q/filter change that replaced every
        // open group), open the first group so the grouped view never shows
        // zero rows — unless the user explicitly collapsed the last group.
        const surviving = [...expandedGroupsRef.current].filter((key) =>
          keys.has(key),
        )
        const expandFirst =
          groups.length > 0 &&
          (dimensionChanged ||
            (surviving.length === 0 && !manualCollapseAllRef.current))
        const nextExpanded = new Set(expandFirst ? [groups[0].key] : surviving)
        setGroupBuckets(groups)
        setGroupTotal(typeof data.total === "number" ? data.total : null)
        setGroupsLoading(false)
        setExpandedGroups(nextExpanded)
        for (const key of nextExpanded) void loadGroupPage(key, "")
      })
      .catch((err) => {
        if (
          token !== groupFetchTokenRef.current ||
          groupByRef.current !== groupBy
        ) {
          return
        }
        setGroupsError(
          err instanceof Error ? err.message : t("Failed to load node groups"),
        )
        setGroupsLoading(false)
      })
  }, [filter, groupBy, sort, groupsRetry, loadGroupPage])

  useEffect(() => {
    const previous = previousLoadRef.current
    previousLoadRef.current = { filter, sort, groupBy }
    // Grouped mode owns its own list requests; the ungrouped path stays dormant
    // until groupBy is cleared.
    if (groupBy) return
    // The first render always loads. After that, only a q/filter change or a
    // change of the server ordering refetches. Every sort key is server-side,
    // so the keyset cursor, the selection and the focused header all belong to
    // the new query. Two sort states with the same server params (default vs
    // last_seen desc) order identically, so they must not touch them.
    if (!previous || previous.groupBy) {
      void loadFirstPage(filter.q, filter.stamp, { preserveRows: false })
      return
    }
    const filterChanged = previous.filter !== filter
    if (!filterChanged && sameServerSort(previous.sort, sort)) return
    // Filter changes show the skeleton; a sort change keeps the table mounted
    // so the focused header button survives the request.
    const preserveRows = !filterChanged && nodesRef.current.length > 0
    void loadFirstPage(filter.q, filter.stamp, { preserveRows })
  }, [filter, sort, groupBy, loadFirstPage])

  // Mirrors the list reload into the filter dialog's live region. It only
  // reports transitions that happen while the dialog is open, so opening the
  // dialog does not announce a stale "updated" message.
  useEffect(() => {
    if (!filtersOpen) {
      setFilterStatus("idle")
      return
    }
    if (groupBy ? groupsLoading : loading) {
      setFilterStatus("loading")
      return
    }
    setFilterStatus((current) => (current === "loading" ? "done" : current))
  }, [filtersOpen, groupBy, groupsLoading, loading])

  // Stats and facets read the same applied q as the list. A newer request wins;
  // failures leave the list untouched and surface inside the stats block.
  useEffect(() => {
    const token = ++statsTokenRef.current
    const stamp = filter.stamp
    // Drop the previous q's numbers immediately: while the new request runs,
    // and if it fails, the cards must show "—" rather than counts that belong
    // to another query. Failed stats still render inline with Retry below and
    // leave the node list untouched.
    setNodeStats(null)
    setNodeFacets(null)
    setStatsLoading(true)
    setStatsError(null)
    Promise.all([getNodeStats(filter.q), getNodeFacets(filter.q)])
      .then(([nextStats, nextFacets]) => {
        if (token !== statsTokenRef.current || stamp !== filterStampRef.current) return
        setNodeStats(nextStats)
        setNodeFacets(nextFacets)
      })
      .catch((err: unknown) => {
        if (token !== statsTokenRef.current || stamp !== filterStampRef.current) return
        setStatsError(
          nodeQueryErrorMessage(err, t("Failed to load node statistics")),
        )
      })
      .finally(() => {
        if (token === statsTokenRef.current && stamp === filterStampRef.current) {
          setStatsLoading(false)
        }
      })
  }, [filter, statsRetry])

  useEffect(() => {
    const params = new URLSearchParams()
    if (query.trim()) params.set("q", query.trim())
    if (filters.protocol) params.set("proto", filters.protocol)
    if (filters.visibility) params.set("vis", filters.visibility)
    if (filters.trust) params.set("trust", filters.trust)
    if (filters.tier) params.set("tier", filters.tier)
    if (filters.sourceCategory) params.set("srccat", filters.sourceCategory)
    if (filters.reachability) params.set("probe", filters.reachability)
    if (filters.country) params.set("country", filters.country)
    if (filters.unlockStatus) params.set("unlock", filters.unlockStatus)
    if (filters.latencyMin) params.set("lmin", filters.latencyMin)
    if (filters.latencyMax) params.set("lmax", filters.latencyMax)
    if (filters.minSpeedMbps) params.set("spd", filters.minSpeedMbps)
    if (filters.minScore) params.set("smin", filters.minScore)
    if (filters.minUnlockCount) params.set("umin", filters.minUnlockCount)
    if (filters.lastSeenWithin) params.set("seen", filters.lastSeenWithin)
    if (filters.lastCheckedWithin) params.set("checked", filters.lastCheckedWithin)
    if (sort.key) {
      params.set("sort", sort.key)
      params.set("dir", sort.dir)
    }
    if (sort.key2) {
      params.set("sort2", sort.key2)
      params.set("dir2", sort.dir2 ?? "desc")
    }
    const cols = serializeColumnParam(columnPrefs)
    if (cols) params.set("cols", cols)
    const quickParam = serializeQuickParam(quick)
    if (quickParam) params.set("quick", quickParam)
    if (view) params.set("view", view)
    if (groupBy) params.set("groupBy", groupBy)
    if (nodeParam) params.set("node", nodeParam)
    const suffix = params.toString()
    const nextHash = `#nodes${suffix ? `?${suffix}` : ""}`
    if (window.location.hash !== nextHash) {
      window.history.replaceState(null, "", nextHash)
    }
  }, [query, filters, sort, columnPrefs, quick, view, groupBy, nodeParam])

  useEffect(() => {
    saveNodeColumnPreferences(columnPrefs)
  }, [columnPrefs])

  useEffect(() => {
    nodesRef.current = nodes
  }, [nodes])

  useEffect(() => {
    detailRef.current = detailTarget
  }, [detailTarget])

  useEffect(() => {
    setPromoteError(null)
  }, [detailTarget?.id])

  const clearSelection = () => setSelected(new Set())

  // Snapshot the selection: the dialog keeps its own target list even after
  // the table clears the selection on create.
  const openQueueDialog = () => {
    if (selected.size === 0) return
    setQueueTargets([...selected])
    setQueueOpen(true)
  }

  const applyFilter = (
    value: string,
    nextFilters: NodeFilterState = filters,
    nextQuick: ReadonlySet<QuickFilterId> = quickRef.current,
  ) => {
    clearSelection()
    // Clear counters in the same batch as the q change so no committed render
    // can show the previous query's numbers; the stats effect refetches.
    setNodeStats(null)
    setNodeFacets(null)
    setTotal(null)
    if (groupBy) {
      // Group counts and rows belong to the old q. Keep the expanded-key set so
      // the groups effect can re-expand surviving groups once counts arrive.
      setGroupBuckets([])
      setGroupTotal(null)
      setGroupRows({})
      setGroupsError(null)
      setGroupsLoading(true)
    }
    // The loaded rows and their cursor belong to the old q as well. Dropping
    // them keeps "Loaded"/"Showing" from pairing new totals with old rows and
    // makes the skeleton the only thing on screen until the new page lands.
    setNodes([])
    setNextCursor("")
    setLoading(true)
    setAppliedQuery(value.trim())
    setFilter({ q: composeQuery(value, nextFilters, nextQuick), stamp: Date.now() })
  }

  const {
    rangeState,
    clearRangeField,
    resetRangeState,
    handleRangeInput,
    flushRangeApply,
    handleRangeKeyDown,
    handleRangeChoice,
  } = useNodeRangeFilters({
    filters,
    setFilters,
    filtersRef,
    query,
    quickRef,
    applyFilter,
  })

  const rangeErrors = rangeDraftErrors(rangeState)
  const rangeErrorText = rangeErrors[0]?.message ?? ""

  const applyFilterRef = useRef(applyFilter)
  useEffect(() => {
    applyFilterRef.current = applyFilter
  })

  // Type-ahead search: every keystroke re-queries after a short pause, without
  // blocking input. Enter and the Search button still apply immediately; the
  // ref guard makes the pending timer a no-op after an explicit submit.
  useEffect(() => {
    const next = query.trim()
    if (!next || next === appliedQueryRef.current) return
    const handle = window.setTimeout(() => {
      if (query.trim() === appliedQueryRef.current) return
      appliedQueryRef.current = query.trim()
      applyFilterRef.current(query.trim(), filtersRef.current, quickRef.current)
    }, 300)
    searchTimerRef.current = handle
    return () => {
      window.clearTimeout(handle)
      if (searchTimerRef.current === handle) searchTimerRef.current = null
    }
  }, [query])

  const stopSearchTimer = () => {
    if (searchTimerRef.current !== null) {
      window.clearTimeout(searchTimerRef.current)
      searchTimerRef.current = null
    }
  }

  const resetQuery = () => {
    stopSearchTimer()
    resetRangeState()
    appliedQueryRef.current = ""
    setQuery("")
    setFilters(EMPTY_FILTERS)
    setQuick(new Set())
    quickRef.current = new Set()
    applyFilter("", EMPTY_FILTERS, new Set())
  }

  // Keeps the typed query and only removes the query text.
  const clearQuery = () => {
    stopSearchTimer()
    appliedQueryRef.current = ""
    setQuery("")
    applyFilter("", filters, quick)
  }

  const handleFilterChange = (key: keyof NodeFilterState, value: string) => {
    const next = { ...filters, [key]: value }
    setFilters(next)
    // unlockStatus has no query-language namespace yet; it filters loaded rows.
    if (key === "unlockStatus") {
      clearSelection()
      return
    }
    if (key === "sourceCategory") {
      const stripped = stripPerspectiveClause(query)
      if (stripped !== query.trim()) {
        stopSearchTimer()
        setQuery(stripped)
        appliedQueryRef.current = stripped
        applyFilter(stripped, next, quick)
        return
      }
    }
    applyFilter(query, next, quick)
  }


  const activePerspective = detectAssetPerspective(query, filters.sourceCategory)

  const selectAssetPerspective = (perspective: AssetPerspective) => {
    stopSearchTimer()
    const nextFilters = filters.sourceCategory
      ? { ...filters, sourceCategory: "" }
      : filters
    const nextQuery = applyPerspectiveToQuery(query, perspective)
    if (nextFilters !== filters) {
      setFilters(nextFilters)
      filtersRef.current = nextFilters
    }
    setQuery(nextQuery)
    appliedQueryRef.current = nextQuery.trim()
    applyFilter(nextQuery, nextFilters, quickRef.current)
  }

  // Clears the dropdown filters and loaded-only quick filters, keeping the query.
  const clearFilters = () => {
    const emptyQuick = new Set<QuickFilterId>()
    resetRangeState()
    setFilters(EMPTY_FILTERS)
    setQuick(emptyQuick)
    quickRef.current = emptyQuick
    applyFilter(query, EMPTY_FILTERS, emptyQuick)
  }

  const toggleQuick = (id: QuickFilterId) => {
    const next = new Set(quick)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    setQuick(next)
    quickRef.current = next
    const def = QUICK_FILTERS.find((item) => item.id === id)
    if (def?.token) {
      applyFilter(query, filters, next)
    } else {
      clearSelection()
    }
  }

  const toggleColumn = (key: NodeColumnKey, visible: boolean) => {
    setColumnPrefs((current) => {
      const next = {
        visible: new Set(current.visible),
        forced: new Set(current.forced),
        order: current.order,
      }
      if (visible) {
        next.visible.add(key)
        next.forced.add(key)
      } else {
        next.visible.delete(key)
        next.forced.delete(key)
      }
      return next
    })
  }

  const moveColumn = (key: NodeColumnKey, target: NodeColumnKey) => {
    setColumnPrefs((current) => swapNodeColumnOrder(current, key, target))
  }

  const resetColumnOrder = () => {
    setColumnPrefs((current) => ({
      ...current,
      order: defaultNodeColumnOrder(),
    }))
  }

  const selectAllColumns = () => {
    const visible = new Set<NodeColumnKey>()
    const forced = new Set<NodeColumnKey>()
    for (const column of NODE_COLUMNS) {
      visible.add(column.key)
      if (!column.required && column.priority > maxPriority) forced.add(column.key)
    }
    setColumnPrefs((current) => ({
      visible,
      forced,
      order: current.order,
    }))
  }

  const resetColumns = () => setColumnPrefs(defaultColumnPreferences())

  const activeFilterCount = Object.values(filters).filter(Boolean).length + quick.size
  const hasFilters = activeFilterCount > 0
  const hasQuery = appliedQuery.length > 0

  // unlockStatus and the two loaded-only quick filters have no query-language
  // namespace; they filter the loaded window only. Every sort key keeps the API
  // order, including unlock/unlockCount.
  const filterLoadedRows = useCallback(
    (rows: ProxyNode[]) => {
      if (!filters.unlockStatus && !quick.has("expiring")) {
        return rows
      }
      let base = rows
      if (filters.unlockStatus) {
        base = base.filter(
          (node) =>
            unlockStatusKey(node.inspectionUnlockStatus ?? node.unlockStatus) ===
            filters.unlockStatus,
        )
      }
      if (quick.has("expiring")) {
        base = base.filter((node) => isSourceExpiringSoon(node))
      }
      return base
    },
    [filters.unlockStatus, quick],
  )

  // Expanded groups contribute their loaded (and loaded-only-filtered) rows.
  const groupedRowsByKey = useMemo(() => {
    const map = new Map<string, ProxyNode[]>()
    if (!groupBy) return map
    for (const bucket of groupBuckets) {
      if (!expandedGroups.has(bucket.key)) continue
      map.set(
        bucket.key,
        filterLoadedRows(groupRows[bucket.key]?.rows ?? []),
      )
    }
    return map
  }, [groupBy, groupBuckets, expandedGroups, groupRows, filterLoadedRows])

  // Flatten every group header, its loaded rows, and its status/load-more row
  // into one virtualized sequence. nodeIndex points into displayNodes so focus,
  // selection and detail navigation keep their existing index semantics.
  const groupedItems = useMemo<GroupedTableItem[]>(() => {
    if (!groupBy) return []
    const items: GroupedTableItem[] = []
    let nodeIndex = 0
    for (const group of groupBuckets) {
      const expanded = expandedGroups.has(group.key)
      const state = groupRows[group.key]
      const rows = groupedRowsByKey.get(group.key) ?? []
      items.push({
        kind: "group",
        key: `group-header:${group.key}`,
        group,
        expanded,
      })
      if (!expanded) continue
      for (const node of rows) {
        items.push({
          kind: "node",
          key: `node:${node.id}`,
          node,
          nodeIndex,
        })
        nodeIndex += 1
      }
      const loading = !state || state.loading
      const needsStatus =
        loading ||
        Boolean(state?.error) ||
        rows.length === 0 ||
        Boolean(state?.nextCursor) ||
        Boolean(state?.loadingMore)
      if (needsStatus) {
        items.push({
          kind: "status",
          key: `group-status:${group.key}`,
          groupKey: group.key,
        })
      }
    }
    return items
  }, [groupBy, groupBuckets, expandedGroups, groupRows, groupedRowsByKey])

  // Raw loaded rows for the loaded-only counters and facet fallbacks. Grouped
  // mode only counts expanded groups, because collapsed rows are not part of
  // the visible loaded window.
  const loadedWindowNodes = useMemo(() => {
    if (!groupBy) return nodes
    const out: ProxyNode[] = []
    for (const bucket of groupBuckets) {
      if (!expandedGroups.has(bucket.key)) continue
      out.push(...(groupRows[bucket.key]?.rows ?? []))
    }
    return out
  }, [groupBy, groupBuckets, expandedGroups, groupRows, nodes])

  const displayNodes = useMemo(() => {
    if (!groupBy) return filterLoadedRows(nodes)
    const out: ProxyNode[] = []
    for (const item of groupedItems) {
      if (item.kind === "node") out.push(item.node)
    }
    return out
  }, [groupBy, groupedItems, nodes, filterLoadedRows])

  useEffect(() => {
    displayNodesRef.current = displayNodes
  }, [displayNodes])

  const openNodeById = useCallback((id: string) => {
    const cached =
      nodesRef.current.find((item) => item.id === id) ??
      Object.values(groupRowsRef.current)
        .flatMap((state) => state.rows)
        .find((item) => item.id === id)
    if (cached) {
      setDetailTarget(cached)
      setNodeParam(cached.id)
      const index = displayNodesRef.current.findIndex((item) => item.id === id)
      if (index >= 0) setRevealIndex(index)
      return
    }
    getNode(id)
      .then((fetched) => {
        setDetailTarget(fetched)
        setNodeParam(fetched.id)
        const index = displayNodesRef.current.findIndex(
          (item) => item.id === fetched.id,
        )
        if (index >= 0) setRevealIndex(index)
      })
      .catch(() => {
        // Blocked or deleted nodes return 404; drop the dead deep link.
        setNodeParam("")
      })
  }, [])

  // Opens deep links when hash links arrive while mounted.
  useEffect(() => {
    const sync = () => {
      const id = nodeIdFromHash()
      if (!id) return
      if (detailRef.current?.id === id) return
      setNodeParam(id)
      openNodeById(id)
    }
    window.addEventListener("hashchange", sync)
    return () => window.removeEventListener("hashchange", sync)
  }, [openNodeById])

  // Grouped deep links wait for the expanded groups' first page because a
  // cached node avoids a getNode round-trip. A node outside the loaded groups
  // (collapsed or filtered out) still opens through the existing getNode
  // fallback; grouping is never expanded just to reveal it.
  useEffect(() => {
    if (!groupBy) return
    const id = nodeIdFromHash()
    if (!id || detailRef.current?.id === id) return
    if (groupsLoading) return
    const pending = [...expandedGroups].some((key) => {
      const state = groupRows[key]
      return !state || state.loading
    })
    if (pending) return
    if (groupDeepLinkRef.current === id) return
    groupDeepLinkRef.current = id
    openNodeById(id)
  }, [groupBy, groupsLoading, expandedGroups, groupRows, openNodeById])

  // Country options come from the full q-filtered catalog when facets are
  // available; the loaded window is only a fallback while facets are missing.
  const countryOptions = useMemo(() => {
    const codes = new Set<string>()
    if (nodeFacets) {
      for (const bucket of nodeFacets.country) {
        const code = bucket.value.trim().toUpperCase()
        if (code) codes.add(code)
      }
    } else {
      for (const node of loadedWindowNodes) {
        const code = (node.country ?? "").trim().toUpperCase()
        if (code) codes.add(code)
      }
    }
    if (filters.country) codes.add(filters.country)
    return Array.from(codes).sort()
  }, [nodeFacets, loadedWindowNodes, filters.country])

  const loadedUnlockCounts = useMemo(() => {
    const counts = new Map<string, number>()
    for (const node of loadedWindowNodes) {
      const key = unlockStatusKey(
        node.inspectionUnlockStatus ?? node.unlockStatus,
      )
      counts.set(key, (counts.get(key) ?? 0) + 1)
    }
    return counts
  }, [loadedWindowNodes])

  const loadedExpiringCount = useMemo(
    () => loadedWindowNodes.filter((node) => isSourceExpiringSoon(node)).length,
    [loadedWindowNodes],
  )

  const quickFilterCount = (id: QuickFilterId): number | undefined => {
    switch (id) {
      case "healthy":
        return sumFacetCounts(nodeFacets?.tier, ["core", "good"])
      case "unreachable":
        return facetCount(nodeFacets?.tier, "dead")
      case "public":
        return facetCount(nodeFacets?.visibility, "public")
      case "disabled":
        return facetCount(nodeFacets?.enabled, "false")
      case "unprobed":
        return facetCount(nodeFacets?.reachability, "unknown")
      case "expiring":
        return loadedExpiringCount
    }
  }

  const isWide = useMediaQuery("(min-width: 1440px)")
  const isMid = useMediaQuery("(min-width: 1280px)")
  const isTableLayout = useMediaQuery("(min-width: 1024px)")
  const maxPriority: 1 | 2 | 3 = isWide ? 3 : isMid ? 2 : 1
  const effectiveView: NodeView =
    !isTableLayout || view === "cards" ? "cards" : "table"
  const visibleColumns = useMemo(
    () => effectiveNodeColumns(columnPrefs, maxPriority),
    [columnPrefs, maxPriority],
  )
  // Default columns keep their registry CSS track (`minmax(170px,3fr)`, ...)
  // so flexible tracks fill a wide viewport without introducing a fixed-width
  // overflow at 1440. Only columns the user actually resized switch to a pixel
  // track; resetting a width removes the override and restores the track.
  const columnLayout = useMemo(() => {
    const pixelWidths = visibleColumns.map((column) =>
      nodeColumnPixelWidth(column, columnWidths),
    )
    return {
      columns: visibleColumns,
      pixelWidths,
      template: visibleColumns
        .map((column, index) => {
          const pixel = pixelWidths[index]
          return pixel == null ? column.width : `${pixel}px`
        })
        .join(" "),
      minWidth: visibleColumns.reduce(
        (sum, column, index) => sum + (pixelWidths[index] ?? column.minWidth),
        0,
      ),
      count: visibleColumns.length,
    }
  }, [visibleColumns, columnWidths])

  const {
    cellMenu,
    cellMenuModel,
    copyNotice,
    pendingCellFocusRef,
    closeCellMenu,
    handleCellMenuAction,
    handleCellContextMenu,
    handleCellMenuKeyDown,
  } = useCellMenu({
    effectiveView,
    query,
    stopSearchTimer,
    setQuery,
    setAppliedQuery: (next: string) => {
      appliedQueryRef.current = next
    },
    applyFilter,
    onFilterChange: handleFilterChange,
  })

  /**
   * Best-known width of a visible column: the user-resized pixel width when
   * present, otherwise the measured CSS track, with the registry minimum only
   * as a pre-measurement fallback. The first resize step must use the real
   * track width, not a fabricated fixed default.
   */
  const columnPixelWidth = useCallback(
    (index: number) => {
      const column = columnLayout.columns[index]
      if (!column) return 0
      return (
        columnLayout.pixelWidths[index] ??
        measuredColumnWidths[column.key] ??
        defaultNodeColumnWidth(column)
      )
    },
    [columnLayout, measuredColumnWidths],
  )

  // The header row is rendered once (not virtualized), so it is the cheapest
  // place to measure the actual track widths after layout. Only meaningful
  // changes are committed; this prevents a measure/render loop.
  const measureColumnWidths = useCallback(() => {
    const row = headerRowRef.current
    if (!row) return
    const next: Partial<Record<NodeColumnKey, number>> = {}
    row.querySelectorAll<HTMLElement>("[data-column-key]").forEach((cell) => {
      const key = cell.dataset.columnKey as NodeColumnKey | undefined
      if (!key) return
      const width = cell.getBoundingClientRect().width
      if (width > 0) next[key] = width
    })
    setMeasuredColumnWidths((current) => {
      const keys = Object.keys(next) as NodeColumnKey[]
      if (keys.length === 0) return current
      if (keys.length !== Object.keys(current).length) return next
      for (const key of keys) {
        if (Math.abs((current[key] ?? -1) - (next[key] ?? 0)) > 0.5) return next
      }
      return current
    })
  }, [])

  useLayoutEffect(() => {
    measureColumnWidths()
  }, [measureColumnWidths, columnLayout.template, effectiveView, loading])

  // Container width changes redistribute the flexible tracks, so remeasure.
  useEffect(() => {
    if (effectiveView !== "table" || loading) return
    const element = parentRef.current
    if (!element || typeof ResizeObserver === "undefined") return
    const observer = new ResizeObserver(() => measureColumnWidths())
    observer.observe(element)
    return () => observer.disconnect()
  }, [measureColumnWidths, effectiveView, loading])

  const loadMore = async () => {
    if (!nextCursor || loadingMoreRef.current) return
    const token = queryTokenRef.current
    const stamp = filter.stamp
    const cursor = nextCursor
    loadingMoreRef.current = true
    setLoadingMore(true)
    setLoadMoreError(null)
    try {
      const data = await listNodes({
        q: filter.q,
        limit: 50,
        cursor,
        // Replay the ordering that issued the cursor even if the UI state has
        // moved on before this request started.
        ...pageSortRef.current,
      })
      if (token !== queryTokenRef.current || stamp !== filterStampRef.current) return
      setNodes((current) => [...current, ...(data.nodes ?? [])])
      setNextCursor(data.nextCursor ?? "")
    } catch (err) {
      if (token !== queryTokenRef.current || stamp !== filterStampRef.current) return
      // Keep the rows already on screen; only the footer shows the failure.
      setLoadMoreError(
        err instanceof Error ? err.message : t("Failed to load more nodes"),
      )
    } finally {
      loadingMoreRef.current = false
      setLoadingMore(false)
    }
  }

  const maybeAutoLoad = (element: HTMLDivElement) => {
    if (!nextCursor || loadingMoreRef.current) return
    if (element.scrollHeight - element.scrollTop - element.clientHeight > 600) return
    void loadMore()
  }

  loadMoreRef.current = () => {
    void loadMore()
  }

  useEffect(() => {
    if (effectiveView !== "table" || groupBy) return
    const sentinel = loadMoreSentinelRef.current
    if (!sentinel || typeof IntersectionObserver === "undefined") return
    const observer = new IntersectionObserver(
      (entries) => {
        if (!entries.some((entry) => entry.isIntersecting)) return
        if (!nextCursor || loading || loadingMoreRef.current) return
        loadMoreRef.current?.()
      },
      { root: parentRef.current, rootMargin: "200px 0px" },
    )
    observer.observe(sentinel)
    return () => observer.disconnect()
  }, [effectiveView, groupBy, nextCursor, loading, nodes.length])

  const handleSearch = (event: FormEvent) => {
    event.preventDefault()
    if (searchTimerRef.current !== null) {
      window.clearTimeout(searchTimerRef.current)
      searchTimerRef.current = null
    }
    const next = query.trim()
    appliedQueryRef.current = next
    applyFilter(next)
  }

  const toggleSelected = (id: string, checked: boolean) => {
    setSelected((current) => {
      const next = new Set(current)
      if (checked) next.add(id)
      else next.delete(id)
      return next
    })
  }

  const allSelected = displayNodes.length > 0 && displayNodes.every((node) => selected.has(node.id))
  const someSelected = displayNodes.some((node) => selected.has(node.id))

  const toggleAll = (checked: boolean) => {
    setSelected(checked ? new Set(displayNodes.map((node) => node.id)) : new Set())
  }

  // Counters come from /nodes/stats and /nodes/facets over the full applied q.
  // The loaded window only feeds the explicitly loaded-only controls. The total
  // must come from the current q only (list response, then stats response,
  // both guarded by the filter stamp); falling back to nodes.length would pair
  // a new q with a partial page. Unknown renders as "—".
  const totalCount = groupBy
    ? (groupTotal ?? nodeStats?.total ?? null)
    : (total ?? nodeStats?.total ?? null)
  const totalCountLabel = totalCount == null ? "—" : totalCount.toLocaleString()
  const loadedCount = loadedCountLabel(
    groupBy,
    groupsLoading,
    displayNodes.length,
    loading,
    nodes.length,
  )

  const activeSortValue = sortStateValue(sort)
  const isStandardSort = SORT_OPTIONS.some((option) => option.value === activeSortValue)
  const customSortLabel = sort.key
    ? `${t(SORT_KEY_LABELS[sort.key])} ${sort.dir === "asc" ? "↑" : "↓"}`
    : t("Default order")

  const changeGroupBy = (value: NodeGroupDimension | "") => {
    if (value === groupBy) return
    clearSelection()
    manualCollapseAllRef.current = false
    groupDeepLinkRef.current = ""
    setRevealIndex(null)
    if (parentRef.current) parentRef.current.scrollTop = 0
    setGroupBy(value)
    setGroupsError(null)
    if (value) {
      setGroupBuckets([])
      setGroupTotal(null)
      setGroupRows({})
      setExpandedGroups(new Set())
      setGroupsLoading(true)
      setLoading(false)
      setError(null)
      setNodes([])
      setNextCursor("")
      setLoadMoreError(null)
      setSorting(false)
    } else {
      // Clearing grouping returns to the untouched HEAD list path; its effect
      // sees previousLoadRef.groupBy change and fetches a fresh first page.
      setGroupBuckets([])
      setGroupTotal(null)
      setGroupRows({})
      setExpandedGroups(new Set())
      setGroupsLoading(false)
      setLoading(true)
      setError(null)
      setTotal(null)
      setNodes([])
      setNextCursor("")
    }
  }

  const toggleGroup = (key: string) => {
    const current = expandedGroupsRef.current
    const expanded = current.has(key)
    const next = new Set(current)
    if (expanded) next.delete(key)
    else next.add(key)
    // Remember an explicit collapse of the last open group so a later count
    // reload cannot reopen the first group against the user's intent.
    manualCollapseAllRef.current = next.size === 0
    setExpandedGroups(next)
    // Lazy-load a group the first time it is opened; collapsing only hides
    // rows and keeps the cached page.
    if (!expanded && !groupRowsRef.current[key]) {
      void loadGroupPage(key, "")
    }
  }

  const loadGroupMore = (key: string, focusAfterLoad = false) => {
    const state = groupRowsRef.current[key]
    if (!state?.nextCursor || state.loading) return
    if (focusAfterLoad) {
      groupFocusRequestRef.current = {
        groupKey: key,
        previousCount: state.rows.length,
        kind: "load-more",
      }
    }
    void loadGroupPage(key, state.nextCursor)
  }

  const retryGroupFirstPage = (key: string) => {
    groupFocusRequestRef.current = {
      groupKey: key,
      previousCount: 0,
      kind: "retry",
    }
    void loadGroupPage(key, "")
  }

  const retryGroupLoadMore = (key: string) => {
    const state = groupRowsRef.current[key]
    if (!state) return
    groupFocusRequestRef.current = {
      groupKey: key,
      previousCount: state.rows.length,
      kind: "load-more",
    }
    void loadGroupPage(key, state.nextCursor)
  }

  const retryGroups = () => {
    groupsFocusRequestRef.current = "start"
    setGroupsRetry((current) => current + 1)
  }

  const changeSort = (next: SortState) => {
    // A server sort replaces the page, so the old selection no longer applies.
    // The table and the focused header button stay mounted.
    clearSelection()
    setSort(next)
  }

  const handleSortChange = (value: string) => {
    const keepSecondary = (nextKey: NodeSortKey | null, nextDir: SortDirection): SortState => {
      const effectiveNextPrimary = nextKey ?? "lastSeen"
      if (sort.key2 && sort.key2 !== effectiveNextPrimary) {
        return { key: nextKey, dir: nextDir, key2: sort.key2, dir2: sort.dir2 }
      }
      return { key: nextKey, dir: nextDir }
    }
    const option = SORT_OPTIONS.find((item) => item.value === value)
    if (option) {
      changeSort(keepSecondary(option.key, option.dir))
      return
    }
    const [key, dir] = value.split(":") as [NodeSortKey, SortDirection]
    if (SORT_KEYS.includes(key) && (dir === "asc" || dir === "desc")) {
      changeSort(keepSecondary(key, dir))
    }
  }

  const toggleSort = (key: NodeSortKey) => {
    const nextDir: SortDirection =
      sort.key === key
        ? sort.dir === "asc"
          ? "desc"
          : "asc"
        : key === "lastSeen"
          ? "desc"
          : "asc"
    changeSort(
      sort.key2 && sort.key2 !== key
        ? { key, dir: nextDir, key2: sort.key2, dir2: sort.dir2 }
        : { key, dir: nextDir },
    )
  }

  // Keeps the ungrouped list and every cached group page in sync after a row
  // edit (enable/disable, alias/note), without refetching group counts.
  const patchLoadedNode = (updated: ProxyNode) => {
    setNodes((current) =>
      current.map((item) => (item.id === updated.id ? updated : item)),
    )
    setGroupRows((current) => {
      let changed = false
      const next: Record<string, NodeGroupRowsState> = {}
      for (const [key, state] of Object.entries(current)) {
        let rowChanged = false
        const rows = state.rows.map((item) => {
          if (item.id !== updated.id) return item
          rowChanged = true
          return updated
        })
        if (rowChanged) changed = true
        next[key] = rowChanged ? { ...state, rows } : state
      }
      return changed ? next : current
    })
  }

  const toggleNodeEnabled = async (node: ProxyNode) => {
    if (togglingNodeId) return
    setTogglingNodeId(node.id)
    setError(null)
    try {
      const updated = await updateNodeEnabled(node.id, !node.enabled)
      patchLoadedNode(updated)
      setDetailTarget((current) => (current?.id === updated.id ? updated : current))
      // The row changed its "enabled" bucket: refresh counts and open pages so
      // it moves (or disappears) instead of staying in a stale group.
      if (groupByRef.current === "enabled") void refreshEnabledGroups()
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to update node"))
    } finally {
      setTogglingNodeId(null)
    }
  }

  const togglePromoteMainstream = async (node: ProxyNode, promote: boolean) => {
    if (promotingNodeId) return
    setPromotingNodeId(node.id)
    setPromoteError(null)
    try {
      await tagNode(
        node.id,
        promote ? [PROMOTED_MAINSTREAM_TAG] : [],
        promote ? [] : [PROMOTED_MAINSTREAM_TAG],
      )
      try {
        const fresh = await getNode(node.id)
        patchLoadedNode(fresh)
        setDetailTarget((current) => (current?.id === fresh.id ? fresh : current))
      } catch {
        // List refresh below still reconciles state if single-node fetch fails.
      }
      setFilter({ q: filterRef.current.q, stamp: Date.now() })
    } catch (err) {
      setPromoteError(
        err instanceof Error ? err.message : t("Failed to update promotion status"),
      )
    } finally {
      setPromotingNodeId(null)
    }
  }

  const toggleNodeRoleTag = async (
    node: ProxyNode,
    roleTag: "role:relay" | "role:landing",
    enabled: boolean,
  ) => {
    if (updatingRoleTag) return
    setUpdatingRoleTag(roleTag)
    setError(null)
    try {
      await tagNode(
        node.id,
        enabled ? [roleTag] : [],
        enabled ? [] : [roleTag],
      )
      try {
        const fresh = await getNode(node.id)
        patchLoadedNode(fresh)
        setDetailTarget((current) => (current?.id === fresh.id ? fresh : current))
      } catch {
        // List refresh below still reconciles state.
      }
      setFilter({ q: filterRef.current.q, stamp: Date.now() })
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to update node role"))
    } finally {
      setUpdatingRoleTag(null)
    }
  }

  const bulkDeleteSelected = () => {
    if (selected.size === 0) return
    const ids = Array.from(selected)
    setConfirmRequest({
      title: t("Delete {count} nodes?", { count: ids.length }),
      description: t("This permanently removes the selected nodes and their credentials; the deletion is recorded in the audit log."),
      confirmLabel: t("Delete"),
      destructive: true,
      action: () => {
        void (async () => {
          try {
            await bulkMutateNodes({ nodeIds: ids, delete: true })
            clearSelection()
            setFilter({ q: filterRef.current.q, stamp: Date.now() })
          } catch (err) {
            setError(err instanceof Error ? err.message : t("Failed to delete nodes"))
          }
        })()
      },
    })
  }

  const bulkToggleEnabled = async (enabled: boolean) => {
    if (selected.size === 0 || bulkToggle) return
    const ids = Array.from(selected)
    setBulkToggle(enabled ? "enable" : "disable")
    setError(null)
    try {
      await updateNodesEnabled(ids, enabled)
      const idSet = new Set(ids)
      setNodes((current) => current.map((item) => (idSet.has(item.id) ? { ...item, enabled } : item)))
      setGroupRows((current) => {
        let changed = false
        const next: Record<string, NodeGroupRowsState> = {}
        for (const [key, state] of Object.entries(current)) {
          let rowChanged = false
          const rows = state.rows.map((item) => {
            if (!idSet.has(item.id)) return item
            rowChanged = true
            return { ...item, enabled }
          })
          if (rowChanged) changed = true
          next[key] = rowChanged ? { ...state, rows } : state
        }
        return changed ? next : current
      })
      setDetailTarget((current) => (current && idSet.has(current.id) ? { ...current, enabled } : current))
      if (groupByRef.current === "enabled") {
        // Membership moved between the enabled/disabled buckets; reload counts
        // and pages and keep the selection so the refresh preserves it.
        void refreshEnabledGroups()
      } else {
        clearSelection()
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to update nodes"))
    } finally {
      setBulkToggle(null)
    }
  }

  const tableItemCount = groupBy ? groupedItems.length : displayNodes.length
  // displayNodes index -> flattened virtual item index. Group headers and status
  // rows sit between node rows, so scroll/focus can no longer use the row index
  // as the virtualizer index.
  const displayRowToFlatIndex = useMemo(() => {
    const map = new Map<number, number>()
    if (!groupBy) return map
    groupedItems.forEach((item, index) => {
      if (item.kind === "node") map.set(item.nodeIndex, index)
    })
    return map
  }, [groupBy, groupedItems])
  // True while the first page of any open group is still in flight. Used to
  // hold focus/empty-state transitions until the grouped rows settle.
  const groupPagesLoading =
    groupBy !== "" &&
    (groupsLoading ||
      [...expandedGroups].some((key) => {
        const state = groupRows[key]
        return !state || state.loading
      }))
  // oxlint-disable-next-line react/incompatible-library -- @tanstack/react-virtual is intentionally used for virtualized grids
  const virtualizer = useVirtualizer({
    count: tableItemCount,
    getScrollElement: () => parentRef.current,
    estimateSize: (index) => {
      if (!groupBy) return NODE_ROW_HEIGHT
      const item = groupedItems[index]
      if (item?.kind === "group") return GROUP_HEADER_HEIGHT
      if (item?.kind === "status") return GROUP_STATUS_HEIGHT
      return NODE_ROW_HEIGHT
    },
    overscan: 12,
    getItemKey: (index) => {
      if (groupBy) return groupedItems[index]?.key ?? index
      return displayNodes[index]?.id ?? index
    },
  })

  // Scrolls the virtualizer to a displayNodes row, translating it through the
  // flattened grouped-item index when grouping is active.
  const scrollToDisplayIndex = useCallback(
    (row: number, align: "auto" | "center" | "start" | "end" = "auto") => {
      const flat = groupBy
        ? displayRowToFlatIndex.get(row)
        : row < displayNodes.length
          ? row
          : undefined
      if (flat == null) return
      virtualizer.scrollToIndex(flat, { align })
    },
    [groupBy, displayRowToFlatIndex, displayNodes.length, virtualizer],
  )

  useLayoutEffect(() => {
    virtualizer.measure()
  }, [groupBy, virtualizer])

  // Moves focus to a table cell, scrolling the virtualizer when its row is
  // currently unmounted. The cell's onFocus handler then records the roving
  // tab stop, so the focused cell is also where Tab re-enters the table.
  const focusGridCell = useCallback(
    (row: number, column: NodeColumnKey) => {
      const findCell = () =>
        parentRef.current?.querySelector<HTMLElement>(
          `[data-node-index="${row}"] [data-column-key="${column}"]`,
        ) ?? null
      const existing = findCell()
      if (existing) {
        existing.focus()
        return
      }
      scrollToDisplayIndex(row)
      // The rowgroup re-renders asynchronously after the scroll; focus the new
      // cell once React has committed the virtualized rows.
      window.requestAnimationFrame(() => {
        window.requestAnimationFrame(() => findCell()?.focus())
      })
    },
    [scrollToDisplayIndex],
  )

  // Restores grid focus after a cell-menu Filter/Exclude. The query reload
  // replaces the rows (and unmounts the cell the menu was opened from), so
  // wait until the new page has landed, then focus the same node/column — or
  // the same column at the nearest surviving row for an Exclude.
  useEffect(() => {
    const pending = pendingCellFocusRef.current
    if (!pending || loading || groupPagesLoading) return
    pendingCellFocusRef.current = null
    if (displayNodes.length === 0) {
      // Excluding the last matching row leaves no cell to restore focus to.
      // Move to the empty-state action (Clear query / Clear filters) instead
      // of letting focus fall to <body>.
      const target =
        document.querySelector<HTMLElement>("[data-node-empty-action]") ??
        document.querySelector<HTMLElement>("[data-node-empty-state]")
      target?.focus()
      return
    }
    const index = displayNodes.findIndex((node) => node.id === pending.nodeId)
    const row =
      index >= 0 ? index : Math.min(pending.row, displayNodes.length - 1)
    focusGridCell(row, pending.column)
  }, [loading, groupPagesLoading, displayNodes, focusGridCell, pendingCellFocusRef])

  const focusGroupHeader = useCallback((key: string) => {
    const target =
      findGroupElement("data-node-group-toggle", key) ??
      document.querySelector<HTMLElement>("[data-node-group-toggle]")
    target?.focus()
  }, [])

  const focusGroupRow = useCallback(
    (nodeId: string, groupKey: string) => {
      if (effectiveView === "cards") {
        const section = findGroupElement("data-node-group-key", groupKey)
        const article =
          section &&
          Array.from(
            section.querySelectorAll<HTMLElement>("[data-node-id]"),
          ).find((element) => element.dataset.nodeId === nodeId)
        const target =
          article?.querySelector<HTMLElement>("[data-node-open]") ?? article
        if (!target) return false
        target.focus()
        return true
      }
      const index = displayNodesRef.current.findIndex(
        (node) => node.id === nodeId,
      )
      if (index < 0) return false
      const column = columnLayout.columns.find(
        (item) => item.key !== "select" && item.key !== "actions",
      )
      if (!column) return false
      focusGridCell(index, column.key)
      return true
    },
    [effectiveView, columnLayout, focusGridCell],
  )

  // Load more / Retry disable or replace their own button while the request is
  // in flight, which drops focus to <body>. Once the group settles, focus the
  // first newly appended row; with no new row, the still-present Load more
  // button or the group header. A failed retry goes back to its Retry button.
  useEffect(() => {
    const request = groupFocusRequestRef.current
    if (!request || !groupBy) return
    const state = groupRows[request.groupKey]
    if (!state) {
      // The group disappeared (e.g. an enable/disable refresh); fall back.
      groupFocusRequestRef.current = null
      focusGroupHeader(request.groupKey)
      return
    }
    if (state.loading || state.loadingMore) return
    groupFocusRequestRef.current = null
    if (state.error) {
      const retry =
        findGroupElement("data-group-retry", request.groupKey) ??
        document.querySelector<HTMLElement>("[data-group-retry]")
      retry?.focus()
      return
    }
    const target =
      state.rows[request.previousCount] ??
      (request.kind === "retry" ? state.rows[0] : undefined)
    if (
      target &&
      focusGroupRow(target.id, request.groupKey)
    ) {
      return
    }
    if (request.kind === "load-more") {
      const more = findGroupElement("data-group-load-more", request.groupKey)
      if (more) {
        more.focus()
        return
      }
    }
    focusGroupHeader(request.groupKey)
  }, [groupBy, groupRows, focusGroupRow, focusGroupHeader])

  // The whole-groups error banner unmounts its Retry button as soon as the
  // retry starts. Wait until the reload has been observed and settled, then
  // focus the first group header (or the banner's Retry again on failure).
  useEffect(() => {
    const phase = groupsFocusRequestRef.current
    if (!phase) return
    if (phase === "start") {
      if (groupsLoading) groupsFocusRequestRef.current = "settle"
      return
    }
    if (groupsLoading) return
    groupsFocusRequestRef.current = null
    if (groupsError) {
      document
        .querySelector<HTMLElement>("[data-group-retry-all]")
        ?.focus()
      return
    }
    if (groupBuckets.length === 0) return
    const first =
      expandedGroupsRef.current.values().next().value ?? groupBuckets[0]?.key
    if (first != null) focusGroupHeader(first)
  }, [groupsLoading, groupsError, groupBuckets, focusGroupHeader])

  // Arrow keys rove between data cells while a cell itself has focus. Keys
  // pressed inside a cell's controls (select checkbox, node link, row actions)
  // keep their native behavior, and select/actions cells are skipped because
  // their controls are already in the Tab order.
  const handleCellNavigationKeyDown = (
    event: ReactKeyboardEvent<HTMLDivElement>,
    row: number,
    column: NodeColumnKey,
  ) => {
    if (event.target !== event.currentTarget) return
    if (event.altKey || event.ctrlKey || event.metaKey) return
    const keys = columnLayout.columns
      .map((item) => item.key)
      .filter(
        (key): key is NodeColumnKey =>
          key !== "select" && key !== "actions",
      )
    const index = keys.indexOf(column)
    if (index < 0) return
    let nextRow = row
    let nextColumn = column
    switch (event.key) {
      case "ArrowRight": {
        const next = keys[index + 1]
        if (!next) return
        nextColumn = next
        break
      }
      case "ArrowLeft": {
        const previous = keys[index - 1]
        if (!previous) return
        nextColumn = previous
        break
      }
      case "ArrowDown":
        if (row >= displayNodes.length - 1) return
        nextRow = row + 1
        break
      case "ArrowUp":
        if (row <= 0) return
        nextRow = row - 1
        break
      case "Home": {
        const first = keys[0]
        if (!first) return
        nextColumn = first
        break
      }
      case "End": {
        const last = keys[keys.length - 1]
        if (!last) return
        nextColumn = last
        break
      }
      default:
        return
    }
    event.preventDefault()
    event.stopPropagation()
    focusGridCell(nextRow, nextColumn)
    if (detailRef.current && nextRow !== row) {
      const nextNode = displayNodes[nextRow]
      if (nextNode) {
        setDetailTarget(nextNode)
        setNodeParam(nextNode.id)
        setRevealIndex(nextRow)
      }
    }
  }


  useEffect(() => {
    if (revealIndex === null || effectiveView !== "table") return
    scrollToDisplayIndex(revealIndex, "center")
  }, [revealIndex, effectiveView, scrollToDisplayIndex])

  const openNodeDetail = (node: ProxyNode, index?: number) => {
    const targetIndex =
      index ?? displayNodes.findIndex((item) => item.id === node.id)
    setDetailTarget(node)
    setNodeParam(node.id)
    if (targetIndex >= 0) setRevealIndex(targetIndex)
  }

  const closeNodeDetail = () => {
    setDetailTarget(null)
    setNodeParam("")
  }

  const detailIndex = detailTarget
    ? displayNodes.findIndex((item) => item.id === detailTarget.id)
    : -1

  const showAdjacentNode = (delta: number) => {
    if (detailIndex < 0) return
    const target = displayNodes[detailIndex + delta]
    if (target) openNodeDetail(target, detailIndex + delta)
  }

  const hasBlockingModal =
    filtersOpen ||
    columnsOpen ||
    queryHelpOpen ||
    bulkOpen ||
    queueOpen ||
    Boolean(tagTarget) ||
    Boolean(probeTarget) ||
    Boolean(displayEditTarget) ||
    Boolean(confirmRequest) ||
    Boolean(cellMenu)

  // Keyboard navigation while the right-side Inspector (or mobile dialog) is open:
  // Escape closes the Inspector; ArrowUp/ArrowDown/ArrowLeft/ArrowRight/j/k step
  // through adjacent nodes without leaving the table.
  useEffect(() => {
    if (!detailTarget || hasBlockingModal) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented) return
      const activeView = document.documentElement.dataset.activeView
      if (activeView !== "nodes") return
      if (event.ctrlKey || event.metaKey || event.altKey) return
      const target = event.target
      if (
        target instanceof HTMLElement &&
        target.closest("input, textarea, select, [contenteditable='true']")
      ) {
        return
      }
      if (event.key === "Escape") {
        event.preventDefault()
        setDetailTarget(null)
        setNodeParam("")
        return
      }
      const inTabList =
        target instanceof HTMLElement && Boolean(target.closest("[role='tablist']"))
      if (
        event.key === "ArrowUp" ||
        event.key === "k" ||
        event.key === "K" ||
        (event.key === "ArrowLeft" && !inTabList)
      ) {
        const list = displayNodesRef.current
        const idx = list.findIndex((item) => item.id === detailRef.current?.id)
        if (idx > 0) {
          event.preventDefault()
          const prev = list[idx - 1]
          setDetailTarget(prev)
          setNodeParam(prev.id)
          setRevealIndex(idx - 1)
        }
      } else if (
        event.key === "ArrowDown" ||
        event.key === "j" ||
        event.key === "J" ||
        (event.key === "ArrowRight" && !inTabList)
      ) {
        const list = displayNodesRef.current
        const idx = list.findIndex((item) => item.id === detailRef.current?.id)
        if (idx >= 0 && idx < list.length - 1) {
          event.preventDefault()
          const next = list[idx + 1]
          setDetailTarget(next)
          setNodeParam(next.id)
          setRevealIndex(idx + 1)
        }
      }
    }
    window.addEventListener("keydown", onKeyDown)
    return () => window.removeEventListener("keydown", onKeyDown)
  }, [detailTarget, hasBlockingModal])

  const emptyKind: NodeEmptyKind = hasQuery
    ? "query"
    : hasFilters
      ? "filters"
      : "catalog"
  const handleEmptyAction = () => {
    if (emptyKind === "query") clearQuery()
    else if (emptyKind === "filters") clearFilters()
  }

  const activeChips: ActiveChip[] = []
  if (query.trim()) {
    const described = describeNodeQuery(query.trim())
    activeChips.push({
      key: "query",
      label: t("Query"),
      value: query.trim(),
      displayValue: described ?? undefined,
      mono: described == null,
      onRemove: clearQuery,
    })
  }
  for (const def of QUICK_FILTERS) {
    if (quick.has(def.id)) {
      activeChips.push({
        key: `quick-${def.id}`,
        label: t(def.label),
        count: quickFilterCount(def.id),
        countScope: def.loadedOnly ? "loaded" : "full",
        onRemove: () => toggleQuick(def.id),
      })
    }
  }
  const filterEntries: Array<{
    key: keyof NodeFilterState
    label: string
    value: string
    count?: number
    countScope?: "full" | "loaded"
  }> = [
    {
      key: "protocol",
      label: t("Protocol"),
      value: filters.protocol,
      count: facetCount(nodeFacets?.protocol, filters.protocol),
      countScope: "full",
    },
    {
      key: "visibility",
      label: t("Visibility"),
      value: filters.visibility ? t(filters.visibility) : "",
      count: facetCount(nodeFacets?.visibility, filters.visibility),
      countScope: "full",
    },
    {
      key: "trust",
      label: t("Trust"),
      value: filters.trust,
      count: facetCount(nodeFacets?.trustClass, filters.trust),
      countScope: "full",
    },
    {
      key: "tier",
      label: t("Tier"),
      value: filters.tier ? t(filters.tier) : "",
      count: facetCount(nodeFacets?.tier, filters.tier),
      countScope: "full",
    },
    {
      key: "sourceCategory",
      label: t("Source category"),
      value: filters.sourceCategory
        ? sourceCategoryLabel(filters.sourceCategory as SourceCategory)
        : "",
      count: facetCount(nodeFacets?.sourceCategory, filters.sourceCategory),
      countScope: "full",
    },
    {
      key: "reachability",
      label: t("Reachability"),
      value: filters.reachability
        ? t(
            REACHABILITY_FACETS.find((item) => item.value === filters.reachability)?.label ??
              filters.reachability,
          )
        : "",
      count: facetCount(nodeFacets?.reachability, filters.reachability),
      countScope: "full",
    },
    {
      key: "country",
      label: t("Region"),
      value: filters.country ? countryLabel(filters.country) : "",
      count: facetCount(nodeFacets?.country, filters.country),
      countScope: "full",
    },
    {
      key: "unlockStatus",
      label: t("Unlock (loaded)"),
      value: filters.unlockStatus ? t(filters.unlockStatus) : "",
      count: loadedUnlockCounts.get(filters.unlockStatus),
      countScope: "loaded",
    },
  ]
  for (const entry of filterEntries) {
    if (!entry.value) continue
    activeChips.push({
      key: `filter-${entry.key}`,
      label: entry.label,
      value: entry.value,
      count: entry.count,
      countScope: entry.countScope,
      onRemove: () => handleFilterChange(entry.key, ""),
    })
  }
  const rangeChipEntries = rangeChipDescriptors(filters)
  for (const entry of rangeChipEntries) {
    if (!filters[entry.key]) continue
    activeChips.push({
      key: `range-${entry.key}`,
      label: t(entry.labelKey),
      value: entry.value,
      onRemove: () => clearRangeField(entry.key),
    })
  }

  // Keyboard removal must not drop focus to body: move it to the next chip's
  // remove button, or back to Filters when the removed chip was the last one.
  const removeChip = (
    event: ReactMouseEvent<HTMLButtonElement>,
    index: number,
  ) => {
    const chip = activeChips[index]
    if (!chip) return
    const next = activeChips[index + 1]
    const nextButton = next ? chipRemoveRefs.current.get(next.key) : null
    chip.onRemove()
    if (event.detail !== 0) return
    const target = nextButton?.isConnected ? nextButton : filtersTriggerRef.current
    target?.focus()
  }

  // Exactly one data cell is in the Tab order. The cursor row/column can be
  // filtered out or virtualized away; in that case the first rendered row's
  // first non-identity data column supplies the fallback stop so the table
  // stays Tab-reachable.
  const tableVirtualItems = virtualizer.getVirtualItems()
  // Group headers and status rows share the rowgroup with node rows, so the
  // roving cursor is tracked by displayNodes index, not virtualizer index.
  const renderedNodeEntries = tableVirtualItems.flatMap((item) => {
    if (!groupBy) {
      return [{ nodeIndex: item.index, end: item.end }]
    }
    const grouped = groupedItems[item.index]
    return grouped?.kind === "node"
      ? [{ nodeIndex: grouped.nodeIndex, end: item.end }]
      : []
  })
  const renderedNodeIndexes = new Set(
    renderedNodeEntries.map((entry) => entry.nodeIndex),
  )
  const navigableColumnKeys = columnLayout.columns
    .map((column) => column.key)
    .filter(
      (key): key is NodeColumnKey => key !== "select" && key !== "actions",
    )
  const cursorRendered =
    cellCursor != null &&
    renderedNodeIndexes.has(cellCursor.row) &&
    navigableColumnKeys.includes(cellCursor.column)
  // Prefer the first row that intersects the viewport over an overscan row
  // above it, so Tab does not scroll the table away from where the user is.
  const scrollOffset = virtualizer.scrollOffset ?? 0
  const firstRenderedRow =
    renderedNodeEntries.find((entry) => entry.end > scrollOffset)?.nodeIndex ??
    renderedNodeEntries[0]?.nodeIndex
  // Land the fallback stop on a column that is visible at every table
  // breakpoint (priority 1), not on the identity columns whose controls are
  // already in the Tab order.
  const fallbackColumn =
    columnLayout.columns.find(
      (column) =>
        column.priority === 1 &&
        column.key !== "select" &&
        column.key !== "node" &&
        column.key !== "actions",
    )?.key ??
    navigableColumnKeys.find((key) => key !== "node") ??
    navigableColumnKeys[0]
  const rovingCell: { row: number; column: NodeColumnKey } | null =
    cursorRendered && cellCursor
      ? cellCursor
      : firstRenderedRow != null && fallbackColumn != null
        ? { row: firstRenderedRow, column: fallbackColumn }
        : null

  const groupLabel = (group: NodeGroupCount) =>
    groupValueLabel(groupBy, group.key, (dim, key) => nodeGroupValueLabel(dim as NodeGroupDimension, key))

  // One node row renderer shared by the ungrouped and grouped tables. Group
  // headers and status rows reuse the same column template but span every
  // column, and node rows carry their displayNodes index for focus/selection.




  const renderNodeRow = (
    node: ProxyNode,
    nodeIndex: number,
    rowKey: string,
    flatIndex: number,
    start: number,
  ) => (
    <NodeTableRow
      key={rowKey}
      node={node}
      nodeIndex={nodeIndex}
      rowKey={rowKey}
      flatIndex={flatIndex}
      start={start}
      columnLayout={columnLayout}
      selected={selected.has(node.id)}
      inspected={detailTarget?.id === node.id}
      rovingCell={rovingCell}
      toggling={togglingNodeId === node.id}
      relativeFormatter={relativeFormatter}
      onToggleSelected={toggleSelected}
      onOpen={openNodeDetail}
      onProbe={setProbeTarget}
      onTag={setTagTarget}
      onToggleEnabled={(item) => void toggleNodeEnabled(item)}
      onCellFocus={(row, column) =>
        setCellCursor((current) =>
          current && current.row === row && current.column === column
            ? current
            : { row, column },
        )
      }
      onCellContextMenu={handleCellContextMenu}
      onCellNavigationKeyDown={handleCellNavigationKeyDown}
      onCellMenuKeyDown={handleCellMenuKeyDown}
    />
  )

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("Node management")}
        description={t("Canonical proxy endpoints with tenant-scoped identity and trust metadata.")}
        actions={
          <NodeSearchForm
            value={query}
            busy={groupBy ? groupsLoading : loading}
            onChange={(next) => {
              setQuery(next)
              if (!next.trim()) {
                if (searchTimerRef.current !== null) {
                  window.clearTimeout(searchTimerRef.current)
                  searchTimerRef.current = null
                }
                appliedQueryRef.current = ""
                applyFilter("", filtersRef.current, quickRef.current)
              }
            }}
            onSubmit={handleSearch}
            onClear={() => {
              stopSearchTimer()
              setQuery("")
              appliedQueryRef.current = ""
              applyFilter("", filtersRef.current, quickRef.current)
            }}
            onOpenHelp={() => setQueryHelpOpen(true)}
          />
        }
      />

      <NodeStatsStrip
        stats={nodeStats}
        loading={statsLoading}
        error={statsError}
        onRetry={() => setStatsRetry((current) => current + 1)}
        totalCount={totalCount}
      />

      <div className="space-y-2.5">
        <div className="flex flex-wrap items-center gap-2">
          <ToggleGroup
            type="single"
            value={activePerspective}
            onValueChange={(value) => {
              if (
                value === "all" ||
                value === "mainstream" ||
                value === "free" ||
                value === "transparent"
              ) {
                selectAssetPerspective(value)
              }
            }}
            aria-label={t("Asset perspective")}
            className="max-w-full flex-wrap"
          >
            {(
              [
                {
                  id: "all",
                  label: "All nodes",
                  dot: null,
                },
                {
                  id: "mainstream",
                  label: "Mainstream stable",
                  dot: "bg-status-success",
                },
                {
                  id: "free",
                  label: "Free & wild pool",
                  dot: "bg-status-warning",
                },
                {
                  id: "transparent",
                  label: "Transparent pool",
                  dot: "bg-muted-foreground",
                },
              ] as const
            ).map((item) => {
              return (
                <ToggleGroupItem
                  key={item.id}
                  value={item.id}
                  aria-label={t(item.label)}
                  className="h-8 gap-1.5 px-3"
                >
                  {item.dot ? (
                    <span
                      className={cn("size-1.5 shrink-0 rounded-full", item.dot)}
                      aria-hidden="true"
                    />
                  ) : null}
                  <span>{t(item.label)}</span>
                </ToggleGroupItem>
              )
            })}
          </ToggleGroup>
          <Button
            type="button"
            variant={sort.key === "latency" && sort.dir === "asc" ? "secondary" : "outline"}
            aria-pressed={sort.key === "latency" && sort.dir === "asc"}
            onClick={() => {
              clearSelection()
              if (sort.key === "latency" && sort.dir === "asc") {
                setSort({ key: null, dir: "desc" })
              } else {
                setSort({ key: "latency", dir: "asc" })
              }
            }}
            className="h-10 gap-1.5 text-xs"
            title={t("Pin lowest-latency nodes to the top")}
          >
            <Zap className="size-3.5 shrink-0" aria-hidden="true" />
            <span>{t("Fastest first")}</span>
          </Button>
          {(
            [
              { token: "tag:role:relay", label: "Relay capable" },
              { token: "tag:role:landing", label: "Landing capable" },
            ] as const
          ).map((roleBtn) => {
            const active = appliedQuery.includes(roleBtn.token)
            return (
              <Button
                key={roleBtn.token}
                type="button"
                variant={active ? "secondary" : "outline"}
                aria-pressed={active}
                onClick={() => {
                  const stripped = appliedQuery
                    .replace(new RegExp(`\\s*AND\\s*${roleBtn.token}`, "g"), "")
                    .replace(new RegExp(`${roleBtn.token}\\s*AND\\s*`, "g"), "")
                    .replace(new RegExp(roleBtn.token, "g"), "")
                    .trim()
                  const nextQuery = active
                    ? stripped
                    : stripped
                      ? `${groupNodeQuery(stripped)} AND ${roleBtn.token}`
                      : roleBtn.token
                  stopSearchTimer()
                  setQuery(nextQuery)
                  appliedQueryRef.current = nextQuery
                  setAppliedQuery(nextQuery)
                  applyFilter(nextQuery, filtersRef.current, quickRef.current)
                }}
                className="h-10 gap-1.5 text-xs"
              >
                <Cable className="size-3.5 shrink-0" aria-hidden="true" />
                <span>{t(roleBtn.label)}</span>
              </Button>
            )
          })}
        </div>
      </div>

      <div className="rounded-lg border border-border bg-card">
        <div className="flex flex-wrap items-center gap-2 px-3 py-2">
          <Button
            ref={filtersTriggerRef}
            variant="outline"
            size="sm"
            onClick={() => setFiltersOpen(true)}
            aria-haspopup="dialog"
            aria-expanded={filtersOpen}
          >
            <ListFilter className="size-3.5" aria-hidden="true" />
            {t("Filters")}
            {hasFilters ? ` · ${activeFilterCount}` : ""}
          </Button>
          <NodeListToolbar
            facets={nodeFacets}
            sourceCategory={filters.sourceCategory}
            onSourceCategoryChange={(value) => handleFilterChange("sourceCategory", value)}
            view={effectiveView}
            onViewChange={(value) => setView(value)}
            tableEnabled={isTableLayout}
            onOpenColumns={() => setColumnsOpen(true)}
            groupBy={groupBy}
            onGroupByChange={changeGroupBy}
            sortValue={activeSortValue}
            onSortChange={handleSortChange}
            standardSort={isStandardSort}
            customSortLabel={customSortLabel}
          />
        </div>
        <NodeQuickFilters quick={quick} count={quickFilterCount} onToggle={toggleQuick} />
        <NodeActiveChips
          chips={activeChips}
          chipRemoveRefs={chipRemoveRefs}
          onRemove={removeChip}
          onClearAll={resetQuery}
        />
      </div>


      <NodeFiltersDialog
        open={filtersOpen}
        onOpenChange={setFiltersOpen}
        returnFocusRef={filtersTriggerRef}
        busy={groupBy ? groupsLoading : loading}
        status={filterStatus}
        error={error}
        totalCount={totalCount}
        filters={filters}
        rangeState={rangeState}
        rangeErrorText={rangeErrorText}
        facets={nodeFacets}
        loadedUnlockCounts={loadedUnlockCounts}
        countryOptions={countryOptions}
        onFilterChange={handleFilterChange}
        onRangeChoice={handleRangeChoice}
        onRangeInput={handleRangeInput}
        onRangeKeyDown={handleRangeKeyDown}
        onRangeFlush={flushRangeApply}
        onClearFilters={clearFilters}
      />

      <NodeColumnPicker
        open={columnsOpen}
        onOpenChange={setColumnsOpen}
        preferences={columnPrefs}
        maxPriority={maxPriority}
        onToggle={toggleColumn}
        onSelectAll={selectAllColumns}
        onReset={resetColumns}
        onMove={moveColumn}
        onResetOrder={resetColumnOrder}
        onResetWidths={resetColumnWidths}
      />

      {error ? (
        <Card role="alert" className="border-destructive/30 bg-destructive/5">
          <CardContent className="flex flex-col gap-3 p-5 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex items-start gap-3">
              <AlertTriangle className="mt-0.5 size-5 text-destructive" />
              <div>
                <p className="font-medium">{t("Could not load nodes")}</p>
                <p className="text-sm text-muted-foreground">{error}</p>
              </div>
            </div>
            <Button variant="outline" onClick={() => setFilter({ q: filter.q, stamp: Date.now() })}>{t("Retry")}</Button>
          </CardContent>
        </Card>
      ) : null}

      {queueNotice ? (
        <div
          role="status"
          aria-live="polite"
          className="flex flex-col gap-2 rounded-lg border border-status-success/30 bg-status-success/5 p-3 text-sm sm:flex-row sm:items-center sm:justify-between"
        >
          <span>
            {t("Queued {count} nodes for inspection.", {
              count: queueNotice.total,
            })}{" "}
            <span className="text-muted-foreground">{queueNotice.name}</span>
          </span>
          <span className="flex flex-wrap gap-2">
            <Button asChild variant="outline" size="sm">
              <a
                href={buildHash("inspections", {
                  job: queueNotice.id,
                })}
              >
                {t("View batch")}
              </a>
            </Button>
            <Button
              variant="ghost"
              size="sm"
              onClick={() => setQueueNotice(null)}
            >
              {t("Dismiss")}
            </Button>
          </span>
        </div>
      ) : null}

      <div>
      <Card className="min-w-0 overflow-hidden">
        <div className="flex flex-col gap-2 border-b border-border px-4 py-2 sm:flex-row sm:items-center sm:justify-between">
          <NodeListCounts
            loaded={loadedCount}
            total={totalCountLabel}
            privateCount={statValue(nodeStats?.private)}
            publicCount={statValue(nodeStats?.public)}
            protocolCount={
              nodeFacets ? nodeFacets.protocol.length.toLocaleString() : "—"
            }
          />
          <div className="flex flex-wrap items-center gap-2 sm:justify-end">
            <NodeBulkActions
              selectedCount={selected.size}
              busy={bulkToggle}
              onClear={clearSelection}
              onEnable={() => void bulkToggleEnabled(true)}
              onDisable={() => void bulkToggleEnabled(false)}
              onAddToQueue={openQueueDialog}
              onTag={() => setBulkOpen(true)}
              onGroup={() => setGroupsOpen(true)}
              onBulkEdit={() => setBulkEditOpen(true)}
              onDelete={bulkDeleteSelected}
            />
          </div>
        </div>
        {groupBy && groupsError && groupBuckets.length > 0 ? (
          <div
            role="alert"
            className="flex flex-col gap-2 border-b border-border bg-destructive/5 px-4 py-2 text-xs sm:flex-row sm:items-center sm:justify-between"
          >
            <span className="flex min-w-0 items-start gap-2 text-destructive">
              <AlertTriangle
                className="mt-0.5 size-4 shrink-0"
                aria-hidden="true"
              />
              <span className="min-w-0 break-words">
                {t("Failed to load node groups")}: {groupsError}
              </span>
            </span>
            <Button
              variant="outline"
              size="xs"
              onClick={retryGroups}
              className="self-start sm:self-auto"
            >
              {t("Retry")}
            </Button>
          </div>
        ) : null}
        {effectiveView === "cards" ? (
          groupBy ? (
            groupsLoading ? (
              <NodeCardSkeletons />
            ) : groupBuckets.length === 0 ? (
              groupsError ? (
                <NodeGroupError message={groupsError} onRetry={retryGroups} />
              ) : (
                <NodeEmptyState kind={emptyKind} onAction={handleEmptyAction} />
              )
            ) : (
              <div className="divide-y divide-border">
                {groupBuckets.map((group) => {
                  const expanded = expandedGroups.has(group.key)
                  const rows = groupedRowsByKey.get(group.key) ?? []
                  const state = groupRows[group.key]
                  const label = groupLabel(group)
                  const revealNodeId =
                    revealIndex != null
                      ? (displayNodes[revealIndex]?.id ?? "")
                      : ""
                  const groupRevealIndex = revealNodeId
                    ? rows.findIndex((node) => node.id === revealNodeId)
                    : -1
                  return (
                    <NodeGroupCardSection
                      key={group.key}
                      groupKey={group.key}
                      label={label}
                      count={group.count}
                      expanded={expanded}
                      rows={rows}
                      state={state}
                      revealIndex={groupRevealIndex}
                      selected={selected}
                      inspectedId={detailTarget?.id ?? null}
                      inspectorOpen={Boolean(detailTarget) && isTableLayout}
                      onToggleGroup={toggleGroup}
                      onRetryFirstPage={retryGroupFirstPage}
                      onRetryLoadMore={retryGroupLoadMore}
                      onLoadMore={loadGroupMore}
                      onToggleSelected={toggleSelected}
                      onOpen={openNodeDetail}
                      onProbe={setProbeTarget}
                      onTag={setTagTarget}
                      onToggleEnabled={(node) => void toggleNodeEnabled(node)}
                    />
                  )
                })}
              </div>
            )
          ) : loading ? (
            <NodeCardSkeletons />
          ) : displayNodes.length === 0 ? (
            <NodeEmptyState kind={emptyKind} onAction={handleEmptyAction} />
          ) : (
            <NodeCardGrid
              nodes={displayNodes}
              selected={selected}
              inspectedId={detailTarget?.id ?? null}
              inspectorOpen={Boolean(detailTarget) && isTableLayout}
              revealIndex={revealIndex}
              onToggleSelected={toggleSelected}
              onOpen={openNodeDetail}
              onProbe={setProbeTarget}
              onTag={setTagTarget}
              onToggleEnabled={(node) => void toggleNodeEnabled(node)}
              onNearEnd={() => void loadMore()}
            />
          )
        ) : (groupBy ? groupsLoading : loading) ? (
          <div className="space-y-2 p-4" aria-busy="true">
            <span role="status" className="sr-only">
              {t("Loading nodes")}
            </span>
            {Array.from({ length: 8 }).map((_, index) => (
              <Skeleton key={index} className="h-12 w-full" />
            ))}
          </div>
        ) : (groupBy ? groupBuckets.length > 0 : displayNodes.length > 0) ? (
          <DataTableShell
            ariaLabel={t("Node table")}
            ariaRowCount={tableItemCount + 1}
            ariaColCount={columnLayout.count}
            ariaBusy={groupBy ? groupsLoading : loading || sorting}
            bodyRef={parentRef}
            bodyClassName="h-[calc(100dvh-320px)] min-h-[420px] overflow-auto"
            onScroll={(event) => {
              if (!groupBy) maybeAutoLoad(event.currentTarget)
            }}
          >
            {/* display: contents removes the rowgroup box so the sticky header
                row's containing block is the scroll container. With a normal
                rowgroup the sticky row is trapped in its 40px-tall parent and
                scrolls out of view. The role stays on the element, so the
                table/rowgroup/row/columnheader ARIA chain is unchanged. */}
            <div role="rowgroup" className="contents">
              <NodeTableHeaderRow
                rowRef={headerRowRef}
                columnLayout={columnLayout}
                sort={sort}
                onSort={toggleSort}
                resize={columnResize}
                columnPixelWidth={columnPixelWidth}
                startColumnResize={startColumnResize}
                moveColumnResize={moveColumnResize}
                endColumnResize={endColumnResize}
                nudgeColumnWidth={nudgeColumnWidth}
                allSelected={allSelected}
                someSelected={someSelected}
                onToggleAll={toggleAll}
              />
            </div>
            <div
              role="rowgroup"
              style={{
                height: `${virtualizer.getTotalSize()}px`,
                position: "relative",
              }}
            >
              {columnResize ? (
                <div
                  aria-hidden="true"
                  className="pointer-events-none absolute inset-y-0 z-30 w-px bg-primary"
                  style={{ left: columnResize.guideX }}
                />
              ) : null}
              {tableVirtualItems.map((virtualItem) => {
                if (!groupBy) {
                  const node = displayNodes[virtualItem.index]
                  if (!node) return null
                  return renderNodeRow(
                    node,
                    virtualItem.index,
                    String(virtualItem.key),
                    virtualItem.index,
                    virtualItem.start,
                  )
                }
                const item = groupedItems[virtualItem.index]
                if (!item) return null
                if (item.kind === "group") {
                  return (
                    <NodeGroupHeaderRow
                      key={item.key}
                      rowKey={item.key}
                      groupKey={item.group.key}
                      label={groupLabel(item.group)}
                      count={item.group.count}
                      expanded={item.expanded}
                      flatIndex={virtualItem.index}
                      start={virtualItem.start}
                      template={columnLayout.template}
                      minWidth={columnLayout.minWidth}
                      colCount={columnLayout.count}
                      onToggle={toggleGroup}
                    />
                  )
                }
                if (item.kind === "node") {
                  return renderNodeRow(
                    item.node,
                    item.nodeIndex,
                    item.key,
                    virtualItem.index,
                    virtualItem.start,
                  )
                }
                return (
                  <NodeGroupStatusRow
                    key={item.key}
                    rowKey={item.key}
                    groupKey={item.groupKey}
                    flatIndex={virtualItem.index}
                    start={virtualItem.start}
                    template={columnLayout.template}
                    minWidth={columnLayout.minWidth}
                    colCount={columnLayout.count}
                    groupBy={groupBy}
                    state={groupRows[item.groupKey]}
                    loadedRows={(groupedRowsByKey.get(item.groupKey) ?? []).length}
                    onRetryFirstPage={retryGroupFirstPage}
                    onRetryLoadMore={retryGroupLoadMore}
                    onLoadMore={loadGroupMore}
                  />
                )
              })}
            </div>
            {!groupBy ? (
              <div ref={loadMoreSentinelRef} className="h-4 w-full" aria-hidden="true" />
            ) : null}
          </DataTableShell>
        ) : groupBy && groupsError ? (
          <NodeGroupError message={groupsError} onRetry={retryGroups} />
        ) : (
          <NodeEmptyState kind={emptyKind} onAction={handleEmptyAction} />
        )}
        <NodeListFooter
          grouped={Boolean(groupBy)}
          groupsLoading={groupsLoading}
          loading={loading}
          shown={displayNodes.length}
          loaded={nodes.length}
          total={totalCount}
          query={filter.q}
          copyNotice={copyNotice}
          sorting={sorting}
          loadMoreError={loadMoreError}
          loadingMore={loadingMore}
          hasMore={Boolean(nextCursor)}
          onLoadMore={() => void loadMore()}
        />
      </Card>

      <NodeInspectorPanel
        node={detailTarget}
        detailIndex={detailIndex}
        loadedCount={displayNodes.length}
        onPrevious={() => showAdjacentNode(-1)}
        onNext={() => showAdjacentNode(1)}
        onClose={closeNodeDetail}
        onTag={() => {
          if (detailTarget) setTagTarget(detailTarget)
        }}
        onToggleEnabled={() => {
          if (detailTarget) void toggleNodeEnabled(detailTarget)
        }}
        onEditDisplay={() => {
          if (detailTarget) setDisplayEditTarget(detailTarget)
        }}
        toggling={Boolean(detailTarget && togglingNodeId === detailTarget.id)}
        onTogglePromote={(promote) => {
          if (detailTarget) void togglePromoteMainstream(detailTarget, promote)
        }}
        promoting={Boolean(detailTarget && promotingNodeId === detailTarget.id)}
        promoteError={promoteError}
        onToggleRole={(roleTag, enabled) => {
          if (detailTarget) void toggleNodeRoleTag(detailTarget, roleTag, enabled)
        }}
        updatingRole={updatingRoleTag}
      />
      </div>

      <NodeDisplayEditDialog
        key={displayEditTarget?.id ?? "node-display-dialog"}
        node={displayEditTarget}
        onClose={() => setDisplayEditTarget(null)}
        onSaved={(updated) => {
          patchLoadedNode(updated)
          setDetailTarget((current) =>
            current?.id === updated.id ? updated : current,
          )
          setDisplayEditTarget(null)
        }}
      />

      {tagTarget ? (
        <Suspense fallback={null}>
          <TagDialog
            key={tagTarget.id}
            node={tagTarget}
            onClose={() => setTagTarget(null)}
            onSaved={() => {
              const editedId = tagTarget.id
              setTagTarget(null)
              if (editedId && detailTarget?.id === editedId) {
                void getNode(editedId)
                  .then((fresh) => {
                    patchLoadedNode(fresh)
                    setDetailTarget((current) => (current?.id === fresh.id ? fresh : current))
                  })
                  .catch(() => {
                    // List refresh below still reconciles state if single-node fetch fails.
                  })
              }
              setFilter({ q: filter.q, stamp: Date.now() })
            }}
          />
        </Suspense>
      ) : null}

      {probeTarget ? (
        <Suspense fallback={null}>
          <ProbeHistoryDialog node={probeTarget} onClose={() => setProbeTarget(null)} />
        </Suspense>
      ) : null}

      {queueOpen ? (
        <Suspense fallback={null}>
          <LazyJobCreateDialog
            open={queueOpen}
            nodeIds={queueTargets}
            onOpenChange={setQueueOpen}
            onCreated={(job) => {
              setQueueOpen(false)
              clearSelection()
              setQueueNotice({ id: job.id, name: job.name, total: job.total })
            }}
          />
        </Suspense>
      ) : null}

      <NodeQueryHelpDialog
        open={queryHelpOpen}
        onOpenChange={setQueryHelpOpen}
        onPickToken={(token) => {
          stopSearchTimer()
          const next = appendNodeQueryToken(query, token, false)
          setQuery(next)
          appliedQueryRef.current = next
          applyFilter(next, filtersRef.current, quickRef.current)
          setQueryHelpOpen(false)
        }}
      />

      {bulkOpen ? (
        <Suspense fallback={null}>
          <BulkTagDialog
            open={bulkOpen}
            nodeIds={Array.from(selected)}
            onClose={() => setBulkOpen(false)}
            onSaved={() => {
              setBulkOpen(false)
              clearSelection()
              setFilter({ q: filter.q, stamp: Date.now() })
            }}
          />
        </Suspense>
      ) : null}
      {cellMenu && cellMenuModel ? (
        <NodeCellMenu
          x={cellMenu.x}
          y={cellMenu.y}
          model={cellMenuModel}
          scrollContainerRef={parentRef}
          onAction={handleCellMenuAction}
          onClose={closeCellMenu}
        />
      ) : null}
      <NodeGroupsDialog
        open={groupsOpen}
        nodeIds={Array.from(selected)}
        onClose={() => setGroupsOpen(false)}
        onChanged={() => setFilter({ q: filterRef.current.q, stamp: Date.now() })}
        onFilter={(groupId) => {
          setFilter({ q: `group:${groupId}`, stamp: Date.now() })
          setGroupsOpen(false)
        }}
      />
      <NodeBulkEditDialog
        open={bulkEditOpen}
        nodeIds={Array.from(selected)}
        onClose={() => setBulkEditOpen(false)}
        onChanged={() => setFilter({ q: filterRef.current.q, stamp: Date.now() })}
      />
      <ConfirmDialog
        request={confirmRequest}
        onOpenChange={(open) => {
          if (!open) setConfirmRequest(null)
        }}
      />
    </div>
  )
}
