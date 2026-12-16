import type { ReactNode } from "react"
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  Cable,
  ChevronsUpDown,
  Fingerprint,
  Globe2,
  KeyRound,
  Lock,
  MoreHorizontal,
  Shield,
  ShieldCheck,
  Wind,
  Zap,
} from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { IconTooltip } from "@/components/ui/icon-tooltip"
import type { ProxyNode } from "@/lib/api"
import { TrustBadge } from "@/components/node-badges"
import { t } from "@/lib/i18n"
import {
  countryLabel,
  formatDate,
  formatLatency,
  formatRelativeTime,
  formatSpeed,
  ipTypeLabel,
  isPastDate,
  latencyTone,
  nodeLastCheckedAt,
  sourceKindLabel,
  nodeSourceCategory,
  sourceCategoryLabel,
  tagEntries,
  unlockStatusKey,
} from "@/lib/node-format"
import {
  type NodeCellContext,
  type NodeColumnDef,
  type NodeColumnKey,
  type NodeSortKey,
  type SortState,
} from "@/lib/node-columns"
import { cn } from "@/lib/utils"

/**
 * Cell renderers for the node table. The column metadata lives in
 * lib/node-columns.ts; this file only exports components so the
 * only-export-components lint rule stays clean.
 */

function ProtocolGlyph({ protocol }: { protocol: string }) {
  const className = "size-3.5 shrink-0 text-muted-foreground"
  switch (protocol) {
    case "http":
      return <Globe2 className={className} aria-hidden="true" />
    case "socks5":
      return <Cable className={className} aria-hidden="true" />
    case "ss":
      return <Lock className={className} aria-hidden="true" />
    case "vmess":
      return <Shield className={className} aria-hidden="true" />
    case "vless":
      return <ShieldCheck className={className} aria-hidden="true" />
    case "trojan":
      return <KeyRound className={className} aria-hidden="true" />
    case "hysteria2":
      return <Zap className={className} aria-hidden="true" />
    case "tuic":
      return <Wind className={className} aria-hidden="true" />
    case "anytls":
      return <Fingerprint className={className} aria-hidden="true" />
    default:
      return <Cable className={className} aria-hidden="true" />
  }
}

export function ProtocolTag({ protocol }: { protocol: string }) {
  return (
    <span className="inline-flex min-w-0 items-center gap-1 text-xs">
      <ProtocolGlyph protocol={protocol} />
      <span className="truncate font-mono">{protocol}</span>
    </span>
  )
}

function tierDotClass(tier: string) {
  if (tier === "core" || tier === "good") return "bg-status-success"
  if (tier === "probation" || tier === "flaky") return "bg-status-warning"
  if (tier === "dead") return "bg-status-danger"
  return "bg-muted-foreground/50"
}

export function TierLabel({ value }: { value: string }) {
  return (
    <span className="inline-flex min-w-0 items-center gap-1.5 text-xs">
      <span
        className={cn("size-1.5 shrink-0 rounded-full", tierDotClass(value))}
        aria-hidden="true"
      />
      <span className="truncate capitalize">{t(value)}</span>
    </span>
  )
}

export function VisibilityLabel({ value }: { value: string }) {
  const Icon = value === "public" ? Globe2 : Lock
  return (
    <span className="inline-flex min-w-0 items-center gap-1 text-xs" title={t("Visibility")}>
      <Icon className="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
      <span className="truncate">{t(value)}</span>
    </span>
  )
}

function probeState(node: ProxyNode) {
  if (node.lastProbeOk === true) {
    return { label: t("Probe OK"), dot: "bg-status-success" }
  }
  if (node.lastProbeOk === false) {
    return { label: t("Probe failed"), dot: "bg-status-danger" }
  }
  return { label: t("Not probed"), dot: "bg-muted-foreground/50" }
}

function hasExpiredSource(node: ProxyNode) {
  return (node.sources ?? []).some(
    (source) => source.active && source.expiresAt != null && isPastDate(source.expiresAt),
  )
}

function nodeDisplayName(node: ProxyNode) {
  return (
    node.note?.trim() ||
    node.alias?.trim() ||
    node.sourceName?.trim() ||
    node.displayName?.trim() ||
    t("Unnamed node")
  )
}

function NodeIdentityCell({ node, ctx }: { node: ProxyNode; ctx: NodeCellContext }) {
  const name = nodeDisplayName(node)
  const probe = probeState(node)
  const expired = hasExpiredSource(node)
  const subAlias = node.note?.trim()
    ? node.alias?.trim() || node.sourceName?.trim() || ""
    : node.primarySource?.name?.trim() || ""
  return (
    <div className="w-full min-w-0">
      <button
        type="button"
        onClick={(event) => {
          event.stopPropagation()
          ctx.onOpen()
        }}
        className="block max-w-full truncate rounded-sm text-left text-sm font-medium text-foreground underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
        title={name}
      >
        {name}
      </button>
      <p className="mt-0.5 flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
        {subAlias && subAlias !== node.note?.trim() ? (
          <>
            <span className="truncate" title={subAlias}>
              {subAlias}
            </span>
            <span className="shrink-0 text-border" aria-hidden="true">
              ·
            </span>
          </>
        ) : null}
        <span className={cn("size-1.5 shrink-0 rounded-full", probe.dot)} aria-hidden="true" />
        <span className="shrink-0">{probe.label}</span>
        {expired ? (
          <span className="text-status-warning inline-flex shrink-0 items-center gap-0.5">
            <AlertTriangle className="size-3" aria-hidden="true" />
            {t("Expired")}
          </span>
        ) : null}
      </p>
    </div>
  )
}

function LatencyCell({ node }: { node: ProxyNode }) {
  const tone = latencyTone(node.latencyMs)
  const title = tone === "fast" ? t("Fast") : tone === "slow" ? t("Slow") : t("Latency")
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1 font-mono text-xs tabular-nums",
        tone === "fast" && "text-status-success",
        tone === "slow" && "text-status-danger",
      )}
      title={title}
    >
      {tone === "fast" ? <Zap className="size-3" aria-hidden="true" /> : null}
      {tone === "slow" ? <AlertTriangle className="size-3" aria-hidden="true" /> : null}
      {formatLatency(node.latencyMs)}
    </span>
  )
}

function ScoreCell({ node }: { node: ProxyNode }) {
  const score = Math.max(0, Math.min(100, node.score))
  return (
    <span className="inline-flex min-w-0 items-center gap-1.5" title={t("Score")}>
      <span
        className="h-1.5 w-8 shrink-0 overflow-hidden rounded-full bg-muted"
        aria-hidden="true"
      >
        <span className="block h-full rounded-full bg-primary" style={{ width: `${score}%` }} />
      </span>
      <span className="font-mono text-xs tabular-nums">{node.score.toFixed(1)}</span>
    </span>
  )
}

function UnlockSummaryCell({ node }: { node: ProxyNode }) {
  // The API projects the maintained unlock values the server sorts by. A
  // maintained report can carry granted/status without a denominator; render
  // that pair instead of hiding it behind a placeholder that made the row
  // look unsorted. Only a node with no projected values is unknown.
  if (node.inspectionGranted == null && node.inspectionTotal == null) {
    return <span className="text-xs text-muted-foreground">—</span>
  }
  const total = node.inspectionTotal
  const granted = node.inspectionGranted ?? 0
  const status = unlockStatusKey(node.inspectionUnlockStatus ?? node.unlockStatus)
  const className =
    status === "granted"
      ? "badge-success"
      : status === "blocked"
        ? "badge-danger"
        : status === "partial"
          ? "badge-warning"
          : "border-border text-muted-foreground"
  return (
    <Badge variant="outline" className={cn("gap-1", className)} title={t("Unlock status")}>
      <span className="font-mono tabular-nums">
        {granted}/{total ?? "?"}
      </span>
      <span className="capitalize">{t(status)}</span>
    </Badge>
  )
}

function ReachabilityCell({ node }: { node: ProxyNode }) {
  const probe = probeState(node)
  const label =
    node.lastProbeOk === true
      ? t("Reachable")
      : node.lastProbeOk === false
        ? t("Unreachable")
        : t("Not probed")
  return (
    <span className="inline-flex min-w-0 items-center gap-1.5 text-xs">
      <span className={cn("size-1.5 shrink-0 rounded-full", probe.dot)} aria-hidden="true" />
      <span className="truncate">{label}</span>
    </span>
  )
}

function TagsCell({ node }: { node: ProxyNode }) {
  const entries = tagEntries(node)
  if (entries.length === 0) {
    return <span className="text-xs text-muted-foreground">—</span>
  }
  const shown = entries.slice(0, 2)
  const rest = entries.slice(2)
  return (
    <span
      className="flex w-full min-w-0 items-center gap-1 overflow-hidden"
      title={entries.map((entry) => entry.key).join(", ")}
    >
      {shown.map((entry) => (
        <span
          key={`${entry.origin ?? "tag"}-${entry.key}`}
          className={cn(
            "inline-flex max-w-[72px] shrink-0 items-center truncate rounded-md border px-1.5 py-0.5 text-xs",
            entry.origin === null || entry.origin === "manual"
              ? "border-border bg-card text-foreground"
              : "border-border/70 bg-muted/50 text-muted-foreground",
          )}
          title={entry.key}
        >
          <span className="truncate">{entry.key}</span>
        </span>
      ))}
      {rest.length > 0 ? (
        <span
          className="shrink-0 text-xs text-muted-foreground"
          title={rest.map((entry) => entry.key).join(", ")}
        >
          +{rest.length}
        </span>
      ) : null}
    </span>
  )
}

function EnabledCell({ node }: { node: ProxyNode }) {
  return (
    <span className="inline-flex items-center gap-1.5 text-xs">
      <span
        className={cn(
          "size-1.5 shrink-0 rounded-full",
          node.enabled ? "bg-status-success" : "bg-muted-foreground/50",
        )}
        aria-hidden="true"
      />
      {node.enabled ? t("Enabled") : t("Disabled")}
    </span>
  )
}

function RelativeTimeCell({
  value,
  formatter,
  fallback = "—",
}: {
  value?: string
  formatter: Intl.RelativeTimeFormat
  fallback?: string
}) {
  return (
    <span
      className="truncate text-xs text-muted-foreground"
      title={value ? formatDate(value) : fallback}
    >
      {formatRelativeTime(value, formatter)}
    </span>
  )
}

function renderCell(
  column: NodeColumnKey,
  node: ProxyNode,
  ctx: NodeCellContext,
): ReactNode {
  switch (column) {
    case "select":
      return (
        <Checkbox
          checked={ctx.selected}
          onCheckedChange={(checked) => ctx.onToggleSelected(checked === true)}
          aria-label={t("Select {name}", { name: nodeDisplayName(node) })}
        />
      )
    case "node":
      return <NodeIdentityCell node={node} ctx={ctx} />
    case "country":
      return (
        <span className="truncate text-xs" title={node.country || t("Unknown")}>
          {countryLabel(node.country) || "—"}
        </span>
      )
    case "protocol":
      return <ProtocolTag protocol={node.protocol} />
    case "latency":
      return <LatencyCell node={node} />
    case "speed":
      return (
        <span className="font-mono text-xs tabular-nums">
          {formatSpeed(node.throughputBps)}
        </span>
      )
    case "score":
      return <ScoreCell node={node} />
    case "tier":
      return <TierLabel value={node.tier} />
    case "trust":
      return <TrustBadge value={node.trustClass} />
    case "unlockSummary":
      return <UnlockSummaryCell node={node} />
    case "visibility":
      return <VisibilityLabel value={node.visibility} />
    case "tags":
      return <TagsCell node={node} />
    case "enabled":
      return <EnabledCell node={node} />
    case "sourceKind":
      return (
        <span className="truncate text-xs">
          {node.primarySource ? sourceKindLabel(node.primarySource.kind) : "—"}
        </span>
      )
    case "sourceCategory": {
      const category = nodeSourceCategory(node)
      return (
        <span className="truncate text-xs">
          {category ? sourceCategoryLabel(category) : "—"}
        </span>
      )
    }
    case "ipType":
      return <span className="truncate text-xs">{ipTypeLabel(node.ipType)}</span>
    case "asn":
      return (
        <span className="truncate font-mono text-xs tabular-nums">
          {node.asn == null ? "—" : `AS${node.asn}`}
        </span>
      )
    case "location": {
      const value = [node.city, node.region].filter(Boolean).join(" · ") || "—"
      return (
        <span className="truncate text-xs" title={value}>
          {value}
        </span>
      )
    }
    case "exitIp":
      return (
        <span className="truncate font-mono text-xs" title={node.exitIp || "—"}>
          {node.exitIp || "—"}
        </span>
      )
    case "reachable":
      return <ReachabilityCell node={node} />
    case "lastChecked":
      return (
        <RelativeTimeCell
          value={nodeLastCheckedAt(node)}
          formatter={ctx.relativeFormatter}
          fallback={t("Never")}
        />
      )
    case "failures":
      return (
        <span className="truncate font-mono text-xs tabular-nums">
          {node.consecutiveFailures == null ? "—" : node.consecutiveFailures}
        </span>
      )
    case "probeLevel":
      return (
        <span className="font-mono text-xs tabular-nums">
          {node.probeLevel == null ? "—" : `L${node.probeLevel}`}
        </span>
      )
    case "nextProbe":
      return <RelativeTimeCell value={node.nextProbeAt} formatter={ctx.relativeFormatter} />
    case "inspectionStatus":
      return (
        <span className="truncate text-xs">
          {node.lastInspectionStatus ? t(node.lastInspectionStatus) : "—"}
        </span>
      )
    case "lastSeen":
      return <RelativeTimeCell value={node.lastSeenAt} formatter={ctx.relativeFormatter} />
    case "actions":
      return (
        <DropdownMenu>
          <IconTooltip label={t("More actions")}>
            <DropdownMenuTrigger asChild>
              <Button
                variant="ghost"
                size="icon-xs"
                aria-label={t("More actions")}
              >
                <MoreHorizontal className="size-3.5" />
              </Button>
            </DropdownMenuTrigger>
          </IconTooltip>
          <DropdownMenuContent align="end">
            <DropdownMenuItem onSelect={ctx.onOpen}>{t("View details")}</DropdownMenuItem>
            <DropdownMenuItem onSelect={ctx.onProbe}>{t("Probe history")}</DropdownMenuItem>
            <DropdownMenuItem onSelect={ctx.onTag}>{t("Tag node")}</DropdownMenuItem>
            <DropdownMenuItem onSelect={ctx.onToggleEnabled} disabled={ctx.toggling}>
              {node.enabled ? t("Disable node") : t("Enable node")}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      )
    default: {
      // Compile-time guard: adding a NodeColumnKey must add a renderer here.
      const exhaustive: never = column
      return exhaustive
    }
  }
}

export function NodeCell({
  column,
  node,
  ctx,
}: {
  column: NodeColumnKey
  node: ProxyNode
  ctx: NodeCellContext
}) {
  return <>{renderCell(column, node, ctx)}</>
}

export function NodeSortHeader({
  column,
  sort,
  onSort,
}: {
  column: NodeColumnDef
  sort: SortState
  onSort: (key: NodeSortKey) => void
}) {
  if (!column.sortKey) {
    return <span className="truncate">{t(column.label)}</span>
  }
  const sortKey = column.sortKey
  const active = sort.key === sortKey
  const Icon = active ? (sort.dir === "asc" ? ArrowUp : ArrowDown) : ChevronsUpDown
  // aria-sort belongs on the columnheader (rendered by the table); putting it
  // on this button triggers axe aria-allowed-attr. data-sort-key lets the table
  // find the header again after a keyboard-driven reload.
  return <button
    type="button"
    onClick={() => onSort(sortKey)}
    data-sort-key={sortKey}
    className="inline-flex items-center gap-1 rounded py-0.5 text-xs font-medium text-muted-foreground transition-colors hover:text-foreground"
  >
    {t(column.label)}
    <Icon className="size-3.5 shrink-0" aria-hidden="true" />
  </button>
}
