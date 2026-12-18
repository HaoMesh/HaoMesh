import { useEffect, useState } from "react"
import { RefreshCw } from "lucide-react"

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
import { t } from "@/lib/i18n"
import { cn } from "@/lib/utils"
import { formatDateTime } from "@/lib/format"
import { Skeleton } from "@/components/ui/skeleton"
import { listPoolRuntimeEvents, type Pool, type PoolRuntimeAction, type PoolRuntimeEvent } from "@/lib/api"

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

export function PoolRuntimeEventsDialog({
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
