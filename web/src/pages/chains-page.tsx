import {
  useCallback,
  useEffect,
  useMemo,
  useState,
  type FormEvent,
} from "react"
import {
  AlertTriangle,
  Check,
  ChevronRight,
  Copy,
  Eye,
  GitBranch,
  HeartPulse,
  Layers,
  Loader2,
  Pencil,
  Play,
  Plus,
  Power,
  RefreshCw,
  Route,
  Search,
  Trash2,
} from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card"
import { Field } from "@/components/ui/field"
import { IconTooltip } from "@/components/ui/icon-tooltip"
import { QueryExpressionField } from "@/components/query-expression-field"
import { RelayLandingPairBuilder } from "@/components/relay-landing-pair-builder"
import { PageHeader } from "@/components/ui/page-header"
import { StatCard } from "@/components/ui/stat-card"
import { Checkbox } from "@/components/ui/checkbox"
import { ConfirmDialog, type ConfirmRequest } from "@/components/ui/confirm-dialog"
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
import { copyToClipboard } from "@/lib/clipboard"
import { buildHash, choiceParam, textParam, useUrlState } from "@/lib/use-url-state"
import { cn } from "@/lib/utils"
import {
  createChain,
  deleteChain,
  getChainHealth,
  listChains,
  previewChain,
  runChainProbe,
  updateChain,
  type Chain,
  type ChainHealth,
  type ChainHealthStatus,
  type ChainPreview,
  type ChainProbe,
  type ChainRole,
  type TrustClass,
} from "@/lib/api"
import { readCacheStale } from "@/lib/api/cache"
import { useProgressiveCount } from "@/lib/use-progressive-count"
import { formatDateTime } from "@/lib/format"
import { t } from "@/lib/i18n"

const MIN_HOPS = 2
const MAX_HOPS = 8

const CHAIN_STATUS_FILTERS = ["all", "enabled", "disabled"] as const
type ChainStatusFilter = (typeof CHAIN_STATUS_FILTERS)[number]

const ROLE_LABELS: Record<ChainRole, string> = {
  entry: "Entry",
  relay: "Relay",
  exit: "Exit",
}

function roleFor(index: number, total: number): ChainRole {
  if (index === 0) return "entry"
  if (index === total - 1) return "exit"
  return "relay"
}

function roleLabel(role: ChainRole | string) {
  return t(ROLE_LABELS[role as ChainRole] ?? role)
}

function roleClass(role: ChainRole | string) {
  if (role === "entry") {
    return "badge-info"
  }
  if (role === "relay") {
    return "badge-accent"
  }
  if (role === "exit") {
    return "badge-success"
  }
  return "border-border text-muted-foreground"
}

function trustClassNames(value: TrustClass) {
  if (value === "T0" || value === "T1") {
    return "badge-success"
  }
  if (value === "T2") {
    return "badge-warning"
  }
  return "badge-danger"
}

function orderedHops<T extends { position: number }>(hops: T[]) {
  return [...hops].sort((a, b) => a.position - b.position)
}

// Flag previews that embed per-user credentials so the YAML is treated as a secret.
function containsCredentials(yaml: string) {
  return /^\s*(?:-\s*)?(?:username|password|uuid|auth|auth-str|token|psk|secret|private-key|obfs-password)\s*:/im.test(
    yaml,
  )
}

export function ChainsPage() {
  // Paint the previous payload first, then revalidate, so returning to the page
  // never shows an empty table while the list is in flight.
  const [chains, setChains] = useState<Chain[]>(
    () => readCacheStale<{ chains: Chain[] }>("/api/v1/chains")?.chains ?? [],
  )
  const [loading, setLoading] = useState(
    () => readCacheStale<{ chains: Chain[] }>("/api/v1/chains") === undefined,
  )
  const [error, setError] = useState<string | null>(null)
  const [actionError, setActionError] = useState<string | null>(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [editingChain, setEditingChain] = useState<Chain | null>(null)
  const [healthTarget, setHealthTarget] = useState<Chain | null>(null)
  const [deletingId, setDeletingId] = useState<string | null>(null)
  const [togglingId, setTogglingId] = useState<string | null>(null)
  const [confirmRequest, setConfirmRequest] = useState<ConfirmRequest | null>(null)
  const [urlState, setUrlState] = useUrlState(
    "chains",
    {
      q: textParam(),
      status: choiceParam(CHAIN_STATUS_FILTERS, "all"),
      chain: textParam(),
      new: textParam(),
    },
  )

  useEffect(() => {
    if (urlState.new !== "1") return
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setEditingChain(null)
      setCreateOpen(true)
      setUrlState({ new: "" })
    })
    return () => {
      active = false
    }
  }, [urlState.new, setUrlState])
  const previewTarget = urlState.chain
    ? (chains.find((chain) => chain.id === urlState.chain) ?? null)
    : null

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const data = await listChains()
      setChains(data.chains ?? [])
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to load chains"))
      setChains([])
    } finally {
      setLoading(false)
    }
  }, [])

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

  const stats = useMemo(() => {
    const enabled = chains.filter((chain) => chain.enabled).length
    const hops = chains.reduce((total, chain) => total + chain.hops.length, 0)
    return {
      total: chains.length,
      enabled,
      hops,
      average: chains.length ? hops / chains.length : 0,
    }
  }, [chains])

  const filteredChains = useMemo(() => {
    const needle = urlState.q.trim().toLocaleLowerCase()
    return chains.filter((chain) => {
      if (urlState.status === "enabled" && !chain.enabled) return false
      if (urlState.status === "disabled" && chain.enabled) return false
      if (needle) {
        const haystack = [
          chain.name,
          ...chain.hops.map((hop) => hop.expression),
        ]
          .join(" ")
          .toLocaleLowerCase()
        if (!haystack.includes(needle)) return false
      }
      return true
    })
  }, [chains, urlState])

  const visibleChainCount = useProgressiveCount(filteredChains.length)

  const hasChainFilters =
    urlState.q.trim() !== "" || urlState.status !== "all"

  const clearChainFilters = () => {
    setUrlState({ q: "", status: "all" })
  }

  const handleSaved = () => {
    setCreateOpen(false)
    setEditingChain(null)
    void load()
  }

  const handleToggleEnabled = async (chain: Chain) => {
    setTogglingId(chain.id)
    setActionError(null)
    try {
      const updated = await updateChain(chain.id, { enabled: !chain.enabled })
      setChains((current) => current.map((item) => (item.id === updated.id ? updated : item)))
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to update chain"))
    } finally {
      setTogglingId(null)
    }
  }

  const handleDelete = (chain: Chain) => {
    setConfirmRequest({
      title: t('Delete "{name}"?', { name: chain.name }),
      description:
        t("If a gateway uses this chain, its routed traffic stops resolving until you assign another target. Hops and runtime bindings are removed."),
      confirmLabel: t("Delete chain"),
      action: () => void performDelete(chain),
    })
  }

  const performDelete = async (chain: Chain) => {
    setDeletingId(chain.id)
    setActionError(null)
    try {
      await deleteChain(chain.id)
      setChains((current) => current.filter((item) => item.id !== chain.id))
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to delete chain"))
    } finally {
      setDeletingId(null)
    }
  }

  const headerDescription = t(
    "Ordered 2–8 hop routes that pass traffic through entry, relay and exit proxies before egressing through the gateway.",
  )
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
      <Button size="sm" onClick={() => setCreateOpen(true)}>
        <Plus className="size-4" />{t("New chain")}</Button>
    </>
  )

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("Chains")}
        description={headerDescription}
        actions={headerActions}
      />

      <RelayLandingPairBuilder
        chains={chains}
        onChainsChanged={() => {
          void load()
        }}
      />

      {stats.total > 0 ? (
        <div className="grid grid-cols-2 gap-3 xl:grid-cols-4">
          <StatCard icon={GitBranch} label={t("Chains")} value={stats.total} />
          <StatCard icon={Power} label={t("Enabled")} value={stats.enabled} />
          <StatCard
            icon={Layers}
            label={t("Hops total")}
            value={stats.hops}
            hint={t("Sum of every configured hop across all chains.")}
          />
          <StatCard
            icon={Route}
            label={t("Average hops")}
            value={stats.average.toFixed(1)}
            hint={t("Mean hop count over all chains; each chain must have 2–8 hops.")}
          />
        </div>
      ) : null}

      {chains.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-card px-3 py-2">
          <div className="relative min-w-48 flex-1 sm:max-w-xs">
            <Search
              className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground"
              aria-hidden="true"
            />
            <Input
              value={urlState.q}
              onChange={(event) => setUrlState({ q: event.target.value })}
              placeholder={t("Search chains…")}
              aria-label={t("Search chains")}
              className="pl-9"
            />
          </div>
          <Select
            value={urlState.status}
            onValueChange={(value) =>
              setUrlState({ status: value as ChainStatusFilter })
            }
          >
            <SelectTrigger className="w-40" aria-label={t("Filter by status")}>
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
              shown: filteredChains.length,
              total: chains.length,
            })}
          </span>
          {hasChainFilters ? (
            <Button variant="ghost" size="sm" onClick={clearChainFilters}>
              {t("Clear filters")}
            </Button>
          ) : null}
        </div>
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
                <p className="font-medium">{t("Could not load chains")}</p>
                <p className="text-sm text-muted-foreground">{error}</p>
              </div>
            </div>
            <Button variant="outline" onClick={() => void load()}>{t("Retry")}</Button>
          </CardContent>
        </Card>
      ) : null}

      {loading ? (
        <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3" aria-busy="true">
          <span role="status" className="sr-only">
            Loading chains
          </span>
          {Array.from({ length: 3 }).map((_, index) => (
            <Card key={index}>
              <CardHeader className="space-y-3">
                <Skeleton className="h-5 w-36" />
                <Skeleton className="h-4 w-24" />
              </CardHeader>
              <CardContent className="space-y-3">
                <Skeleton className="h-10 w-full" />
                <Skeleton className="h-10 w-full" />
                <Skeleton className="h-4 w-2/3" />
              </CardContent>
            </Card>
          ))}
        </div>
      ) : chains.length === 0 && !error ? (
        <div className="rounded-lg border border-hairline bg-sunken/40 px-6 py-10 text-center">
          <p className="text-[15px] font-semibold">{t("No chains yet")}</p>
          <p className="mt-1 text-sm text-muted-foreground">
            {t("Use “{action}” at the top right to create the first one.", {
              action: t("New chain"),
            })}
          </p>
        </div>
      ) : filteredChains.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-3 rounded-lg border border-hairline bg-sunken/40 px-6 py-10 text-center">
          <p className="text-sm font-medium">
            {t("No chains match the current filters.")}
          </p>
          {hasChainFilters ? (
            <Button variant="outline" size="sm" onClick={clearChainFilters}>
              {t("Clear filters")}
            </Button>
          ) : null}
        </div>
      ) : (
        <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
          {filteredChains.slice(0, visibleChainCount).map((chain) => (
              <ChainCard
              key={chain.id}
              chain={chain}
              deleting={deletingId === chain.id}
              toggling={togglingId === chain.id}
              onToggle={() => void handleToggleEnabled(chain)}
              onPreview={() => setUrlState({ chain: chain.id })}
              onEdit={() => setEditingChain(chain)}
              onHealth={() => setHealthTarget(chain)}
              onDelete={() => void handleDelete(chain)}
            />
          ))}
        </div>
      )}

      <CreateChainDialog
        key={editingChain?.id ?? "create-chain"}
        open={createOpen || Boolean(editingChain)}
        chain={editingChain}
        onOpenChange={(open) => {
          if (!open) {
            setCreateOpen(false)
            setEditingChain(null)
          }
        }}
        onSaved={handleSaved}
      />
      <ChainPreviewDialog
        chain={previewTarget}
        onClose={() => setUrlState({ chain: "" })}
      />
      <ChainHealthDialog chain={healthTarget} onClose={() => setHealthTarget(null)} />
      <ConfirmDialog
        request={confirmRequest}
        onOpenChange={(open) => {
          if (!open) setConfirmRequest(null)
        }}
      />
    </div>
  )
}

function ChainCard({
  chain,
  deleting,
  toggling,
  onToggle,
  onPreview,
  onEdit,
  onHealth,
  onDelete,
}: {
  chain: Chain
  deleting: boolean
  toggling: boolean
  onToggle: () => void
  onPreview: () => void
  onEdit: () => void
  onHealth: () => void
  onDelete: () => void
}) {
  const hops = orderedHops(chain.hops)
  const entryCount = hops.filter((hop) => hop.role === "entry").length
  const exitCount = hops.filter((hop) => hop.role === "exit").length
  const status = chain.enabled
    ? {
        label: "enabled",
        className:
          "badge-success",
      }
    : {
        label: "disabled",
        className: "border-border text-muted-foreground",
      }

  return (
    <Card className="flex min-w-0 flex-col">
      <CardHeader className="gap-3">
        <div className="flex min-w-0 items-start justify-between gap-3">
          <div className="min-w-0">
            <CardTitle as="h2" className="truncate text-base">{chain.name}</CardTitle>
            <CardDescription className="mt-1 flex min-w-0 items-center gap-1.5 font-mono text-xs">
              <Layers className="size-3.5 shrink-0" />
              <span className="truncate">
                {hops.length} {hops.length === 1 ? "hop" : "hops"} · ordered entry → exit
              </span>
            </CardDescription>
          </div>
          <div className="flex shrink-0 flex-col items-end gap-1.5">
            <Badge variant="outline" className={cn("capitalize", status.className)}>
              {t(status.label)}
            </Badge>
          </div>
        </div>
      </CardHeader>
      <CardContent className="flex flex-1 flex-col gap-4">
        <div>
          <p className="mb-1 text-xs  text-muted-foreground">{t("Hops")}</p>
          {hops.length === 0 ? (
            <p className="rounded-md bg-muted/40 px-2 py-3 text-xs text-muted-foreground">
              {t("No hops configured")}
            </p>
          ) : (
            <div
              role="region"
              tabIndex={0}
              aria-label={t("Hop track for {name}", { name: chain.name })}
              className="overflow-x-auto rounded-md border border-hairline bg-sunken/70 p-2.5 outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              <ol className="flex w-max snap-x snap-mandatory items-center gap-1.5">
                <li className="flex shrink-0 items-center gap-1.5">
                  <span className="inline-flex items-center gap-1.5 rounded-md border border-hairline bg-surface px-2 py-1 text-[11px] font-medium text-muted-foreground">
                    <span className="size-1.5 rounded-full bg-primary" aria-hidden="true" />
                    {t("Gateway")}
                  </span>
                  <span className="h-px w-3 bg-border" aria-hidden="true" />
                  <ChevronRight className="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
                </li>
                {hops.map((hop, index) => (
                  <li
                    key={hop.id || `${chain.id}-${hop.position}`}
                    className="flex snap-start items-center gap-1.5"
                  >
                    {index > 0 ? (
                      <>
                        <span className="h-px w-3 bg-border" aria-hidden="true" />
                        <ChevronRight
                          className="size-3.5 shrink-0 text-muted-foreground"
                          aria-hidden="true"
                        />
                      </>
                    ) : null}
                    <div className="w-40 rounded-md border border-hairline bg-surface p-2 t-color hover:border-line-strong">
                      <div className="flex items-center justify-between gap-2">
                        <span className="inline-flex items-center gap-1 font-mono text-[11px] text-muted-foreground">
                          <span
                            className={cn(
                              "size-1.5 rounded-full",
                              hop.role === "exit"
                                ? "bg-status-success"
                                : hop.role === "entry"
                                  ? "bg-primary"
                                  : "bg-muted-foreground",
                            )}
                            aria-hidden="true"
                          />
                          #{hop.position || index + 1}
                        </span>
                        <Badge
                          variant="outline"
                          className={cn(
                            "shrink-0 font-mono text-[10px]",
                            roleClass(hop.role),
                          )}
                        >
                          {roleLabel(hop.role)}
                        </Badge>
                      </div>
                      <a
                        href={hop.expression ? buildHash("nodes", { q: hop.expression }) : undefined}
                        className="mt-1 block truncate font-mono text-xs text-foreground underline-offset-4 hover:text-primary hover:underline"
                        title={hop.expression || undefined}
                      >
                        {hop.expression || "—"}
                      </a>
                    </div>
                  </li>
                ))}
                <li className="flex shrink-0 items-center gap-1.5">
                  <span className="h-px w-3 bg-border" aria-hidden="true" />
                  <ChevronRight className="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
                  <span className="inline-flex items-center gap-1.5 rounded-md border border-hairline bg-surface px-2 py-1 text-[11px] font-medium badge-success">
                    <span className="size-1.5 rounded-full bg-status-success" aria-hidden="true" />
                    {t("Egress")}
                  </span>
                </li>
              </ol>
            </div>
          )}
        </div>
        <div className="grid grid-cols-2 gap-2 text-xs">
          <div>
            <p className="text-muted-foreground">{t("Entry / exit nodes")}</p>
            <p className="font-medium tabular-nums">{entryCount} / {exitCount}</p>
          </div>
          <div>
            <p className="text-muted-foreground">{t("Updated")}</p>
            <p className="truncate font-medium">{formatDateTime(chain.updatedAt)}</p>
          </div>
        </div>
        <p className="text-xs text-muted-foreground">{t("Trust class is resolved from live nodes in preview, not stored on the chain.")}</p>
        <div className="mt-auto flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" onClick={onPreview}>
            <Eye className="size-4" />{t("Preview")}</Button>
          <Button variant="outline" size="sm" onClick={onEdit}>
            <Pencil className="size-4" />{t("Edit")}
          </Button>
          <Button
            variant="outline"
            size="sm"
            onClick={onToggle}
            disabled={toggling || deleting}
            aria-busy={toggling}
          >
            {toggling ? <Loader2 className="size-4 animate-spin" /> : <Power className="size-4" />}
            {chain.enabled ? t("Disable") : t("Enable")}
          </Button>
          <Button variant="outline" size="sm" onClick={onHealth}>
            <HeartPulse className="size-4" />
            {t("Health")}
          </Button>
          <Button
            variant="destructive"
            size="sm"
            onClick={onDelete}
            disabled={deleting}
            aria-busy={deleting}
            className="ml-auto"
          >
            {deleting ? <Loader2 className="size-4 animate-spin" /> : <Trash2 className="size-4" />}
            {t("Delete")}
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}

function CreateChainDialog({
  open,
  chain,
  onOpenChange,
  onSaved,
}: {
  open: boolean
  chain?: Chain | null
  onOpenChange: (open: boolean) => void
  onSaved: () => void
}) {
  const initialHops = chain?.hops
    ? [...chain.hops].sort((a, b) => a.position - b.position).map((hop) => hop.expression)
    : ["", ""]
  const [name, setName] = useState(chain?.name ?? "")
  const [enabled, setEnabled] = useState(chain?.enabled ?? true)
  const [hops, setHops] = useState<string[]>(initialHops)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!open) return
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setName(chain?.name ?? "")
      setEnabled(chain?.enabled ?? true)
      setHops(
        chain?.hops
          ? [...chain.hops].sort((a, b) => a.position - b.position).map((hop) => hop.expression)
          : ["", ""],
      )
      setError(null)
    })
    return () => {
      active = false
    }
  }, [open, chain])

  const reset = () => {
    setName("")
    setEnabled(true)
    setHops(["", ""])
    setSaving(false)
    setError(null)
  }

  const handleOpenChange = (next: boolean) => {
    if (!next) reset()
    onOpenChange(next)
  }

  const updateHop = (index: number, value: string) => {
    setHops((current) => current.map((hop, position) => (position === index ? value : hop)))
  }

  const addHop = () => {
    setHops((current) => (current.length >= MAX_HOPS ? current : [...current, ""]))
  }

  const removeHop = (index: number) => {
    setHops((current) =>
      current.length <= MIN_HOPS ? current : current.filter((_, position) => position !== index),
    )
  }

  const trimmed = hops.map((hop) => hop.trim())
  const nameValid = name.trim().length > 0
  const hopCountValid = hops.length >= MIN_HOPS && hops.length <= MAX_HOPS
  const expressionsValid = trimmed.every((hop) => hop.length > 0)
  const canSubmit = nameValid && hopCountValid && expressionsValid

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (!canSubmit) return
    setSaving(true)
    setError(null)

    const payload = {
      name: name.trim(),
      enabled,
      hops: trimmed.map((expression) => ({ expression })),
    }

    try {
      if (chain) {
        await updateChain(chain.id, payload)
      } else {
        await createChain(payload)
      }
      reset()
      onSaved()
    } catch (err) {
      setError(err instanceof Error ? err.message : chain ? t("Failed to update chain") : t("Failed to create chain"))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent>
        <form onSubmit={(event) => void handleSubmit(event)}>
          <DialogHeader>
            <DialogTitle>{chain ? t("Edit chain") : t("New chain")}</DialogTitle>
            <DialogDescription>
              {chain
                ? t("Update the chain name, enabled state or replace all 2–8 hops. Roles are derived automatically from hop order.")
                : t("Add 2–8 hops in traffic order. Roles are derived automatically: the first hop is the entry, the last is the exit, and every hop in between is a relay.")}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-5">
            <Field label={t("Name")} htmlFor="chain-name">
              <Input
                id="chain-name"
                value={name}
                onChange={(event) => setName(event.target.value)}
                placeholder="EU relay chain"
                autoFocus
              />
            </Field>

            <div className="space-y-2">
              <div className="flex items-center justify-between gap-3">
                <div>
                  <p className="text-sm font-medium">{t("Hops")}</p>
                  <p className="text-xs text-muted-foreground">
                    {t("Each expression selects one proxy; all expressions are required.")}
                  </p>
                </div>
                <span className="font-mono text-xs text-muted-foreground">
                  {hops.length} / {MAX_HOPS}
                </span>
              </div>
              <ol className="space-y-2">
                {hops.map((expression, index) => {
                  const role = roleFor(index, hops.length)
                  return (
                    <li key={index} className="rounded-lg border bg-muted/20 p-3">
                      <div className="mb-2 flex items-center justify-between gap-2">
                        <div className="flex min-w-0 items-center gap-2">
                          <span className="flex size-6 shrink-0 items-center justify-center rounded-md bg-background font-mono text-xs text-muted-foreground ring-1 ring-border">
                            {index + 1}
                          </span>
                          <Badge
                            variant="outline"
                            className={cn(
                              "shrink-0 font-mono text-xs",
                              roleClass(role),
                            )}
                          >
                            {roleLabel(role)}
                          </Badge>
                          <span className="truncate text-xs text-muted-foreground">
                            {role === "entry"
                              ? t("first hop")
                              : role === "exit"
                                ? t("last hop")
                                : t("middle hop")}
                          </span>
                        </div>
                        <IconTooltip
                          label={
                            hops.length <= MIN_HOPS
                              ? t("A chain needs at least 2 hops")
                              : t("Remove hop {index}", { index: index + 1 })
                          }
                        >
                          <span className="inline-flex">
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-sm"
                              onClick={() => removeHop(index)}
                              disabled={hops.length <= MIN_HOPS}
                              aria-label={t("Remove hop {index}", { index: index + 1 })}
                            >
                              <Trash2 className="size-4" />
                            </Button>
                          </span>
                        </IconTooltip>
                      </div>
                      <QueryExpressionField
                        id={`chain-hop-${index}`}
                        label={t("Hop {index} expression", { index: index + 1 })}
                        value={expression}
                        onChange={(next) => updateHop(index, next)}
                        compact
                      />
                    </li>
                  )
                })}
              </ol>
              <div className="flex flex-wrap items-center gap-2">
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={addHop}
                  disabled={hops.length >= MAX_HOPS}
                >
                  <Plus className="size-4" />{t("Add hop")}</Button>
                {hops.length >= MAX_HOPS ? (
                  <span className="text-xs text-muted-foreground">{t("8-hop maximum reached.")}</span>
                ) : null}
              </div>
            </div>

            <label className="flex items-center gap-2 text-sm font-medium">
              <Checkbox
                checked={enabled}
                onCheckedChange={(checked) => setEnabled(checked === true)}
              />
              {chain ? t("Enable this chain") : t("Enable this chain after creation")}
            </label>

            {!canSubmit ? (
              <p className="text-xs text-muted-foreground">
                {!nameValid
                  ? t("A chain name is required.")
                  : !hopCountValid
                    ? t("A chain needs between 2 and 8 hops.")
                    : t("Every hop needs a selector expression.")}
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
              ) : (
                <GitBranch className="size-4" />
              )}
              {chain ? t("Save changes") : t("Create chain")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function healthStatusClass(status: ChainHealthStatus) {
  switch (status) {
    case "healthy":
      return "badge-success"
    case "degraded":
      return "badge-warning"
    case "unhealthy":
      return "badge-danger"
    default:
      return "border-border text-muted-foreground"
  }
}

function ChainHealthDialog({ chain, onClose }: { chain: Chain | null; onClose: () => void }) {
  const [health, setHealth] = useState<ChainHealth | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [probeBusy, setProbeBusy] = useState(false)
  const [probeError, setProbeError] = useState<string | null>(null)

  useEffect(() => {
    if (!chain) return
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setLoading(true)
      setError(null)
      setHealth(null)
      setProbeError(null)
      getChainHealth(chain.id)
        .then((data) => {
          if (active) setHealth(data)
        })
        .catch((err: unknown) => {
          if (active) setError(err instanceof Error ? err.message : t("Failed to load chain health"))
        })
        .finally(() => {
          if (active) setLoading(false)
        })
    })
    return () => {
      active = false
    }
  }, [chain])

  const activeProbe = health?.activeProbe
  const probePending = activeProbe?.status === "pending" || activeProbe?.status === "running"

  useEffect(() => {
    if (!chain || !probePending) return
    let active = true
    let inFlight = false
    let timer: number | undefined

    const schedule = () => {
      if (!active) return
      window.clearTimeout(timer)
      timer = window.setTimeout(refresh, 1500)
    }

    const refresh = () => {
      if (!active) return
      if (inFlight || document.hidden) {
        schedule()
        return
      }
      inFlight = true
      getChainHealth(chain.id)
        .then((data) => {
          if (active) setHealth(data)
        })
        .catch((err: unknown) => {
          if (active) setProbeError(err instanceof Error ? err.message : t("Failed to refresh probe"))
        })
        .finally(() => {
          inFlight = false
          schedule()
        })
    }

    const handleVisibility = () => {
      if (document.hidden) return
      window.clearTimeout(timer)
      refresh()
    }

    document.addEventListener("visibilitychange", handleVisibility)
    schedule()

    return () => {
      active = false
      window.clearTimeout(timer)
      document.removeEventListener("visibilitychange", handleVisibility)
    }
  }, [chain, probePending, activeProbe?.id])

  async function handleRunProbe() {
    if (!chain) return
    setProbeBusy(true)
    setProbeError(null)
    try {
      const probe = await runChainProbe(chain.id)
      setHealth((current) => (current ? { ...current, activeProbe: probe } : current))
    } catch (err) {
      setProbeError(err instanceof Error ? err.message : t("Failed to start active probe"))
    } finally {
      setProbeBusy(false)
    }
  }

  return (
    <Dialog open={Boolean(chain)} onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2 truncate">
            <HeartPulse className="size-4 text-status-danger" />
            {t("Health · {name}", { name: chain?.name ?? "" })}
          </DialogTitle>
          <DialogDescription>
            {t("Latest per-hop probe/tier view from the control plane. Run an active probe to start a short-lived Mihomo process and test the chain topology end-to-end.")}
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4 py-4">
          {loading ? (
            <div className="space-y-2" aria-busy="true">
              <span role="status" className="sr-only">
                {t("Loading chain health")}
              </span>
              {Array.from({ length: 4 }).map((_, index) => (
                <Skeleton key={index} className="h-10 w-full" />
              ))}
            </div>
          ) : error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : health ? (
            <>
              <div className="flex flex-wrap items-center gap-2 text-sm">
                <Badge variant="outline" className={healthStatusClass(health.status)}>
                  {t(health.status)}
                </Badge>
                <span className="text-muted-foreground">
                  {t("Chain trust")} <span className="font-mono text-foreground">{health.trustClass}</span>
                </span>
              </div>
              <ActiveProbePanel probe={activeProbe} error={probeError} />
              <div className="overflow-x-auto rounded-lg border">
                <table
                  className="w-full min-w-[680px] text-left text-xs"
                  aria-label={chain ? t("Chain health for {name}", { name: chain.name }) : t("Chain health")}
                >
                  <caption className="sr-only">
                    {t("Hop health for {name}", { name: chain?.name ?? t("this chain") })}
                  </caption>
                  <thead className="bg-muted/50 text-muted-foreground">
                    <tr>
                      <th scope="col" className="px-3 py-2 font-medium">{t("Hop")}</th>
                      <th scope="col" className="px-3 py-2 font-medium">{t("Node")}</th>
                      <th scope="col" className="px-3 py-2 font-medium">{t("Tier / trust")}</th>
                      <th scope="col" className="px-3 py-2 font-medium">{t("Status")}</th>
                      <th scope="col" className="px-3 py-2 font-medium">{t("Last probe")}</th>
                      <th scope="col" className="px-3 py-2 font-medium">{t("Latency")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {health.hops.map((hop) => (
                      <tr key={`${hop.position}-${hop.nodeId}`} className="border-t">
                        <td className="px-3 py-2 font-mono">
                          {hop.position} · {roleLabel(hop.role)}
                        </td>
                        <td className="px-3 py-2">
                          <a
                            href={buildHash("nodes", { node: hop.nodeId })}
                            className="block max-w-52 truncate font-medium text-foreground underline-offset-4 hover:underline"
                            title={hop.nodeName}
                          >
                            {hop.nodeName}
                          </a>
                          <p className="truncate font-mono text-xs text-muted-foreground">
                            {hop.server}:{hop.port}
                          </p>
                        </td>
                        <td className="px-3 py-2">
                          <span className="font-mono">{hop.tier}</span> /{" "}
                          <span className="font-mono">{hop.trustClass}</span>
                        </td>
                        <td className="px-3 py-2">
                          <Badge variant="outline" className={healthStatusClass(hop.status)}>
                            {t(hop.status)}
                          </Badge>
                          {hop.errorCode ? (
                            <p className="mt-1 font-mono text-xs text-status-danger">
                              {hop.errorCode}
                            </p>
                          ) : null}
                        </td>
                        <td className="px-3 py-2 text-muted-foreground">
                          {hop.lastProbeAt ? formatDateTime(hop.lastProbeAt) : t("No probe")}
                          {hop.probeOk === false ? " · failed" : ""}
                        </td>
                        <td className="px-3 py-2 tabular-nums">
                          {hop.latencyMs !== undefined ? `${hop.latencyMs} ms` : "—"}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </>
          ) : null}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>{t("Close")}</Button>
          <Button onClick={handleRunProbe} disabled={probeBusy || probePending || !health}>
            {probeBusy || probePending ? (
              <Loader2 className="size-4 animate-spin" />
            ) : (
              <Play className="size-4" />
            )}
            {probePending ? "Probing…" : t("Run active probe")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function probeStatusClass(status: ChainProbe["status"]) {
  switch (status) {
    case "success":
      return "badge-success"
    case "failed":
      return "badge-danger"
    case "running":
      return "badge-info"
    default:
      return "border-border text-muted-foreground"
  }
}

function ActiveProbePanel({
  probe,
  error,
}: {
  probe?: ChainProbe
  error: string | null
}) {
  if (!probe && !error) return null
  const terminal = probe?.status === "success" || probe?.status === "failed"
  const alert = Boolean(error) || terminal
  return (
    <div
      role={alert ? "alert" : "status"}
      aria-live={alert ? "assertive" : "polite"}
      aria-atomic="true"
      className="rounded-lg border bg-muted/20 p-3 text-xs"
    >
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium text-muted-foreground">{t("Active probe")}</span>
        {probe ? (
          <Badge variant="outline" className={probeStatusClass(probe.status)}>
            {probe.status}
          </Badge>
        ) : null}
        {probe?.latencyMs !== undefined ? (
          <span className="font-mono tabular-nums">{probe.latencyMs} ms</span>
        ) : null}
        {probe?.finishedAt ? (
          <span className="text-muted-foreground">{formatDateTime(probe.finishedAt)}</span>
        ) : null}
      </div>
      {probe ? (
        <p className="mt-1 truncate font-mono text-xs text-muted-foreground" title={probe.testUrl}>
          {probe.testUrl}
        </p>
      ) : null}
      {probe?.errorMessage ? (
        <p className="mt-1 break-words font-mono text-xs text-status-danger">
          {probe.errorCode ? `${probe.errorCode}: ` : ""}
          {probe.errorMessage}
        </p>
      ) : null}
      {error ? <p className="mt-1 text-status-danger">{error}</p> : null}
    </div>
  )
}

function ChainPreviewDialog({ chain, onClose }: { chain: Chain | null; onClose: () => void }) {
  const [preview, setPreview] = useState<ChainPreview | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [attempt, setAttempt] = useState(0)
  const [copied, setCopied] = useState(false)
  const [copyError, setCopyError] = useState<string | null>(null)

  useEffect(() => {
    if (!chain) return
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setLoading(true)
      setError(null)
      setPreview(null)
      setCopied(false)
      setCopyError(null)
      previewChain(chain.id)
        .then((data) => {
          if (active) setPreview(data)
        })
        .catch((err: unknown) => {
          if (active) setError(err instanceof Error ? err.message : t("Failed to render preview"))
        })
        .finally(() => {
          if (active) setLoading(false)
        })
    })
    return () => {
      active = false
    }
  }, [chain, attempt])

  const handleCopy = async () => {
    if (!preview?.content) return
    setCopyError(null)
    try {
      await copyToClipboard(preview.content)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1800)
    } catch {
      setCopyError(t("Could not copy the rendered config to the clipboard."))
    }
  }

  const handleOpenChange = (open: boolean) => {
    if (!open) {
      setAttempt(0)
      onClose()
    }
  }

  const hops = preview ? orderedHops(preview.hops) : []
  const emptyPool = Boolean(preview && preview.nodeCount === 0)
  const credentials = Boolean(preview?.content && containsCredentials(preview.content))

  return (
    <Dialog open={Boolean(chain)} onOpenChange={handleOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="truncate">Preview · {chain?.name}</DialogTitle>
          <DialogDescription>
            {t("Generated on demand from the chain definition and the nodes each hop resolves to.")}
            {t("Preview responses are never cached.")}
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4 py-4">
          {loading ? (
            <div className="space-y-3 py-2" aria-busy="true">
              <span role="status" className="sr-only">
                Rendering chain preview
              </span>
              <div className="grid gap-3 sm:grid-cols-3">
                {Array.from({ length: 3 }).map((_, index) => (
                  <Skeleton key={index} className="h-14 w-full" />
                ))}
              </div>
              {Array.from({ length: 6 }).map((_, index) => (
                <Skeleton key={index} className="h-3 w-full" />
              ))}
            </div>
          ) : error && !preview ? (
            <Card role="alert" className="border-destructive/30 bg-destructive/5">
              <CardContent className="flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between">
                <div className="flex items-start gap-2">
                  <AlertTriangle className="mt-0.5 size-4 shrink-0 text-destructive" />
                  <div>
                    <p className="text-sm font-medium">{t("Could not render this chain")}</p>
                    <p className="text-xs text-muted-foreground">{error}</p>
                  </div>
                </div>
                <Button variant="outline" size="sm" onClick={() => setAttempt((n) => n + 1)}>{t("Retry")}</Button>
              </CardContent>
            </Card>
          ) : preview ? (
            <>
              {credentials ? (
                <div className="flex items-start gap-2 rounded-md border badge-warning px-3 py-2 text-xs text-status-warning">
                  <AlertTriangle className="mt-0.5 size-4 shrink-0" />
                  <span>
                    <span className="font-semibold">{t("Contains proxy credentials.")}</span>{" "}
                    {t("The rendered YAML embeds authentication material for one or more hops. Treat it as a secret and do not share it.")}
                  </span>
                </div>
              ) : null}

              {emptyPool ? (
                <div className="flex items-start gap-2 rounded-md border badge-warning px-3 py-2 text-xs text-status-warning">
                  <AlertTriangle className="mt-0.5 size-4 shrink-0" />
                  <span>
                    <span className="font-semibold">{t("No nodes resolved.")}</span>{" "}
                    {t("One or more hop expressions currently match no eligible nodes, so this chain cannot route traffic yet.")}
                  </span>
                </div>
              ) : null}

              <div className="grid gap-3 sm:grid-cols-3">
                <div className="flex items-center gap-3 rounded-lg border bg-card/60 px-3 py-2">
                  <div className="flex size-8 items-center justify-center rounded-md bg-muted text-muted-foreground">
                    <Layers className="size-4" />
                  </div>
                  <div className="min-w-0">
                    <p className="text-xs  text-muted-foreground">{t("Nodes")}</p>
                    <p className="truncate text-sm font-medium tabular-nums">
                      {preview.nodeCount.toLocaleString()}
                    </p>
                  </div>
                </div>
                <div className="flex items-center gap-3 rounded-lg border bg-card/60 px-3 py-2">
                  <div className="flex size-8 items-center justify-center rounded-md bg-muted text-muted-foreground">
                    <GitBranch className="size-4" />
                  </div>
                  <div className="min-w-0">
                    <p className="text-xs  text-muted-foreground">{t("Hops")}</p>
                    <p className="truncate text-sm font-medium tabular-nums">{hops.length}</p>
                  </div>
                </div>
                <div className="flex items-center gap-3 rounded-lg border bg-card/60 px-3 py-2">
                  <Badge
                    variant="outline"
                    className={cn("font-mono text-xs", trustClassNames(preview.trustClass))}
                  >
                    {preview.trustClass}
                  </Badge>
                  <div className="min-w-0">
                    <p className="text-xs  text-muted-foreground">
                      Chain trust
                    </p>
                    <p className="truncate text-sm font-medium">
                      Weakest hop in the route
                    </p>
                  </div>
                </div>
              </div>

              <div className="overflow-x-auto rounded-lg border">
                <table aria-label={t("Chain hops")} className="w-full text-left text-xs">
                  <thead className="bg-muted/50 text-xs  text-muted-foreground">
                    <tr>
                      <th scope="col" className="px-3 py-2 font-medium">
                        #
                      </th>
                      <th scope="col" className="px-3 py-2 font-medium">
                        {t("Role")}
                      </th>
                      <th scope="col" className="px-3 py-2 font-medium">
                        {t("Selected node")}
                      </th>
                      <th scope="col" className="px-3 py-2 font-medium">
                        Server
                      </th>
                      <th scope="col" className="px-3 py-2 font-medium">
                        Trust / tier
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y">
                    {hops.length === 0 ? (
                      <tr>
                        <td colSpan={5} className="px-3 py-6 text-center text-muted-foreground">{t("No hops resolved.")}</td>
                      </tr>
                    ) : (
                      hops.map((hop) => {
                        const resolved = Boolean(hop.nodeId)
                        return (
                          <tr key={`${hop.position}-${hop.nodeId || "unresolved"}`}>
                            <td className="px-3 py-2 font-mono tabular-nums text-muted-foreground">
                              {hop.position}
                            </td>
                            <td className="px-3 py-2">
                              <Badge
                                variant="outline"
                                className={cn(
                                  "font-mono text-xs",
                                  roleClass(hop.role),
                                )}
                              >
                                {roleLabel(hop.role)}
                              </Badge>
                            </td>
                            <td className="max-w-[14rem] px-3 py-2">
                              {resolved ? (
                                <a
                                  href={buildHash("nodes", { node: hop.nodeId })}
                                  className="block truncate font-medium text-foreground underline-offset-4 hover:underline"
                                  title={hop.nodeName}
                                >
                                  {hop.nodeName || hop.nodeId}
                                </a>
                              ) : (
                                <div className="truncate font-medium text-status-warning">
                                  {t("Unresolved")}
                                </div>
                              )}
                              <div
                                className="truncate font-mono text-xs text-muted-foreground"
                                title={hop.expression}
                              >
                                {hop.expression || "—"}
                              </div>
                            </td>
                            <td className="px-3 py-2 font-mono text-xs">
                              {resolved && hop.server ? `${hop.server}:${hop.port}` : "—"}
                            </td>
                            <td className="px-3 py-2">
                              {resolved ? (
                                <div className="flex items-center gap-1.5">
                                  <Badge
                                    variant="outline"
                                    className={cn(
                                      "font-mono",
                                      trustClassNames(hop.trustClass),
                                    )}
                                  >
                                    {hop.trustClass}
                                  </Badge>
                                  <Badge variant="outline" className="font-mono">
                                    {hop.tier || "—"}
                                  </Badge>
                                </div>
                              ) : (
                                <span className="text-muted-foreground">—</span>
                              )}
                            </td>
                          </tr>
                        )
                      })
                    )}
                  </tbody>
                </table>
              </div>

              <div>
                <div className="mb-1 flex items-center justify-between gap-2">
                  <p className="text-xs  text-muted-foreground">
                    Rendered Mihomo config
                  </p>
                  <span className="text-xs text-muted-foreground">
                    {preview.content
                      ? `${preview.content.length.toLocaleString()} characters`
                      : "—"}
                  </span>
                </div>
                <div className="max-h-[45vh] min-h-40 overflow-auto rounded-lg border bg-muted/40">
                  <pre className="whitespace-pre p-4 font-mono text-xs leading-relaxed">
                    {preview.content || "(empty config)"}
                  </pre>
                </div>
                {copyError ? (
                  <p className="mt-1 text-xs text-destructive">{copyError}</p>
                ) : null}
              </div>
            </>
          ) : null}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => handleOpenChange(false)}>{t("Close")}</Button>
          <Button onClick={() => void handleCopy()} disabled={loading || !preview?.content}>
            {copied ? <Check className="size-4" /> : <Copy className="size-4" />}
            {copied ? "Copied" : t("Copy YAML")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
