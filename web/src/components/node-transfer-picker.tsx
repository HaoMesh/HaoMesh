import { useEffect, useMemo, useRef, useState } from "react"
import { ChevronLeft, ChevronRight, Search, Tag, X, Zap } from "lucide-react"

import { QueryExpressionField } from "@/components/query-expression-field"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { listTags, type ProxyNode, type SavedQuery, type ShareSelectionMode, type TagUsage } from "@/lib/api"
import { t } from "@/lib/i18n"
import { countryLabel, nodePrimaryLabel } from "@/lib/node-format"
import { formatQueryExpression } from "@/lib/query-expression-labels"
import { formatTagLabel, isInternalSystemTag } from "@/lib/tag-labels"
import { cn } from "@/lib/utils"

const MANUAL_QUERY = "__manual"
const ALL_FILTER = "__all"
const DISPLAY_CAP = 100

function hasTag(node: ProxyNode, key: string): boolean {
  if ((node.tags ?? []).includes(key)) return true
  return (node.tagDetails ?? []).some((d) => d.key === key)
}

function isFreeNode(node: ProxyNode): boolean {
  const cat = node.sourceCategory || node.primarySource?.category || ""
  return cat === "public_free" || cat === "wild"
}

function isTransparentNode(node: ProxyNode): boolean {
  const cat = node.sourceCategory || node.primarySource?.category || ""
  return cat === "transparent"
}

function nodeTitle(node: ProxyNode): string {
  return nodePrimaryLabel(node)
}

function nodeSourceName(node: ProxyNode): string {
  return (
    node.primarySource?.name ||
    (isTransparentNode(node)
      ? t("Transparent pool")
      : isFreeNode(node)
        ? t("Free & wild pool")
        : t("Mainstream"))
  )
}

const MODE_OPTIONS: Array<{
  value: ShareSelectionMode
  label: string
  hint: string
}> = [
  {
    value: "manual",
    label: "Manual select nodes",
    hint: "Pick exact nodes manually; membership stays fixed and will not change with groups.",
  },
  {
    value: "dynamic",
    label: "Dynamic by group or source",
    hint: "Automatically syncs nodes matching a saved query or query expression.",
  },
  {
    value: "hybrid",
    label: "Hybrid mode",
    hint: "Combine manually pinned nodes together with a dynamic query expression.",
  },
]

const DYNAMIC_CHIPS: Array<{ label: string; expr: string }> = [
  { label: "All enabled", expr: "enabled:true" },
  {
    label: "Mainstream stable",
    expr: "srccat:paid_subscription OR srccat:unclassified OR promoted:mainstream",
  },
  { label: "Transparent pool", expr: "srccat:transparent" },
  { label: "Healthy only", expr: "enabled:true AND probe:ok" },
  { label: "HK / SG / JP", expr: "country:hk OR country:sg OR country:jp" },
]

function composeFilterExpression(base: string, tags: string[], latencyLimit: string): string {
  const parts: string[] = []
  const trimmed = base.trim()
  if (trimmed) parts.push(trimmed)
  for (const tag of tags) {
    if (tag.trim() && !parts.includes(tag.trim())) parts.push(tag.trim())
  }
  if (latencyLimit) parts.push(`latency:<=${latencyLimit}`)
  if (parts.length === 0) return ""
  if (parts.length === 1) return parts[0]
  return parts.map((part) => `(${part})`).join(" AND ")
}

export function NodeTransferPicker({
  idPrefix = "share",
  mode,
  onModeChange,
  nodes,
  loadingNodes,
  selectedIds,
  onSelectedIdsChange,
  expression,
  onExpressionChange,
  savedQueries,
  savedQueryId,
  onSavedQueryIdChange,
}: {
  idPrefix?: string
  mode: ShareSelectionMode
  onModeChange: (next: ShareSelectionMode) => void
  nodes: ProxyNode[]
  loadingNodes?: boolean
  selectedIds: string[]
  onSelectedIdsChange: (next: string[]) => void
  expression: string
  onExpressionChange: (next: string) => void
  savedQueries: SavedQuery[]
  savedQueryId: string
  onSavedQueryIdChange: (next: string) => void
}) {
  const [groupFilter, setGroupFilter] = useState<string>(ALL_FILTER)
  const [sourceFilter, setSourceFilter] = useState<string>(ALL_FILTER)
  const [countryFilter, setCountryFilter] = useState<string>(ALL_FILTER)
  const [leftSearch, setLeftSearch] = useState("")
  const [rightSearch, setRightSearch] = useState("")
  const [checkedLeft, setCheckedLeft] = useState<Set<string>>(new Set())
  const [checkedRight, setCheckedRight] = useState<Set<string>>(new Set())
  const [tagOptions, setTagOptions] = useState<TagUsage[]>([])
  const [baseExpression, setBaseExpression] = useState(expression)
  const [selectedTags, setSelectedTags] = useState<string[]>([])
  const [latencyLimit, setLatencyLimit] = useState("")
  const [latencyCap, setLatencyCap] = useState("")
  const lastEmittedRef = useRef(expression)
  const savedPickRef = useRef(false)

  const selectedSet = useMemo(() => new Set(selectedIds), [selectedIds])

  const sourceOptions = useMemo(() => {
    const map = new Map<string, number>()
    for (const n of nodes) {
      const label = nodeSourceName(n)
      map.set(label, (map.get(label) ?? 0) + 1)
    }
    return Array.from(map.entries()).sort((a, b) => b[1] - a[1])
  }, [nodes])

  const countryOptions = useMemo(() => {
    const map = new Map<string, number>()
    for (const n of nodes) {
      const code = (n.country || "").toUpperCase()
      if (!code) continue
      map.set(code, (map.get(code) ?? 0) + 1)
    }
    return Array.from(map.entries()).sort((a, b) => b[1] - a[1])
  }, [nodes])

  const availableNodes = useMemo(() => {
    const needle = leftSearch.trim().toLowerCase()
    return nodes.filter((n) => {
      if (selectedSet.has(n.id)) return false
      if (groupFilter === "mainstream" && (isFreeNode(n) || isTransparentNode(n)) && !hasTag(n, "promoted:mainstream")) {
        return false
      }
      if (groupFilter === "relay" && !hasTag(n, "role:relay")) return false
      if (groupFilter === "landing" && !hasTag(n, "role:landing")) return false
      if (groupFilter === "healthy" && !n.lastProbeOk) return false
      if (sourceFilter !== ALL_FILTER && nodeSourceName(n) !== sourceFilter) return false
      if (countryFilter !== ALL_FILTER && (n.country || "").toUpperCase() !== countryFilter) {
        return false
      }
      if (needle) {
        const hay = `${nodeTitle(n)} ${n.server} ${n.country ?? ""} ${nodeSourceName(n)}`.toLowerCase()
        if (!hay.includes(needle)) return false
      }
      return true
    })
  }, [nodes, selectedSet, groupFilter, sourceFilter, countryFilter, leftSearch])

  const visibleAvailable = useMemo(
    () => availableNodes.slice(0, DISPLAY_CAP),
    [availableNodes],
  )

  const selectedNodes = useMemo(() => {
    const byId = new Map(nodes.map((n) => [n.id, n]))
    const needle = rightSearch.trim().toLowerCase()
    const list: Array<{ id: string; node?: ProxyNode }> = []
    for (const id of selectedIds) {
      const node = byId.get(id)
      if (needle && node) {
        const hay = `${nodeTitle(node)} ${node.server} ${node.country ?? ""} ${nodeSourceName(node)}`.toLowerCase()
        if (!hay.includes(needle)) continue
      } else if (needle && !id.toLowerCase().includes(needle)) {
        continue
      }
      list.push({ id, node })
    }
    return list
  }, [nodes, selectedIds, rightSearch])

  const activeModeMeta = MODE_OPTIONS.find((m) => m.value === mode) ?? MODE_OPTIONS[0]

  const allLeftChecked =
    visibleAvailable.length > 0 &&
    visibleAvailable.every((n) => checkedLeft.has(n.id))
  const allRightChecked =
    selectedNodes.length > 0 &&
    selectedNodes.every((item) => checkedRight.has(item.id))

  const toggleLeftAll = (checked: boolean) => {
    if (checked) {
      setCheckedLeft(new Set(visibleAvailable.map((n) => n.id)))
    } else {
      setCheckedLeft(new Set())
    }
  }

  const toggleRightAll = (checked: boolean) => {
    if (checked) {
      setCheckedRight(new Set(selectedNodes.map((item) => item.id)))
    } else {
      setCheckedRight(new Set())
    }
  }

  const handleAddChecked = () => {
    if (checkedLeft.size === 0) return
    const next = [...selectedIds]
    for (const id of checkedLeft) {
      if (!selectedSet.has(id)) next.push(id)
    }
    onSelectedIdsChange(next)
    setCheckedLeft(new Set())
  }

  const handleAddAllFiltered = () => {
    if (availableNodes.length === 0) return
    const next = [...selectedIds]
    for (const n of availableNodes) {
      if (!selectedSet.has(n.id)) next.push(n.id)
    }
    onSelectedIdsChange(next)
    setCheckedLeft(new Set())
  }

  const handleAddFastest = (count: number) => {
    if (availableNodes.length === 0) return
    const measured = availableNodes
      .filter((n) => typeof n.latencyMs === "number" && n.latencyMs > 0)
      .sort((a, b) => (a.latencyMs ?? 99999) - (b.latencyMs ?? 99999))
    const unmeasured = availableNodes.filter(
      (n) => !(typeof n.latencyMs === "number" && n.latencyMs > 0),
    )
    const picked = [...measured, ...unmeasured].slice(0, count)
    const next = [...selectedIds]
    for (const n of picked) {
      if (!selectedSet.has(n.id)) next.push(n.id)
    }
    onSelectedIdsChange(next)
    setCheckedLeft(new Set())
  }

  const handleRemoveChecked = () => {
    if (checkedRight.size === 0) return
    onSelectedIdsChange(selectedIds.filter((id) => !checkedRight.has(id)))
    setCheckedRight(new Set())
  }

  const handleRemoveAll = () => {
    onSelectedIdsChange([])
    setCheckedRight(new Set())
  }

  const showManualTransfer = mode === "manual" || mode === "hybrid"
  const showDynamicSection = mode === "dynamic" || mode === "hybrid"

  useEffect(() => {
    if (!showDynamicSection) return
    let active = true
    listTags()
      .then((result) => {
        if (active) setTagOptions(result.tags ?? [])
      })
      .catch(() => {
        if (active) setTagOptions([])
      })
    return () => {
      active = false
    }
  }, [showDynamicSection])

  useEffect(() => {
    if (expression === lastEmittedRef.current) return
    lastEmittedRef.current = expression
    queueMicrotask(() => {
      if (lastEmittedRef.current !== expression) return
      setBaseExpression(expression)
      setSelectedTags([])
      setLatencyLimit("")
      setLatencyCap("")
    })
  }, [expression])

  const commitExpression = (base: string, tags: string[], latency: string) => {
    const next = composeFilterExpression(base, tags, latency)
    lastEmittedRef.current = next
    onExpressionChange(next)
  }

  const selectChip = (expr: string) => {
    onSavedQueryIdChange(MANUAL_QUERY)
    setBaseExpression(expr)
    setSelectedTags([])
    setLatencyLimit("")
    setLatencyCap("")
    commitExpression(expr, [], "")
  }

  const toggleTag = (token: string) => {
    const next = selectedTags.includes(token)
      ? selectedTags.filter((item) => item !== token)
      : [...selectedTags, token]
    onSavedQueryIdChange(MANUAL_QUERY)
    setSelectedTags(next)
    commitExpression(baseExpression, next, latencyLimit)
  }

  const applyLatencyCap = () => {
    const parsed = Number.parseInt(latencyCap, 10)
    if (!Number.isFinite(parsed) || parsed <= 0) return
    const limit = String(parsed)
    onSavedQueryIdChange(MANUAL_QUERY)
    setLatencyLimit(limit)
    commitExpression(baseExpression, selectedTags, limit)
  }

  const removeLatency = () => {
    onSavedQueryIdChange(MANUAL_QUERY)
    setLatencyLimit("")
    setLatencyCap("")
    commitExpression(baseExpression, selectedTags, "")
  }

  const clearFilters = () => {
    onSavedQueryIdChange(MANUAL_QUERY)
    setBaseExpression("")
    setSelectedTags([])
    setLatencyLimit("")
    setLatencyCap("")
    commitExpression("", [], "")
  }


  return (
    <div className="space-y-3">
      {/* Mode radio bar */}
      <div className="space-y-1.5">
        <div className="flex flex-wrap items-center gap-4">
          {MODE_OPTIONS.map((opt) => {
            const active = mode === opt.value
            return (
              <label
                key={opt.value}
                className="inline-flex cursor-pointer items-center gap-2 text-sm font-medium text-foreground"
              >
                <input
                  type="radio"
                  name={`${idPrefix}-selection-mode`}
                  value={opt.value}
                  checked={active}
                  onChange={() => onModeChange(opt.value)}
                  className="size-4 accent-primary"
                />
                <span>{t(opt.label)}</span>
              </label>
            )
          })}
        </div>
        <p className="text-xs text-muted-foreground">{t(activeModeMeta.hint)}</p>
      </div>

      {/* Dual-pane Transfer Picker (Manual & Hybrid) */}
      {showManualTransfer ? (
        <div className="space-y-2.5">
          {/* 4-filter bar */}
          <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
            <Select value={groupFilter} onValueChange={setGroupFilter}>
              <SelectTrigger aria-label={t("Group filter")} className="h-9 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL_FILTER}>
                  {t("All groups ({count})", { count: nodes.length })}
                </SelectItem>
                <SelectItem value="mainstream">{t("Mainstream nodes")}</SelectItem>
                <SelectItem value="relay">{t("Relay capable")}</SelectItem>
                <SelectItem value="landing">{t("Landing capable")}</SelectItem>
                <SelectItem value="healthy">{t("Healthy nodes")}</SelectItem>
              </SelectContent>
            </Select>

            <Select value={sourceFilter} onValueChange={setSourceFilter}>
              <SelectTrigger aria-label={t("Source filter")} className="h-9 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL_FILTER}>{t("All sources")}</SelectItem>
                {sourceOptions.map(([srcName, count]) => (
                  <SelectItem key={srcName} value={srcName}>
                    {srcName} ({count})
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>

            <Select value={countryFilter} onValueChange={setCountryFilter}>
              <SelectTrigger aria-label={t("Country filter")} className="h-9 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL_FILTER}>{t("All countries")}</SelectItem>
                {countryOptions.map(([code, count]) => (
                  <SelectItem key={code} value={code}>
                    {countryLabel(code)} ({count})
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>

            <div className="relative">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={leftSearch}
                onChange={(e) => setLeftSearch(e.target.value)}
                placeholder={t("Search nodes…")}
                className="h-9 pl-8 text-xs"
              />
            </div>
          </div>

          {/* Transfer dual panes + middle controls */}
          <div className="grid items-center gap-3 lg:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)]">
            {/* Left Blue Pane: Available Nodes */}
            <div className="flex h-72 flex-col overflow-hidden rounded-xl border border-status-info/50 bg-background">
              <div className="flex items-center justify-between gap-2 border-b border-border/70 bg-status-info/8 px-3 py-2">
                <label className="flex cursor-pointer items-center gap-2 text-xs font-semibold text-foreground">
                  <Checkbox
                    checked={allLeftChecked}
                    onCheckedChange={(v) => toggleLeftAll(Boolean(v))}
                  />
                  <span>{t("Available nodes")}</span>
                </label>
                <div className="flex items-center gap-1.5">
                  {availableNodes.length > 0 ? (
                    <Button
                      type="button"
                      size="xs"
                      variant="ghost"
                      onClick={() => handleAddFastest(10)}
                      className="h-6 gap-1 px-1.5 text-[11px] text-status-info hover:bg-status-info/12"
                    >
                      <Zap className="size-3 text-status-warning" />
                      {t("Pick fastest 10")}
                    </Button>
                  ) : null}
                  <Badge
                    variant="outline"
                    className="badge-info font-mono text-[11px]"
                  >
                    {availableNodes.length > DISPLAY_CAP
                      ? `${t("First")} ${DISPLAY_CAP}/${availableNodes.length}`
                      : `${availableNodes.length}`}
                  </Badge>
                </div>
              </div>
              <div className="flex-1 space-y-1.5 overflow-y-auto p-2">
                {loadingNodes ? (
                  <p className="py-12 text-center text-xs text-muted-foreground">
                    {t("Loading nodes…")}
                  </p>
                ) : visibleAvailable.length === 0 ? (
                  <p className="py-12 text-center text-xs text-muted-foreground">
                    {t("No matching available nodes")}
                  </p>
                ) : (
                  visibleAvailable.map((n) => {
                    const checked = checkedLeft.has(n.id)
                    return (
                      <label
                        key={n.id}
                        className={cn(
                          "flex cursor-pointer items-start gap-2 rounded-lg border px-2.5 py-2 text-xs transition-colors",
                          checked
                            ? "border-status-info/60 bg-status-info/10"
                            : "border-border/70 bg-card hover:bg-muted/40",
                        )}
                      >
                        <Checkbox
                          checked={checked}
                          onCheckedChange={(v) => {
                            setCheckedLeft((prev) => {
                              const next = new Set(prev)
                              if (v) next.add(n.id)
                              else next.delete(n.id)
                              return next
                            })
                          }}
                          className="mt-0.5"
                        />
                        <div className="min-w-0 flex-1">
                          <p className="truncate font-medium text-foreground">
                            {n.country ? (
                              <span className="mr-1 font-mono text-[10px] text-muted-foreground">
                                {n.country}
                              </span>
                            ) : null}
                            {nodeTitle(n)}
                          </p>
                          <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
                            <span className="truncate">{nodeSourceName(n)}</span>
                            <span className="font-mono">{n.protocol}</span>
                            {typeof n.latencyMs === "number" && n.latencyMs > 0 ? (
                              <span className="font-mono text-status-success">
                                {n.latencyMs}ms
                              </span>
                            ) : null}
                            {hasTag(n, "role:relay") ? (
                              <span className="rounded bg-status-info/15 px-1 text-[10px] text-status-info">
                                {t("Relay")}
                              </span>
                            ) : null}
                            {hasTag(n, "role:landing") ? (
                              <span className="rounded bg-status-success/15 px-1 text-[10px] text-status-success">
                                {t("Landing")}
                              </span>
                            ) : null}
                          </div>
                        </div>
                      </label>
                    )
                  })
                )}
              </div>
            </div>

            {/* Center Transfer Controls */}
            <div className="flex flex-row flex-wrap justify-center gap-1.5 rounded-xl border border-border/70 bg-muted/25 p-2 lg:flex-col">
              <Button
                type="button"
                size="xs"
                variant="secondary"
                disabled={checkedLeft.size === 0}
                onClick={handleAddChecked}
                className="justify-between gap-1"
              >
                <span>{t("Add ({count})", { count: checkedLeft.size })}</span>
                <ChevronRight className="size-3.5" />
              </Button>
              <Button
                type="button"
                size="xs"
                variant="outline"
                disabled={availableNodes.length === 0}
                onClick={handleAddAllFiltered}
                className="justify-between gap-1 border-status-info/50 text-status-info hover:bg-status-info/10"
              >
                <span>{t("Add all")}</span>
                <ChevronRight className="size-3.5" />
              </Button>
              <Button
                type="button"
                size="xs"
                variant="outline"
                disabled={selectedIds.length === 0}
                onClick={handleRemoveAll}
                className="justify-between gap-1 border-destructive/40 text-destructive hover:bg-destructive/10"
              >
                <ChevronLeft className="size-3.5" />
                <span>{t("Remove all")}</span>
              </Button>
              <Button
                type="button"
                size="xs"
                variant="secondary"
                disabled={checkedRight.size === 0}
                onClick={handleRemoveChecked}
                className="justify-between gap-1"
              >
                <ChevronLeft className="size-3.5" />
                <span>{t("Remove ({count})", { count: checkedRight.size })}</span>
              </Button>
            </div>

            {/* Right Green Pane: Selected Nodes */}
            <div className="flex h-72 flex-col overflow-hidden rounded-xl border border-status-success/50 bg-background">
              <div className="flex items-center justify-between gap-2 border-b border-border/70 bg-status-success/8 px-3 py-2">
                <label className="flex cursor-pointer items-center gap-2 text-xs font-semibold text-status-success">
                  <Checkbox
                    checked={allRightChecked}
                    onCheckedChange={(v) => toggleRightAll(Boolean(v))}
                  />
                  <span>{t("Selected nodes")}</span>
                </label>
                <Badge
                  variant="outline"
                  className="badge-success font-mono text-[11px]"
                >
                  {selectedIds.length}
                </Badge>
              </div>
              <div className="border-b border-border/60 p-2">
                <div className="relative">
                  <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
                  <Input
                    value={rightSearch}
                    onChange={(e) => setRightSearch(e.target.value)}
                    placeholder={t("Search selected nodes…")}
                    className="h-8 pl-8 text-xs"
                  />
                </div>
              </div>
              <div className="flex-1 space-y-1.5 overflow-y-auto p-2">
                {selectedNodes.length === 0 ? (
                  <p className="py-10 text-center text-xs text-muted-foreground">
                    {t("No nodes selected yet. Pick nodes from the left pane.")}
                  </p>
                ) : (
                  selectedNodes.map(({ id, node }) => {
                    const checked = checkedRight.has(id)
                    return (
                      <label
                        key={id}
                        className={cn(
                          "flex cursor-pointer items-start gap-2 rounded-lg border px-2.5 py-2 text-xs transition-colors",
                          checked
                            ? "border-status-success/60 bg-status-success/10"
                            : "border-border/70 bg-card hover:bg-muted/40",
                        )}
                      >
                        <Checkbox
                          checked={checked}
                          onCheckedChange={(v) => {
                            setCheckedRight((prev) => {
                              const next = new Set(prev)
                              if (v) next.add(id)
                              else next.delete(id)
                              return next
                            })
                          }}
                          className="mt-0.5"
                        />
                        <div className="min-w-0 flex-1">
                          <p className="truncate font-medium text-foreground">
                            {node ? nodeTitle(node) : id}
                          </p>
                          <p className="truncate text-[11px] text-muted-foreground">
                            {node ? `${nodeSourceName(node)} · ${node.protocol}` : t("Saved node ID")}
                          </p>
                        </div>
                      </label>
                    )
                  })
                )}
              </div>
            </div>
          </div>
        </div>
      ) : null}

      {/* Dynamic expression selector (Dynamic & Hybrid) */}
      {showDynamicSection ? (
        <div className="space-y-2 border-t border-border/60 pt-2.5">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="text-xs text-muted-foreground">{t("Quick filters")}:</span>
            {DYNAMIC_CHIPS.map((chip) => (
              <button
                key={chip.label}
                type="button"
                onClick={() => selectChip(chip.expr)}
                className="rounded-md border border-border bg-background px-2 py-0.5 text-[11px] text-muted-foreground transition-colors hover:border-primary/50 hover:text-foreground"
              >
                {t(chip.label)}
              </button>
            ))}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {tagOptions.length > 0 ? (
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button type="button" variant="outline" size="xs" className="h-7 gap-1 text-[11px]" aria-label={t("Select tags (multi-select)")}>
                    <Tag className="size-3" aria-hidden="true" />
                    {t("Select tags")}
                    {selectedTags.length > 0 ? ` (${selectedTags.length})` : ""}
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="start" className="max-h-80 w-72 overflow-y-auto">
                  {tagOptions
                    .filter((tag) => !isInternalSystemTag(`${tag.namespace}:${tag.value}`))
                    .slice(0, 500)
                    .map((tag) => {
                    const token = `${tag.namespace}:${tag.value}`
                    return (
                      <DropdownMenuCheckboxItem
                        key={token}
                        checked={selectedTags.includes(token)}
                        onSelect={(event) => {
                          event.preventDefault()
                          toggleTag(token)
                        }}
                        className="pl-7"
                      >
                        <span className="min-w-0 flex-1 truncate">{formatTagLabel(token)}</span>
                        <span className="shrink-0 font-mono text-[10px] text-muted-foreground">{tag.nodeCount}</span>
                      </DropdownMenuCheckboxItem>
                    )
                  })}
                </DropdownMenuContent>
              </DropdownMenu>
            ) : null}
            <span className="text-[11px] text-muted-foreground">{t("Latency ≤")}</span>
            <Input
              type="number"
              min={1}
              value={latencyCap}
              onChange={(event) => setLatencyCap(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === "Enter") {
                  event.preventDefault()
                  applyLatencyCap()
                }
              }}
              placeholder="150"
              className="h-7 w-20 text-[11px]"
              aria-label={t("Max latency (ms)")}
            />
            <span className="text-[11px] text-muted-foreground">ms</span>
            <Button type="button" size="xs" variant="outline" onClick={applyLatencyCap}>
              {t("Apply")}
            </Button>
          </div>
          <QueryExpressionField
            id={`${idPrefix}-expression`}
            label={
              mode === "hybrid"
                ? t("Additional dynamic query (optional)")
                : t("Dynamic query expression")
            }
            value={expression}
            onChange={() => {}}
            savedQueries={savedQueries}
            selectedSavedQueryId={savedQueryId}
            onSelectSavedQuery={(saved) => {
              savedPickRef.current = true
              onSavedQueryIdChange(saved ? saved.id : MANUAL_QUERY)
            }}
            hideEditor
            summary={
              <div className="mb-1 flex flex-wrap items-center gap-1.5 rounded-md border border-border/60 bg-muted/20 px-2 py-1.5 text-[11px]">
                <span className="text-muted-foreground">{t("Active conditions")}:</span>
                {baseExpression.trim() ? (
                  <span className="rounded-full border border-primary/30 bg-primary/10 px-2 py-0.5 text-primary">
                    {formatQueryExpression(baseExpression)}
                  </span>
                ) : null}
                {selectedTags.map((token) => (
                  <button
                    key={token}
                    type="button"
                    onClick={() => toggleTag(token)}
                    className="inline-flex items-center gap-1 rounded-full border border-border bg-background px-2 py-0.5 text-foreground hover:border-destructive/50 hover:text-destructive"
                  >
                    {formatTagLabel(token)}
                    <X className="size-3" aria-hidden="true" />
                  </button>
                ))}
                {latencyLimit ? (
                  <button
                    type="button"
                    onClick={removeLatency}
                    className="inline-flex items-center gap-1 rounded-full border border-border bg-background px-2 py-0.5 text-foreground hover:border-destructive/50 hover:text-destructive"
                  >
                    {t("Latency ≤ {ms} ms", { ms: latencyLimit })}
                    <X className="size-3" aria-hidden="true" />
                  </button>
                ) : null}
                {!baseExpression.trim() && selectedTags.length === 0 && !latencyLimit ? (
                  <span className="text-muted-foreground">{t("No filter conditions")}</span>
                ) : (
                  <button
                    type="button"
                    onClick={clearFilters}
                    className="ml-auto text-[11px] text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
                  >
                    {t("Clear")}
                  </button>
                )}
              </div>
            }
            hint={
              mode === "hybrid"
                ? t("Dynamic results are merged with your manually pinned nodes.")
                : t("Pick a saved query or enter a query expression.")
            }
          />
        </div>
      ) : null}
    </div>
  )
}
