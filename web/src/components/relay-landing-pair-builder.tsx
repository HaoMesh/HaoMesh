import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import {
  ArrowRight,
  Check,
  ChevronDown,
  ChevronRight,
  Link2,
  Loader2,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Save,
  ShieldAlert,
  Trash2,
} from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { RelayNodePickerPane } from "@/components/relay-node-picker-pane"
import {
  createChain,
  deleteChain,
  getChainHealth,
  listNodes,
  runChainProbe,
  updateChain,
  type Chain,
  type ChainHealth,
  type ProxyNode,
} from "@/lib/api"
import { t } from "@/lib/i18n"
import { cn } from "@/lib/utils"

function hasTag(node: ProxyNode, key: string): boolean {
  if ((node.tags ?? []).includes(key)) return true
  return (node.tagDetails ?? []).some((d) => d.key === key)
}

const UUID_RE =
  /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/gi

function extractIdsFromExpression(expr: string): string[] {
  const trimmed = expr.trim()
  if (!trimmed) return []
  // Only treat as an explicit ID-list hop if every token is an id:... clause or OR.
  if (!/^(\s*(id:[0-9a-f,-]+|OR)\s*)+$/i.test(trimmed)) {
    return []
  }
  const matches = trimmed.match(UUID_RE) ?? []
  return Array.from(new Set(matches.map((m) => m.toLowerCase())))
}

function buildIdExpression(ids: string[]): string {
  return `id:${Array.from(new Set(ids)).join(",")}`
}

interface RelayGroupDraft {
  localKey: string
  chainId?: string
  name: string
  enabled: boolean
  relayIds: string[]
  landingIds: string[]
  dirty: boolean
}

function chainToGroupDraft(chain: Chain): RelayGroupDraft | null {
  const hops = [...(chain.hops ?? [])].sort((a, b) => a.position - b.position)
  if (hops.length !== 2) return null
  const relayIds = extractIdsFromExpression(hops[0].expression)
  const landingIds = extractIdsFromExpression(hops[1].expression)
  if (relayIds.length === 0 && landingIds.length === 0) return null
  return {
    localKey: `chain-${chain.id}`,
    chainId: chain.id,
    name: chain.name,
    enabled: chain.enabled,
    relayIds,
    landingIds,
    dirty: false,
  }
}

export function RelayLandingPairBuilder({
  chains,
  onChainsChanged,
}: {
  chains: Chain[]
  onChainsChanged: () => void
}) {
  const [nodes, setNodes] = useState<ProxyNode[]>([])
  const [loadingNodes, setLoadingNodes] = useState(true)
  const [drafts, setDrafts] = useState<RelayGroupDraft[]>([])
  const [expandedKey, setExpandedKey] = useState<string | null>(null)
  const [editingNameKey, setEditingNameKey] = useState<string | null>(null)
  const didAutoExpandRef = useRef(false)

  // Action states per group
  const [savingKey, setSavingKey] = useState<string | null>(null)
  const [probingKey, setProbingKey] = useState<string | null>(null)
  const [deletingKey, setDeletingKey] = useState<string | null>(null)
  const [errorByKey, setErrorByKey] = useState<Record<string, string>>({})
  const [noticeByKey, setNoticeByKey] = useState<Record<string, string>>({})
  const [healthByKey, setHealthByKey] = useState<Record<string, ChainHealth>>({})

  const loadCandidates = useCallback(async () => {
    setLoadingNodes(true)
    try {
      const data = await listNodes({
        limit: 500,
        sort: "latency",
        dir: "asc",
      })
      setNodes((data.nodes ?? []).filter((n) => n.enabled))
    } catch {
      setNodes([])
    } finally {
      setLoadingNodes(false)
    }
  }, [])

  useEffect(() => {
    queueMicrotask(() => void loadCandidates())
  }, [loadCandidates])

  // Sync saved 2-hop ID-based chains into drafts without clobbering unsaved local edits.
  useEffect(() => {
    queueMicrotask(() => {
      setDrafts((prev) => {
        const parsed = chains
          .map(chainToGroupDraft)
          .filter((item): item is RelayGroupDraft => item !== null)
        const prevByKey = new Map(prev.map((d) => [d.localKey, d]))
        const merged: RelayGroupDraft[] = parsed.map((serverDraft) => {
          const existing = prevByKey.get(serverDraft.localKey)
          if (existing && existing.dirty) return existing
          return serverDraft
        })
        const unsavedLocal = prev.filter((d) => !d.chainId)
        const next = [...merged, ...unsavedLocal]
        return next
      })
    })
  }, [chains])

  // Auto-expand the first group only once when groups first become available.
  useEffect(() => {
    if (didAutoExpandRef.current) return
    if (drafts.length === 0) return
    didAutoExpandRef.current = true
    queueMicrotask(() => setExpandedKey((current) => current ?? drafts[0].localKey))
  }, [drafts])

  const { relaySortedNodes, landingSortedNodes, relayTaggedCount, landingTaggedCount } =
    useMemo(() => {
      const relays = nodes.filter((n) => hasTag(n, "role:relay"))
      const nonRelays = nodes.filter((n) => !hasTag(n, "role:relay"))
      const landings = nodes.filter((n) => hasTag(n, "role:landing"))
      const nonLandings = nodes.filter((n) => !hasTag(n, "role:landing"))
      return {
        relaySortedNodes: [...relays, ...nonRelays],
        landingSortedNodes: [...landings, ...nonLandings],
        relayTaggedCount: relays.length,
        landingTaggedCount: landings.length,
      }
    }, [nodes])

  const patchDraft = (
    localKey: string,
    updater: (draft: RelayGroupDraft) => RelayGroupDraft,
  ) => {
    setDrafts((prev) =>
      prev.map((d) => (d.localKey === localKey ? updater(d) : d)),
    )
    setErrorByKey((prev) => {
      if (!prev[localKey]) return prev
      const next = { ...prev }
      delete next[localKey]
      return next
    })
    setNoticeByKey((prev) => {
      if (!prev[localKey]) return prev
      const next = { ...prev }
      delete next[localKey]
      return next
    })
  }

  const handleAddGroup = () => {
    const newKey = `draft-${Date.now()}`
    const index = drafts.length + 1
    setDrafts((prev) => [
      ...prev,
      {
        localKey: newKey,
        name: t("Relay Group {index}", { index }),
        enabled: true,
        relayIds: [],
        landingIds: [],
        dirty: true,
      },
    ])
    setExpandedKey(newKey)
    setEditingNameKey(newKey)
  }

  const handleToggleNodeInSide = (
    localKey: string,
    side: "relay" | "landing",
    nodeId: string,
    checked: boolean,
  ) => {
    patchDraft(localKey, (d) => {
      if (side === "relay") {
        const nextRelay = checked
          ? Array.from(new Set([...d.relayIds, nodeId]))
          : d.relayIds.filter((id) => id !== nodeId)
        // Remove from landing if selected as relay to prevent loop
        const nextLanding = checked
          ? d.landingIds.filter((id) => id !== nodeId)
          : d.landingIds
        return { ...d, relayIds: nextRelay, landingIds: nextLanding, dirty: true }
      }
      const nextLanding = checked
        ? Array.from(new Set([...d.landingIds, nodeId]))
        : d.landingIds.filter((id) => id !== nodeId)
      return { ...d, landingIds: nextLanding, dirty: true }
    })
  }

  const handleSelectManyInSide = (
    localKey: string,
    side: "relay" | "landing",
    nodeIds: string[],
  ) => {
    if (nodeIds.length === 0) return
    patchDraft(localKey, (d) => {
      if (side === "relay") {
        const relayIds = Array.from(new Set([...d.relayIds, ...nodeIds]))
        const relaySet = new Set(relayIds)
        return {
          ...d,
          relayIds,
          landingIds: d.landingIds.filter((id) => !relaySet.has(id)),
          dirty: true,
        }
      }
      return {
        ...d,
        landingIds: Array.from(new Set([...d.landingIds, ...nodeIds])),
        dirty: true,
      }
    })
  }

  const handlePickFastestRelays = (localKey: string, count: number) => {
    patchDraft(localKey, (d) => {
      const landingSet = new Set(d.landingIds)
      const candidates = relaySortedNodes.filter((n) => !landingSet.has(n.id))
      // Prefer measured low-latency nodes first, then fallback to top candidates
      const measured = candidates
        .filter((n) => typeof n.latencyMs === "number" && n.latencyMs > 0)
        .sort((a, b) => (a.latencyMs ?? 99999) - (b.latencyMs ?? 99999))
      const unmeasured = candidates.filter(
        (n) => !(typeof n.latencyMs === "number" && n.latencyMs > 0),
      )
      const picked = [...measured, ...unmeasured]
        .slice(0, count)
        .map((n) => n.id)
      return { ...d, relayIds: picked, dirty: true }
    })
  }

  const handlePickRelayByTag = (localKey: string, tagKey: string) => {
    const draft = drafts.find((item) => item.localKey === localKey)
    if (!draft) return
    const landingSet = new Set(draft.landingIds)
    const picked = relaySortedNodes
      .filter((n) => !landingSet.has(n.id) && hasTag(n, tagKey))
      .map((n) => n.id)
    if (picked.length === 0) {
      setErrorByKey((prev) => ({
        ...prev,
        [localKey]: t("No available relay node with tag {tag}. Apply tag rules first.", { tag: tagKey }),
      }))
      setNoticeByKey((prev) => {
        if (!(localKey in prev)) return prev
        const next = { ...prev }
        delete next[localKey]
        return next
      })
      return
    }
    patchDraft(localKey, (d) => ({ ...d, relayIds: picked, dirty: true }))
    setNoticeByKey((prev) => ({
      ...prev,
      [localKey]: t("Selected {count} relay nodes by tag {tag}.", { count: picked.length, tag: tagKey }),
    }))
  }

  const handlePickLandingByTag = (localKey: string, tag: string) => {
    const draft = drafts.find((item) => item.localKey === localKey)
    if (!draft) return
    const relaySet = new Set(draft.relayIds)
    const picked = landingSortedNodes
      .filter((n) => !relaySet.has(n.id) && hasTag(n, tag))
      .map((n) => n.id)
    if (picked.length === 0) {
      setErrorByKey((prev) => ({
        ...prev,
        [localKey]: t("No available landing node with tag {tag}. Apply tag rules first.", { tag }),
      }))
      setNoticeByKey((prev) => {
        if (!(localKey in prev)) return prev
        const next = { ...prev }
        delete next[localKey]
        return next
      })
      return
    }
    patchDraft(localKey, (d) => ({ ...d, landingIds: picked, dirty: true }))
    setNoticeByKey((prev) => ({
      ...prev,
      [localKey]: t("Selected {count} landing nodes by tag {tag}.", { count: picked.length, tag }),
    }))
  }

  const handleSaveGroup = async (
    draft: RelayGroupDraft,
    autoProbe = false,
  ): Promise<Chain | null> => {
    const trimmedName = draft.name.trim()
    if (!trimmedName) {
      setErrorByKey((prev) => ({
        ...prev,
        [draft.localKey]: t("Please enter a name for this relay group."),
      }))
      return null
    }
    if (draft.relayIds.length === 0) {
      setErrorByKey((prev) => ({
        ...prev,
        [draft.localKey]: t("Select at least one relay entry node."),
      }))
      return null
    }
    if (draft.landingIds.length === 0) {
      setErrorByKey((prev) => ({
        ...prev,
        [draft.localKey]: t("Select at least one landing exit node."),
      }))
      return null
    }

    setSavingKey(draft.localKey)
    setErrorByKey((prev) => {
      const next = { ...prev }
      delete next[draft.localKey]
      return next
    })

    const hops = [
      { expression: buildIdExpression(draft.relayIds) },
      { expression: buildIdExpression(draft.landingIds) },
    ]
    try {
      let saved: Chain
      if (draft.chainId) {
        saved = await updateChain(draft.chainId, {
          name: trimmedName,
          enabled: draft.enabled,
          hops,
        })
      } else {
        saved = await createChain({
          name: trimmedName,
          enabled: draft.enabled,
          hops,
        })
      }
      const nextKey = `chain-${saved.id}`
      setDrafts((prev) =>
        prev.map((d) =>
          d.localKey === draft.localKey
            ? {
                ...d,
                localKey: nextKey,
                chainId: saved.id,
                name: saved.name,
                enabled: saved.enabled,
                dirty: false,
              }
            : d,
        ),
      )
      setExpandedKey((curr) => (curr === draft.localKey ? nextKey : curr))
      setNoticeByKey((prev) => ({
        ...prev,
        [nextKey]: t("Relay group saved."),
      }))
      onChainsChanged()

      if (autoProbe) {
        void handleProbeChain(nextKey, saved.id)
      }
      return saved
    } catch (err) {
      setErrorByKey((prev) => ({
        ...prev,
        [draft.localKey]:
          err instanceof Error ? err.message : t("Failed to save relay group"),
      }))
      return null
    } finally {
      setSavingKey(null)
    }
  }

  const handleProbeChain = async (localKey: string, chainId: string) => {
    setProbingKey(localKey)
    try {
      try {
        await runChainProbe(chainId)
      } catch {
        // Probe worker may be offline; still load latest health snapshot.
      }
      let latestHealth: ChainHealth | null = null
      for (let attempt = 0; attempt < 3; attempt++) {
        try {
          latestHealth = await getChainHealth(chainId)
          const st = latestHealth.activeProbe?.status
          if (st && st !== "pending" && st !== "running") break
        } catch {
          break
        }
        await new Promise((resolve) => window.setTimeout(resolve, 900))
      }
      if (latestHealth) {
        setHealthByKey((prev) => ({ ...prev, [localKey]: latestHealth! }))
      }
    } finally {
      setProbingKey(null)
    }
  }

  const handleToggleEnabledQuick = async (draft: RelayGroupDraft, nextEnabled: boolean) => {
    patchDraft(draft.localKey, (d) => ({ ...d, enabled: nextEnabled, dirty: !d.chainId || d.dirty }))
    if (draft.chainId && !draft.dirty) {
      try {
        await updateChain(draft.chainId, { enabled: nextEnabled })
        onChainsChanged()
      } catch {
        patchDraft(draft.localKey, (d) => ({ ...d, enabled: !nextEnabled }))
      }
    }
  }

  const handleDeleteGroup = async (draft: RelayGroupDraft) => {
    if (!draft.chainId) {
      setDrafts((prev) => prev.filter((d) => d.localKey !== draft.localKey))
      return
    }
    setDeletingKey(draft.localKey)
    try {
      await deleteChain(draft.chainId)
      setDrafts((prev) => prev.filter((d) => d.localKey !== draft.localKey))
      onChainsChanged()
    } catch (err) {
      setErrorByKey((prev) => ({
        ...prev,
        [draft.localKey]:
          err instanceof Error ? err.message : t("Failed to delete chain"),
      }))
    } finally {
      setDeletingKey(null)
    }
  }

  return (
    <section className="space-y-3 rounded-lg border border-hairline bg-surface p-4 shadow-none">
      {/* Top Header */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="space-y-0.5">
          <div className="flex items-center gap-2">
            <Link2 className="size-4 text-primary" aria-hidden="true" />
            <h2 className="text-base font-semibold text-foreground">
              {t("Relay proxy groups")}
            </h2>
            <Badge variant="outline" className="border-primary/40 bg-primary/10 text-primary">
              {t("{count} groups", { count: drafts.length })}
            </Badge>
          </div>
          <p className="text-xs text-muted-foreground">
            {t(
              "Group multiple fast nodes into a relay entry group and pair them with one or multiple landing exit nodes. Saved groups automatically render as native dialer-proxy / detour / underlying-proxy in Subscriptions.",
            )}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-1.5 text-xs">
          <Badge variant="outline" className="badge-info">
            {t("Relay tagged: {count}", { count: relayTaggedCount })}
          </Badge>
          <Badge variant="outline" className="badge-success">
            {t("Landing tagged: {count}", { count: landingTaggedCount })}
          </Badge>
          <Button
            type="button"
            variant="ghost"
            size="xs"
            onClick={() => void loadCandidates()}
            disabled={loadingNodes}
            aria-label={t("Refresh")}
          >
            <RefreshCw
              className={cn("size-3.5", loadingNodes && "animate-spin")}
              aria-hidden="true"
            />
          </Button>
        </div>
      </div>

      {/* Stacked Expandable Relay Group Cards */}
      <div className="space-y-3">
        {drafts.length === 0 ? (
          <div className="rounded-lg border border-hairline bg-sunken/40 px-4 py-6 text-center text-sm text-muted-foreground">
            {t('No relay groups yet. Click "Add relay group" below to create one.')}
          </div>
        ) : null}
        {drafts.map((draft) => {
          const isOpen = expandedKey === draft.localKey
          const isEditingName = editingNameKey === draft.localKey

          const health = healthByKey[draft.localKey]
          const isSaving = savingKey === draft.localKey
          const isProbing = probingKey === draft.localKey
          const isDeleting = deletingKey === draft.localKey
          const errMsg = errorByKey[draft.localKey]
          const okMsg = noticeByKey[draft.localKey]

          return (
            <div
              key={draft.localKey}
              className={cn(
                "overflow-hidden rounded-xl border transition-colors",
                draft.enabled
                  ? "border-border bg-background/70"
                  : "border-border/60 bg-muted/25 opacity-80",
              )}
            >
              {/* Group Card Header */}
              <div
                className="flex cursor-pointer select-none flex-wrap items-center justify-between gap-2 px-3.5 py-2.5 transition-colors hover:bg-muted/30"
                onClick={() => setExpandedKey(isOpen ? null : draft.localKey)}
              >
                <div className="flex min-w-0 flex-1 items-center gap-2">
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation()
                      setExpandedKey(isOpen ? null : draft.localKey)
                    }}
                    className="grid size-6 shrink-0 place-items-center rounded text-muted-foreground hover:bg-muted hover:text-foreground"
                    aria-label={isOpen ? t("Collapse") : t("Expand")}
                    aria-expanded={isOpen}
                  >
                    {isOpen ? (
                      <ChevronDown className="size-4" />
                    ) : (
                      <ChevronRight className="size-4" />
                    )}
                  </button>

                  {isEditingName ? (
                    <div className="flex min-w-0 flex-1 items-center gap-1.5 sm:max-w-xs">
                      <Input
                        value={draft.name}
                        onChange={(e) =>
                          patchDraft(draft.localKey, (d) => ({
                            ...d,
                            name: e.target.value,
                            dirty: true,
                          }))
                        }
                        onBlur={() => setEditingNameKey(null)}
                        onClick={(e) => e.stopPropagation()}
                        onKeyDown={(e) => {
                          e.stopPropagation()
                          if (e.key === "Enter") setEditingNameKey(null)
                        }}
                        placeholder={t("e.g. HK Relay Group")}
                        className="h-7 text-sm font-medium"
                        autoFocus
                      />
                    </div>
                  ) : (
                    <span className="truncate text-left text-sm font-semibold text-foreground">
                      {draft.name || t("Unnamed relay group")}
                    </span>
                  )}

                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation()
                      setEditingNameKey(isEditingName ? null : draft.localKey)
                    }}
                    className="grid size-6 shrink-0 place-items-center rounded text-muted-foreground hover:bg-muted hover:text-foreground"
                    title={t("Rename relay group")}
                    aria-label={t("Rename relay group")}
                  >
                    <Pencil className="size-3.5" />
                  </button>

                  {draft.dirty ? (
                    <Badge variant="outline" className="badge-warning text-[10px]">
                      {draft.chainId ? t("Unsaved changes") : t("Draft")}
                    </Badge>
                  ) : null}
                </div>

                {/* Right controls: X 中转 -> Y 落地, enabled toggle, probe, save, delete */}
                <div className="flex flex-wrap items-center gap-2">
                  <div className="inline-flex items-center gap-1.5 text-xs font-medium tabular-nums">
                    <span className="text-primary">
                      {t("{count} relay", { count: draft.relayIds.length })}
                    </span>
                    <ArrowRight className="size-3 text-muted-foreground" aria-hidden="true" />
                    <span className="text-status-success">
                      {t("{count} landing", { count: draft.landingIds.length })}
                    </span>
                  </div>

                  {health?.activeProbe ? (
                    <Badge variant="outline" className="font-mono text-[11px]">
                      {health.activeProbe.status}
                      {typeof health.activeProbe.latencyMs === "number"
                        ? ` · ${health.activeProbe.latencyMs}ms`
                        : ""}
                    </Badge>
                  ) : null}

                  {/* Toggle switch */}
                  <button
                    type="button"
                    role="switch"
                    aria-checked={draft.enabled}
                    aria-label={t("Toggle relay group enabled")}
                    onClick={(e) => {
                      e.stopPropagation()
                      void handleToggleEnabledQuick(draft, !draft.enabled)
                    }}
                    className={cn(
                      "relative inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full transition-colors",
                      draft.enabled ? "bg-primary" : "bg-muted-foreground/30",
                    )}
                  >
                    <span
                      className={cn(
                        "inline-block size-3.5 rounded-full bg-white shadow transition-transform",
                        draft.enabled ? "translate-x-4.5" : "translate-x-1",
                      )}
                    />
                  </button>

                  <Button
                    type="button"
                    size="xs"
                    variant={draft.dirty ? "default" : "outline"}
                    disabled={isSaving}
                    onClick={(e) => {
                      e.stopPropagation()
                      void handleSaveGroup(draft, false)
                    }}
                    className="gap-1"
                  >
                    {isSaving ? (
                      <Loader2 className="size-3 animate-spin" />
                    ) : (
                      <Save className="size-3" />
                    )}
                    {t("Save")}
                  </Button>

                  <Button
                    type="button"
                    size="xs"
                    variant="outline"
                    disabled={isSaving || isProbing}
                    onClick={(e) => {
                      e.stopPropagation()
                      if (draft.dirty || !draft.chainId) {
                        void handleSaveGroup(draft, true)
                      } else {
                        void handleProbeChain(draft.localKey, draft.chainId)
                      }
                    }}
                    className="gap-1"
                  >
                    {isProbing ? (
                      <Loader2 className="size-3 animate-spin" />
                    ) : (
                      <Play className="size-3" />
                    )}
                    一键测端到端延迟
                  </Button>

                  <Button
                    type="button"
                    size="icon-xs"
                    variant="ghost"
                    disabled={isDeleting}
                    onClick={(e) => {
                      e.stopPropagation()
                      void handleDeleteGroup(draft)
                    }}
                    className="text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                    aria-label={t("Delete relay group")}
                    title={t("Delete relay group")}
                  >
                    {isDeleting ? (
                      <Loader2 className="size-3.5 animate-spin" />
                    ) : (
                      <Trash2 className="size-3.5" />
                    )}
                  </Button>
                </div>
              </div>

              {errMsg ? (
                <div
                  role="alert"
                  className="flex items-center gap-1.5 border-t border-destructive/30 bg-destructive/5 px-4 py-2 text-xs text-destructive"
                >
                  <ShieldAlert className="size-3.5 shrink-0" />
                  <span>{errMsg}</span>
                </div>
              ) : null}
              {okMsg ? (
                <div
                  role="status"
                  className="flex items-center justify-between gap-2 border-t border-status-success/30 bg-status-success/5 px-4 py-2 text-xs text-status-success"
                >
                  <span className="flex items-center gap-1.5">
                    <Check className="size-3.5 shrink-0" />
                    {okMsg}
                  </span>
                  <a href="#shares" className="underline underline-offset-2">
                    {t("Attach in Subscriptions")}
                  </a>
                </div>
              ) : null}

              {/* Expanded Body: Dual-Column Relay Entry & Landing Exit Pickers */}
              {isOpen ? (
                <div className="grid grid-cols-1 gap-4 border-t border-border/80 bg-muted/15 p-3.5 lg:grid-cols-2">
                  <RelayNodePickerPane
                    side="relay"
                    title={t("Relay nodes (traffic entry)")}
                    subtitle={t("Multi-select fast nodes to form an auto-tested relay entry group")}
                    nodes={relaySortedNodes}
                    loading={loadingNodes}
                    selectedIds={draft.relayIds}
                    searchPlaceholder={t("Search relay nodes…")}
                    onlyTaggedLabel={t("Relay tagged only")}
                    roleTagKey="role:relay"
                    roleBadgeLabel={t("Relay capable")}
                    onToggleNode={(nodeId, checked) =>
                      handleToggleNodeInSide(draft.localKey, "relay", nodeId, checked)
                    }
                    onSelectMany={(nodeIds) =>
                      handleSelectManyInSide(draft.localKey, "relay", nodeIds)
                    }
                    onClear={() =>
                      patchDraft(draft.localKey, (d) => ({
                        ...d,
                        relayIds: [],
                        dirty: true,
                      }))
                    }
                    onPickFastest={(count) => handlePickFastestRelays(draft.localKey, count)}
                    onPickByTag={(tag) => handlePickRelayByTag(draft.localKey, tag)}
                    tagPresets={[
                      {
                        tag: "line:fast",
                        label: t("Low latency tag"),
                        title: t("Select relay nodes tagged {tag}", { tag: "line:fast" }),
                      },
                      {
                        tag: "line:iplc",
                        label: t("Dedicated line tag"),
                        title: t("Select relay nodes tagged {tag}", { tag: "line:iplc" }),
                      },
                      {
                        tag: "role:relay",
                        label: t("Relay tag"),
                        title: t("Select relay nodes tagged {tag}", { tag: "role:relay" }),
                      },
                    ]}
                  />
                  <RelayNodePickerPane
                    side="landing"
                    title={t("Landing nodes (traffic exit)")}
                    subtitle={t("Select one single landing node or multiple landing nodes")}
                    nodes={landingSortedNodes}
                    loading={loadingNodes}
                    selectedIds={draft.landingIds}
                    disabledIds={draft.relayIds}
                    disabledReason={t("Used as relay")}
                    searchPlaceholder={t("Search landing nodes…")}
                    onlyTaggedLabel={t("Landing tagged only")}
                    roleTagKey="role:landing"
                    roleBadgeLabel={t("Landing capable")}
                    onToggleNode={(nodeId, checked) =>
                      handleToggleNodeInSide(draft.localKey, "landing", nodeId, checked)
                    }
                    onSelectMany={(nodeIds) =>
                      handleSelectManyInSide(draft.localKey, "landing", nodeIds)
                    }
                    onClear={() =>
                      patchDraft(draft.localKey, (d) => ({
                        ...d,
                        landingIds: [],
                        dirty: true,
                      }))
                    }
                    onPickByTag={(tag) => handlePickLandingByTag(draft.localKey, tag)}
                    tagPresets={[
                      {
                        tag: "role:landing",
                        label: t("Landing tag"),
                        title: t("Select landing nodes tagged {tag}", { tag: "role:landing" }),
                      },
                      {
                        tag: "cap:ai",
                        label: t("AI unlock"),
                        title: t("Select landing nodes tagged {tag}", { tag: "cap:ai" }),
                      },
                      {
                        tag: "cap:streaming",
                        label: t("Streaming"),
                        title: t("Select landing nodes tagged {tag}", { tag: "cap:streaming" }),
                      },
                      {
                        tag: "iptype:residential",
                        label: t("Residential IP"),
                        title: t("Select landing nodes tagged {tag}", { tag: "iptype:residential" }),
                      },
                    ]}
                  />
                </div>
              ) : null}
            </div>
          )
        })}
      </div>

      {/* Bottom full-width dashed "+ 添加中转组" button */}
      <button
        type="button"
        onClick={handleAddGroup}
        className="flex w-full items-center justify-center gap-1.5 rounded-lg border border-hairline bg-sunken/40 py-2.5 text-xs font-medium text-muted-foreground t-color hover:border-line-strong hover:bg-hover/40 hover:text-fg"
      >
        <Plus className="size-4" aria-hidden="true" />
        <span>{t("Add relay group")}</span>
      </button>
    </section>
  )
}
