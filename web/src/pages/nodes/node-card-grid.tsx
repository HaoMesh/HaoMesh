import { useEffect, useRef } from "react"
import { useVirtualizer } from "@tanstack/react-virtual"
import { AlertTriangle, MapPin, MoreHorizontal, ShieldCheck } from "lucide-react"

import { LatencyQualityBar } from "@/components/latency-sparkline"
import { TrustBadge } from "@/components/node-badges"
import { ProtocolTag } from "@/components/node-cells"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { IconTooltip } from "@/components/ui/icon-tooltip"
import { Skeleton } from "@/components/ui/skeleton"
import type { ProxyNode, SourceCategory } from "@/lib/api"
import { t } from "@/lib/i18n"
import {
  countryLabel,
  formatLatency,
  ipTypeLabel,
  isPastDate,
  sourceCategoryLabel,
} from "@/lib/node-format"
import { cn } from "@/lib/utils"
import { nodeSourceLabel, useMediaQuery } from "./node-query-helpers"

function nodeHasExpiredSource(node: ProxyNode) {
  return (node.sources ?? []).some((source) => {
    if (!source.active || !source.expiresAt) return false
    return isPastDate(source.expiresAt)
  })
}

function unlockCountLabel(node: ProxyNode) {
  if (node.inspectionGranted == null && node.inspectionTotal == null) return "—"
  return `${node.inspectionGranted ?? 0}/${node.inspectionTotal ?? "?"}`
}

function locationLabel(node: ProxyNode) {
  const country = countryLabel(node.country)
  const city = node.city?.trim() ?? ""
  if (country && city) return `${country} · ${city}`
  return country || city || "—"
}

function sourceCategoryChipClass(category: SourceCategory) {
  return category === "paid_subscription"
    ? "border-primary/30 bg-primary/10 text-primary"
    : "border-border bg-muted/60 text-muted-foreground"
}

export function NodeCardGrid({
  nodes,
  selected,
  inspectedId,
  inspectorOpen = false,
  revealIndex,
  onToggleSelected,
  onOpen,
  onProbe,
  onTag,
  onToggleEnabled,
  onNearEnd,
  ariaLabel,
  embedded = false,
}: {
  nodes: ProxyNode[]
  selected: Set<string>
  inspectedId?: string | null
  inspectorOpen?: boolean
  revealIndex: number | null
  onToggleSelected: (id: string, checked: boolean) => void
  onOpen: (node: ProxyNode, index: number) => void
  onProbe: (node: ProxyNode) => void
  onTag: (node: ProxyNode) => void
  onToggleEnabled: (node: ProxyNode) => void
  onNearEnd: () => void
  ariaLabel?: string
  /** Grouped mode stacks one grid per group, so it uses a shorter viewport. */
  embedded?: boolean
}) {
  const parentRef = useRef<HTMLDivElement>(null)
  const wide = useMediaQuery("(min-width: 1024px)")
  const medium = useMediaQuery("(min-width: 640px)")
  const columns = wide && !inspectorOpen ? 3 : medium ? 2 : 1
  const rowCount = Math.ceil(nodes.length / columns)
  // oxlint-disable-next-line react/incompatible-library -- @tanstack/react-virtual is intentionally used for virtualized grids
  const virtualizer = useVirtualizer({
    count: rowCount,
    getScrollElement: () => parentRef.current,
    estimateSize: () => 220,
    overscan: 6,
  })

  useEffect(() => {
    if (revealIndex === null) return
    virtualizer.scrollToIndex(Math.floor(revealIndex / columns), {
      align: "center",
    })
  }, [revealIndex, columns, virtualizer])
  return (
    <div
      ref={parentRef}
      className={cn(
        "p-2",
        embedded
          ? // Grouped cards flow with the page: the old 60dvh inner viewport
            // showed only ~3 cards at 375px. The Load more button still pages.
            "overflow-visible"
          : "h-[calc(100dvh-320px)] min-h-[420px] overflow-auto",
      )}
      role="list"
      aria-label={ariaLabel ?? t("Node cards")}
      onScroll={(event) => {
        const element = event.currentTarget
        if (element.scrollHeight - element.scrollTop - element.clientHeight < 600) {
          onNearEnd()
        }
      }}
    >
      <div className="relative" style={{ height: `${virtualizer.getTotalSize()}px` }}>
        {virtualizer.getVirtualItems().map((virtualItem) => {
          const startIndex = virtualItem.index * columns
          const rowNodes = nodes.slice(startIndex, startIndex + columns)
          return (
            <div
              key={virtualItem.key}
              className={cn(
                "absolute top-0 left-0 grid w-full gap-2",
                columns === 3 ? "grid-cols-3" : columns === 2 ? "grid-cols-2" : "grid-cols-1",
              )}
              style={{
                height: `${virtualItem.size - 8}px`,
                transform: `translateY(${virtualItem.start}px)`,
              }}
            >
              {rowNodes.map((node, offset) => {
                const index = startIndex + offset
                const probeLabel =
                  node.lastProbeOk === true
                    ? t("Probe OK")
                    : node.lastProbeOk === false
                      ? t("Probe failed")
                      : t("Not probed")
                const probeDot =
                  node.lastProbeOk === true
                    ? "bg-status-success"
                    : node.lastProbeOk === false
                      ? "bg-status-danger"
                      : "bg-muted-foreground/50"
                const source = node.primarySource
                return (
                  <article
                    key={node.id}
                    role="listitem"
                    data-node-index={index}
                    data-node-id={node.id}
                    onClick={() => onOpen(node, index)}
                    className={cn(
                      "h-full min-w-0 cursor-pointer overflow-hidden rounded-lg border bg-card p-3 transition-colors hover:bg-muted/40",
                      inspectedId === node.id
                        ? "border-primary/60 bg-primary/5 ring-1 ring-primary/20"
                        : "border-border",
                    )}
                  >
                    <div className="flex items-start gap-2">
                      <div
                        className="pt-0.5"
                        onClick={(event) => event.stopPropagation()}
                        onKeyDown={(event) => event.stopPropagation()}
                      >
                        <Checkbox
                          checked={selected.has(node.id)}
                          onCheckedChange={(checked) => onToggleSelected(node.id, checked === true)}
                          aria-label={t("Select {name}", {
                            name:
                              node.note?.trim() ||
                              node.alias?.trim() ||
                              node.sourceName?.trim() ||
                              node.displayName?.trim() ||
                              node.id,
                          })}
                        />
                      </div>
                      <div className="min-w-0 flex-1">
                        <button
                          type="button"
                          data-node-open
                          onClick={(event) => {
                            event.stopPropagation()
                            onOpen(node, index)
                          }}
                          className="block w-full truncate text-left text-sm font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                          title={
                            node.note?.trim() ||
                            node.alias?.trim() ||
                            node.sourceName?.trim() ||
                            node.displayName?.trim() ||
                            node.id
                          }
                        >
                          {node.note?.trim() ||
                            node.alias?.trim() ||
                            node.sourceName?.trim() ||
                            node.displayName?.trim() ||
                            t("Unnamed node")}
                        </button>
                        <p
                          className={cn("mt-0.5 truncate text-xs text-muted-foreground")}
                          title={
                            node.note?.trim()
                              ? node.alias?.trim() ||
                                node.sourceName?.trim() ||
                                nodeSourceLabel(node)
                              : nodeSourceLabel(node)
                          }
                        >
                          {node.note?.trim()
                            ? node.alias?.trim() ||
                              node.sourceName?.trim() ||
                              nodeSourceLabel(node)
                            : nodeSourceLabel(node)}
                        </p>
                      </div>
                      <DropdownMenu>
                        <IconTooltip label={t("More actions")}>
                          <DropdownMenuTrigger asChild>
                            <Button
                              variant="ghost"
                              size="icon-xs"
                              className="-mt-1 shrink-0"
                              onClick={(event) => event.stopPropagation()}
                              aria-label={t("More actions")}
                            >
                              <MoreHorizontal className="size-3.5" />
                            </Button>
                          </DropdownMenuTrigger>
                        </IconTooltip>
                        <DropdownMenuContent align="end">
                          <DropdownMenuItem onSelect={() => onOpen(node, index)}>
                            {t("View details")}
                          </DropdownMenuItem>
                          <DropdownMenuItem onSelect={() => onProbe(node)}>
                            {t("Probe history")}
                          </DropdownMenuItem>
                          <DropdownMenuItem onSelect={() => onTag(node)}>
                            {t("Tag node")}
                          </DropdownMenuItem>
                          <DropdownMenuItem
                            onSelect={() => onToggleEnabled(node)}
                          >
                            {node.enabled ? t("Disable node") : t("Enable node")}
                          </DropdownMenuItem>
                        </DropdownMenuContent>
                      </DropdownMenu>
                    </div>

                    <div className="mt-2 flex flex-wrap items-center gap-1.5">
                      <ProtocolTag protocol={node.protocol} />
                      <TrustBadge value={node.trustClass} />
                      {node.ipType ? (
                        <span
                          className={cn(
                            "inline-flex shrink-0 items-center rounded-full border px-1.5 leading-4",
                            node.ipType === "residential"
                              ? "badge-success"
                              : node.ipType === "mobile"
                                ? "badge-info"
                                : "badge-warning",
                          )}
                          title={t("IP type")}
                        >
                          {ipTypeLabel(node.ipType)}
                        </span>
                      ) : null}
                      <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">
                        <span className={cn("size-1.5 shrink-0 rounded-full", probeDot)} aria-hidden="true" />
                        {probeLabel}
                      </span>
                    </div>

                    <p className="mt-2 flex min-w-0 items-center gap-1.5 text-xs">
                      <span className="shrink-0 text-muted-foreground">{t("Exit IP")}</span>
                      <span className="truncate font-mono">{node.exitIp || "—"}</span>
                    </p>
                    <p className="mt-1 flex min-w-0 items-center gap-1.5 text-xs">
                      <MapPin className="size-3 shrink-0 text-muted-foreground" aria-hidden="true" />
                      <span className="truncate" title={locationLabel(node)}>{locationLabel(node)}</span>
                    </p>
                    <p className="mt-1 flex min-w-0 items-center gap-1.5 text-xs">
                      <span className="shrink-0 text-muted-foreground">{t("Source")}</span>
                      {source ? (
                        <>
                          <span className="min-w-0 truncate" title={source.name}>{source.name}</span>
                          <span
                            className={cn(
                              "inline-flex shrink-0 items-center rounded-full border px-1.5 leading-4",
                              sourceCategoryChipClass(source.category),
                            )}
                          >
                            {sourceCategoryLabel(source.category)}
                          </span>
                        </>
                      ) : (
                        <span className="text-muted-foreground">—</span>
                      )}
                      {nodeHasExpiredSource(node) ? (
                        <span className="badge-warning inline-flex shrink-0 items-center gap-0.5 rounded-full border px-1.5 leading-4">
                          <AlertTriangle className="size-2.5" aria-hidden="true" />
                          {t("Expired")}
                        </span>
                      ) : null}
                    </p>

                    <div className="mt-2 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs">
                      <span className="whitespace-nowrap">
                        <span className="text-muted-foreground">{t("Latency")}</span>{" "}
                        <span className="font-mono tabular-nums">{formatLatency(node.latencyMs)}</span>
                      </span>
                      <span className="text-border" aria-hidden="true">·</span>
                      <span className="whitespace-nowrap">
                        <span className="text-muted-foreground">{t("Unlock")}</span>{" "}
                        <span className="font-mono tabular-nums">{unlockCountLabel(node)}</span>
                      </span>
                      <span className="text-border" aria-hidden="true">·</span>
                      <span className="whitespace-nowrap">
                        <span className="text-muted-foreground">{t("Score")}</span>{" "}
                        <span className="font-mono tabular-nums">{node.score.toFixed(1)}</span>
                      </span>
                    </div>
                    <LatencyQualityBar
                      latencyMs={node.latencyMs}
                      lastProbeOk={node.lastProbeOk}
                      className="mt-2"
                    />
                  </article>
                )
              })}
            </div>
          )
        })}
      </div>
    </div>
  )
}

export type NodeEmptyKind = "catalog" | "filters" | "query"

export function NodeEmptyState({
  kind,
  onAction,
}: {
  kind: NodeEmptyKind
  onAction: () => void
}) {
  const meta =
    kind === "catalog"
      ? {
          title: t("No nodes in the catalog yet"),
          description: t("Import a subscription or add a source to start collecting nodes."),
          action: t("Go to sources"),
        }
      : kind === "filters"
        ? {
            title: t("No nodes match these filters"),
            description: t("The loaded nodes are hidden by the current filters."),
            action: t("Clear filters"),
          }
        : {
            title: t("No nodes match this query"),
            description: t("Try a different query or clear it to see the catalog."),
            action: t("Clear query"),
          }
  return (
    <div
      data-node-empty-state
      tabIndex={-1}
      className="flex h-[420px] flex-col items-center justify-center gap-3 px-6 text-center outline-none"
    >
      <div className="flex size-12 items-center justify-center rounded-full bg-muted">
        <ShieldCheck className="size-6 text-muted-foreground" aria-hidden="true" />
      </div>
      <div>
        <p className="font-medium">{meta.title}</p>
        <p className="mt-1 text-sm text-muted-foreground">{meta.description}</p>
      </div>
      {kind === "catalog" ? (
        <Button variant="outline" asChild>
          <a href="#sources">{meta.action}</a>
        </Button>
      ) : (
        <Button variant="outline" onClick={onAction} data-node-empty-action>
          {meta.action}
        </Button>
      )}
    </div>
  )
}

export function NodeCardSkeletons() {
  return (
    <div className="grid gap-2 p-2 sm:grid-cols-2 lg:grid-cols-3" aria-busy="true">
      <span role="status" className="sr-only">{t("Loading nodes")}</span>
      {Array.from({ length: 6 }).map((_, index) => (
        <Skeleton key={index} className="h-44 w-full" />
      ))}
    </div>
  )
}
