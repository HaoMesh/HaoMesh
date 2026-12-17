import {
  useCallback,
  useEffect,
  useMemo,
  useState,
  type FormEvent,
} from "react";
import {
  Activity,
  AlertTriangle,
  Cable,
  Check,
  Copy,
  Download,
  Ellipsis,
  ExternalLink,
  Eye,
  EyeOff,
  History,
  Info,
  KeyRound,
  Loader2,
  Network,
  Pencil,
  Play,
  Plus,
  Power,
  PowerOff,
  RefreshCw,
  RotateCcw,
  Search,
  Server,
  Settings2,
  Square,
  Trash2,
  type LucideIcon,
} from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardHeader,
} from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { PageHeader } from "@/components/ui/page-header";
import {
  ConfirmDialog,
  type ConfirmRequest,
} from "@/components/ui/confirm-dialog";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { NodeTransferPicker } from "@/components/node-transfer-picker";
import { PoolSpeedChart } from "@/components/pool-speed-chart";
import { PoolTagPicker } from "@/components/pool-tag-picker";
import { QueryExpressionField } from "@/components/query-expression-field";
import { Field } from "@/components/ui/field";
import { IconTooltip } from "@/components/ui/icon-tooltip";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { StatCard } from "@/components/ui/stat-card";
import { readCacheStale } from "@/lib/api/cache"
import { withTimeout } from "@/lib/async"
import { copyToClipboard } from "@/lib/clipboard";
import { useProgressiveCount } from "@/lib/use-progressive-count";
import { buildHash, choiceParam, textParam, useUrlState } from "@/lib/use-url-state";
import { cn } from "@/lib/utils";
import {
  applyPoolRuntime,
  createPool,
  deletePool,
  getPoolRuntime,
  listPoolOverview,
  getPoolCredentials,
  listPoolConnections,
  listPoolRuntimeEvents,
  listNodes,
  listRouteRuleSets,
  listSavedQueries,
  previewPool,
  rollbackPoolRuntime,
  stopPoolRuntime,
  updatePool,
  updatePoolLimits,
  type CreatePoolInput,
  type Pool,
  type PoolConnectionLog,
  type PoolLBStrategy,
  type PoolPreview,
  type PoolRuntimeAction,
  type PoolRuntimeEvent,
  type PoolRuntimeStatus,
  type PoolStrategy,
  type PoolUsage,
  type ProxyNode,
  type RouteRuleSet,
  type SavedQuery,
  type TrustClass,
  type UpdatePoolInput,
} from "@/lib/api";
import { formatBytes, formatDateTime } from "@/lib/format";
import { t } from "@/lib/i18n"

const MANUAL_QUERY = "__manual";

const POOL_STATUS_FILTERS = ["all", "enabled", "disabled", "active", "error", "stopped"] as const;
type PoolStatusFilter = (typeof POOL_STATUS_FILTERS)[number];

const STRATEGY_OPTIONS: Array<{ value: PoolStrategy; label: string }> = [
  { value: "url-test", label: "URL test · lowest latency" },
  { value: "fallback", label: "Fallback" },
  { value: "load-balance", label: "Load balance" },
  { value: "select", label: "Manual select" },
];

const DEFAULT_RULE_SET = "__default_rule_set";

const LB_STRATEGY_OPTIONS: Array<{ value: Exclude<PoolLBStrategy, "">; label: string }> = [
  { value: "sticky-sessions", label: "Sticky sessions (anti-risk)" },
  { value: "consistent-hashing", label: "Consistent hashing" },
  { value: "round-robin", label: "Round robin" },
];

function lbStrategyLabel(lb?: PoolLBStrategy | string) {
  if (!lb) return "";
  return t(LB_STRATEGY_OPTIONS.find((option) => option.value === lb)?.label ?? lb);
}

function ruleSetLabel(ruleSets: RouteRuleSet[], id?: string) {
  if (!id) return "";
  return ruleSets.find((rs) => rs.id === id)?.name ?? id.slice(0, 8);
}

const TRUST_OPTIONS: TrustClass[] = ["T0", "T1", "T2", "T3", "T4"];

const CONNECTION_LIMIT_OPTIONS = [20, 50, 100] as const;

function strategyLabel(strategy: PoolStrategy | string) {
  return t(
    STRATEGY_OPTIONS.find((option) => option.value === strategy)?.label ??
    strategy,
  );
}

function formatListen(addr: string, port: number) {
  return `${addr?.trim() || "0.0.0.0"}:${port}`;
}

function clientConnectHost(addr?: string) {
  const trimmed = addr?.trim();
  if (!trimmed || trimmed === "0.0.0.0" || trimmed === "::" || trimmed === "[::]") {
    return "127.0.0.1";
  }
  return trimmed;
}

function formatQuota(bytes: number) {
  if (!Number.isFinite(bytes) || bytes <= 0) return t("unlimited");
  const gib = bytes / 1024 ** 3;
  return `${gib.toLocaleString(undefined, { maximumFractionDigits: 2 })} GiB`;
}

function formatRate(bps: number) {
  if (!Number.isFinite(bps) || bps <= 0) return t("unlimited");
  const mbps = (bps * 8) / 1_000_000;
  return `${mbps.toLocaleString(undefined, { maximumFractionDigits: 2 })} Mbps`;
}

function usagePercent(usage: PoolUsage) {
  if (!Number.isFinite(usage.dailyQuotaBytes) || usage.dailyQuotaBytes <= 0)
    return 0;
  return Math.min(
    100,
    Math.max(0, (usage.totalBytes / usage.dailyQuotaBytes) * 100),
  );
}

function errorMessage(reason: unknown, fallback: string) {
  return reason instanceof Error ? reason.message : fallback;
}


type RuntimeBadge = {
  label: string;
  className: string;
  spinning?: boolean;
};

function runtimeBadge(runtime?: PoolRuntimeStatus): RuntimeBadge {
  switch (runtime?.status) {
    case "active":
      return {
        label: "running",
        className: "badge-success",
      };
    case "pending":
      return {
        label: "pending",
        className: "badge-warning",
        spinning: true,
      };
    case "stopping":
      return {
        label: "stopping",
        className: "badge-warning",
        spinning: true,
      };
    case "error":
      return {
        label: "error",
        className: "badge-danger",
      };
    case "stopped":
      return {
        label: "stopped",
        className: "border-border text-muted-foreground",
      };
    default:
      return {
        label: "unknown",
        className: "border-border text-muted-foreground",
      };
  }
}

export function PoolsPage() {
  // Paint the pool table from the cached list first, then revalidate. Runtime
  // and usage stay live (the overview call is no-store): they are polled state,
  // not a list a stale copy may stand in for.
  const [pools, setPools] = useState<Pool[]>(
    () => readCacheStale<{ pools: Pool[] }>("/api/v1/pools")?.pools ?? [],
  );
  const [savedQueries, setSavedQueries] = useState<SavedQuery[]>([]);
  const [ruleSets, setRuleSets] = useState<RouteRuleSet[]>([]);
  const [runtimes, setRuntimes] = useState<Record<string, PoolRuntimeStatus>>(
    {},
  );
  const [runtimeErrors, setRuntimeErrors] = useState<Record<string, string>>(
    {},
  );
  const [usages, setUsages] = useState<Record<string, PoolUsage>>({});
  const [usageErrors, setUsageErrors] = useState<Record<string, string>>({});
  const [busyActions, setBusyActions] = useState<
    Record<string, PoolRuntimeAction>
  >({});
  const [poolActionErrors, setPoolActionErrors] = useState<
    Record<string, string>
  >({});
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [connectionsTarget, setConnectionsTarget] = useState<Pool | null>(null);
  const [eventsTarget, setEventsTarget] = useState<Pool | null>(null);
  const [limitsTarget, setLimitsTarget] = useState<Pool | null>(null)
  const [settingsTarget, setSettingsTarget] = useState<Pool | null>(null);
  const [deletingId, setDeletingId] = useState<string | null>(null);
  const [togglingId, setTogglingId] = useState<string | null>(null);
  const [draftQuery, setDraftQuery] = useState("");
  const [confirmRequest, setConfirmRequest] = useState<ConfirmRequest | null>(
    null,
  );
  const [urlState, setUrlState] = useUrlState(
    "pools",
    {
      q: textParam(),
      status: choiceParam(POOL_STATUS_FILTERS, "all"),
      pool: textParam(),
      new: textParam(),
      draftQ: textParam(),
    },
  );

  useEffect(() => {
    if (urlState.new !== "1" && !urlState.draftQ) return;
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setDraftQuery(urlState.draftQ);
      setCreateOpen(true);
      setUrlState({ new: "", draftQ: "" });
    });
    return () => {
      active = false;
    };
  }, [urlState.new, urlState.draftQ, setUrlState]);
  const previewTarget = urlState.pool
    ? (pools.find((pool) => pool.id === urlState.pool) ?? null)
    : null;

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      // A single overview call returns pool metadata plus runtime and usage,
      // replacing the separate pool list plus 2 requests per pool.
      const overview = await withTimeout(
        listPoolOverview(),
        10_000,
        t("Failed to load pools"),
      );
      const nextPools = Object.values(overview.pools ?? {})
        .map((entry) => entry.pool)
        .filter((pool): pool is Pool => Boolean(pool));
      setPools(nextPools);
      // Render the pool table as soon as the list arrives. Runtime/usage are
      // optional per-pool enrichments and must not keep the whole page in a
      // skeleton when one API call stalls.
      setLoading(false);
      setRuntimes({});
      setRuntimeErrors({});
      setUsages({});
      setUsageErrors({});

      const nextRuntimes: Record<string, PoolRuntimeStatus> = {}
      const nextRuntimeErrors: Record<string, string> = {}
      const nextUsages: Record<string, PoolUsage> = {}
      const nextUsageErrors: Record<string, string> = {}
      for (const pool of nextPools) {
        const entry = overview.pools?.[pool.id]
        if (entry?.runtime) nextRuntimes[pool.id] = entry.runtime
        else nextRuntimeErrors[pool.id] = t("Runtime status unavailable")
        if (entry?.usage) nextUsages[pool.id] = entry.usage
        else nextUsageErrors[pool.id] = t("Usage unavailable")
      }
      setRuntimes(nextRuntimes);
      setRuntimeErrors(nextRuntimeErrors);
      setUsages(nextUsages);
      setUsageErrors(nextUsageErrors);
      setPoolActionErrors({});
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to load pools"));
      setPools([]);
      setRuntimes({});
      setRuntimeErrors({});
      setUsages({});
      setUsageErrors({});
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      void load();
    });
    return () => {
      active = false;
    };
  }, [load]);

  useEffect(() => {
    let active = true;
    listSavedQueries()
      .then((data) => {
        if (active) setSavedQueries(data.queries ?? []);
      })
      .catch(() => {
        // Saved queries are optional; manual expressions still work.
      });
    listRouteRuleSets()
      .then((data) => {
        if (active) setRuleSets(data.ruleSets ?? []);
      })
      .catch(() => {
        // Route rule sets are optional; the default rule set still applies.
      });
    return () => {
      active = false;
    };
  }, []);

  const pendingKey = useMemo(
    () =>
      Object.values(runtimes)
        .filter(
          (runtime) =>
            runtime.status === "pending" || runtime.status === "stopping",
        )
        .map((runtime) => runtime.poolId)
        .sort()
        .join(","),
    [runtimes],
  );

  useEffect(() => {
    if (!pendingKey) return;
    const ids = pendingKey.split(",");
    let cancelled = false;
    let inFlight = false;

    const poll = async () => {
      if (inFlight) return;
      inFlight = true;
      try {
        const results = await Promise.allSettled(
          ids.map((id) => getPoolRuntime(id)),
        );
        if (cancelled) return;
        const updates: Record<string, PoolRuntimeStatus> = {};
        const failures: Record<string, string> = {};
        const recovered: string[] = [];
        results.forEach((result, index) => {
          const poolId = ids[index];
          if (result.status === "fulfilled") {
            updates[poolId] = result.value;
            recovered.push(poolId);
          } else {
            failures[poolId] =
              result.reason instanceof Error
                ? result.reason.message
                : t("Runtime status unavailable");
          }
        });
        if (Object.keys(updates).length > 0) {
          setRuntimes((current) => ({ ...current, ...updates }));
        }
        setRuntimeErrors((current) => {
          const next = { ...current, ...failures };
          recovered.forEach((poolId) => {
            delete next[poolId];
          });
          return next;
        });
      } finally {
        inFlight = false;
      }
    };

    const timer = window.setInterval(() => {
      void poll();
    }, 2000);

    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [pendingKey]);

  const poolIdsKey = useMemo(() => pools.map((pool) => pool.id).sort().join(","), [pools]);

  useEffect(() => {
    if (!poolIdsKey) return;
    const ids = poolIdsKey.split(",");
    let cancelled = false;
    let inFlight = false;

    const refreshUsage = async () => {
      if (cancelled || inFlight || document.hidden) return;
      inFlight = true;
      try {
        // Same batch endpoint as the initial load: one request instead of one
        // per pool every 30s.
        const overview = await listPoolOverview();
        if (cancelled) return;
        const updates: Record<string, PoolUsage> = {};
        const failures: Record<string, string> = {};
        const recovered: string[] = [];
        for (const poolId of ids) {
          const usage = overview.pools?.[poolId]?.usage;
          if (usage) {
            updates[poolId] = usage;
            recovered.push(poolId);
          } else {
            failures[poolId] = t("Usage unavailable");
          }
        }
        if (Object.keys(updates).length > 0) {
          setUsages((current) => ({ ...current, ...updates }));
        }
        setUsageErrors((current) => {
          const next = { ...current, ...failures };
          recovered.forEach((poolId) => {
            delete next[poolId];
          });
          return next;
        });
      } catch (reason) {
        if (cancelled) return;
        const message = errorMessage(reason, t("Usage unavailable"));
        setUsageErrors((current) => {
          const next = { ...current };
          for (const poolId of ids) next[poolId] = message;
          return next;
        });
      } finally {
        inFlight = false;
      }
    };

    const timer = window.setInterval(() => {
      void refreshUsage();
    }, 30000);
    const handleVisibility = () => {
      if (!document.hidden) void refreshUsage();
    };
    document.addEventListener("visibilitychange", handleVisibility);

    return () => {
      cancelled = true;
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", handleVisibility);
    };
  }, [poolIdsKey]);

  const stats = useMemo(() => {
    const enabled = pools.filter((pool) => pool.enabled).length;
    const capacity = pools.reduce(
      (total, pool) =>
        total + (Number.isFinite(pool.maxNodes) ? pool.maxNodes : 0),
      0,
    );
    return {
      total: pools.length,
      enabled,
      disabled: pools.length - enabled,
      capacity,
    };
  }, [pools]);

  const filteredPools = useMemo(() => {
    const needle = urlState.q.trim().toLocaleLowerCase();
    return pools.filter((pool) => {
      if (urlState.status === "enabled" && !pool.enabled) return false;
      if (urlState.status === "disabled" && pool.enabled) return false;
      if (urlState.status === "active" && runtimes[pool.id]?.status !== "active") return false;
      if (urlState.status === "error" && runtimes[pool.id]?.status !== "error") return false;
      if (urlState.status === "stopped" && (runtimes[pool.id]?.status ?? "stopped") !== "stopped") return false;
      if (needle) {
        const haystack =
          `${pool.name} ${pool.expression} ${pool.strategy} ${pool.listenAddr}:${pool.listenPort}`
            .toLocaleLowerCase();
        if (!haystack.includes(needle)) return false;
      }
      return true;
    });
  }, [pools, urlState, runtimes]);

  const visiblePoolCount = useProgressiveCount(filteredPools.length);

  const hasPoolFilters = urlState.q.trim() !== "" || urlState.status !== "all";

  const clearPoolFilters = () => {
    setUrlState({ q: "", status: "all" });
  };

  const refreshRuntime = useCallback(async (poolId: string) => {
    try {
      const runtime = await getPoolRuntime(poolId);
      setRuntimes((current) => ({ ...current, [poolId]: runtime }));
      setRuntimeErrors((current) => {
        const next = { ...current };
        delete next[poolId];
        return next;
      });
    } catch (err) {
      setRuntimeErrors((current) => ({
        ...current,
        [poolId]:
          err instanceof Error ? err.message : t("Runtime status unavailable"),
      }));
    }
  }, []);

  const handleRuntimeAction = (pool: Pool, action: PoolRuntimeAction) => {
    const messages: Record<
      PoolRuntimeAction,
      { title: string; description: string; label: string }
    > = {
      apply: {
        title: t('Apply configuration to "{name}"?', { name: pool.name }),
        description:
          t("This creates or activates a gateway version and may briefly interrupt connected clients while the daemon reloads."),
        label: t("Apply gateway"),
      },
      rollback: {
        title: t('Roll back gateway for "{name}"?', { name: pool.name }),
        description:
          t("Reverts to the previous gateway version. Connected clients may reconnect while the daemon reloads."),
        label: t("Roll back"),
      },
      stop: {
        title: t('Stop gateway for "{name}"?', { name: pool.name }),
        description:
          t("Every client using this pool loses access until you apply again. Runtime traffic stops immediately."),
        label: t("Stop gateway"),
      },
    };
    const message = messages[action];
    setConfirmRequest({
      title: message.title,
      description: message.description,
      confirmLabel: message.label,
      destructive: action === "stop",
      action: () => void performRuntimeAction(pool, action),
    });
  };

  const performRuntimeAction = async (
    pool: Pool,
    action: PoolRuntimeAction,
  ) => {
    setBusyActions((current) => ({ ...current, [pool.id]: action }));
    setPoolActionErrors((current) => {
      const next = { ...current };
      delete next[pool.id];
      return next;
    });
    setActionError(null);
    try {
      let result: PoolRuntimeStatus;
      if (action === "apply") {
        result = await applyPoolRuntime(pool.id);
      } else if (action === "rollback") {
        result = await rollbackPoolRuntime(pool.id);
      } else {
        result = await stopPoolRuntime(pool.id);
      }
      setRuntimes((current) => ({ ...current, [pool.id]: result }));
      setRuntimeErrors((current) => {
        const next = { ...current };
        delete next[pool.id];
        return next;
      });
      await refreshRuntime(pool.id);
    } catch (err) {
      setPoolActionErrors((current) => ({
        ...current,
        [pool.id]:
          err instanceof Error
            ? err.message
            : `Failed to ${action} the gateway runtime`,
      }));
    } finally {
      setBusyActions((current) => {
        const next = { ...current };
        delete next[pool.id];
        return next;
      });
    }
  };

  const handleCreated = () => {
    setCreateOpen(false);
    void load();
  };

  const handleDelete = (pool: Pool) => {
    setConfirmRequest({
      title: t('Delete "{name}"?', { name: pool.name }),
      description:
        t("Clients using this pool's gateway credential lose access immediately. The pool, its runtime binding and usage history are removed."),
      confirmLabel: t("Delete pool"),
      action: () => void performDelete(pool),
    });
  };

  const performDelete = async (pool: Pool) => {
    setDeletingId(pool.id);
    setActionError(null);
    try {
      await deletePool(pool.id);
      setPools((current) => current.filter((item) => item.id !== pool.id));
      setRuntimes((current) => {
        const next = { ...current };
        delete next[pool.id];
        return next;
      });
      setRuntimeErrors((current) => {
        const next = { ...current };
        delete next[pool.id];
        return next;
      });
      setUsages((current) => {
        const next = { ...current };
        delete next[pool.id];
        return next;
      });
      setUsageErrors((current) => {
        const next = { ...current };
        delete next[pool.id];
        return next;
      });
      setPoolActionErrors((current) => {
        const next = { ...current };
        delete next[pool.id];
        return next;
      });
      setBusyActions((current) => {
        const next = { ...current };
        delete next[pool.id];
        return next;
      });
    } catch (err) {
      setActionError(
        err instanceof Error ? err.message : t("Failed to delete pool"),
      );
    } finally {
      setDeletingId(null);
    }
  };

  const headerDescription = t(
    "Credentialed gateway listeners backed by a saved query, with strategy, trust floor and a bounded node budget.",
  );
  const headerActions = (
    <>
      <Button
        variant="outline"
        size="sm"
        onClick={() => void load()}
        disabled={loading}
        aria-busy={loading}
      >
        <RefreshCw className={cn("size-4", loading && "animate-spin")} />{t("Refresh")}</Button>
      <Button size="sm" onClick={() => setCreateOpen(true)}>
        <Plus className="size-4" />{t("New pool")}</Button>
    </>
  );

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("Pools")}
        description={headerDescription}
        actions={headerActions}
      />

      {stats.total > 0 ? (
        <div className="grid grid-cols-2 gap-3 xl:grid-cols-4">
          <StatCard icon={Network} label={t("Pools")} value={stats.total} />
          <StatCard icon={Power} label={t("Enabled")} value={stats.enabled} />
          <StatCard icon={PowerOff} label={t("Disabled")} value={stats.disabled} />
          <StatCard
            icon={Server}
            label={t("Node capacity")}
            value={stats.capacity}
            hint={t("Sum of per-pool max node limits; unlimited pools are excluded.")}
          />
        </div>
      ) : null}

      {pools.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-card px-3 py-2">
          <div className="relative min-w-48 flex-1 sm:max-w-xs">
            <Search
              className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground"
              aria-hidden="true"
            />
            <Input
              value={urlState.q}
              onChange={(event) => setUrlState({ q: event.target.value })}
              placeholder={t("Search pools…")}
              aria-label={t("Search pools")}
              className="pl-9"
            />
          </div>
          <Select
            value={urlState.status}
            onValueChange={(value) =>
              setUrlState({ status: value as PoolStatusFilter })
            }
          >
            <SelectTrigger className="w-40" aria-label={t("Filter by status")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t("All statuses")}</SelectItem>
              <SelectItem value="enabled">{t("Config enabled")}</SelectItem>
              <SelectItem value="disabled">{t("Config disabled")}</SelectItem>
              <SelectItem value="active">{t("Gateway active")}</SelectItem>
              <SelectItem value="error">{t("Gateway error")}</SelectItem>
              <SelectItem value="stopped">{t("Gateway stopped")}</SelectItem>
            </SelectContent>
          </Select>
          <span className="ml-auto text-xs text-muted-foreground">
            {t("Showing {shown} of {total}", {
              shown: filteredPools.length,
              total: pools.length,
            })}
          </span>
          {hasPoolFilters ? (
            <Button variant="ghost" size="sm" onClick={clearPoolFilters}>
              {t("Clear filters")}
            </Button>
          ) : null}
        </div>
      ) : null}

      {actionError ? (
        <p role="alert" className="text-sm text-destructive">
          {actionError}
        </p>
      ) : null}

      {error ? (
        <Card role="alert" className="border-destructive/30 bg-destructive/5">
          <CardContent className="flex flex-col gap-3 p-6 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex items-start gap-3">
              <AlertTriangle className="mt-0.5 size-5 text-destructive" />
              <div>
                <p className="font-medium">{t("Could not load pools")}</p>
                <p className="text-sm text-muted-foreground">{error}</p>
              </div>
            </div>
            <Button variant="outline" onClick={() => void load()}>{t("Retry")}</Button>
          </CardContent>
        </Card>
      ) : null}

      {loading ? (
        <div
          className="grid gap-4 md:grid-cols-2 xl:grid-cols-3"
          aria-busy="true"
        >
          <span role="status" className="sr-only">
            Loading pools
          </span>
          {Array.from({ length: 3 }).map((_, index) => (
            <Card key={index}>
              <CardHeader className="space-y-3">
                <Skeleton className="h-5 w-36" />
                <Skeleton className="h-4 w-24" />
              </CardHeader>
              <CardContent className="space-y-3">
                <Skeleton className="h-10 w-full" />
                <Skeleton className="h-4 w-2/3" />
              </CardContent>
            </Card>
          ))}
        </div>
      ) : pools.length === 0 && !error ? (
        <div className="rounded-lg border border-hairline bg-sunken/40 px-6 py-10 text-center">
          <p className="text-[15px] font-semibold">{t("No pools yet")}</p>
          <p className="mt-1 text-sm text-muted-foreground">
            {t("Use “{action}” at the top right to create the first one.", {
              action: t("New pool"),
            })}
          </p>
        </div>
      ) : filteredPools.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-3 rounded-lg border border-hairline bg-sunken/40 px-6 py-10 text-center">
          <p className="text-sm font-medium">
            {t("No pools match the current filters.")}
          </p>
          {hasPoolFilters ? (
            <Button variant="outline" size="sm" onClick={clearPoolFilters}>
              {t("Clear filters")}
            </Button>
          ) : null}
        </div>
      ) : (
        <div className="overflow-x-auto rounded-xl border border-border/70 bg-card">
          <table
              aria-label={t("Proxy pools")}
              className="w-full min-w-[920px] table-fixed border-collapse text-sm"
            >
            <thead>
              <tr className="nh-table-head text-left">
                <th scope="col" className="w-[24%] px-4 py-2.5">{t("Proxy pool / selection rule")}</th>
                <th scope="col" className="w-[25%] px-4 py-2.5">{t("Proxy address (copy)")}</th>
                <th scope="col" className="w-[15%] px-4 py-2.5">{t("Runtime status")}</th>
                <th scope="col" className="w-[18%] px-4 py-2.5">{t("Today's usage / limit")}</th>
                <th scope="col" className="w-[18%] px-4 py-2.5 text-right">{t("Actions")}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border/60">
              {filteredPools.slice(0, visiblePoolCount).map((pool) => (
                <PoolRow
                  key={pool.id}
                  pool={pool}
                  ruleSets={ruleSets}
                  runtime={runtimes[pool.id]}
                  runtimeError={runtimeErrors[pool.id]}
                  usage={usages[pool.id]}
                  usageError={usageErrors[pool.id]}
                  busyAction={busyActions[pool.id]}
                  actionError={poolActionErrors[pool.id]}
                  deleting={deletingId === pool.id}
                  toggling={togglingId === pool.id}
                  onToggleEnabled={async () => {
                    setTogglingId(pool.id);
                    setActionError(null);
                    try {
                      const updated = await updatePool(pool.id, { enabled: !pool.enabled });
                      setPools((current) => current.map((item) => (item.id === updated.id ? updated : item)));
                    } catch (err) {
                      setActionError(err instanceof Error ? err.message : t("Failed to update pool"));
                    } finally {
                      setTogglingId(null);
                    }
                  }}
                  onPreview={() => setUrlState({ pool: pool.id })}
                  onConnections={() => setConnectionsTarget(pool)}
                  onRuntimeEvents={() => setEventsTarget(pool)}
                  onEditLimits={() => setLimitsTarget(pool)}
                  onEditSettings={() => setSettingsTarget(pool)}
                  onDelete={() => void handleDelete(pool)}
                  onApply={() => void handleRuntimeAction(pool, "apply")}
                  onRollback={() => void handleRuntimeAction(pool, "rollback")}
                  onStop={() => void handleRuntimeAction(pool, "stop")}
                />
              ))}
            </tbody>
          </table>
        </div>
      )}

      <CreatePoolDialog
        open={createOpen}
        initialExpression={draftQuery}
        ruleSets={ruleSets}
        onOpenChange={(next) => {
          setCreateOpen(next);
          if (!next) setDraftQuery("");
        }}
        savedQueries={savedQueries}
        onCreated={handleCreated}
      />
      <PoolPreviewDialog
        pool={previewTarget}
        onClose={() => setUrlState({ pool: "" })}
      />
      <PoolConnectionsDialog
        key={connectionsTarget?.id ?? "pool-connections"}
        pool={connectionsTarget}
        onClose={() => setConnectionsTarget(null)}
      />
      <PoolRuntimeEventsDialog
        pool={eventsTarget}
        onClose={() => setEventsTarget(null)}
      />
      <PoolSettingsDialog
        key={settingsTarget?.id ?? "pool-settings-dialog"}
        pool={settingsTarget}
        ruleSets={ruleSets}
        savedQueries={savedQueries}
        onClose={() => setSettingsTarget(null)}
        onSaved={() => {
          setSettingsTarget(null);
          void load();
        }}
      />
      <PoolLimitsDialog
        pool={limitsTarget}
        onClose={() => setLimitsTarget(null)}
        onSaved={() => {
          setLimitsTarget(null);
          void load();
        }}
      />
      <ConfirmDialog
        request={confirmRequest}
        onOpenChange={(open) => {
          if (!open) setConfirmRequest(null);
        }}
      />
    </div>
  );
}

function PoolRow({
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

const POOL_NODE_ID_CLAUSE_RE =
  /^id:([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$/i;

function parseManualPoolNodeIds(expr: string): string[] {
  const trimmed = expr.trim();
  if (!trimmed) return [];
  const parts = trimmed.split(/\s+OR\s+/i);
  const ids: string[] = [];
  for (const part of parts) {
    const match = POOL_NODE_ID_CLAUSE_RE.exec(part.trim());
    if (!match) return [];
    ids.push(match[1]);
  }
  return ids;
}

function encodeManualPoolNodeExpression(ids: string[]): string {
  return ids.map((id) => `id:${id}`).join(" OR ");
}

function PoolMemberSelector({
  idPrefix,
  open,
  expression,
  onExpressionChange,
  savedQueries,
  savedQueryId,
  onSelectSavedQuery,
  allowEmpty = false,
  queryHint,
}: {
  idPrefix: string;
  open: boolean;
  expression: string;
  onExpressionChange: (next: string) => void;
  savedQueries: SavedQuery[];
  savedQueryId: string;
  onSelectSavedQuery: (saved: SavedQuery | null) => void;
  allowEmpty?: boolean;
  queryHint: string;
}) {
  const manualIds = useMemo(() => parseManualPoolNodeIds(expression), [expression]);
  const [mode, setMode] = useState<"filter" | "manual">(() =>
    manualIds.length > 0 ? "manual" : "filter",
  );
  const [nodes, setNodes] = useState<ProxyNode[]>([]);
  const [loadingNodes, setLoadingNodes] = useState(false);
  const [loadedNodes, setLoadedNodes] = useState(false);

  useEffect(() => {
    if (!open || mode !== "manual" || loadedNodes) return;
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setLoadingNodes(true);
      listNodes({ limit: 500, sort: "latency", dir: "asc" })
        .then((res) => {
          if (!active) return;
          setNodes((res.nodes ?? []).filter((n) => n.enabled));
          setLoadedNodes(true);
        })
        .catch(() => {})
        .finally(() => {
          if (active) setLoadingNodes(false);
        });
    });
    return () => {
      active = false;
    };
  }, [open, mode, loadedNodes]);

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-xs font-medium text-fg">{t("Node membership")}</span>
        <div
          role="group"
          aria-label={t("Node membership")}
          className="inline-flex rounded-md border border-hairline bg-sunken/60 p-0.5 text-xs"
        >
          <button
            type="button"
            aria-pressed={mode === "filter"}
            onClick={() => setMode("filter")}
            className={cn(
              "rounded px-2.5 py-1 font-medium t-color",
              mode === "filter"
                ? "bg-surface text-fg shadow-xs"
                : "text-fg-secondary hover:text-fg",
            )}
          >
            {t("Filter by conditions")}
          </button>
          <button
            type="button"
            aria-pressed={mode === "manual"}
            onClick={() => setMode("manual")}
            className={cn(
              "rounded px-2.5 py-1 font-medium t-color",
              mode === "manual"
                ? "bg-surface text-fg shadow-xs"
                : "text-fg-secondary hover:text-fg",
            )}
          >
            {t("Select individual nodes")}
            {manualIds.length > 0 ? ` (${manualIds.length})` : ""}
          </button>
        </div>
      </div>

      {mode === "manual" ? (
        <NodeTransferPicker
          idPrefix={idPrefix}
          mode="manual"
          onModeChange={() => {}}
          nodes={nodes}
          loadingNodes={loadingNodes}
          selectedIds={manualIds}
          onSelectedIdsChange={(ids) => {
            onSelectSavedQuery(null);
            onExpressionChange(encodeManualPoolNodeExpression(ids));
          }}
          expression={expression}
          onExpressionChange={onExpressionChange}
          savedQueries={savedQueries}
          savedQueryId={savedQueryId}
          onSavedQueryIdChange={(id) =>
            onSelectSavedQuery(savedQueries.find((q) => q.id === id) ?? null)
          }
        />
      ) : (
        <div className="space-y-3">
          <PoolTagPicker
            expression={expression}
            onChange={(next) => {
              onSelectSavedQuery(null);
              onExpressionChange(next);
            }}
          />
          <details className="rounded-md border border-hairline bg-sunken/40 px-3 py-2">
            <summary className="cursor-pointer text-xs font-medium text-fg-secondary select-none">
              {t("Advanced query expression")}
            </summary>
            <div className="pt-2.5">
              <QueryExpressionField
                id={`${idPrefix}-expression`}
                label={t("Query expression")}
                value={expression}
                onChange={(next) => {
                  onSelectSavedQuery(null);
                  onExpressionChange(next);
                }}
                savedQueries={savedQueries}
                selectedSavedQueryId={savedQueryId}
                onSelectSavedQuery={onSelectSavedQuery}
                allowEmpty={allowEmpty}
                hint={queryHint}
              />
            </div>
          </details>
        </div>
      )}
    </div>
  );
}

function CreatePoolDialog({
  open,
  initialExpression = "",
  onOpenChange,
  ruleSets,
  savedQueries,
  onCreated,
}: {
  open: boolean;
  initialExpression?: string;
  onOpenChange: (open: boolean) => void;
  ruleSets: RouteRuleSet[];
  savedQueries: SavedQuery[];
  onCreated: () => void;
}) {
  const [name, setName] = useState("");
  const [savedId, setSavedId] = useState(MANUAL_QUERY);
  const [expression, setExpression] = useState(initialExpression);
  const [strategy, setStrategy] = useState<PoolStrategy>("url-test");
  const [lbStrategy, setLbStrategy] = useState<PoolLBStrategy>("sticky-sessions");
  const [routeRuleSetId, setRouteRuleSetId] = useState<string>(DEFAULT_RULE_SET);
  const [minTrust, setMinTrust] = useState<TrustClass>("T4");
  const [dailyQuota, setDailyQuota] = useState("");
  const [rateLimit, setRateLimit] = useState("");
  const [listenAddr, setListenAddr] = useState("0.0.0.0");
  const [listenPort, setListenPort] = useState("7890");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [enabled, setEnabled] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!open || !initialExpression) return;
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setSavedId(MANUAL_QUERY);
      setExpression(initialExpression);
    });
    return () => {
      active = false;
    };
  }, [open, initialExpression]);

  const reset = () => {
    setName("");
    setSavedId(MANUAL_QUERY);
    setExpression("");
    setStrategy("url-test");
    setLbStrategy("sticky-sessions");
    setRouteRuleSetId(DEFAULT_RULE_SET);
    setMinTrust("T4");
    setDailyQuota("");
    setRateLimit("");
    setListenAddr("0.0.0.0");
    setListenPort("7890");
    setUsername("");
    setPassword("");
    setEnabled(true);
    setSaving(false);
    setError(null);
  };

  const handleOpenChange = (next: boolean) => {
    if (!next) reset();
    onOpenChange(next);
  };

  const port = Number.parseInt(listenPort, 10);
  const portValid = Number.isFinite(port) && port >= 1 && port <= 65535;
  const quotaGiB = dailyQuota.trim() ? Number(dailyQuota) : 0;
  const quotaValid =
    !dailyQuota.trim() || (Number.isFinite(quotaGiB) && quotaGiB >= 0);
  const rateMbps = rateLimit.trim() ? Number(rateLimit) : 0;
  const rateValid =
    !rateLimit.trim() || (Number.isFinite(rateMbps) && rateMbps >= 0);
  const dailyQuotaBytes =
    quotaValid && quotaGiB > 0 ? Math.round(quotaGiB * 1024 ** 3) : 0;
  const rateLimitBps =
    rateValid && rateMbps > 0 ? Math.round((rateMbps * 1_000_000) / 8) : 0;
  const queryValid = savedId !== MANUAL_QUERY || expression.trim().length > 0;
  const canSubmit =
    Boolean(name.trim()) &&
    portValid &&
    quotaValid &&
    rateValid &&
    queryValid;

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault();
    if (!canSubmit) return;
    setSaving(true);
    setError(null);

    const input: CreatePoolInput = {
      name: name.trim(),
      strategy,
      minTrustClass: minTrust,
      listenPort: port,
      dailyQuotaBytes,
      rateLimitBps,
      enabled,
    };
    if (strategy === "load-balance") input.lbStrategy = lbStrategy;
    if (routeRuleSetId !== DEFAULT_RULE_SET) input.routeRuleSetId = routeRuleSetId;
    if (savedId !== MANUAL_QUERY) {
      input.savedQueryId = savedId;
    } else if (expression.trim()) {
      input.expression = expression.trim();
    }
    if (listenAddr.trim()) {
      input.listenAddr = listenAddr.trim();
    }
    if (username.trim()) {
      input.username = username.trim();
    }
    if (password.trim()) {
      input.password = password.trim();
    }

    try {
      await createPool(input);
      reset();
      onCreated();
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to create pool"));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent>
        <form onSubmit={(event) => void handleSubmit(event)}>
          <DialogHeader>
            <DialogTitle>{t("New pool")}</DialogTitle>
            <DialogDescription>
              {t("Exposes a credentialed gateway listener on the chosen port.")}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-5">
            <Field label={t("Name")} htmlFor="pool-name">
              <Input
                id="pool-name"
                value={name}
                onChange={(event) => setName(event.target.value)}
                placeholder="Family gateway"
                autoFocus
              />
            </Field>
            <PoolMemberSelector
              idPrefix="pool-create"
              open={open}
              expression={expression}
              onExpressionChange={setExpression}
              savedQueries={savedQueries}
              savedQueryId={savedId}
              onSelectSavedQuery={(saved) => setSavedId(saved ? saved.id : MANUAL_QUERY)}
              queryHint={t("Supported: src:<uuid>, proto:, vis:, trust:, tier:, enabled:, flag:blocked, tag:value, and id:<uuid>.")}
            />
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Strategy")} htmlFor="pool-strategy">
                <Select
                  value={strategy}
                  onValueChange={(value) => setStrategy(value as PoolStrategy)}
                >
                  <SelectTrigger id="pool-strategy" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {STRATEGY_OPTIONS.map((option) => (
                      <SelectItem key={option.value} value={option.value}>
                        {t(option.label)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              {strategy === "load-balance" ? (
                <Field label={t("Sticky / LB algorithm")} htmlFor="pool-lb-strategy">
                  <Select
                    value={lbStrategy || "sticky-sessions"}
                    onValueChange={(value) => setLbStrategy(value as PoolLBStrategy)}
                  >
                    <SelectTrigger id="pool-lb-strategy" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {LB_STRATEGY_OPTIONS.map((option) => (
                        <SelectItem key={option.value} value={option.value}>
                          {t(option.label)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
              ) : null}
              <Field label={t("Bound route rule set")} htmlFor="pool-rule-set">
                <Select value={routeRuleSetId} onValueChange={setRouteRuleSetId}>
                  <SelectTrigger id="pool-rule-set" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={DEFAULT_RULE_SET}>
                      {t("Follow default rule set")}
                    </SelectItem>
                    {ruleSets.map((rs) => (
                      <SelectItem key={rs.id} value={rs.id}>
                        {rs.isDefault ? `${rs.name} · ${t("Default")}` : rs.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field label={t("Minimum trust")} htmlFor="pool-min-trust">
                <Select
                  value={minTrust}
                  onValueChange={(value) => setMinTrust(value as TrustClass)}
                >
                  <SelectTrigger
                    id="pool-min-trust"
                    className="w-full"
                    aria-describedby="pool-min-trust-hint"
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {TRUST_OPTIONS.map((value) => (
                      <SelectItem key={value} value={value}>
                        {value}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <p
                  id="pool-min-trust-hint"
                  className="text-[11px] text-muted-foreground"
                >
                  {t("T0 strictest · T4 accepts all tiers")}
                </p>
              </Field>
              <Field label={t("Listen port")} htmlFor="pool-listen-port">
                <Input
                  id="pool-listen-port"
                  type="number"
                  min={1}
                  max={65535}
                  inputMode="numeric"
                  value={listenPort}
                  onChange={(event) => setListenPort(event.target.value)}
                  aria-invalid={listenPort.trim().length > 0 && !portValid}
                />
              </Field>
            </div>
            <Field label={t("Listen address")} htmlFor="pool-listen-addr">
              <Input
                id="pool-listen-addr"
                value={listenAddr}
                onChange={(event) => setListenAddr(event.target.value)}
                placeholder="0.0.0.0"
                className="font-mono text-sm"
              />
            </Field>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Proxy auth username (optional)")} htmlFor="pool-username">
                <Input
                  id="pool-username"
                  value={username}
                  onChange={(event) => setUsername(event.target.value)}
                  placeholder={t("Leave blank to generate automatically")}
                  className="font-mono text-sm"
                />
              </Field>
              <Field label={t("Proxy auth password (optional)")} htmlFor="pool-password">
                <Input
                  id="pool-password"
                  type="text"
                  value={password}
                  onChange={(event) => setPassword(event.target.value)}
                  placeholder={t("Leave blank to generate automatically")}
                  className="font-mono text-sm"
                />
              </Field>
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Daily quota (GiB)")} htmlFor="pool-daily-quota">
                <Input
                  id="pool-daily-quota"
                  type="number"
                  min={0}
                  step="any"
                  inputMode="decimal"
                  value={dailyQuota}
                  onChange={(event) => setDailyQuota(event.target.value)}
                  placeholder={t("0 = unlimited")}
                  aria-invalid={dailyQuota.trim().length > 0 && !quotaValid}
                  aria-describedby="pool-daily-quota-help"
                />
                <p
                  id="pool-daily-quota-help"
                  className={cn(
                    "text-xs",
                    quotaValid ? "text-muted-foreground" : "text-destructive",
                  )}
                >
                  {quotaValid
                    ? t("Leave empty or 0 for unlimited daily traffic.")
                    : t("Enter 0 or a positive number of GiB.")}
                </p>
              </Field>
              <Field label={t("Rate limit (Mbps)")} htmlFor="pool-rate-limit">
                <Input
                  id="pool-rate-limit"
                  type="number"
                  min={0}
                  step="any"
                  inputMode="decimal"
                  value={rateLimit}
                  onChange={(event) => setRateLimit(event.target.value)}
                  placeholder={t("0 = unlimited")}
                  aria-invalid={rateLimit.trim().length > 0 && !rateValid}
                  aria-describedby="pool-rate-limit-help"
                />
                <p
                  id="pool-rate-limit-help"
                  className={cn(
                    "text-xs",
                    rateValid ? "text-muted-foreground" : "text-destructive",
                  )}
                >
                  {rateValid
                    ? t("Leave empty or 0 for no rate limit.")
                    : t("Enter 0 or a positive number of Mbps.")}
                </p>
              </Field>
            </div>
            <label className="flex items-center gap-2 text-sm font-medium">
              <Checkbox
                checked={enabled}
                onCheckedChange={(checked) => setEnabled(checked === true)}
              />
              {t("Enable this pool after creation")}
            </label>
            <p className="flex items-start gap-2 rounded-md bg-warn-soft px-3 py-2 text-xs text-status-warning">
              <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
              {t("Binding to 0.0.0.0 exposes the gateway on every interface. Only do this when the port is firewalled to trusted clients.")}
            </p>
            {error ? (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            ) : null}
          </div>
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => handleOpenChange(false)}
            >{t("Cancel")}</Button>
            <Button
              type="submit"
              disabled={saving || !canSubmit}
              aria-busy={saving}
            >
              {saving ? (
                <Loader2 className="size-4 animate-spin" />
              ) : (
                <Plus className="size-4" />
              )}
              {t("Create pool")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function PoolPreviewDialog({
  pool,
  onClose,
}: {
  pool: Pool | null;
  onClose: () => void;
}) {
  const [preview, setPreview] = useState<PoolPreview | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [copiedField, setCopiedField] = useState<
    "username" | "password" | "config" | "socks5_auth" | "http_auth" | "export_env" | null
  >(null);
  const [revealed, setRevealed] = useState({
    username: false,
    password: false,
  });
  const [showRuntimeConfig, setShowRuntimeConfig] = useState(false);

  useEffect(() => {
    if (!pool) return;
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setLoading(true);
      setError(null);
      setPreview(null);
      setCopiedField(null);
      setRevealed({ username: false, password: false });
      previewPool(pool.id)
        .then((data) => {
          if (active) setPreview(data);
        })
        .catch((err: unknown) => {
          if (active)
            setError(
              err instanceof Error ? err.message : t("Failed to render preview"),
            );
        })
        .finally(() => {
          if (active) setLoading(false);
        });
    });
    return () => {
      active = false;
    };
  }, [pool]);

  useEffect(() => {
    if (!revealed.username && !revealed.password) return;
    const timer = window.setTimeout(() => {
      setRevealed({ username: false, password: false });
    }, 30_000);
    return () => window.clearTimeout(timer);
  }, [revealed]);

  const toggleReveal = (field: "username" | "password") => {
    setRevealed((current) => ({ ...current, [field]: !current[field] }));
  };

  const handleCopy = async (
    field: "username" | "password" | "config" | "socks5_auth" | "http_auth" | "export_env",
    value: string,
  ) => {
    if (!value) return;
    try {
      await copyToClipboard(value);
      setCopiedField(field);
      if (field === "username" || field === "password") {
        setRevealed((current) => ({ ...current, [field]: false }));
      }
      window.setTimeout(() => {
        setCopiedField((current) => (current === field ? null : current));
      }, 1800);
    } catch {
      setError(t("Could not copy to the clipboard."));
    }
  };

  return (
    <Dialog
      open={Boolean(pool)}
      onOpenChange={(open) => (!open ? onClose() : undefined)}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="truncate">{t("Preview · {name}", { name: pool?.name ?? "" })}</DialogTitle>
          <DialogDescription>
            {t("Gateway config rendered on demand from this pool's current selection and trust floor.")}
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4 py-4">
          <div className="flex items-start gap-2 rounded-md border badge-warning px-3 py-2 text-xs text-status-warning">
            <KeyRound className="mt-0.5 size-4 shrink-0" />
            <span>
              <span className="font-semibold">{t("Contains gateway credentials.")}</span>{" "}
              {t("The username and password below grant access to this pool's listener. Treat the preview as a secret and do not share it.")}
            </span>
          </div>

          {loading ? (
            <div className="space-y-2 py-2" aria-busy="true">
              <span role="status" className="sr-only">
                {t("Loading pool preview")}
              </span>
              {Array.from({ length: 8 }).map((_, index) => (
                <Skeleton key={index} className="h-3 w-full" />
              ))}
            </div>
          ) : error && !preview ? (
            <p role="alert" className="py-6 text-sm text-destructive">
              {error}
            </p>
          ) : preview ? (
            <>
              <div className="grid gap-3 sm:grid-cols-3">
                <PreviewStat
                  icon={Network}
                  label={t("Nodes")}
                  value={preview.nodeCount.toLocaleString()}
                />
                <PreviewStat
                  icon={Activity}
                  label={t("Strategy")}
                  value={strategyLabel(preview.strategy)}
                />
                <PreviewStat
                  icon={Server}
                  label={t("Listener")}
                  value={formatListen(preview.listenAddr, preview.listenPort)}
                />
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <Field label={t("Username")} htmlFor="pool-preview-username">
                  <div className="flex gap-2">
                    <Input
                      id="pool-preview-username"
                      readOnly
                      type={revealed.username ? "text" : "password"}
                      autoComplete="off"
                      value={preview.username}
                      className="font-mono text-xs"
                      onFocus={(event) => event.currentTarget.select()}
                    />
                    <IconTooltip
                      label={
                        revealed.username
                          ? t("Hide gateway username")
                          : t("Show gateway username")
                      }
                    >
                      <Button
                        type="button"
                        variant="outline"
                        size="icon"
                        onClick={() => toggleReveal("username")}
                        aria-label={
                          revealed.username
                            ? t("Hide gateway username")
                            : t("Show gateway username")
                        }
                        aria-pressed={revealed.username}
                      >
                        {revealed.username ? (
                          <EyeOff className="size-4" />
                        ) : (
                          <Eye className="size-4" />
                        )}
                      </Button>
                    </IconTooltip>
                    <IconTooltip label={t("Copy gateway username")}>
                      <Button
                        type="button"
                        variant="outline"
                        size="icon"
                        onClick={() =>
                          void handleCopy("username", preview.username)
                        }
                        aria-label={t("Copy gateway username")}
                      >
                        {copiedField === "username" ? (
                          <Check className="size-4" />
                        ) : (
                          <Copy className="size-4" />
                        )}
                      </Button>
                    </IconTooltip>
                  </div>
                </Field>
                <Field label={t("Password")} htmlFor="pool-preview-password">
                  <div className="flex gap-2">
                    <Input
                      id="pool-preview-password"
                      readOnly
                      type={revealed.password ? "text" : "password"}
                      autoComplete="off"
                      value={preview.password}
                      className="font-mono text-xs"
                      onFocus={(event) => event.currentTarget.select()}
                    />
                    <IconTooltip
                      label={
                        revealed.password
                          ? t("Hide gateway password")
                          : t("Show gateway password")
                      }
                    >
                      <Button
                        type="button"
                        variant="outline"
                        size="icon"
                        onClick={() => toggleReveal("password")}
                        aria-label={
                          revealed.password
                            ? t("Hide gateway password")
                            : t("Show gateway password")
                        }
                        aria-pressed={revealed.password}
                      >
                        {revealed.password ? (
                          <EyeOff className="size-4" />
                        ) : (
                          <Eye className="size-4" />
                        )}
                      </Button>
                    </IconTooltip>
                    <IconTooltip label={t("Copy gateway password")}>
                      <Button
                        type="button"
                        variant="outline"
                        size="icon"
                        onClick={() =>
                          void handleCopy("password", preview.password)
                        }
                        aria-label={t("Copy gateway password")}
                      >
                        {copiedField === "password" ? (
                          <Check className="size-4" />
                        ) : (
                          <Copy className="size-4" />
                        )}
                      </Button>
                    </IconTooltip>
                  </div>
                </Field>
              </div>
              <div className="space-y-2 rounded-lg border border-border/70 bg-muted/20 p-3">
                <p className="text-xs font-medium text-foreground">
                  {t("One-click copy of the proxy URL including credentials")}
                </p>
                <div className="flex flex-wrap gap-2">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="font-mono text-xs"
                    onClick={() =>
                      void handleCopy(
                        "socks5_auth",
                        `socks5://${preview.username}:${preview.password}@${clientConnectHost(preview.listenAddr)}:${preview.listenPort}`
                      )
                    }
                  >
                    {copiedField === "socks5_auth" ? (
                      <Check className="mr-1.5 size-3.5 text-status-success" />
                    ) : (
                      <Copy className="mr-1.5 size-3.5" />
                    )}
                    {copiedField === "socks5_auth"
                    ? t("Copied SOCKS5 URL")
                    : t("Copy full SOCKS5 URL")}
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="font-mono text-xs"
                    onClick={() =>
                      void handleCopy(
                        "http_auth",
                        `http://${preview.username}:${preview.password}@${clientConnectHost(preview.listenAddr)}:${preview.listenPort}`
                      )
                    }
                  >
                    {copiedField === "http_auth" ? (
                      <Check className="mr-1.5 size-3.5 text-status-success" />
                    ) : (
                      <Copy className="mr-1.5 size-3.5" />
                    )}
                    {copiedField === "http_auth"
                    ? t("Copied HTTP URL")
                    : t("Copy full HTTP URL")}
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="font-mono text-xs"
                    onClick={() =>
                      void handleCopy(
                        "export_env",
                        `export http_proxy=http://${preview.username}:${preview.password}@${clientConnectHost(preview.listenAddr)}:${preview.listenPort} https_proxy=http://${preview.username}:${preview.password}@${clientConnectHost(preview.listenAddr)}:${preview.listenPort}`
                      )
                    }
                  >
                    {copiedField === "export_env" ? (
                      <Check className="mr-1.5 size-3.5 text-status-success" />
                    ) : (
                      <Copy className="mr-1.5 size-3.5" />
                    )}
                    {copiedField === "export_env"
                    ? t("Copied terminal command")
                    : t("Copy terminal export command")}
                  </Button>
                </div>
              </div>
              <p className="text-xs text-muted-foreground">
                {t("Credentials are masked by default, hide again 30 seconds after you reveal them, and re-mask after copying.")}
              </p>

              <div className="space-y-2 rounded-lg border border-border/70 bg-muted/15 p-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="space-y-0.5">
                    <p className="text-xs font-medium text-foreground">
                      {t("Gateway daemon runtime config (Mihomo)")}
                    </p>
                    <p className="text-[11px] text-muted-foreground">
                      {t("Executed internally by the local proxy-pool gateway process — not a client subscription.")}
                    </p>
                  </div>
                  <div className="flex items-center gap-1.5">
                    <Button
                      type="button"
                      variant="outline"
                      size="xs"
                      onClick={() => void handleCopy("config", preview?.content ?? "")}
                      disabled={loading || !preview?.content}
                    >
                      {copiedField === "config" ? (
                        <Check className="size-3.5" />
                      ) : (
                        <Copy className="size-3.5" />
                      )}
                      {copiedField === "config" ? t("Copied") : t("Copy config")}
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      size="xs"
                      onClick={() => setShowRuntimeConfig((cur) => !cur)}
                    >
                      {showRuntimeConfig ? t("Hide YAML") : t("Inspect YAML")}
                    </Button>
                  </div>
                </div>

                {showRuntimeConfig ? (
                  <>
                    <div className="max-h-[40vh] min-h-32 overflow-auto rounded-md border bg-background/80">
                      <pre className="whitespace-pre p-3 font-mono text-xs leading-relaxed">
                        {preview.content || t("(empty config)")}
                      </pre>
                    </div>
                    <p className="text-[11px] text-muted-foreground">
                      {preview.content
                        ? t("{count} characters", { count: preview.content.length.toLocaleString() })
                        : "—"}
                      {error ? ` · ${error}` : ""}
                    </p>
                  </>
                ) : null}
              </div>
            </>
          ) : null}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>{t("Close")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function PoolSettingsDialog({
  pool,
  ruleSets,
  savedQueries,
  onClose,
  onSaved,
}: {
  pool: Pool | null;
  ruleSets: RouteRuleSet[];
  savedQueries: SavedQuery[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const [name, setName] = useState(pool?.name ?? "");
  const [savedId, setSavedId] = useState(pool?.savedQueryId ? pool.savedQueryId : MANUAL_QUERY);
  const [expression, setExpression] = useState(pool?.expression ?? "");
  const [strategy, setStrategy] = useState<PoolStrategy>(pool?.strategy ?? "url-test");
  const [lbStrategy, setLbStrategy] = useState<PoolLBStrategy>(
    pool?.lbStrategy || "sticky-sessions",
  );
  const [routeRuleSetId, setRouteRuleSetId] = useState<string>(
    pool?.routeRuleSetId || DEFAULT_RULE_SET,
  );
  const [minTrust, setMinTrust] = useState<TrustClass>(pool?.minTrustClass ?? "T4");
  const [listenAddr, setListenAddr] = useState(pool?.listenAddr ?? "0.0.0.0");
  const [listenPort, setListenPort] = useState(String(pool?.listenPort ?? 7890));
  const [username, setUsername] = useState(pool?.username ?? "");
  const [password, setPassword] = useState("");
  const [clearPassword, setClearPassword] = useState(false);
  const [enabled, setEnabled] = useState(pool?.enabled ?? true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const port = Number.parseInt(listenPort, 10);
  const portValid = Number.isFinite(port) && port >= 1 && port <= 65535;
  const addrValid = listenAddr.trim().length > 0;
  const canSubmit = Boolean(pool && name.trim() && portValid && addrValid);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (!pool || !canSubmit || saving) return;
    setSaving(true);
    setError(null);
    try {
      const payload: UpdatePoolInput = {
        name: name.trim(),
        strategy,
        minTrustClass: minTrust,
        listenAddr: listenAddr.trim(),
        listenPort: port,
        username: username.trim(),
        enabled,
        lbStrategy: strategy === "load-balance" ? lbStrategy : "",
        routeRuleSetId: routeRuleSetId === DEFAULT_RULE_SET ? "" : routeRuleSetId,
      };
      if (clearPassword) {
        payload.password = "";
      } else if (password.trim()) {
        payload.password = password.trim();
      }
      if (savedId !== MANUAL_QUERY) {
        payload.savedQueryId = savedId;
      } else {
        payload.expression = expression.trim();
      }
      await updatePool(pool.id, payload);
      onSaved();
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to update pool"));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog open={Boolean(pool)} onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent>
        <form onSubmit={(event) => void submit(event)}>
          <DialogHeader>
            <DialogTitle>{t("Pool settings")}</DialogTitle>
            <DialogDescription>
              {t("Edit membership filters, listener binding, and pool options.")}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-5">
            <Field label={t("Name")} htmlFor="pool-settings-name">
              <Input
                id="pool-settings-name"
                value={name}
                onChange={(event) => setName(event.target.value)}
                autoFocus
              />
            </Field>
            <PoolMemberSelector
              idPrefix="pool-settings"
              open={Boolean(pool)}
              expression={expression}
              onExpressionChange={setExpression}
              savedQueries={savedQueries}
              savedQueryId={savedId}
              onSelectSavedQuery={(saved) => setSavedId(saved ? saved.id : MANUAL_QUERY)}
              allowEmpty
              queryHint={t("Leave empty to match all eligible nodes, or pick a saved query snapshot.")}
            />
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Strategy")} htmlFor="pool-settings-strategy">
                <Select value={strategy} onValueChange={(value) => setStrategy(value as PoolStrategy)}>
                  <SelectTrigger id="pool-settings-strategy" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {STRATEGY_OPTIONS.map((option) => (
                      <SelectItem key={option.value} value={option.value}>
                        {t(option.label)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              {strategy === "load-balance" ? (
                <Field label={t("Sticky / LB algorithm")} htmlFor="pool-settings-lb-strategy">
                  <Select
                    value={lbStrategy || "sticky-sessions"}
                    onValueChange={(value) => setLbStrategy(value as PoolLBStrategy)}
                  >
                    <SelectTrigger id="pool-settings-lb-strategy" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {LB_STRATEGY_OPTIONS.map((option) => (
                        <SelectItem key={option.value} value={option.value}>
                          {t(option.label)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
              ) : null}
              <Field label={t("Bound route rule set")} htmlFor="pool-settings-rule-set">
                <Select value={routeRuleSetId} onValueChange={setRouteRuleSetId}>
                  <SelectTrigger id="pool-settings-rule-set" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={DEFAULT_RULE_SET}>
                      {t("Follow default rule set")}
                    </SelectItem>
                    {ruleSets.map((rs) => (
                      <SelectItem key={rs.id} value={rs.id}>
                        {rs.isDefault ? `${rs.name} · ${t("Default")}` : rs.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field label={t("Min trust")} htmlFor="pool-settings-trust">
                <Select value={minTrust} onValueChange={(value) => setMinTrust(value as TrustClass)}>
                  <SelectTrigger id="pool-settings-trust" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {TRUST_OPTIONS.map((trust) => (
                      <SelectItem key={trust} value={trust}>{trust}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field label={t("Listen port")} htmlFor="pool-settings-listen-port">
                <Input
                  id="pool-settings-listen-port"
                  type="number"
                  min={1}
                  max={65535}
                  inputMode="numeric"
                  value={listenPort}
                  onChange={(event) => setListenPort(event.target.value)}
                  aria-invalid={listenPort.trim().length > 0 && !portValid}
                />
              </Field>
            </div>
            <Field label={t("Listen address")} htmlFor="pool-settings-listen-addr">
              <Input
                id="pool-settings-listen-addr"
                value={listenAddr}
                onChange={(event) => setListenAddr(event.target.value)}
                placeholder="0.0.0.0"
                aria-invalid={!addrValid}
              />
            </Field>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Proxy auth username (blank to generate)")} htmlFor="pool-settings-username">
                <Input
                  id="pool-settings-username"
                  value={username}
                  onChange={(event) => setUsername(event.target.value)}
                  placeholder={t("Leave blank to generate automatically")}
                  className="font-mono text-sm"
                />
              </Field>
              <Field label={t("Proxy auth password")} htmlFor="pool-settings-password">
                <Input
                  id="pool-settings-password"
                  type="password"
                  value={password}
                  onChange={(event) => {
                    setPassword(event.target.value);
                    if (event.target.value) setClearPassword(false);
                  }}
                  placeholder={
                    pool?.hasCustomPassword
                      ? t("Leave blank to keep the current password")
                      : t("Leave blank to auto-generate")
                  }
                  className="font-mono text-sm"
                  autoComplete="new-password"
                />
              </Field>
            </div>
            {pool?.hasCustomPassword ? (
              <label className="flex min-h-9 cursor-pointer items-center gap-2 text-xs text-muted-foreground">
                <Checkbox
                  checked={clearPassword}
                  onCheckedChange={(checked) => {
                    setClearPassword(checked === true);
                    if (checked === true) setPassword("");
                  }}
                />
                {t("Clear the custom password")}
              </label>
            ) : null}
            <label htmlFor="pool-settings-enabled" className="flex min-h-11 cursor-pointer items-center gap-2 text-sm">
              <Checkbox
                id="pool-settings-enabled"
                checked={enabled}
                onCheckedChange={(checked) => setEnabled(checked === true)}
              />
              {t("Pool enabled")}
            </label>
            <p className="rounded-md bg-warn-soft px-3 py-2 text-xs text-status-warning">
              {t("Apply the pool after changing filters, listener, strategy, trust or max nodes for the running listener to use them.")}
            </p>
            {error ? <p role="alert" className="text-sm text-destructive">{error}</p> : null}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>{t("Cancel")}</Button>
            <Button type="submit" disabled={saving || !canSubmit} aria-busy={saving}>
              {saving ? <Loader2 className="size-4 animate-spin" /> : <Pencil className="size-4" />}
              {t("Save changes")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function PoolLimitsDialog({
  pool,
  onClose,
  onSaved,
}: {
  pool: Pool | null;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [quotaGiB, setQuotaGiB] = useState("");
  const [rateMbps, setRateMbps] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!pool) return;
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setQuotaGiB(
        pool.dailyQuotaBytes > 0 ? String(pool.dailyQuotaBytes / 1024 ** 3) : "",
      );
      setRateMbps(
        pool.rateLimitBps > 0 ? String((pool.rateLimitBps * 8) / 1_000_000) : "",
      );
      setSaving(false);
      setError(null);
    });
    return () => {
      active = false;
    };
  }, [pool]);

  const quota = quotaGiB.trim() ? Number(quotaGiB) : 0;
  const rate = rateMbps.trim() ? Number(rateMbps) : 0;
  const quotaValid = !quotaGiB.trim() || (Number.isFinite(quota) && quota >= 0);
  const rateValid = !rateMbps.trim() || (Number.isFinite(rate) && rate >= 0);
  const canSubmit = Boolean(pool) && quotaValid && rateValid && !saving;

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (!pool || !canSubmit) return;
    setSaving(true);
    setError(null);
    try {
      await updatePoolLimits(pool.id, {
        dailyQuotaBytes: quota > 0 ? Math.round(quota * 1024 ** 3) : 0,
        rateLimitBps: rate > 0 ? Math.round((rate * 1_000_000) / 8) : 0,
      });
      onSaved();
    } catch (err) {
      setError(errorMessage(err, t("Failed to update pool limits")));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog
      open={Boolean(pool)}
      onOpenChange={(open) => (!open ? onClose() : undefined)}
    >
      <DialogContent>
        <form onSubmit={(event) => void submit(event)}>
          <DialogHeader>
            <DialogTitle className="truncate">
              {t("Limits · {name}", { name: pool?.name ?? "" })}
            </DialogTitle>
            <DialogDescription>
              {t("Daily quota and approximate rate limit apply per inbound credential. Leave empty or use 0 for unlimited.")}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-5">
            <Field label={t("Daily quota (GiB)")} htmlFor="pool-limits-quota">
              <Input
                id="pool-limits-quota"
                type="number"
                min={0}
                step="0.01"
                inputMode="decimal"
                value={quotaGiB}
                onChange={(event) => setQuotaGiB(event.target.value)}
                placeholder={t("Unlimited")}
                aria-invalid={!quotaValid}
              />
            </Field>
            <Field label={t("Rate limit (Mbps)")} htmlFor="pool-limits-rate">
              <Input
                id="pool-limits-rate"
                type="number"
                min={0}
                step="0.01"
                inputMode="decimal"
                value={rateMbps}
                onChange={(event) => setRateMbps(event.target.value)}
                placeholder={t("Unlimited")}
                aria-invalid={!rateValid}
              />
            </Field>
            <p className="text-xs text-muted-foreground">
              {t("Current: {current}. The gateway daemon reads new limits on its next poll; existing connections may keep running until the next quota/rate check.", { current: pool ? `${formatQuota(pool.dailyQuotaBytes)} / ${formatRate(pool.rateLimitBps)}` : "—" })}
            </p>
            {error ? (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            ) : null}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>{t("Cancel")}</Button>
            <Button type="submit" disabled={!canSubmit} aria-busy={saving}>
              {saving ? (
                <Loader2 className="size-4 animate-spin" />
              ) : (
                <Settings2 className="size-4" />
              )}
              Save limits
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function escapeCsvCell(raw: string | undefined | null) {
  const value = raw ?? "";
  const safe = /^[=+\-@\t\r]/.test(value) ? `'${value}` : value;
  return `"${safe.replace(/"/g, '""')}"`;
}

function PoolConnectionsDialog({
  pool,
  onClose,
}: {
  pool: Pool | null;
  onClose: () => void;
}) {
  const [limit, setLimit] = useState<number>(50);
  const [connections, setConnections] = useState<PoolConnectionLog[]>([]);
  const [loadedPoolId, setLoadedPoolId] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [connSearch, setConnSearch] = useState("");
  const [connStateFilter, setConnStateFilter] = useState<"all" | "active" | "closed">("all");
  const [liveRefresh, setLiveRefresh] = useState(false);

  const poolId = pool?.id;

  useEffect(() => {
    if (!poolId) return;
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setLoading(true);
      setError(null);
      listPoolConnections(poolId, limit)
        .then((data) => {
          if (active) {
            setConnections(data.connections ?? []);
            setLoadedPoolId(poolId);
          }
        })
        .catch((err: unknown) => {
          if (active) {
            setError(
              err instanceof Error ? err.message : t("Failed to load connections"),
            );
          }
        })
        .finally(() => {
          if (active) setLoading(false);
        });
    });
    return () => {
      active = false;
    };
  }, [poolId, limit, reloadKey]);

  useEffect(() => {
    if (!poolId || !liveRefresh) return;
    const timer = window.setInterval(() => {
      if (!document.hidden) setReloadKey((key) => key + 1);
    }, 3000);
    return () => window.clearInterval(timer);
  }, [poolId, liveRefresh]);

  const ready = !loading && loadedPoolId === poolId;
  const visibleConnections = useMemo(
    () => (ready ? connections : []),
    [ready, connections],
  );
  const filteredConnections = useMemo(() => {
    const needle = connSearch.trim().toLocaleLowerCase();
    return visibleConnections.filter((connection) => {
      if (connStateFilter === "active" && !connection.active) return false;
      if (connStateFilter === "closed" && connection.active) return false;
      if (needle) {
        const haystack = `${connection.username} ${connection.connectionId}`.toLocaleLowerCase();
        if (!haystack.includes(needle)) return false;
      }
      return true;
    });
  }, [visibleConnections, connSearch, connStateFilter]);
  const hasConnFilters = connSearch.trim() !== "" || connStateFilter !== "all";
  const activeCount = filteredConnections.filter(
    (connection) => connection.active,
  ).length;
  const reportedBytes = filteredConnections.reduce(
    (total, connection) =>
      total +
      (Number.isFinite(connection.totalBytes) ? connection.totalBytes : 0),
    0,
  );

  const exportConnectionsCsv = () => {
    if (filteredConnections.length === 0) return;
    const header = [
      "connection_id",
      "username",
      "state",
      "started_at",
      "last_seen_at",
      "ended_at",
      "upload_bytes",
      "download_bytes",
      "total_bytes",
    ].join(",");
    const rows = filteredConnections.map((c) =>
      [
        escapeCsvCell(c.connectionId),
        escapeCsvCell(c.username),
        escapeCsvCell(c.active ? "active" : "closed"),
        escapeCsvCell(c.startedAt),
        escapeCsvCell(c.lastSeenAt),
        escapeCsvCell(c.endedAt ?? ""),
        String(c.uploadBytes),
        String(c.downloadBytes),
        String(c.totalBytes),
      ].join(","),
    );
    const csv = [header, ...rows].join("\n");
    const blob = new Blob([csv], { type: "text/csv;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `${(pool?.name ?? "pool").replace(/[^A-Za-z0-9_-]+/g, "-")}-connections.csv`;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <Dialog
      open={Boolean(pool)}
      onOpenChange={(open) => (!open ? onClose() : undefined)}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="truncate">
            {t("Connections · {name}", { name: pool?.name ?? "" })}
          </DialogTitle>
          <DialogDescription>
            {t("Recent connections reported by this pool's gateway controller.")}
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-4 py-2">
          {poolId ? (
            <PoolSpeedChart
              key={poolId}
              poolId={poolId}
              liveRefresh={liveRefresh}
              reloadKey={reloadKey}
            />
          ) : null}
          <div className="flex flex-wrap items-end justify-between gap-3">
            <div className="flex flex-wrap items-end gap-2">
              <div className="space-y-1.5">
                <label
                  htmlFor="pool-connections-limit"
                  className="text-xs font-medium text-muted-foreground"
                >
                  {t("Rows")}
                </label>
                <Select
                  value={String(limit)}
                  onValueChange={(value) => setLimit(Number(value))}
                >
                  <SelectTrigger
                    id="pool-connections-limit"
                    className="h-8 w-24"
                    aria-label={t("Number of connections to show")}
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {CONNECTION_LIMIT_OPTIONS.map((value) => (
                      <SelectItem key={value} value={String(value)}>
                        {value}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="relative min-w-44">
                <Search
                  className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground"
                  aria-hidden="true"
                />
                <Input
                  value={connSearch}
                  onChange={(event) => setConnSearch(event.target.value)}
                  placeholder={t("Filter user / ID…")}
                  aria-label={t("Filter connections")}
                  className="h-8 pl-8 text-xs"
                />
              </div>
              <Select
                value={connStateFilter}
                onValueChange={(value) =>
                  setConnStateFilter(value as "all" | "active" | "closed")
                }
              >
                <SelectTrigger className="h-8 w-28 text-xs" aria-label={t("Filter by connection state")}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">{t("All states")}</SelectItem>
                  <SelectItem value="active">{t("active")}</SelectItem>
                  <SelectItem value="closed">{t("closed")}</SelectItem>
                </SelectContent>
              </Select>
              <Button
                variant={liveRefresh ? "secondary" : "outline"}
                size="sm"
                onClick={() => setLiveRefresh((current) => !current)}
                aria-pressed={liveRefresh}
              >
                <Activity className={cn("size-4", liveRefresh && "text-status-success")} />
                {liveRefresh ? t("Live (3s)") : t("Live")}
              </Button>
              <Button
                variant="outline"
                size="sm"
                onClick={() => setReloadKey((key) => key + 1)}
                disabled={loading}
                aria-label={t("Reload connections")}
              >
                <RefreshCw
                  className={cn("size-4", loading && "animate-spin")}
                  aria-hidden="true"
                />
                {t("Reload")}
              </Button>
              <Button
                variant="outline"
                size="sm"
                onClick={exportConnectionsCsv}
                disabled={filteredConnections.length === 0}
              >
                <Download className="size-4" aria-hidden="true" />
                {t("Export CSV")}
              </Button>
            </div>
            <p className="text-xs text-muted-foreground" aria-live="polite">
              {error
                ? t("Unavailable")
                : !ready
                  ? t("Loading…")
                  : t("{shown} shown · {active} active · {bytes} reported", {
                      shown: filteredConnections.length.toLocaleString(),
                      active: activeCount.toLocaleString(),
                      bytes: formatBytes(reportedBytes),
                    })}
            </p>
          </div>

          <div className="flex items-start gap-2 rounded-md border border-border bg-muted px-3 py-2 text-xs text-muted-foreground">
            <Info
              className="mt-0.5 size-3.5 shrink-0 text-muted-foreground"
              aria-hidden="true"
            />
            <span>
              {t("Logs are sampled from gateway controller snapshots, so connections shorter than a sampling interval may be missing.")}
            </span>
          </div>

          {!ready && !error ? (
            <div className="space-y-2" aria-busy="true">
              <span role="status" className="sr-only">
                {t("Loading connections")}
              </span>
              {Array.from({ length: 6 }).map((_, index) => (
                <Skeleton key={index} className="h-10 w-full" />
              ))}
            </div>
          ) : error ? (
            <div
              role="alert"
              className="flex flex-col gap-3 rounded-lg border border-destructive/30 bg-destructive/5 p-4 sm:flex-row sm:items-center sm:justify-between"
            >
              <div className="flex items-start gap-2">
                <AlertTriangle
                  className="mt-0.5 size-4 shrink-0 text-destructive"
                  aria-hidden="true"
                />
                <div>
                  <p className="font-medium text-destructive">
                    {t("Could not load connections")}
                  </p>
                  <p className="text-xs text-muted-foreground">{error}</p>
                </div>
              </div>
              <Button
                variant="outline"
                size="sm"
                onClick={() => setReloadKey((key) => key + 1)}
              >{t("Retry")}</Button>
            </div>
          ) : visibleConnections.length === 0 ? (
            <div className="flex flex-col items-center justify-center gap-2 rounded-lg border border-hairline bg-sunken/40 px-6 py-12 text-center">
              <Cable
                className="size-6 text-muted-foreground"
                aria-hidden="true"
              />
              <p className="text-sm font-medium">{t("No recent connections")}</p>
              <p className="max-w-md text-xs text-muted-foreground">
                {t("The controller has not reported any connections for this pool in the recent window. New connections appear after the next controller snapshot.")}
              </p>
            </div>
          ) : filteredConnections.length === 0 ? (
            <div className="flex flex-col items-center justify-center gap-2 rounded-lg border border-hairline bg-sunken/40 px-6 py-10 text-center">
              <p className="text-sm font-medium">
                {t("No connections match the current filters.")}
              </p>
              {hasConnFilters ? (
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    setConnSearch("");
                    setConnStateFilter("all");
                  }}
                >
                  {t("Clear filters")}
                </Button>
              ) : null}
            </div>
          ) : (
            <div className="max-h-[50vh] overflow-auto rounded-lg border">
              <table
                className="w-full min-w-[880px] border-collapse text-left text-xs"
                aria-label={t("Recent connections for {name}", { name: pool?.name ?? t("pool") })}
              >
                <caption className="sr-only">{t("Recent gateway connections sampled from controller snapshots.")}</caption>
                <thead className="sticky top-0 z-10 bg-muted">
                  <tr className="text-xs  text-muted-foreground">
                    <th scope="col" className="px-3 py-2 font-medium">{t("Username")}</th>
                    <th scope="col" className="px-3 py-2 font-medium">
                      {t("State")}
                    </th>
                    <th scope="col" className="px-3 py-2 font-medium">
                      {t("Started")}
                    </th>
                    <th scope="col" className="px-3 py-2 font-medium">
                      {t("Last seen")}
                    </th>
                    <th scope="col" className="px-3 py-2 font-medium">
                      {t("Ended")}
                    </th>
                    <th
                      scope="col"
                      className="px-3 py-2 text-right font-medium"
                    >{t("Upload")}</th>
                    <th
                      scope="col"
                      className="px-3 py-2 text-right font-medium"
                    >{t("Download")}</th>
                    <th
                      scope="col"
                      className="px-3 py-2 text-right font-medium"
                    >{t("Total")}</th>
                  </tr>
                </thead>
                <tbody>
                  {filteredConnections.map((connection) => (
                    <tr
                      key={connection.connectionId}
                      className="border-t align-top"
                    >
                      <td className="px-3 py-2">
                        <span
                          className="block max-w-56 truncate font-medium"
                          title={connection.username || "—"}
                        >
                          {connection.username || "—"}
                        </span>
                      </td>
                      <td className="px-3 py-2">
                        <Badge
                          variant="outline"
                          className={cn(
                            "capitalize",
                            connection.active
                              ? "badge-success"
                              : "border-border text-muted-foreground",
                          )}
                        >
                          {connection.active ? t("active") : t("closed")}
                        </Badge>
                      </td>
                      <td className="whitespace-nowrap px-3 py-2 text-muted-foreground">
                        {formatDateTime(connection.startedAt)}
                      </td>
                      <td className="whitespace-nowrap px-3 py-2 text-muted-foreground">
                        {formatDateTime(connection.lastSeenAt)}
                      </td>
                      <td className="whitespace-nowrap px-3 py-2 text-muted-foreground">
                        {formatDateTime(connection.endedAt)}
                      </td>
                      <td className="whitespace-nowrap px-3 py-2 text-right font-mono tabular-nums">
                        {formatBytes(connection.uploadBytes)}
                      </td>
                      <td className="whitespace-nowrap px-3 py-2 text-right font-mono tabular-nums">
                        {formatBytes(connection.downloadBytes)}
                      </td>
                      <td className="whitespace-nowrap px-3 py-2 text-right font-mono font-medium tabular-nums">
                        {formatBytes(connection.totalBytes)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={onClose}>{t("Close")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function runtimeEventBadgeClass(status: PoolRuntimeEvent["status"]) {
  switch (status) {
    case "active":
      return "badge-success";
    case "error":
      return "badge-danger";
    case "pending":
    case "stopping":
      return "badge-warning";
    case "stopped":
      return "border-border text-muted-foreground";
  }
}

function runtimeActionLabel(action: PoolRuntimeAction) {
  switch (action) {
    case "apply":
      return t("Apply");
    case "rollback":
      return t("Rollback");
    case "stop":
      return t("Stop");
  }
}

function PoolRuntimeEventsDialog({
  pool,
  onClose,
}: {
  pool: Pool | null;
  onClose: () => void;
}) {
  const [events, setEvents] = useState<PoolRuntimeEvent[]>([]);
  const [loadedPoolId, setLoadedPoolId] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [reloadKey, setReloadKey] = useState(0);

  const poolId = pool?.id;

  useEffect(() => {
    if (!poolId) return;
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setLoading(true);
      setError(null);
      listPoolRuntimeEvents({ poolId, limit: 50 })
        .then((data) => {
          if (active) {
            setEvents(data.events ?? []);
            setLoadedPoolId(poolId);
          }
        })
        .catch((err: unknown) => {
          if (active) {
            setError(
              err instanceof Error ? err.message : t("Failed to load runtime events"),
            );
          }
        })
        .finally(() => {
          if (active) setLoading(false);
        });
    });
    return () => {
      active = false;
    };
  }, [poolId, reloadKey]);

  const visibleEvents = !loading && loadedPoolId === poolId ? events : [];

  return (
    <Dialog
      open={Boolean(pool)}
      onOpenChange={(open) => (!open ? onClose() : undefined)}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="truncate">
            {t("Runtime events · {name}", { name: pool?.name ?? "" })}
          </DialogTitle>
          <DialogDescription>
            {t("Recent gateway apply, rollback, stop and reconciler transitions for this pool.")}
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-4 py-2">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs text-muted-foreground">
              {t("{count} events", { count: visibleEvents.length })}
            </span>
            <Button
              variant="outline"
              size="sm"
              onClick={() => setReloadKey((key) => key + 1)}
              disabled={loading}
              aria-label={t("Reload runtime events")}
            >
              <RefreshCw className={cn("size-4", loading && "animate-spin")} />
              {t("Refresh")}
            </Button>
          </div>

          {error ? (
            <div className="rounded-lg border border-destructive/30 bg-destructive/5 px-4 py-3 text-sm text-destructive">
              <p className="font-medium">{t("Could not load runtime events")}</p>
              <p className="mt-1 text-xs">{error}</p>
            </div>
          ) : loading && loadedPoolId !== poolId ? (
            <div className="space-y-2">
              {Array.from({ length: 4 }).map((_, index) => (
                <Skeleton key={index} className="h-10 w-full" />
              ))}
            </div>
          ) : visibleEvents.length === 0 ? (
            <div className="rounded-lg border border-hairline bg-sunken/40 px-4 py-8 text-center">
              <p className="font-medium">{t("No runtime events recorded yet")}</p>
              <p className="mt-1 text-xs text-muted-foreground">
                {t("Apply, roll back, or stop this pool's gateway runtime to record lifecycle history.")}
              </p>
            </div>
          ) : (
            <div className="overflow-x-auto rounded-lg border">
              <table aria-label={t("Runtime events")} className="w-full text-left text-xs">
                <thead className="bg-muted/50 text-muted-foreground">
                  <tr>
                    <th scope="col" className="px-3 py-2 font-medium">{t("Time")}</th>
                    <th scope="col" className="px-3 py-2 font-medium">{t("Action")}</th>
                    <th scope="col" className="px-3 py-2 font-medium">{t("Status")}</th>
                    <th scope="col" className="px-3 py-2 font-medium">{t("Version")}</th>
                    <th scope="col" className="px-3 py-2 font-medium">{t("Message")}</th>
                  </tr>
                </thead>
                <tbody>
                  {visibleEvents.map((ev) => (
                    <tr key={ev.id} className="border-t align-top">
                      <td className="whitespace-nowrap px-3 py-2 text-muted-foreground">
                        {formatDateTime(ev.occurredAt)}
                      </td>
                      <td className="whitespace-nowrap px-3 py-2 font-medium">
                        {runtimeActionLabel(ev.action)}
                      </td>
                      <td className="whitespace-nowrap px-3 py-2">
                        <Badge
                          variant="outline"
                          className={cn("capitalize", runtimeEventBadgeClass(ev.status))}
                        >
                          {t(ev.status)}
                        </Badge>
                      </td>
                      <td className="whitespace-nowrap px-3 py-2 font-mono tabular-nums">
                        {ev.version > 0 ? `v${ev.version}` : "—"}
                      </td>
                      <td className="px-3 py-2 text-muted-foreground">
                        {ev.message || "—"}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={onClose}>{t("Close")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function PreviewStat({
  icon: Icon,
  label,
  value,
}: {
  icon: LucideIcon;
  label: string;
  value: string;
}) {
  return (
    <div className="flex items-center gap-3 rounded-lg border bg-card/60 px-3 py-2">
      <div className="flex size-8 items-center justify-center rounded-md bg-muted text-muted-foreground">
        <Icon className="size-4" />
      </div>
      <div className="min-w-0">
        <p className="text-xs  text-muted-foreground">
          {label}
        </p>
        <p className="truncate text-sm font-medium">{value}</p>
      </div>
    </div>
  );
}
