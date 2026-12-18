import {
  useCallback,
  useEffect,
  useMemo,
  useState,
} from "react";
import {
  AlertTriangle,
  Plus,
  RefreshCw,
} from "lucide-react";

import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardHeader,
} from "@/components/ui/card";
import { PageHeader } from "@/components/ui/page-header";
import {
  ConfirmDialog,
  type ConfirmRequest,
} from "@/components/ui/confirm-dialog";
import { Skeleton } from "@/components/ui/skeleton";
import { MetricsStrip } from "@/components/ui/metrics-strip"
import { PoolsToolbar } from "@/pages/pools/pools-toolbar"
import { readCacheStale } from "@/lib/api/cache"
import { withTimeout } from "@/lib/async"
import { useProgressiveCount } from "@/lib/use-progressive-count";
import { choiceParam, textParam, useUrlState } from "@/lib/use-url-state";
import { cn } from "@/lib/utils";
import {
  applyPoolRuntime,
  deletePool,
  getPoolRuntime,
  listPoolOverview,
  listRouteRuleSets,
  listSavedQueries,
  rollbackPoolRuntime,
  stopPoolRuntime,
  updatePool,
  type Pool,
  type PoolRuntimeAction,
  type PoolRuntimeStatus,
  type PoolUsage,
  type RouteRuleSet,
  type SavedQuery,
} from "@/lib/api";
import { t } from "@/lib/i18n"

import { PoolLimitsDialog } from "@/pages/pools/pool-limits-dialog"
import { PoolRuntimeEventsDialog } from "@/pages/pools/pool-runtime-events-dialog"
import { PoolConnectionsDialog } from "@/pages/pools/pool-connections-dialog"
import { PoolSettingsDialog } from "@/pages/pools/pool-settings-dialog"
import { CreatePoolDialog } from "@/pages/pools/create-pool-dialog"
import { PoolPreviewDialog } from "@/pages/pools/pool-preview-dialog"
import { PoolRow } from "@/pages/pools/pool-row"
import {
  POOL_STATUS_FILTERS,
  errorMessage,
} from "@/pages/pools/pool-format"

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
        <MetricsStrip
          items={[
            { key: "total", label: t("Pools"), value: stats.total },
            { key: "enabled", label: t("Enabled"), value: stats.enabled, tone: "success" },
            { key: "disabled", label: t("Disabled"), value: stats.disabled },
            {
              key: "capacity",
              label: t("Node capacity"),
              value: stats.capacity,
              hint: t("Sum of per-pool max node limits; unlimited pools are excluded."),
            },
          ]}
        />
      ) : null}

      {pools.length > 0 ? (
        <PoolsToolbar
          query={urlState.q}
          status={urlState.status}
          onQueryChange={(next) => setUrlState({ q: next })}
          onStatusChange={(next) => setUrlState({ status: next })}
          shown={filteredPools.length}
          total={pools.length}
          hasFilters={hasPoolFilters}
          onClearFilters={clearPoolFilters}
        />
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
