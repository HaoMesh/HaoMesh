import { useEffect, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from "react"
import { Loader2, Tag } from "lucide-react"

import { TagSuggestInput } from "@/components/tag-suggest-input"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Skeleton } from "@/components/ui/skeleton"
import {
  bulkTagNodes,
  listNodeProbes,
  tagNode,
  type ProbeResult,
  type ProxyNode,
} from "@/lib/api"
import { t } from "@/lib/i18n"
import { formatDate, formatLatency, formatSpeed } from "@/lib/node-format"
import { cn } from "@/lib/utils"

const PROBE_HEARTBEAT_SLOTS = 30

const probeHeartbeatSummary = (
  ok: number,
  failed: number,
  missing: number,
): string => {
  if (missing > 0) {
    return t("{total} checks, {ok} OK, {failed} failed, {missing} no data", {
      total: PROBE_HEARTBEAT_SLOTS,
      ok,
      failed,
      missing,
    })
  }
  return t("{total} checks, {ok} OK, {failed} failed", {
    total: PROBE_HEARTBEAT_SLOTS,
    ok,
    failed,
  })
}

/**
 * Compact 30-slot history strip for the detail Probes tab. Slots run oldest to
 * newest, left to right; missing observations are grey placeholders. The strip
 * is a roving-tabindex group: ArrowLeft/ArrowRight move between observations
 * and Enter selects the matching table row.
 */
function ProbeHeartbeat({
  probes,
  selectedId,
  onSelect,
}: {
  probes: ProbeResult[]
  selectedId: number | null
  onSelect: (probe: ProbeResult) => void
}) {
  // The API returns newest first; reverse before laying out the bar.
  const ordered = useMemo(
    () => [...probes].reverse().slice(-PROBE_HEARTBEAT_SLOTS),
    [probes],
  )
  const missing = Math.max(0, PROBE_HEARTBEAT_SLOTS - ordered.length)
  const slots = useMemo<Array<ProbeResult | null>>(
    () => [
      ...Array.from({ length: missing }, () => null),
      ...ordered,
    ],
    [missing, ordered],
  )
  const okCount = ordered.filter((probe) => probe.ok).length
  const failedCount = ordered.length - okCount
  const summary = probeHeartbeatSummary(okCount, failedCount, missing)
  const firstProbeIndex = slots.findIndex((probe) => probe !== null)
  const lastProbeIndex = slots.reduce(
    (last, probe, index) => (probe ? index : last),
    -1,
  )

  const [activeIndex, setActiveIndex] = useState<number | null>(null)
  const buttonsRef = useRef(new Map<number, HTMLButtonElement>())

  const probeLabel = (probe: ProbeResult) => {
    const result = probe.ok ? t("OK") : t("Failed")
    const latency = formatLatency(probe.latencyMs)
    return probe.errorCode
      ? t("Probe at {time}: {result}, {latency}, error {code}", {
          time: formatDate(probe.probedAt),
          result,
          latency,
          code: probe.errorCode,
        })
      : t("Probe at {time}: {result}, {latency}", {
          time: formatDate(probe.probedAt),
          result,
          latency,
        })
  }

  const focusSlot = (index: number) => {
    const button = buttonsRef.current.get(index)
    if (!button) return
    setActiveIndex(index)
    // Focus first, then bring the slot into view. preventScroll avoids the
    // page/dialog jumping vertically; scrollIntoView handles the horizontal
    // strip on narrow viewports.
    button.focus({ preventScroll: true })
    button.scrollIntoView({ block: "nearest", inline: "nearest" })
  }

  const handleKeyDown = (
    event: ReactKeyboardEvent<HTMLButtonElement>,
    index: number,
  ) => {
    if (event.key === "Home") {
      event.preventDefault()
      focusSlot(firstProbeIndex)
      return
    }
    if (event.key === "End") {
      event.preventDefault()
      focusSlot(lastProbeIndex)
      return
    }
    if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return
    event.preventDefault()
    const direction = event.key === "ArrowRight" ? 1 : -1
    for (
      let next = index + direction;
      next >= 0 && next < slots.length;
      next += direction
    ) {
      if (slots[next]) {
        focusSlot(next)
        return
      }
    }
  }

  const resolvedActiveIndex =
    activeIndex !== null && slots[activeIndex] ? activeIndex : lastProbeIndex
  const activeProbe =
    resolvedActiveIndex >= 0 ? slots[resolvedActiveIndex] : null
  const focusIndex = resolvedActiveIndex

  return (
    <div className="space-y-2 rounded-md border border-border/60 bg-muted/20 p-2.5">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <p className="text-xs font-medium">{t("Recent checks")}</p>
        <p className="text-[11px] text-muted-foreground tabular-nums">{summary}</p>
      </div>
      <div
        role="group"
        tabIndex={0}
        aria-label={summary}
        className="flex gap-1 overflow-x-auto rounded-sm outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-1"
      >
        {slots.map((probe, index) =>
          probe ? (
            <button
              key={probe.id}
              ref={(element) => {
                if (element) {
                  buttonsRef.current.set(index, element)
                } else {
                  buttonsRef.current.delete(index)
                }
              }}
              type="button"
              tabIndex={index === focusIndex ? 0 : -1}
              aria-label={probeLabel(probe)}
              aria-pressed={probe.id === selectedId}
              title={probeLabel(probe)}
              onFocus={() => setActiveIndex(index)}
              onMouseEnter={() => setActiveIndex(index)}
              onClick={() => onSelect(probe)}
              onKeyDown={(event) => handleKeyDown(event, index)}
              className={cn(
                "size-6 shrink-0 rounded-[3px] outline-none transition-[box-shadow,opacity] focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-1",
                probe.ok ? "bg-status-success" : "bg-status-danger",
                probe.id === selectedId &&
                  "ring-2 ring-ring ring-offset-1 ring-offset-background",
              )}
            />
          ) : (
            <span
              key={`missing-${index}`}
              aria-hidden="true"
              title={t("No data")}
              className="size-6 shrink-0 rounded-[3px] bg-muted ring-1 ring-inset ring-border/60"
            />
          ),
        )}
      </div>
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-[11px] text-muted-foreground">
        <div className="flex flex-wrap items-center gap-3">
          <span className="flex items-center gap-1">
            <span className="size-2 rounded-[2px] bg-status-success" aria-hidden="true" />
            {t("OK")}
          </span>
          <span className="flex items-center gap-1">
            <span className="size-2 rounded-[2px] bg-status-danger" aria-hidden="true" />
            {t("Failed")}
          </span>
          <span className="flex items-center gap-1">
            <span className="size-2 rounded-[2px] bg-muted ring-1 ring-inset ring-border/60" aria-hidden="true" />
            {t("No data")}
          </span>
        </div>
        <p className="min-w-0 truncate">
          {activeProbe ? (
            <>
              <span className={activeProbe.ok ? "text-status-success" : "text-status-danger"}>
                {activeProbe.ok ? t("OK") : t("Failed")}
              </span>
              {" · "}
              {formatDate(activeProbe.probedAt)}
              {" · "}
              {formatLatency(activeProbe.latencyMs)}
              {activeProbe.errorCode ? ` · ${activeProbe.errorCode}` : ""}
            </>
          ) : (
            t("No data")
          )}
        </p>
      </div>
    </div>
  )
}

function summarizeProbeHistory(probes: ProbeResult[]) {
  const total = probes.length
  const okCount = probes.filter((probe) => probe.ok).length
  const failedCount = total - okCount
  const successRate = total > 0 ? Math.round((okCount / total) * 100) : 0
  const latencies = probes
    .map((probe) => probe.latencyMs)
    .filter((value): value is number => typeof value === "number" && Number.isFinite(value))
    .sort((a, b) => a - b)
  const p50LatencyMs =
    latencies.length > 0 ? latencies[Math.floor((latencies.length - 1) / 2)] : null
  const p95LatencyMs =
    latencies.length > 0
      ? latencies[Math.min(latencies.length - 1, Math.ceil(latencies.length * 0.95) - 1)]
      : null
  const peakThroughputBps = probes.reduce<number | null>((best, probe) => {
    const val = probe.throughputBps
    if (typeof val !== "number" || !Number.isFinite(val) || val <= 0) return best
    return best == null || val > best ? val : best
  }, null)
  return {
    total,
    okCount,
    failedCount,
    successRate,
    p50LatencyMs,
    p95LatencyMs,
    peakThroughputBps,
  }
}

function ProbeHistoryPanel({ node }: { node: ProxyNode }) {
  const [probes, setProbes] = useState<ProbeResult[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [selectedProbeId, setSelectedProbeId] = useState<number | null>(null)
  const [resultFilter, setResultFilter] = useState<"all" | "ok" | "failed">("all")
  const rowRefs = useRef(new Map<number, HTMLDivElement>())

  useEffect(() => {
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setLoading(true)
      setError(null)
      listNodeProbes(node.id, 30)
        .then((data) => {
          if (active) setProbes(data.probes ?? [])
        })
        .catch((err: unknown) => {
          if (active) setError(err instanceof Error ? err.message : t("Failed to load probe history"))
        })
        .finally(() => {
          if (active) setLoading(false)
        })
    })
    return () => {
      active = false
    }
  }, [node.id])

  const stats = useMemo(() => summarizeProbeHistory(probes), [probes])
  const visibleProbes = useMemo(() => {
    if (resultFilter === "all") return probes
    const wantOk = resultFilter === "ok"
    return probes.filter((probe) => probe.ok === wantOk)
  }, [probes, resultFilter])

  if (loading) {
    return (
      <div className="space-y-2" aria-busy="true">
        <span role="status" className="sr-only">
          {t("Loading probe history")}
        </span>
        {Array.from({ length: 5 }).map((_, index) => (
          <Skeleton key={index} className="h-10 w-full" />
        ))}
      </div>
    )
  }
  if (error) {
    return (
      <p role="alert" className="p-4 text-sm text-destructive">
        {error}
      </p>
    )
  }
  if (probes.length === 0) {
    return <p className="py-10 text-center text-sm text-muted-foreground">{t("No probe results for this node yet.")}</p>
  }

  const selectProbe = (probe: ProbeResult) => {
    setSelectedProbeId(probe.id)
    window.requestAnimationFrame(() => {
      rowRefs.current.get(probe.id)?.scrollIntoView({ block: "nearest" })
    })
  }

  return (
    <div className="space-y-3">
      <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
        {[
          {
            label: t("Success rate"),
            value: `${stats.successRate}% (${stats.okCount}/${stats.total})`,
          },
          {
            label: t("Median latency"),
            value: stats.p50LatencyMs != null ? `${stats.p50LatencyMs} ms` : "—",
          },
          {
            label: t("P95 latency"),
            value: stats.p95LatencyMs != null ? `${stats.p95LatencyMs} ms` : "—",
          },
          {
            label: t("Peak throughput"),
            value: stats.peakThroughputBps != null ? formatSpeed(stats.peakThroughputBps) : "—",
          },
        ].map((metric) => (
          <div
            key={metric.label}
            className="rounded-md border border-border bg-muted/20 px-2.5 py-2"
          >
            <p className="text-[11px] text-muted-foreground">{metric.label}</p>
            <p className="mt-0.5 font-mono text-xs font-semibold tabular-nums text-foreground">
              {metric.value}
            </p>
          </div>
        ))}
      </div>
      <ProbeHeartbeat
        key={node.id}
        probes={probes}
        selectedId={selectedProbeId}
        onSelect={selectProbe}
      />
      <div className="flex flex-wrap items-center gap-1.5">
        {(
          [
            { key: "all", label: t("All"), count: stats.total },
            { key: "ok", label: t("OK"), count: stats.okCount },
            { key: "failed", label: t("Failed"), count: stats.failedCount },
          ] as const
        ).map((item) => {
          const active = resultFilter === item.key
          return (
            <button
              key={item.key}
              type="button"
              aria-pressed={active}
              onClick={() => setResultFilter(item.key)}
              className={cn(
                "inline-flex items-center gap-1 rounded-full border px-2.5 py-0.5 text-xs transition-colors",
                active
                  ? "border-primary bg-primary text-primary-foreground"
                  : "border-border bg-background text-muted-foreground hover:bg-muted hover:text-foreground",
              )}
            >
              <span>{item.label}</span>
              <span className="tabular-nums opacity-80">{item.count}</span>
            </button>
          )
        })}
      </div>
      <div
        className="space-y-1"
        role="table"
        aria-label={t("Probe history for {name}", { name: node.note?.trim() || node.alias?.trim() || node.sourceName?.trim() || node.displayName || node.id })}
      >
        <div role="rowgroup">
          <div
            role="row"
            className="grid grid-cols-[48px_70px_80px_1fr_120px] gap-2 border-b pb-2 text-xs font-medium  text-muted-foreground"
          >
            <span role="columnheader">{t("Level")}</span>
            <span role="columnheader">{t("Result")}</span>
            <span role="columnheader">{t("Latency")}</span>
            <span role="columnheader">{t("Exit / error")}</span>
            <span role="columnheader">{t("Time")}</span>
          </div>
        </div>
        <div role="rowgroup">
          {visibleProbes.length === 0 ? (
            <p className="py-6 text-center text-xs text-muted-foreground">
              {t("No probe observations match this result filter.")}
            </p>
          ) : (
            visibleProbes.map((probe) => {
              const exitSummary = [
                probe.country,
                probe.asn ? `AS${probe.asn}` : "",
                probe.ipType,
                probe.exitIp,
              ]
                .filter(Boolean)
                .join(" · ")
              return (
                <div
                  key={probe.id}
                  ref={(element) => {
                    if (element) {
                      rowRefs.current.set(probe.id, element)
                    } else {
                      rowRefs.current.delete(probe.id)
                    }
                  }}
                  role="row"
                  data-selected={probe.id === selectedProbeId ? "true" : undefined}
                  className={cn(
                    "grid grid-cols-[48px_70px_80px_1fr_120px] items-start gap-2 border-b py-2 text-xs last:border-b-0",
                    probe.id === selectedProbeId && "bg-primary/5",
                  )}
                >
                  <Badge role="cell" variant="outline" className="w-fit font-mono">
                    L{probe.level}
                  </Badge>
                  <Badge
                    role="cell"
                    variant="outline"
                    className={
                      probe.ok
                        ? "w-fit badge-success"
                        : "w-fit badge-danger"
                    }
                  >
                    {probe.ok ? t("OK") : t("Failed")}
                  </Badge>
                  <span role="cell" className="font-mono tabular-nums text-muted-foreground">
                    {probe.latencyMs == null ? "—" : `${probe.latencyMs} ms`}
                  </span>
                  <div role="cell" className="min-w-0">
                    <p className="truncate text-muted-foreground" title={probe.errorMessage || exitSummary}>
                      {probe.errorCode || exitSummary || "—"}
                    </p>
                    {!probe.ok && probe.errorMessage ? (
                      <p className="mt-0.5 line-clamp-2 text-[11px] text-destructive/90">
                        {probe.errorMessage}
                      </p>
                    ) : null}
                  </div>
                  <span role="cell" className="truncate text-muted-foreground">
                    {formatDate(probe.probedAt)}
                  </span>
                </div>
              )
            })
          )}
        </div>
      </div>
    </div>
  )
}

export function ProbeHistoryDialog({
  node,
  onClose,
}: {
  node: ProxyNode | null
  onClose: () => void
}) {
  return (
    <Dialog open={Boolean(node)} onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("Probe history")}</DialogTitle>
          <DialogDescription className="truncate">
            {node?.note?.trim() || node?.alias?.trim() || node?.sourceName?.trim() || node?.displayName || node?.id || t("Node")}
          </DialogDescription>
        </DialogHeader>
        {node ? (
          <div className="max-h-[28rem] overflow-auto py-3">
            <ProbeHistoryPanel key={node.id} node={node} />
          </div>
        ) : null}
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>{t("Close")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function TagDialog({
  node,
  onClose,
  onSaved,
}: {
  node: ProxyNode | null
  onClose: () => void
  onSaved: () => void
}) {
  const [add, setAdd] = useState("")
  const [remove, setRemove] = useState("")
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const handleSave = async () => {
    if (!node) return
    const addTags = parseTagInput(add)
    const removeTags = parseTagInput(remove)
    if (addTags.length === 0 && removeTags.length === 0) {
      onClose()
      return
    }
    setSaving(true)
    setError(null)
    try {
      await tagNode(node.id, addTags, removeTags)
      onSaved()
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to update tags"))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={Boolean(node)} onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent
        onCloseAutoFocus={(event) => {
          const returnTarget = document.getElementById("node-detail-tag-action")
          if (returnTarget) {
            event.preventDefault()
            returnTarget.focus()
          }
        }}
      >
        <DialogHeader>
          <DialogTitle>{t("Tags")}</DialogTitle>
          <DialogDescription>
            {t("Manual tags for {name}. Reserved namespaces proto, vis, trust, src, country, asn, iptype and speed, plus query range prefixes such as score, are managed by the system.", { name: node?.note?.trim() || node?.alias?.trim() || node?.sourceName?.trim() || node?.displayName || t("this node") })}
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4 py-4">
          <div className="space-y-2">
            <label htmlFor="add-tags" className="text-sm font-medium">{t("Add tags")}</label>
            <TagSuggestInput
              id="add-tags"
              value={add}
              onChange={setAdd}
              placeholder="use:work, flag:pinned"
            />
          </div>
          <div className="space-y-2">
            <label htmlFor="remove-tags" className="text-sm font-medium">{t("Remove tags")}</label>
            <TagSuggestInput
              id="remove-tags"
              value={remove}
              onChange={setRemove}
              placeholder="use:crawler"
            />
          </div>
          <p className="text-xs text-muted-foreground">
            {t("Adding flag:blocked hides the node from every query and output.")}
          </p>
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>{t("Cancel")}</Button>
          <Button onClick={() => void handleSave()} disabled={saving} aria-busy={saving}>
            {saving ? <Loader2 className="size-4 animate-spin" /> : <Tag className="size-4" />}
            {t("Save tags")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function BulkTagDialog({
  open,
  nodeIds,
  onClose,
  onSaved,
}: {
  open: boolean
  nodeIds: string[]
  onClose: () => void
  onSaved: () => void
}) {
  const [add, setAdd] = useState("")
  const [remove, setRemove] = useState("")
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!open) return
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setAdd("")
      setRemove("")
      setError(null)
    })
    return () => {
      active = false
    }
  }, [open])

  const handleSave = async () => {
    if (nodeIds.length === 0) {
      onClose()
      return
    }
    const addTags = parseTagInput(add)
    const removeTags = parseTagInput(remove)
    if (addTags.length === 0 && removeTags.length === 0) {
      onClose()
      return
    }
    setSaving(true)
    setError(null)
    try {
      await bulkTagNodes(nodeIds, addTags, removeTags)
      onSaved()
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to update tags"))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(next) => (!next ? onClose() : undefined)}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("Tag selected nodes")}</DialogTitle>
          <DialogDescription>
            {t("Apply manual tags to {count} selected nodes. Reserved namespaces proto, vis, trust, src, country, asn, iptype and speed, plus query range prefixes such as score, are managed by the system.", { count: nodeIds.length })}
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4 py-4">
          <div className="space-y-2">
            <label htmlFor="bulk-add-tags" className="text-sm font-medium">{t("Add tags")}</label>
            <TagSuggestInput
              id="bulk-add-tags"
              value={add}
              onChange={setAdd}
              placeholder="use:work, flag:pinned"
            />
          </div>
          <div className="space-y-2">
            <label htmlFor="bulk-remove-tags" className="text-sm font-medium">{t("Remove tags")}</label>
            <TagSuggestInput
              id="bulk-remove-tags"
              value={remove}
              onChange={setRemove}
              placeholder="use:crawler"
            />
          </div>
          <p className="text-xs text-muted-foreground">
            {t("Adding flag:blocked hides the selected nodes from every query and output.")}
          </p>
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>{t("Cancel")}</Button>
          <Button
            onClick={() => void handleSave()}
            disabled={saving || nodeIds.length === 0}
            aria-busy={saving}
          >
            {saving ? <Loader2 className="size-4 animate-spin" /> : <Tag className="size-4" />}
            {t("Save tags")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function parseTagInput(value: string) {
  return value
    .split(/[\s,]+/)
    .map((tag) => tag.trim())
    .filter(Boolean)
}
