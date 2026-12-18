import { useState } from "react"
import { Cable, Check, Copy, Ellipsis, ExternalLink, Eye, History, Loader2, Pencil, Play, RotateCcw, Server, Settings2, Square, Trash2 } from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { t } from "@/lib/i18n"
import { cn } from "@/lib/utils"
import { copyToClipboard } from "@/lib/clipboard"
import { buildHash } from "@/lib/use-url-state"
import { formatBytes } from "@/lib/format"
import { getPoolCredentials, type Pool, type PoolRuntimeAction, type PoolRuntimeStatus, type PoolUsage, type RouteRuleSet } from "@/lib/api"
import { clientConnectHost, formatListen, formatQuota, formatRate, lbStrategyLabel, ruleSetLabel, runtimeBadge, strategyLabel, usagePercent } from "@/pages/pools/pool-format"

export function PoolRow({
  pool,
  ruleSets,
  runtime,
  runtimeError,
  usage,
  usageError,
  busyAction,
  actionError,
  deleting,
  toggling,
  onToggleEnabled,
  onPreview,
  onConnections,
  onRuntimeEvents,
  onEditLimits,
  onEditSettings,
  onDelete,
  onApply,
  onRollback,
  onStop,
}: {
  pool: Pool;
  ruleSets: RouteRuleSet[];
  runtime?: PoolRuntimeStatus;
  runtimeError?: string;
  usage?: PoolUsage;
  usageError?: string;
  busyAction?: PoolRuntimeAction;
  actionError?: string;
  deleting: boolean;
  toggling: boolean;
  onToggleEnabled: () => void;
  onPreview: () => void;
  onConnections: () => void;
  onRuntimeEvents: () => void;
  onEditLimits: () => void;
  onEditSettings: () => void;
  onDelete: () => void;
  onApply: () => void;
  onRollback: () => void;
  onStop: () => void;
}) {
  const [copiedUri, setCopiedUri] = useState<"socks5" | "http" | null>(null);
  const expression = pool.expression?.trim();
  const query =
    expression || (pool.savedQueryId ? t("Saved filter view") : t("All eligible nodes"));
  const enabledStatus = pool.enabled
    ? {
        label: t("Enabled"),
        className: "badge-success",
      }
    : {
        label: t("Disabled"),
        className: "border-border text-muted-foreground",
      };

  const badge = runtimeBadge(runtime);
  const version = runtime?.version ?? 0;
  const inProgress =
    runtime?.status === "pending" || runtime?.status === "stopping";
  const canRollback = runtime?.status === "active" && version > 0;
  const canStop = runtime?.status === "active" || runtime?.status === "pending";
  const busy = Boolean(busyAction);

  const connectHost = clientConnectHost(pool.listenAddr);
  const [copyError, setCopyError] = useState<string | null>(null);

  const handleCopyAddress = async (kind: "socks5" | "http") => {
    setCopyError(null);
    try {
      const credentials = await getPoolCredentials(pool.id);
      const auth =
        credentials.username && credentials.password
          ? `${encodeURIComponent(credentials.username)}:${encodeURIComponent(credentials.password)}@`
          : "";
      const url = `${kind}://${auth}${connectHost}:${pool.listenPort}`;
      await copyToClipboard(url);
      setCopiedUri(kind);
      window.setTimeout(() => {
        setCopiedUri((prev) => (prev === kind ? null : prev));
      }, 1800);
    } catch (err) {
      setCopyError(err instanceof Error ? err.message : t("Failed to load pool credentials"));
    }
  };

  return (
    <tr className="nh-table-row align-top t-color">
      <td className="px-4 py-3">
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="truncate font-semibold text-foreground" title={pool.name}>
            {pool.name}
          </span>
          <Badge
            variant="outline"
            className={cn("h-5 whitespace-nowrap px-1.5 text-[11px]", enabledStatus.className)}
          >
            {enabledStatus.label}
          </Badge>
          <Badge variant="outline" className="h-5 whitespace-nowrap px-1.5 text-[11px]">
            {strategyLabel(pool.strategy)}
          </Badge>
          {pool.strategy === "load-balance" && pool.lbStrategy ? (
            <Badge
              variant="outline"
              className="h-5 whitespace-nowrap border-primary/40 bg-primary/10 px-1.5 text-[11px] text-primary"
            >
              {lbStrategyLabel(pool.lbStrategy)}
            </Badge>
          ) : null}
          {pool.routeRuleSetId ? (
            <Badge
              variant="outline"
              className="h-5 whitespace-nowrap px-1.5 text-[11px] text-muted-foreground"
            >
              {t("Rule set")}: {ruleSetLabel(ruleSets, pool.routeRuleSetId)}
            </Badge>
          ) : null}
        </div>
        <div className="mt-1.5 flex items-center gap-2">
          <code
            className={cn(
              "max-w-[230px] truncate rounded bg-muted/60 px-1.5 py-0.5 font-mono text-[11px]",
              expression ? "text-foreground" : "text-muted-foreground"
            )}
            title={query}
          >
            {query}
          </code>
          {expression && (
            <a
              href={buildHash("nodes", { q: expression })}
              className="inline-flex shrink-0 items-center gap-0.5 text-[11px] text-primary hover:underline"
              title={t("View matched nodes in the node catalog")}
            >
              {t("View nodes")}
              <ExternalLink className="size-3" aria-hidden="true" />
            </a>
          )}
        </div>
        {actionError && (
          <p role="alert" className="mt-1 text-xs text-destructive">
            {actionError}
          </p>
        )}
      </td>

      <td className="px-4 py-3">
        <div className="flex items-center gap-1.5 font-mono text-xs text-foreground">
          <Server className="size-3.5 shrink-0 text-muted-foreground" />
          <span className="truncate" title={formatListen(pool.listenAddr, pool.listenPort)}>
            {connectHost}:{pool.listenPort}
          </span>
        </div>
        <div className="mt-2 flex flex-wrap items-center gap-1.5">
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-6 px-2 font-mono text-[11px]"
            onClick={() => void handleCopyAddress("socks5")}
            title={t("Copy authenticated endpoint")}
          >
            {copiedUri === "socks5" ? (
              <Check className="mr-1 size-3 text-status-success" />
            ) : (
              <Copy className="mr-1 size-3" />
            )}
            {copiedUri === "socks5" ? t("Copied SOCKS5") : t("Copy SOCKS5")}
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-6 px-2 font-mono text-[11px]"
            onClick={() => void handleCopyAddress("http")}
            title={t("Copy authenticated endpoint")}
          >
            {copiedUri === "http" ? (
              <Check className="mr-1 size-3 text-status-success" />
            ) : (
              <Copy className="mr-1 size-3" />
            )}
            {copiedUri === "http" ? t("Copied HTTP") : t("Copy HTTP")}
          </Button>
          {copyError ? (
            <p role="alert" className="text-[11px] text-destructive">
              {copyError}
            </p>
          ) : null}
        </div>
      </td>

      <td className="px-4 py-3">
        <div className="flex flex-wrap items-center gap-1.5">
          <Badge
            variant="outline"
            className={cn("h-5 gap-1 whitespace-nowrap px-1.5 text-[11px]", badge.className)}
            role="status"
          >
            {badge.spinning && <Loader2 className="size-3 animate-spin" aria-hidden="true" />}
            {t(badge.label)}
          </Badge>
          {version > 0 && (
            <Badge variant="outline" className="h-5 px-1.5 font-mono text-[11px] tabular-nums">
              v{version}
            </Badge>
          )}
        </div>
        {runtime?.lastError ? (
          <p className="mt-1 line-clamp-2 text-[11px] text-status-danger" title={runtime.lastError}>
            {runtime.lastError}
          </p>
        ) : runtimeError ? (
          <p className="mt-1 line-clamp-1 text-[11px] text-muted-foreground" title={runtimeError}>
            {t("Runtime status unavailable")}
          </p>
        ) : (
          <p className="mt-1 text-[11px] text-muted-foreground">
            {t("Min trust: {trust}", { trust: pool.minTrustClass })}
          </p>
        )}
      </td>

      <td className="px-4 py-3">
        {usageError ? (
          <span className="text-xs text-status-warning" title={usageError}>
            {t("Usage unavailable")}
          </span>
        ) : usage ? (
          <div className="space-y-1 text-xs">
            <div className="flex items-center justify-between gap-2">
              <span className="font-mono font-medium tabular-nums">
                {formatBytes(usage.totalBytes)}
              </span>
              <span className="text-[11px] text-muted-foreground tabular-nums">
                {t("Connections")} {usage.activeConnections}/{usage.connections}
              </span>
            </div>
            {usage.dailyQuotaBytes > 0 ? (
              <>
                <div className="h-1.5 overflow-hidden rounded-full bg-muted">
                  <div
                    className={cn(
                      "h-full rounded-full t-color",
                      usage.exhausted ? "bg-status-danger" : "bg-primary"
                    )}
                    style={{
                      width: `${Math.max(usagePercent(usage) > 0 ? 1 : 0, usagePercent(usage))}%`,
                    }}
                  />
                </div>
                <p className="text-[11px] text-muted-foreground tabular-nums">
                  {t("Daily quota {quota} · Rate limit {rate}", {
                    quota: formatQuota(usage.dailyQuotaBytes),
                    rate: formatRate(usage.rateLimitBps),
                  })}
                </p>
              </>
            ) : (
              <p className="text-[11px] text-muted-foreground">
                {t("Daily quota {quota} · Rate limit {rate}", {
                  quota: t("unlimited"),
                  rate: formatRate(pool.rateLimitBps),
                })}
              </p>
            )}
          </div>
        ) : (
          <span className="text-xs text-muted-foreground">
            {t("Daily quota {quota} · Rate limit {rate}", {
              quota: formatQuota(pool.dailyQuotaBytes),
              rate: formatRate(pool.rateLimitBps),
            })}
          </span>
        )}
      </td>

      <td className="px-4 py-3 text-right">
        <div className="flex flex-wrap items-center justify-end gap-1.5">
          <Button
            size="sm"
            className="h-7 px-2.5 text-xs"
            onClick={onApply}
            disabled={busy || inProgress}
            title={t("Apply the current node selection and strategy, then start the gateway")}
          >
            {busyAction === "apply" ? (
              <Loader2 className="mr-1 size-3.5 animate-spin" aria-hidden="true" />
            ) : (
              <Play className="mr-1 size-3.5" aria-hidden="true" />
            )}
            {t("Apply")}
          </Button>
          <Button
            variant="outline"
            size="sm"
            className="h-7 px-2.5 text-xs"
            onClick={onPreview}
            title={t("View authenticated proxy addresses and configuration details")}
          >
            <Eye className="mr-1 size-3.5" aria-hidden="true" />
            {t("Details")}
          </Button>
          <Button
            variant="outline"
            size="sm"
            className="h-7 px-2 text-xs"
            onClick={onToggleEnabled}
            disabled={busy || toggling || deleting}
          >
            {toggling ? (
              <Loader2 className="size-3.5 animate-spin" aria-hidden="true" />
            ) : pool.enabled ? (
              t("Disable")
            ) : (
              t("Enable")
            )}
          </Button>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                variant="outline"
                size="sm"
                className="h-7 px-2 text-xs"
                aria-label={t("More actions for {name}", { name: pool.name })}
              >
                <Ellipsis className="size-3.5" aria-hidden="true" />
                {t("More")}
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-44">
              <DropdownMenuItem onSelect={onEditSettings}>
                <Pencil className="size-4" aria-hidden="true" />
                {t("Selection and port settings")}
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={onEditLimits}>
                <Settings2 className="size-4" aria-hidden="true" />
                {t("Quota and rate limit")}
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={onConnections}>
                <Cable className="size-4" aria-hidden="true" />
                {t("Live connections")}
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={onRuntimeEvents}>
                <History className="size-4" aria-hidden="true" />
                {t("Runtime events")}
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem onSelect={onRollback} disabled={busy || !canRollback}>
                <RotateCcw className="size-4" aria-hidden="true" />
                {t("Roll back to previous version")}
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={onStop} disabled={busy || !canStop}>
                <Square className="size-4" aria-hidden="true" />
                {t("Stop gateway listener")}
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                variant="destructive"
                onSelect={onDelete}
                disabled={deleting}
              >
                {deleting ? (
                  <Loader2 className="size-4 animate-spin" aria-hidden="true" />
                ) : (
                  <Trash2 className="size-4" aria-hidden="true" />
                )}
                {t("Delete pool")}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </td>
    </tr>
  );
}
