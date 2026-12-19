import {
  useCallback,
  useEffect,
  useMemo,
  useState,
  type FormEvent,
} from "react"
import {
  AlertTriangle,
  ArrowRight,
  Copy,
  Loader2,
  MapPin,
  Pencil,
  Plus,
  RefreshCw,
  Save,
  Search,
  Trash2,
  Zap,
} from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { Field } from "@/components/ui/field"
import { IconTooltip } from "@/components/ui/icon-tooltip"
import { PageHeader } from "@/components/ui/page-header"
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
import { Textarea } from "@/components/ui/textarea"
import { withTimeout } from "@/lib/async"
import { buildHash, choiceParam, textParam, useUrlState } from "@/lib/use-url-state"
import { cn } from "@/lib/utils"
import {
  createHost,
  deleteHost,
  listHosts,
  listPools,
  listShares,
  testHostDoH,
  updateHost,
  type CreateHostInput,
  type Host,
  type HostScope,
  type Pool,
  type Share,
  type TestHostDoHResult,
} from "@/lib/api"
import { readCacheStale } from "@/lib/api/cache"
import { useProgressiveCount } from "@/lib/use-progressive-count"

function formatDoHResult(result: TestHostDoHResult): string {
  if (!result.ok) {
    return result.error?.trim() || `HTTP ${result.httpStatus} · rcode ${result.rcode}`
  }
  const parts = [`${result.latencyMs}ms`]
  if (result.ips.length > 0) {
    const preview = result.ips.slice(0, 2).join(", ")
    parts.push(result.ips.length > 2 ? `${preview} (+${result.ips.length - 2})` : preview)
  }
  if (result.hasHttpsRecord) parts.push("HTTPS")
  if (result.hasEch) parts.push("ECH")
  return parts.join(" · ")
}
import { shortId } from "@/lib/format"
import { t } from "@/lib/i18n"
import { isValidHostname, isValidHostPattern, isValidIp } from "@/lib/net-validate"

const NO_TARGET = "__none"

const SCOPE_OPTIONS: Array<{ value: HostScope; label: string }> = [
  { value: "global", label: "Global · all output" },
  { value: "pool", label: "Pool · one proxy pool" },
  { value: "share", label: "Share · one subscription" },
]

function scopeLabel(scope: HostScope) {
  return scope === "global" ? "Global" : scope === "pool" ? "Pool" : "Share"
}

function scopeBadgeClass(scope: HostScope) {
  if (scope === "pool") {
    return "badge-accent"
  }
  if (scope === "share") {
    return "badge-success"
  }
  return "badge-info"
}

function statusBadge(enabled: boolean) {
  return enabled
    ? {
        label: t("enabled"),
        className:
          "badge-success",
      }
    : {
        label: t("disabled"),
        className: "border-border text-muted-foreground",
      }
}

function resolveTarget(
  host: Host,
  poolNames: Map<string, string>,
  shareNames: Map<string, string>,
): { label: string; missing: boolean } {
  if (host.scope === "global") return { label: "All output", missing: false }
  const id = host.scopeId?.trim()
  if (!id) return { label: "Missing target", missing: true }
  const name = host.scope === "pool" ? poolNames.get(id) : shareNames.get(id)
  if (name) return { label: name, missing: false }
  const prefix = host.scope === "pool" ? "Pool" : "Share"
  return { label: `${prefix} ${shortId(id)}`, missing: true }
}

function isValidResolver(value: string) {
  if (!value) return true
  if (new TextEncoder().encode(value).length > 253) return false
  for (let i = 0; i < value.length; i++) {
    const code = value.charCodeAt(i)
    if (code < 0x20 || code === 0x7f || code === 0x2028 || code === 0x2029) {
      return false
    }
  }
  return true
}

const HOST_SCOPE_FILTERS = ["all", "global", "pool", "share"] as const
type HostScopeFilter = (typeof HOST_SCOPE_FILTERS)[number]

const HOST_STATUS_FILTERS = ["all", "enabled", "disabled"] as const
type HostStatusFilter = (typeof HOST_STATUS_FILTERS)[number]

export function HostsPage() {
  // Paint the previous payload first, then revalidate, so returning to the page
  // never shows an empty table while the list is in flight.
  const [hosts, setHosts] = useState<Host[]>(
    () => readCacheStale<{ hosts: Host[] }>("/api/v1/hosts")?.hosts ?? [],
  )
  const [pools, setPools] = useState<Pool[]>(
    () => readCacheStale<{ pools: Pool[] }>("/api/v1/pools/overview")?.pools ?? [],
  )
  const [shares, setShares] = useState<Share[]>(
    () => readCacheStale<{ shares: Share[] }>("/api/v1/shares")?.shares ?? [],
  )
  const [loading, setLoading] = useState(
    () => readCacheStale<{ hosts: Host[] }>("/api/v1/hosts") === undefined,
  )
  const [error, setError] = useState<string | null>(null)
  const [targetsError, setTargetsError] = useState<string | null>(null)
  const [actionError, setActionError] = useState<string | null>(null)
  const [formOpen, setFormOpen] = useState(false)
  const [formHost, setFormHost] = useState<Host | null>(null)
  const [formDraft, setFormDraft] = useState<{
    hostname: string
    ip: string
    resolver: string
    scope: HostScope
    note: string
  } | null>(null)
  const [deletingId, setDeletingId] = useState<string | null>(null)
  const [togglingId, setTogglingId] = useState<string | null>(null)
  const [confirmRequest, setConfirmRequest] = useState<ConfirmRequest | null>(null)
  const [dohTestingId, setDohTestingId] = useState<string | null>(null)
  const [dohResults, setDohResults] = useState<Record<string, TestHostDoHResult>>({})

  const runHostDoHTest = async (host: Host) => {
    const resolverUrl = host.resolver?.trim()
    if (!resolverUrl || !/^https?:\/\//i.test(resolverUrl)) return
    setDohTestingId(host.id)
    try {
      const result = await testHostDoH({ resolver: resolverUrl, domain: host.hostname })
      setDohResults((previous) => ({ ...previous, [host.id]: result }))
    } catch (err) {
      setDohResults((previous) => ({
        ...previous,
        [host.id]: {
          ok: false,
          resolver: resolverUrl,
          domain: host.hostname,
          latencyMs: 0,
          httpStatus: 0,
          rcode: 0,
          ips: [],
          hasHttpsRecord: false,
          hasEch: false,
          error: err instanceof Error ? err.message : "Test failed",
        },
      }))
    } finally {
      setDohTestingId(null)
    }
  }
  const [urlState, setUrlState] = useUrlState(
    "hosts",
    {
      q: textParam(),
      scope: choiceParam(HOST_SCOPE_FILTERS, "all"),
      status: choiceParam(HOST_STATUS_FILTERS, "all"),
      new: textParam(),
    },
  )

  useEffect(() => {
    if (urlState.new !== "1") return
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setFormHost(null)
      setFormDraft(null)
      setFormOpen(true)
      setUrlState({ new: "" })
    })
    return () => {
      active = false
    }
  }, [urlState.new, setUrlState])

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    setTargetsError(null)

    try {
      const hostsData = await withTimeout(
        listHosts(),
        10_000,
        t("Failed to load hosts"),
      )
      setHosts(hostsData.hosts ?? [])
    } catch (err) {
      setHosts([])
      setError(err instanceof Error ? err.message : t("Failed to load hosts"))
    }
    setLoading(false)

    // Labels need pools and shares, but a failure there must not hide the
    // host list; unresolved targets fall back to ID prefixes.
    void Promise.allSettled([
      withTimeout(listPools(), 6_000, "pools"),
      withTimeout(listShares(), 6_000, "shares"),
    ]).then(([poolsResult, sharesResult]) => {
      const failedTargets: string[] = []
      if (poolsResult.status === "fulfilled") {
        setPools(poolsResult.value.pools ?? [])
      } else {
        setPools([])
        failedTargets.push("pools")
      }
      if (sharesResult.status === "fulfilled") {
        setShares(sharesResult.value.shares ?? [])
      } else {
        setShares([])
        failedTargets.push("shares")
      }
      setTargetsError(
        failedTargets.length > 0
          ? t("Could not load {targets}; scoped targets show ID prefixes instead of names.", {
              targets: failedTargets.join(" / "),
            })
          : null,
      )
    })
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

  const poolNames = useMemo(
    () => new Map(pools.map((pool) => [pool.id, pool.name] as const)),
    [pools],
  )
  const shareNames = useMemo(
    () => new Map(shares.map((share) => [share.id, share.name] as const)),
    [shares],
  )

  const stats = useMemo(() => {
    const enabled = hosts.filter((host) => host.enabled).length
    const scoped = hosts.filter((host) => host.scope !== "global").length
    return {
      total: hosts.length,
      enabled,
      scoped,
      global: hosts.length - scoped,
    }
  }, [hosts])

  const filteredHosts = useMemo(() => {
    const needle = urlState.q.trim().toLocaleLowerCase()
    return hosts.filter((host) => {
      if (urlState.scope !== "all" && host.scope !== urlState.scope) return false
      if (urlState.status === "enabled" && !host.enabled) return false
      if (urlState.status === "disabled" && host.enabled) return false
      if (needle) {
        const target = resolveTarget(host, poolNames, shareNames)
        const haystack = [
          host.hostname,
          host.ip,
          host.resolver,
          host.note,
          host.sourceLabel,
          target.label,
        ]
          .filter(Boolean)
          .join(" ")
          .toLocaleLowerCase()
        if (!haystack.includes(needle)) return false
      }
      return true
    })
  }, [hosts, poolNames, shareNames, urlState.q, urlState.scope, urlState.status])

  const visibleHostCount = useProgressiveCount(filteredHosts.length)

  const hasHostFilters =
    urlState.q.trim() !== "" || urlState.scope !== "all" || urlState.status !== "all"

  const openCreate = () => {
    setFormHost(null)
    setFormDraft(null)
    setFormOpen(true)
  }

  const openEdit = (host: Host) => {
    setFormHost(host)
    setFormDraft(null)
    setFormOpen(true)
  }

  const openDuplicate = (host: Host) => {
    const nextScope: HostScope =
      host.scope === "global" ? (pools.length > 0 ? "pool" : shares.length > 0 ? "share" : "global") : host.scope
    setFormHost(null)
    setFormDraft({
      hostname: host.hostname,
      ip: host.ip,
      resolver: host.resolver ?? "",
      scope: nextScope,
      note: host.note,
    })
    setFormOpen(true)
  }

  const handleSaved = () => {
    setFormOpen(false)
    setFormHost(null)
    setFormDraft(null)
    void load()
  }

  const handleToggle = async (host: Host) => {
    setTogglingId(host.id)
    setActionError(null)
    try {
      const updated = await updateHost(host.id, { enabled: !host.enabled })
      setHosts((current) =>
        current.map((item) => (item.id === updated.id ? updated : item)),
      )
    } catch (err) {
      setActionError(
        err instanceof Error ? err.message : t("Failed to update host override"),
      )
    } finally {
      setTogglingId(null)
    }
  }

  const handleDelete = (host: Host) => {
    const target = resolveTarget(host, poolNames, shareNames)
    setConfirmRequest({
      title: t('Delete override for "{name}"?', { name: host.hostname }),
      description:
        host.scope === "global"
          ? t("Outputs without a scoped override will resolve this hostname through normal DNS again.")
          : t("{target} will fall back to the global override, if one exists, and otherwise resolve normally.", {
              target: target.label,
            }),
      confirmLabel: t("Delete override"),
      action: () => void performDelete(host),
    })
  }

  const performDelete = async (host: Host) => {
    setDeletingId(host.id)
    setActionError(null)
    try {
      await deleteHost(host.id)
      setHosts((current) => current.filter((item) => item.id !== host.id))
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to delete host override"))
    } finally {
      setDeletingId(null)
    }
  }

  const headerDescription = t(
    "Fixed IP overrides for global, pool and share output. A scoped entry wins over the global override for the same hostname.",
  )
  const headerActions = (
    <>
      <Button variant="outline" size="sm" onClick={() => void load()} disabled={loading} aria-busy={loading}>
        <RefreshCw className={cn("size-4", loading && "animate-spin")} />{t("Refresh")}</Button>
      <Button size="sm" onClick={openCreate}>
        <Plus className="size-4" />{t("New host")}</Button>
    </>
  )

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("Hosts")}
        description={headerDescription}
        actions={headerActions}
      />

      {/* Flat inline summary & resolution precedence strip */}
      {stats.total > 0 ? (
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border/70 pb-3 text-xs">
          <div className="flex flex-wrap items-center gap-4 text-muted-foreground">
            <span>
              {t("Entries")}: <strong className="font-mono text-foreground">{stats.total}</strong>
            </span>
            <span>
              {t("Enabled")}:{" "}
              <strong className="font-mono text-status-success">
                {stats.enabled}
              </strong>
            </span>
            <span>
              {t("Global")}: <strong className="font-mono text-foreground">{stats.global}</strong>
            </span>
            <span>
              {t("Scoped")}: <strong className="font-mono text-foreground">{stats.scoped}</strong>
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-1.5 text-muted-foreground">
            <MapPin className="size-3.5 text-primary" aria-hidden="true" />
            <span>{t("Host resolution precedence")}:</span>
            <Badge variant="outline" className="badge-info font-mono text-[10px]">
              {t("Pool / Share")}
            </Badge>
            <ArrowRight className="size-3" aria-hidden="true" />
            <Badge variant="outline" className="font-mono text-[10px]">
              {t("Global")}
            </Badge>
          </div>
        </div>
      ) : null}

      {hosts.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative min-w-48 flex-1 sm:max-w-xs">
            <Search
              className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground"
              aria-hidden="true"
            />
            <Input
              value={urlState.q}
              onChange={(event) => setUrlState({ q: event.target.value })}
              placeholder={t("Search hosts…")}
              aria-label={t("Search hosts")}
              className="pl-9"
            />
          </div>
          <Select
            value={urlState.scope}
            onValueChange={(value) => setUrlState({ scope: value as HostScopeFilter })}
          >
            <SelectTrigger className="w-36" aria-label={t("Filter by scope")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t("All scopes")}</SelectItem>
              <SelectItem value="global">{t("Global")}</SelectItem>
              <SelectItem value="pool">{t("Pool")}</SelectItem>
              <SelectItem value="share">{t("Share")}</SelectItem>
            </SelectContent>
          </Select>
          <Select
            value={urlState.status}
            onValueChange={(value) => setUrlState({ status: value as HostStatusFilter })}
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
              shown: filteredHosts.length,
              total: hosts.length,
            })}
          </span>
          {hasHostFilters ? (
            <Button
              variant="ghost"
              size="sm"
              onClick={() => setUrlState({ q: "", scope: "all", status: "all" })}
            >
              {t("Clear filters")}
            </Button>
          ) : null}
        </div>
      ) : null}

      {targetsError ? (
        <p className="flex items-center gap-2 text-xs text-status-warning">
          <AlertTriangle className="size-3.5 shrink-0" />
          {targetsError}
        </p>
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
              <AlertTriangle className="mt-0.5 size-5 shrink-0 text-destructive" />
              <div>
                <p className="font-medium">{t("Could not load hosts")}</p>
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
            {t("Loading host overrides")}
          </span>
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
        </div>
      ) : hosts.length === 0 && !error ? (
        <div className="flex flex-col items-center gap-3 rounded-lg border border-hairline bg-sunken/40 px-6 py-10 text-center">
          <p className="text-[15px] font-semibold">{t("No host overrides yet")}</p>
          <p className="max-w-lg text-sm text-muted-foreground">
            {t("Pool and share overrides beat the global override for the same hostname.")}{" "}
            {t("Use “{action}” at the top right to add the first one.", {
              action: t("New host"),
            })}
          </p>
          <Button size="sm" onClick={openCreate}>
            <Plus className="size-4" />
            {t("New host")}
          </Button>
        </div>
      ) : filteredHosts.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-3 rounded-lg border border-hairline bg-sunken/40 px-6 py-10 text-center">
          <p className="text-sm font-medium">
            {t("No host overrides match the current filters.")}
          </p>
          <Button
            variant="outline"
            size="sm"
            onClick={() => setUrlState({ q: "", scope: "all", status: "all" })}
          >
            {t("Clear filters")}
          </Button>
        </div>
      ) : (
        <div className="overflow-x-auto border-t border-border/70">
          <table aria-label={t("Host overrides")} className="w-full table-fixed border-collapse text-left text-xs">
            <thead>
              <tr className="nh-table-head">
                <th scope="col" className="w-[21%] px-3 py-2.5 font-medium">
                  {t("Hostname")}
                </th>
                <th scope="col" className="w-[14%] px-3 py-2.5 font-medium">
                  {t("IP address")}
                </th>
                <th scope="col" className="w-[10%] px-3 py-2.5 font-medium">
                  {t("Scope")}
                </th>
                <th scope="col" className="w-[24%] px-3 py-2.5 font-medium">
                  {t("Note")}
                </th>
                <th scope="col" className="w-[10%] px-3 py-2.5 font-medium">
                  {t("Status")}
                </th>
                <th scope="col" className="w-[10%] px-3 py-2.5 text-right font-medium">
                  {t("Actions")}
                </th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border/60">
              {filteredHosts.slice(0, visibleHostCount).map((host) => {
                const target = resolveTarget(host, poolNames, shareNames)
                const status = statusBadge(host.enabled)
                const deleting = deletingId === host.id
                const toggling = togglingId === host.id
                return (
                  <tr key={host.id} className="nh-table-row t-color">
                    <td className="py-2.5 pr-3 align-middle">
                      <span className="block truncate font-mono font-medium text-foreground" title={host.hostname}>
                        {host.hostname}
                      </span>
                      {host.resolver?.trim() ? (
                        <span className="font-mono text-[10px] text-muted-foreground">
                          {host.resolver.trim()}
                        </span>
                      ) : null}
                      {dohResults[host.id] ? (
                        <span
                          className={`mt-0.5 block truncate font-mono text-[10px] ${
                            dohResults[host.id].ok
                              ? "text-emerald-600 dark:text-emerald-400"
                              : "text-destructive"
                          }`}
                          title={formatDoHResult(dohResults[host.id])}
                        >
                          {formatDoHResult(dohResults[host.id])}
                        </span>
                      ) : null}
                    </td>
                    <td className="px-3 py-2.5 align-middle font-mono text-ink-2">
                      {host.ip === "0.0.0.0" ? (
                        <span className="text-xs text-muted-foreground">{t("Custom DoH")}</span>
                      ) : (
                        host.ip
                      )}
                    </td>
                    <td className="px-3 py-2.5 align-middle">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <Badge
                          variant="outline"
                          className={cn("font-mono text-[10px]", scopeBadgeClass(host.scope))}
                        >
                          {t(scopeLabel(host.scope))}
                        </Badge>
                        {host.scope === "pool" && host.scopeId && !target.missing ? (
                          <a
                            href={buildHash("pools", { pool: host.scopeId })}
                            className="truncate text-[11px] text-foreground underline-offset-4 hover:text-primary hover:underline"
                          >
                            {t(target.label)}
                          </a>
                        ) : host.scope === "share" && host.scopeId && !target.missing ? (
                          <a
                            href={buildHash("shares", { share: host.scopeId })}
                            className="truncate text-[11px] text-foreground underline-offset-4 hover:text-primary hover:underline"
                          >
                            {t(target.label)}
                          </a>
                        ) : null}
                      </div>
                    </td>
                    <td className="px-3 py-2.5 align-middle">
                      <span className="block max-w-[180px] truncate text-muted-foreground" title={host.note || ""}>
                        {host.note?.trim() || "—"}
                      </span>
                    </td>
                    <td className="px-3 py-2.5 align-middle">
                      <button
                        type="button"
                        onClick={() => void handleToggle(host)}
                        disabled={toggling}
                        aria-busy={toggling}
                        aria-pressed={host.enabled}
                        className={cn(
                          "inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-medium transition-colors",
                          status.className,
                        )}
                      >
                        {status.label}
                      </button>
                    </td>
                    <td className="py-2.5 pl-3 text-right align-middle">
                      <div className="inline-flex items-center justify-end gap-0.5">
                        {host.resolver?.trim().match(/^https?:\/\//i) ? (
                          <IconTooltip label={t("Test DoH")}>
                            <Button
                              variant="ghost"
                              size="icon-xs"
                              onClick={() => void runHostDoHTest(host)}
                              disabled={dohTestingId === host.id}
                              aria-label={t("Test DoH for {hostname}", { hostname: host.hostname })}
                            >
                              {dohTestingId === host.id ? (
                                <Loader2 className="size-3.5 animate-spin" />
                              ) : (
                                <Zap className="size-3.5" />
                              )}
                            </Button>
                          </IconTooltip>
                        ) : null}
                        <IconTooltip label={t("Edit")}>
                          <Button
                            variant="ghost"
                            size="icon-xs"
                            onClick={() => openEdit(host)}
                            aria-label={t("Edit host override {hostname}", { hostname: host.hostname })}
                          >
                            <Pencil className="size-3.5" />
                          </Button>
                        </IconTooltip>
                        <IconTooltip label={t("Duplicate")}>
                          <Button
                            variant="ghost"
                            size="icon-xs"
                            onClick={() => openDuplicate(host)}
                            aria-label={t("Duplicate host override {hostname}", { hostname: host.hostname })}
                          >
                            <Copy className="size-3.5" />
                          </Button>
                        </IconTooltip>
                        <IconTooltip label={t("Delete")}>
                          <span className="inline-flex">
                            <Button
                              variant="ghost"
                              size="icon-xs"
                              onClick={() => void handleDelete(host)}
                              disabled={deleting}
                              aria-busy={deleting}
                              aria-label={t("Delete host override {hostname}", { hostname: host.hostname })}
                            >
                              {deleting ? (
                                <Loader2 className="size-3.5 animate-spin" />
                              ) : (
                                <Trash2 className="size-3.5 text-destructive" />
                              )}
                            </Button>
                          </span>
                        </IconTooltip>
                      </div>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}

      <HostFormDialog
        key={formOpen ? (formHost?.id ?? (formDraft ? `dup:${formDraft.hostname}:${formDraft.scope}` : "new")) : "closed"}
        open={formOpen}
        host={formHost}
        initialDraft={formDraft}
        onOpenChange={(next) => {
          setFormOpen(next)
          if (!next) setFormDraft(null)
        }}
        pools={pools}
        shares={shares}
        onSaved={handleSaved}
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

function HostFormDialog({
  open,
  host,
  initialDraft,
  onOpenChange,
  pools,
  shares,
  onSaved,
}: {
  open: boolean
  host: Host | null
  initialDraft: {
    hostname: string
    ip: string
    resolver: string
    scope: HostScope
    note: string
  } | null
  onOpenChange: (open: boolean) => void
  pools: Pool[]
  shares: Share[]
  onSaved: () => void
}) {
  const editing = host !== null
  // The parent remounts this dialog on every open (see the key prop), so the
  // initializers below seed a fresh form: stored values in edit mode, blank
  // defaults in create mode.
  const [hostname, setHostname] = useState(host?.hostname ?? initialDraft?.hostname ?? "")
  const [ip, setIp] = useState(
    host?.ip && host.ip !== "0.0.0.0" ? host.ip : (initialDraft?.ip ?? ""),
  )
  const [resolver, setResolver] = useState(host?.resolver ?? initialDraft?.resolver ?? "")
  const [scope, setScope] = useState<HostScope>(host?.scope ?? initialDraft?.scope ?? "global")
  const [scopeId, setScopeId] = useState(host?.scopeId ?? "")
  const [note, setNote] = useState(host?.note ?? initialDraft?.note ?? "")
  const [enabled, setEnabled] = useState(host?.enabled ?? true)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [dohTesting, setDohTesting] = useState(false)
  const [dohResult, setDohResult] = useState<TestHostDoHResult | null>(null)

  const runResolverDoHTest = async () => {
    const resolverValue = resolver.trim()
    if (!/^https?:\/\//i.test(resolverValue)) return
    const domain = hostname.trim() || "linux.do"
    setDohTesting(true)
    setDohResult(null)
    try {
      setDohResult(await testHostDoH({ resolver: resolverValue, domain }))
    } catch (err) {
      setDohResult({
        ok: false,
        resolver: resolverValue,
        domain,
        latencyMs: 0,
        httpStatus: 0,
        rcode: 0,
        ips: [],
        hasHttpsRecord: false,
        hasEch: false,
        error: err instanceof Error ? err.message : "Test failed",
      })
    } finally {
      setDohTesting(false)
    }
  }

  const reset = () => {
    setHostname("")
    setIp("")
    setResolver("")
    setScope("global")
    setScopeId("")
    setNote("")
    setEnabled(true)
    setSaving(false)
    setError(null)
  }

  const handleOpenChange = (next: boolean) => {
    if (!next) reset()
    onOpenChange(next)
  }

  const handleScopeChange = (value: string) => {
    setScope(value as HostScope)
    setScopeId("")
  }

  const trimmedHostname = hostname.trim()
  const trimmedIp = ip.trim()
  const trimmedResolver = resolver.trim()
  const allowWildcardPattern = trimmedIp === "" && trimmedResolver.length > 0
  const hostnameValid = allowWildcardPattern
    ? isValidHostPattern(trimmedHostname)
    : isValidHostname(trimmedHostname)
  const ipValid = isValidIp(trimmedIp)
  const ipOrDohProvided = ipValid || (trimmedIp === "" && trimmedResolver.length > 0)
  const resolverValid = isValidResolver(trimmedResolver)
  const needsTarget = scope !== "global"
  const targetOptions =
    scope === "pool"
      ? pools.map((pool) => ({ id: pool.id, label: pool.name }))
      : scope === "share"
        ? shares.map((share) => ({ id: share.id, label: share.name }))
        : []
  const targetUnchanged =
    host !== null &&
    scope === host.scope &&
    scopeId === (host.scopeId ?? "")
  const targetValid =
    !needsTarget ||
    targetOptions.some((option) => option.id === scopeId) ||
    targetUnchanged
  const canSubmit = hostnameValid && ipOrDohProvided && resolverValid && targetValid
  const targetPlaceholder =
    scope === "pool" ? t("Select a pool…") : scope === "share" ? t("Select a share…") : ""

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (!canSubmit) return
    setSaving(true)
    setError(null)

    const input: CreateHostInput = {
      hostname: trimmedHostname,
      ip: trimmedIp,
      scope,
      enabled,
      note: note.trim(),
    }
    if (trimmedResolver) input.resolver = trimmedResolver
    if (needsTarget) input.scopeId = scopeId

    try {
      if (host) {
        await updateHost(host.id, {
          ...input,
          resolver: trimmedResolver,
        })
      } else {
        await createHost(input)
      }
      reset()
      onSaved()
    } catch (err) {
      setError(
        err instanceof Error
          ? err.message
          : host
            ? t("Failed to update host override")
            : t("Failed to create host override"),
      )
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent>
        <form onSubmit={(event) => void handleSubmit(event)}>
          <DialogHeader>
            <DialogTitle>{editing ? t("Edit host override") : t("New host override")}</DialogTitle>
            <DialogDescription>
              {editing
                ? t("Change the hostname, IP, scope, note or enabled state. Output that already rendered keeps the previous value until it is rebuilt.")
                : t("Resolve a hostname to a fixed IP in rendered output. A pool or share override is applied instead of the global override for the same hostname.")}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-5">
            <Field label={t("Hostname")} htmlFor="host-hostname">
              <Input
                id="host-hostname"
                value={hostname}
                onChange={(event) => setHostname(event.target.value)}
                placeholder="api.example.com / +.linux.do"
                className="font-mono text-sm"
                spellCheck={false}
                autoFocus
                aria-describedby="host-hostname-hint"
                aria-invalid={trimmedHostname.length > 0 && !hostnameValid}
              />
              <p
                id="host-hostname-hint"
                className={cn(
                  "text-xs",
                  trimmedHostname.length > 0 && !hostnameValid
                    ? "text-destructive"
                    : "text-muted-foreground",
                )}
              >
                {t("Exact hostname (or +.domain.tld / *.domain.tld for custom DoH); no scheme, port or path.")}
              </p>
            </Field>

            <Field label={t("Fixed IP (optional if custom DoH is set)")} htmlFor="host-ip">
              <Input
                id="host-ip"
                value={ip}
                onChange={(event) => setIp(event.target.value)}
                placeholder="192.0.2.10"
                className="font-mono text-sm"
                spellCheck={false}
                aria-describedby="host-ip-hint"
                aria-invalid={trimmedIp.length > 0 && !ipValid}
              />
              <p
                id="host-ip-hint"
                className={cn(
                  "text-xs",
                  trimmedIp.length > 0 && !ipValid
                    ? "text-destructive"
                    : "text-muted-foreground",
                )}
              >
                {t("IPv4 or IPv6 literal; leave blank for DoH-only domain routing.")}
              </p>
            </Field>

            <Field label={t("Scope")} htmlFor="host-scope">
              <Select value={scope} onValueChange={handleScopeChange}>
                <SelectTrigger id="host-scope" className="w-full">
                  <SelectValue placeholder={t("Select a scope")} />
                </SelectTrigger>
                <SelectContent>
                  {SCOPE_OPTIONS.map((option) => (
                    <SelectItem key={option.value} value={option.value}>
                      {t(option.label)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>

            {needsTarget ? (
              <Field
                label={scope === "pool" ? t("Target pool") : t("Target share")}
                htmlFor="host-target"
              >
                <Select
                  value={scopeId || NO_TARGET}
                  onValueChange={(value) => setScopeId(value === NO_TARGET ? "" : value)}
                  disabled={targetOptions.length === 0}
                >
                  <SelectTrigger
                    id="host-target"
                    className="w-full"
                    aria-invalid={!targetValid && targetOptions.length > 0}
                  >
                    <SelectValue placeholder={targetPlaceholder} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NO_TARGET} disabled>
                      {targetPlaceholder}
                    </SelectItem>
                    {targetOptions.map((option) => (
                      <SelectItem key={option.id} value={option.id}>
                        {option.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {targetOptions.length === 0 ? (
                  <p className="text-xs text-status-warning">
                    {scope === "pool"
                      ? t("No pools exist yet. Create a pool first, or choose the global scope.")
                      : t("No shares exist yet. Create a share first, or choose the global scope.")}
                  </p>
                ) : (
                  <p className="text-xs text-muted-foreground">
                    {scope === "pool"
                      ? t("This override applies only to output generated for the selected pool.")
                      : t("This override applies only to output generated for the selected share.")}
                  </p>
                )}
              </Field>
            ) : null}

            <Field label={t("Custom DoH / Resolver (optional)")} htmlFor="host-resolver">
              <div className="flex items-center gap-2">
                <Input
                  id="host-resolver"
                  value={resolver}
                  onChange={(event) => {
                    setResolver(event.target.value)
                    setDohResult(null)
                  }}
                  placeholder="https://dns.google/dns-query"
                  className="min-w-0 flex-1 font-mono text-sm"
                  spellCheck={false}
                  aria-describedby="host-resolver-hint"
                  aria-invalid={!resolverValid}
                />
                {resolver.trim().match(/^https?:\/\//i) ? (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => void runResolverDoHTest()}
                    disabled={dohTesting}
                    className="shrink-0"
                  >
                    {dohTesting ? (
                      <Loader2 className="size-3.5 animate-spin" />
                    ) : (
                      <Zap className="size-3.5" />
                    )}
                    {t("Test DoH")}
                  </Button>
                ) : null}
              </div>
              {dohResult ? (
                <div
                  className={`mt-1 font-mono text-[11px] ${
                    dohResult.ok
                      ? "text-emerald-600 dark:text-emerald-400"
                      : "text-destructive"
                  }`}
                >
                  {formatDoHResult(dohResult)}
                </div>
              ) : null}
              <div className="mt-1.5 flex flex-wrap gap-1.5">
                {[
                  { label: "Google DoH", value: "https://dns.google/dns-query" },
                  { label: "Cloudflare DoH", value: "https://cloudflare-dns.com/dns-query" },
                  { label: "阿里 DoH", value: "https://dns.alidns.com/dns-query" },
                  { label: "腾讯 DoH", value: "https://doh.pub/dns-query" },
                  { label: "Linux.do ECH", value: "https://edge.1molchuan.top/linuxdo" },
                ].map((preset) => (
                  <button
                    key={preset.value}
                    type="button"
                    onClick={() => setResolver(preset.value)}
                    className={cn(
                      "rounded-md border px-2 py-0.5 text-[11px] font-medium transition-colors",
                      trimmedResolver === preset.value
                        ? "border-primary/50 bg-primary/10 text-primary"
                        : "border-border/70 bg-muted/40 text-muted-foreground hover:text-foreground",
                    )}
                  >
                    {preset.label}
                  </button>
                ))}
              </div>
              <p
                id="host-resolver-hint"
                className={cn(
                  "text-xs",
                  !resolverValid ? "text-destructive" : "text-muted-foreground",
                )}
              >
                {t("Custom DoH URL (rendered to Clash nameserver-policy, sing-box DNS rules, Surge [Host]) or identifier; leave blank to clear.")}
              </p>
              <div className="mt-1.5 rounded-lg border border-amber-500/25 bg-amber-500/5 px-2.5 py-2 text-[11px] leading-relaxed text-amber-700 dark:text-amber-300">
                {t("ECH & Domain Routing Advisory: Avoid using ECH-injecting DoH for AI platforms (Claude / ChatGPT / Grok) that rely on domain-based routing in HaoMesh, as ECH encrypts ClientHello SNI and bypasses domain matching.")}
              </div>
            </Field>

            <Field label={t("Note")} htmlFor="host-note">
              <Textarea
                id="host-note"
                value={note}
                onChange={(event) => setNote(event.target.value)}
                placeholder={t("Optional: why this override exists")}
                className="min-h-20 text-sm"
              />
            </Field>

            <label className="flex items-center gap-2 text-sm font-medium">
              <Checkbox
                checked={enabled}
                onCheckedChange={(checked) => setEnabled(checked === true)}
              />
              {editing ? t("This override is enabled") : t("Enable this override after creation")}
            </label>

            <p className="flex items-start gap-2 rounded-md bg-muted px-3 py-2 text-xs text-muted-foreground">
              <MapPin className="mt-0.5 size-3.5 shrink-0" />
              {t("Pool and share overrides beat the global override for the same hostname.")}
            </p>

            {!canSubmit ? (
              <p className="text-xs text-muted-foreground">
                {!hostnameValid
                  ? t("Enter a valid hostname such as api.example.com.")
                  : !ipValid
                    ? t("Enter a valid IPv4 or IPv6 address.")
                    : !resolverValid
                      ? t("Enter a valid resolver identifier without control characters.")
                      : t("Select a target for the scoped override.")}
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
              ) : editing ? (
                <Save className="size-4" />
              ) : (
                <Plus className="size-4" />
              )}
              {editing ? t("Save changes") : t("Create host")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
