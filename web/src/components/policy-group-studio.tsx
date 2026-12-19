import { useMemo, useState } from "react"
import {
  ArrowDown,
  ArrowUp,
  Bot,
  Check,
  ChevronDown,
  ChevronRight,
  Code2,
  Eye,
  Film,
  Gamepad2,
  GitBranch,
  Home,
  Layers,
  Loader2,
  Lock,
  Plus,
  Save,
  Search,
  Send,
  ShieldAlert,
  ShieldBan,
  Sparkles,
  Tags,
  Trash2,
} from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import {
  BUILTIN_POLICY_GROUP_PRESETS,
  matchNodesForPolicyGroup,
  nodeFriendlyLabel,
  sortPolicyGroupsRecommended,
} from "@/lib/policy-group-eval"
import { formatTagLabel } from "@/lib/tag-labels"
import type {
  Chain,
  PolicyGroupSpec,
  PolicyGroupType,
  PolicyLBStrategy,
  PolicyNodeMode,
  ProxyNode,
} from "@/lib/api"
import { cn } from "@/lib/utils"

const CATEGORY_OPTIONS: Array<{ value: string; label: string }> = [
  { value: "ai", label: "AI 服务" },
  { value: "streaming", label: "流媒体" },
  { value: "social", label: "即时通讯 / 社交" },
  { value: "dev", label: "开发与云服务" },
  { value: "gaming", label: "游戏低延迟" },
  { value: "direct", label: "直连分流" },
  { value: "reject", label: "拦截去广告" },
  { value: "custom", label: "自定义业务" },
]

const GROUP_TYPE_OPTIONS: Array<{ value: PolicyGroupType; label: string; hint: string }> = [
  { value: "select", label: "手动选择 (select)", hint: "客户端可随时手选节点或子分组" },
  { value: "url-test", label: "自动测速 (url-test)", hint: "自动挑延迟最低的可用节点" },
  { value: "fallback", label: "故障转移 (fallback)", hint: "按顺序优先用首位，不通自动切下一个" },
  { value: "load-balance", label: "负载均衡 (load-balance)", hint: "多节点分摊连接，适合并发访问" },
]

const NODE_MODE_TABS: Array<{ value: PolicyNodeMode; label: string }> = [
  { value: "tag", label: "按节点标签" },
  { value: "groups", label: "引用分组/地区" },
  { value: "regex", label: "正则过滤" },
  { value: "manual", label: "手动勾选节点" },
  { value: "chain", label: "绑定中转链" },
]

const REGEX_SHORTCUTS: Array<{ label: string; inc: string; exc: string }> = [
  { label: "AI 可用(排香港)", inc: "US|美国|JP|日本|SG|新加坡|TW|台湾|DE|GB", exc: "HK|香港|过期|剩余" },
  { label: "专线 IPLC/CN2", inc: "IPLC|IEPL|专线|CN2|GIA|BGP", exc: "过期|剩余" },
  { label: "家宽住宅原生", inc: "家宽|住宅|原生|ISP|Native|Residential", exc: "过期|剩余" },
  { label: "亚太低延迟", inc: "HK|香港|JP|日本|SG|新加坡|TW|台湾", exc: "过期|剩余" },
]

const BUILTIN_GROUP_REFS = [
  "AUTO",
  "FALLBACK",
  "HK",
  "TW",
  "JP",
  "SG",
  "US",
  "KR",
  "AU",
  "UK",
  "DE",
  "EU",
  "PROXY",
  "DIRECT",
  "REJECT",
]

function categoryIcon(category?: string) {
  switch (category) {
    case "ai":
      return Bot
    case "streaming":
      return Film
    case "social":
      return Send
    case "dev":
      return Code2
    case "gaming":
      return Gamepad2
    case "direct":
      return Home
    case "reject":
      return ShieldBan
    default:
      return Layers
  }
}

function categoryAccent(category?: string): string {
  switch (category) {
    case "ai":
      return "text-status-accent"
    case "streaming":
      return "text-status-success"
    case "social":
      return "text-status-info"
    case "dev":
      return "text-primary"
    case "gaming":
      return "text-status-warning"
    case "direct":
      return "text-status-good"
    case "reject":
      return "text-status-danger"
    default:
      return "text-primary"
  }
}

export function PolicyGroupStudio({
  groups,
  onChange,
  onOrderChange,
  nodes,
  chains,
  selectedGroupId,
  onSelectGroupId,
  dirty = false,
  saving = false,
  onSave,
}: {
  groups: PolicyGroupSpec[]
  onChange: (next: PolicyGroupSpec[]) => void
  onOrderChange?: (next: PolicyGroupSpec[]) => void
  nodes: ProxyNode[]
  chains: Chain[]
  selectedGroupId?: string | null
  onSelectGroupId?: (id: string | null) => void
  dirty?: boolean
  saving?: boolean
  onSave?: () => void
}) {
  const [internalOpenId, setInternalOpenId] = useState<string | null>(null)
  const [nodeSearch, setNodeSearch] = useState("")
  const [previewGroupId, setPreviewGroupId] = useState<string | null>(null)
  const [previewSearch, setPreviewSearch] = useState("")
  const openId = selectedGroupId !== undefined ? selectedGroupId : internalOpenId
  const setOpenId = (id: string | null) => {
    if (onSelectGroupId) onSelectGroupId(id)
    else setInternalOpenId(id)
  }

  // Collect all custom & classification tags present on live nodes so users can pick with 1 click.
  const tagCounts = useMemo(() => {
    const map = new Map<string, number>()
    const presetTags = [
      "cap:ai",
      "cap:openai",
      "cap:claude",
      "cap:gemini",
      "cap:grok",
      "cap:streaming",
      "role:relay",
      "role:landing",
      "line:iplc",
      "line:residential",
      "line:fast",
      "region:hk",
      "region:tw",
      "region:jp",
      "region:sg",
      "region:us",
      "region:eu",
    ]
    for (const pt of presetTags) map.set(pt, 0)
    for (const n of nodes) {
      for (const raw of n.tags ?? []) {
        const key = raw?.toLowerCase()
        if (!key) continue
        if (/^(proto|vis|trust|src|probe|reachability|country|asn|speed|latency|throughput|score|unlock_count|last_seen|last_checked):/.test(key)) {
          continue
        }
        map.set(key, (map.get(key) ?? 0) + 1)
      }
      const country = n.country?.trim().toLowerCase()
      if (country) {
        const rk = `region:${country}`
        if (map.has(rk)) map.set(rk, Math.max(map.get(rk) ?? 0, 1))
      }
    }
    return [...map.entries()].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
  }, [nodes])

  const updateGroup = (id: string, patch: Partial<PolicyGroupSpec>) => {
    onChange(groups.map((g) => (g.id === id ? { ...g, ...patch } : g)))
  }

  const commitOrder = (next: PolicyGroupSpec[]) => {
    if (onOrderChange) {
      onOrderChange(next)
    } else {
      onChange(next)
    }
  }

  const moveGroup = (index: number, delta: -1 | 1) => {
    const target = index + delta
    if (target < 0 || target >= groups.length) return
    const next = [...groups]
    const [item] = next.splice(index, 1)
    next.splice(target, 0, item)
    commitOrder(next)
  }

  const removeGroup = (id: string) => {
    onChange(groups.filter((g) => g.id !== id))
    if (openId === id) setOpenId(null)
  }

  const addCustomGroup = () => {
    const id = `custom-${Date.now().toString(36)}`
    const next: PolicyGroupSpec = {
      id,
      name: `自定义分组 ${groups.length + 1}`,
      category: "custom",
      type: "select",
      nodeMode: "tag",
      groupRefs: ["AUTO", "PROXY"],
      matchTags: [],
      fallbackTarget: "PROXY",
    }
    onChange([...groups, next])
    setOpenId(id)
  }

  const importMissingPresets = () => {
    const existingNames = new Set(groups.map((g) => g.name.toLowerCase()))
    const additions = BUILTIN_POLICY_GROUP_PRESETS.filter(
      (p) => !existingNames.has(p.name.toLowerCase()),
    )
    if (additions.length === 0) return
    commitOrder(sortPolicyGroupsRecommended([...groups, ...additions]))
  }

  const missingPresetCount = useMemo(() => {
    const existingNames = new Set(groups.map((g) => g.name.toLowerCase()))
    return BUILTIN_POLICY_GROUP_PRESETS.filter(
      (p) => !existingNames.has(p.name.toLowerCase()),
    ).length
  }, [groups])

  const filteredManualNodes = useMemo(() => {
    const q = nodeSearch.trim().toLowerCase()
    if (!q) return nodes.slice(0, 40)
    return nodes
      .filter((n) => {
        const hay = `${nodeFriendlyLabel(n)} ${n.displayName || ""} ${n.country || ""} ${n.protocol}`.toLowerCase()
        return hay.includes(q)
      })
      .slice(0, 40)
  }, [nodeSearch, nodes])

  const previewGroup = useMemo(
    () => (previewGroupId ? groups.find((g) => g.id === previewGroupId) ?? null : null),
    [groups, previewGroupId],
  )

  const previewMatch = useMemo(
    () => (previewGroup ? matchNodesForPolicyGroup(previewGroup, nodes, chains) : null),
    [chains, nodes, previewGroup],
  )

  const filteredPreviewNodes = useMemo(() => {
    if (!previewMatch) return []
    const q = previewSearch.trim().toLowerCase()
    if (!q) return previewMatch.matchedNodes
    return previewMatch.matchedNodes.filter((n) => {
      const hay = `${nodeFriendlyLabel(n)} ${n.country || ""} ${n.protocol} ${(n.tags ?? []).join(" ")}`.toLowerCase()
      return hay.includes(q)
    })
  }, [previewMatch, previewSearch])

  const removeMatchedNodeToManual = (group: PolicyGroupSpec, nodeId: string) => {
    const matched = matchNodesForPolicyGroup(group, nodes, chains).matchedNodes
    const remainingIds = matched.filter((n) => n.id !== nodeId).map((n) => n.id)
    updateGroup(group.id, {
      nodeMode: "manual",
      nodeIds: remainingIds,
    })
  }

  return (
    <div className="space-y-2.5">
      {/* Studio toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
          <Sparkles className="size-3.5 text-primary" />
          <span>业务分流策略组 ({groups.length}) · 可按标签 / 正则 / 地区 / 手动 / 中转链选出口</span>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          {missingPresetCount > 0 ? (
            <Button
              type="button"
              variant="outline"
              size="xs"
              onClick={importMissingPresets}
            >
              <Sparkles className="size-3" />
              补全推荐分组 (+{missingPresetCount})
            </Button>
          ) : null}
          {groups.length > 1 ? (
            <Button
              type="button"
              variant="outline"
              size="xs"
              disabled={saving}
              onClick={() => commitOrder(sortPolicyGroupsRecommended(groups))}
              title="将 AI 专线与高频业务置顶，国内直连 / 广告拦截等基础组自动沉底，并立即保存"
            >
              {saving ? <Loader2 className="size-3 animate-spin" /> : null}
              推荐排序
            </Button>
          ) : null}
          <Button type="button" variant="outline" size="xs" onClick={addCustomGroup}>
            <Plus className="size-3" />
            新建分流组
          </Button>
          {dirty && onSave ? (
            <Button
              type="button"
              size="xs"
              disabled={saving}
              onClick={onSave}
            >
              {saving ? (
                <Loader2 className="size-3 animate-spin" />
              ) : (
                <Save className="size-3" />
              )}
              保存修改
            </Button>
          ) : null}
        </div>
      </div>

      {/* Hairline list of policy groups */}
      {groups.length === 0 ? (
        <div className="rounded-lg border border-hairline bg-sunken/40 px-4 py-5 text-center text-xs text-muted-foreground">
          <p>当前模板尚未配置业务分流策略组，所有规则将走主代理组。</p>
          <Button
            type="button"
            variant="outline"
            size="xs"
            className="mt-2"
            onClick={importMissingPresets}
          >
            <Sparkles className="size-3" />
            {`一键导入 ${BUILTIN_POLICY_GROUP_PRESETS.length} 个常用分流组（OpenAI / Claude / Gemini / Grok / 流媒体等）`}
          </Button>
        </div>
      ) : (
        <div className="divide-y divide-hairline rounded-lg border border-hairline bg-surface">
          {groups.map((pg, idx) => {
            const isOpen = openId === pg.id
            const Icon = categoryIcon(pg.category)
            const match = matchNodesForPolicyGroup(pg, nodes, chains)
            const countText = match.isDirectOnly
              ? "直连"
              : match.isRejectOnly
                ? "拦截"
                : match.matchedChains.length > 0
                  ? `${match.matchedChains.length} 条中转链`
                  : `${match.matchedNodes.length} 节点`

            return (
              <div key={pg.id} className="transition-colors">
                {/* Summary row */}
                <div
                  className={cn(
                    "flex items-center gap-2 px-3 py-2 text-xs transition-colors",
                    isOpen ? "bg-muted/35" : "hover:bg-muted/20",
                  )}
                >
                  <button
                    type="button"
                    onClick={() => setOpenId(isOpen ? null : pg.id)}
                    className="flex min-w-0 flex-1 items-center gap-2 text-left"
                  >
                    {isOpen ? (
                      <ChevronDown className="size-3.5 shrink-0 text-muted-foreground" />
                    ) : (
                      <ChevronRight className="size-3.5 shrink-0 text-muted-foreground" />
                    )}
                    <Icon className={cn("size-3.5 shrink-0", categoryAccent(pg.category))} />
                    <span className="truncate font-medium text-foreground">{pg.name}</span>
                    <Badge variant="outline" className="h-4.5 px-1.5 font-mono text-[10px]">
                      {pg.type}
                    </Badge>
                    <Badge
                      variant="outline"
                      className={cn(
                        "h-4.5 px-1.5 text-[10px]",
                        match.isRejectOnly
                          ? "badge-danger"
                          : match.isDirectOnly
                            ? "badge-info"
                            : match.usesFallback
                              ? "badge-warning"
                              : "badge-success",
                      )}
                    >
                      {countText}
                    </Badge>
                    {(pg.failClosed || pg.fallbackTarget === "REJECT" || Boolean(pg.pinNodeId) || Boolean(pg.pinChainId)) && !match.isRejectOnly ? (
                      <Badge
                        variant="outline"
                        className="badge-danger h-4.5 px-1.5 text-[10px]"
                        title="当组内无可用节点时直接断网 (REJECT)，禁止回退普通节点，防止 IP 污染风控"
                      >
                        {pg.pinChainId
                          ? "锁死链式出口 · Fail-Closed"
                          : pg.pinNodeId
                            ? "锁死单节点 · Fail-Closed"
                            : "无节点直断 REJECT"}
                      </Badge>
                    ) : null}
                    {pg.boundAccount ? (
                      <Badge
                        variant="outline"
                        className="h-4.5 px-1.5 text-[10px] text-primary border-primary/30 bg-primary/5"
                      >
                        <Lock className="mr-0.5 size-2.5" />
                        {pg.boundAccount}
                      </Badge>
                    ) : null}
                  </button>

                  <div className="flex shrink-0 items-center gap-0.5">
                    <button
                      type="button"
                      disabled={idx === 0}
                      onClick={() => moveGroup(idx, -1)}
                      aria-label="上移"
                      className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground disabled:opacity-30"
                    >
                      <ArrowUp className="size-3" />
                    </button>
                    <button
                      type="button"
                      disabled={idx === groups.length - 1}
                      onClick={() => moveGroup(idx, 1)}
                      aria-label="下移"
                      className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground disabled:opacity-30"
                    >
                      <ArrowDown className="size-3" />
                    </button>
                    <button
                      type="button"
                      onClick={() => removeGroup(pg.id)}
                      aria-label={`删除分流组 ${pg.name}`}
                      className="rounded p-1 text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                    >
                      <Trash2 className="size-3" />
                    </button>
                  </div>
                </div>

                {/* Expanded interactive editor */}
                {isOpen ? (
                  <div className="space-y-3 border-t border-border/60 bg-muted/15 px-3.5 py-3 text-xs">
                    {/* Row 1: Name + Category + Strategy */}
                    <div className="grid gap-2.5 sm:grid-cols-3">
                      <div className="space-y-1">
                        <label className="text-[11px] font-medium text-muted-foreground">
                          分流组名称
                        </label>
                        <Input
                          value={pg.name}
                          onChange={(e) => updateGroup(pg.id, { name: e.target.value })}
                          className="h-7.5 text-xs"
                          placeholder="如：AI 服务"
                        />
                      </div>
                      <div className="space-y-1">
                        <label className="text-[11px] font-medium text-muted-foreground">
                          业务分类图标
                        </label>
                        <Select
                          value={pg.category || "custom"}
                          onValueChange={(val) => updateGroup(pg.id, { category: val })}
                        >
                          <SelectTrigger className="h-7.5 text-xs">
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            {CATEGORY_OPTIONS.map((opt) => (
                              <SelectItem key={opt.value} value={opt.value}>
                                {opt.label}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      </div>
                      <div className="space-y-1">
                        <label className="text-[11px] font-medium text-muted-foreground">
                          选节点策略
                        </label>
                        <Select
                          value={pg.type}
                          onValueChange={(val) =>
                            updateGroup(pg.id, {
                              type: val as PolicyGroupType,
                              strategy:
                                val === "load-balance"
                                  ? pg.strategy || "consistent-hashing"
                                  : "",
                            })
                          }
                        >
                          <SelectTrigger className="h-7.5 text-xs">
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            {GROUP_TYPE_OPTIONS.map((opt) => (
                              <SelectItem key={opt.value} value={opt.value}>
                                {opt.label}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      </div>
                    </div>

                    {pg.type === "load-balance" ? (
                      <div className="flex flex-wrap items-center gap-2 rounded-md border border-border/70 bg-background px-2.5 py-2">
                        <span className="text-[11px] font-medium text-muted-foreground">
                          均衡算法：
                        </span>
                        {(
                          [
                            ["consistent-hashing", "一致性哈希（同站点同出口）"],
                            ["round-robin", "轮询分发"],
                            ["sticky-sessions", "会话粘滞（防账号风控）"],
                          ] as Array<[PolicyLBStrategy, string]>
                        ).map(([val, label]) => (
                          <button
                            key={val}
                            type="button"
                            onClick={() => updateGroup(pg.id, { strategy: val })}
                            className={cn(
                              "rounded border px-2 py-0.5 text-[11px] t-color",
                              (pg.strategy || "consistent-hashing") === val
                                ? "border-primary bg-primary/10 font-medium text-primary"
                                : "border-border text-muted-foreground hover:text-foreground",
                            )}
                          >
                            {label}
                          </button>
                        ))}
                      </div>
                    ) : null}

                    {/* Row 2: 5-Mode Exit Selector */}
                    <div className="space-y-2">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <span className="text-[11px] font-medium text-muted-foreground">
                          节点 / 出口来源方式
                        </span>
                        <div className="inline-flex flex-wrap gap-1 rounded-md border border-border/70 bg-background p-0.5">
                          {NODE_MODE_TABS.map((tab) => (
                            <button
                              key={tab.value}
                              type="button"
                              onClick={() => updateGroup(pg.id, { nodeMode: tab.value })}
                              className={cn(
                                "rounded px-2 py-0.5 text-[11px] font-medium transition-colors",
                                pg.nodeMode === tab.value
                                  ? "bg-primary text-primary-foreground"
                                  : "text-muted-foreground hover:text-foreground",
                              )}
                            >
                              {tab.label}
                            </button>
                          ))}
                        </div>
                      </div>

                      {/* Mode: groups */}
                      {pg.nodeMode === "groups" ? (
                        <div className="space-y-1.5 rounded-md border border-border/70 bg-background p-2.5">
                          <p className="text-[11px] text-muted-foreground">
                            勾选此策略组包含的地区优选组或内置目标（顺序即默认优先顺序）：
                          </p>
                          <div className="flex flex-wrap gap-1.5">
                            {[
                              ...BUILTIN_GROUP_REFS,
                              ...groups
                                .filter((peer) => peer.id !== pg.id)
                                .map((peer) => peer.name),
                            ].map((ref) => {
                              const active = (pg.groupRefs ?? []).includes(ref)
                              return (
                                <button
                                  key={ref}
                                  type="button"
                                  onClick={() => {
                                    const curr = pg.groupRefs ?? []
                                    updateGroup(pg.id, {
                                      groupRefs: active
                                        ? curr.filter((x) => x !== ref)
                                        : [...curr, ref],
                                    })
                                  }}
                                  className={cn(
                                    "inline-flex items-center gap-1 rounded-md border px-2 py-0.5 font-mono text-[11px] t-color",
                                    active
                                      ? "border-primary bg-primary/10 font-medium text-primary"
                                      : "border-border text-muted-foreground hover:text-foreground",
                                  )}
                                >
                                  {active ? <Check className="size-3" /> : null}
                                  {ref}
                                </button>
                              )
                            })}
                          </div>
                        </div>
                      ) : null}

                      {/* Mode: tag */}
                      {pg.nodeMode === "tag" ? (
                        <div className="space-y-2 rounded-md border border-border/70 bg-background p-2.5">
                          <div className="flex flex-wrap items-center justify-between gap-2">
                            <span className="inline-flex items-center gap-1 text-[11px] text-muted-foreground">
                              <Tags className="size-3 text-primary" />
                              选择节点标签（自动同步节点库打标结果）：
                            </span>
                            <label className="inline-flex cursor-pointer items-center gap-1.5 text-[11px]">
                              <Checkbox
                                checked={Boolean(pg.matchAllTags)}
                                onCheckedChange={(v) =>
                                  updateGroup(pg.id, { matchAllTags: Boolean(v) })
                                }
                              />
                              <span>须同时满足全部所选标签 (AND)</span>
                            </label>
                          </div>
                          <div className="flex flex-wrap gap-1.5">
                            {tagCounts
                              .filter(([tag]) => {
                                const isBroadAI = tag.toLowerCase() === "cap:ai"
                                if (!isBroadAI) return true
                                const isAggregateAIGroup =
                                  pg.id === "ai" || pg.name.trim() === "AI 服务"
                                const alreadyChecked = (pg.matchTags ?? []).includes(tag)
                                return isAggregateAIGroup || alreadyChecked
                              })
                              .map(([tag, count]) => {
                              const active = (pg.matchTags ?? []).includes(tag)
                              return (
                                <button
                                  key={tag}
                                  type="button"
                                  onClick={() => {
                                    const curr = pg.matchTags ?? []
                                    updateGroup(pg.id, {
                                      matchTags: active
                                        ? curr.filter((x) => x !== tag)
                                        : [...curr, tag],
                                    })
                                  }}
                                  className={cn(
                                    "inline-flex items-center gap-1 rounded-md border px-2 py-0.5 font-mono text-[11px] t-color",
                                    active
                                      ? "border-primary bg-primary/10 font-medium text-primary"
                                      : "border-border text-muted-foreground hover:text-foreground",
                                  )}
                                >
                                  <span>{formatTagLabel(tag)}</span>
                                  <span className="text-[10px] opacity-70">{count}</span>
                                </button>
                              )
                            })}
                          </div>
                          {pg.type === "select" ? (
                            <div className="border-t border-border/50 pt-2">
                              <p className="mb-1 text-[11px] text-muted-foreground">
                                可选置顶快捷分组（方便在客户端一键选地区）：
                              </p>
                              <div className="flex flex-wrap gap-1">
                                {["AUTO", "HK", "TW", "JP", "SG", "US", "KR", "AU", "UK", "DE", "EU", "PROXY"].map((ref) => {
                                  const active = (pg.groupRefs ?? []).includes(ref)
                                  return (
                                    <button
                                      key={ref}
                                      type="button"
                                      onClick={() => {
                                        const curr = pg.groupRefs ?? []
                                        updateGroup(pg.id, {
                                          groupRefs: active
                                            ? curr.filter((x) => x !== ref)
                                            : [...curr, ref],
                                        })
                                      }}
                                      className={cn(
                                        "rounded border px-1.5 py-0.5 font-mono text-[10px]",
                                        active
                                          ? "border-primary/60 bg-primary/10 text-primary"
                                          : "border-border/70 text-muted-foreground hover:text-foreground",
                                      )}
                                    >
                                      {ref}
                                    </button>
                                  )
                                })}
                              </div>
                            </div>
                          ) : null}
                        </div>
                      ) : null}

                      {/* Mode: regex */}
                      {pg.nodeMode === "regex" ? (
                        <div className="space-y-2 rounded-md border border-border/70 bg-background p-2.5">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <span className="text-[11px] text-muted-foreground">常用正则模板：</span>
                            {REGEX_SHORTCUTS.map((sc) => (
                              <button
                                key={sc.label}
                                type="button"
                                onClick={() =>
                                  updateGroup(pg.id, {
                                    filterRegex: sc.inc,
                                    excludeRegex: sc.exc,
                                  })
                                }
                                className="rounded border border-hairline px-2 py-0.5 text-[10px] text-foreground t-color hover:border-primary/50"
                              >
                                {sc.label}
                              </button>
                            ))}
                          </div>
                          <div className="grid gap-2 sm:grid-cols-2">
                            <div className="space-y-1">
                              <label className="text-[11px] text-muted-foreground">
                                包含正则 (filter)
                              </label>
                              <Input
                                value={pg.filterRegex ?? ""}
                                onChange={(e) =>
                                  updateGroup(pg.id, { filterRegex: e.target.value })
                                }
                                placeholder="US|美国|JP|日本"
                                className="h-7.5 font-mono text-xs"
                              />
                            </div>
                            <div className="space-y-1">
                              <label className="text-[11px] text-muted-foreground">
                                排除正则 (exclude-filter)
                              </label>
                              <Input
                                value={pg.excludeRegex ?? ""}
                                onChange={(e) =>
                                  updateGroup(pg.id, { excludeRegex: e.target.value })
                                }
                                placeholder="HK|香港|过期|剩余"
                                className="h-7.5 font-mono text-xs"
                              />
                            </div>
                          </div>
                        </div>
                      ) : null}

                      {/* Mode: manual */}
                      {pg.nodeMode === "manual" ? (
                        <div className="space-y-2 rounded-md border border-border/70 bg-background p-2.5">
                          <div className="relative">
                            <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
                            <Input
                              value={nodeSearch}
                              onChange={(e) => setNodeSearch(e.target.value)}
                              placeholder="按节点别名、地区或协议搜索…"
                              className="h-7.5 pl-8 text-xs"
                            />
                          </div>
                          <div className="max-h-40 space-y-1 overflow-y-auto pr-1">
                            {filteredManualNodes.map((n) => {
                              const checked = (pg.nodeIds ?? []).includes(n.id)
                              const label = nodeFriendlyLabel(n)
                              return (
                                <label
                                  key={n.id}
                                  className="flex cursor-pointer items-center justify-between gap-2 rounded px-1.5 py-1 hover:bg-muted/50"
                                >
                                  <span className="flex min-w-0 items-center gap-2">
                                    <Checkbox
                                      checked={checked}
                                      onCheckedChange={(v) => {
                                        const curr = pg.nodeIds ?? []
                                        updateGroup(pg.id, {
                                          nodeIds: v
                                            ? [...curr, n.id]
                                            : curr.filter((x) => x !== n.id),
                                        })
                                      }}
                                    />
                                    <span className="truncate font-medium text-foreground">
                                      {label}
                                    </span>
                                  </span>
                                  <span className="flex shrink-0 items-center gap-1.5 font-mono text-[10px] text-muted-foreground">
                                    {n.country ? <span>{n.country}</span> : null}
                                    <span>
                                      {n.latencyMs != null
                                        ? `${n.latencyMs}ms`
                                        : n.protocol}
                                    </span>
                                  </span>
                                </label>
                              )
                            })}
                          </div>
                        </div>
                      ) : null}

                      {/* Mode: chain */}
                      {pg.nodeMode === "chain" ? (
                        <div className="space-y-1.5 rounded-md border border-border/70 bg-background p-2.5">
                          {chains.length === 0 ? (
                            <p className="text-[11px] text-muted-foreground">
                              还没有配置多跳中转链。
                              <a href="#chains" className="ml-1 text-primary hover:underline">
                                前往链式代理创建 →
                              </a>
                            </p>
                          ) : (
                            chains.map((ch) => {
                              const checked = (pg.chainIds ?? []).includes(ch.id)
                              return (
                                <label
                                  key={ch.id}
                                  className="flex cursor-pointer items-center justify-between gap-2 rounded px-1.5 py-1 hover:bg-muted/50"
                                >
                                  <span className="flex items-center gap-2">
                                    <Checkbox
                                      checked={checked}
                                      onCheckedChange={(v) => {
                                        const curr = pg.chainIds ?? []
                                        updateGroup(pg.id, {
                                          chainIds: v
                                            ? [...curr, ch.id]
                                            : curr.filter((x) => x !== ch.id),
                                        })
                                      }}
                                    />
                                    <GitBranch className="size-3 text-primary" />
                                    <span className="font-medium text-foreground">{ch.name}</span>
                                  </span>
                                  <span className="font-mono text-[10px] text-muted-foreground">
                                    {ch.hops.length} 跳
                                  </span>
                                </label>
                              )
                            })
                          )}
                        </div>
                      ) : null}
                      {/* Account-to-Exit Binding / Strict Kill-Switch */}
                      <div className="mt-2 rounded-md border border-border/70 bg-background p-2.5">
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <span className="inline-flex items-center gap-1.5 text-[11px] font-medium text-foreground">
                            <Lock className="size-3 text-primary" />
                            账号 / Agent 专属出口锁死 (Kill-Switch)
                          </span>
                          <span className="text-[10px] text-muted-foreground">
                            绑定后仅走固定节点；节点离线或风控隔离时立即 REJECT 断网，绝不漂移
                          </span>
                        </div>
                        <div className="mt-2 grid gap-2 sm:grid-cols-2">
                          <Select
                            value={
                              pg.pinChainId
                                ? `chain:${pg.pinChainId}`
                                : pg.pinNodeId
                                  ? `node:${pg.pinNodeId}`
                                  : "__none__"
                            }
                            onValueChange={(val) => {
                              if (val === "__none__") {
                                updateGroup(pg.id, {
                                  pinNodeId: undefined,
                                  pinChainId: undefined,
                                })
                              } else if (val.startsWith("chain:")) {
                                updateGroup(pg.id, {
                                  pinChainId: val.slice(6),
                                  pinNodeId: undefined,
                                  failClosed: true,
                                  fallbackTarget: "REJECT",
                                })
                              } else if (val.startsWith("node:")) {
                                updateGroup(pg.id, {
                                  pinNodeId: val.slice(5),
                                  pinChainId: undefined,
                                  failClosed: true,
                                  fallbackTarget: "REJECT",
                                })
                              }
                            }}
                          >
                            <SelectTrigger className="h-7.5 text-xs">
                              <SelectValue placeholder="不锁定（按模式动态匹配）" />
                            </SelectTrigger>
                            <SelectContent>
                              <SelectItem value="__none__">
                                不锁定（按上方来源方式动态匹配）
                              </SelectItem>
                              {chains.map((ch) => (
                                <SelectItem key={`chain:${ch.id}`} value={`chain:${ch.id}`}>
                                  [链式代理] {ch.name} ({ch.hops.length} 跳)
                                </SelectItem>
                              ))}
                              {nodes.map((n) => (
                                <SelectItem key={`node:${n.id}`} value={`node:${n.id}`}>
                                  [单节点] {nodeFriendlyLabel(n)}
                                  {n.country ? ` · ${n.country}` : ""}
                                  {n.latencyMs != null ? ` (${n.latencyMs}ms)` : ""}
                                </SelectItem>
                              ))}
                            </SelectContent>
                          </Select>
                          <Input
                            value={pg.boundAccount ?? ""}
                            onChange={(e) =>
                              updateGroup(pg.id, {
                                boundAccount: e.target.value || undefined,
                              })
                            }
                            placeholder="绑定账号或 Agent 标识（可选，如 Claude 主力号）"
                            className="h-7.5 text-xs"
                          />
                        </div>
                      </div>
                    </div>

                    {/* Row 3: Empty-fallback safety + Live matched preview */}
                    <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border/50 pt-2">
                      <div className="flex flex-wrap items-center gap-2.5">
                        <label
                          className="flex cursor-pointer items-center gap-1.5 text-[11px] font-medium text-foreground"
                          title="高风控服务（如 Claude / OpenAI / 支付）开启后，无匹配节点将直接 REJECT 断网，绝不混用通用节点"
                        >
                          <Checkbox
                            checked={Boolean(pg.failClosed || pg.fallbackTarget === "REJECT")}
                            onCheckedChange={(checked) =>
                              updateGroup(pg.id, {
                                failClosed: checked === true,
                                fallbackTarget: checked === true ? "REJECT" : "PROXY",
                              })
                            }
                          />
                          <span>严格断网防风控 (REJECT)</span>
                        </label>
                        <div className="flex items-center gap-1.5">
                          <ShieldAlert className="size-3.5 text-status-warning" />
                          <span className="text-[11px] text-muted-foreground">
                            空匹配动作：
                          </span>
                          <Select
                            value={pg.fallbackTarget || (pg.failClosed ? "REJECT" : "PROXY")}
                            onValueChange={(val) =>
                              updateGroup(pg.id, {
                                fallbackTarget: val,
                                failClosed: val === "REJECT",
                              })
                            }
                          >
                            <SelectTrigger className="h-6.5 w-28 font-mono text-[11px]">
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                              <SelectItem value="REJECT">REJECT (断网)</SelectItem>
                              <SelectItem value="PROXY">PROXY (兜底)</SelectItem>
                              <SelectItem value="AUTO">AUTO</SelectItem>
                              <SelectItem value="DIRECT">DIRECT</SelectItem>
                            </SelectContent>
                          </Select>
                        </div>
                      </div>

                      <div className="flex flex-wrap items-center gap-1 text-[11px]">
                        <span className="text-muted-foreground">实时命中预览：</span>
                        {match.matchedNodes.slice(0, 4).map((n) => {
                          const label = nodeFriendlyLabel(n)
                          return (
                            <span
                              key={n.id}
                              className="max-w-[140px] truncate rounded border border-border/70 bg-background px-1.5 py-0.5 text-[10px] text-foreground"
                              title={label}
                            >
                              {label}
                            </span>
                          )
                        })}
                        {match.matchedNodes.length > 4 ? (
                          <span className="font-mono text-[10px] text-muted-foreground">
                            +{match.matchedNodes.length - 4}
                          </span>
                        ) : null}
                        {match.matchedNodes.length === 0 &&
                        match.matchedChains.length === 0 &&
                        !match.isDirectOnly &&
                        !match.isRejectOnly ? (
                          <span className="font-mono text-[10px] text-status-warning">
                            0 节点 → 兜底 {pg.fallbackTarget || "PROXY"}
                          </span>
                        ) : null}
                        {!match.isDirectOnly && !match.isRejectOnly ? (
                          <Button
                            type="button"
                            variant="outline"
                            size="xs"
                            className="ml-1 h-5.5 px-1.5 text-[10px]"
                            onClick={() => {
                              setPreviewSearch("")
                              setPreviewGroupId(pg.id)
                            }}
                          >
                            <Eye className="size-3" />
                            管理命中节点 ({match.matchedNodes.length})
                          </Button>
                        ) : null}
                      </div>
                    </div>
                  </div>
                ) : null}
              </div>
            )
          })}
        </div>
      )}

      <Dialog
        open={Boolean(previewGroup)}
        onOpenChange={(open) => {
          if (!open) setPreviewGroupId(null)
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>
              {previewGroup
                ? `${previewGroup.name} · 实时命中节点 (${previewMatch?.matchedNodes.length ?? 0})`
                : "命中节点预览"}
            </DialogTitle>
            <DialogDescription>
              {previewGroup?.nodeMode === "manual"
                ? "当前已处于「手动勾选节点」模式，可继续精准移除不需要的节点。"
                : "当前由规则动态筛选命中以下节点；若你在这里移除任意节点，将保留剩余节点并自动转为「手动勾选节点」模式。"}
            </DialogDescription>
          </DialogHeader>

          {previewGroup ? (
            <div className="space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="relative min-w-48 flex-1">
                  <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
                  <Input
                    value={previewSearch}
                    onChange={(e) => setPreviewSearch(e.target.value)}
                    placeholder="按备注、别名、国家或标签筛选…"
                    className="h-8 pl-8 text-xs"
                  />
                </div>
                <Badge variant="outline" className="h-6 px-2 text-[11px]">
                  {NODE_MODE_TABS.find((t) => t.value === previewGroup.nodeMode)?.label ??
                    previewGroup.nodeMode}
                </Badge>
              </div>

              <div className="max-h-[45vh] overflow-y-auto rounded-lg border border-hairline">
                {filteredPreviewNodes.length === 0 ? (
                  <div className="px-4 py-8 text-center text-xs text-muted-foreground">
                    当前没有命中任何节点。
                  </div>
                ) : (
                  <div className="divide-y divide-hairline">
                    {filteredPreviewNodes.map((n, rowIdx) => {
                      const label = nodeFriendlyLabel(n)
                      const capTags = (n.tags ?? [])
                        .filter((t) => /^(cap|line|role):/i.test(t))
                        .slice(0, 3)
                      return (
                        <div
                          key={n.id}
                          className={cn(
                            "flex items-center justify-between gap-2 px-3 py-2 text-xs",
                            rowIdx % 2 === 1 ? "bg-muted/20" : "bg-background",
                          )}
                        >
                          <div className="min-w-0 flex-1 space-y-0.5">
                            <div className="flex items-center gap-2">
                              <span className="truncate font-medium text-foreground" title={label}>
                                {label}
                              </span>
                              {n.country ? (
                                <Badge variant="outline" className="h-4 px-1 font-mono text-[10px]">
                                  {n.country}
                                </Badge>
                              ) : null}
                              <span className="font-mono text-[10px] text-muted-foreground">
                                {n.latencyMs != null ? `${n.latencyMs}ms` : n.protocol}
                              </span>
                            </div>
                            {capTags.length > 0 ? (
                              <div className="flex flex-wrap gap-1">
                                {capTags.map((tag) => (
                                  <span
                                    key={tag}
                                    className="rounded bg-primary/10 px-1 py-0.2 font-mono text-[10px] text-primary"
                                  >
                                    {formatTagLabel(tag)}
                                  </span>
                                ))}
                              </div>
                            ) : null}
                          </div>
                          <Button
                            type="button"
                            variant="ghost"
                            size="xs"
                            className="shrink-0 text-destructive hover:bg-destructive/10 hover:text-destructive"
                            onClick={() => removeMatchedNodeToManual(previewGroup, n.id)}
                          >
                            <Trash2 className="size-3.5" />
                            移除
                          </Button>
                        </div>
                      )
                    })}
                  </div>
                )}
              </div>
            </div>
          ) : null}

          <DialogFooter>
            {dirty && onSave ? (
              <Button type="button" variant="outline" onClick={onSave} disabled={saving}>
                <Save className="size-3.5" />
                保存修改
              </Button>
            ) : null}
            <Button type="button" onClick={() => setPreviewGroupId(null)}>
              完成
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
