import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type FormEvent, type KeyboardEvent as ReactKeyboardEvent, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent, type ReactNode } from "react"
import { useVirtualizer } from "@tanstack/react-virtual"
import {
  Activity,
  AlertTriangle,
  Cable,
  Check,
  ChevronRight,
  CircleHelp,
  Columns3,
  LayoutGrid,
  ListFilter,
  Loader2,
  Power,
  Radar,
  Search,
  Table2,
  Tag,
  Timer,
  X,
  Zap,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { Checkbox } from "@/components/ui/checkbox"
import { ConfirmDialog, type ConfirmRequest } from "@/components/ui/confirm-dialog"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Field } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { IconTooltip } from "@/components/ui/icon-tooltip"
import { PageHeader } from "@/components/ui/page-header"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { StatCard } from "@/components/ui/stat-card"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { NodeCell, NodeSortHeader } from "@/components/node-cells"
import { NodeCellMenu, type NodeCellMenuAction } from "@/components/node-cell-menu"
import { NodeColumnPicker } from "@/components/node-column-picker"
import { NodeDisplayEditDialog } from "@/components/node-display-dialog"
import { cn } from "@/lib/utils"
import {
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
import { copyToClipboard } from "@/lib/clipboard"
import { buildHash } from "@/lib/use-url-state"
import {
  countryLabel,
  isSourceExpiringSoon,
  sourceCategoryLabel,
  unlockStatusKey,
} from "@/lib/node-format"
import {
  NODE_PROTOCOLS as PROTOCOLS,
  NODE_TIERS as TIERS,
  NODE_TRUSTS as TRUSTS,
  NODE_UNLOCK_STATES as UNLOCK_STATES,
  NODE_COLUMNS,
  NODE_COLUMN_BY_KEY,
  NODE_COLUMN_MAX_WIDTH,
  QUICK_FILTERS,
  defaultColumnPreferences,
  defaultNodeColumnOrder,
  defaultNodeColumnWidth,
  effectiveNodeColumns,
  groupNodeQuery,
  loadNodeColumnWidths,
  nodeColumnPixelWidth,
  saveNodeColumnPreferences,
  saveNodeColumnWidths,
  serializeColumnParam,
  serializeQuickParam,
  swapNodeColumnOrder,
  type NodeCellContext,
  type NodeColumnKey,
  type NodeColumnPreferences,
  type NodeColumnWidths,
  type NodeSortKey,
  type QuickFilterId,
  type SortDirection,
  type SortState,
} from "@/lib/node-columns"
import {
  appendNodeQueryToken,
  nodeCellMenuModel,
  type NodeCellMenuEntry,
} from "@/lib/node-cell-filter"
import {
  NodeCardGrid,
  NodeCardSkeletons,
  NodeEmptyState,
  type NodeEmptyKind,
} from "@/pages/nodes/node-card-grid"
import {
  ALL_VALUE,
  EMPTY_FILTERS,
  EMPTY_RANGE_STATE,
  GROUP_BY_NONE,
  GROUP_BY_OPTIONS,
  GROUP_HEADER_HEIGHT,
  GROUP_STATUS_HEIGHT,
  LAST_CHECKED_WITHIN,
  LAST_SEEN_WITHIN,
  NODE_RANGE_KEYS,
  NODE_ROW_HEIGHT,
  PROMOTED_MAINSTREAM_TAG,
  REACHABILITY_FACETS,
  SORT_KEYS,
  SORT_KEY_LABELS,
  SORT_OPTIONS,
  applyPerspectiveToQuery,
  clampNodeColumnWidth,
  composeQuery,
  describeNodeQuery,
  detectAssetPerspective,
  facetCount,
  facetCountSuffix,
  findGroupElement,
  nodeCountLabel,
  nodeGroupValueLabel,
  nodeIdFromHash,
  nodeQueryErrorMessage,
  normalizeRangeState,
  rangeDraftErrors,
  rangeStateApplicable,
  rangeStateFromFilters,
  readNodesState,
  sameServerSort,
  sanitizeRangeInput,
  serverSortParams,
  sortStateValue,
  stripPerspectiveClause,
  sumFacetCounts,
  useMediaQuery,
  type ActiveChip,
  type AssetPerspective,
  type CellMenuState,
  type ColumnResizeState,
  type GroupedTableItem,
  type NodeFilterState,
  type NodeGroupRowsState,
  type NodeRangeKey,
  type NodeRangeState,
  type NodeView,
} from "@/pages/nodes/node-query-helpers"

const NodeInspectorDrawer = lazy(() =>
  import("@/pages/nodes/node-inspector-drawer").then((m) => ({
    default: m.NodeInspectorDrawer,
  })),
)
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
  const pendingCellFocusRef = useRef<{
    nodeId: string
    column: NodeColumnKey
    row: number
  } | null>(null)
  const [bulkToggle, setBulkToggle] = useState<"enable" | "disable" | null>(null)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [bulkOpen, setBulkOpen] = useState(false)
  const [cellMenu, setCellMenu] = useState<CellMenuState | null>(null)
  // Roving tab stop for the data grid: only this cell is Tab-reachable, and
  // arrow keys move the cursor across columns and rows (WAI-ARIA grid).
  const [cellCursor, setCellCursor] = useState<{
    row: number
    column: NodeColumnKey
  } | null>(null)
  const [copyNotice, setCopyNotice] = useState<"Copied to clipboard" | "Copy failed" | null>(null)
  const [confirmRequest, setConfirmRequest] = useState<ConfirmRequest | null>(null)
  const [filters, setFilters] = useState<NodeFilterState>(initialState.filters)
  // Drafts for the numeric/select range inputs. A draft is applied only when
  // it validates, so a min > max pair can show an inline error while the
  // previous applied range stays in the list query.
  const [rangeState, setRangeState] = useState<NodeRangeState>(() =>
    rangeStateFromFilters(initialState.filters),
  )
  const [filtersOpen, setFiltersOpen] = useState(false)
  // Live-region state for the filter dialog: filters apply without closing the
  // dialog, so the dialog itself has to announce loading/completion.
  const [filterStatus, setFilterStatus] = useState<"idle" | "loading" | "done">("idle")
  const [sort, setSort] = useState<SortState>(initialState.sort)
  const [columnPrefs, setColumnPrefs] = useState<NodeColumnPreferences>(
    initialState.columns,
  )
  const [columnWidths, setColumnWidths] = useState<NodeColumnWidths>(
    loadNodeColumnWidths,
  )
  // Actual rendered track widths are measured after layout, so resizing starts
  // from the real track width instead of the registry's default.
  const [measuredColumnWidths, setMeasuredColumnWidths] = useState<
    Partial<Record<NodeColumnKey, number>>
  >({})
  const [columnResize, setColumnResize] = useState<ColumnResizeState | null>(null)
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
  const loadMoreSentinelRef = useRef<HTMLDivElement>(null)
  const loadMoreRef = useRef<(() => void) | null>(null)
  const headerRowRef = useRef<HTMLDivElement>(null)
  const appliedQueryRef = useRef(initialState.query.trim())
  const searchTimerRef = useRef<number | null>(null)
  const filtersRef = useRef(filters)
  filtersRef.current = filters
  const rangeStateRef = useRef(rangeState)
  rangeStateRef.current = rangeState
  const rangeTimerRef = useRef<number | null>(null)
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
    saveNodeColumnWidths(columnWidths)
  }, [columnWidths])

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

  // Range inputs apply on a short debounce (or immediately on blur/Enter and
  // when cleared). A draft that fails validation never reaches the list query.
  const cancelRangeApply = () => {
    if (rangeTimerRef.current !== null) {
      window.clearTimeout(rangeTimerRef.current)
      rangeTimerRef.current = null
    }
  }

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

  useEffect(
    () => () => {
      if (rangeTimerRef.current !== null) {
        window.clearTimeout(rangeTimerRef.current)
      }
    },
    [],
  )

  const rangeErrors = rangeDraftErrors(rangeState)
  const rangeErrorFields = new Set(rangeErrors.map((error) => error.field))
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

  const copyCellValue = async (value: string) => {
    try {
      await copyToClipboard(value)
      setCopyNotice("Copied to clipboard")
    } catch {
      setCopyNotice("Copy failed")
    }
  }

  const closeCellMenu = (restoreFocus: boolean) => {
    const current = cellMenu
    setCellMenu(null)
    if (restoreFocus && current?.returnFocus?.isConnected) {
      const target = current.returnFocus
      window.requestAnimationFrame(() => {
        if (target.isConnected) target.focus()
      })
    }
  }

  const handleCellMenuAction = async (
    action: NodeCellMenuAction,
    entry: NodeCellMenuEntry,
  ) => {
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
      handleFilterChange("unlockStatus", entry.unlockStatus)
      return
    }
    if (!entry.token) return
    const next = appendNodeQueryToken(query, entry.token, action === "exclude")
    stopSearchTimer()
    setQuery(next)
    appliedQueryRef.current = next
    applyFilter(next)
  }

  const openCellMenu = (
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
  }

  const handleCellContextMenu = (
    event: ReactMouseEvent<HTMLDivElement>,
    column: NodeColumnKey,
    node: ProxyNode,
    row: number,
  ) => {
    if (effectiveView !== "table") return
    if (column === "select" || column === "actions") return
    event.preventDefault()
    event.stopPropagation()
    openCellMenu(
      event.clientX,
      event.clientY,
      column,
      node,
      row,
      event.currentTarget,
    )
  }

  const handleCellMenuKeyDown = (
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
  }

  useEffect(() => {
    if (effectiveView !== "table") setCellMenu(null)
  }, [effectiveView])

  useEffect(() => {
    if (!copyNotice) return
    const handle = window.setTimeout(() => setCopyNotice(null), 2500)
    return () => window.clearTimeout(handle)
  }, [copyNotice])

  const cellMenuModel = useMemo(
    () =>
      cellMenu ? nodeCellMenuModel(cellMenu.column, cellMenu.node) : null,
    [cellMenu],
  )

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
  const loadedCountLabel = groupBy
    ? groupsLoading
      ? "—"
      : displayNodes.length.toLocaleString()
    : loading
      ? "—"
      : nodes.length.toLocaleString()
  const statValue = (value: number | undefined) =>
    value == null ? "—" : value.toLocaleString()

  const activeSortValue = sortStateValue(sort)
  const isStandardSort = SORT_OPTIONS.some((option) => option.value === activeSortValue)
  const customSortLabel = sort.key
    ? `${t(SORT_KEY_LABELS[sort.key])} ${sort.dir === "asc" ? "↑" : "↓"}`
    : t("Default order")
  const effectivePrimaryKey: NodeSortKey = sort.key ?? "lastSeen"
  const activeSecondarySortValue = sort.key2
    ? `${sort.key2}:${sort.dir2 ?? "desc"}`
    : "none"
  const secondarySortOptions = SORT_OPTIONS.filter(
    (option) => option.key !== null && option.key !== effectivePrimaryKey,
  )
  const isStandardSecondarySort =
    !sort.key2 ||
    secondarySortOptions.some((option) => option.value === activeSecondarySortValue)
  const customSecondarySortLabel = sort.key2
    ? `${t(SORT_KEY_LABELS[sort.key2])} ${(sort.dir2 ?? "desc") === "asc" ? "↑" : "↓"}`
    : t("Then by: ID")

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

  const handleSecondarySortChange = (value: string) => {
    if (value === "none") {
      changeSort({ key: sort.key, dir: sort.dir })
      return
    }
    const [key, dir] = value.split(":") as [NodeSortKey, SortDirection]
    if (
      SORT_KEYS.includes(key) &&
      key !== (sort.key ?? "lastSeen") &&
      (dir === "asc" || dir === "desc")
    ) {
      changeSort({ key: sort.key, dir: sort.dir, key2: key, dir2: dir })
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
  }, [loading, groupPagesLoading, displayNodes, focusGridCell])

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

  const columnResizeRef = useRef<ColumnResizeState | null>(null)
  const pointerContentX = (clientX: number) => {
    const parent = parentRef.current
    if (!parent) return clientX
    return clientX - parent.getBoundingClientRect().left + parent.scrollLeft
  }

  const startColumnResize = (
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
  }

  const moveColumnResize = (event: ReactPointerEvent<HTMLDivElement>) => {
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
  }

  const endColumnResize = (event: ReactPointerEvent<HTMLDivElement>) => {
    const current = columnResizeRef.current
    if (!current || current.pointerId !== event.pointerId) return
    columnResizeRef.current = null
    setColumnResize(null)
    try {
      event.currentTarget.releasePointerCapture(event.pointerId)
    } catch {
      // The browser may have released the pointer already.
    }
  }

  const nudgeColumnWidth = (
    key: NodeColumnKey,
    delta: number,
    baseWidth: number,
  ) => {
    setColumnWidths((widths) => {
      const current =
        nodeColumnPixelWidth(NODE_COLUMN_BY_KEY[key], widths) ?? baseWidth
      const next = clampNodeColumnWidth(current + delta, key)
      return { ...widths, [key]: next }
    })
  }

  const resetColumnWidths = () => setColumnWidths({})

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
  const rangeChipEntries: Array<{
    key: NodeRangeKey
    label: string
    value: string
  }> = [
    {
      key: "latencyMin",
      label: t("Latency min"),
      value: `≥ ${filters.latencyMin} ms`,
    },
    {
      key: "latencyMax",
      label: t("Latency max"),
      value: `≤ ${filters.latencyMax} ms`,
    },
    {
      key: "minSpeedMbps",
      label: t("Speed"),
      value: `≥ ${filters.minSpeedMbps} Mbps`,
    },
    { key: "minScore", label: t("Score"), value: `≥ ${filters.minScore}` },
    {
      key: "minUnlockCount",
      label: t("Unlock count"),
      value: `≥ ${filters.minUnlockCount}`,
    },
    {
      key: "lastSeenWithin",
      label: t("Last seen within"),
      value: filters.lastSeenWithin,
    },
    {
      key: "lastCheckedWithin",
      label: t("Last checked within"),
      value: filters.lastCheckedWithin,
    },
  ]
  for (const entry of rangeChipEntries) {
    if (!filters[entry.key]) continue
    activeChips.push({
      key: `range-${entry.key}`,
      label: entry.label,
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

  const groupValueLabel = (group: NodeGroupCount) =>
    groupBy ? nodeGroupValueLabel(groupBy, group.key) : group.key

  // One node row renderer shared by the ungrouped and grouped tables. Group
  // headers and status rows reuse the same column template but span every
  // column, and node rows carry their displayNodes index for focus/selection.
  const renderNodeRow = (
    node: ProxyNode,
    nodeIndex: number,
    rowKey: string,
    flatIndex: number,
    start: number,
  ) => {
    const isSelected = selected.has(node.id)
    const isInspected = detailTarget?.id === node.id
    const ctx: NodeCellContext = {
      selected: isSelected,
      toggling: togglingNodeId === node.id,
      relativeFormatter,
      onToggleSelected: (checked) => toggleSelected(node.id, checked),
      onOpen: () => openNodeDetail(node, nodeIndex),
      onProbe: () => setProbeTarget(node),
      onTag: () => setTagTarget(node),
      onToggleEnabled: () => void toggleNodeEnabled(node),
    }
    return (
      <div
        key={rowKey}
        role="row"
        aria-rowindex={flatIndex + 2}
        aria-selected={isSelected}
        data-node-index={nodeIndex}
        data-inspected={isInspected ? "true" : undefined}
        onClick={() => openNodeDetail(node, nodeIndex)}
        className={cn(
          "group t-color absolute top-0 left-0 grid w-full cursor-pointer items-center border-b border-hairline text-sm",
          isSelected
            ? "bg-accent"
            : isInspected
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
        {isSelected || isInspected ? (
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
                setCellCursor((current) =>
                  current &&
                  current.row === nodeIndex &&
                  current.column === column.key
                    ? current
                    : { row: nodeIndex, column: column.key },
                )
              }}
              onContextMenu={(event) =>
                handleCellContextMenu(event, column.key, node, nodeIndex)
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
                    ctx.onToggleSelected(!isSelected)
                  }
                }
                handleCellNavigationKeyDown(event, nodeIndex, column.key)
                handleCellMenuKeyDown(event, column.key, node, nodeIndex)
              }}
            >
              <NodeCell column={column.key} node={node} ctx={ctx} />
            </div>
          )
        })}
      </div>
    )
  }

  const renderGroupHeader = (
    item: Extract<GroupedTableItem, { kind: "group" }>,
    flatIndex: number,
    start: number,
  ) => {
    const label = groupValueLabel(item.group)
    return (
      <div
        key={item.key}
        role="row"
        aria-rowindex={flatIndex + 2}
        className="absolute top-0 left-0 grid w-full border-b border-border bg-muted/50"
        style={{
          transform: `translateY(${start}px)`,
          height: `${GROUP_HEADER_HEIGHT}px`,
        gridTemplateColumns: columnLayout.template,
        minWidth: `${columnLayout.minWidth}px`,
        }}
      >
        <div
          role="cell"
          aria-colspan={columnLayout.count}
          className="col-span-full flex min-w-0 items-center"
        >
          <button
            type="button"
            aria-expanded={item.expanded}
            data-node-group-toggle
            data-group-key={item.group.key}
            onClick={() => toggleGroup(item.group.key)}
            className="flex h-full w-full min-w-0 items-center gap-2 px-3 text-left text-sm font-medium outline-none hover:bg-muted/70 focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
          >
            <span className="sr-only">
              {t(item.expanded ? "Collapse group" : "Expand group")}
            </span>
            <ChevronRight
              className={cn(
                "size-4 shrink-0 text-muted-foreground transition-transform",
                item.expanded && "rotate-90",
              )}
              aria-hidden="true"
            />
            <span className="min-w-0 truncate">{label}</span>
            <span className="shrink-0 rounded-full bg-background px-2 py-0.5 text-xs tabular-nums text-muted-foreground">
              {item.group.count.toLocaleString()}
            </span>
          </button>
        </div>
      </div>
    )
  }

  const renderGroupStatus = (
    item: Extract<GroupedTableItem, { kind: "status" }>,
    flatIndex: number,
    start: number,
  ) => {
    const state = groupRows[item.groupKey]
    const rows = groupedRowsByKey.get(item.groupKey) ?? []
    const label = groupBy
      ? nodeGroupValueLabel(groupBy, item.groupKey)
      : item.groupKey
    const loading = !state || state.loading
    let content: ReactNode = null
    if (loading && rows.length === 0) {
      content = (
        <span role="status" className="inline-flex items-center gap-2">
          <Loader2 className="size-3.5 animate-spin" aria-hidden="true" />
          {t("Loading group…")}
        </span>
      )
    } else if (state?.error && rows.length === 0) {
      content = (
        <span className="flex min-w-0 flex-wrap items-center gap-2">
          <span role="alert" className="min-w-0 truncate text-destructive">
            {state.error}
          </span>
          <Button
            variant="outline"
            size="xs"
            data-group-retry={item.groupKey}
            onClick={() => retryGroupFirstPage(item.groupKey)}
          >
            {t("Retry")}
          </Button>
        </span>
      )
    } else if (rows.length === 0) {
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
            data-group-retry={item.groupKey}
            onClick={() => retryGroupLoadMore(item.groupKey)}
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
          data-group-load-more={item.groupKey}
          onClick={() => loadGroupMore(item.groupKey, true)}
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
        key={item.key}
        role="row"
        aria-rowindex={flatIndex + 2}
        className="absolute top-0 left-0 grid w-full border-b border-border bg-card"
        style={{
          transform: `translateY(${start}px)`,
          height: `${GROUP_STATUS_HEIGHT}px`,
        gridTemplateColumns: columnLayout.template,
        minWidth: `${columnLayout.minWidth}px`,
        }}
      >
        <div
          role="cell"
          aria-colspan={columnLayout.count}
          className="col-span-full flex min-w-0 items-center px-6 text-xs"
        >
          {content}
        </div>
      </div>
    )
  }

  const renderGroupError = () => (
    <div
      role="alert"
      className="flex flex-col gap-2 border-b border-border bg-destructive/5 px-4 py-3 text-sm sm:flex-row sm:items-center sm:justify-between"
    >
      <span className="flex min-w-0 items-start gap-2 text-destructive">
        <AlertTriangle className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
        <span className="min-w-0 break-words">
          {t("Failed to load node groups")}: {groupsError}
        </span>
      </span>
      <Button
        variant="outline"
        size="sm"
        data-group-retry-all
        onClick={retryGroups}
        className="self-start sm:self-auto"
      >
        {t("Retry")}
      </Button>
    </div>
  )

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("Node management")}
        description={t("Canonical proxy endpoints with tenant-scoped identity and trust metadata.")}
        actions={
            <form onSubmit={handleSearch} className="flex w-full min-w-0 gap-2 sm:max-w-xl" aria-busy={groupBy ? groupsLoading : loading}>
              <div className="relative min-w-0 flex-1">
                <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
                <Input
                  value={query}
                  onChange={(event) => {
                    const value = event.target.value
                    setQuery(value)
                    if (!value.trim()) {
                      if (searchTimerRef.current !== null) {
                        window.clearTimeout(searchTimerRef.current)
                        searchTimerRef.current = null
                      }
                      appliedQueryRef.current = ""
                      applyFilter("", filtersRef.current, quickRef.current)
                    }
                  }}
                  placeholder="proto:vless AND NOT vis:private"
                  className="pr-9 pl-9 font-mono text-sm"
                  aria-label={t("Node query")}
                  data-node-search
                />
                {(groupBy ? groupsLoading : loading) ? (
                  <Loader2
                    className="pointer-events-none absolute right-3 top-1/2 size-4 -translate-y-1/2 animate-spin text-muted-foreground"
                    aria-hidden="true"
                  />
                ) : query.trim().length > 0 ? (
                  <IconTooltip label={t("Clear query")}>
                    <button
                      type="button"
                      onClick={() => {
                        stopSearchTimer()
                        setQuery("")
                        appliedQueryRef.current = ""
                        applyFilter("", filtersRef.current, quickRef.current)
                      }}
                      aria-label={t("Clear query")}
                      className="absolute right-2.5 top-1/2 grid size-5 -translate-y-1/2 place-items-center rounded text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                    >
                      <X className="size-3.5" aria-hidden="true" />
                    </button>
                  </IconTooltip>
                ) : null}
              </div>
              <Button type="submit">{t("Search")}</Button>
              <IconTooltip label={t("Query syntax reference")}>
                <Button
                  type="button"
                  variant="outline"
                  size="icon"
                  onClick={() => setQueryHelpOpen(true)}
                  aria-label={t("Query syntax reference")}
                >
                  <CircleHelp className="size-4" aria-hidden="true" />
                </Button>
              </IconTooltip>
            </form>
        }
      />

      <div className="space-y-2">
        <div className="grid gap-2.5 sm:grid-cols-2 xl:grid-cols-5" aria-busy={statsLoading}>
          <StatCard
            icon={Power}
            label={t("Valid nodes")}
            value={statValue(nodeStats?.enabled)}
            hint={t("Enabled")}
            compact
          />
          <StatCard
            icon={Activity}
            label={t("Healthy nodes")}
            value={statValue(nodeStats?.healthy)}
            hint={t("Last probe OK")}
            active={filters.reachability === "ok"}
            compact
            onClick={() =>
              handleFilterChange(
                "reachability",
                filters.reachability === "ok" ? "" : "ok",
              )
            }
          />
          <StatCard
            icon={AlertTriangle}
            label={t("Unavailable")}
            value={statValue(nodeStats?.unavailable)}
            hint={t("Probe failed or dead/archived")}
            compact
          />
          <StatCard
            icon={Timer}
            label={t("Pending check")}
            value={statValue(nodeStats?.pending)}
            hint={t("Never probed")}
            compact
          />
          <StatCard
            icon={CircleHelp}
            label={t("No conclusion")}
            value={statValue(nodeStats?.noConclusion)}
            hint={t("Probed but no verdict")}
            compact
          />
        </div>
        {statsError ? (
          <div role="alert" className="flex flex-wrap items-center gap-2 text-xs text-destructive">
            <span>
              {t("Failed to load node statistics")}: {statsError}
            </span>
            <Button
              variant="ghost"
              size="xs"
              onClick={() => setStatsRetry((current) => current + 1)}
              disabled={statsLoading}
              aria-busy={statsLoading}
            >
              {statsLoading ? <Loader2 className="size-3 animate-spin" /> : null}
              {t("Retry")}
            </Button>
          </div>
        ) : null}
        <p className="text-xs text-muted-foreground">
          {t("Counted over the full filtered catalog ({nodes}).", {
            nodes: nodeCountLabel(totalCount),
          })}
        </p>
      </div>

      <div className="space-y-2.5">
        <div className="flex flex-wrap items-center gap-2">
          <ToggleGroup
            type="single"
            value={activePerspective}
            onValueChange={(value) => {
              if (value === "all" || value === "mainstream" || value === "free") {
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
          <div className="max-w-full overflow-x-auto">
            <ToggleGroup
              type="single"
              value={filters.sourceCategory || "all"}
              onValueChange={(value) =>
                handleFilterChange("sourceCategory", value === "all" ? "" : value)
              }
              aria-label={t("Source category")}
            >
              <ToggleGroupItem value="all">{t("All")}</ToggleGroupItem>
              <ToggleGroupItem value="paid_subscription">
                {t("Paid subscription")}
                {facetCountSuffix(facetCount(nodeFacets?.sourceCategory, "paid_subscription"))}
              </ToggleGroupItem>
              <ToggleGroupItem value="public_free">
                {t("Public free")}
                {facetCountSuffix(facetCount(nodeFacets?.sourceCategory, "public_free"))}
              </ToggleGroupItem>
              <ToggleGroupItem value="wild">
                {t("Wild")}
                {facetCountSuffix(facetCount(nodeFacets?.sourceCategory, "wild"))}
              </ToggleGroupItem>
              <ToggleGroupItem value="unclassified">
                {t("Unclassified")}
                {facetCountSuffix(facetCount(nodeFacets?.sourceCategory, "unclassified"))}
              </ToggleGroupItem>
            </ToggleGroup>
          </div>
          <div className="ml-auto flex flex-wrap items-center gap-2">
            <ToggleGroup
              type="single"
              value={effectiveView}
              onValueChange={(value) => {
                if (value === "table" || value === "cards") setView(value)
              }}
              aria-label={t("View mode")}
              className="shrink-0"
            >
              <ToggleGroupItem
                value="table"
                disabled={!isTableLayout}
                aria-label={t("Table view")}
                title={
                  isTableLayout
                    ? t("Table view")
                    : t("Table view requires at least 1024px")
                }
              >
                <Table2 className="size-3.5" aria-hidden="true" />
                <span className="hidden sm:inline">{t("Table")}</span>
              </ToggleGroupItem>
              <ToggleGroupItem value="cards" aria-label={t("Card view")} title={t("Card view")}>
                <LayoutGrid className="size-3.5" aria-hidden="true" />
                <span className="hidden sm:inline">{t("Cards")}</span>
              </ToggleGroupItem>
            </ToggleGroup>
            <Button variant="outline" size="sm" onClick={() => setColumnsOpen(true)}>
              <Columns3 className="size-4" aria-hidden="true" />
              {t("Columns")}
            </Button>
            <Select
              value={groupBy || GROUP_BY_NONE}
              onValueChange={(value) =>
                changeGroupBy(
                  value === GROUP_BY_NONE
                    ? ""
                    : (value as NodeGroupDimension),
                )
              }
            >
              <SelectTrigger className="h-8 w-40" aria-label={t("Group by")}>
                <SelectValue placeholder={t("Group by")} />
              </SelectTrigger>
              <SelectContent align="end">
                {GROUP_BY_OPTIONS.map((option) => (
                  <SelectItem
                    key={option.value || GROUP_BY_NONE}
                    value={option.value || GROUP_BY_NONE}
                  >
                    <span className="inline-flex items-center gap-2">
                      {option.icon ? <option.icon className="size-3.5 text-muted-foreground" aria-hidden="true" /> : null}
                      {t(option.label)}
                    </span>
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Select value={activeSortValue} onValueChange={handleSortChange}>
              <SelectTrigger className="h-8 w-56" aria-label={t("Sort")}>
                <SelectValue placeholder={t("Sort")} />
              </SelectTrigger>
              <SelectContent align="end">
                {isStandardSort ? null : (
                  <SelectItem value={activeSortValue}>{customSortLabel}</SelectItem>
                )}
                {SORT_OPTIONS.map((option) => (
                  <SelectItem key={option.value} value={option.value}>
                    {t(option.label)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Select
              value={activeSecondarySortValue}
              onValueChange={handleSecondarySortChange}
            >
              <SelectTrigger className="h-8 w-44" aria-label={t("Then by")}>
                <SelectValue placeholder={t("Then by")} />
              </SelectTrigger>
              <SelectContent align="end">
                <SelectItem value="none">{t("Then by: ID")}</SelectItem>
                {isStandardSecondarySort ? null : (
                  <SelectItem value={activeSecondarySortValue}>
                    {customSecondarySortLabel}
                  </SelectItem>
                )}
                {secondarySortOptions.map((option) => (
                  <SelectItem key={option.value} value={option.value}>
                    {t(option.label)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>
        <div className="flex items-center gap-2 border-t border-border px-3 py-1.5">
          <span className="shrink-0 text-xs font-medium text-muted-foreground">
            {t("Quick filters")}
          </span>
          <div className="flex min-w-0 flex-1 items-center gap-1.5 overflow-x-auto pb-0.5">
            {QUICK_FILTERS.map((def) => {
              const active = quick.has(def.id)
              return (
                <Button
                  key={def.id}
                  type="button"
                  size="xs"
                  variant={active ? "secondary" : "outline"}
                  aria-pressed={active}
                  onClick={() => toggleQuick(def.id)}
                  title={
                    def.loadedOnly
                      ? t("Count over the loaded rows only.")
                      : t("Count over the full filtered catalog.")
                  }
                  className="rounded-full"
                >
                  {active ? <Check className="size-3" aria-hidden="true" /> : null}
                  {t(def.label)}
                  {facetCountSuffix(quickFilterCount(def.id))}
                </Button>
              )
            })}
          </div>
        </div>
        {activeChips.length > 0 ? (
          <div className="flex items-center gap-2 border-t border-border px-3 py-1.5">
            <div className="flex min-w-0 flex-1 items-center gap-1.5 overflow-x-auto pb-0.5">
              {activeChips.map((chip, index) => (
                <span
                  key={chip.key}
                  className="inline-flex h-7 shrink-0 items-center gap-1 rounded-full border border-border bg-muted/50 pr-1 pl-2.5 text-xs"
                  title={
                    chip.count == null
                      ? undefined
                      : chip.countScope === "loaded"
                        ? t("Count over the loaded rows only.")
                        : t("Count over the full filtered catalog.")
                  }
                >
                  <span className="text-muted-foreground">{chip.label}</span>
                  {chip.value ? (
                    <span
                      className={cn("max-w-48 truncate", chip.mono && "font-mono")}
                      title={chip.value}
                    >
                      {chip.displayValue ?? chip.value}
                    </span>
                  ) : null}
                  {chip.count != null && chip.count > 0 ? (
                    <span className="font-mono text-xs tabular-nums text-muted-foreground">
                      · {chip.count}
                    </span>
                  ) : null}
                  <IconTooltip label={t("Remove filter {name}", { name: chip.label })}>
                    <Button
                      type="button"
                      size="icon-xs"
                      variant="ghost"
                      ref={(element) => {
                        if (element) chipRemoveRefs.current.set(chip.key, element)
                        else chipRemoveRefs.current.delete(chip.key)
                      }}
                      onClick={(event) => removeChip(event, index)}
                      aria-label={t("Remove filter {name}", { name: chip.label })}
                      className="size-5 rounded-full"
                    >
                      <X className="size-3" aria-hidden="true" />
                    </Button>
                  </IconTooltip>
                </span>
              ))}
            </div>
            <Button variant="ghost" size="xs" onClick={resetQuery}>
              {t("Clear all")}
            </Button>
          </div>
        ) : null}
      </div>


      <Dialog open={filtersOpen} onOpenChange={setFiltersOpen}>
        <DialogContent
          aria-busy={groupBy ? groupsLoading : loading}
          onCloseAutoFocus={(event) => {
            const target = filtersTriggerRef.current
            if (!target) return
            event.preventDefault()
            target.focus()
          }}
        >
          <span role="status" aria-live="polite" className="sr-only">
            {filterStatus === "loading"
              ? t("Loading…")
              : filterStatus === "done"
                ? error
                  ? t("Failed to load nodes")
                  : t("Updated, {count}", {
                      count: nodeCountLabel(totalCount),
                    })
                : ""}
          </span>
          <DialogHeader>
            <DialogTitle>{t("Filters")}</DialogTitle>
            <DialogDescription>
              {t("Filter the catalog by the selected fields. Unlock applies to loaded rows only.")}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-4 sm:grid-cols-2">
            <Field label={t("Protocol")} htmlFor="node-filter-protocol">
              <Select
                value={filters.protocol || ALL_VALUE}
                onValueChange={(value) =>
                  handleFilterChange("protocol", value === ALL_VALUE ? "" : value)
                }
              >
                <SelectTrigger id="node-filter-protocol" className="w-full">
                  <SelectValue placeholder={t("Protocol")} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ALL_VALUE}>{t("All protocols")}</SelectItem>
                  {PROTOCOLS.map((protocol) => (
                    <SelectItem key={protocol} value={protocol}>
                      {protocol}
                      {facetCountSuffix(facetCount(nodeFacets?.protocol, protocol))}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field label={t("Visibility")} htmlFor="node-filter-visibility">
              <Select
                value={filters.visibility || ALL_VALUE}
                onValueChange={(value) =>
                  handleFilterChange("visibility", value === ALL_VALUE ? "" : value)
                }
              >
                <SelectTrigger id="node-filter-visibility" className="w-full">
                  <SelectValue placeholder={t("Visibility")} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ALL_VALUE}>{t("All visibility")}</SelectItem>
                  <SelectItem value="private">
                    {t("Private")}
                    {facetCountSuffix(facetCount(nodeFacets?.visibility, "private"))}
                  </SelectItem>
                  <SelectItem value="public">
                    {t("Public")}
                    {facetCountSuffix(facetCount(nodeFacets?.visibility, "public"))}
                  </SelectItem>
                </SelectContent>
              </Select>
            </Field>
            <Field label={t("Trust")} htmlFor="node-filter-trust">
              <Select
                value={filters.trust || ALL_VALUE}
                onValueChange={(value) =>
                  handleFilterChange("trust", value === ALL_VALUE ? "" : value)
                }
              >
                <SelectTrigger id="node-filter-trust" className="w-full">
                  <SelectValue placeholder={t("Trust")} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ALL_VALUE}>{t("All trust")}</SelectItem>
                  {TRUSTS.map((trust) => (
                    <SelectItem key={trust} value={trust}>
                      {trust}
                      {facetCountSuffix(facetCount(nodeFacets?.trustClass, trust))}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field label={t("Tier")} htmlFor="node-filter-tier">
              <Select
                value={filters.tier || ALL_VALUE}
                onValueChange={(value) =>
                  handleFilterChange("tier", value === ALL_VALUE ? "" : value)
                }
              >
                <SelectTrigger id="node-filter-tier" className="w-full">
                  <SelectValue placeholder={t("Tier")} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ALL_VALUE}>{t("All tiers")}</SelectItem>
                  {TIERS.map((tier) => (
                    <SelectItem key={tier} value={tier}>
                      {t(tier)}
                      {facetCountSuffix(facetCount(nodeFacets?.tier, tier))}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field label={t("Region")} htmlFor="node-filter-region">
              <Select
                value={filters.country || ALL_VALUE}
                onValueChange={(value) =>
                  handleFilterChange("country", value === ALL_VALUE ? "" : value)
                }
              >
                <SelectTrigger id="node-filter-region" className="w-full">
                  <SelectValue placeholder={t("Region")} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ALL_VALUE}>{t("All regions")}</SelectItem>
                  {countryOptions.map((code) => (
                    <SelectItem key={code} value={code}>
                      {countryLabel(code)}
                      {facetCountSuffix(
                        facetCount(nodeFacets?.country, code),
                      )}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field
              label={t("Unlock")}
              htmlFor="node-filter-unlock"
              hint={t("Filters loaded rows only; totals are unchanged.")}
            >
              <Select
                value={filters.unlockStatus || ALL_VALUE}
                onValueChange={(value) =>
                  handleFilterChange("unlockStatus", value === ALL_VALUE ? "" : value)
                }
              >
                <SelectTrigger id="node-filter-unlock" className="w-full">
                  <SelectValue placeholder={t("Unlock")} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ALL_VALUE}>{t("All unlock states")}</SelectItem>
                  {UNLOCK_STATES.map((state) => (
                    <SelectItem key={state} value={state}>
                      {t(state)}
                      {facetCountSuffix(loadedUnlockCounts.get(state))}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field
              label={t("Reachability")}
              hint={t("Counts over the full filtered catalog.")}
            >
              <div className="flex min-h-9 flex-wrap items-center gap-1.5 rounded-lg border bg-muted/20 px-2 py-1">
                {REACHABILITY_FACETS.map((entry) => {
                  const count = facetCount(nodeFacets?.reachability, entry.value)
                  const active = filters.reachability === entry.value
                  if (!active && (count == null || count === 0)) return null
                  return (
                    <button
                      key={entry.value}
                      type="button"
                      aria-pressed={active}
                      onClick={() =>
                        handleFilterChange("reachability", active ? "" : entry.value)
                      }
                      className={cn(
                        "inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-medium transition-colors",
                        active
                          ? "border-primary bg-primary text-primary-foreground"
                          : "border-border bg-background text-foreground hover:bg-muted",
                      )}
                    >
                      {t(entry.label)}
                      {count != null ? ` · ${count}` : ""}
                    </button>
                  )
                })}
                {!filters.reachability &&
                !REACHABILITY_FACETS.some((entry) => {
                  const count = facetCount(nodeFacets?.reachability, entry.value)
                  return count != null && count > 0
                }) ? (
                  <span className="text-xs text-muted-foreground">—</span>
                ) : null}
              </div>
            </Field>
          </div>
          <div
            className="space-y-3 border-t border-border pt-4"
            data-node-range-filters
          >
            <div>
              <h3 className="text-sm font-medium">{t("Metrics & time")}</h3>
              <p className="text-xs text-muted-foreground">
                {t(
                  "Range filters apply to the full catalog. Leave a field blank for no bound.",
                )}
              </p>
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field
                label={t("Latency min (ms)")}
                htmlFor="node-filter-latency-min"
                hint={t("Milliseconds (ms)")}
              >
                <Input
                  id="node-filter-latency-min"
                  inputMode="numeric"
                  autoComplete="off"
                  value={rangeState.latencyMin}
                  onChange={(event) =>
                    handleRangeInput("latencyMin", event.target.value)
                  }
                  onBlur={flushRangeApply}
                  onKeyDown={handleRangeKeyDown}
                  aria-invalid={rangeErrorFields.has("latencyMin") || undefined}
                  aria-describedby={`node-filter-latency-min-hint${
                    rangeErrorFields.has("latencyMin")
                      ? " node-filter-range-error"
                      : ""
                  }`}
                />
              </Field>
              <Field
                label={t("Latency max (ms)")}
                htmlFor="node-filter-latency-max"
                hint={t("Milliseconds (ms)")}
              >
                <Input
                  id="node-filter-latency-max"
                  inputMode="numeric"
                  autoComplete="off"
                  value={rangeState.latencyMax}
                  onChange={(event) =>
                    handleRangeInput("latencyMax", event.target.value)
                  }
                  onBlur={flushRangeApply}
                  onKeyDown={handleRangeKeyDown}
                  aria-invalid={rangeErrorFields.has("latencyMax") || undefined}
                  aria-describedby={`node-filter-latency-max-hint${
                    rangeErrorFields.has("latencyMax")
                      ? " node-filter-range-error"
                      : ""
                  }`}
                />
              </Field>
              <Field
                label={t("Min speed (Mbps)")}
                htmlFor="node-filter-speed-min"
                hint={t("Megabits per second (Mbps)")}
              >
                <Input
                  id="node-filter-speed-min"
                  inputMode="decimal"
                  autoComplete="off"
                  value={rangeState.minSpeedMbps}
                  onChange={(event) =>
                    handleRangeInput("minSpeedMbps", event.target.value)
                  }
                  onBlur={flushRangeApply}
                  onKeyDown={handleRangeKeyDown}
                  aria-invalid={rangeErrorFields.has("minSpeedMbps") || undefined}
                  aria-describedby={`node-filter-speed-min-hint${
                    rangeErrorFields.has("minSpeedMbps")
                      ? " node-filter-range-error"
                      : ""
                  }`}
                />
              </Field>
              <Field
                label={t("Score min (0–100)")}
                htmlFor="node-filter-score-min"
                hint={t("0–100")}
              >
                <Input
                  id="node-filter-score-min"
                  inputMode="numeric"
                  autoComplete="off"
                  value={rangeState.minScore}
                  onChange={(event) =>
                    handleRangeInput("minScore", event.target.value)
                  }
                  onBlur={flushRangeApply}
                  onKeyDown={handleRangeKeyDown}
                  aria-invalid={rangeErrorFields.has("minScore") || undefined}
                  aria-describedby={`node-filter-score-min-hint${
                    rangeErrorFields.has("minScore")
                      ? " node-filter-range-error"
                      : ""
                  }`}
                />
              </Field>
              <Field
                label={t("Unlock count min")}
                htmlFor="node-filter-unlock-min"
                hint={t("Minimum granted unlock checks")}
              >
                <Input
                  id="node-filter-unlock-min"
                  inputMode="numeric"
                  autoComplete="off"
                  value={rangeState.minUnlockCount}
                  onChange={(event) =>
                    handleRangeInput("minUnlockCount", event.target.value)
                  }
                  onBlur={flushRangeApply}
                  onKeyDown={handleRangeKeyDown}
                  aria-invalid={
                    rangeErrorFields.has("minUnlockCount") || undefined
                  }
                  aria-describedby={`node-filter-unlock-min-hint${
                    rangeErrorFields.has("minUnlockCount")
                      ? " node-filter-range-error"
                      : ""
                  }`}
                />
              </Field>
              <Field
                label={t("Last seen within")}
                htmlFor="node-filter-last-seen"
                hint={t("Relative to now")}
              >
                <Select
                  value={rangeState.lastSeenWithin || ALL_VALUE}
                  onValueChange={(value) =>
                    handleRangeChoice(
                      "lastSeenWithin",
                      value === ALL_VALUE ? "" : value,
                    )
                  }
                >
                  <SelectTrigger
                    id="node-filter-last-seen"
                    className="w-full"
                    aria-describedby="node-filter-last-seen-hint"
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={ALL_VALUE}>{t("Any time")}</SelectItem>
                    {LAST_SEEN_WITHIN.map((value) => (
                      <SelectItem key={value} value={value}>
                        {t(
                          value === "24h"
                            ? "24 hours"
                            : value === "7d"
                              ? "7 days"
                              : value === "30d"
                                ? "30 days"
                                : "90 days",
                        )}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field
                label={t("Last checked within")}
                htmlFor="node-filter-last-checked"
                hint={t("Relative to now")}
              >
                <Select
                  value={rangeState.lastCheckedWithin || ALL_VALUE}
                  onValueChange={(value) =>
                    handleRangeChoice(
                      "lastCheckedWithin",
                      value === ALL_VALUE ? "" : value,
                    )
                  }
                >
                  <SelectTrigger
                    id="node-filter-last-checked"
                    className="w-full"
                    aria-describedby="node-filter-last-checked-hint"
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={ALL_VALUE}>{t("Any time")}</SelectItem>
                    {LAST_CHECKED_WITHIN.map((value) => (
                      <SelectItem key={value} value={value}>
                        {t(
                          value === "24h"
                            ? "24 hours"
                            : value === "7d"
                              ? "7 days"
                              : "30 days",
                        )}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
            </div>
            {rangeErrorText ? (
              <p
                id="node-filter-range-error"
                role="alert"
                className="text-xs text-destructive"
              >
                {t(rangeErrorText)}
              </p>
            ) : null}
          </div>
          <DialogFooter>
            <Button variant="ghost" onClick={clearFilters}>
              {t("Clear filters")}
            </Button>
            <Button variant="outline" onClick={() => setFiltersOpen(false)}>
              {t("Close")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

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
          <div
            className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground"
            title={t("Private, public and protocol counts cover the full filtered catalog.")}
          >
            <span className="font-medium text-foreground">
              {t("Loaded {loaded} / {total}", {
                loaded: loadedCountLabel,
                total: totalCountLabel,
              })}
            </span>
            <span className="hidden h-3 w-px bg-border sm:block" aria-hidden="true" />
            <span>
              {t("Private")}{" "}
              <span className="font-medium tabular-nums text-foreground">
                {statValue(nodeStats?.private)}
              </span>
            </span>
            <span>
              {t("Public")}{" "}
              <span className="font-medium tabular-nums text-foreground">
                {statValue(nodeStats?.public)}
              </span>
            </span>
            <span>
              {t("Protocols")}{" "}
              <span className="font-medium tabular-nums text-foreground">
                {nodeFacets ? nodeFacets.protocol.length.toLocaleString() : "—"}
              </span>
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-2 sm:justify-end">
            {selected.size > 0 ? (
              <>
                <span className="text-xs text-muted-foreground">
                  {t("{count} selected", { count: selected.size })}
                </span>
                <Button variant="ghost" size="sm" onClick={clearSelection}>
                  {t("Clear")}
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => void bulkToggleEnabled(true)}
                  disabled={bulkToggle !== null}
                  aria-busy={bulkToggle === "enable"}
                >
                  <Power className="size-4" />{t("Enable selected")}
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => void bulkToggleEnabled(false)}
                  disabled={bulkToggle !== null}
                  aria-busy={bulkToggle === "disable"}
                >
                  <Power className="size-4" />{t("Disable selected")}
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={openQueueDialog}
                  disabled={bulkToggle !== null}
                >
                  <Radar className="size-4" />{t("Add to inspection queue")}
                </Button>
                <Button size="sm" onClick={() => setBulkOpen(true)}>
                  <Tag className="size-4" />{t("Tag selected")}
                </Button>
              </>
            ) : null}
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
                renderGroupError()
              ) : (
                <NodeEmptyState kind={emptyKind} onAction={handleEmptyAction} />
              )
            ) : (
              <div className="divide-y divide-border">
                {groupBuckets.map((group) => {
                  const expanded = expandedGroups.has(group.key)
                  const rows = groupedRowsByKey.get(group.key) ?? []
                  const state = groupRows[group.key]
                  const label = groupValueLabel(group)
                  const revealNodeId =
                    revealIndex != null
                      ? (displayNodes[revealIndex]?.id ?? "")
                      : ""
                  const groupRevealIndex = revealNodeId
                    ? rows.findIndex((node) => node.id === revealNodeId)
                    : -1
                  const loadingFirst =
                    !state || (state.loading && rows.length === 0)
                  return (
                    <section
                      key={group.key}
                      data-node-group-key={group.key}
                      aria-label={`${t("Group")}: ${label}`}
                    >
                      <button
                        type="button"
                        aria-expanded={expanded}
                        data-node-group-toggle
                        data-group-key={group.key}
                        onClick={() => toggleGroup(group.key)}
                        className="flex w-full min-w-0 flex-wrap items-center gap-2 px-3 py-2 text-left outline-none hover:bg-muted/50 focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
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
                        <span className="min-w-0 flex-1 truncate text-sm font-medium">
                          {label}
                        </span>
                        <span className="shrink-0 rounded-full bg-background px-2 py-0.5 text-xs tabular-nums text-muted-foreground">
                          {group.count.toLocaleString()}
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
                              <Loader2
                                className="size-3.5 animate-spin"
                                aria-hidden="true"
                              />
                              {t("Loading group…")}
                            </div>
                          ) : state?.error && rows.length === 0 ? (
                            <div
                              role="alert"
                              className="flex flex-wrap items-center gap-2 px-4 py-6 text-xs"
                            >
                              <span className="min-w-0 break-words text-destructive">
                                {state.error}
                              </span>
                              <Button
                                variant="outline"
                                size="xs"
                                data-group-retry={group.key}
                                onClick={() => retryGroupFirstPage(group.key)}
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
                                selected={selected}
                                inspectedId={detailTarget?.id ?? null}
                                inspectorOpen={Boolean(detailTarget) && isTableLayout}
                                revealIndex={
                                  groupRevealIndex >= 0
                                    ? groupRevealIndex
                                    : null
                                }
                                onToggleSelected={toggleSelected}
                                onOpen={openNodeDetail}
                                onProbe={setProbeTarget}
                                onTag={setTagTarget}
                                onToggleEnabled={(node) =>
                                  void toggleNodeEnabled(node)
                                }
                                onNearEnd={() => loadGroupMore(group.key)}
                                ariaLabel={`${label} — ${t("Node cards")}`}
                                embedded
                              />
                              {state?.error ? (
                                <div className="flex flex-wrap items-center justify-center gap-2 border-t border-border px-4 py-3 text-xs">
                                  <span
                                    role="alert"
                                    className="min-w-0 break-words text-destructive"
                                  >
                                    {state.error}
                                  </span>
                                  <Button
                                    variant="outline"
                                    size="sm"
                                    data-group-retry={group.key}
                                    onClick={() => retryGroupLoadMore(group.key)}
                                  >
                                    {t("Retry")}
                                  </Button>
                                </div>
                              ) : state?.nextCursor || state?.loadingMore ? (
                                <div className="flex justify-center border-t border-border px-4 py-3">
                                  <Button
                                    variant="outline"
                                    size="sm"
                                    data-group-load-more={group.key}
                                    onClick={() => loadGroupMore(group.key, true)}
                                    disabled={state?.loadingMore}
                                    aria-busy={state?.loadingMore}
                                    aria-label={t("Load more in {group}", {
                                      group: label,
                                    })}
                                  >
                                    {state?.loadingMore ? (
                                      <Loader2
                                        className="size-4 animate-spin"
                                        aria-hidden="true"
                                      />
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
          <div
            ref={parentRef}
            className="h-[calc(100dvh-320px)] min-h-[420px] overflow-auto"
            role="table"
            aria-label={t("Node table")}
            aria-rowcount={tableItemCount + 1}
            aria-colcount={columnLayout.count}
            aria-busy={groupBy ? groupsLoading : loading || sorting}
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
              <div
                ref={headerRowRef}
                role="row"
                aria-rowindex={1}
                className="sticky top-0 z-10 grid h-10 items-center border-b border-hairline bg-sunken/90 text-xs font-medium text-fg-secondary"
                style={{
                gridTemplateColumns: columnLayout.template,
                minWidth: `${columnLayout.minWidth}px`,
                }}
              >
                {columnLayout.columns.map((column, index) => {
                  const resizing = columnResize?.key === column.key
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
                          onCheckedChange={(checked) => toggleAll(checked === true)}
                          aria-label={t("Select all loaded nodes")}
                        />
                      ) : (
                        <NodeSortHeader column={column} sort={sort} onSort={toggleSort} />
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
                          {columnResize.width}px
                        </span>
                      ) : null}
                    </span>
                  )
                })}
              </div>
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
                  return renderGroupHeader(
                    item,
                    virtualItem.index,
                    virtualItem.start,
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
                return renderGroupStatus(
                  item,
                  virtualItem.index,
                  virtualItem.start,
                )
              })}
            </div>
            {!groupBy ? (
              <div ref={loadMoreSentinelRef} className="h-4 w-full" aria-hidden="true" />
            ) : null}
          </div>
        ) : groupBy && groupsError ? (
          renderGroupError()
        ) : (
          <NodeEmptyState kind={emptyKind} onAction={handleEmptyAction} />
        )}
        <div className="flex flex-col gap-2 border-t bg-muted/20 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
          <p className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
            {copyNotice ? (
              <span
                role="status"
                aria-live="polite"
                className={cn(
                  "inline-flex items-center gap-1",
                  copyNotice === "Copy failed"
                    ? "text-destructive"
                    : "text-status-success",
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
              {groupBy
                ? t("Showing {shown} of {total}", {
                    shown: groupsLoading
                      ? "—"
                      : displayNodes.length.toLocaleString(),
                    total: nodeCountLabel(totalCount),
                  })
                : loading
                  ? t("Showing {shown} of {total}", {
                      shown: "—",
                      total: nodeCountLabel(totalCount),
                    })
                  : displayNodes.length !== nodes.length
                    ? t("Showing {shown} of {total} (loaded only)", {
                        shown: displayNodes.length.toLocaleString(),
                        total: nodeCountLabel(nodes.length),
                      })
                    : t("Showing {shown} of {total}", {
                        shown: nodes.length.toLocaleString(),
                        total: nodeCountLabel(totalCount),
                      })}
              {filter.q ? ` ${t("for {query}", { query: filter.q })}` : ""}
            </span>
          </p>
          <div className="flex flex-wrap items-center justify-end gap-2">
            {loadMoreError ? (
              <div className="flex min-w-0 items-center gap-2">
                <span role="alert" className="max-w-80 truncate text-xs text-destructive" title={loadMoreError}>
                  {loadMoreError}
                </span>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => void loadMore()}
                  disabled={loadingMore}
                  aria-busy={loadingMore}
                >
                  {loadingMore ? <Loader2 className="size-4 animate-spin" /> : null}
                  {t("Retry")}
                </Button>
              </div>
            ) : nextCursor ? (
              <Button
                variant="outline"
                size="sm"
                onClick={() => void loadMore()}
                disabled={loadingMore || loading}
                aria-busy={loadingMore}
              >
                {loadingMore ? <Loader2 className="size-4 animate-spin" /> : null}
                {t("Load more")}
              </Button>
            ) : null}
          </div>
        </div>
      </Card>

      {detailTarget ? (
        <Suspense fallback={null}>
          <NodeInspectorDrawer
            node={detailTarget}
            docked={false}
            position={
              detailIndex >= 0
                ? { index: detailIndex + 1, total: displayNodes.length }
                : undefined
            }
            canPrevious={detailIndex > 0}
            canNext={detailIndex >= 0 && detailIndex < displayNodes.length - 1}
            onPrevious={() => showAdjacentNode(-1)}
            onNext={() => showAdjacentNode(1)}
            onClose={closeNodeDetail}
            onTag={() => {
              setTagTarget(detailTarget)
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
        </Suspense>
      ) : null}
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

      <Dialog open={queryHelpOpen} onOpenChange={setQueryHelpOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("Query syntax reference")}</DialogTitle>
            <DialogDescription>
              {t("Click any token to append it to the query bar, or combine terms with AND, OR, NOT and parentheses.")}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-4 py-2 text-xs">
            {(
              [
                {
                  title: "Attributes & health",
                  tokens: [
                    "probe:ok",
                    "probe:failed",
                    "probe:unknown",
                    "tier:core",
                    "trust:T1",
                    "vis:public",
                    "srccat:paid_subscription",
                    "enabled:true",
                    "country:jp",
                    "proto:vless",
                  ],
                },
                {
                  title: "Metrics & time ranges",
                  tokens: [
                    "latency:<=150",
                    "throughput:>=1000000",
                    "score:>=80",
                    "unlock_count:>=2",
                    "last_seen:>24h",
                    "last_checked:<7d",
                  ],
                },
                {
                  title: "Expressions & wildcards",
                  tokens: [
                    "NOT vis:private",
                    "proto:vless OR proto:trojan",
                    "*hk*",
                  ],
                },
              ] as const
            ).map((group) => (
              <div key={group.title} className="space-y-1.5">
                <p className="font-medium text-muted-foreground">{t(group.title)}</p>
                <div className="flex flex-wrap gap-1.5">
                  {group.tokens.map((token) => (
                    <button
                      key={token}
                      type="button"
                      onClick={() => {
                        stopSearchTimer()
                        const next = appendNodeQueryToken(query, token, false)
                        setQuery(next)
                        appliedQueryRef.current = next
                        applyFilter(next, filtersRef.current, quickRef.current)
                        setQueryHelpOpen(false)
                      }}
                      className="rounded-md border border-border bg-muted/40 px-2 py-1 font-mono text-xs text-foreground transition-colors hover:border-primary/40 hover:bg-muted"
                    >
                      {token}
                    </button>
                  ))}
                </div>
              </div>
            ))}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setQueryHelpOpen(false)}>
              {t("Close")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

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
      <ConfirmDialog
        request={confirmRequest}
        onOpenChange={(open) => {
          if (!open) setConfirmRequest(null)
        }}
      />
    </div>
  )
}
