import { useEffect, useMemo, useState } from "react"
import { Activity, AlertTriangle, Cable, Download, Info, RefreshCw, Search } from "lucide-react"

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
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { PoolSpeedChart } from "@/components/pool-speed-chart"
import { formatBytes, formatDateTime } from "@/lib/format"
import { t } from "@/lib/i18n"
import { cn } from "@/lib/utils"
import { listPoolConnections, type Pool, type PoolConnectionLog } from "@/lib/api"
import { CONNECTION_LIMIT_OPTIONS } from "@/pages/pools/pool-format"

function escapeCsvCell(raw: string | undefined | null) {
  const value = raw ?? "";
  const safe = /^[=+\-@\t\r]/.test(value) ? `'${value}` : value;
  return `"${safe.replace(/"/g, '""')}"`;
}

export function PoolConnectionsDialog({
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
