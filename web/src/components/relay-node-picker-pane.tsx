import { useMemo, useState } from "react"
import { Check, CheckSquare, Search, X, Zap } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import type { ProxyNode } from "@/lib/api"
import { isoToFlag } from "@/lib/geo-regions"
import { t } from "@/lib/i18n"
import { nodePrimaryLabel } from "@/lib/node-format"
import { cn } from "@/lib/utils"

function hasTag(node: ProxyNode, key: string): boolean {
  if (node.tags?.includes(key)) {
    return true
  }
  return node.tagDetails?.some((detail) => detail.key === key) ?? false
}

export interface RelayNodePickerPaneProps {
  side: "relay" | "landing"
  title: string
  subtitle: string
  nodes: ProxyNode[]
  loading: boolean
  selectedIds: string[]
  disabledIds?: string[]
  disabledReason?: string
  searchPlaceholder: string
  onlyTaggedLabel: string
  roleTagKey: "role:relay" | "role:landing"
  roleBadgeLabel: string
  onToggleNode: (nodeId: string, checked: boolean) => void
  onSelectMany: (nodeIds: string[]) => void
  onClear: () => void
  onPickFastest?: (count: number) => void
  onPickByTag: (tag: string) => void
  tagPresets: Array<{ tag: string; label: string; title?: string }>
}

export function RelayNodePickerPane({
  side,
  title,
  subtitle,
  nodes,
  loading,
  selectedIds,
  disabledIds,
  disabledReason,
  searchPlaceholder,
  onlyTaggedLabel,
  roleTagKey,
  roleBadgeLabel,
  onToggleNode,
  onSelectMany,
  onClear,
  onPickFastest,
  onPickByTag,
  tagPresets,
}: RelayNodePickerPaneProps) {
  const [query, setQuery] = useState("")
  const [activeCountry, setActiveCountry] = useState<string | null>(null)
  const [onlyTagged, setOnlyTagged] = useState(false)
  const [onlySelected, setOnlySelected] = useState(false)

  const selectedSet = useMemo(() => new Set(selectedIds), [selectedIds])
  const disabledSet = useMemo(() => new Set(disabledIds ?? []), [disabledIds])

  const nodeById = useMemo(() => {
    const map = new Map<string, ProxyNode>()
    for (const node of nodes) {
      map.set(node.id, node)
    }
    return map
  }, [nodes])

  const selectedNodes = useMemo(() => {
    const result: ProxyNode[] = []
    for (const id of selectedIds) {
      const node = nodeById.get(id)
      if (node) {
        result.push(node)
      }
    }
    return result
  }, [selectedIds, nodeById])

  const countryStats = useMemo(() => {
    const counts = new Map<string, number>()
    for (const node of nodes) {
      const code = (node.country ?? "").toUpperCase()
      if (!code) {
        continue
      }
      counts.set(code, (counts.get(code) ?? 0) + 1)
    }
    return Array.from(counts.entries())
      .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
      .slice(0, 8)
  }, [nodes])

  const visibleNodes = useMemo(() => {
    const needle = query.trim().toLowerCase()
    return nodes.filter((node) => {
      if (onlyTagged && !hasTag(node, roleTagKey)) {
        return false
      }
      if (onlySelected && !selectedSet.has(node.id)) {
        return false
      }
      if (activeCountry && (node.country ?? "").toUpperCase() !== activeCountry) {
        return false
      }
      if (!needle) {
        return true
      }
      const haystack = [
        nodePrimaryLabel(node),
        node.displayName,
        node.alias ?? "",
        node.country ?? "",
        node.protocol,
        node.primarySource?.name ?? "",
        node.sourceName ?? "",
        ...(node.tags ?? []),
        ...(node.tagDetails ?? []).map((detail) => detail.key),
      ]
        .join(" ")
        .toLowerCase()
      return haystack.includes(needle)
    })
  }, [nodes, query, onlyTagged, onlySelected, activeCountry, selectedSet, roleTagKey])

  const selectableFilteredIds = useMemo(
    () =>
      visibleNodes
        .filter((node) => !selectedSet.has(node.id) && !disabledSet.has(node.id))
        .map((node) => node.id),
    [visibleNodes, selectedSet, disabledSet],
  )

  return (
    <section
      data-side={side}
      className="flex min-w-0 flex-col gap-2.5 rounded-lg border border-border/80 bg-background/80 p-3 text-card-foreground"
    >
      <header className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <h3 className="text-xs font-semibold text-foreground">{title}</h3>
          <p className="text-[11px] text-muted-foreground">{subtitle}</p>
        </div>
        <span className="shrink-0 font-mono text-[11px] tabular-nums text-muted-foreground">
          {selectedIds.length} / {nodes.length}
        </span>
      </header>

      {selectedNodes.length > 0 && (
        <div className="rounded-md border border-hairline bg-sunken/60 px-2 py-1.5">
          <div className="mb-1 flex items-center justify-between text-[11px] font-medium text-primary">
            <span>{t("Selected: {count}", { count: selectedNodes.length })}</span>
          </div>
          <div className="flex max-h-20 flex-wrap gap-1 overflow-y-auto">
            {selectedNodes.map((node) => (
              <span
                key={node.id}
                className="inline-flex items-center gap-1 rounded-full border border-border bg-background px-2 py-0.5 text-[11px]"
              >
                {node.country ? (
                  <span aria-hidden="true">{isoToFlag(node.country.toUpperCase())}</span>
                ) : null}
                <span className="max-w-[10rem] truncate">{nodePrimaryLabel(node)}</span>
                {typeof node.latencyMs === "number" && node.latencyMs > 0 ? (
                  <span className="font-mono text-[10px] tabular-nums text-status-success">
                    {node.latencyMs}ms
                  </span>
                ) : null}
                <button
                  type="button"
                  onClick={() => onToggleNode(node.id, false)}
                  className="rounded-full p-0.5 text-muted-foreground transition hover:bg-muted hover:text-foreground"
                  aria-label={t("Remove")}
                >
                  <X className="size-3" />
                </button>
              </span>
            ))}
          </div>
        </div>
      )}

      {countryStats.length > 0 && (
        <div className="flex flex-wrap gap-1">
          <button
            type="button"
            aria-pressed={activeCountry === null}
            onClick={() => setActiveCountry(null)}
            className={cn(
              "rounded-full border px-2 py-0.5 text-[11px] transition",
              activeCountry === null
                ? "border-primary bg-primary text-primary-foreground"
                : "border-input bg-background text-muted-foreground hover:bg-muted hover:text-foreground",
            )}
          >
            {t("All regions")}
          </button>
          {countryStats.map(([code, count]) => (
            <button
              key={code}
              type="button"
              aria-pressed={activeCountry === code}
              onClick={() => setActiveCountry((prev) => (prev === code ? null : code))}
              className={cn(
                "inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] transition",
                activeCountry === code
                  ? "border-primary bg-primary text-primary-foreground"
                  : "border-input bg-background text-muted-foreground hover:bg-muted hover:text-foreground",
              )}
            >
              <span aria-hidden="true">{isoToFlag(code)}</span>
              <span>{code}</span>
              <span className="font-mono tabular-nums opacity-75">{count}</span>
            </button>
          ))}
        </div>
      )}

      <div className="flex flex-col gap-1.5">
        <div className="relative">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder={searchPlaceholder}
            className="h-7.5 pl-8 pr-7 text-xs"
            aria-label={searchPlaceholder}
          />
          {query && (
            <button
              type="button"
              onClick={() => setQuery("")}
              className="absolute right-1.5 top-1/2 -translate-y-1/2 rounded p-0.5 text-muted-foreground transition hover:bg-muted hover:text-foreground"
              aria-label={t("Clear search")}
            >
              <X className="size-3.5" />
            </button>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1">
          <Button
            type="button"
            variant="secondary"
            size="xs"
            disabled={selectableFilteredIds.length === 0}
            onClick={() => onSelectMany(selectableFilteredIds)}
            className="h-7 gap-1 text-[11px]"
          >
            <CheckSquare className="size-3" />
            {t("Select filtered ({count})", { count: selectableFilteredIds.length })}
          </Button>
          <Button
            type="button"
            variant={onlySelected ? "default" : "outline"}
            size="xs"
            aria-pressed={onlySelected}
            disabled={selectedIds.length === 0 && !onlySelected}
            onClick={() => setOnlySelected((value) => !value)}
            className="h-7 text-[11px]"
          >
            {t("Selected only")}
          </Button>
          {onPickFastest && (
            <>
              <Button
                type="button"
                variant="outline"
                size="xs"
                onClick={() => onPickFastest(5)}
                className="h-7 gap-1 text-[11px]"
              >
                <Zap className="size-3 text-status-warning" />
                {t("Pick fastest 5")}
              </Button>
              <Button
                type="button"
                variant="outline"
                size="xs"
                onClick={() => onPickFastest(10)}
                className="h-7 gap-1 text-[11px]"
              >
                <Zap className="size-3 text-status-warning" />
                {t("Pick fastest 10")}
              </Button>
            </>
          )}
          <Button
            type="button"
            variant={onlyTagged ? "default" : "outline"}
            size="xs"
            aria-pressed={onlyTagged}
            onClick={() => setOnlyTagged((value) => !value)}
            className="h-7 gap-1 text-[11px]"
          >
            <Check className="size-3" />
            {onlyTaggedLabel}
          </Button>
          {tagPresets.map((preset) => (
            <Button
              key={preset.tag}
              type="button"
              variant="outline"
              size="xs"
              title={preset.title}
              onClick={() => onPickByTag(preset.tag)}
              className="h-7 text-[11px]"
            >
              {preset.label}
            </Button>
          ))}
          {selectedIds.length > 0 && (
            <Button
              type="button"
              variant="ghost"
              size="xs"
              onClick={onClear}
              className="h-7 gap-1 text-[11px] text-muted-foreground"
            >
              <X className="size-3" />
              {t("Clear")}
            </Button>
          )}
        </div>
      </div>

      <div className="h-72 overflow-y-auto rounded-md border border-border/80 bg-background">
        {loading ? (
          <div className="flex h-full items-center justify-center text-xs text-muted-foreground">
            {t("Loading nodes…")}
          </div>
        ) : visibleNodes.length === 0 ? (
          <div className="flex h-full items-center justify-center px-3 text-center text-xs text-muted-foreground">
            {t("No nodes match these filters")}
          </div>
        ) : (
          <ul className="divide-y divide-border/60">
            {visibleNodes.map((node) => {
              const selected = selectedSet.has(node.id)
              const disabled = disabledSet.has(node.id) && !selected
              const capability = hasTag(node, roleTagKey)
              const sourceName = node.primarySource?.name ?? node.sourceName
              return (
                <li key={node.id}>
                  <label
                    className={cn(
                      "block px-2.5 py-1.5 transition-colors",
                      disabled
                        ? "cursor-not-allowed opacity-45"
                        : selected
                          ? side === "relay"
                            ? "cursor-pointer bg-primary/8"
                            : "cursor-pointer bg-status-success/8"
                          : "cursor-pointer hover:bg-muted/50",
                    )}
                  >
                    <div className="flex items-center gap-2">
                      <Checkbox
                        checked={selected}
                        disabled={disabled}
                        onCheckedChange={(value) => onToggleNode(node.id, value === true)}
                        aria-label={nodePrimaryLabel(node)}
                      />
                      <span className="min-w-0 flex-1 truncate text-xs font-medium text-foreground">
                        {nodePrimaryLabel(node)}
                      </span>
                      {typeof node.latencyMs === "number" && node.latencyMs > 0 ? (
                        <span className="shrink-0 font-mono text-[11px] tabular-nums text-status-success">
                          {node.latencyMs}ms
                        </span>
                      ) : null}
                    </div>
                    <div className="ml-6 mt-0.5 flex flex-wrap items-center gap-1.5 text-[10px] text-muted-foreground">
                      <span className="rounded border border-border/70 bg-muted/60 px-1.5 py-0.5 font-mono uppercase">
                        {node.protocol}
                      </span>
                      {node.country ? (
                        <span className="whitespace-nowrap font-mono">
                          {isoToFlag(node.country.toUpperCase())} {node.country.toUpperCase()}
                        </span>
                      ) : null}
                      {sourceName ? (
                        <span className="max-w-[10rem] truncate">{sourceName}</span>
                      ) : null}
                      {capability ? (
                        <span
                          className={cn(
                            "whitespace-nowrap rounded px-1.5 py-0.5 font-medium",
                            side === "relay"
                              ? "bg-status-info/15 text-status-info"
                              : "bg-status-success/15 text-status-success",
                          )}
                        >
                          ★ {roleBadgeLabel}
                        </span>
                      ) : null}
                      {disabled && disabledReason ? (
                        <span className="whitespace-nowrap rounded bg-status-warning/15 px-1.5 py-0.5 text-status-warning">
                          {disabledReason}
                        </span>
                      ) : null}
                    </div>
                  </label>
                </li>
              )
            })}
          </ul>
        )}
      </div>

      <div className="flex items-center justify-between text-[11px] tabular-nums text-muted-foreground">
        <span>
          {visibleNodes.length} / {nodes.length}
        </span>
      </div>
    </section>
  )
}
