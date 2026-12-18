import { useEffect, useMemo, useState, type FormEvent } from "react"
import { AlertTriangle, Check, Loader2, Plus } from "lucide-react"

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
import { Field } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { t } from "@/lib/i18n"
import { cn } from "@/lib/utils"
import {
  ApiError,
  createRouteRule,
  listChains,
  listPools,
  updateRouteRule,
  type Chain,
  type CreateRouteRuleInput,
  type DeliveryTemplate,
  type Pool,
  type ProxyNode,
  type RouteMatchType,
  type RouteRule,
  type RouteTargetStrategy,
  type RouteTargetType,
  type TrustClass,
  type UpdateRouteRuleInput,
} from "@/lib/api"
import {
  BUILTIN_POLICY_GROUPS,
  MATCH_TYPE_OPTIONS,
  MATCH_VALUE_HINTS,
  NO_CHAIN,
  NO_POOL,
  PRIORITY_MAX,
  PRIORITY_MIN,
  TARGET_STRATEGY_OPTIONS,
  TARGET_TYPE_OPTIONS,
  TRUST_OPTIONS,
  TRUST_RANK,
  matchValueValid,
  normalizeMatchValue,
  type RouteRuleDraft,
} from "@/pages/routing/routing-format"

export function RouteRuleDialog({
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
