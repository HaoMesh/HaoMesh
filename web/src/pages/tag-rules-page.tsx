import {
  useCallback,
  useEffect,
  useMemo,
  useState,
  type FormEvent,
} from "react";
import {
  AlertTriangle,
  ArrowRight,
  Check,
  ChevronDown,
  ChevronUp,
  FileCode2,
  GitBranch,
  Loader2,
  Pencil,
  Plus,
  Power,
  RefreshCw,
  Save,
  Search,
  Sparkles,
  Tags,
  Trash2,
  WandSparkles,
} from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Field } from "@/components/ui/field";
import { IconTooltip } from "@/components/ui/icon-tooltip";
import { PageHeader } from "@/components/ui/page-header";
import { Checkbox } from "@/components/ui/checkbox";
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
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { QueryExpressionField } from "@/components/query-expression-field";
import { TagNodesDialog } from "@/components/tag-nodes-dialog";
import { withTimeout } from "@/lib/async";
import { choiceParam, textParam, useUrlState } from "@/lib/use-url-state";
import { cn } from "@/lib/utils";
import {
  applyTagRules,
  createTagRule,
  deleteTagRule,
  listNodes,
  listTagRuleSuggestions,
  listTagRules,
  listTags,
  reorderTagRules,
  updateTagRule,
  type ApplyTagRulesResult,
  type CreateTagRuleInput,
  type ProxyNode,
  type TagRule,
  type TagRulePriorityUpdate,
  type TagRuleSuggestion,
} from "@/lib/api";
import { readCacheStale } from "@/lib/api/cache"
import { useProgressiveCount } from "@/lib/use-progressive-count"
import { formatDateTime } from "@/lib/format"
import { t } from "@/lib/i18n"
import { RESERVED_TAG_NAMESPACES } from "@/lib/node-cell-filter"
import { formatTagLabel } from "@/lib/tag-labels"

const TAG_PATTERN = /^[a-z0-9_-]+:[^\s]+$/;
const PRIORITY_MIN = -1000;
const PRIORITY_MAX = 1000;

const TAG_RULE_STATUS_FILTERS = ["all", "enabled", "disabled"] as const;
type TagRuleStatusFilter = (typeof TAG_RULE_STATUS_FILTERS)[number];

// ruleNodeCount lists the current node count of each tag the rule adds, in
// tag order, so the table keeps tags and counts in separate columns.
function ruleNodeCount(rule: TagRule, counts: Map<string, number>) {
  const values = rule.add
    .map((tag) => counts.get(tag))
    .filter((value): value is number => value !== undefined);
  if (values.length === 0) return "—";
  return values.join(" / ");
}

function suggestionReasonLabel(reason: string) {
  switch (reason) {
    case "country":
      return t("Country");
    case "name":
      return t("Name keyword");
    case "latency":
      return t("Latency");
    case "iptype":
      return t("IP type");
    case "fraud":
      return t("Fraud score");
    default:
      return reason;
  }
}

function parseTagList(value: string) {
  const tags: string[] = [];
  const seen = new Set<string>();
  const invalid: string[] = [];
  const reserved: string[] = [];

  for (const raw of value.split(/[\s,]+/)) {
    const tag = raw.trim();
    if (!tag) continue;
    if (!TAG_PATTERN.test(tag)) {
      invalid.push(tag);
      continue;
    }
    const namespace = tag.slice(0, tag.indexOf(":")).toLowerCase();
    if (RESERVED_TAG_NAMESPACES.has(namespace)) {
      reserved.push(tag);
      continue;
    }
    if (seen.has(tag)) continue;
    seen.add(tag);
    tags.push(tag);
  }

  return { tags, invalid, reserved };
}

export function TagRulesPage({ embedded = false }: { embedded?: boolean }) {
  // Paint the previous payload first, then revalidate, so returning to the page
  // never shows an empty rule list while the load is in flight.
  const [rules, setRules] = useState<TagRule[]>(
    () => readCacheStale<{ rules: TagRule[] }>("/api/v1/tag-rules")?.rules ?? [],
  );
  const [liveNodes, setLiveNodes] = useState<ProxyNode[]>([]);
  const [loading, setLoading] = useState(
    () => readCacheStale<{ rules: TagRule[] }>("/api/v1/tag-rules") === undefined,
  );
  const [error, setError] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [editor, setEditor] = useState<{ rule: TagRule | null; initialCondition?: string } | null>(null);
  const [needsApply, setNeedsApply] = useState(false);
  const [activeTagKey, setActiveTagKey] = useState<string | null>(null);
  const [moving, setMoving] = useState<{
    id: string;
    direction: -1 | 1;
  } | null>(null);
  const [deletingId, setDeletingId] = useState<string | null>(null);
  const [togglingId, setTogglingId] = useState<string | null>(null);
  const [confirmRequest, setConfirmRequest] = useState<ConfirmRequest | null>(
    null,
  );
  const [applying, setApplying] = useState(false);
  const [latencyInput, setLatencyInput] = useState("150");
  const [savingLatency, setSavingLatency] = useState(false);
  const [applyResult, setApplyResult] = useState<
    (ApplyTagRulesResult & { appliedAt: string }) | null
  >(null);
  const [applyError, setApplyError] = useState<string | null>(null);
  const [suggestions, setSuggestions] = useState<TagRuleSuggestion[]>([]);
  const [suggestionsLoading, setSuggestionsLoading] = useState(false);
  const [adopting, setAdopting] = useState<string | null>(null);
  const [suggestionNotice, setSuggestionNotice] = useState<string | null>(null);
  const [suggestionError, setSuggestionError] = useState<string | null>(null);
  const [tagCounts, setTagCounts] = useState<Map<string, number>>(new Map());
  const [countSort, setCountSort] = useState<"none" | "desc" | "asc">("none");
  const [urlState, setUrlState] = useUrlState("tag-rules", {
    q: textParam(),
    status: choiceParam(TAG_RULE_STATUS_FILTERS, "all"),
    new: textParam(),
    draftQ: textParam(),
  });

  useEffect(() => {
    if (urlState.new !== "1" && !urlState.draftQ) return;
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      setEditor({ rule: null, initialCondition: urlState.draftQ });
      setUrlState({ new: "", draftQ: "" });
    });
    return () => {
      active = false;
    };
  }, [urlState.new, urlState.draftQ, setUrlState]);

  const load = useCallback(async (silent = false) => {
    if (!silent) setLoading(true);
    setError(null);
    try {
      const data = await withTimeout(
        listTagRules(),
        10_000,
        t("Failed to load tag rules"),
      );
      setRules(data.rules ?? []);
      if (!silent) setLoading(false);
      // Node samples only power the live condition preview; a slow request
      // must not keep the rule list behind a skeleton.
      void withTimeout(listNodes({ limit: 500 }), 6_000, t("Failed to load nodes"))
        .then((nodesRes) => setLiveNodes(nodesRes.nodes ?? []))
        .catch(() => setLiveNodes([]));
      void withTimeout(listTags(), 8_000, t("Failed to load tags"))
        .then((res) => {
          const counts = new Map<string, number>();
          for (const tag of res.tags ?? []) {
            counts.set(`${tag.namespace}:${tag.value}`, tag.nodeCount);
          }
          setTagCounts(counts);
        })
        .catch(() => setTagCounts(new Map()));
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to load tag rules"));
      setRules([]);
      if (!silent) setLoading(false);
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

  const loadSuggestions = useCallback(async () => {
    setSuggestionsLoading(true);
    try {
      const data = await withTimeout(
        listTagRuleSuggestions(),
        8_000,
        t("Failed to load tag suggestions"),
      );
      setSuggestions(data.suggestions ?? []);
    } catch {
      setSuggestions([]);
    } finally {
      setSuggestionsLoading(false);
    }
  }, []);

  useEffect(() => {
    let active = true;
    queueMicrotask(() => {
      if (!active) return;
      void loadSuggestions();
    });
    return () => {
      active = false;
    };
  }, [loadSuggestions]);

  const stats = useMemo(() => {
    const enabled = rules.filter((rule) => rule.enabled).length;
    return {
      total: rules.length,
      enabled,
      disabled: rules.length - enabled,
    };
  }, [rules]);

  const tagLanes = useMemo(() => {
    const counts = new Map<string, number>();
    let taggedNodes = 0;
    for (const node of liveNodes) {
      let hasCustom = false;
      for (const raw of node.tags ?? []) {
        const key = raw?.toLowerCase();
        if (!key) continue;
        const ns = key.includes(":") ? key.slice(0, key.indexOf(":")) : "";
        if (RESERVED_TAG_NAMESPACES.has(ns)) continue;
        hasCustom = true;
        counts.set(key, (counts.get(key) ?? 0) + 1);
      }
      if (hasCustom) taggedNodes++;
    }
    const lanes: Array<{
      id: string;
      title: string;
      prefix: string;
      tone: string;
      items: Array<{ key: string; count: number }>;
    }> = [
      { id: "region", title: "Region", prefix: "region:", tone: "bg-status-success", items: [] },
      { id: "role", title: "Relay / Landing role", prefix: "role:", tone: "bg-primary", items: [] },
      { id: "line", title: "Line quality", prefix: "line:", tone: "bg-status-info", items: [] },
      { id: "risk", title: "Risk tier", prefix: "risk:", tone: "bg-status-warning", items: [] },
      { id: "cap", title: "Capabilities", prefix: "cap:", tone: "bg-status-accent", items: [] },
    ];
    const other: Array<{ key: string; count: number }> = [];
    for (const [key, count] of counts.entries()) {
      const lane = lanes.find((l) => key.startsWith(l.prefix));
      if (lane) lane.items.push({ key, count });
      else other.push({ key, count });
    }
    for (const lane of lanes) {
      lane.items.sort((a, b) => b.count - a.count || a.key.localeCompare(b.key));
    }
    other.sort((a, b) => b.count - a.count || a.key.localeCompare(b.key));
    return { lanes, other, taggedNodes, totalNodes: liveNodes.length };
  }, [liveNodes]);

  const orderedRules = useMemo(
    () =>
      [...rules].sort(
        (a, b) => a.priority - b.priority || a.id.localeCompare(b.id),
      ),
    [rules],
  );

  const filteredRules = useMemo(() => {
    const needle = urlState.q.trim().toLocaleLowerCase();
    return orderedRules.filter((rule) => {
      if (urlState.status === "enabled" && !rule.enabled) return false;
      if (urlState.status === "disabled" && rule.enabled) return false;
      if (needle) {
        const haystack = [
          rule.name,
          rule.condition,
          ...rule.add,
          ...rule.remove,
        ]
          .join(" ")
          .toLocaleLowerCase();
        if (!haystack.includes(needle)) return false;
      }
      return true;
    });
  }, [orderedRules, urlState]);

  const sortedRules = useMemo(() => {
    if (countSort === "none") return filteredRules;
    // A rule can add several tags; sort by its largest tag group.
    const value = (rule: TagRule) =>
      rule.add.reduce((max, tag) => Math.max(max, tagCounts.get(tag) ?? 0), 0);
    return [...filteredRules].sort((a, b) => {
      const diff = value(a) - value(b);
      return countSort === "asc" ? diff : -diff;
    });
  }, [filteredRules, countSort, tagCounts]);

  const visibleRuleCount = useProgressiveCount(sortedRules.length);

  const hasRuleFilters =
    urlState.q.trim() !== "" || urlState.status !== "all";

  const clearRuleFilters = () => {
    setUrlState({ q: "", status: "all" });
  };

  const handleSaved = () => {
    setEditor(null);
    setNeedsApply(true);
    void load(true);
  };

  const handleEdit = (rule: TagRule) => {
    setEditor({ rule });
  };

  // Move a rule one slot in evaluation order. Strictly different priorities are
  // swapped; equal priorities are nudged by one so the move is visible, falling
  // back to nudging the neighbour when the boundary value is already taken.
  const handleMove = async (rule: TagRule, direction: -1 | 1) => {
    if (moving || hasRuleFilters) return;
    const index = orderedRules.findIndex((item) => item.id === rule.id);
    const neighbour = orderedRules[index + direction];
    if (index < 0 || !neighbour) return;

    let changes: TagRulePriorityUpdate[];
    if (direction === -1) {
      if (rule.priority > neighbour.priority) {
        changes = [
          { id: rule.id, priority: neighbour.priority },
          { id: neighbour.id, priority: rule.priority },
        ];
      } else if (neighbour.priority > PRIORITY_MIN) {
        changes = [{ id: rule.id, priority: neighbour.priority - 1 }];
      } else {
        changes = [{ id: neighbour.id, priority: rule.priority + 1 }];
      }
    } else if (rule.priority < neighbour.priority) {
      changes = [
        { id: rule.id, priority: neighbour.priority },
        { id: neighbour.id, priority: rule.priority },
      ];
    } else if (neighbour.priority < PRIORITY_MAX) {
      changes = [{ id: rule.id, priority: neighbour.priority + 1 }];
    } else {
      changes = [{ id: neighbour.id, priority: rule.priority - 1 }];
    }

    setMoving({ id: rule.id, direction });
    setActionError(null);
    try {
      const data = await reorderTagRules(changes);
      setRules(data.rules ?? []);
      setNeedsApply(true);
    } catch (err) {
      setActionError(
        err instanceof Error ? err.message : t("Failed to reorder tag rules"),
      );
    } finally {
      setMoving(null);
    }
  };

  const handleToggleEnabled = async (rule: TagRule) => {
    setTogglingId(rule.id);
    setActionError(null);
    try {
      const updated = await updateTagRule(rule.id, { enabled: !rule.enabled });
      setRules((current) => current.map((item) => (item.id === updated.id ? updated : item)));
      setNeedsApply(true);
    } catch (err) {
      setActionError(
        err instanceof Error ? err.message : t("Failed to update tag rule"),
      );
    } finally {
      setTogglingId(null);
    }
  };

  const handleDelete = (rule: TagRule) => {
    setConfirmRequest({
      title: t('Delete "{name}"?', { name: rule.name }),
      description:
        t("Tags this rule already applied are not removed automatically. Run Apply now afterwards to rebuild rule-origin tags."),
      confirmLabel: t("Delete rule"),
      action: () => void performDelete(rule),
    });
  };

  const performDelete = async (rule: TagRule) => {
    setDeletingId(rule.id);
    setActionError(null);
    try {
      await deleteTagRule(rule.id);
      setRules((current) => current.filter((item) => item.id !== rule.id));
      setNeedsApply(true);
    } catch (err) {
      setActionError(
        err instanceof Error ? err.message : t("Failed to delete tag rule"),
      );
    } finally {
      setDeletingId(null);
    }
  };

  const handleApply = async () => {
    if (applying) return;
    setApplying(true);
    setApplyError(null);
    try {
      const result = await applyTagRules();
      setApplyResult({ ...result, appliedAt: new Date().toISOString() });
      setNeedsApply(false);
      await load(true);
    } catch (err) {
      setApplyError(
        err instanceof Error ? err.message : t("Failed to apply tag rules"),
      );
    } finally {
      setApplying(false);
    }
  };

  const fastLatencyRule = useMemo(
    () => rules.find((r) => r.add.includes("line:fast")),
    [rules],
  );

  const handleSaveLatencyThreshold = async (msValue?: number) => {
    const parsed = msValue ?? Number.parseInt(latencyInput, 10);
    if (!Number.isFinite(parsed) || parsed < 10 || parsed > 5000) {
      setActionError(t("Latency threshold must be between 10 and 5000 ms"));
      return;
    }
    setLatencyInput(String(parsed));
    setSavingLatency(true);
    setActionError(null);
    try {
      const nextCondition = `probe:ok AND latency:<${parsed}`;
      const nextName = `线路识别 · 低延迟 (<${parsed}ms)`;
      if (fastLatencyRule) {
        await updateTagRule(fastLatencyRule.id, {
          name: nextName,
          condition: nextCondition,
          enabled: true,
        });
      } else {
        await createTagRule({
          name: nextName,
          condition: nextCondition,
          add: ["line:fast"],
          remove: [],
          priority: 22,
          enabled: true,
        });
      }
      const res = await applyTagRules();
      setApplyResult({ ...res, appliedAt: new Date().toISOString() });
      setNeedsApply(false);
      await load(true);
    } catch (err) {
      setActionError(
        err instanceof Error ? err.message : t("Failed to update latency threshold rule"),
      );
    } finally {
      setSavingLatency(false);
    }
  };

  const adoptSuggestion = async (suggestion: TagRuleSuggestion) => {
    if (adopting) return;
    setAdopting(suggestion.name);
    setSuggestionError(null);
    setSuggestionNotice(null);
    try {
      await createTagRule({
        name: suggestion.name,
        condition: suggestion.condition,
        add: suggestion.add,
        remove: [],
        priority: 100,
        enabled: true,
      });
      const result = await applyTagRules();
      setApplyResult({ ...result, appliedAt: new Date().toISOString() });
      setNeedsApply(false);
      setSuggestionNotice(t("Created rule and applied the rule set."));
      await Promise.all([load(true), loadSuggestions()]);
    } catch (err) {
      setSuggestionError(
        err instanceof Error
          ? err.message
          : t("Failed to create the suggested rule"),
      );
    } finally {
      setAdopting(null);
    }
  };

  const adoptAllSuggestions = async () => {
    if (adopting || suggestions.length === 0) return;
    setAdopting("__all__");
    setSuggestionError(null);
    setSuggestionNotice(null);
    let created = 0;
    for (const suggestion of suggestions) {
      try {
        await createTagRule({
          name: suggestion.name,
          condition: suggestion.condition,
          add: suggestion.add,
          remove: [],
          priority: 100,
          enabled: true,
        });
        created += 1;
      } catch {
        // A name conflict or an already-covered tag is not fatal; keep going.
      }
    }
    if (created > 0) {
      try {
        const result = await applyTagRules();
        setApplyResult({ ...result, appliedAt: new Date().toISOString() });
        setNeedsApply(false);
      } catch (err) {
        setSuggestionError(
          err instanceof Error ? err.message : t("Failed to apply tag rules"),
        );
      }
    }
    setSuggestionNotice(
      t("Created {count} rules and applied the rule set.", { count: created }),
    );
    setAdopting(null);
    await Promise.all([load(true), loadSuggestions()]);
  };

  const handleApplyRequest = () => {
    setConfirmRequest({
      title: t("Apply tag rules now?"),
      description:
        stats.enabled === 1
          ? t("This evaluates 1 enabled rule tenant-wide and rebuilds rule-origin tags on every matching node. Tags previously added by rules that are disabled, edited or deleted may be removed; manual tags are never changed.")
          : t("This evaluates all {count} enabled rules tenant-wide and rebuilds rule-origin tags on every matching node. Tags previously added by rules that are disabled, edited or deleted may be removed; manual tags are never changed.", {
              count: stats.enabled,
            }),
      confirmLabel: t("Apply rules"),
      destructive: false,
      action: () => void handleApply(),
    });
  };

  const headerDescription = t(
    "Tenant-local rules that evaluate a node query and add or remove labels. Manual tags override rule tags, and rule tags override auto tags derived from probes and ingestion.",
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
      <Button
        variant="outline"
        size="sm"
        onClick={handleApplyRequest}
        disabled={applying || loading}
        aria-busy={applying}
      >
        {applying ? (
          <Loader2 className="size-4 animate-spin" />
        ) : (
          <WandSparkles className="size-4" />
        )}
        {applying ? t("Applying…") : t("Apply now")}
      </Button>
      <Button size="sm" onClick={() => setEditor({ rule: null })}>
        <Plus className="size-4" />{t("New rule")}</Button>
    </>
  );

  return (
    <div className="space-y-6">
      {embedded ? (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded border border-border bg-muted/30 px-3 py-2">
          <p className="min-w-0 text-xs text-muted-foreground">{headerDescription}</p>
          <div className="flex flex-wrap items-center gap-2">{headerActions}</div>
        </div>
      ) : (
        <PageHeader
          title={t("Tag rules")}
          description={headerDescription}
          actions={headerActions}
        />
      )}

      {/* Data-driven suggestions: rules the current node catalog can support */}
      <section
        aria-label={t("Smart suggestions")}
        className="rounded-lg border border-hairline bg-sunken/40 p-3.5"
      >
        <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2">
          <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground">
            <WandSparkles className="size-3.5 text-primary" />
            {t("Smart suggestions")}
            <span className="hidden font-normal text-muted-foreground sm:inline">
              {t("Rules generated from the current node catalog. Review, then create and apply them in one click.")}
            </span>
          </span>
          <div className="flex items-center gap-2">
            {suggestions.length > 0 ? (
              <Button
                size="xs"
                onClick={() => void adoptAllSuggestions()}
                disabled={Boolean(adopting)}
                aria-busy={adopting === "__all__"}
              >
                {adopting === "__all__" ? (
                  <Loader2 className="size-3 animate-spin" />
                ) : (
                  <Sparkles className="size-3" />
                )}
                {t("Create all and apply")}
              </Button>
            ) : null}
            <Button
              variant="outline"
              size="xs"
              onClick={() => void loadSuggestions()}
              disabled={suggestionsLoading}
            >
              {suggestionsLoading ? (
                <Loader2 className="size-3 animate-spin" />
              ) : (
                <RefreshCw className="size-3" />
              )}
              {t("Refresh")}
            </Button>
          </div>
        </div>
        {suggestionNotice ? (
          <p role="status" className="mb-2 text-xs text-status-success">
            {suggestionNotice}
          </p>
        ) : null}
        {suggestionError ? (
          <p role="alert" className="mb-2 text-xs text-destructive">
            {suggestionError}
          </p>
        ) : null}
        {suggestionsLoading && suggestions.length === 0 ? (
          <Skeleton className="h-14 w-full" />
        ) : suggestions.length === 0 ? (
          <p className="text-xs text-muted-foreground">
            {t("No suggestions right now — the enabled rules already cover the observed nodes.")}
          </p>
        ) : (
          <div className="grid gap-2 md:grid-cols-2 xl:grid-cols-3">
            {suggestions.map((suggestion) => (
              <div
                key={suggestion.add.join(",")}
                className="flex items-center justify-between gap-2 rounded-lg border border-border/70 bg-background px-2.5 py-2"
              >
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
                    <span
                      className="rounded bg-primary/10 px-1 py-0.5 text-primary"
                      title={suggestion.add.join(", ")}
                    >
                      {suggestion.add.map((tag) => formatTagLabel(tag)).join("、")}
                    </span>
                    <span className="text-muted-foreground">
                      {suggestionReasonLabel(suggestion.reason)}
                    </span>
                  </div>
                </div>
                <span className="shrink-0 rounded border border-border bg-muted/40 px-1.5 py-0.5 font-mono text-[11px] text-foreground">
                  {suggestion.matchedNodes}
                  <span className="ml-1 text-[10px] font-normal text-muted-foreground">
                    {t("nodes")}
                  </span>
                </span>
                <Button
                  variant="outline"
                  size="xs"
                  disabled={Boolean(adopting)}
                  aria-busy={adopting === suggestion.name}
                  onClick={() => void adoptSuggestion(suggestion)}
                >
                  {adopting === suggestion.name ? (
                    <Loader2 className="size-3 animate-spin" />
                  ) : (
                    <Plus className="size-3" />
                  )}
                  {t("Create rule")}
                </Button>
              </div>
            ))}
          </div>
        )}
      </section>

      {/* Flat hairline summary bar */}
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border/70 pb-3 text-xs">
        <div className="flex flex-wrap items-center gap-4 text-muted-foreground">
          <span>
            {t("Rules")}: <strong className="font-mono text-foreground">{stats.total}</strong>
          </span>
          <span>
            {t("Enabled")}:{" "}
            <strong className="font-mono text-status-success">
              {stats.enabled}
            </strong>
          </span>
          <span>
            {t("Tagged nodes:")}{" "}
            <strong className="font-mono text-foreground">
              {tagLanes.taggedNodes} / {tagLanes.totalNodes}
            </strong>
          </span>
          <span className="hidden items-center gap-1.5 sm:inline-flex">
            {t("Priority:")}
            <span className="font-mono text-foreground">{t("Manual")}</span>
            <ArrowRight className="size-3" />
            <span className="font-mono text-foreground">{t("Rule")}</span>
            <ArrowRight className="size-3" />
            <span className="font-mono text-foreground">{t("Auto probe")}</span>
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <div className="flex items-center gap-1 rounded-lg border border-border/70 bg-background px-2 py-1">
            <span className="text-[11px] text-muted-foreground">{t("Low latency threshold:")}</span>
            {[100, 150, 200].map((presetMs) => (
              <button
                key={presetMs}
                type="button"
                disabled={savingLatency}
                onClick={() => void handleSaveLatencyThreshold(presetMs)}
                className={cn(
                  "rounded px-1.5 py-0.5 font-mono text-[11px] transition-colors",
                  fastLatencyRule?.condition.includes(`<${presetMs}`)
                    ? "bg-primary/15 font-medium text-primary"
                    : "text-muted-foreground hover:bg-muted hover:text-foreground",
                )}
              >
                &lt;{presetMs}ms
              </button>
            ))}
            <Input
              type="number"
              min={10}
              max={5000}
              value={latencyInput}
              onChange={(e) => setLatencyInput(e.target.value)}
              className="h-6 w-16 px-1.5 font-mono text-[11px]"
              aria-label={t("Custom low latency threshold in ms")}
            />
            <Button
              type="button"
              variant="outline"
              size="xs"
              disabled={savingLatency}
              onClick={() => void handleSaveLatencyThreshold()}
            >
              {savingLatency ? <Loader2 className="size-3 animate-spin" /> : t("Apply")}
            </Button>
          </div>
          <Button variant="outline" size="xs" asChild>
            <a href="#templates">
              <FileCode2 className="size-3.5" aria-hidden="true" />
              {t("Configure template groups")}
            </a>
          </Button>
          <Button variant="outline" size="xs" asChild>
            <a href="#nodes">
              <Tags className="size-3.5" aria-hidden="true" />
              {t("View in nodes")}
            </a>
          </Button>
          <Button variant="outline" size="xs" asChild>
            <a href="#chains">
              <GitBranch className="size-3.5" aria-hidden="true" />
              {t("Multi-hop chains")}
            </a>
          </Button>
        </div>
      </div>

      {/* Visual Node Classification & Live Tag Cloud */}
      {tagLanes.totalNodes > 0 ? (
        <section
          aria-label={t("Live node tag distribution")}
          className="rounded-lg border border-hairline bg-sunken/40 p-3.5"
        >
          <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2">
            <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground">
              <Sparkles className="size-3.5 text-primary" />
              {t("Live node classification (click any tag to filter nodes; reusable in policy groups)")}
            </span>
            <span className="font-mono text-[11px] text-muted-foreground">
              {t("Coverage {pct}%", { pct: tagLanes.totalNodes > 0 ? Math.round((tagLanes.taggedNodes / tagLanes.totalNodes) * 100) : 0 })}
            </span>
          </div>
          <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-5">
            {tagLanes.lanes.map((lane) => (
              <div
                key={lane.id}
                className="space-y-1.5 rounded-md border border-hairline bg-surface p-2.5"
              >
                <div className="flex items-center justify-between text-[11px]">
                  <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
                    <span className={cn("size-2 rounded-full", lane.tone)} />
                    {t(lane.title)}
                  </span>
                  <span className="font-mono text-[10px] text-muted-foreground">
                    {t("{count} tags", { count: lane.items.length })}
                  </span>
                </div>
                {lane.items.length === 0 ? (
                  <p className="text-[11px] text-muted-foreground">
                    {t('No matching nodes yet. Click "Apply rules" above or sync built-in rules.')}
                  </p>
                ) : (
                  <div className="space-y-1">
                    {lane.items.slice(0, 6).map((item) => {
                      const pct = Math.max(
                        6,
                        Math.round((item.count / Math.max(1, tagLanes.totalNodes)) * 100),
                      );
                      return (
                        <button
                          key={item.key}
                          type="button"
                          onClick={() => setActiveTagKey(item.key)}
                          className="group block w-full rounded px-1.5 py-1 text-left t-color hover:bg-muted/60"
                        >
                          <div className="flex items-center justify-between gap-2 text-[11px]">
                            <span className="truncate text-foreground group-hover:text-primary" title={item.key}>
                              {formatTagLabel(item.key)}
                            </span>
                            <span className="shrink-0 font-mono text-[10px] text-muted-foreground">
                              {item.count}
                            </span>
                          </div>
                          <div className="mt-0.5 h-1 w-full overflow-hidden rounded-full bg-muted">
                            <div
                              className={cn("h-full rounded-full", lane.tone)}
                              style={{ width: `${pct}%` }}
                            />
                          </div>
                        </button>
                      );
                    })}
                  </div>
                )}
              </div>
            ))}
          </div>
          {tagLanes.other.length > 0 ? (
            <div className="mt-2.5 flex flex-wrap items-center gap-1.5 border-t border-border/50 pt-2">
              <span className="text-[11px] text-muted-foreground">{t("Other custom tags:")}</span>
              {tagLanes.other.slice(0, 14).map((item) => (
                <button
                  key={item.key}
                  type="button"
                  onClick={() => setActiveTagKey(item.key)}
                  className="inline-flex items-center gap-1 rounded border border-hairline bg-surface px-1.5 py-0.5 font-mono text-[11px] text-foreground t-color hover:border-primary/50 hover:text-primary"
                >
                  <span title={item.key}>{formatTagLabel(item.key)}</span>
                  <span className="text-[10px] text-muted-foreground">{item.count}</span>
                </button>
              ))}
            </div>
          ) : null}
        </section>
      ) : null}

      {rules.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative min-w-48 flex-1 sm:max-w-xs">
            <Search
              className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground"
              aria-hidden="true"
            />
            <Input
              value={urlState.q}
              onChange={(event) => setUrlState({ q: event.target.value })}
              placeholder={t("Search tag rules…")}
              aria-label={t("Search tag rules")}
              className="pl-9"
            />
          </div>
          <Select
            value={urlState.status}
            onValueChange={(value) =>
              setUrlState({ status: value as TagRuleStatusFilter })
            }
          >
            <SelectTrigger className="w-36" aria-label={t("Filter by status")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t("All statuses")}</SelectItem>
              <SelectItem value="enabled">{t("Enabled")}</SelectItem>
              <SelectItem value="disabled">{t("Disabled")}</SelectItem>
            </SelectContent>
          </Select>
          <span className="ml-auto text-xs text-muted-foreground">
            {t("Showing {shown} of {total}", {
              shown: filteredRules.length,
              total: rules.length,
            })}
          </span>
          {hasRuleFilters ? (
            <Button variant="ghost" size="sm" onClick={clearRuleFilters}>
              {t("Clear filters")}
            </Button>
          ) : null}
        </div>
      ) : null}

      {applyResult ? (
        <div
          role="status"
          aria-live="polite"
          className="flex flex-col gap-2 rounded-lg border border-ok/30 bg-ok-soft px-4 py-3 text-xs sm:flex-row sm:items-center sm:justify-between"
        >
          <div className="flex items-start gap-2.5">
            <Check className="mt-0.5 size-4 shrink-0 text-status-success" />
            <div>
              <p className="font-medium text-foreground">{t("Rules applied")}</p>
              <p className="text-muted-foreground">
                {t("Matched {nodes} nodes · Added {added} tags · Removed {removed} tags · {time}", {
                  nodes: applyResult.matchedNodes.toLocaleString(),
                  added: applyResult.added.toLocaleString(),
                  removed: applyResult.removed.toLocaleString(),
                  time: formatDateTime(applyResult.appliedAt),
                })}
              </p>
            </div>
          </div>
          <Button variant="ghost" size="xs" onClick={() => setApplyResult(null)}>
            {t("Dismiss")}
          </Button>
        </div>
      ) : null}

      {needsApply ? (
        <div
          role="status"
          aria-live="polite"
          className="flex flex-col gap-2 rounded-lg border border-warn/30 bg-warn-soft px-4 py-3 text-xs sm:flex-row sm:items-center sm:justify-between"
        >
          <div className="flex items-start gap-2.5">
            <AlertTriangle className="mt-0.5 size-4 shrink-0 text-status-warning" />
            <div>
              <p className="font-medium text-foreground">{t("Rules changed — Apply to update node tags")}</p>
              <p className="text-muted-foreground">
                {t("Editing or reordering a rule does not rewrite existing node tags. Run Apply now to rebuild rule-origin tags from the current rule set.")}
              </p>
            </div>
          </div>
          <Button
            variant="outline"
            size="xs"
            onClick={handleApplyRequest}
            disabled={applying}
          >
            {applying ? (
              <Loader2 className="size-3.5 animate-spin" />
            ) : (
              <WandSparkles className="size-3.5" />
            )}
            {t("Apply now")}
          </Button>
        </div>
      ) : null}

      {applyError ? (
        <div className="flex items-center justify-between gap-3 rounded-lg border border-destructive/30 bg-destructive/5 px-4 py-3 text-xs">
          <div className="flex items-center gap-2 text-destructive">
            <AlertTriangle className="size-4 shrink-0" />
            <span>{applyError}</span>
          </div>
          <Button variant="outline" size="xs" onClick={() => void handleApply()}>
            {t("Retry")}
          </Button>
        </div>
      ) : null}

      {actionError ? (
        <p role="alert" className="text-sm text-destructive">
          {actionError}
        </p>
      ) : null}

      {error ? (
        <div className="flex items-center justify-between gap-3 rounded-lg border border-destructive/30 bg-destructive/5 px-4 py-3 text-xs">
          <div className="flex items-center gap-2 text-destructive">
            <AlertTriangle className="size-4 shrink-0" />
            <span>{error}</span>
          </div>
          <Button variant="outline" size="xs" onClick={() => void load()}>
            {t("Retry")}
          </Button>
        </div>
      ) : null}

      {loading ? (
        <div className="space-y-2" aria-busy="true">
          <span role="status" className="sr-only">
            Loading tag rules
          </span>
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
        </div>
      ) : rules.length === 0 && !error ? (
        <div className="rounded-lg border border-hairline bg-sunken/40 px-6 py-8 text-center">
          <p className="text-[15px] font-semibold">{t("No tag rules yet")}</p>
          <p className="mt-1 text-sm text-muted-foreground">
            {t("Use “{action}” at the top right to create the first one.", {
              action: t("New rule"),
            })}
          </p>
        </div>
      ) : filteredRules.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-3 rounded-lg border border-hairline bg-sunken/40 px-6 py-10 text-center">
          <p className="text-sm font-medium">
            {t("No tag rules match the current filters.")}
          </p>
          {hasRuleFilters ? (
            <Button variant="outline" size="sm" onClick={clearRuleFilters}>
              {t("Clear filters")}
            </Button>
          ) : null}
        </div>
      ) : (
        <div className="space-y-2">
          {hasRuleFilters ? (
            <p className="text-xs text-muted-foreground">
              {t("Clear filters to reorder rule priorities.")}
            </p>
          ) : null}
          <div className="overflow-x-auto border-t border-border/70">
            <table className="w-full table-fixed border-collapse text-left text-xs">
              <thead>
                <tr className="nh-table-head">
                  <th scope="col" className="w-[7%] py-2.5 pr-2 font-medium">
                    {t("Priority")}
                  </th>
                  <th scope="col" className="w-[23%] px-2 py-2.5 font-medium">
                    {t("Name")}
                  </th>
                  <th scope="col" className="w-[28%] px-2 py-2.5 font-medium">
                    {t("Tags")}
                  </th>
                  <th
                    scope="col"
                    aria-sort={countSort === "asc" ? "ascending" : countSort === "desc" ? "descending" : "none"}
                    className="w-[9%] px-2 py-2.5 font-medium"
                  >
                    <IconTooltip label={t("Sort by node count")}>
                      <button
                        type="button"
                        onClick={() =>
                          setCountSort((current) =>
                            current === "none" ? "desc" : current === "desc" ? "asc" : "none",
                          )
                        }
                        className="inline-flex items-center gap-0.5 hover:text-foreground"
                      >
                        {t("Node count")}
                        <ChevronDown
                          className={cn(
                            "size-3 transition-transform",
                            countSort === "none" && "opacity-35",
                            countSort === "asc" && "rotate-180",
                          )}
                        />
                      </button>
                    </IconTooltip>
                  </th>
                  <th scope="col" className="w-[9%] px-2 py-2.5 font-medium">
                    {t("Status")}
                  </th>
                  <th scope="col" className="w-[20%] py-2.5 pl-2 text-right font-medium">
                    {t("Actions")}
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border/60">
                {sortedRules.slice(0, visibleRuleCount).map((rule) => {
                  const globalIndex = orderedRules.findIndex((item) => item.id === rule.id);
                  const busy = moving !== null;
                  const canMoveUp = !hasRuleFilters && globalIndex > 0;
                  const canMoveDown =
                    !hasRuleFilters &&
                    globalIndex >= 0 &&
                    globalIndex < orderedRules.length - 1;
                  const deleting = deletingId === rule.id;
                  const toggling = togglingId === rule.id;
                  const movingDirection = moving?.id === rule.id ? moving.direction : null;
                  return (
                    <tr key={rule.id} className="nh-table-row t-color">
                      <td className="py-2.5 pr-2 align-middle">
                        <Badge
                          variant="outline"
                          className="border-border bg-muted font-mono text-[10px] text-muted-foreground"
                        >
                          P{rule.priority}
                        </Badge>
                      </td>
                      <td className="px-2 py-2.5 align-middle">
                        <span className="block truncate font-medium text-foreground" title={rule.name}>
                          {rule.name}
                        </span>
                        <span className="text-[10px] text-muted-foreground">
                          {formatDateTime(rule.updatedAt)}
                        </span>
                      </td>
                      <td className="px-2 py-2.5 align-middle">
                        <div className="flex flex-wrap gap-1">
                          {rule.add.length > 0 ? (
                            <TagChips tags={rule.add} tone="add" />
                          ) : null}
                          {rule.remove.length > 0 ? (
                            <TagChips tags={rule.remove} tone="remove" />
                          ) : null}
                        </div>
                      </td>
                      <td className="px-2 py-2.5 align-middle">
                        <span className="font-mono text-foreground">
                          {ruleNodeCount(rule, tagCounts)}
                        </span>
                      </td>
                      <td className="px-2 py-2.5 align-middle">
                        <Badge
                          variant="outline"
                          className={cn(
                            "text-[10px]",
                            rule.enabled
                              ? "border-ok/30 bg-ok-soft text-status-success"
                              : "border-border text-muted-foreground",
                          )}
                        >
                          {rule.enabled ? t("Enabled") : t("Disabled")}
                        </Badge>
                      </td>
                      <td className="py-2.5 pl-2 text-right align-middle">
                        <div className="inline-flex items-center justify-end gap-0.5">
                          <IconTooltip label={t("Move {name} up", { name: rule.name })}>
                            <span className="inline-flex">
                              <Button
                                type="button"
                                variant="ghost"
                                size="icon-xs"
                                onClick={() => void handleMove(rule, -1)}
                                disabled={busy || !canMoveUp}
                                aria-label={t("Move {name} up", { name: rule.name })}
                              >
                                {movingDirection === -1 ? (
                                  <Loader2 className="size-3.5 animate-spin" />
                                ) : (
                                  <ChevronUp className="size-3.5" />
                                )}
                              </Button>
                            </span>
                          </IconTooltip>
                          <IconTooltip label={t("Move {name} down", { name: rule.name })}>
                            <span className="inline-flex">
                              <Button
                                type="button"
                                variant="ghost"
                                size="icon-xs"
                                onClick={() => void handleMove(rule, 1)}
                                disabled={busy || !canMoveDown}
                                aria-label={t("Move {name} down", { name: rule.name })}
                              >
                                {movingDirection === 1 ? (
                                  <Loader2 className="size-3.5 animate-spin" />
                                ) : (
                                  <ChevronDown className="size-3.5" />
                                )}
                              </Button>
                            </span>
                          </IconTooltip>
                          <IconTooltip label={t("Edit {name}", { name: rule.name })}>
                            <span className="inline-flex">
                              <Button
                                type="button"
                                variant="ghost"
                                size="icon-xs"
                                onClick={() => handleEdit(rule)}
                                disabled={busy}
                                aria-label={t("Edit {name}", { name: rule.name })}
                              >
                                <Pencil className="size-3.5" />
                              </Button>
                            </span>
                          </IconTooltip>
                          <IconTooltip
                            label={
                              rule.enabled
                                ? t("Disable {name}", { name: rule.name })
                                : t("Enable {name}", { name: rule.name })
                            }
                          >
                            <span className="inline-flex">
                              <Button
                                type="button"
                                variant="ghost"
                                size="icon-xs"
                                onClick={() => void handleToggleEnabled(rule)}
                                disabled={busy || toggling || deleting}
                                aria-label={
                                  rule.enabled
                                    ? t("Disable {name}", { name: rule.name })
                                    : t("Enable {name}", { name: rule.name })
                                }
                              >
                                {toggling ? (
                                  <Loader2 className="size-3.5 animate-spin" />
                                ) : (
                                  <Power className="size-3.5" />
                                )}
                              </Button>
                            </span>
                          </IconTooltip>
                          <IconTooltip label={t("Delete {name}", { name: rule.name })}>
                            <span className="inline-flex">
                              <Button
                                type="button"
                                variant="ghost"
                                size="icon-xs"
                                className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                                onClick={() => void handleDelete(rule)}
                                disabled={deleting || busy}
                                aria-label={t("Delete {name}", { name: rule.name })}
                              >
                                {deleting ? (
                                  <Loader2 className="size-3.5 animate-spin" />
                                ) : (
                                  <Trash2 className="size-3.5" />
                                )}
                              </Button>
                            </span>
                          </IconTooltip>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {editor ? (
        <TagRuleDialog
          key={editor.rule?.id ?? `new-${editor.initialCondition ?? ""}`}
          open
          rule={editor.rule ?? undefined}
          initialCondition={editor.initialCondition}
          onOpenChange={(open) => {
            if (!open) setEditor(null);
          }}
          onSaved={handleSaved}
        />
      ) : null}
      <TagNodesDialog
        tagKey={activeTagKey}
        onOpenChange={(open) => {
          if (!open) setActiveTagKey(null);
        }}
        onChanged={() => void load(true)}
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

function TagChips({ tags, tone }: { tags: string[]; tone: "add" | "remove" }) {
  if (!tags.length) {
    return <span className="text-xs text-muted-foreground">{t("None")}</span>;
  }
  return (
    <div className="flex flex-wrap gap-1">
      {tags.map((tag) => (
        <Badge
          key={tag}
          variant="outline"
          className={cn(
            "font-mono text-xs",
            tone === "add"
              ? "border-ok/30 bg-ok-soft text-status-success"
              : "border-danger/30 bg-danger-soft text-status-danger",
          )}
        >
          {tone === "add" ? "+" : "−"} <span title={tag}>{formatTagLabel(tag)}</span>
        </Badge>
      ))}
    </div>
  );
}

function TagRuleDialog({
  open,
  rule,
  initialCondition = "",
  onOpenChange,
  onSaved,
}: {
  open: boolean;
  rule?: TagRule;
  initialCondition?: string;
  onOpenChange: (open: boolean) => void;
  onSaved: () => void;
}) {
  // The parent remounts this dialog per rule (key), so initial state can be
  // derived from props without a syncing effect.
  const isEdit = Boolean(rule);
  const [name, setName] = useState(rule?.name ?? "");
  const [condition, setCondition] = useState(rule?.condition ?? initialCondition);
  const [add, setAdd] = useState(rule ? rule.add.join(", ") : "");
  const [remove, setRemove] = useState(rule ? rule.remove.join(", ") : "");
  const [priority, setPriority] = useState(
    rule ? String(rule.priority) : "100",
  );
  const [enabled, setEnabled] = useState(rule?.enabled ?? true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleOpenChange = (next: boolean) => {
    if (!next) onOpenChange(false);
  };

  const addParsed = parseTagList(add);
  const removeParsed = parseTagList(remove);
  const overlapping = addParsed.tags.filter((tag) =>
    removeParsed.tags.includes(tag),
  );
  const nameValid = name.trim().length > 0;
  const conditionValid = condition.trim().length > 0;
  const priorityValue = Number(priority);
  const priorityValid =
    priority.trim().length > 0 &&
    Number.isInteger(priorityValue) &&
    priorityValue >= PRIORITY_MIN &&
    priorityValue <= PRIORITY_MAX;
  const tagsValid =
    addParsed.invalid.length === 0 &&
    addParsed.reserved.length === 0 &&
    removeParsed.invalid.length === 0 &&
    removeParsed.reserved.length === 0 &&
    overlapping.length === 0;
  const hasTags = addParsed.tags.length + removeParsed.tags.length > 0;
  const canSubmit =
    nameValid && conditionValid && priorityValid && tagsValid && hasTags;

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault();
    if (!canSubmit) return;
    setSaving(true);
    setError(null);

    const input: CreateTagRuleInput = {
      name: name.trim(),
      condition: condition.trim(),
      add: addParsed.tags,
      remove: removeParsed.tags,
      priority: priorityValue,
      enabled,
    };

    try {
      if (rule) {
        await updateTagRule(rule.id, input);
      } else {
        await createTagRule(input);
      }
      onSaved();
    } catch (err) {
      setError(
        err instanceof Error
          ? err.message
          : rule
            ? t("Failed to update tag rule")
            : t("Failed to create tag rule"),
      );
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent>
        <form onSubmit={(event) => void handleSubmit(event)}>
          <DialogHeader>
            <DialogTitle>
              {isEdit ? t("Edit tag rule") : t("New tag rule")}
            </DialogTitle>
            <DialogDescription>
              {t("Every node matching the condition receives the added tags and loses the removed tags. Rule tags override auto tags, while manual tags always take precedence.")}
              {isEdit
                ? " " + t("Saving does not rewrite node tags until Apply now runs.")
                : null}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-5">
            <Field label={t("Name")} htmlFor="tag-rule-name">
              <Input
                id="tag-rule-name"
                value={name}
                onChange={(event) => setName(event.target.value)}
                placeholder={t("Streaming-capable nodes")}
                autoFocus
              />
            </Field>

            <QueryExpressionField
              id="tag-rule-condition"
              label={t("Condition")}
              value={condition}
              onChange={setCondition}
              hint={t("Same query syntax as Nodes: src:<uuid>, proto:, vis:, trust:, tier:, enabled:, flag:blocked, tag:value, and * wildcard for display_name/server.")}
            />

            <TagListField
              id="tag-rule-add"
              label={t("Add tags")}
              value={add}
              onChange={setAdd}
              placeholder="use:streaming, use:media"
              parsed={addParsed}
            />
            <TagListField
              id="tag-rule-remove"
              label={t("Remove tags")}
              value={remove}
              onChange={setRemove}
              placeholder="flag:blocked"
              parsed={removeParsed}
            />

            {overlapping.length > 0 ? (
              <p className="text-xs text-destructive">
                A tag cannot be both added and removed: {overlapping.join(", ")}
                .
              </p>
            ) : null}

            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Priority")} htmlFor="tag-rule-priority">
                <Input
                  id="tag-rule-priority"
                  type="number"
                  min={PRIORITY_MIN}
                  max={PRIORITY_MAX}
                  step={1}
                  inputMode="numeric"
                  value={priority}
                  onChange={(event) => setPriority(event.target.value)}
                  aria-describedby="tag-rule-priority-hint"
                  aria-invalid={!priorityValid}
                />
                <p
                  id="tag-rule-priority-hint"
                  className="text-xs text-muted-foreground"
                >
                  {t("Default 100 · range {min} to {max}; lower values run first.", { min: PRIORITY_MIN, max: PRIORITY_MAX })}
                </p>
              </Field>
              <div className="flex items-end pb-1">
                <label className="flex items-center gap-2 text-sm font-medium">
                  <Checkbox
                    checked={enabled}
                    onCheckedChange={(checked) => setEnabled(checked === true)}
                  />
                  {isEdit
                    ? t("Rule is enabled")
                    : t("Enable this rule after creation")}
                </label>
              </div>
            </div>

            {!canSubmit ? (
              <p className="text-xs text-muted-foreground">
                {!nameValid
                  ? t("A rule name is required.")
                  : !conditionValid
                    ? t("A node condition is required.")
                    : !priorityValid
                      ? `Priority must be a whole number between ${PRIORITY_MIN} and ${PRIORITY_MAX}.`
                      : !tagsValid
                        ? overlapping.length > 0
                          ? t("Fix the conflicting add and remove tags above.")
                          : t("Fix the tag errors above before submitting.")
                        : t("Add at least one tag to add or remove.")}
              </p>
            ) : null}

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
              ) : isEdit ? (
                <Save className="size-4" />
              ) : (
                <Plus className="size-4" />
              )}
              {isEdit ? "Save changes" : t("Create rule")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function TagListField({
  id,
  label,
  value,
  onChange,
  placeholder,
  parsed,
}: {
  id: string;
  label: string;
  value: string;
  onChange: (value: string) => void;
  placeholder: string;
  parsed: ReturnType<typeof parseTagList>;
}) {
  const invalid = parsed.invalid.length > 0;
  const reserved = parsed.reserved.length > 0;
  const hintId = `${id}-hint`;

  return (
    <div className="space-y-2">
      <label htmlFor={id} className="text-sm font-medium">
        {label}
      </label>
      <Input
        id={id}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        placeholder={placeholder}
        className="font-mono text-sm"
        spellCheck={false}
        aria-describedby={hintId}
        aria-invalid={invalid || reserved || undefined}
      />
      <p id={hintId} className="text-xs text-muted-foreground">
        {t("Tags are stored as top-level")} <code className="font-mono">add</code>{" "}
        {t("and")} <code className="font-mono">remove</code>{" "}
        {t("arrays. Comma or newline separated")}{" "}
        <code className="font-mono">namespace:value</code> {t("tags.")}{" "}
        {t("Reserved namespaces proto, vis, trust, src, country, asn, iptype and speed, plus query range prefixes such as latency or score, are managed by the system.")}
      </p>
      {invalid ? (
        <p className="text-xs text-destructive">
          {t("Invalid tag format: {tags}. Use a lowercase namespace:value pair with no whitespace.", { tags: parsed.invalid.join(", ") })}
        </p>
      ) : null}
      {reserved ? (
        <p className="text-xs text-destructive">
          {t("Reserved namespace: {tags}. These tags cannot be set by rules.", { tags: parsed.reserved.join(", ") })}
        </p>
      ) : null}
    </div>
  );
}
