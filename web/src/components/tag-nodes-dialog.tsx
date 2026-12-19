import { useEffect, useMemo, useState } from "react";
import { Loader2, RefreshCw, Search } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { listNodes, tagNode, type ProxyNode } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { nodePrimaryLabel } from "@/lib/node-format";
import { formatTagLabel, isInternalSystemTag } from "@/lib/tag-labels";
import { cn } from "@/lib/utils";

type TagNodesDialogProps = {
  tagKey: string | null;
  onOpenChange: (open: boolean) => void;
  onChanged?: () => void;
};

type RoleKey = "role:relay" | "role:landing";

const MAX_TAG_PILLS = 4;

export function TagNodesDialog({ tagKey, onOpenChange, onChanged }: TagNodesDialogProps) {
  const { lang, t } = useI18n();
  const [nodes, setNodes] = useState<ProxyNode[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [search, setSearch] = useState("");
  const [refreshTick, setRefreshTick] = useState(0);
  const [busyIds, setBusyIds] = useState<Set<string>>(new Set());

  const open = Boolean(tagKey);

  useEffect(() => {
    if (!tagKey) {
      return;
    }
    let cancelled = false;
    void (async () => {
      await Promise.resolve();
      if (cancelled) return;
      setLoading(true);
      setError(null);
      try {
        const page = await listNodes({ q: tagKey, limit: 200, sort: "latency", dir: "asc" });
        if (cancelled) return;
        setNodes(page.nodes);
      } catch (err) {
        if (cancelled) return;
        setError(err instanceof Error ? err.message : "Failed to load nodes");
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [tagKey, refreshTick]);

  const filteredNodes = useMemo(() => {
    const query = search.trim().toLowerCase();
    if (!query) return nodes;
    return nodes.filter((node) =>
      [nodePrimaryLabel(node), node.country, node.server, node.protocol]
        .filter((value): value is string => Boolean(value))
        .some((value) => value.toLowerCase().includes(query)),
    );
  }, [nodes, search]);

  const handleClose = () => {
    setSearch("");
    setError(null);
    setNodes([]);
    onOpenChange(false);
  };

  const handleToggleRole = async (node: ProxyNode, role: RoleKey) => {
    if (busyIds.has(node.id)) return;
    const hasRole = node.tags?.includes(role) ?? false;
    const add: string[] = hasRole ? [] : [role];
    const remove: string[] = hasRole ? [role] : [];
    setBusyIds((prev) => {
      const next = new Set(prev);
      next.add(node.id);
      return next;
    });
    setError(null);
    try {
      const result = await tagNode(node.id, add, remove);
      if (!result.ok) {
        throw new Error("Failed to update tag");
      }
      setNodes((prev) =>
        prev.map((item) => {
          if (item.id !== node.id) return item;
          const nextTags = new Set(item.tags ?? []);
          for (const tag of remove) nextTags.delete(tag);
          for (const tag of add) nextTags.add(tag);
          let nextDetails = item.tagDetails
            ? item.tagDetails.filter((detail) => !remove.includes(detail.key))
            : item.tagDetails;
          if (nextDetails) {
            for (const tag of add) {
              if (!nextDetails.some((detail) => detail.key === tag)) {
                nextDetails = [...nextDetails, { key: tag, origin: "manual", confidence: null }];
              }
            }
          }
          return { ...item, tags: Array.from(nextTags), tagDetails: nextDetails };
        }),
      );
      onChanged?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to update tag");
    } finally {
      setBusyIds((prev) => {
        const next = new Set(prev);
        next.delete(node.id);
        return next;
      });
    }
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) handleClose();
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{tagKey ? formatTagLabel(tagKey, lang) : t("Tag nodes")}</DialogTitle>
          <DialogDescription>
            {t("Filtered node list for this tag. Assign relay/landing roles directly in this dialog.")}
          </DialogDescription>
        </DialogHeader>

        {tagKey ? (
          <div className="space-y-3">
            <div className="flex flex-wrap items-center gap-2">
              <Badge variant="outline" className="font-mono text-[11px]">
                {formatTagLabel(tagKey, lang)}
              </Badge>
              <span className="text-[11px] text-muted-foreground">
                {t("Matched")} {filteredNodes.length}
                {filteredNodes.length !== nodes.length ? ` / ${nodes.length}` : null}
              </span>
              <div className="relative ml-auto">
                <Search
                  className="pointer-events-none absolute left-2 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground"
                  aria-hidden="true"
                />
                <Input
                  value={search}
                  onChange={(event) => setSearch(event.target.value)}
                  placeholder={t("Search nodes")}
                  className="h-7 w-52 pl-7 text-[12px]"
                />
              </div>
              <Button
                type="button"
                variant="outline"
                size="xs"
                onClick={() => setRefreshTick((tick) => tick + 1)}
                disabled={loading}
              >
                <RefreshCw className={cn("size-3.5", loading && "animate-spin")} aria-hidden="true" />
                {t("Refresh")}
              </Button>
            </div>

            {error ? (
              <p role="alert" className="text-xs text-destructive">
                {error}
              </p>
            ) : null}

            <div className="max-h-[420px] overflow-y-auto rounded border border-border">
              {loading ? (
                <div className="flex items-center justify-center gap-2 py-10 text-xs text-muted-foreground">
                  <Loader2 className="size-4 animate-spin" aria-hidden="true" />
                  {t("Loading nodes")}
                </div>
              ) : filteredNodes.length === 0 ? (
                <p className="py-10 text-center text-xs text-muted-foreground">
                  {t("No nodes match this tag")}
                </p>
              ) : (
                <ul className="divide-y divide-border">
                  {filteredNodes.map((node) => {
                    const visibleTags = (node.tags ?? []).filter((tag) => !isInternalSystemTag(tag));
                    const overflow = Math.max(0, visibleTags.length - MAX_TAG_PILLS);
                    const hasRelay = node.tags?.includes("role:relay") ?? false;
                    const hasLanding = node.tags?.includes("role:landing") ?? false;
                    const isBusy = busyIds.has(node.id);
                    const latency =
                      typeof node.latencyMs === "number" && node.latencyMs > 0
                        ? `${node.latencyMs}ms`
                        : "—";
                    return (
                      <li key={node.id} className="flex flex-wrap items-center gap-2 px-3 py-2">
                        <span
                          className={cn(
                            "size-2 shrink-0 rounded-full",
                            node.lastProbeOk === true && "bg-status-success",
                            node.lastProbeOk === false && "bg-destructive",
                            node.lastProbeOk !== true && node.lastProbeOk !== false && "bg-muted-foreground",
                          )}
                          aria-hidden="true"
                        />
                        <span className="min-w-0 flex-1 truncate text-[12px] text-foreground">
                          {nodePrimaryLabel(node)}
                        </span>
                        <span className="font-mono text-[10px] text-muted-foreground">
                          {node.country || "—"}
                        </span>
                        <span className="font-mono text-[10px] text-muted-foreground">
                          {node.protocol}
                        </span>
                        <span className="font-mono text-[10px] text-muted-foreground">{latency}</span>
                        <span className="flex flex-wrap items-center gap-1">
                          {visibleTags.slice(0, MAX_TAG_PILLS).map((tag) => (
                            <Badge key={tag} variant="outline" className="font-mono text-[10px]">
                              {formatTagLabel(tag, lang)}
                            </Badge>
                          ))}
                          {overflow > 0 ? (
                            <span className="font-mono text-[10px] text-muted-foreground">
                              +{overflow}
                            </span>
                          ) : null}
                        </span>
                        <span className="flex items-center gap-1">
                          <Button
                            type="button"
                            size="xs"
                            variant={hasRelay ? "default" : "outline"}
                            disabled={isBusy}
                            onClick={() => void handleToggleRole(node, "role:relay")}
                          >
                            {t("Relay")}
                          </Button>
                          <Button
                            type="button"
                            size="xs"
                            variant={hasLanding ? "default" : "outline"}
                            disabled={isBusy}
                            onClick={() => void handleToggleRole(node, "role:landing")}
                          >
                            {t("Landing")}
                          </Button>
                        </span>
                      </li>
                    );
                  })}
                </ul>
              )}
            </div>
          </div>
        ) : null}

        <DialogFooter>
          <p className="mr-auto text-[11px] text-muted-foreground">
            {t("Assign relay/landing roles directly in this dialog")}
          </p>
          <Button variant="outline" size="sm" asChild>
            <a href="#chains">{t("Open Multi-hop Chains")}</a>
          </Button>
          <Button variant="outline" size="sm" onClick={handleClose}>
            {t("Close")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
