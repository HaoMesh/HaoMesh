import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type FormEvent,
} from "react"
import {
  AlertTriangle,
  Check,
  ChevronDown,
  ChevronUp,
  GitCompareArrows,
  Layers,
  Loader2,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Route,
  Save,
  Search,
  Server,
  Sparkles,
  Trash2,
} from "lucide-react"

import { PolicyGroupStudio } from "@/components/policy-group-studio"
import { RoutingAnalyticsStrip } from "@/components/routing-analytics-strip"
import { RoutingPresetsBar } from "@/components/routing-presets-bar"
import { UpstreamDiffDialog } from "@/components/upstream-diff-dialog"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { Field } from "@/components/ui/field"
import { PageHeader } from "@/components/ui/page-header"
import { Checkbox } from "@/components/ui/checkbox"
import { ConfirmDialog, type ConfirmRequest } from "@/components/ui/confirm-dialog"
import { IconTooltip } from "@/components/ui/icon-tooltip"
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
import { Skeleton } from "@/components/ui/skeleton"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { BUILTIN_POLICY_GROUP_PRESETS, sortPolicyGroupsRecommended } from "@/lib/policy-group-eval"
import { withTimeout } from "@/lib/async"
import { cn } from "@/lib/utils"
import { buildHash, choiceParam, textParam, useUrlState } from "@/lib/use-url-state"
import {
  ApiError,
  applyRouteRules,
  createRouteRule,
  createRouteRuleSet,
  deleteRouteRule,
  deleteRouteRuleSet,
  getPoolRuntime,
  listChains,
  listDeliveryTemplates,
  listNodes,
  listPools,
  listRouteRules,
  listRouteRuleSets,
  reorderRouteRules,
  updateDeliveryTemplate,
  updateDeliveryTemplateById,
  updateRouteRule,
  updateRouteRuleSet,
  type Chain,
  type CreateRouteRuleInput,
  type DeliveryTemplate,
  type PolicyGroupSpec,
  type Pool,
  type ProxyNode,
  type RouteApplyResult,
  type RouteApplyPoolState,
  type RouteMatchType,
  type RouteRule,
  type RouteRulePriorityUpdate,
  type RouteRuleSet,
  type RouteTargetStrategy,
  type RouteTargetType,
  type TrustClass,
  type UpdateRouteRuleInput,
} from "@/lib/api"
import { readCacheStale } from "@/lib/api/cache"
import { useProgressiveCount } from "@/lib/use-progressive-count"

const TARGET_STRATEGY_OPTIONS: Array<{ value: string; label: string }> = [
  { value: "__default", label: "Auto lowest latency (url-test)" },
  { value: "sticky-sessions", label: "Sticky sessions (anti-risk for AI)" },
  { value: "consistent-hashing", label: "Consistent hashing" },
  { value: "round-robin", label: "Round robin" },
  { value: "fallback", label: "Fallback (failover)" },
  { value: "select", label: "Manual select" },
]

const TARGET_STRATEGY_SHORT_LABELS: Record<string, string | undefined> = {
  "url-test": "URL test",
  "sticky-sessions": "Sticky sessions",
  "consistent-hashing": "Consistent hashing",
  "round-robin": "Round robin",
  fallback: "Fallback",
  select: "Manual select",
}

function targetStrategyShortLabel(strategy: string) {
  return TARGET_STRATEGY_SHORT_LABELS[strategy] ?? strategy
}
import { formatDateTime } from "@/lib/format"
import { t, useI18n } from "@/lib/i18n"
import { isValidCidr, isValidHostname } from "@/lib/net-validate"

const PRIORITY_MIN = -1000
const PRIORITY_MAX = 1000
const NO_POOL = "__none"
const NO_CHAIN = "__none_chain"

const TRUST_OPTIONS: TrustClass[] = ["T0", "T1", "T2", "T3", "T4"]

// T0 is the strictest (highest trust), T4 is the loosest.
const TRUST_RANK: Record<TrustClass, number> = {
  T0: 0,
  T1: 1,
  T2: 2,
  T3: 3,
  T4: 4,
}

const MATCH_TYPE_OPTIONS: Array<{ value: RouteMatchType; label: string }> = [
  { value: "domain", label: "Domain · exact hostname" },
  { value: "domain_suffix", label: "Domain suffix · domain and subdomains" },
  { value: "ip_cidr", label: "IP CIDR · IPv4 or IPv6 range" },
  { value: "port", label: "Port · single destination port" },
  { value: "geoip", label: "GeoIP · two-letter country code" },
  { value: "geosite", label: "GeoSite · Mihomo category" },
  { value: "source", label: "Source IP · client CIDR" },
]

const MATCH_TYPE_LABELS: Record<RouteMatchType, string> = {
  domain: "domain",
  domain_suffix: "suffix",
  ip_cidr: "CIDR",
  port: "port",
  geoip: "geoip",
  geosite: "geosite",
  source: "source",
}

const MATCH_VALUE_HINTS: Record<RouteMatchType, string> = {
  domain: "Exact lowercase hostname with no wildcard, e.g. api.example.com.",
  domain_suffix: "Matches the domain and every subdomain, e.g. example.com.",
  ip_cidr: "CIDR range, e.g. 192.0.2.0/24 or 2001:db8::/32.",
  port: "Whole destination port between 1 and 65535, e.g. 443.",
  geoip: "Two-letter ISO country code, e.g. CN or US.",
  geosite: "Mihomo GeoSite category, e.g. category-ads or apple.",
  source: "Client source CIDR, e.g. 192.0.2.0/24.",
}

const TARGET_TYPE_OPTIONS: Array<{ value: RouteTargetType; label: string }> = [
  { value: "group", label: "Policy group · e.g. AI / Streaming / Telegram" },
  { value: "proxy", label: "PROXY · default subscription proxy group" },
  { value: "pool", label: "Proxy pool" },
  { value: "chain", label: "Chained proxy" },
  { value: "nodes", label: "Specific nodes · pin to chosen nodes" },
  { value: "tag", label: "Node tag group · route to tagged nodes" },
  { value: "direct", label: "DIRECT · bypass the proxy" },
  { value: "reject", label: "REJECT · block the traffic" },
]


function isValidPortValue(value: string) {
  if (!/^\d{1,5}$/.test(value)) return false
  const port = Number(value)
  return port >= 1 && port <= 65535
}

function matchValueValid(type: RouteMatchType, value: string) {
  if (!value) return false
  switch (type) {
    case "domain":
    case "domain_suffix":
      return isValidHostname(value)
    case "ip_cidr":
      return isValidCidr(value)
    case "source":
      return isValidCidr(value)
    case "port":
      return isValidPortValue(value)
    case "geoip":
      return /^[A-Za-z]{2}$/.test(value)
    case "geosite":
      return /^[A-Za-z0-9._-]+$/.test(value) && value.length <= 128
    default:
      return false
  }
}

function normalizeMatchValue(type: RouteMatchType, raw: string) {
  const value = raw.trim()
  if (type === "domain" || type === "domain_suffix" || type === "geosite") {
    return value.toLowerCase()
  }
  if (type === "geoip") return value.toUpperCase()
  return value
}

function matchTypeLabel(type: RouteMatchType) {
  return MATCH_TYPE_LABELS[type] ?? type
}

// Group names the dialog always offers, independent of the loaded templates.
const BUILTIN_POLICY_GROUPS = [
  "AI 服务",
  "流媒体",
  "电报消息",
  "GitHub 与开发",
  "金融与支付",
  "游戏低延迟",
  "Apple 服务",
  "国内直连",
  "广告拦截",
] as const

const QUICK_TARGET_GROUPS = [
  "AI 服务",
  "ChatGPT / OpenAI",
  "Claude",
  "Gemini",
  "Grok / xAI",
  "流媒体",
  "电报消息",
  "GitHub 与开发",
  "金融与支付",
  "游戏低延迟",
  "Apple 服务",
  "国内直连",
  "广告拦截",
] as const

function encodeRuleTargetValue(rule: RouteRule): string {
  if (rule.targetType === "group") {
    return `group:${rule.targetGroup || rule.targetName || "AI 服务"}`
  }
  if (rule.targetType === "pool" && rule.targetId) {
    return `pool:${rule.targetId}`
  }
  if (rule.targetType === "chain" && rule.targetId) {
    return `chain:${rule.targetId}`
  }
  if (rule.targetType === "nodes") {
    return "nodes"
  }
  if (rule.targetType === "tag") {
    return `tag:${rule.targetTag ?? ""}`
  }
  return rule.targetType
}

function targetClassNames(targetType: RouteTargetType) {
  if (targetType === "group") {
    return "badge-success"
  }
  if (targetType === "pool" || targetType === "chain" || targetType === "proxy") {
    return "badge-accent"
  }
  if (targetType === "nodes") {
    return "badge-info"
  }
  if (targetType === "tag") {
    return "badge-warning"
  }
  if (targetType === "reject") {
    return "badge-danger"
  }
  return "badge-info"
}

function targetLabel(target: {
  targetType: RouteTargetType
  targetId?: string
  targetGroup?: string
  targetName?: string
  targetNodeIds?: string[]
  targetTag?: string
}) {
  if (target.targetType === "group") {
    return target.targetGroup || target.targetName || "PROXY"
  }
  if (target.targetType === "pool" || target.targetType === "chain") {
    return target.targetName || target.targetId || t("Unknown target")
  }
  if (target.targetType === "nodes") {
    return (
      target.targetName ||
      t("{count} nodes", { count: target.targetNodeIds?.length ?? 0 })
    )
  }
  if (target.targetType === "tag") {
    return target.targetTag ? `#${target.targetTag}` : target.targetName || t("Tag group")
  }
  if (target.targetType === "proxy") return "PROXY"
  return target.targetType === "reject" ? "REJECT" : "DIRECT"
}

function applyStatusClass(status: RouteApplyPoolState | string) {
  switch (status) {
    case "active":
      return "badge-success"
    case "pending":
    case "stopping":
      return "badge-warning"
    case "error":
      return "badge-danger"
    default:
      return "border-border text-muted-foreground"
  }
}

const ROUTE_STATUS_FILTERS = ["all", "enabled", "disabled"] as const
type RouteStatusFilter = (typeof ROUTE_STATUS_FILTERS)[number]

const ROUTE_WORKSPACE_TABS = ["rules", "groups"] as const

const AI_DOMAIN_TARGET_MAP: Record<string, string> = {
  "grok.com": "Grok / xAI",
  "x.ai": "Grok / xAI",
  "gemini.google.com": "Gemini",
  "generativelanguage.googleapis.com": "Gemini",
  "aistudio.google.com": "Gemini",
  "ai.google.dev": "Gemini",
  "claude.ai": "Claude",
  "anthropic.com": "Claude",
  "claudeusercontent.com": "Claude",
  "clau.de": "Claude",
  "openai.com": "ChatGPT / OpenAI",
  "chatgpt.com": "ChatGPT / OpenAI",
  "oaistatic.com": "ChatGPT / OpenAI",
  "oaiusercontent.com": "ChatGPT / OpenAI",
  "auth0.openai.com": "ChatGPT / OpenAI",
  "sora.com": "ChatGPT / OpenAI",
}

function expectedAiGroupForRule(rule: RouteRule): string | null {
  if (rule.targetType !== "group") return null
  const val = rule.match.value.trim().toLowerCase()
  const expected = AI_DOMAIN_TARGET_MAP[val]
  if (!expected) return null
  const currentGroup = (rule.targetGroup || rule.targetName || "").trim()
  if (currentGroup && currentGroup !== "AI 服务") return null
  return expected
}

interface RouteRuleDraft {
  name: string
  matchType: RouteMatchType
  matchValue: string
  targetType?: RouteTargetType
  targetGroup?: string
  priority?: number
}

export function RoutingPage({
  focusRuleId,
}: {
  focusRuleId?: string | null
} = {}) {
  const [rules, setRules] = useState<RouteRule[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [actionError, setActionError] = useState<string | null>(null)
  const [editor, setEditor] = useState<{
    rule: RouteRule | null
    initialDraft?: RouteRuleDraft
  } | null>(null)
  const [needsApply, setNeedsApply] = useState(false)
  const [moving, setMoving] = useState<{ id: string; direction: -1 | 1 } | null>(null)
  const [deletingId, setDeletingId] = useState<string | null>(null)
  const [togglingId, setTogglingId] = useState<string | null>(null)
  const [syncNotice, setSyncNotice] = useState<string | null>(null)
  const [confirmRequest, setConfirmRequest] = useState<ConfirmRequest | null>(null)
  const [applying, setApplying] = useState(false)
  // Paint the previous rule-set list first, then revalidate, so the selector
  // never flashes empty while the load is in flight.
  const [ruleSets, setRuleSets] = useState<RouteRuleSet[]>(
    () => readCacheStale<{ ruleSets: RouteRuleSet[] }>("/api/v1/route-rule-sets")?.ruleSets ?? [],
  )
  const [activeRuleSetId, setActiveRuleSetId] = useState("")
  const [ruleSetDialog, setRuleSetDialog] = useState<{ ruleSet: RouteRuleSet | null } | null>(
    null,
  )
  const [diffOpen, setDiffOpen] = useState(false)
  const [applyResult, setApplyResult] = useState<
    (RouteApplyResult & { appliedAt: string; errors?: Record<string, string> }) | null
  >(null)
  const [applyError, setApplyError] = useState<string | null>(null)
  const [poolNames, setPoolNames] = useState<Record<string, string>>({})
  const [liveNodes, setLiveNodes] = useState<ProxyNode[]>([])
  const [liveChains, setLiveChains] = useState<Chain[]>([])
  const [templates, setTemplates] = useState<DeliveryTemplate[]>(
    () => readCacheStale<{ templates: DeliveryTemplate[] }>("/api/v1/delivery-templates")?.templates ?? [],
  )
  const [selectedTemplateId, setSelectedTemplateId] = useState<string>("")
  const [policyGroupsDraft, setPolicyGroupsDraft] = useState<PolicyGroupSpec[]>([])
  const [savedPolicyGroupsJson, setSavedPolicyGroupsJson] = useState<string>("[]")
  const [savingGroups, setSavingGroups] = useState(false)
  const [aligningAi, setAligningAi] = useState(false)
  const [highlightRuleId, setHighlightRuleId] = useState<string | null>(null)
  const handledFocusRef = useRef<string | null>(null)
  const highlightTimerRef = useRef<number | null>(null)

  const [urlState, setUrlState] = useUrlState(
    "routing",
    {
      rtab: choiceParam(ROUTE_WORKSPACE_TABS, "rules"),
      q: textParam(),
      status: choiceParam(ROUTE_STATUS_FILTERS, "all"),
      new: textParam(),
      rule: textParam(),
    },
  )
  const effectiveFocusRuleId = focusRuleId || urlState.rule || null

  useEffect(() => {
    if (urlState.new !== "1") return
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setEditor({ rule: null })
      setUrlState({ new: "" })
    })
    return () => {
      active = false
    }
  }, [urlState.new, setUrlState])

  const focusRule = useCallback((ruleId: string) => {
    const element = document.getElementById(`rule-${ruleId}`)
    if (!element) return
    element.scrollIntoView({ behavior: "smooth", block: "center" })
    setHighlightRuleId(ruleId)
    if (highlightTimerRef.current !== null) {
      window.clearTimeout(highlightTimerRef.current)
    }
    highlightTimerRef.current = window.setTimeout(() => {
      setHighlightRuleId(null)
      highlightTimerRef.current = null
    }, 2400)
  }, [])

  useEffect(
    () => () => {
      if (highlightTimerRef.current !== null) {
        window.clearTimeout(highlightTimerRef.current)
      }
    },
    [],
  )

  // Deep links such as #routing?rule=<id> wait for the rule list to load,
  // then scroll the matching card into view and highlight it briefly.
  useEffect(() => {
    if (!effectiveFocusRuleId) {
      handledFocusRef.current = null
      return
    }
    if (handledFocusRef.current === effectiveFocusRuleId) return
    if (!rules.some((rule) => rule.id === effectiveFocusRuleId)) return
    handledFocusRef.current = effectiveFocusRuleId
    // Defer to the next frame so the card is laid out before scrolling.
    const frame = window.requestAnimationFrame(() => focusRule(effectiveFocusRuleId))
    return () => window.cancelAnimationFrame(frame)
  }, [effectiveFocusRuleId, rules, focusRule])

  const activeRuleSet = useMemo(
    () => ruleSets.find((set) => set.id === activeRuleSetId) ?? null,
    [ruleSets, activeRuleSetId],
  )

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const setsData = await listRouteRuleSets()
      const sets = setsData.ruleSets ?? []
      setRuleSets(sets)
      let targetId = activeRuleSetId
      if (!targetId || !sets.some((set) => set.id === targetId)) {
        const defaultSet = sets.find((set) => set.isDefault) ?? sets[0]
        targetId = defaultSet?.id ?? ""
      }
      setActiveRuleSetId(targetId)
      if (targetId) {
        // Paint the previous payload for this rule set first, then revalidate,
        // so returning to the page never shows an empty table while the list
        // is in flight.
        const cached = readCacheStale<{ rules: RouteRule[] }>(
          `/api/v1/route-rules?ruleSetId=${encodeURIComponent(targetId)}`,
        )
        if (cached?.rules?.length) {
          setRules(cached.rules)
          setLoading(false)
        }
        const data = await listRouteRules(targetId)
        setRules(data.rules ?? [])
      } else {
        setRules([])
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to load route rules"))
      setRules([])
    } finally {
      setLoading(false)
    }
  }, [activeRuleSetId])

  const handleSelectRuleSet = (id: string) => {
    if (id === activeRuleSetId) return
    setActiveRuleSetId(id)
  }

  const handleRuleSetSaved = () => {
    setRuleSetDialog(null)
    void load()
  }

  const handleSetDefaultRuleSet = async (ruleSet: RouteRuleSet) => {
    setActionError(null)
    try {
      await updateRouteRuleSet(ruleSet.id, { isDefault: true })
      setSyncNotice(t("Rule set {name} is now the default.", { name: ruleSet.name }))
      await load()
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to update rule set"))
    }
  }

  const performDeleteRuleSet = async (ruleSet: RouteRuleSet) => {
    setActionError(null)
    try {
      await deleteRouteRuleSet(ruleSet.id)
      setSyncNotice(t("Rule set {name} deleted.", { name: ruleSet.name }))
      await load()
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to delete rule set"))
    }
  }

  const handleDeleteRuleSet = (ruleSet: RouteRuleSet) => {
    setConfirmRequest({
      title: t("Delete rule set"),
      description: t("Delete rule set {name}? All of its rules will be removed.", {
        name: ruleSet.name,
      }),
      confirmLabel: t("Delete"),
      destructive: true,
      action: () => void performDeleteRuleSet(ruleSet),
    })
  }

  useEffect(() => {
    let active = true
    queueMicrotask(() => {
      if (!active) return
      void load()
    })
    return () => {
      active = false
    }
  }, [load])

  useEffect(() => {
    let active = true
    Promise.all([
      withTimeout(listPools(), 6_000, t("Request timed out")).catch(() => ({ pools: [] })),
      withTimeout(listNodes({ limit: 300 }), 6_000, t("Request timed out")).catch(() => ({ nodes: [] })),
      withTimeout(listChains(), 6_000, t("Request timed out")).catch(() => ({ chains: [] })),
      withTimeout(listDeliveryTemplates(), 6_000, t("Request timed out")).catch(() => ({ templates: [] })),
    ]).then(([poolData, nodeData, chainData, tplData]) => {
      if (!active) return
      const names: Record<string, string> = {}
      for (const pool of poolData.pools ?? []) names[pool.id] = pool.name
      setPoolNames(names)
      setLiveNodes(nodeData.nodes ?? [])
      setLiveChains(chainData.chains ?? [])
      const tpls = tplData.templates ?? []
      setTemplates(tpls)
      const chosen = tpls.find((item) => item.isDefault) ?? tpls[0]
      if (chosen) {
        const key = chosen.id || "builtin"
        setSelectedTemplateId(key)
        const groups = chosen.policyGroups ?? []
        setPolicyGroupsDraft(groups)
        setSavedPolicyGroupsJson(JSON.stringify(groups))
      }
    })
    return () => {
      active = false
    }
  }, [])

  const activeTemplate = useMemo(
    () =>
      templates.find((item) => (item.id || "builtin") === selectedTemplateId) ??
      templates.find((item) => item.isDefault) ??
      templates[0] ??
      null,
    [templates, selectedTemplateId],
  )

  const groupsDirty = useMemo(
    () => JSON.stringify(policyGroupsDraft) !== savedPolicyGroupsJson,
    [policyGroupsDraft, savedPolicyGroupsJson],
  )

  const targetGroupChoices = useMemo(() => {
    const names = new Set<string>(QUICK_TARGET_GROUPS)
    for (const pg of policyGroupsDraft) {
      if (pg.name.trim()) names.add(pg.name.trim())
    }
    return [...names]
  }, [policyGroupsDraft])

  const savePolicyGroupsToTemplate = async (nextGroups: PolicyGroupSpec[]) => {
    if (!activeTemplate) return
    const payload = {
      name: activeTemplate.name,
      preset: activeTemplate.preset,
      proxyGroupName: activeTemplate.proxyGroupName || "PROXY",
      enableAutoGroup: activeTemplate.enableAutoGroup,
      autoGroupName: activeTemplate.autoGroupName || "AUTO",
      urlTestUrl: activeTemplate.urlTestUrl || "https://www.gstatic.com/generate_204",
      urlTestIntervalSec: activeTemplate.urlTestIntervalSec || 300,
      urlTestToleranceMs: activeTemplate.urlTestToleranceMs ?? 50,
      enableFallbackGroup: activeTemplate.enableFallbackGroup,
      enableRegionGroups: activeTemplate.enableRegionGroups ?? true,
      antiDnsLeak: activeTemplate.antiDnsLeak ?? true,
      excludeRegex: activeTemplate.excludeRegex ?? "",
      includeRegex: activeTemplate.includeRegex ?? "",
      includeSharedRoutingRules: activeTemplate.includeSharedRoutingRules,
      defaultFinalAction: activeTemplate.defaultFinalAction,
      dnsMode: activeTemplate.dnsMode,
      dnsNameservers: activeTemplate.dnsNameservers ?? [],
      policyGroups: nextGroups,
      isDefault: activeTemplate.isDefault,
      routeRuleSetId: activeTemplate.routeRuleSetId,
    }
    const prevKey = activeTemplate.id || "builtin"
    const saved = activeTemplate.id
      ? await updateDeliveryTemplateById(activeTemplate.id, payload)
      : await updateDeliveryTemplate(payload)
    setTemplates((prev) =>
      prev.map((item) => ((item.id || "builtin") === prevKey ? saved : item)),
    )
    if (saved.id) {
      setSelectedTemplateId(saved.id)
    }
    const syncedGroups = saved.policyGroups ?? nextGroups
    setPolicyGroupsDraft(syncedGroups)
    setSavedPolicyGroupsJson(JSON.stringify(syncedGroups))
    return saved
  }

  const handleSavePolicyGroups = async () => {
    if (!activeTemplate || savingGroups) return
    setSavingGroups(true)
    setActionError(null)
    try {
      await savePolicyGroupsToTemplate(policyGroupsDraft)
      setSyncNotice(t("Saved target groups into template \"{name}\".", { name: activeTemplate.name }))
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to save target groups"))
    } finally {
      setSavingGroups(false)
    }
  }

  const misalignedAiRules = useMemo(
    () =>
      rules
        .map((rule) => {
          const expected = expectedAiGroupForRule(rule)
          return expected ? { rule, expected } : null
        })
        .filter((item): item is { rule: RouteRule; expected: string } => item !== null),
    [rules],
  )

  const handleAlignAiTargets = async () => {
    if (misalignedAiRules.length === 0 || aligningAi) return
    setAligningAi(true)
    setActionError(null)
    try {
      const updatedMap = new Map<string, RouteRule>()
      for (const { rule, expected } of misalignedAiRules) {
        const updated = await updateRouteRule(rule.id, {
          targetType: "group",
          targetGroup: expected,
        })
        updatedMap.set(updated.id, updated)
      }
      setRules((curr) => curr.map((item) => updatedMap.get(item.id) ?? item))
      setNeedsApply(true)

      // Ensure dedicated AI target groups (OpenAI / Claude / Gemini / Grok) exist
      // in the active template and enforce fail-closed REJECT isolation.
      if (activeTemplate) {
        const strictIds = new Set(["openai", "claude", "gemini", "grok"])
        const strictNames = new Set(["chatgpt / openai", "claude", "gemini", "grok / xai"])
        let templateChanged = false
        const upgraded = policyGroupsDraft.map((g) => {
          if (
            (strictIds.has(g.id) || strictNames.has(g.name.toLowerCase())) &&
            (!g.failClosed || g.fallbackTarget !== "REJECT")
          ) {
            templateChanged = true
            return { ...g, failClosed: true, fallbackTarget: "REJECT" }
          }
          return g
        })
        const existingNames = new Set(upgraded.map((g) => g.name.toLowerCase()))
        const aiPresets = BUILTIN_POLICY_GROUP_PRESETS.filter(
          (g) => strictIds.has(g.id) && !existingNames.has(g.name.toLowerCase()),
        )
        if (aiPresets.length > 0) {
          templateChanged = true
        }
        if (templateChanged) {
          await savePolicyGroupsToTemplate(sortPolicyGroupsRecommended([...upgraded, ...aiPresets]))
        }
      }
      setSyncNotice(
        t("Aligned {count} AI routing rules to their dedicated platform target groups.", {
          count: misalignedAiRules.length,
        }),
      )
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to align AI routing rules"))
    } finally {
      setAligningAi(false)
    }
  }

  // Mirror the server's evaluation order (priority asc, id asc) so on-screen
  // position always matches the tester and the rendered config.
  const sortedRules = useMemo(
    () =>
      [...rules].sort(
        (a, b) => a.priority - b.priority || a.id.localeCompare(b.id),
      ),
    [rules],
  )

  const [stageFilter, setStageFilter] = useState<string>("all")

  const filteredRules = useMemo(() => {
    const needle = urlState.q.trim().toLocaleLowerCase()
    return sortedRules.filter((rule) => {
      if (urlState.status === "enabled" && !rule.enabled) return false
      if (urlState.status === "disabled" && rule.enabled) return false
      if (stageFilter !== "all") {
        if (stageFilter === "__direct") {
          if (rule.targetType !== "direct" && rule.targetGroup !== "国内直连") return false
        } else if (stageFilter === "__reject") {
          if (rule.targetType !== "reject" && rule.targetGroup !== "广告拦截") return false
        } else if (stageFilter === "__nodes") {
          if (rule.targetType !== "nodes") return false
        } else if (stageFilter.startsWith("tag:")) {
          if (rule.targetType !== "tag" || rule.targetTag !== stageFilter.slice(4)) return false
        } else if (rule.targetType !== "group" || (rule.targetGroup || rule.targetName) !== stageFilter) {
          return false
        }
      }
      if (needle) {
        const haystack = [
          rule.name,
          rule.match.type,
          rule.match.value,
          rule.targetName,
          rule.targetGroup,
          rule.targetType,
          rule.sourceLabel,
        ]
          .filter(Boolean)
          .join(" ")
          .toLocaleLowerCase()
        if (!haystack.includes(needle)) return false
      }
      return true
    })
  }, [sortedRules, stageFilter, urlState.q, urlState.status])

  // Paint a first screen, then append the rest on animation frames. The data
  // arrives in one 160KB response in a few milliseconds; it is the DOM for 350
  // rows of twenty elements that stalls the first paint.
  const visibleRuleCount = useProgressiveCount(filteredRules.length)

  const ruleChainStages = useMemo(() => {
    const stages = new Map<string, { label: string; count: number }>()
    for (const r of sortedRules) {
      if (r.targetType === "group") {
        const g = (r.targetGroup || r.targetName || "").trim()
        if (g) {
          const current = stages.get(g)
          stages.set(g, { label: g, count: (current?.count ?? 0) + 1 })
        }
      } else if (r.targetType === "tag" && r.targetTag) {
        const key = `tag:${r.targetTag}`
        const current = stages.get(key)
        stages.set(key, { label: `#${r.targetTag}`, count: (current?.count ?? 0) + 1 })
      } else if (r.targetType === "nodes") {
        const key = "__nodes"
        const current = stages.get(key)
        stages.set(key, { label: t("Pinned nodes"), count: (current?.count ?? 0) + 1 })
      }
    }
    return [...stages.entries()].map(([key, value]) => [key, value.label, value.count] as const)
  }, [sortedRules])

  const hasRouteFilters =
    urlState.q.trim() !== "" || urlState.status !== "all" || stageFilter !== "all"

  const stats = useMemo(() => {
    const enabled = rules.filter((rule) => rule.enabled).length
    const poolTargets = rules.filter((rule) => rule.targetType === "pool").length
    return {
      total: rules.length,
      enabled,
      disabled: rules.length - enabled,
      poolTargets,
    }
  }, [rules])

  const handleSaved = () => {
    setEditor(null)
    setNeedsApply(true)
    setApplyResult(null)
    void load()
  }

  const handleToggleEnabled = async (rule: RouteRule) => {
    setTogglingId(rule.id)
    setActionError(null)
    try {
      const updated = await updateRouteRule(rule.id, { enabled: !rule.enabled })
      setRules((current) => current.map((item) => (item.id === updated.id ? updated : item)))
      setNeedsApply(true)
      setApplyResult(null)
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to update route rule"))
    } finally {
      setTogglingId(null)
    }
  }

  const handleQuickTargetChange = async (rule: RouteRule, encoded: string) => {
    if (encoded === "__pick_nodes" || encoded === "nodes") {
      setEditor({ rule: { ...rule, targetType: "nodes" } })
      return
    }
    if (encoded === "__pick_tag") {
      setEditor({ rule: { ...rule, targetType: "tag" } })
      return
    }
    setTogglingId(rule.id)
    setActionError(null)
    try {
      let input: UpdateRouteRuleInput
      if (encoded.startsWith("group:")) {
        input = { targetType: "group", targetGroup: encoded.slice(6) }
      } else if (encoded.startsWith("pool:")) {
        input = { targetType: "pool", targetId: encoded.slice(5) }
      } else if (encoded.startsWith("chain:")) {
        input = { targetType: "chain", targetId: encoded.slice(6) }
      } else if (encoded.startsWith("tag:")) {
        input = { targetType: "tag", targetTag: encoded.slice(4) }
      } else {
        input = { targetType: encoded as RouteTargetType }
      }
      const updated = await updateRouteRule(rule.id, input)
      setRules((current) => current.map((item) => (item.id === updated.id ? updated : item)))
      setNeedsApply(true)
      setApplyResult(null)
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to update route rule"))
    } finally {
      setTogglingId(null)
    }
  }

  // Move a rule one slot in evaluation order. Strictly different priorities are
  // swapped; equal priorities are nudged by one so the move is visible, falling
  // back to nudging the neighbour when the boundary value is already taken.
  const handleMove = async (rule: RouteRule, direction: -1 | 1) => {
    if (moving || hasRouteFilters) return
    const index = sortedRules.findIndex((item) => item.id === rule.id)
    const neighbour = sortedRules[index + direction]
    if (index < 0 || !neighbour) return

    let changes: RouteRulePriorityUpdate[]
    if (direction === -1) {
      if (rule.priority > neighbour.priority) {
        changes = [
          { id: rule.id, priority: neighbour.priority },
          { id: neighbour.id, priority: rule.priority },
        ]
      } else if (neighbour.priority > PRIORITY_MIN) {
        changes = [{ id: rule.id, priority: neighbour.priority - 1 }]
      } else {
        changes = [{ id: neighbour.id, priority: rule.priority + 1 }]
      }
    } else if (rule.priority < neighbour.priority) {
      changes = [
        { id: rule.id, priority: neighbour.priority },
        { id: neighbour.id, priority: rule.priority },
      ]
    } else if (neighbour.priority < PRIORITY_MAX) {
      changes = [{ id: rule.id, priority: neighbour.priority + 1 }]
    } else {
      changes = [{ id: neighbour.id, priority: rule.priority - 1 }]
    }

    setMoving({ id: rule.id, direction })
    setActionError(null)
    try {
      const data = await reorderRouteRules(changes)
      setRules(data.rules ?? [])
      setNeedsApply(true)
      setApplyResult(null)
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to reorder route rules"))
    } finally {
      setMoving(null)
    }
  }

  const handleDelete = (rule: RouteRule) => {
    setConfirmRequest({
      title: t('Delete "{name}"?', { name: rule.name }),
      description: t(
        'Traffic matching {matchType} "{matchValue}" falls back to later rules or the default route until a new config version is applied.',
        {
          matchType: matchTypeLabel(rule.match.type),
          matchValue: rule.match.value,
        },
      ),
      confirmLabel: t("Delete rule"),
      action: () => void performDelete(rule),
    })
  }

  const performDelete = async (rule: RouteRule) => {
    setDeletingId(rule.id)
    setActionError(null)
    try {
      await deleteRouteRule(rule.id)
      setRules((current) => current.filter((item) => item.id !== rule.id))
      setNeedsApply(true)
      setApplyResult(null)
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to delete route rule"))
    } finally {
      setDeletingId(null)
    }
  }

  const applySummary = useMemo(() => {
    if (!applyResult) return null
    const total = applyResult.pools.length
    const pending = applyResult.pools.filter(
      (pool) => pool.status === "pending" || pool.status === "stopping",
    ).length
    const active = applyResult.pools.filter((pool) => pool.status === "active").length
    const failed = applyResult.pools.filter((pool) => pool.status === "error").length
    return { total, pending, active, failed }
  }, [applyResult])

  // Poll pool runtimes while any applied pool stays in pending/stopping state.
  useEffect(() => {
    if (!applyResult) return
    const pendingIds = applyResult.pools
      .filter((pool) => pool.status === "pending" || pool.status === "stopping")
      .map((pool) => pool.poolId)
    if (pendingIds.length === 0) return

    let active = true
    let attempts = 0
    const poll = async () => {
      attempts += 1
      const results = await Promise.allSettled(
        pendingIds.map(async (id) => ({ id, rt: await getPoolRuntime(id) })),
      )
      if (!active) return
      const byId = new Map<string, { status: RouteApplyPoolState; lastError?: string }>()
      for (const res of results) {
        if (res.status === "fulfilled") {
          byId.set(res.value.id, {
            status: res.value.rt.status as RouteApplyPoolState,
            lastError: res.value.rt.lastError,
          })
        }
      }
      if (byId.size > 0) {
        setApplyResult((current) => {
          if (!current) return current
          const nextErrors = { ...(current.errors ?? {}) }
          const nextPools = current.pools.map((pool) => {
            const update = byId.get(pool.poolId)
            if (!update) return pool
            if (update.lastError) nextErrors[pool.poolId] = update.lastError
            else delete nextErrors[pool.poolId]
            return { ...pool, status: update.status }
          })
          return { ...current, pools: nextPools, errors: nextErrors }
        })
      }
      const stillPending = pendingIds.some((id) => {
        const st = byId.get(id)?.status
        return !st || st === "pending" || st === "stopping"
      })
      if (active && stillPending && attempts < 15) {
        timer = window.setTimeout(() => void poll(), 1500)
      }
    }
    let timer = window.setTimeout(() => void poll(), 1500)
    return () => {
      active = false
      window.clearTimeout(timer)
    }
  }, [applyResult])

  const handleApply = () => {
    if (applying) return
    setConfirmRequest({
      title: t("Apply route rules to gateways?"),
      description: t(
        "This recompiles the rules into new config versions for every enabled pool gateway. It writes desired state only; the gateway daemon must reconcile it, and listeners may briefly restart while it reloads. Traffic is not rerouted until that reconcile completes.",
      ),
      confirmLabel: t("Apply to gateways"),
      destructive: false,
      action: () => void performApply(),
    })
  }

  const performApply = async () => {
    setApplying(true)
    setApplyError(null)
    try {
      const result = await applyRouteRules()
      setApplyResult({ pools: result.pools ?? [], appliedAt: new Date().toISOString() })
      setNeedsApply(false)
    } catch (err) {
      if (
        err instanceof ApiError &&
        err.status === 422 &&
        err.message.toLowerCase().includes("route_target_empty")
      ) {
        setApplyError(
          "route_target_empty: there is nothing to compile yet. Add an enabled rule whose target is a pool, DIRECT or REJECT, then apply again.",
        )
      } else {
        setApplyError(err instanceof Error ? err.message : t("Failed to apply route rules"))
      }
    } finally {
      setApplying(false)
    }
  }

  const headerDescription = t(
    "Tenant route rules matched in priority order: domains, suffixes, CIDRs and ports resolve to a pool, DIRECT or REJECT with a minimum trust floor.",
  )
  const headerActions = (
    <>
      <Button
        variant="outline"
        size="sm"
        onClick={() => void handleApply()}
        disabled={applying || loading}
        aria-busy={applying}
        title={t("Compile the stored rules into config versions for all enabled pool gateways.")}
      >
        {applying ? (
          <Loader2 className="size-4 animate-spin" />
        ) : (
          <Play className="size-4" />
        )}
        {applying ? t("Applying…") : t("Apply to gateways")}
      </Button>
      <Button variant="outline" size="sm" onClick={() => void load()} disabled={loading} aria-busy={loading}>
        <RefreshCw className={cn("size-4", loading && "animate-spin")} />{t("Refresh")}</Button>
      <Button size="sm" onClick={() => setEditor({ rule: null })}>
        <Plus className="size-4" />{t("New rule")}</Button>
    </>
  )

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("Routing rules")}
        description={headerDescription}
        actions={headerActions}
      />

      <RoutingAnalyticsStrip templateId={selectedTemplateId === "builtin" ? undefined : selectedTemplateId} />

      <Tabs
        value={urlState.rtab}
        onValueChange={(value) => setUrlState({ rtab: value as "rules" | "groups" })}
        className="space-y-4"
      >
        <div className="flex flex-wrap items-center justify-between gap-3">
          <TabsList aria-label={t("Routing workspace tabs")}>
            <TabsTrigger value="rules">
              <Route className="size-4" aria-hidden="true" />
              {t("Routing rules")}
              <span className="ml-1 rounded bg-muted px-1.5 py-0.5 font-mono text-[11px] tabular-nums text-muted-foreground">
                {rules.length}
              </span>
            </TabsTrigger>
            <TabsTrigger value="groups">
              <Layers className="size-4" aria-hidden="true" />
              {t("Target groups & nodes")}
              <span className="ml-1 rounded bg-muted px-1.5 py-0.5 font-mono text-[11px] tabular-nums text-muted-foreground">
                {policyGroupsDraft.length}
              </span>
            </TabsTrigger>
          </TabsList>
        </div>

      {urlState.rtab === "groups" ? (
        <div className="space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-card px-3.5 py-3">
            <div className="space-y-0.5">
              <p className="text-xs font-medium text-foreground">
                {t("Configure which nodes belong to each routing target group (such as Grok / xAI, Claude, or ChatGPT / OpenAI)")}
              </p>
              <p className="text-[11px] text-muted-foreground">
                {t("You can bind detection tags (like #cap:grok or #cap:claude), pick individual nodes manually, or filter by region/regex. Rules in the Rules tab route domains into these groups.")}
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              {templates.length > 1 ? (
                <Select
                  value={selectedTemplateId}
                  onValueChange={(id) => {
                    const tpl = templates.find((item) => (item.id || "builtin") === id)
                    setSelectedTemplateId(id)
                    const groups = tpl?.policyGroups ?? []
                    setPolicyGroupsDraft(groups)
                    setSavedPolicyGroupsJson(JSON.stringify(groups))
                  }}
                >
                  <SelectTrigger className="h-8 w-44 text-xs" aria-label={t("Target template")}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {templates.map((tpl) => (
                      <SelectItem key={tpl.id || "builtin"} value={tpl.id || "builtin"}>
                        {tpl.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              ) : null}
              {groupsDirty ? (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => setPolicyGroupsDraft(JSON.parse(savedPolicyGroupsJson) as PolicyGroupSpec[])}
                  disabled={savingGroups}
                >
                  {t("Discard")}
                </Button>
              ) : null}
              <Button
                type="button"
                size="sm"
                onClick={() => void handleSavePolicyGroups()}
                disabled={savingGroups || !activeTemplate || !groupsDirty}
                aria-busy={savingGroups}
              >
                {savingGroups ? <Loader2 className="size-4 animate-spin" /> : <Save className="size-4" />}
                {t("Save target groups")}
              </Button>
            </div>
          </div>

          {syncNotice ? (
            <p role="status" className="text-xs text-status-success">
              {syncNotice}
            </p>
          ) : null}
          {actionError ? (
            <p role="alert" className="text-sm text-destructive">
              {actionError}
            </p>
          ) : null}

          <PolicyGroupStudio
            groups={policyGroupsDraft}
            onChange={setPolicyGroupsDraft}
            onOrderChange={(next) => {
              setPolicyGroupsDraft(next)
              setSavingGroups(true)
              setActionError(null)
              void savePolicyGroupsToTemplate(next)
                .then(() =>
                  setSyncNotice(
                    t("Saved target groups into template \"{name}\".", {
                      name: activeTemplate?.name ?? "",
                    }),
                  ),
                )
                .catch((err) =>
                  setActionError(
                    err instanceof Error ? err.message : t("Failed to save target groups"),
                  ),
                )
                .finally(() => setSavingGroups(false))
            }}
            nodes={liveNodes}
            chains={liveChains}
            dirty={groupsDirty}
            saving={savingGroups}
            onSave={() => void handleSavePolicyGroups()}
          />
        </div>
      ) : (
        <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-card px-3 py-2">
        <div className="flex flex-wrap items-center gap-1.5">
          {ruleSets.length === 0 ? (
            <span className="text-xs text-muted-foreground">{t("No rule sets yet.")}</span>
          ) : (
            ruleSets.map((ruleSet) => (
              <button
                key={ruleSet.id}
                type="button"
                onClick={() => handleSelectRuleSet(ruleSet.id)}
                className={cn(
                  "flex items-center gap-2 rounded-md border px-2.5 py-1 text-xs transition-colors",
                  ruleSet.id === activeRuleSetId
                    ? "border-primary bg-muted text-foreground"
                    : "border-border text-muted-foreground hover:text-foreground",
                )}
                aria-pressed={ruleSet.id === activeRuleSetId}
              >
                <span className="font-medium">{ruleSet.name}</span>
                {ruleSet.isDefault ? (
                  <Badge className="badge-info">{t("Default")}</Badge>
                ) : null}
                <span className="font-mono text-[11px] text-muted-foreground">
                  {ruleSet.ruleCount}
                </span>
              </button>
            ))
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="xs"
            onClick={() => setRuleSetDialog({ ruleSet: null })}
          >
            <Plus className="size-3.5" aria-hidden="true" />
            {t("New rule set")}
          </Button>
          {activeRuleSet ? (
            <>
              {!activeRuleSet.isDefault ? (
                <Button
                  type="button"
                  variant="outline"
                  size="xs"
                  onClick={() => void handleSetDefaultRuleSet(activeRuleSet)}
                >
                  <Check className="size-3.5" aria-hidden="true" />
                  {t("Set default")}
                </Button>
              ) : null}
              <Button
                type="button"
                variant="outline"
                size="xs"
                onClick={() => setRuleSetDialog({ ruleSet: activeRuleSet })}
              >
                <Pencil className="size-3.5" aria-hidden="true" />
                {t("Rename")}
              </Button>
              {!activeRuleSet.isDefault ? (
                <Button
                  type="button"
                  variant="outline"
                  size="xs"
                  onClick={() => handleDeleteRuleSet(activeRuleSet)}
                >
                  <Trash2 className="size-3.5" aria-hidden="true" />
                  {t("Delete")}
                </Button>
              ) : null}
              <Button
                type="button"
                variant="outline"
                size="xs"
                onClick={() => setDiffOpen(true)}
              >
                <GitCompareArrows className="size-3.5" aria-hidden="true" />
                {t("Pull & compare")}
              </Button>
            </>
          ) : null}
        </div>
      </div>

      {stats.total > 0 ? (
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
              {t("Disabled")}: <strong className="font-mono text-foreground">{stats.disabled}</strong>
            </span>
            <span>
              {t("Pool targets")}:{" "}
              <strong className="font-mono text-foreground">{stats.poolTargets}</strong>
            </span>
          </div>
        </div>
      ) : null}

      {syncNotice ? (
        <p role="status" className="text-xs text-status-success">
          {syncNotice}
        </p>
      ) : null}

      <div className="space-y-3">
        {misalignedAiRules.length > 0 ? (
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-primary/30 bg-primary/5 px-3 py-2 text-xs">
            <div className="flex items-center gap-2 text-foreground">
              <Sparkles className="size-4 shrink-0 text-primary" aria-hidden="true" />
              <span>
                {t("Detected {count} AI rules (such as grok.com / gemini.google.com) still pointing to the shared \"AI 服务\" group instead of isolated platform groups.", {
                  count: misalignedAiRules.length,
                })}
              </span>
            </div>
            <Button
              type="button"
              size="xs"
              onClick={() => void handleAlignAiTargets()}
              disabled={aligningAi}
              aria-busy={aligningAi}
            >
              {aligningAi ? <Loader2 className="size-3.5 animate-spin" /> : <Sparkles className="size-3.5" />}
              {t("Align AI targets automatically")}
            </Button>
          </div>
        ) : null}
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-hairline bg-sunken/40 px-3 py-2 text-xs text-muted-foreground">
          <span>
            {t("Routing rules match domains/IPs and send traffic to a target group, detection tag (like #cap:grok), or specific nodes.")}
          </span>
          <button
            type="button"
            onClick={() => setUrlState({ rtab: "groups" })}
            className="shrink-0 font-medium text-primary hover:underline"
          >
            {t("Configure nodes in target groups →")}
          </button>
        </div>
        <RoutingPresetsBar
          onSelectPreset={(draft) => setEditor({ rule: null, initialDraft: draft })}
        />
      </div>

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
              placeholder={t("Search rules…")}
              aria-label={t("Search rules")}
              className="pl-9"
            />
          </div>
          <Select
            value={urlState.status}
            onValueChange={(value) =>
              setUrlState({ status: value as RouteStatusFilter })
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
          {hasRouteFilters ? (
            <Button
              variant="ghost"
              size="sm"
              onClick={() => {
                setStageFilter("all")
                setUrlState({ q: "", status: "all" })
              }}
            >
              {t("Clear filters")}
            </Button>
          ) : null}
        </div>
      ) : null}

      {needsApply ? (
        <Card className="border-warn/30 bg-warn-soft">
          <CardContent className="flex flex-col gap-3 p-3 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex items-center gap-2.5">
              <AlertTriangle className="size-4 shrink-0 text-status-warning" />
              <p className="text-sm font-medium">
                {t("Rules changed — apply to update gateway configs")}
              </p>
            </div>
            <Button
              variant="outline"
              size="sm"
              onClick={() => void handleApply()}
              disabled={applying}
              aria-busy={applying}
              className="shrink-0"
            >
              {applying ? <Loader2 className="size-4 animate-spin" /> : <Play className="size-4" />}
              {t("Apply to gateways")}
            </Button>
          </CardContent>
        </Card>
      ) : null}

      {applyResult ? (
        <Card className="border-ok/30 bg-ok-soft">
          <CardContent className="space-y-3 p-4">
            <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
              <div className="flex items-start gap-3" role="status" aria-live="polite">
                <Check className="mt-0.5 size-5 shrink-0 text-status-success" />
                <div>
                  <p className="text-sm font-medium">
                    {(applySummary?.pending ?? 0) > 0
                      ? t("Desired state written; reconciling gateways…")
                      : (applySummary?.failed ?? 0) > 0
                        ? t("Gateway reconcile reported errors")
                        : t("Gateway rules reconciled")}
                  </p>
                  <p className="text-sm text-muted-foreground">
                    {t("{total} pools · {active} active · {pending} pending · {failed} errors · {date}", {
                      total: applySummary?.total ?? 0,
                      active: applySummary?.active ?? 0,
                      pending: applySummary?.pending ?? 0,
                      failed: applySummary?.failed ?? 0,
                      date: formatDateTime(applyResult.appliedAt),
                    })}
                  </p>
                  <p className="mt-1 text-xs text-muted-foreground">
                    {t("Live status updates automatically from the gateway runtime.")}
                  </p>
                </div>
              </div>
              <Button variant="ghost" size="sm" onClick={() => setApplyResult(null)}>{t("Dismiss")}</Button>
            </div>
            {applyResult.pools.length > 0 ? (
              <ul className="divide-y rounded-md border border-ok/20 bg-card/50 text-xs">
                {applyResult.pools.map((pool) => {
                  const poolError = applyResult.errors?.[pool.poolId]
                  return (
                  <li
                    key={pool.poolId}
                    className="flex flex-wrap items-center justify-between gap-2 px-3 py-2"
                  >
                    <span className="flex min-w-0 flex-wrap items-center gap-2">
                      <Server className="size-3.5 shrink-0 text-muted-foreground" />
                      <a
                        href={buildHash("pools", { pool: pool.poolId })}
                        className="truncate font-medium text-foreground underline-offset-4 hover:underline"
                        title={pool.poolId}
                      >
                        {poolNames[pool.poolId] ?? pool.poolId}
                      </a>
                      <span className="shrink-0 font-mono text-xs text-muted-foreground">
                        v{pool.version}
                      </span>
                      {pool.configVersionId ? (
                        <span
                          className="shrink-0 font-mono text-xs text-muted-foreground"
                          title={pool.configVersionId}
                        >
                          cfg {pool.configVersionId.slice(0, 8)}
                        </span>
                      ) : null}
                      {poolError ? (
                        <span className="text-destructive">{poolError}</span>
                      ) : null}
                    </span>
                    <Badge
                      variant="outline"
                      className={cn("shrink-0 capitalize", applyStatusClass(pool.status))}
                    >
                      {t(pool.status)}
                    </Badge>
                  </li>
                  )
                })}
              </ul>
            ) : (
              <p className="text-xs text-muted-foreground">
                {t("No enabled pool gateways were requested. Rules are stored, but there is nothing pending until a pool is enabled.")}
              </p>
            )}
          </CardContent>
        </Card>
      ) : null}

      {applyError ? (
        <Card role="alert" className="border-destructive/30 bg-destructive/5">
          <CardContent className="flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex items-start gap-3">
              <AlertTriangle className="mt-0.5 size-5 shrink-0 text-destructive" />
              <div>
                <p className="text-sm font-medium">{t("Could not apply route rules")}</p>
                <p className="text-sm text-muted-foreground">{applyError}</p>
              </div>
            </div>
            <Button
              variant="outline"
              size="sm"
              onClick={() => void handleApply()}
              disabled={applying}
              aria-busy={applying}
            >{t("Retry")}</Button>
          </CardContent>
        </Card>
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
                <p className="font-medium">{t("Could not load route rules")}</p>
                <p className="text-sm text-muted-foreground">{error}</p>
              </div>
            </div>
            <Button variant="outline" onClick={() => void load()}>{t("Retry")}</Button>
          </CardContent>
        </Card>
      ) : null}

      {loading ? (
        <div className="space-y-2" aria-busy="true">
          <span role="status" className="sr-only">
            Loading route rules
          </span>
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
        </div>
      ) : sortedRules.length === 0 && !error ? (
        <div className="rounded-lg border border-hairline bg-sunken/40 px-6 py-8 text-center">
          <p className="text-[15px] font-semibold">{t("No routing rules yet")}</p>
          <p className="mt-1 text-sm text-muted-foreground">
            {t("Use “{action}” at the top right to create the first one.", {
              action: t("New rule"),
            })}
          </p>
        </div>
      ) : filteredRules.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-3 rounded-lg border border-hairline bg-sunken/40 px-6 py-10 text-center">
          <p className="text-sm font-medium">
            {t("No routing rules match the current filters.")}
          </p>
          <Button
            variant="outline"
            size="sm"
            onClick={() => {
              setStageFilter("all")
              setUrlState({ q: "", status: "all" })
            }}
          >
            {t("Clear filters")}
          </Button>
        </div>
      ) : (
        <div className="space-y-2.5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-sm font-medium">{t("Rules · first match wins")}</h2>
            <span className="font-mono text-xs text-muted-foreground">
              {hasRouteFilters
                ? t("Clear filters to reorder rule priorities.")
                : t("sorted by priority, lower first")}
            </span>
          </div>
          {ruleChainStages.length > 0 ? (
            <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
              <span className="text-muted-foreground">{t("Rule chain segments:")}</span>
              <button
                type="button"
                onClick={() => setStageFilter("all")}
                className={cn(
                  "rounded-[4px] border px-2 py-0.5 font-medium t-color",
                  stageFilter === "all"
                    ? "border-line-strong bg-hover text-fg"
                    : "border-border/70 bg-background text-muted-foreground hover:text-foreground",
                )}
              >
                {t("All")} ({sortedRules.length})
              </button>
              <button
                type="button"
                onClick={() => setStageFilter(stageFilter === "__direct" ? "all" : "__direct")}
                className={cn(
                  "rounded-[4px] border px-2 py-0.5 font-medium t-color",
                  stageFilter === "__direct"
                    ? "border-line-strong bg-hover text-fg"
                    : "border-border/70 bg-background text-muted-foreground hover:text-foreground",
                )}
              >
                {t("Direct bypass")}
              </button>
              {ruleChainStages.map(([key, label, count]) => (
                <button
                  key={key}
                  type="button"
                  onClick={() => setStageFilter(stageFilter === key ? "all" : key)}
                  className={cn(
                    "rounded-[4px] border px-2 py-0.5 font-medium t-color",
                    stageFilter === key
                      ? "border-line-strong bg-hover text-fg"
                      : "border-border/70 bg-background text-muted-foreground hover:text-foreground",
                  )}
                >
                  {label} <span className="font-mono opacity-75">{count}</span>
                </button>
              ))}
            </div>
          ) : null}
          <div className="overflow-x-auto border-t border-border/70">
            <table aria-label={t("Route rules")} className="w-full table-fixed border-collapse text-left text-xs">
              <thead>
                <tr className="nh-table-head">
                  <th scope="col" className="w-[6%] px-3 py-2.5 font-medium">
                    {t("Priority")}
                  </th>
                  <th scope="col" className="w-[19%] px-3 py-2.5 font-medium">
                    {t("Name")}
                  </th>
                  <th scope="col" className="w-[21%] px-3 py-2.5 font-medium">
                    {t("Matcher")}
                  </th>
                  <th scope="col" className="w-[21%] px-3 py-2.5 font-medium">
                    {t("Target")}
                  </th>
                  <th scope="col" className="w-[12%] px-3 py-2.5 font-medium">
                    {t("Status")}
                  </th>
                  <th scope="col" className="w-[12%] px-3 py-2.5 text-right font-medium">
                    {t("Actions")}
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border/60">
                {filteredRules.slice(0, visibleRuleCount).map((rule, index) => {
                  const highlighted = highlightRuleId === rule.id
                  const deleting = deletingId === rule.id
                  const toggling = togglingId === rule.id
                  const movingDirection = moving?.id === rule.id ? moving.direction : null
                  const busy = moving !== null
                  const canMoveUp = !hasRouteFilters && index > 0
                  const canMoveDown = !hasRouteFilters && index < filteredRules.length - 1
                  return (
                    <tr
                      key={rule.id}
                      id={`rule-${rule.id}`}
                      className={cn(
                        "nh-table-row scroll-mt-24 t-color",
                        highlighted && "bg-primary/10!",
                      )}
                    >
                      <td className="py-2.5 pr-2 align-middle">
                        <Badge
                          variant="outline"
                          className="badge-accent font-mono text-[10px] text-status-accent"
                          title={`Priority ${rule.priority}`}
                        >
                          P{rule.priority}
                        </Badge>
                      </td>
                      <td className="px-2.5 py-2.5 align-middle">
                        <span className="block truncate font-medium text-foreground" title={rule.name}>
                          {rule.name}
                        </span>
                        <span className="font-mono text-[10px] text-muted-foreground">
                          v{rule.version} · {rule.minTrustClass}
                        </span>
                      </td>
                      <td className="px-2.5 py-2.5 align-middle">
                        <div className="flex items-center gap-1.5">
                          <Badge
                            variant="outline"
                            className="shrink-0 badge-info font-mono text-[10px] text-status-info"
                          >
                            {matchTypeLabel(rule.match.type)}
                          </Badge>
                          <code
                            className="max-w-[180px] truncate font-mono text-xs text-foreground"
                            title={rule.match.value}
                          >
                            {rule.match.value}
                          </code>
                        </div>
                      </td>
                      <td className="px-2.5 py-2.5 align-middle">
                        <div className="relative">
                          <select
                            value={encodeRuleTargetValue(rule)}
                            disabled={togglingId === rule.id}
                            onChange={(e) => void handleQuickTargetChange(rule, e.target.value)}
                            aria-label={t("Select routing target for {name}", { name: rule.name })}
                            className={cn(
                              "h-7 w-full min-w-[118px] cursor-pointer appearance-none rounded-md border border-hairline bg-surface px-2 pr-6 text-[11px] font-medium text-fg t-color outline-none hover:border-line-strong hover:bg-hover/40 focus-visible:border-focus focus-visible:ring-2 focus-visible:ring-focus/25 disabled:cursor-not-allowed disabled:opacity-50",
                              targetClassNames(rule.targetType),
                            )}
                          >
                            <option value="proxy">{t("Default proxy (PROXY)")}</option>
                            <option value="direct">{t("Direct (DIRECT)")}</option>
                            <option value="reject">{t("Reject (REJECT)")}</option>
                            {targetGroupChoices.map((g) => (
                              <option key={g} value={`group:${g}`}>
                                {t("Target group")} · {g}
                              </option>
                            ))}
                            {rule.targetType === "pool" && rule.targetId ? (
                              <option value={`pool:${rule.targetId}`}>
                                {t("Pool")} · {poolNames[rule.targetId] ?? rule.targetId.slice(0, 8)}
                              </option>
                            ) : null}
                            {rule.targetType === "chain" && rule.targetId ? (
                              <option value={`chain:${rule.targetId}`}>
                                {t("Chain")} · {liveChains.find((c) => c.id === rule.targetId)?.name ?? rule.targetId.slice(0, 8)}
                              </option>
                            ) : null}
                            {rule.targetType === "nodes" ? (
                              <option value="nodes">{targetLabel(rule)}</option>
                            ) : null}
                            {rule.targetType === "tag" ? (
                              <option value={`tag:${rule.targetTag ?? ""}`}>
                                {targetLabel(rule)}
                              </option>
                            ) : null}
                            <option value="__pick_nodes">{t("Select custom nodes…")}</option>
                            <option value="__pick_tag">{t("Route by node tag…")}</option>
                          </select>
                          <ChevronDown
                            className="pointer-events-none absolute right-2 top-1/2 size-3 -translate-y-1/2 text-fg-tertiary"
                            aria-hidden="true"
                          />
                        </div>
                        {(rule.targetType === "tag" || rule.targetType === "nodes") &&
                        rule.targetStrategy ? (
                          <Badge
                            variant="outline"
                            className="mt-1 h-4 px-1.5 font-mono text-[10px] text-primary"
                          >
                            {t(targetStrategyShortLabel(rule.targetStrategy))}
                          </Badge>
                        ) : null}
                      </td>
                      <td className="px-2.5 py-2.5 align-middle">
                        <button
                          type="button"
                          onClick={() => void handleToggleEnabled(rule)}
                          disabled={busy || toggling || deleting}
                          aria-busy={toggling}
                          className={cn(
                            "inline-flex items-center whitespace-nowrap rounded-full border px-2 py-0.5 text-[11px] font-medium transition-colors",
                            rule.enabled
                              ? "badge-success"
                              : "border-border text-muted-foreground",
                          )}
                        >
                          {rule.enabled ? t("enabled") : t("disabled")}
                        </button>
                      </td>
                      <td className="py-2.5 pl-2.5 text-right align-middle">
                        <div className="inline-flex items-center justify-end gap-0.5">
                          <IconTooltip label={t("Move earlier (lower priority)")}>
                            <span className="inline-flex">
                              <Button
                                variant="ghost"
                                size="icon-xs"
                                onClick={() => void handleMove(rule, -1)}
                                disabled={busy || !canMoveUp}
                                aria-busy={movingDirection === -1}
                                aria-label={`Move route rule ${rule.name} earlier`}
                              >
                                {movingDirection === -1 ? (
                                  <Loader2 className="size-3.5 animate-spin" />
                                ) : (
                                  <ChevronUp className="size-3.5" />
                                )}
                              </Button>
                            </span>
                          </IconTooltip>
                          <IconTooltip label={t("Move later (higher priority)")}>
                            <span className="inline-flex">
                              <Button
                                variant="ghost"
                                size="icon-xs"
                                onClick={() => void handleMove(rule, 1)}
                                disabled={busy || !canMoveDown}
                                aria-busy={movingDirection === 1}
                                aria-label={`Move route rule ${rule.name} later`}
                              >
                                {movingDirection === 1 ? (
                                  <Loader2 className="size-3.5 animate-spin" />
                                ) : (
                                  <ChevronDown className="size-3.5" />
                                )}
                              </Button>
                            </span>
                          </IconTooltip>
                          <IconTooltip label={t("Edit")}>
                            <Button
                              variant="ghost"
                              size="icon-xs"
                              onClick={() => setEditor({ rule })}
                              disabled={busy}
                              aria-label={`Edit route rule ${rule.name}`}
                            >
                              <Pencil className="size-3.5" />
                            </Button>
                          </IconTooltip>
                          <IconTooltip label={t("Delete")}>
                            <Button
                              variant="ghost"
                              size="icon-xs"
                              onClick={() => void handleDelete(rule)}
                              disabled={deleting || busy}
                              aria-busy={deleting}
                              aria-label={`Delete route rule ${rule.name}`}
                            >
                              {deleting ? (
                                <Loader2 className="size-3.5 animate-spin" />
                              ) : (
                                <Trash2 className="size-3.5 text-destructive" />
                              )}
                            </Button>
                          </IconTooltip>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        </div>
      )}
        </div>
      )}
      </Tabs>

      {editor ? (
        <RouteRuleDialog
          key={
            editor.rule?.id ??
            (editor.initialDraft
              ? `new:${editor.initialDraft.matchType}:${editor.initialDraft.matchValue}`
              : "new")
          }
          open
          rule={editor.rule ?? undefined}
          initialDraft={editor.initialDraft}
          ruleSetId={activeRuleSetId || undefined}
          nodes={liveNodes}
          templates={templates}
          onOpenChange={(open) => {
            if (!open) setEditor(null)
          }}
          onSaved={handleSaved}
        />
      ) : null}
      {ruleSetDialog ? (
        <RuleSetDialog
          key={ruleSetDialog.ruleSet?.id ?? "new"}
          open
          ruleSet={ruleSetDialog.ruleSet ?? undefined}
          ruleSets={ruleSets}
          onOpenChange={(open) => {
            if (!open) setRuleSetDialog(null)
          }}
          onSaved={handleRuleSetSaved}
        />
      ) : null}
      <UpstreamDiffDialog
        open={diffOpen}
        onOpenChange={setDiffOpen}
        domain="routing"
        ruleSetId={activeRuleSetId || undefined}
        onApplied={(res) => {
          setSyncNotice(res.message)
          setNeedsApply(true)
          void load()
        }}
      />
      <ConfirmDialog
        request={confirmRequest}
        onOpenChange={(open) => {
          if (!open) setConfirmRequest(null)
        }}
      />
    </div>
  )
}

function RouteRuleDialog({
  open,
  rule,
  initialDraft,
  ruleSetId,
  nodes,
  templates,
  onOpenChange,
  onSaved,
}: {
  open: boolean
  rule?: RouteRule
  initialDraft?: RouteRuleDraft
  ruleSetId?: string
  nodes: ProxyNode[]
  templates: DeliveryTemplate[]
  onOpenChange: (open: boolean) => void
  onSaved: () => void
}) {
  const isEdit = Boolean(rule)
  const [name, setName] = useState(rule?.name ?? initialDraft?.name ?? "")
  const [priority, setPriority] = useState(
    rule
      ? String(rule.priority)
      : initialDraft?.priority != null
        ? String(initialDraft.priority)
        : "100",
  )
  const [matchType, setMatchType] = useState<RouteMatchType>(
    rule?.match.type ?? initialDraft?.matchType ?? "domain",
  )
  const [matchValue, setMatchValue] = useState(
    rule?.match.value ?? initialDraft?.matchValue ?? "",
  )
  const [targetType, setTargetType] = useState<RouteTargetType>(
    rule?.targetType ?? initialDraft?.targetType ?? "group",
  )
  const [targetId, setTargetId] = useState(rule?.targetId ?? "")
  const [targetGroup, setTargetGroup] = useState(
    rule?.targetGroup ||
      initialDraft?.targetGroup ||
      (rule?.targetType === "group" ? rule.targetName ?? "" : "") ||
      "AI 服务",
  )
  const [targetNodeIds, setTargetNodeIds] = useState<string[]>(rule?.targetNodeIds ?? [])
  const [targetTag, setTargetTag] = useState(rule?.targetTag ?? "")
  const [targetStrategy, setTargetStrategy] = useState<RouteTargetStrategy>(rule?.targetStrategy ?? "")
  const [nodeSearch, setNodeSearch] = useState("")
  // Derived from the templates the page already loaded, so opening the dialog
  // does not refetch them.
  const availablePolicyGroups = useMemo(() => {
    const names = new Set<string>(BUILTIN_POLICY_GROUPS)
    for (const tpl of templates) {
      for (const pg of tpl.policyGroups ?? []) {
        if (pg.name.trim()) names.add(pg.name.trim())
      }
    }
    return [...names]
  }, [templates])
  const [minTrust, setMinTrust] = useState<TrustClass>(rule?.minTrustClass ?? "T4")
  const [enabled, setEnabled] = useState(rule?.enabled ?? true)
  const [pools, setPools] = useState<Pool[]>([])
  const [poolsLoading, setPoolsLoading] = useState(false)
  const [poolsError, setPoolsError] = useState<string | null>(null)
  const [chains, setChains] = useState<Chain[]>([])
  const [chainsLoading, setChainsLoading] = useState(false)
  const [chainsError, setChainsError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!open) return
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setPoolsLoading(true)
      setPoolsError(null)
      listPools()
        .then((data) => {
          if (active) setPools(data.pools ?? [])
        })
        .catch((err: unknown) => {
          if (active) {
            setPools([])
            setPoolsError(err instanceof Error ? err.message : t("Failed to load pools"))
          }
        })
        .finally(() => {
          if (active) setPoolsLoading(false)
        })
    })
    queueMicrotask(() => {
      if (!active) return
      setChainsLoading(true)
      setChainsError(null)
    })
    listChains()
      .then((data) => {
        if (active) setChains(data.chains ?? [])
      })
      .catch((err: unknown) => {
        if (active) {
          setChains([])
          setChainsError(err instanceof Error ? err.message : t("Failed to load chains"))
        }
      })
      .finally(() => {
        if (active) setChainsLoading(false)
      })
    return () => {
      active = false
    }
  }, [open])

  const reset = () => {
    setName("")
    setPriority("100")
    setMatchType("domain")
    setMatchValue("")
    setTargetType("pool")
    setTargetId("")
    setTargetNodeIds([])
    setTargetTag("")
    setTargetStrategy("")
    setNodeSearch("")
    setMinTrust("T4")
    setEnabled(true)
    setSaving(false)
    setError(null)
  }

  const handleOpenChange = (next: boolean) => {
    if (!next) reset()
    onOpenChange(next)
  }

  const handleMatchTypeChange = (value: string) => {
    setMatchType(value as RouteMatchType)
    setMatchValue("")
    setError(null)
  }

  const handleTargetTypeChange = (value: string) => {
    const next = value as RouteTargetType
    setTargetType(next)
    if (next !== "pool" && next !== "chain") setTargetId("")
    if (next !== "group") setTargetGroup("")
    if (next !== "nodes") setTargetNodeIds([])
    if (next !== "tag") setTargetTag("")
    if (next !== "tag" && next !== "nodes") setTargetStrategy("")
    setError(null)
  }

  const trimmedName = name.trim()
  const trimmedValue = matchValue.trim()
  const nameValid = trimmedName.length > 0
  const priorityValue = Number(priority)
  const priorityValid =
    /^-?\d+$/.test(priority.trim()) &&
    Number.isInteger(priorityValue) &&
    priorityValue >= PRIORITY_MIN &&
    priorityValue <= PRIORITY_MAX
  const matchValid = matchValueValid(matchType, trimmedValue)
  const sortedPools = useMemo(
    () => [...pools].sort((a, b) => a.name.localeCompare(b.name)),
    [pools],
  )
  const filteredNodeOptions = useMemo(() => {
    const term = nodeSearch.trim().toLowerCase()
    const sorted = [...nodes].sort((a, b) => {
      const aLabel = (a.note || a.alias || a.sourceName || a.displayName || a.id).toLowerCase()
      const bLabel = (b.note || b.alias || b.sourceName || b.displayName || b.id).toLowerCase()
      return aLabel.localeCompare(bLabel)
    })
    if (!term) return sorted
    return sorted.filter((node) => {
      const haystack = [node.note, node.alias, node.displayName, node.sourceName, node.country]
        .filter(Boolean)
        .join(" ")
        .toLowerCase()
      return haystack.includes(term)
    })
  }, [nodes, nodeSearch])
  const tagOptions = useMemo(() => {
    const counts = new Map<string, number>()
    for (const node of nodes) {
      for (const tag of node.tags ?? []) {
        if (!tag) continue
        counts.set(tag, (counts.get(tag) ?? 0) + 1)
      }
    }
    return Array.from(counts.entries())
      .sort((a, b) => a[0].localeCompare(b[0]))
      .map(([tag, count]) => ({ tag, count }))
  }, [nodes])
  const selectedPool = pools.find((pool) => pool.id === targetId)
  const selectedChain = chains.find((chain) => chain.id === targetId)
  const targetValid =
    (targetType !== "pool" || sortedPools.some((pool) => pool.id === targetId)) &&
    (targetType !== "chain" || chains.some((chain) => chain.id === targetId)) &&
    (targetType !== "group" || targetGroup.trim().length > 0) &&
    (targetType !== "nodes" || targetNodeIds.length > 0) &&
    (targetType !== "tag" || targetTag.trim().length > 0)
  const trustMismatch = Boolean(
    targetType === "pool" &&
      selectedPool &&
      TRUST_RANK[minTrust] < TRUST_RANK[selectedPool.minTrustClass],
  )
  const canSubmit =
    nameValid && priorityValid && matchValid && targetValid && !trustMismatch

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (!canSubmit) return
    setSaving(true)
    setError(null)

    const match = {
      type: matchType,
      value: normalizeMatchValue(matchType, matchValue),
    }
    const usesTargetId = targetType === "pool" || targetType === "chain"
    const usesTargetGroup = targetType === "group"
    const usesTargetNodes = targetType === "nodes"
    const usesTargetTag = targetType === "tag"

    try {
      if (rule) {
        const input: UpdateRouteRuleInput = {
          name: trimmedName,
          priority: priorityValue,
          match,
          targetType,
          targetId: usesTargetId ? targetId : "",
          targetGroup: usesTargetGroup ? targetGroup.trim() : "",
          targetNodeIds: usesTargetNodes ? targetNodeIds : [],
          targetTag: usesTargetTag ? targetTag.trim() : "",
          targetStrategy: usesTargetTag || usesTargetNodes ? targetStrategy : "",
          minTrustClass: minTrust,
          enabled,
        }
        if (ruleSetId) input.ruleSetId = ruleSetId
        await updateRouteRule(rule.id, input)
      } else {
        const input: CreateRouteRuleInput = {
          name: trimmedName,
          priority: priorityValue,
          match,
          targetType,
          minTrustClass: minTrust,
          enabled,
        }
        if (ruleSetId) input.ruleSetId = ruleSetId
        if (usesTargetId) input.targetId = targetId
        if (usesTargetGroup) input.targetGroup = targetGroup.trim()
        if (usesTargetNodes) input.targetNodeIds = targetNodeIds
        if (usesTargetTag) input.targetTag = targetTag.trim()
        if ((usesTargetTag || usesTargetNodes) && targetStrategy) {
          input.targetStrategy = targetStrategy
        }
        await createRouteRule(input)
      }
      reset()
      onSaved()
    } catch (err) {
      if (
        err instanceof ApiError &&
        err.status === 422 &&
        err.message.toLowerCase().includes("trust")
      ) {
        setError(
          "trust_mismatch: the target's minimum trust is weaker than this rule requires. Pick a stricter target or lower the rule's trust floor.",
        )
      } else {
        setError(
          err instanceof Error
            ? err.message
            : rule
              ? t("Failed to update route rule")
              : t("Failed to create route rule"),
        )
      }
    } finally {
      setSaving(false)
    }
  }

  const valuePlaceholder =
    matchType === "domain"
      ? "api.example.com"
      : matchType === "domain_suffix"
        ? "example.com"
        : matchType === "ip_cidr"
          ? "192.0.2.0/24"
          : "443"

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent>
        <form onSubmit={(event) => void handleSubmit(event)}>
          <DialogHeader>
            <DialogTitle>{isEdit ? t("Edit routing rule") : t("New routing rule")}</DialogTitle>
            <DialogDescription>
              {t("Match one domain, suffix, CIDR or port and send it to a pool, DIRECT or REJECT. Rules are evaluated by ascending priority and the first match wins.")}
              {isEdit
                ? " " + t("Saving only updates the stored rule; run Apply to gateways before it affects traffic.")
                : null}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-5">
            <Field label={t("Name")} htmlFor="route-rule-name">
              <Input
                id="route-rule-name"
                value={name}
                onChange={(event) => setName(event.target.value)}
                placeholder={t("Block metadata")}
                autoFocus
              />
            </Field>

            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Priority")} htmlFor="route-rule-priority">
                <Input
                  id="route-rule-priority"
                  type="number"
                  min={PRIORITY_MIN}
                  max={PRIORITY_MAX}
                  step={1}
                  inputMode="numeric"
                  value={priority}
                  onChange={(event) => setPriority(event.target.value)}
                  aria-describedby="route-rule-priority-hint"
                  aria-invalid={!priorityValid}
                />
                <p id="route-rule-priority-hint" className="text-xs text-muted-foreground">
                  {t("Default 100 · range {min} to {max}; lower values match first.", { min: PRIORITY_MIN, max: PRIORITY_MAX })}
                </p>
              </Field>
              <Field label={t("Minimum trust")} htmlFor="route-rule-trust">
                <Select
                  value={minTrust}
                  onValueChange={(value) => {
                    setMinTrust(value as TrustClass)
                    setError(null)
                  }}
                >
                  <SelectTrigger id="route-rule-trust" className="w-full">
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
                <p className="text-xs text-muted-foreground">
                  {t("T0 is the highest trust; T4 the loosest.")}
                </p>
              </Field>
            </div>

            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Match type")} htmlFor="route-rule-match-type">
                <Select value={matchType} onValueChange={handleMatchTypeChange}>
                  <SelectTrigger id="route-rule-match-type" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {MATCH_TYPE_OPTIONS.map((option) => (
                      <SelectItem key={option.value} value={option.value}>
                        {t(option.label)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field label={t("Match value")} htmlFor="route-rule-match-value">
                <Input
                  id="route-rule-match-value"
                  value={matchValue}
                  onChange={(event) => setMatchValue(event.target.value)}
                  placeholder={valuePlaceholder}
                  className="font-mono text-sm"
                  spellCheck={false}
                  autoComplete="off"
                  aria-describedby="route-rule-match-value-hint"
                  aria-invalid={trimmedValue.length > 0 && !matchValid}
                />
                <p
                  id="route-rule-match-value-hint"
                  className={cn(
                    "text-xs",
                    trimmedValue.length > 0 && !matchValid
                      ? "text-destructive"
                      : "text-muted-foreground",
                  )}
                >
                  {t(MATCH_VALUE_HINTS[matchType])}
                </p>
              </Field>
            </div>

            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Target type")} htmlFor="route-rule-target-type">
                <Select value={targetType} onValueChange={handleTargetTypeChange}>
                  <SelectTrigger id="route-rule-target-type" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {TARGET_TYPE_OPTIONS.map((option) => (
                      <SelectItem key={option.value} value={option.value}>
                        {t(option.label)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              {targetType === "group" ? (
                <Field label={t("Target policy group")} htmlFor="route-rule-target-group-input">
                  <div className="space-y-2">
                    <Select
                      value={availablePolicyGroups.includes(targetGroup) ? targetGroup : "__custom"}
                      onValueChange={(value) => {
                        if (value !== "__custom") setTargetGroup(value)
                        setError(null)
                      }}
                    >
                      <SelectTrigger
                        id="route-rule-target-group"
                        aria-label={t("Target policy group presets")}
                        className="w-full"
                      >
                        <SelectValue placeholder={t("Select a policy group…")} />
                      </SelectTrigger>
                      <SelectContent>
                        {availablePolicyGroups.map((grp) => (
                          <SelectItem key={grp} value={grp}>
                            {grp}
                          </SelectItem>
                        ))}
                        <SelectItem value="__custom">{t("Custom group name…")}</SelectItem>
                      </SelectContent>
                    </Select>
                    <Input
                      id="route-rule-target-group-input"
                      value={targetGroup}
                      onChange={(e) => {
                        setTargetGroup(e.target.value)
                        setError(null)
                      }}
                      placeholder={t("Enter or adjust a policy group name (e.g. AI services)")}
                      className="text-xs"
                    />
                  </div>
                  <p className="text-xs text-muted-foreground">
                    {t("Matched traffic routes directly to this policy group in Clash / sing-box / Surge.")}
                  </p>
                </Field>
              ) : null}
              {targetType === "pool" ? (
                <Field label={t("Target pool")} htmlFor="route-rule-target-pool">
                  <Select
                    value={targetId || NO_POOL}
                    onValueChange={(value) => {
                      setTargetId(value === NO_POOL ? "" : value)
                      setError(null)
                    }}
                    disabled={poolsLoading || sortedPools.length === 0}
                  >
                    <SelectTrigger
                      id="route-rule-target-pool"
                      className="w-full"
                      aria-invalid={!targetValid && sortedPools.length > 0}
                    >
                      <SelectValue
                        placeholder={poolsLoading ? t("Loading pools…") : t("Select a pool…")}
                      />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value={NO_POOL} disabled>
                        {poolsLoading ? t("Loading pools…") : t("Select a pool…")}
                      </SelectItem>
                      {sortedPools.map((pool) => (
                        <SelectItem key={pool.id} value={pool.id}>
                          {pool.name} · {pool.minTrustClass}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  {poolsError ? (
                    <p className="text-xs text-status-warning">
                      Could not load pools: {poolsError}
                    </p>
                  ) : sortedPools.length === 0 && !poolsLoading ? (
                    <p className="text-xs text-status-warning">{t("No pools exist yet. Create a pool first, or target DIRECT/REJECT.")}</p>
                  ) : (
                    <p className="text-xs text-muted-foreground">
                      {selectedPool
                        ? `Pool trust floor: ${selectedPool.minTrustClass}.`
                        : t("The rule is checked against the pool's trust floor on save.")}
                    </p>
                  )}
                </Field>
              ) : null}
              {targetType === "chain" ? (
                <Field label={t("Target chain")} htmlFor="route-rule-target-chain">
                  <Select
                    value={targetId || NO_CHAIN}
                    onValueChange={(value) => {
                      setTargetId(value === NO_CHAIN ? "" : value)
                      setError(null)
                    }}
                    disabled={chainsLoading || chains.length === 0}
                  >
                    <SelectTrigger
                      id="route-rule-target-chain"
                      className="w-full"
                      aria-invalid={!targetValid && chains.length > 0}
                    >
                      <SelectValue
                        placeholder={chainsLoading ? t("Loading chains…") : t("Select a chain…")}
                      />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value={NO_CHAIN} disabled>
                        {chainsLoading ? t("Loading chains…") : t("Select a chain…")}
                      </SelectItem>
                      {chains.map((chain) => (
                        <SelectItem key={chain.id} value={chain.id}>
                          {chain.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  {chainsError ? (
                    <p className="text-xs text-status-warning">
                      Could not load chains: {chainsError}
                    </p>
                  ) : chains.length === 0 && !chainsLoading ? (
                    <p className="text-xs text-status-warning">{t("No chains exist yet. Create one first, or target a pool/DIRECT/REJECT.")}</p>
                  ) : (
                    <p className="text-xs text-muted-foreground">
                      {selectedChain
                        ? t("Chain trust is resolved when the rule is saved; a weaker chain is rejected with 422.")
                        : t("The chain is resolved and checked for trust on save.")}
                    </p>
                  )}
                </Field>
              ) : null}
            </div>

            {targetType === "nodes" ? (
              <div className="space-y-2 rounded-md border border-border bg-card px-3 py-2">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-sm font-medium">{t("Specific nodes")}</span>
                  <span className="text-xs text-muted-foreground">
                    {t("{count} selected", { count: targetNodeIds.length })}
                  </span>
                </div>
                <Input
                  value={nodeSearch}
                  onChange={(event) => setNodeSearch(event.target.value)}
                  placeholder={t("Search nodes by name, alias or country")}
                />
                <div className="max-h-48 space-y-1 overflow-y-auto">
                  {filteredNodeOptions.length === 0 ? (
                    <p className="px-1 py-2 text-xs text-muted-foreground">
                      {t("No nodes match your search.")}
                    </p>
                  ) : (
                    filteredNodeOptions.map((node) => {
                      const label =
                        node.note || node.alias || node.sourceName || node.displayName || node.id
                      const checked = targetNodeIds.includes(node.id)
                      return (
                        <label
                          key={node.id}
                          className="flex items-center gap-2 rounded px-1 py-1 text-xs hover:bg-muted"
                        >
                          <Checkbox
                            checked={checked}
                            onCheckedChange={(value) => {
                              setTargetNodeIds((current) =>
                                value === true
                                  ? current.includes(node.id)
                                    ? current
                                    : [...current, node.id]
                                  : current.filter((id) => id !== node.id),
                              )
                            }}
                          />
                          <span className="flex-1 truncate">{label}</span>
                          {node.country ? (
                            <span className="text-muted-foreground">{node.country}</span>
                          ) : null}
                          {node.latencyMs != null ? (
                            <span className="font-mono text-muted-foreground">
                              {node.latencyMs} ms
                            </span>
                          ) : null}
                        </label>
                      )
                    })
                  )}
                </div>
              </div>
            ) : null}

            {targetType === "tag" ? (
              <div className="space-y-2 rounded-md border border-border bg-card px-3 py-2">
                <span className="text-sm font-medium">{t("Node tag group")}</span>
                {tagOptions.length > 0 ? (
                  <div className="flex flex-wrap gap-1.5">
                    {tagOptions.map((option) => (
                      <button
                        key={option.tag}
                        type="button"
                        onClick={() => setTargetTag(option.tag)}
                        className={cn(
                          "rounded-full border px-2.5 py-0.5 text-xs transition-colors",
                          targetTag === option.tag
                            ? "border-primary bg-muted text-foreground"
                            : "border-border text-muted-foreground hover:text-foreground",
                        )}
                        aria-pressed={targetTag === option.tag}
                      >
                        #{option.tag} · {option.count}
                      </button>
                    ))}
                  </div>
                ) : (
                  <p className="text-xs text-muted-foreground">
                    {t("No node tags available yet.")}
                  </p>
                )}
                <Input
                  value={targetTag}
                  onChange={(event) => setTargetTag(event.target.value)}
                  placeholder={t("Type a tag, e.g. streaming")}
                />
              </div>
            ) : null}

            {targetType === "tag" || targetType === "nodes" ? (
              <Field label={t("Selection / sticky strategy")} htmlFor="route-target-strategy">
                <Select
                  value={targetStrategy || "__default"}
                  onValueChange={(value) =>
                    setTargetStrategy((value === "__default" ? "" : value) as RouteTargetStrategy)
                  }
                >
                  <SelectTrigger id="route-target-strategy">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {TARGET_STRATEGY_OPTIONS.map((option) => (
                      <SelectItem key={option.value} value={option.value}>
                        {t(option.label)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <p className="text-xs text-muted-foreground">
                  {t(
                    "Applies to both subscriptions (Clash/Mihomo & Surge) and proxy pool gateways. Sticky sessions keep the same target host on one exit IP to avoid AI risk controls.",
                  )}
                </p>
              </Field>
            ) : null}

            {targetType === "pool" ? (
              <div className="space-y-2 rounded-md border border-border bg-muted px-3 py-2 text-xs text-muted-foreground">
                <p>
                  {t("A rule may not demand a stricter trust floor than its target pool guarantees. Pools have a minimum trust class; the rule is rejected with")}{" "}
                  <code className="font-mono">422 trust_mismatch</code>{" "}
                  {t("when the pool floor is weaker (a higher T number) than the rule's minimum.")}
                </p>
                {trustMismatch && selectedPool ? (
                  <p className="flex items-start gap-1.5 text-status-warning">
                    <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
                    <span>
                      {t("This rule requires {min} but {pool} only guarantees {poolMin}. Raise the pool's trust or loosen the rule to continue.", { min: minTrust, pool: selectedPool.name, poolMin: selectedPool.minTrustClass })}
                    </span>
                  </p>
                ) : null}
              </div>
            ) : null}

            <label className="flex items-center gap-2 text-sm font-medium">
              <Checkbox
                checked={enabled}
                onCheckedChange={(checked) => setEnabled(checked === true)}
              />
              {isEdit ? t("Rule is enabled") : t("Enable this rule after creation")}
            </label>

            <p className="flex items-start gap-2 rounded-md bg-warn-soft px-3 py-2 text-xs text-status-warning">
              <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
              {isEdit
                ? t("Changes are stored immediately but do not affect the gateway until you run Apply to gateways.")
                : t("Rules are stored now; choose Apply to gateways to write them into enabled pool configs and let the gateway daemon reconcile them.")}
            </p>

            {!canSubmit ? (
              <p className="text-xs text-muted-foreground">
                {!nameValid
                  ? t("A rule name is required.")
                  : !priorityValid
                    ? `Priority must be a whole number between ${PRIORITY_MIN} and ${PRIORITY_MAX}.`
                    : !matchValid
                      ? t("Enter a valid value for the selected match type.")
                      : !targetValid
                        ? targetType === "pool"
                          ? t("Select a target pool.")
                          : targetType === "chain"
                            ? t("Select a target chain.")
                            : targetType === "group"
                              ? t("Choose a policy group.")
                              : targetType === "nodes"
                                ? t("Select at least one node.")
                                : targetType === "tag"
                                  ? t("Choose or type a node tag.")
                                  : t("Select a target.")
                        : t("Resolve the trust mismatch above before submitting.")}
              </p>
            ) : null}

            {error ? (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            ) : null}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => handleOpenChange(false)}>{t("Cancel")}</Button>
            <Button type="submit" disabled={saving || !canSubmit} aria-busy={saving}>
              {saving ? (
                <Loader2 className="size-4 animate-spin" />
              ) : isEdit ? (
                <Check className="size-4" />
              ) : (
                <Plus className="size-4" />
              )}
              {isEdit ? "Save changes" : t("Create rule")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function RuleSetDialog({
  open,
  ruleSet,
  ruleSets,
  onOpenChange,
  onSaved,
}: {
  open: boolean
  ruleSet?: RouteRuleSet
  ruleSets: RouteRuleSet[]
  onOpenChange: (open: boolean) => void
  onSaved: () => void
}) {
  const { t } = useI18n()
  const isEdit = Boolean(ruleSet)
  const [name, setName] = useState(ruleSet?.name ?? "")
  const [description, setDescription] = useState(ruleSet?.description ?? "")
  const [isDefault, setIsDefault] = useState(ruleSet?.isDefault ?? false)
  const [copyFromId, setCopyFromId] = useState("")
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const trimmedName = name.trim()
  const canSubmit = trimmedName.length > 0

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (!canSubmit) return
    setSaving(true)
    setError(null)
    try {
      if (ruleSet) {
        await updateRouteRuleSet(ruleSet.id, {
          name: trimmedName,
          description: description.trim(),
          isDefault,
        })
      } else {
        await createRouteRuleSet({
          name: trimmedName,
          description: description.trim() || undefined,
          isDefault,
          copyFromId: copyFromId || undefined,
        })
      }
      onSaved()
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to save rule set"))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <form onSubmit={handleSubmit} className="space-y-4">
          <DialogHeader>
            <DialogTitle>{isEdit ? t("Rename rule set") : t("New rule set")}</DialogTitle>
            <DialogDescription>
              {isEdit
                ? t("Update the rule set name, description and default flag.")
                : t("Create a new routing rule set. Optionally clone rules from an existing set.")}
            </DialogDescription>
          </DialogHeader>
          <Field label={t("Name")}>
            <Input
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder={t("e.g. Streaming & AI")}
              autoFocus
            />
          </Field>
          <Field label={t("Description")}>
            <Input
              value={description}
              onChange={(event) => setDescription(event.target.value)}
              placeholder={t("Optional description")}
            />
          </Field>
          {!isEdit && ruleSets.length > 0 ? (
            <Field label={t("Clone rules from")}>
              <Select
                value={copyFromId || "none"}
                onValueChange={(value) => setCopyFromId(value === "none" ? "" : value)}
              >
                <SelectTrigger>
                  <SelectValue placeholder={t("Start empty")} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="none">{t("Start empty")}</SelectItem>
                  {ruleSets.map((set) => (
                    <SelectItem key={set.id} value={set.id}>
                      {set.name} · {set.ruleCount}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
          ) : null}
          <label className="flex items-center gap-2 text-sm font-medium">
            <Checkbox
              checked={isDefault}
              onCheckedChange={(checked) => setIsDefault(checked === true)}
            />
            {t("Make this the default rule set")}
          </label>
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t("Cancel")}
            </Button>
            <Button type="submit" disabled={saving || !canSubmit} aria-busy={saving}>
              {saving ? (
                <Loader2 className="size-4 animate-spin" />
              ) : isEdit ? (
                <Check className="size-4" />
              ) : (
                <Plus className="size-4" />
              )}
              {isEdit ? t("Save changes") : t("Create rule set")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
