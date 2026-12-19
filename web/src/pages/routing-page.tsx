import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react"
import {
  AlertTriangle,
  Check,
  GitCompareArrows,
  Layers,
  Loader2,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Route,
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
import { PageHeader } from "@/components/ui/page-header"
import { ConfirmDialog, type ConfirmRequest } from "@/components/ui/confirm-dialog"
import { Skeleton } from "@/components/ui/skeleton"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { BUILTIN_POLICY_GROUP_PRESETS, sortPolicyGroupsRecommended } from "@/lib/policy-group-eval"
import { withTimeout } from "@/lib/async"
import { cn } from "@/lib/utils"
import { buildHash, choiceParam, textParam, useUrlState } from "@/lib/use-url-state"
import {
  ApiError,
  applyRouteRules,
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
  type DeliveryTemplate,
  type PolicyGroupSpec,
  type ProxyNode,
  type RouteApplyResult,
  type RouteApplyPoolState,
  type RouteRule,
  type RouteRulePriorityUpdate,
  type RouteRuleSet,
  type RouteTargetType,
  type UpdateRouteRuleInput,
} from "@/lib/api"
import { readCacheStale } from "@/lib/api/cache"
import { useProgressiveCount } from "@/lib/use-progressive-count"

import { formatDateTime } from "@/lib/format"
import { t } from "@/lib/i18n"
import {
  PRIORITY_MIN,
  PRIORITY_MAX,
  matchTypeLabel,
  QUICK_TARGET_GROUPS,
  applyStatusClass,
  ROUTE_STATUS_FILTERS,
  ROUTE_WORKSPACE_TABS,
  expectedAiGroupForRule,
  type RouteRuleDraft,
} from "@/pages/routing/routing-format"

import { RouteRuleDialog } from "@/pages/routing/route-rule-dialog"
import { RuleSetDialog } from "@/pages/routing/rule-set-dialog"
import { RoutingRuleRow } from "@/pages/routing/routing-rule-row"
import { RoutingGroupsToolbar } from "@/pages/routing/routing-groups-toolbar"
import { RoutingRulesToolbar } from "@/pages/routing/routing-rules-toolbar"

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
    "Route tenant traffic in priority order: domain, IP/CIDR, port, GeoIP/GeoSite and source rules resolve to a pool, chain, policy group, DIRECT or REJECT. Switch to Target groups & nodes to edit how a template names and orders its policy groups.",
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
        title={t("Routing")}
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
          <RoutingGroupsToolbar
            templates={templates}
            selectedTemplateId={selectedTemplateId}
            onSelectTemplate={(id) => {
              const tpl = templates.find((item) => (item.id || "builtin") === id)
              setSelectedTemplateId(id)
              const groups = tpl?.policyGroups ?? []
              setPolicyGroupsDraft(groups)
              setSavedPolicyGroupsJson(JSON.stringify(groups))
            }}
            dirty={groupsDirty}
            saving={savingGroups}
            canSave={Boolean(activeTemplate) && groupsDirty}
            onDiscard={() => setPolicyGroupsDraft(JSON.parse(savedPolicyGroupsJson) as PolicyGroupSpec[])}
            onSave={() => void handleSavePolicyGroups()}
          />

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
        <RoutingRulesToolbar
          query={urlState.q}
          status={urlState.status}
          onQueryChange={(next) => setUrlState({ q: next })}
          onStatusChange={(next) => setUrlState({ status: next })}
          shown={filteredRules.length}
          total={rules.length}
          hasFilters={hasRouteFilters}
          onClearFilters={() => {
            setStageFilter("all")
            setUrlState({ q: "", status: "all" })
          }}
        />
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
                {filteredRules.slice(0, visibleRuleCount).map((rule, index) => (
                  <RoutingRuleRow
                    key={rule.id}
                    rule={rule}
                    highlighted={highlightRuleId === rule.id}
                    deleting={deletingId === rule.id}
                    toggling={togglingId === rule.id}
                    movingDirection={moving?.id === rule.id ? moving.direction : null}
                    busy={moving !== null}
                    canMoveUp={!hasRouteFilters && index > 0}
                    canMoveDown={!hasRouteFilters && index < filteredRules.length - 1}
                    targetGroupChoices={targetGroupChoices}
                    poolNames={poolNames}
                    liveChains={liveChains}
                    handleQuickTargetChange={handleQuickTargetChange}
                    handleMove={handleMove}
                    handleToggleEnabled={handleToggleEnabled}
                    handleDelete={handleDelete}
                    setEditor={setEditor}
                  />
                ))}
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
