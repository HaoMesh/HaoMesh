import { useEffect, useMemo, useState } from "react"

import { NodeTransferPicker } from "@/components/node-transfer-picker"
import { PoolTagPicker } from "@/components/pool-tag-picker"
import { QueryExpressionField } from "@/components/query-expression-field"
import { t } from "@/lib/i18n"
import { cn } from "@/lib/utils"
import { listNodes, type ProxyNode, type SavedQuery } from "@/lib/api"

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

export function PoolMemberSelector({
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
