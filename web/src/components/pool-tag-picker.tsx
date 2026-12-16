import { useEffect, useMemo, useState } from "react";
import { Check, Filter, Loader2, RotateCcw, Tag } from "lucide-react";

import { listNodes, type ProxyNode } from "@/lib/api";
import { nodePrimaryLabel } from "@/lib/node-format";
import { formatTagLabel } from "@/lib/tag-labels";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

interface PoolTagPickerProps {
  expression: string;
  onChange: (nextExpression: string) => void;
}

type TagCategory = "region" | "role" | "line" | "cap" | "proto" | "other";

const CATEGORY_META: Array<{ key: TagCategory; label: string }> = [
  { key: "region", label: "地区标签" },
  { key: "role", label: "用途角色" },
  { key: "line", label: "线路质量" },
  { key: "cap", label: "解锁能力" },
  { key: "proto", label: "传输协议" },
  { key: "other", label: "自定义标签" },
];

const INTERNAL_PREFIXES = ["src:", "vis:", "trust:", "tier:", "enabled:", "flag:"];

function classifyTag(tag: string): TagCategory {
  if (tag.startsWith("region:")) return "region";
  if (tag.startsWith("role:")) return "role";
  if (tag.startsWith("line:")) return "line";
  if (tag.startsWith("cap:")) return "cap";
  if (tag.startsWith("proto:")) return "proto";
  return "other";
}

/**
 * Extract selected tag tokens (e.g. `region:jp`, `cap:ai`, `proto:vless`) from an
 * expression string so button highlights stay synced with manual edits.
 */
function parseSelectedTags(expression: string): string[] {
  const tokens = expression.match(/(?:tag:)?[a-zA-Z0-9_-]+:[a-zA-Z0-9_.*-]+/g) ?? [];
  const normalized = tokens
    .map((t) => (t.startsWith("tag:") ? t.slice(4) : t))
    .filter((t) => !INTERNAL_PREFIXES.some((p) => t.startsWith(p)));
  return Array.from(new Set(normalized));
}

function buildTagExpression(tags: string[], joinOp: "AND" | "OR"): string {
  if (tags.length === 0) return "";
  return tags.join(` ${joinOp} `);
}

function nodeMatchesTag(node: ProxyNode, tag: string): boolean {
  if (tag.startsWith("proto:")) {
    return node.protocol.toLowerCase() === tag.slice(6).toLowerCase();
  }
  return (node.tags ?? []).includes(tag);
}

export function PoolTagPicker({ expression, onChange }: PoolTagPickerProps) {
  const [nodes, setNodes] = useState<ProxyNode[]>([]);
  const [loading, setLoading] = useState(true);
  const [joinOp, setJoinOp] = useState<"AND" | "OR">(() =>
    /\bOR\b/i.test(expression) && !/\bAND\b/i.test(expression) ? "OR" : "AND"
  );

  useEffect(() => {
    let cancelled = false;
    listNodes({ q: "enabled:true", limit: 300 })
      .then((res) => {
        if (!cancelled) {
          setNodes(res.nodes ?? []);
        }
      })
      .catch(() => {
        if (!cancelled) {
          setNodes([]);
        }
      })
      .finally(() => {
        if (!cancelled) {
          setLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const selectedTags = useMemo(() => parseSelectedTags(expression), [expression]);

  const groupedTags = useMemo(() => {
    const counts = new Map<string, number>();
    for (const node of nodes) {
      const protoTag = `proto:${node.protocol.toLowerCase()}`;
      counts.set(protoTag, (counts.get(protoTag) ?? 0) + 1);
      for (const rawTag of node.tags ?? []) {
        const tag = rawTag.trim();
        if (!tag || INTERNAL_PREFIXES.some((p) => tag.startsWith(p))) continue;
        counts.set(tag, (counts.get(tag) ?? 0) + 1);
      }
    }
    const groups: Record<TagCategory, Array<{ tag: string; count: number }>> = {
      region: [],
      role: [],
      line: [],
      cap: [],
      proto: [],
      other: [],
    };
    for (const [tag, count] of counts.entries()) {
      groups[classifyTag(tag)].push({ tag, count });
    }
    for (const cat of Object.keys(groups) as TagCategory[]) {
      groups[cat].sort((a, b) => b.count - a.count || a.tag.localeCompare(b.tag));
    }
    return groups;
  }, [nodes]);

  const matchedNodes = useMemo(() => {
    if (selectedTags.length === 0) return nodes;
    return nodes.filter((node) => {
      if (joinOp === "OR") {
        return selectedTags.some((tag) => nodeMatchesTag(node, tag));
      }
      return selectedTags.every((tag) => nodeMatchesTag(node, tag));
    });
  }, [nodes, selectedTags, joinOp]);

  const handleToggleTag = (tag: string) => {
    const exists = selectedTags.includes(tag);
    const nextTags = exists
      ? selectedTags.filter((item) => item !== tag)
      : [...selectedTags, tag];
    onChange(buildTagExpression(nextTags, joinOp));
  };

  const handleSwitchOp = (nextOp: "AND" | "OR") => {
    setJoinOp(nextOp);
    if (selectedTags.length > 0) {
      onChange(buildTagExpression(selectedTags, nextOp));
    }
  };

  const handleClear = () => {
    onChange("");
  };

  return (
    <div className="space-y-3 rounded-lg border border-border/70 bg-muted/20 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2 text-xs font-medium text-foreground">
          <Tag className="h-3.5 w-3.5 text-primary" />
          <span>按节点标签快速筛选</span>
          <Badge variant="outline" className="font-mono text-[11px] font-normal">
            {loading ? "统计中..." : `预计命中 ${matchedNodes.length} / ${nodes.length} 个启用节点`}
          </Badge>
        </div>

        <div className="flex items-center gap-1.5">
          <div className="inline-flex rounded-md border border-border bg-background p-0.5 text-[11px]">
            <button
              type="button"
              onClick={() => handleSwitchOp("AND")}
              className={cn(
                "rounded px-2 py-0.5 font-medium transition-colors",
                joinOp === "AND"
                  ? "bg-primary text-primary-foreground"
                  : "text-muted-foreground hover:text-foreground"
              )}
              title="同时满足所选全部标签"
            >
              同时满足 (AND)
            </button>
            <button
              type="button"
              onClick={() => handleSwitchOp("OR")}
              className={cn(
                "rounded px-2 py-0.5 font-medium transition-colors",
                joinOp === "OR"
                  ? "bg-primary text-primary-foreground"
                  : "text-muted-foreground hover:text-foreground"
              )}
              title="满足任意一个标签即可"
            >
              满足其一 (OR)
            </button>
          </div>
          {selectedTags.length > 0 && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-6 px-2 text-[11px] text-muted-foreground"
              onClick={handleClear}
            >
              <RotateCcw className="mr-1 h-3 w-3" />
              清空
            </Button>
          )}
        </div>
      </div>

      {loading ? (
        <div className="flex items-center gap-2 py-2 text-xs text-muted-foreground">
          <Loader2 className="h-3.5 w-3.5 animate-spin" />
          <span>正在加载可用节点标签...</span>
        </div>
      ) : (
        <div className="space-y-2">
          {CATEGORY_META.map(({ key, label }) => {
            const items = groupedTags[key];
            if (!items || items.length === 0) return null;
            return (
              <div key={key} className="flex flex-wrap items-center gap-1.5">
                <span className="w-16 shrink-0 text-[11px] text-muted-foreground">{label}</span>
                <div className="flex flex-1 flex-wrap gap-1.5">
                  {items.slice(0, 12).map(({ tag, count }) => {
                    const active = selectedTags.includes(tag);
                    return (
                      <button
                        key={tag}
                        type="button"
                        onClick={() => handleToggleTag(tag)}
                        className={cn(
                          "inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-[11px] transition-colors",
                          active
                            ? "border-primary bg-primary/15 font-medium text-primary"
                            : "border-border/70 bg-background text-muted-foreground hover:border-foreground/30 hover:text-foreground"
                        )}
                      >
                        {active && <Check className="h-3 w-3 shrink-0" />}
                        <span>{formatTagLabel(tag)}</span>
                        <span className="font-mono text-[10px] opacity-70">{count}</span>
                      </button>
                    );
                  })}
                </div>
              </div>
            );
          })}
          {Object.values(groupedTags).every((list) => list.length === 0) && (
            <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
              <Filter className="h-3.5 w-3.5" />
              <span>当前暂无已打标节点，可先在“节点管理”为节点打标或直接填写表达式。</span>
            </div>
          )}
        </div>
      )}

      {!loading && matchedNodes.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5 border-t border-border/50 pt-2">
          <span className="text-[11px] text-muted-foreground">命中最前节点：</span>
          {matchedNodes.slice(0, 5).map((node) => {
            const label = nodePrimaryLabel(node);
            return (
              <Badge
                key={node.id}
                variant="secondary"
                className="max-w-[190px] truncate text-[11px] font-normal"
                title={label}
              >
                {label}
              </Badge>
            );
          })}
          {matchedNodes.length > 5 && (
            <span className="text-[11px] text-muted-foreground">+{matchedNodes.length - 5} 个</span>
          )}
        </div>
      )}
    </div>
  );
}
