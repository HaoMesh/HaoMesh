import {
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useMemo,
  useState,
  type FormEvent,
} from "react"
import {
  Activity,
  AlertTriangle,
  Ban,
  Check,
  ChevronLeft,
  ChevronRight,
  Clock,
  Copy,
  ExternalLink,
  Eye,
  FileCode2,
  GitBranch,
  KeyRound,
  Loader2,
  Pencil,
  Plus,
  RefreshCw,
  RotateCw,
  Search,
  Share2,
  ShieldCheck,
  Sparkles,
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
import { ShareEditorForm } from "@/components/share-editor-form"
import { stepNav, type EditorTab } from "@/components/share-editor-tabs"
import { SharePreviewWorkbench } from "@/components/share-preview-workbench"
import { ShareDevicesDialog } from "@/components/share-devices-dialog"

const ShareQrPanel = lazy(() =>
  import("@/components/share-qr-panel").then((m) => ({
    default: m.ShareQrPanel,
  })),
)
import { Field } from "@/components/ui/field"
import { IconTooltip } from "@/components/ui/icon-tooltip"
import { PageHeader } from "@/components/ui/page-header"
import { StatCard } from "@/components/ui/stat-card"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { ConfirmDialog, type ConfirmRequest } from "@/components/ui/confirm-dialog"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { withTimeout } from "@/lib/async"
import { copyToClipboard } from "@/lib/clipboard"
import { readShareCredentials, writeShareCredentials, type ShareCredential } from "@/lib/share-credentials"
import { expiryDaysRemaining, expiryUrgency } from "@/lib/node-format"
import { buildHash, choiceParam, textParam, useUrlState } from "@/lib/use-url-state"
import { cn } from "@/lib/utils"
import {
  createShare,
  deleteShare,
  getShareDiff,
  listChains,
  listDeliveryTemplates,
  listNodes,
  listSavedQueries,
  listShareAccessLogs,
  listShares,
  previewShare,
  revokeShare,
  rotateShareToken,
  updateShare,
  type Chain,
  type CreateShareInput,
  type DeliveryTemplate,
  type ProxyNode,
  type RotateShareTokenResult,
  type SavedQuery,
  type Share,
  type ShareAccessLog,
  type ShareFormat,
  type ShareSelectionMode,
  type ShareSnapshotDiff,
  type ShareTokenResult,
  type UpdateShareInput,
} from "@/lib/api"
import { readCacheStale } from "@/lib/api/cache"
import { useProgressiveCount } from "@/lib/use-progressive-count"
import { formatDateTime } from "@/lib/format"
import { t } from "@/lib/i18n"

const FORMAT_OPTIONS: Array<{ value: ShareFormat; label: string }> = [
  { value: "auto", label: "Auto by client (one link for all)" },
  { value: "clash", label: "Clash / Mihomo YAML" },
  { value: "singbox", label: "sing-box JSON" },
  { value: "surge", label: "Surge INI" },
  { value: "base64", label: "Base64 links" },
  { value: "links", label: "Plain links" },
  { value: "v2ray", label: "v2ray (base64 links)" },
  { value: "stash", label: "Stash (Clash YAML)" },
  { value: "surfboard", label: "Surfboard (Surge INI)" },
  { value: "loon", label: "Loon INI" },
  { value: "quantumultx", label: "Quantumult X INI" },
  { value: "egern", label: "Egern YAML" },
]

const PREVIEW_CLIENT_FORMATS: Array<{ value: ShareFormat; label: string }> = [
  { value: "clash", label: "Clash / Mihomo" },
  { value: "singbox", label: "sing-box" },
  { value: "surge", label: "Surge" },
  { value: "base64", label: "V2Ray / Base64" },
  { value: "links", label: "Plain links" },
  { value: "v2ray", label: "V2Ray" },
  { value: "stash", label: "Stash" },
  { value: "surfboard", label: "Surfboard" },
  { value: "loon", label: "Loon" },
  { value: "quantumultx", label: "Quantumult X" },
  { value: "egern", label: "Egern" },
]

const MANUAL_QUERY = "__manual"
const DEFAULT_TEMPLATE_OPTION = "__default"
const DEFAULT_EXCLUDE_REGEX =
  "过期|剩余|流量|官网|测试|到期|套餐|expire|traffic|reset"

interface TokenReveal extends ShareCredential {
  title: string
  description: string
  share: Share
}

function formatLabel(format: ShareFormat) {
  return t(FORMAT_OPTIONS.find((option) => option.value === format)?.label ?? format)
}

function currentTimeMs() {
  return Date.now()
}

function toDateTimeLocal(value?: string) {
  if (!value) return ""
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ""
  const local = new Date(date.getTime() - date.getTimezoneOffset() * 60_000)
  return local.toISOString().slice(0, 16)
}

type ShareStatusBucket = "active" | "expiring" | "inactive" | "revoked"

/**
 * Single status model shared by the cards, the stats and the status filter.
 * Revocation wins over expiry; expiring covers the whole 14-day warning window
 * (both warning and critical) so the counts always match the filter results.
 */
function shareStatusBucket(share: Share, now: number): ShareStatusBucket {
  if (share.revokedAt) return "revoked"
  const urgency = expiryUrgency(share.expiresAt, now)
  if (urgency === "expired") return "inactive"
  if (urgency === "expiring" || urgency === "critical") return "expiring"
  return "active"
}

interface ShareStatusMeta {
  label: string
  className: string
  days?: number
  /** Sentence labels keep their own casing; single-word statuses capitalize. */
  sentence?: boolean
}

function shareStatus(share: Share, now: number): ShareStatusMeta {
  if (share.revokedAt) {
    return {
      label: "revoked",
      className: "border-danger/30 bg-danger-soft text-status-danger",
    }
  }
  const urgency = expiryUrgency(share.expiresAt, now)
  if (urgency === "expired") {
    return {
      label: "expired",
      className: "badge-danger",
    }
  }
  if (urgency === "expiring" || urgency === "critical") {
    const days = expiryDaysRemaining(share.expiresAt, now) ?? 1
    return {
      label: days <= 1 ? "Expires in 1 day" : "Expires in {days} days",
      days: days <= 1 ? undefined : days,
      sentence: true,
      // The last three days use the stronger red treatment, in line with the
      // source health design (docs/design/source-health.md §3.4).
      className: urgency === "critical" ? "badge-danger" : "badge-warning",
    }
  }
  return {
    label: "active",
    className:
      "border-ok/30 bg-ok-soft text-status-success",
  }
}

const SHARE_STATUS_FILTERS = ["all", "active", "expiring", "inactive", "revoked"] as const
type ShareStatusFilter = (typeof SHARE_STATUS_FILTERS)[number]

export function SharesPage() {
  // Paint the previous payload first, then revalidate, so returning to the page
  // never shows an empty share list while the load is in flight.
  const [shares, setShares] = useState<Share[]>(
    () => readCacheStale<{ shares: Share[] }>("/api/v1/shares")?.shares ?? [],
  )
  const [savedQueries, setSavedQueries] = useState<SavedQuery[]>([])
  const [templates, setTemplates] = useState<DeliveryTemplate[]>(
    () => readCacheStale<{ templates: DeliveryTemplate[] }>("/api/v1/delivery-templates")?.templates ?? [],
  )
  const [chains, setChains] = useState<Chain[]>(
    () => readCacheStale<{ chains: Chain[] }>("/api/v1/chains")?.chains ?? [],
  )
  const [catalogNodes, setCatalogNodes] = useState<ProxyNode[]>([])
  const [loadingNodes, setLoadingNodes] = useState(false)
  const [loading, setLoading] = useState(
    () => readCacheStale<{ shares: Share[] }>("/api/v1/shares") === undefined,
  )
  const [error, setError] = useState<string | null>(null)
  const [actionError, setActionError] = useState<string | null>(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [accessTarget, setAccessTarget] = useState<Share | null>(null)
  const [deviceTarget, setDeviceTarget] = useState<Share | null>(null)
  const [credentials, setCredentials] = useState<Record<string, ShareCredential>>(() => readShareCredentials())
  useEffect(() => { writeShareCredentials(credentials) }, [credentials])
  const [deletingId, setDeletingId] = useState<string | null>(null)
  const [copiedId, setCopiedId] = useState<string | null>(null)
  const [confirmRequest, setConfirmRequest] = useState<ConfirmRequest | null>(null)
  const [editingShare, setEditingShare] = useState<Share | null>(null)
  const [rotatingId, setRotatingId] = useState<string | null>(null)
  const [reveal, setReveal] = useState<TokenReveal | null>(null)
  const [draftQuery, setDraftQuery] = useState("")
  const [urlState, setUrlState] = useUrlState(
    "shares",
    {
      q: textParam(),
      status: choiceParam(SHARE_STATUS_FILTERS, "all"),
      share: textParam(),
      new: textParam(),
      draftQ: textParam(),
    },
  )

  useEffect(() => {
    if (urlState.new !== "1" && !urlState.draftQ) return
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setDraftQuery(urlState.draftQ)
      setCreateOpen(true)
      setUrlState({ new: "", draftQ: "" })
    })
    return () => {
      active = false
    }
  }, [urlState.new, urlState.draftQ, setUrlState])
  const previewTarget = urlState.share
    ? (shares.find((share) => share.id === urlState.share) ?? null)
    : null

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const data = await listShares()
      setShares(data.shares ?? [])
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to load shares"))
      setShares([])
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

  useEffect(() => {
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setLoadingNodes(true)
    })
    Promise.all([
      withTimeout(listSavedQueries(), 6_000, t("Request timed out")).catch(() => ({ queries: [] })),
      withTimeout(listDeliveryTemplates(), 6_000, t("Request timed out")).catch(() => ({ templates: [] })),
      withTimeout(listChains(), 6_000, t("Request timed out")).catch(() => ({ chains: [] })),
      withTimeout(
        listNodes({ limit: 500, sort: "latency", dir: "asc" }),
        6_000,
        t("Request timed out"),
      ).catch(() => ({ nodes: [] })),
    ])
      .then(([qRes, tRes, cRes, nRes]) => {
        if (!active) return
        setSavedQueries(qRes.queries ?? [])
        setTemplates(tRes.templates ?? [])
        setChains((cRes.chains ?? []).filter((c) => c.enabled))
        setCatalogNodes((nRes.nodes ?? []).filter((n) => n.enabled))
      })
      .finally(() => {
        if (active) setLoadingNodes(false)
      })
    return () => {
      active = false
    }
  }, [])

  const templateNameById = useMemo(() => {
    const map = new Map<string, string>()
    for (const tpl of templates) {
      if (tpl.id) map.set(tpl.id, tpl.name)
    }
    return map
  }, [templates])

  const stats = useMemo(() => {
    const now = currentTimeMs()
    const counts: Record<ShareStatusBucket, number> = {
      active: 0,
      expiring: 0,
      inactive: 0,
      revoked: 0,
    }
    for (const share of shares) counts[shareStatusBucket(share, now)] += 1
    const accesses = shares.reduce((total, share) => total + (share.accessCount ?? 0), 0)
    return { total: shares.length, ...counts, accesses }
  }, [shares])

  const filteredShares = useMemo(() => {
    const now = currentTimeMs()
    const needle = urlState.q.trim().toLocaleLowerCase()
    return shares.filter((share) => {
      if (
        urlState.status !== "all" &&
        shareStatusBucket(share, now) !== urlState.status
      ) {
        return false
      }
      if (needle) {
        const haystack =
          `${share.name} ${share.expression ?? ""}`.toLocaleLowerCase()
        if (!haystack.includes(needle)) return false
      }
      return true
    })
  }, [shares, urlState])

  const visibleShareCount = useProgressiveCount(filteredShares.length)

  const hasShareFilters =
    urlState.q.trim() !== "" || urlState.status !== "all"

  const clearShareFilters = () => {
    setUrlState({ q: "", status: "all" })
  }

  const handleCreated = (result: ShareTokenResult) => {
    const url = `${window.location.origin}${result.path}`
    setCredentials((current) => ({
      ...current,
      [result.id]: { token: result.token, path: result.path, url },
    }))
    setReveal({
      title: t("Share created"),
      description:
        t("Hand this token to the client you want to subscribe with. It stays available in this browser tab session so you can view it again."),
      share: result,
      token: result.token,
      path: result.path,
      url,
    })
    void load()
  }

  const handleRotated = (result: RotateShareTokenResult) => {
    const url = `${window.location.origin}${result.path}`
    setCredentials((current) => ({
      ...current,
      [result.id]: { token: result.token, path: result.path, url },
    }))
    setShares((current) =>
      current.map((share) =>
        share.id === result.id
          ? { ...share, tokenPrefix: result.tokenPrefix, updatedAt: result.updatedAt }
          : share,
      ),
    )
    setReveal({
      title: t("Token rotated"),
      description:
        t("The share keeps its id and format, but subscribers need this new URL. The replacement token stays available in this browser tab session so you can view it again."),
      share: result,
      token: result.token,
      path: result.path,
      url,
    })
  }

  const handleCopyUrl = async (share: Share) => {
    const credential = credentials[share.id]
    if (!credential) return
    setActionError(null)
    try {
      await copyToClipboard(credential.url)
      setCopiedId(share.id)
      window.setTimeout(() => {
        setCopiedId((current) => (current === share.id ? null : current))
      }, 1800)
    } catch {
      setActionError(t("Could not copy the subscription URL to the clipboard."))
    }
  }

  const handleDelete = (share: Share) => {
    const revoked = Boolean(share.revokedAt)
    setConfirmRequest({
      title: revoked
        ? t('Delete "{name}"?', { name: share.name })
        : t('Revoke "{name}"?', { name: share.name }),
      description: revoked
        ? t("The revoked share and its access logs are removed permanently. Its token stays invalid and cannot be restored.")
        : t("Anyone holding this subscription link loses access immediately. Access logs are kept; you can delete the revoked share afterwards."),
      confirmLabel: revoked ? t("Delete share") : t("Revoke share"),
      destructive: true,
      action: () => void (revoked ? performDelete(share) : performRevoke(share)),
    })
  }

  const performRevoke = async (share: Share) => {
    setDeletingId(share.id)
    setActionError(null)
    try {
      await revokeShare(share.id)
      setShares((current) =>
        current.map((item) =>
          item.id === share.id ? { ...item, revokedAt: new Date().toISOString() } : item,
        ),
      )
      setCredentials((current) => {
        const next = { ...current }
        delete next[share.id]
        return next
      })
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to revoke share"))
    } finally {
      setDeletingId(null)
    }
  }

  const performDelete = async (share: Share) => {
    setDeletingId(share.id)
    setActionError(null)
    try {
      await deleteShare(share.id)
      setShares((current) => current.filter((item) => item.id !== share.id))
      setCredentials((current) => {
        const next = { ...current }
        delete next[share.id]
        return next
      })
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to delete share"))
    } finally {
      setDeletingId(null)
    }
  }

  const handleRotate = (share: Share) => {
    setConfirmRequest({
      title: t('Rotate token for "{name}"?', { name: share.name }),
      description: t(
        "The old subscription link stops working immediately. The share keeps its id and settings; the replacement token stays available in this browser tab session after rotation. Update every subscriber with the new URL.",
      ),
      confirmLabel: t("Rotate token"),
      action: () => void performRotate(share),
    })
  }

  const performRotate = async (share: Share) => {
    setRotatingId(share.id)
    setActionError(null)
    try {
      const result = await rotateShareToken(share.id)
      handleRotated(result)
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to rotate token"))
    } finally {
      setRotatingId(null)
    }
  }

  const handleSaved = (updated: Share) => {
    setShares((current) => current.map((share) => (share.id === updated.id ? updated : share)))
    setEditingShare(null)
    setActionError(null)
  }

  const now = currentTimeMs()

  const headerDescription = t(
    "One subscription link supports Clash, sing-box, Surge, Loon, Quantumult X, Egern and V2Ray automatically, rendered with your global template and shared routing rules.",
  )
  const headerActions = (
    <>
      <Button variant="outline" size="sm" asChild>
        <a href="#templates">
          <FileCode2 className="size-4" />
          {t("Edit global template")}
        </a>
      </Button>
      <Button
        variant="outline"
        size="sm"
        onClick={() => void load()}
        disabled={loading}
        aria-busy={loading}
      >
        <RefreshCw className={cn("size-4", loading && "animate-spin")} />{t("Refresh")}</Button>
      <Button size="sm" onClick={() => setCreateOpen(true)}>
        <Plus className="size-4" />{t("New share")}</Button>
    </>
  )

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("Subscriptions")}
        description={headerDescription}
        actions={headerActions}
      />

      {stats.total > 0 ? (
        <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
          <StatCard icon={Share2} label={t("Total shares")} value={stats.total} />
          <StatCard icon={Activity} label={t("Active")} value={stats.active} />
          <StatCard icon={Clock} label={t("Expiring")} value={stats.expiring} />
          <StatCard icon={Clock} label={t("Inactive")} value={stats.inactive} />
          <StatCard icon={Ban} label={t("Revoked")} value={stats.revoked} />
          <StatCard icon={KeyRound} label={t("Total accesses")} value={stats.accesses} />
        </div>
      ) : null}

      {shares.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-card px-3 py-2">
          <div className="relative min-w-48 flex-1 sm:max-w-xs">
            <Search
              className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground"
              aria-hidden="true"
            />
            <Input
              value={urlState.q}
              onChange={(event) => setUrlState({ q: event.target.value })}
              placeholder={t("Search shares…")}
              aria-label={t("Search shares")}
              className="pl-9"
            />
          </div>
          <Select
            value={urlState.status}
            onValueChange={(value) =>
              setUrlState({ status: value as ShareStatusFilter })
            }
          >
            <SelectTrigger className="w-40" aria-label={t("Filter by status")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t("All statuses")}</SelectItem>
              <SelectItem value="active">{t("Active")}</SelectItem>
              <SelectItem value="expiring">{t("Expiring")}</SelectItem>
              <SelectItem value="inactive">{t("Inactive")}</SelectItem>
              <SelectItem value="revoked">{t("Revoked")}</SelectItem>
            </SelectContent>
          </Select>
          <span className="ml-auto text-xs text-muted-foreground">
            {t("Showing {shown} of {total}", {
              shown: filteredShares.length,
              total: shares.length,
            })}
          </span>
          {hasShareFilters ? (
            <Button variant="ghost" size="sm" onClick={clearShareFilters}>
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
                <p className="font-medium">{t("Could not load shares")}</p>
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
            {t("Loading shares")}
          </span>
          {Array.from({ length: 3 }).map((_, index) => (
            <Card key={index}>
              <CardHeader className="space-y-3">
                <Skeleton className="h-5 w-36" />
                <Skeleton className="h-4 w-24" />
              </CardHeader>
              <CardContent className="space-y-3">
                <Skeleton className="h-10 w-full" />
                <Skeleton className="h-4 w-2/3" />
              </CardContent>
            </Card>
          ))}
        </div>
      ) : shares.length === 0 && !error ? (
        <div className="rounded-lg border border-hairline bg-sunken/40 px-6 py-10 text-center">
          <p className="text-[15px] font-semibold">{t("No shares yet")}</p>
          <p className="mt-1 text-sm text-muted-foreground">
            {t("Use “{action}” at the top right to create the first one.", {
              action: t("New share"),
            })}
          </p>
        </div>
      ) : filteredShares.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-3 rounded-lg border border-hairline bg-sunken/40 px-6 py-10 text-center">
          <p className="text-sm font-medium">
            {t("No shares match the current filters.")}
          </p>
          {hasShareFilters ? (
            <Button variant="outline" size="sm" onClick={clearShareFilters}>
              {t("Clear filters")}
            </Button>
          ) : null}
        </div>
      ) : (
        <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
          {filteredShares.slice(0, visibleShareCount).map((share) => (
            <ShareCard
              key={share.id}
              share={share}
              templateName={
                share.templateId
                  ? templateNameById.get(share.templateId)
                  : undefined
              }
              now={now}
              credential={credentials[share.id]}
              deleting={deletingId === share.id}
              rotating={rotatingId === share.id}
              copied={copiedId === share.id}
              onPreview={() => setUrlState({ share: share.id })}
              onAccessLogs={() => setAccessTarget(share)}
              onDevices={() => setDeviceTarget(share)}
              onCopy={() => void handleCopyUrl(share)}
              onEdit={() => setEditingShare(share)}
              onRotate={() => handleRotate(share)}
              onDelete={() => void handleDelete(share)}
            />
          ))}
        </div>
      )}

      <CreateShareDialog
        open={createOpen}
        initialExpression={draftQuery}
        onOpenChange={(next) => {
          setCreateOpen(next)
          if (!next) setDraftQuery("")
        }}
        savedQueries={savedQueries}
        templates={templates}
        chains={chains}
        nodes={catalogNodes}
        loadingNodes={loadingNodes}
        onCreated={handleCreated}
      />
      <EditShareDialog
        key={editingShare ? `${editingShare.id}-${editingShare.updatedAt}` : "share-editor-dialog"}
        share={editingShare}
        savedQueries={savedQueries}
        templates={templates}
        chains={chains}
        nodes={catalogNodes}
        loadingNodes={loadingNodes}
        onSaved={handleSaved}
        onClose={() => setEditingShare(null)}
      />
      <TokenRevealDialog
        key={reveal?.token ?? "token-reveal-dialog"}
        reveal={reveal}
        onClose={() => setReveal(null)}
      />
      <PreviewDialog
        share={previewTarget}
        onClose={() => setUrlState({ share: "" })}
      />
      <ShareAccessLogsDialog
        key={accessTarget?.id ?? "share-access-logs-dialog"}
        share={accessTarget}
        onClose={() => setAccessTarget(null)}
      />
      <ShareDevicesDialog
        key={deviceTarget?.id ?? "share-devices-dialog"}
        share={deviceTarget}
        onClose={() => setDeviceTarget(null)}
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

function ShareCard({
  share,
  templateName,
  now,
  credential,
  deleting,
  rotating,
  copied,
  onPreview,
  onAccessLogs,
  onDevices,
  onCopy,
  onEdit,
  onRotate,
  onDelete,
}: {
  share: Share
  templateName?: string
  now: number
  credential?: ShareCredential
  deleting: boolean
  rotating: boolean
  copied: boolean
  onPreview: () => void
  onAccessLogs: () => void
  onDevices: () => void
  onCopy: () => void
  onEdit: () => void
  onRotate: () => void
  onDelete: () => void
}) {
  const status = shareStatus(share, now)
  const query = share.expression?.trim() || "—"
  const [copyNotice, setCopyNotice] = useState<string | null>(null)
  const noticeId = `share-copy-notice-${share.id}`

  const handleCopyClick = () => {
    if (credential) {
      setCopyNotice(null)
      onCopy()
      return
    }
    setCopyNotice(
      t("This share's full token is no longer available in this session. Use Rotate token to issue a fresh subscription URL."),
    )
  }

  return (
    <Card className="flex flex-col">
      <CardHeader className="gap-3">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <CardTitle as="h2" className="truncate text-base">{share.name}</CardTitle>
            <CardDescription className="mt-1 flex items-center gap-1.5 font-mono text-xs">
              <KeyRound className="size-3.5" />
              <span className="truncate" title={t("Token prefix only; the full token is kept in this browser tab session after creation or rotation.")}>
                {share.tokenPrefix}…
              </span>
            </CardDescription>
          </div>
          <div className="flex shrink-0 flex-col items-end gap-1.5">
            <Badge
              variant="outline"
              className={cn(
                "font-mono",
                share.format === "auto" && "border-primary/40 bg-primary/10 text-primary",
              )}
              title={
                share.format === "auto"
                  ? t("Auto-detects Clash, sing-box, Surge, Loon, Quantumult X, Egern or V2Ray by client User-Agent; supports ?format= override.")
                  : undefined
              }
            >
              {share.format === "auto" ? t("Auto · multi-client") : formatLabel(share.format)}
            </Badge>
            <Badge
              variant="outline"
              className={cn(!status.sentence && "capitalize", status.className)}
              title={share.expiresAt ? formatDateTime(share.expiresAt) : undefined}
            >
              {t(status.label, status.days === undefined ? undefined : { days: status.days })}
            </Badge>
            {share.allowPaid ? (
              <Badge variant="outline" className="badge-warning text-[11px]">
                {t("Includes paid")}
              </Badge>
            ) : null}
          </div>
        </div>
      </CardHeader>
      <CardContent className="flex flex-1 flex-col gap-4">
        <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
          <Badge variant="outline" className="gap-1">
            <FileCode2 className="size-3 text-primary" aria-hidden="true" />
            {templateName || t("Default template")}
          </Badge>
          <Badge variant="outline" className="gap-1">
            <Sparkles className="size-3 text-status-info" aria-hidden="true" />
            {share.selectionMode === "manual"
              ? t("Manual ({count})", { count: share.selectedNodeIds?.length ?? 0 })
              : share.selectionMode === "hybrid"
                ? t("Hybrid ({count} pinned)", {
                    count: share.selectedNodeIds?.length ?? 0,
                  })
                : t("Dynamic")}
          </Badge>
          {share.deduplicate ? (
            <Badge variant="outline" className="badge-success">
              {t("Deduplicated")}
            </Badge>
          ) : null}
          {share.onlyHealthy ? (
            <Badge variant="outline" className="badge-info">
              {t("Healthy only")}
            </Badge>
          ) : null}
          {(share.maxLatencyMs ?? 0) > 0 ? (
            <Badge variant="outline" className="badge-warning">
              {t("Latency ≤ {ms} ms", { ms: share.maxLatencyMs ?? 0 })}
            </Badge>
          ) : null}
          {(share.chainIds?.length ?? 0) > 0 ? (
            <Badge variant="outline" className="badge-warning gap-1">
              <GitBranch className="size-3" aria-hidden="true" />
              {t("{count} chains", { count: share.chainIds?.length ?? 0 })}
            </Badge>
          ) : null}
        </div>
        <div>
          <div className="mb-1 flex items-center justify-between gap-2">
            <p className="text-xs text-muted-foreground">{t("Query")}</p>
            {share.expression?.trim() ? (
              <a
                href={buildHash("nodes", { q: share.expression.trim() })}
                className="inline-flex items-center gap-1 text-xs text-primary hover:underline"
              >
                {t("Nodes")}
                <ExternalLink className="size-3" aria-hidden="true" />
              </a>
            ) : null}
          </div>
          <p
            className={cn(
              "line-clamp-2 rounded-md bg-muted/60 px-2 py-1.5 font-mono text-xs",
              share.expression?.trim() ? "text-foreground" : "text-muted-foreground",
            )}
            title={query}
          >
            {query}
          </p>
        </div>
        {/* Xboard-style device quota & access telemetry */}
        <div className="space-y-2.5 rounded-lg border border-border/80 bg-muted/20 p-2.5 text-xs">
          <div className="space-y-1">
            <div className="flex items-center justify-between gap-2">
              <span className="text-muted-foreground">{t("Devices (24h)")}</span>
              <span className="font-mono font-medium tabular-nums text-foreground">
                {share.activeDevices24h ?? 0}
                {share.maxDevices ? ` / ${share.maxDevices}` : " / ∞"}
                {share.maxDevices > 0 ? (
                  <span className="ml-1.5 text-[11px] text-muted-foreground">
                    ({Math.min(100, Math.round(((share.activeDevices24h ?? 0) / share.maxDevices) * 100))}%)
                  </span>
                ) : null}
              </span>
            </div>
            {share.maxDevices > 0 ? (
              <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
                {(() => {
                  const pct = Math.min(
                    100,
                    Math.round(((share.activeDevices24h ?? 0) / share.maxDevices) * 100),
                  )
                  return (
                    <div
                      className={cn(
                        "h-full rounded-full t-color",
                        pct >= 95
                          ? "bg-status-danger"
                          : pct >= 70
                            ? "bg-status-warning"
                            : "bg-status-success",
                      )}
                      style={{ width: `${Math.max(pct > 0 ? 6 : 0, pct)}%` }}
                    />
                  )
                })()}
              </div>
            ) : null}
          </div>

          <dl className="grid grid-cols-2 gap-2 border-t border-border/60 pt-2">
            <div>
              <dt className="text-[11px] text-muted-foreground">{t("Accesses")}</dt>
              <dd className="mt-0.5">
                <button
                  type="button"
                  onClick={onAccessLogs}
                  className="font-mono font-medium tabular-nums text-primary underline-offset-2 hover:underline focus-visible:rounded focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                >
                  {(share.accessCount ?? 0).toLocaleString()}
                </button>
              </dd>
            </div>
            <div>
              <dt className="text-[11px] text-muted-foreground">{t("Node cap")}</dt>
              <dd className="mt-0.5 font-mono font-medium tabular-nums">
                {share.maxNodes > 0 ? `≤ ${share.maxNodes.toLocaleString()}` : t("Unlimited")}
              </dd>
            </div>
            <div>
              <dt className="text-[11px] text-muted-foreground">{t("Last accessed")}</dt>
              <dd className="mt-0.5 truncate font-medium">
                {share.lastAccessedAt ? formatDateTime(share.lastAccessedAt) : t("Never")}
              </dd>
            </div>
            <div>
              <dt className="text-[11px] text-muted-foreground">{t("Expires")}</dt>
              <dd className="mt-0.5 truncate font-medium">
                {share.expiresAt ? formatDateTime(share.expiresAt) : t("Never")}
              </dd>
            </div>
          </dl>
        </div>
        {credential ? (
          <div className="space-y-1.5 rounded-lg border border-primary/20 bg-primary/5 p-2.5 text-xs">
            <p className="font-medium text-foreground">{t("Subscription URL")}</p>
            <code className="block break-all rounded bg-background/70 px-2 py-1 font-mono text-[11px] text-foreground">
              {credential.url}
            </code>
            <p className="font-medium text-foreground">
              {t("Quick copy by client")}
            </p>
            <div className="flex flex-wrap gap-1.5">
              {(
                [
                  { label: "Auto", suffix: "" },
                  { label: "Clash", suffix: "?format=clash" },
                  { label: "sing-box", suffix: "?format=singbox" },
                  { label: "Surge", suffix: "?format=surge" },
                  { label: "V2Ray", suffix: "?format=v2ray" },
                  { label: "Stash", suffix: "?format=stash" },
                  { label: "Surfboard", suffix: "?format=surfboard" },
                  { label: "Loon", suffix: "?format=loon" },
                  { label: "Quantumult X", suffix: "?format=quantumultx" },
                  { label: "Egern", suffix: "?format=egern" },
                ] as const
              ).map((client) => (
                <button
                  key={client.label}
                  type="button"
                  onClick={() => {
                    void copyToClipboard(`${credential.url}${client.suffix}`)
                      .then(() => {
                        setCopyNotice(
                          t("Copied {client} subscription link.", {
                            client: client.label,
                          }),
                        )
                      })
                      .catch(() => {})
                  }}
                  className="rounded-md border border-border bg-card px-2 py-0.5 font-mono text-[11px] text-foreground transition-colors hover:border-primary/50 hover:text-primary"
                >
                  {client.label}
                </button>
              ))}
            </div>
          </div>
        ) : (
          <p id={noticeId} className="text-xs text-muted-foreground">{t("The full token is not in this browser tab session. Use Rotate token to issue a fresh subscription URL.")}</p>
        )}
        {copyNotice ? (
          <p role="status" className="text-xs text-status-warning">
            {copyNotice}
          </p>
        ) : null}
        <div className="mt-auto flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" onClick={onPreview}>
            <Eye className="size-4" />{t("Preview")}</Button>
          <Button
            variant="outline"
            size="sm"
            onClick={handleCopyClick}
            title={credential ? credential.url : undefined}
            aria-describedby={credential ? undefined : noticeId}
          >
            {copied ? <Check className="size-4" /> : <Copy className="size-4" />}
            {copied ? t("Copied") : t("Copy URL")}
          </Button>
          <Button variant="outline" size="sm" onClick={onEdit} disabled={deleting || rotating}>
            <Pencil className="size-4" />{t("Edit")}</Button>
          <Button variant="outline" size="sm" onClick={onDevices}>
            <ShieldCheck className="size-4" />{t("Devices")}</Button>
          <Button
            variant="outline"
            size="sm"
            onClick={onRotate}
            disabled={deleting || rotating || Boolean(share.revokedAt)}
            aria-busy={rotating}
          >
            <RotateCw className={cn("size-4", rotating && "animate-spin")} />
            {rotating ? t("Rotating…") : t("Rotate token")}
          </Button>
          <Button
            variant="destructive"
            size="sm"
            onClick={onDelete}
            disabled={deleting || rotating}
            aria-busy={deleting}
            className="ml-auto"
          >
            {deleting ? (
              <Loader2 className="size-4 animate-spin" />
            ) : (
              <Trash2 className="size-4" />
            )}
            {share.revokedAt ? t("Delete") : t("Revoke")}
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}

function ShareAccessLogsDialog({
  share,
  onClose,
}: {
  share: Share | null
  onClose: () => void
}) {
  const [accesses, setAccesses] = useState<ShareAccessLog[]>([])
  const [diff, setDiff] = useState<ShareSnapshotDiff | null>(null)
  const [diffLoading, setDiffLoading] = useState(false)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const loadSnapshotDiff = async (shareId: string, accessLogId?: number) => {
    setDiffLoading(true)
    try {
      const nextDiff = await getShareDiff(shareId, accessLogId)
      setDiff(nextDiff)
    } catch {
      setDiff(null)
    } finally {
      setDiffLoading(false)
    }
  }

  useEffect(() => {
    if (!share) return
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setLoading(true)
      setDiffLoading(true)
      setError(null)
      Promise.all([
        listShareAccessLogs(share.id, 200),
        getShareDiff(share.id).catch(() => null),
      ])
        .then(([data, diffData]) => {
          if (!active) return
          setAccesses(data.accesses ?? [])
          setDiff(diffData)
        })
        .catch((err: unknown) => {
          if (active) setError(err instanceof Error ? err.message : t("Failed to load access logs"))
        })
        .finally(() => {
          if (active) {
            setLoading(false)
            setDiffLoading(false)
          }
        })
    })
    return () => {
      active = false
    }
  }, [share])

  return (
    <Dialog open={Boolean(share)} onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("Client pull audit & diff")}</DialogTitle>
          <DialogDescription>
            {t("Recent subscriber requests and live node diff for {name}. Device hashes remain anonymized.", {
              name: share?.name ?? "",
            })}
          </DialogDescription>
        </DialogHeader>
        <div className="min-h-48 space-y-3 py-2">
          {/* Snapshot Diff Strip */}
          {!loading && diff?.hasSnapshot ? (
            <div className="rounded-lg border border-border bg-muted/25 p-3 text-xs">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-medium text-foreground">
                    {t("Live config vs. snapshot")}
                  </span>
                  {diff.snapshotClientKind ? (
                    <Badge variant="outline" className="text-[10px]">
                      {diff.snapshotClientKind}
                    </Badge>
                  ) : null}
                  {diff.upToDate ? (
                    <Badge variant="outline" className="badge-success text-[10px]">
                      {t("Up to date")} · {diff.currentNodeCount}
                    </Badge>
                  ) : (
                    <>
                      <Badge variant="outline" className="badge-success font-mono text-[10px]">
                        +{diff.addedNodes.length} {t("Added")}
                      </Badge>
                      <Badge variant="outline" className="badge-danger font-mono text-[10px]">
                        -{diff.removedNodes.length} {t("Removed")}
                      </Badge>
                    </>
                  )}
                </div>
                <span className="font-mono text-[10px] text-muted-foreground">
                  {diff.snapshotAt ? formatDateTime(diff.snapshotAt) : ""}
                </span>
              </div>
              {!diff.upToDate && (diff.addedNodes.length > 0 || diff.removedNodes.length > 0) ? (
                <div className="mt-2 max-h-28 space-y-1 overflow-y-auto border-t border-border/60 pt-2 font-mono text-[11px]">
                  {diff.addedNodes.map((name) => (
                    <div key={`add-${name}`} className="text-emerald-600 dark:text-emerald-400">
                      + {name}
                    </div>
                  ))}
                  {diff.removedNodes.map((name) => (
                    <div key={`rem-${name}`} className="text-rose-600 dark:text-rose-400">
                      - {name}
                    </div>
                  ))}
                </div>
              ) : null}
            </div>
          ) : null}

          {loading ? (
            <div className="space-y-2" aria-busy="true">
              <span role="status" className="sr-only">{t("Loading access logs")}</span>
              {Array.from({ length: 4 }).map((_, index) => (
                <Skeleton key={index} className="h-9 w-full" />
              ))}
            </div>
          ) : error ? (
            <p role="alert" className="text-sm text-destructive">{error}</p>
          ) : accesses.length === 0 ? (
            <p className="py-10 text-center text-sm text-muted-foreground">
              {t("No subscriber accesses recorded yet.")}
            </p>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full min-w-[640px] border-collapse text-left text-xs" aria-label={t("Share access log table")}>
                <thead>
                  <tr className="border-b text-muted-foreground">
                    <th scope="col" className="py-2 pr-3 font-medium">{t("Time")}</th>
                    <th scope="col" className="py-2 pr-3 font-medium">{t("Client")}</th>
                    <th scope="col" className="py-2 pr-3 font-medium">{t("Status")}</th>
                    <th scope="col" className="py-2 pr-3 font-medium">{t("Nodes")}</th>
                    <th scope="col" className="py-2 pr-3 font-medium">{t("Bytes")}</th>
                    <th scope="col" className="py-2 pr-3 font-medium">{t("Device / ETag")}</th>
                    <th scope="col" className="py-2 text-right font-medium">{t("Diff")}</th>
                  </tr>
                </thead>
                <tbody>
                  {accesses.map((access) => (
                    <tr key={access.id} className="border-b last:border-b-0">
                      <td className="py-2 pr-3 whitespace-nowrap text-muted-foreground">{formatDateTime(access.accessedAt)}</td>
                      <td className="py-2 pr-3">
                        <div className="flex flex-wrap items-center gap-1">
                          <span className="font-medium text-foreground">
                            {access.clientKind || t("Client")}
                          </span>
                          {access.format ? (
                            <Badge variant="outline" className="h-4 px-1 font-mono text-[10px]">
                              {access.format}
                            </Badge>
                          ) : null}
                        </div>
                      </td>
                      <td className="py-2 pr-3">
                        <Badge
                          variant="outline"
                          className={cn(
                            "font-mono",
                            access.status === 429
                              ? "badge-warning"
                              : access.status >= 400
                                ? "badge-danger"
                                : "badge-success",
                          )}
                        >
                          {access.status}
                        </Badge>
                      </td>
                      <td className="py-2 pr-3 tabular-nums">{access.nodeCount || "—"}</td>
                      <td className="py-2 pr-3 tabular-nums">{access.bytes > 0 ? formatAccessBytes(access.bytes) : "—"}</td>
                      <td className="py-2 pr-3 font-mono text-[11px] text-muted-foreground">
                        {access.docEtag ? access.docEtag.replace(/"/g, "").slice(0, 8) : (access.remoteHash ? `${access.remoteHash.slice(0, 10)}…` : "—")}
                      </td>
                      <td className="py-2 text-right">
                        <Button
                          type="button"
                          variant="ghost"
                          size="xs"
                          disabled={diffLoading || !share}
                          onClick={() => share && void loadSnapshotDiff(share.id, access.id)}
                        >
                          {diff?.snapshotId === access.id ? t("Comparing") : t("Compare")}
                        </Button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>{t("Close")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function formatAccessBytes(value: number) {
  const units = ["B", "KB", "MB", "GB"]
  let amount = value
  let index = 0
  while (amount >= 1024 && index < units.length - 1) {
    amount /= 1024
    index += 1
  }
  return `${amount.toFixed(index === 0 || amount >= 10 ? 0 : 1)} ${units[index]}`
}

function CreateShareDialog({
  open,
  initialExpression = "",
  onOpenChange,
  savedQueries,
  templates,
  chains,
  nodes,
  loadingNodes,
  onCreated,
}: {
  open: boolean
  initialExpression?: string
  onOpenChange: (open: boolean) => void
  savedQueries: SavedQuery[]
  templates: DeliveryTemplate[]
  chains: Chain[]
  nodes: ProxyNode[]
  loadingNodes: boolean
  onCreated: (result: ShareTokenResult) => void
}) {
  const [name, setName] = useState("")
  const [nameTemplate, setNameTemplate] = useState("")
  const [nodeScript, setNodeScript] = useState("")
  const [templateId, setTemplateId] = useState(DEFAULT_TEMPLATE_OPTION)
  const [formatTemplates, setFormatTemplates] = useState<Record<string, string>>({})
  const [selectionMode, setSelectionMode] = useState<ShareSelectionMode>("manual")
  const [selectedNodeIds, setSelectedNodeIds] = useState<string[]>([])
  const [savedId, setSavedId] = useState(MANUAL_QUERY)
  const [expression, setExpression] = useState(initialExpression)
  const [excludeRegex, setExcludeRegex] = useState(DEFAULT_EXCLUDE_REGEX)
  const [includeRegex, setIncludeRegex] = useState("")
  const [deduplicate, setDeduplicate] = useState(true)
  const [onlyHealthy, setOnlyHealthy] = useState(false)
  const [maxLatencyMs, setMaxLatencyMs] = useState("")
  const [chainIds, setChainIds] = useState<string[]>([])
  const [format, setFormat] = useState<ShareFormat>("auto")
  const [expiresInDays, setExpiresInDays] = useState("")
  const [maxNodes, setMaxNodes] = useState("")
  const [maxDevices, setMaxDevices] = useState("")
  const [allowPaid, setAllowPaid] = useState(true)
  const [step, setStep] = useState<EditorTab>("nodes")
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!open || !initialExpression) return
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setSelectionMode("dynamic")
      setSavedId(MANUAL_QUERY)
      setExpression(initialExpression)
    })
    return () => {
      active = false
    }
  }, [open, initialExpression])

  const reset = () => {
    setName("")
    setNameTemplate("")
    setNodeScript("")
    setTemplateId(DEFAULT_TEMPLATE_OPTION)
    setFormatTemplates({})
    setSelectionMode("manual")
    setSelectedNodeIds([])
    setSavedId(MANUAL_QUERY)
    setExpression("")
    setExcludeRegex(DEFAULT_EXCLUDE_REGEX)
    setIncludeRegex("")
    setDeduplicate(true)
    setOnlyHealthy(false)
    setMaxLatencyMs("")
    setChainIds([])
    setFormat("auto")
    setExpiresInDays("")
    setMaxNodes("")
    setMaxDevices("")
    setAllowPaid(true)
    setStep("nodes")
    setSaving(false)
    setError(null)
  }

  const handleOpenChange = (next: boolean) => {
    if (!next) reset()
    onOpenChange(next)
  }

  const hasDynamicSelection = savedId !== MANUAL_QUERY || Boolean(expression.trim())
  const hasAnyNodes =
    selectionMode === "manual"
      ? selectedNodeIds.length > 0 || chainIds.length > 0
      : selectionMode === "dynamic"
        ? hasDynamicSelection
        : selectedNodeIds.length > 0 || hasDynamicSelection || chainIds.length > 0
  const canSubmit = Boolean(name.trim()) && hasAnyNodes

  const selectedTemplateName =
    templateId === DEFAULT_TEMPLATE_OPTION
      ? t("Default template")
      : (templates.find((item) => item.id === templateId)?.name ?? t("Default template"))

  const disabledHint = !name.trim()
    ? t("Enter a subscription name to continue.")
    : !hasAnyNodes
      ? t("Pick at least one node, dynamic query, or relay chain.")
      : null

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (step !== "quotas") {
      setStep(stepNav(step).next as EditorTab)
      return
    }
    if (!canSubmit) return
    setSaving(true)
    setError(null)

    const input: CreateShareInput = {
      name: name.trim(),
      nameTemplate: nameTemplate.trim(),
    nodeScript: nodeScript.trim(),
      format,
      selectionMode,
      deduplicate,
      onlyHealthy,
      allowPaid,
    }
    if (templateId !== DEFAULT_TEMPLATE_OPTION) {
      input.templateId = templateId
    }
    if (format === "auto" && Object.keys(formatTemplates).length > 0) {
      input.formatTemplates = formatTemplates
    }
    if (selectionMode === "manual" || selectionMode === "hybrid") {
      input.selectedNodeIds = selectedNodeIds
    }
    if (selectionMode === "dynamic" || selectionMode === "hybrid") {
      if (savedId !== MANUAL_QUERY) {
        input.savedQueryId = savedId
      } else if (expression.trim()) {
        input.expression = expression.trim()
      }
    }
    if (excludeRegex.trim()) {
      input.excludeRegex = excludeRegex.trim()
    }
    if (includeRegex.trim()) {
      input.includeRegex = includeRegex.trim()
    }
    if (chainIds.length > 0) {
      input.chainIds = chainIds
    }
    const days = Number.parseInt(expiresInDays, 10)
    if (expiresInDays.trim() && Number.isFinite(days) && days > 0) {
      input.expiresInDays = days
    }
    const maxN = Number.parseInt(maxNodes, 10)
    if (maxNodes.trim() && Number.isFinite(maxN) && maxN > 0) {
      input.maxNodes = maxN
    }
    const devices = Number.parseInt(maxDevices, 10)
    if (maxDevices.trim() && Number.isFinite(devices) && devices >= 0 && devices <= 10000) {
      input.maxDevices = devices
    }
    const latency = Number.parseInt(maxLatencyMs, 10)
    if (maxLatencyMs.trim() && (!Number.isFinite(latency) || latency < 0 || latency > 600000)) {
      setError(t("Max latency must be 0 (no cap) or between 1 and 600000 ms."))
      setSaving(false)
      return
    }
    if (maxLatencyMs.trim()) {
      input.maxLatencyMs = latency
    }

    try {
      const created = await createShare(input)
      onCreated(created)
      reset()
      onOpenChange(false)
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to create share"))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent className="flex flex-col gap-0 overflow-hidden p-0">
        <form
          onSubmit={(event) => void handleSubmit(event)}
          className="flex min-h-0 flex-1 flex-col"
        >
          <DialogHeader className="border-b border-border px-6 py-4">
            <DialogTitle>{t("New share")}</DialogTitle>
            <DialogDescription>
              {t("Pick a template, choose nodes (manual / dynamic / hybrid), configure filtering & deduplication, and optionally attach relay chains.")}
            </DialogDescription>
          </DialogHeader>

          <div className="min-h-0 flex-1 overflow-y-auto px-6 py-4">
            <ShareEditorForm
              modeKind="create"
              idPrefix="create-share"
              tab={step}
              onTabChange={setStep}
              name={name}
              onNameChange={setName}
              nameTemplate={nameTemplate}
              onNameTemplateChange={setNameTemplate}
              nodeScript={nodeScript}
              onNodeScriptChange={setNodeScript}
              templateId={templateId}
              onTemplateIdChange={setTemplateId}
              formatTemplates={formatTemplates}
              onFormatTemplatesChange={setFormatTemplates}
              format={format}
              onFormatChange={setFormat}
              selectionMode={selectionMode}
              onSelectionModeChange={setSelectionMode}
              selectedNodeIds={selectedNodeIds}
              onSelectedNodeIdsChange={setSelectedNodeIds}
              expression={expression}
              onExpressionChange={setExpression}
              savedQueryId={savedId}
              onSavedQueryIdChange={setSavedId}
              excludeRegex={excludeRegex}
              onExcludeRegexChange={setExcludeRegex}
              includeRegex={includeRegex}
              onIncludeRegexChange={setIncludeRegex}
              deduplicate={deduplicate}
              onDeduplicateChange={setDeduplicate}
              onlyHealthy={onlyHealthy}
              onOnlyHealthyChange={setOnlyHealthy}
              maxLatencyMs={maxLatencyMs}
              onMaxLatencyMsChange={setMaxLatencyMs}
              chainIds={chainIds}
              onChainIdsChange={setChainIds}
              expiresInDays={expiresInDays}
              onExpiresInDaysChange={setExpiresInDays}
              maxNodes={maxNodes}
              onMaxNodesChange={setMaxNodes}
              maxDevices={maxDevices}
              onMaxDevicesChange={setMaxDevices}
              allowPaid={allowPaid}
              onAllowPaidChange={setAllowPaid}
              savedQueries={savedQueries}
              templates={templates}
              chains={chains}
              nodes={nodes}
              loadingNodes={loadingNodes}
              error={error}
            />
          </div>

          <DialogFooter className="flex-col gap-2 border-t border-border bg-muted/20 px-6 py-3 sm:flex-row sm:items-center sm:justify-between">
            <div className="min-w-0 flex-1 text-xs">
              {disabledHint ? (
                <span className="text-muted-foreground">{disabledHint}</span>
              ) : (
                <div className="flex flex-wrap items-center gap-1.5 text-muted-foreground">
                  <Badge variant="outline" className="text-[11px]">
                    {selectedTemplateName}
                  </Badge>
                  <Badge variant="outline" className="text-[11px]">
                    {selectionMode === "manual"
                      ? t("Manual ({count})", { count: selectedNodeIds.length })
                      : selectionMode === "hybrid"
                        ? t("Hybrid ({count} pinned)", { count: selectedNodeIds.length })
                        : t("Dynamic")}
                  </Badge>
                  {deduplicate ? (
                    <Badge variant="outline" className="badge-success text-[11px]">
                      {t("Deduplicated")}
                    </Badge>
                  ) : null}
                  {chainIds.length > 0 ? (
                    <Badge variant="outline" className="badge-warning text-[11px]">
                      {t("{count} chains", { count: chainIds.length })}
                    </Badge>
                  ) : null}
                </div>
              )}
            </div>
            <div className="flex shrink-0 items-center gap-2">
              <Button
                type="button"
                variant="outline"
                onClick={() => handleOpenChange(false)}
              >
                {t("Cancel")}
              </Button>
              {stepNav(step).prev ? (
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => setStep(stepNav(step).prev as EditorTab)}
                >
                  <ChevronLeft className="size-4" aria-hidden="true" />
                  {t("Back")}
                </Button>
              ) : null}
              {stepNav(step).isLast ? (
                <Button type="submit" disabled={saving || !canSubmit} aria-busy={saving}>
                  {saving ? (
                    <Loader2 className="size-4 animate-spin" />
                  ) : (
                    <Share2 className="size-4" />
                  )}
                  {t("Create share")}
                </Button>
              ) : (
                <Button
                  type="button"
                  onClick={() => setStep(stepNav(step).next as EditorTab)}
                >
                  {t("Next")}
                  <ChevronRight className="size-4" aria-hidden="true" />
                </Button>
              )}
            </div>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

// Create and rotate share the same one-time reveal flow: copy first, closing
// needs confirmation, and the plaintext token never reappears afterwards.
function TokenRevealDialog({
  reveal,
  onClose,
}: {
  reveal: TokenReveal | null
  onClose: () => void
}) {
  const [copiedField, setCopiedField] = useState<"token" | "url" | null>(null)
  const [copyError, setCopyError] = useState<string | null>(null)

  const handleOpenChange = (next: boolean) => {
    if (!next) onClose()
  }

  const handleCopy = async (field: "token" | "url", value: string) => {
    setCopyError(null)
    try {
      await copyToClipboard(value)
      setCopiedField(field)
      window.setTimeout(() => {
        setCopiedField((current) => (current === field ? null : current))
      }, 1800)
    } catch {
      setCopyError(t("Could not copy to the clipboard."))
    }
  }

  if (!reveal) return null

  const fullUrl =
    reveal.url.startsWith("http://") || reveal.url.startsWith("https://")
      ? reveal.url
      : `${window.location.origin}${reveal.url}`

  return (
    <>
      <Dialog open onOpenChange={handleOpenChange}>
        <DialogContent
          onPointerDownOutside={(event) => event.preventDefault()}
        >
          <DialogHeader>
            <DialogTitle>{reveal.title}</DialogTitle>
            <DialogDescription>{reveal.description}</DialogDescription>
          </DialogHeader>
          <div className="space-y-4 py-4">
            <div className="flex items-start gap-2 rounded-md border border-warn/30 bg-warn-soft px-3 py-2 text-xs text-status-warning">
              <AlertTriangle className="mt-0.5 size-4 shrink-0" />
              <span>
                <span className="font-semibold">{t("Kept in this browser tab session.")}</span> {t("You can reopen this URL from the share list in this browser tab. Closing the tab clears it. Rotate the token if it leaks.")}
              </span>
            </div>
            <Field label={t("Token")} htmlFor="share-token">
              <div className="flex gap-2">
                <Input
                  id="share-token"
                  readOnly
                  value={reveal.token}
                  className="font-mono text-xs"
                  onFocus={(event) => event.currentTarget.select()}
                />
                <IconTooltip label={t("Copy token")}>
                  <Button
                    type="button"
                    variant="outline"
                    size="icon"
                    onClick={() => void handleCopy("token", reveal.token)}
                    aria-label={t("Copy token")}
                  >
                    {copiedField === "token" ? (
                      <Check className="size-4" />
                    ) : (
                      <Copy className="size-4" />
                    )}
                  </Button>
                </IconTooltip>
              </div>
            </Field>
            <Field label={t("Subscription URL")} htmlFor="share-url">
              <div className="flex gap-2">
                <Input
                  id="share-url"
                  readOnly
                  value={fullUrl}
                  className="font-mono text-xs"
                  onFocus={(event) => event.currentTarget.select()}
                />
                <IconTooltip label={t("Copy subscription URL")}>
                  <Button
                    type="button"
                    variant="outline"
                    size="icon"
                    onClick={() => void handleCopy("url", fullUrl)}
                    aria-label={t("Copy subscription URL")}
                  >
                    {copiedField === "url" ? (
                      <Check className="size-4" />
                    ) : (
                      <Copy className="size-4" />
                    )}
                  </Button>
                </IconTooltip>
              </div>
            </Field>
            {/* SubBoost-style per-client one-click URL copy bar */}
            <div className="space-y-1.5 rounded-lg border border-border bg-muted/30 p-3 text-xs">
              <p className="font-medium text-foreground">
                {t("Direct client links (optional ?format= override)")}
              </p>
              <p className="text-muted-foreground">
                {t("The universal URL above auto-detects Clash, sing-box, Surge, Loon, Quantumult X, Egern, and V2Ray. You can also copy a fixed-format link for any client:")}
              </p>
              <div className="flex flex-wrap gap-1.5 pt-1">
                {(
                  [
                    { id: "clash", label: "Clash / Mihomo", href: `${fullUrl}?format=clash` },
                    { id: "singbox", label: "sing-box", href: `${fullUrl}?format=singbox` },
                    { id: "surge", label: "Surge", href: `${fullUrl}?format=surge` },
                    { id: "v2ray", label: "V2Ray / Shadowrocket", href: `${fullUrl}?format=v2ray` },
                    { id: "stash", label: "Stash", href: `${fullUrl}?format=stash` },
                    { id: "surfboard", label: "Surfboard", href: `${fullUrl}?format=surfboard` },
                    { id: "loon", label: "Loon", href: `${fullUrl}?format=loon` },
                    { id: "quantumultx", label: "Quantumult X", href: `${fullUrl}?format=quantumultx` },
                    { id: "egern", label: "Egern", href: `${fullUrl}?format=egern` },
                  ] as const
                ).map((item) => (
                  <Button
                    key={item.id}
                    type="button"
                    variant="outline"
                    size="xs"
                    onClick={() => void handleCopy("url", item.href)}
                  >
                    <Copy className="size-3" />
                    {item.label}
                  </Button>
                ))}
              </div>
            </div>
            <Suspense fallback={<Skeleton className="h-44 w-full rounded-xl" />}>
              <ShareQrPanel shareName={reveal.share.name} fullUrl={fullUrl} />
            </Suspense>
            <p className="text-xs text-muted-foreground">
              {t("Format")}: {formatLabel(reveal.share.format)} · {t("Query")}:{" "}
              <span className="font-mono">
                {reveal.share.expression?.trim() || t("all visible nodes")}
              </span>
            </p>
            {copyError ? (
              <p role="alert" className="text-xs text-destructive">
                {copyError}
              </p>
            ) : null}
          </div>
          <DialogFooter>
            <Button onClick={() => handleOpenChange(false)}>{t("Done")}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}

function EditShareDialog({
  share,
  savedQueries,
  templates,
  chains,
  nodes,
  loadingNodes,
  onSaved,
  onClose,
}: {
  share: Share | null
  savedQueries: SavedQuery[]
  templates: DeliveryTemplate[]
  chains: Chain[]
  nodes: ProxyNode[]
  loadingNodes: boolean
  onSaved: (share: Share) => void
  onClose: () => void
}) {
  const [name, setName] = useState(() => share?.name ?? "")
  const [nameTemplate, setNameTemplate] = useState(() => share?.nameTemplate ?? "")
  const [nodeScript, setNodeScript] = useState(() => share?.nodeScript ?? "")
  const [templateId, setTemplateId] = useState(
    () => share?.templateId || DEFAULT_TEMPLATE_OPTION,
  )
  const [formatTemplates, setFormatTemplates] = useState<Record<string, string>>(
    () => share?.formatTemplates ?? {},
  )
  const [selectionMode, setSelectionMode] = useState<ShareSelectionMode>(
    () => share?.selectionMode ?? "dynamic",
  )
  const [selectedNodeIds, setSelectedNodeIds] = useState<string[]>(
    () => share?.selectedNodeIds ?? [],
  )
  const [savedId, setSavedId] = useState(() => share?.savedQueryId || MANUAL_QUERY)
  const [expression, setExpression] = useState(() => share?.expression ?? "")
  const [excludeRegex, setExcludeRegex] = useState(() => share?.excludeRegex ?? "")
  const [includeRegex, setIncludeRegex] = useState(() => share?.includeRegex ?? "")
  const [deduplicate, setDeduplicate] = useState(() => share?.deduplicate ?? true)
  const [onlyHealthy, setOnlyHealthy] = useState(() => Boolean(share?.onlyHealthy))
  const [maxLatencyMs, setMaxLatencyMs] = useState(() => String(share?.maxLatencyMs ?? 0))
  const [chainIds, setChainIds] = useState<string[]>(() => share?.chainIds ?? [])
  const [format, setFormat] = useState<ShareFormat>(() => share?.format ?? "auto")
  const [expiresAt, setExpiresAt] = useState(() => toDateTimeLocal(share?.expiresAt))
  const [maxNodes, setMaxNodes] = useState(() => String(share?.maxNodes ?? 5000))
  const [maxDevices, setMaxDevices] = useState(() => String(share?.maxDevices ?? 0))
  const [allowPaid, setAllowPaid] = useState(() => Boolean(share?.allowPaid))
  const [step, setStep] = useState<EditorTab>("nodes")
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (step !== "quotas") {
      setStep(stepNav(step).next as EditorTab)
      return
    }
    if (!share) return
    const trimmedName = name.trim()
    if (!trimmedName) {
      setError(t("Name is required."))
      return
    }
    const hasDynamic = savedId !== MANUAL_QUERY || Boolean(expression.trim())
    if (selectionMode === "dynamic" && !hasDynamic) {
      setError(t("Pick a saved query or enter a query expression."))
      return
    }
    if (selectionMode === "manual" && selectedNodeIds.length === 0 && chainIds.length === 0) {
      setError(t("Select at least one node or relay chain."))
      return
    }
    if (
      selectionMode === "hybrid" &&
      selectedNodeIds.length === 0 &&
      !hasDynamic &&
      chainIds.length === 0
    ) {
      setError(t("Hybrid mode requires selected nodes, a dynamic query, or chains."))
      return
    }
    const maxN = Number.parseInt(maxNodes, 10)
    if (!Number.isFinite(maxN) || maxN < 0 || maxN > 20000) {
      setError(t("Max nodes must be 0 (default) or between 1 and 20000."))
      return
    }
    const devices = Number.parseInt(maxDevices, 10)
    if (!Number.isFinite(devices) || devices < 0 || devices > 10000) {
      setError(t("Device limit must be 0 (unlimited) or between 1 and 10000."))
      return
    }
    const latency = Number.parseInt(maxLatencyMs, 10)
    if (!Number.isFinite(latency) || latency < 0 || latency > 600000) {
      setError(t("Max latency must be 0 (no cap) or between 1 and 600000 ms."))
      return
    }
    const input: UpdateShareInput = {
      name: trimmedName,
      nameTemplate: nameTemplate.trim(),
    nodeScript: nodeScript.trim(),
      format,
      templateId: templateId === DEFAULT_TEMPLATE_OPTION ? "" : templateId,
      formatTemplates: format === "auto" ? formatTemplates : {},
      selectionMode,
      selectedNodeIds,
      excludeRegex: excludeRegex.trim(),
      includeRegex: includeRegex.trim(),
      deduplicate,
      onlyHealthy,
      maxLatencyMs: latency,
      chainIds,
      maxNodes: maxN,
      maxDevices: devices,
      allowPaid,
    }
    if (selectionMode === "manual") {
      input.expression = ""
      input.savedQueryId = ""
    } else if (savedId === MANUAL_QUERY) {
      input.expression = expression.trim()
      input.savedQueryId = ""
    } else {
      input.savedQueryId = savedId
      input.expression = ""
    }
    if (expiresAt.trim()) {
      const timestamp = new Date(expiresAt).getTime()
      const now = Date.now()
      if (!Number.isFinite(timestamp) || timestamp <= now) {
        setError(t("Expiry must be a future date and time."))
        return
      }
      if (timestamp > now + 3650 * 24 * 60 * 60 * 1000) {
        setError(t("Expiry must be within 3650 days."))
        return
      }
      input.expiresAt = new Date(timestamp).toISOString()
    } else if (share.expiresAt) {
      input.expiresAt = null
    }

    setSaving(true)
    setError(null)
    try {
      const updated = await updateShare(share.id, input)
      onSaved(updated)
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to update share"))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={Boolean(share)} onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent className="flex flex-col gap-0 overflow-hidden p-0">
        <form
          onSubmit={(event) => void handleSubmit(event)}
          className="flex min-h-0 flex-1 flex-col"
        >
          <DialogHeader className="border-b border-border px-6 py-4">
            <DialogTitle>{t("Edit share")}</DialogTitle>
            <DialogDescription>
              {t("Changes apply to the subscription immediately. The token is not part of this form; use Rotate token to replace it.")}
            </DialogDescription>
          </DialogHeader>

          <div className="min-h-0 flex-1 overflow-y-auto px-6 py-4">
            <ShareEditorForm
              modeKind="edit"
              idPrefix="edit-share"
              tab={step}
              onTabChange={setStep}
              name={name}
              onNameChange={setName}
              nameTemplate={nameTemplate}
              onNameTemplateChange={setNameTemplate}
              nodeScript={nodeScript}
              onNodeScriptChange={setNodeScript}
              templateId={templateId}
              onTemplateIdChange={setTemplateId}
              formatTemplates={formatTemplates}
              onFormatTemplatesChange={setFormatTemplates}
              format={format}
              onFormatChange={setFormat}
              selectionMode={selectionMode}
              onSelectionModeChange={setSelectionMode}
              selectedNodeIds={selectedNodeIds}
              onSelectedNodeIdsChange={setSelectedNodeIds}
              expression={expression}
              onExpressionChange={setExpression}
              savedQueryId={savedId}
              onSavedQueryIdChange={setSavedId}
              excludeRegex={excludeRegex}
              onExcludeRegexChange={setExcludeRegex}
              includeRegex={includeRegex}
              onIncludeRegexChange={setIncludeRegex}
              deduplicate={deduplicate}
              onDeduplicateChange={setDeduplicate}
              onlyHealthy={onlyHealthy}
              onOnlyHealthyChange={setOnlyHealthy}
              maxLatencyMs={maxLatencyMs}
              onMaxLatencyMsChange={setMaxLatencyMs}
              chainIds={chainIds}
              onChainIdsChange={setChainIds}
              expiresAt={expiresAt}
              onExpiresAtChange={setExpiresAt}
              maxNodes={maxNodes}
              onMaxNodesChange={setMaxNodes}
              maxDevices={maxDevices}
              onMaxDevicesChange={setMaxDevices}
              allowPaid={allowPaid}
              onAllowPaidChange={setAllowPaid}
              savedQueries={savedQueries}
              templates={templates}
              chains={chains}
              nodes={nodes}
              loadingNodes={loadingNodes}
              error={error}
            />
          </div>

          <DialogFooter className="border-t border-border bg-muted/20 px-6 py-3">
            <Button type="button" variant="outline" onClick={onClose}>
              {t("Cancel")}
            </Button>
            {stepNav(step).prev ? (
              <Button
                type="button"
                variant="outline"
                onClick={() => setStep(stepNav(step).prev as EditorTab)}
              >
                <ChevronLeft className="size-4" aria-hidden="true" />
                {t("Back")}
              </Button>
            ) : null}
            {stepNav(step).isLast ? (
              <Button type="submit" disabled={saving} aria-busy={saving}>
                {saving ? (
                  <Loader2 className="size-4 animate-spin" />
                ) : (
                  <Pencil className="size-4" />
                )}
                {t("Save changes")}
              </Button>
            ) : (
              <Button
                type="button"
                onClick={() => setStep(stepNav(step).next as EditorTab)}
              >
                {t("Next")}
                <ChevronRight className="size-4" aria-hidden="true" />
              </Button>
            )}
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function PreviewDialog({ share, onClose }: { share: Share | null; onClose: () => void }) {
  const [previewFormat, setPreviewFormat] = useState<ShareFormat>("clash")
  const [content, setContent] = useState("")
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [copied, setCopied] = useState(false)

  useEffect(() => {
    if (!share) return
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setPreviewFormat(share.format === "auto" ? "clash" : share.format)
    })
    return () => {
      active = false
    }
  }, [share])

  useEffect(() => {
    if (!share) return
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setLoading(true)
      setError(null)
      setContent("")
      setCopied(false)
      const override = previewFormat === share.format ? undefined : previewFormat
      previewShare(share.id, override ?? (share.format === "auto" ? previewFormat : undefined))
        .then((text) => {
          if (active) setContent(text)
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
  }, [share, previewFormat])

  const handleCopy = async () => {
    if (!content) return
    try {
      await copyToClipboard(content)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1800)
    } catch {
      setError(t("Could not copy the rendered config to the clipboard."))
    }
  }

  return (
    <Dialog open={Boolean(share)} onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="truncate">{t("Preview · {name}", { name: share?.name ?? "" })}</DialogTitle>
          <DialogDescription>
            {t("Switch client format below to see what each app receives from this same subscription link.")}
          </DialogDescription>
        </DialogHeader>
        {share ? (
          <>
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-muted/30 px-3 py-2">
              <div className="flex flex-wrap items-center gap-1.5">
                {PREVIEW_CLIENT_FORMATS.map((item) => (
                  <button
                    key={item.value}
                    type="button"
                    onClick={() => setPreviewFormat(item.value)}
                    aria-pressed={previewFormat === item.value}
                    className={cn(
                      "rounded-md border px-2.5 py-1 text-xs transition-colors",
                      previewFormat === item.value
                        ? "border-primary/40 bg-primary/10 font-medium text-primary"
                        : "border-transparent text-muted-foreground hover:bg-muted hover:text-foreground",
                    )}
                  >
                    {t(item.label)}
                  </button>
                ))}
              </div>
              <a
                href="#templates"
                onClick={onClose}
                className="inline-flex items-center gap-1 text-xs text-primary hover:underline"
              >
                <FileCode2 className="size-3.5" aria-hidden="true" />
                {t("Global template")}
              </a>
            </div>
            <SharePreviewWorkbench
              share={share}
              effectiveFormat={previewFormat}
              formatLabel={formatLabel(previewFormat)}
              content={content}
              loading={loading}
              error={error}
            />
          </>
        ) : null}
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>{t("Close")}</Button>
          <Button onClick={() => void handleCopy()} disabled={loading || !content}>
            {copied ? <Check className="size-4" /> : <Copy className="size-4" />}
            {copied ? t("Copied") : t("Copy config")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
