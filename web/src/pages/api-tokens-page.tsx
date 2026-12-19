import { useCallback, useEffect, useMemo, useState, type FormEvent } from "react"
import {
  AlertTriangle,
  Ban,
  Bot,
  Check,
  Copy,
  Eye,
  KeyRound,
  Loader2,
  Pencil,
  Plus,
  RefreshCw,
  RotateCw,
  ShieldCheck,
  Terminal,
  Trash2,
} from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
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
import { IconTooltip } from "@/components/ui/icon-tooltip"
import { Input } from "@/components/ui/input"
import { PageHeader } from "@/components/ui/page-header"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { StatCard } from "@/components/ui/stat-card"
import { t } from "@/lib/i18n"
import { copyToClipboard } from "@/lib/clipboard"
import { formatScopeLabel, scopeActionEmoji, scopeCapabilityLabel } from "@/lib/scope-labels"
import { cn } from "@/lib/utils"
import {
  createApiToken,
  deleteApiToken,
  listApiTokens,
  revealApiToken,
  revokeApiToken,
  rotateApiToken,
  updateApiToken,
  type APIToken,
  type APITokenScope,
} from "@/lib/api"
import { readCacheStale } from "@/lib/api/cache"

interface ScopeGroupMeta {
  id: string
  label: string
  readScope: APITokenScope
  writeScope: APITokenScope
}

const SCOPE_GROUPS: ScopeGroupMeta[] = [
  {
    id: "sources",
    label: "Sources & node import",
    readScope: "sources:read",
    writeScope: "sources:write",
  },
  {
    id: "nodes",
    label: "Nodes, tags & chains",
    readScope: "nodes:read",
    writeScope: "nodes:write",
  },
  {
    id: "detection",
    label: "Detection targets & jobs",
    readScope: "detection:read",
    writeScope: "detection:write",
  },
  {
    id: "routing",
    label: "Routing rules & hosts",
    readScope: "routing:read",
    writeScope: "routing:write",
  },
  {
    id: "shares",
    label: "Subscriptions & templates",
    readScope: "shares:read",
    writeScope: "shares:write",
  },
  {
    id: "pools",
    label: "Proxy pools & runtime",
    readScope: "pools:read",
    writeScope: "pools:write",
  },
]

interface TokenPreset {
  id: string
  label: string
  description: string
  scopes: APITokenScope[]
}

const TOKEN_PRESETS: TokenPreset[] = [
  {
    id: "sources_import",
    label: "Sources & node import",
    description: "Create/update sources, import node lists, refresh subscriptions.",
    scopes: ["sources:read", "sources:write", "nodes:read"],
  },
  {
    id: "detection_ops",
    label: "Detection & targets ops",
    description: "Add detection targets, trigger inspection jobs, inspect node unlocks.",
    scopes: ["detection:read", "detection:write", "nodes:read"],
  },
  {
    id: "agent_ops",
    label: "Source + detection automation",
    description: "Manage sources, import nodes, add detection targets & inspect results.",
    scopes: ["sources:read", "sources:write", "nodes:read", "nodes:write", "detection:read", "detection:write"],
  },
  {
    id: "readonly",
    label: "Read-only observer",
    description: "Inspect sources, nodes, detection logs, routing & pools safely.",
    scopes: ["sources:read", "nodes:read", "detection:read", "routing:read", "shares:read", "pools:read"],
  },
  {
    id: "admin",
    label: "Full API access",
    description: "Unrestricted API automation across all resources (except token management).",
    scopes: ["admin:all"],
  },
]

const EXPIRY_OPTIONS = [
  { value: "never", label: "Never expires", days: undefined },
  { value: "7", label: "7 days", days: 7 },
  { value: "30", label: "30 days", days: 30 },
  { value: "90", label: "90 days", days: 90 },
  { value: "365", label: "1 year", days: 365 },
] as const

function formatDateTime(value?: string): string {
  if (!value) return t("Never")
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return value
  return d.toLocaleString()
}

function toDateTimeLocalInput(value?: string): string {
  if (!value) return ""
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return ""
  const pad = (n: number) => String(n).padStart(2, "0")
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function tokenStatus(token: APIToken): "active" | "revoked" | "expired" {
  if (token.revokedAt) return "revoked"
  if (token.expiresAt && new Date(token.expiresAt).getTime() <= Date.now()) return "expired"
  return "active"
}

function buildMCPConfigJSON(baseUrl: string, token: string): string {
  return JSON.stringify(
    {
      mcpServers: {
        haomesh: {
          url: `${baseUrl}/api/v1/mcp`,
          headers: {
            Authorization: `Bearer ${token}`,
          },
        },
      },
    },
    null,
    2,
  )
}

function buildAgentPrompt(baseUrl: string, token: string, scopes: string[]): string {
  return [
    `# HaoMesh External Agent API & MCP Access`,
    `- Base URL: ${baseUrl}`,
    `- MCP Streamable HTTP URL: ${baseUrl}/api/v1/mcp`,
    `- Header: Authorization: Bearer ${token}`,
    `- Alternative Header: X-API-Key: ${token}`,
    `- Granted Scopes: ${scopes.join(", ")}`,
    ``,
    `## Common REST Operations`,
    `1. Verify Token & Scopes:`,
    `   GET ${baseUrl}/api/v1/auth/status`,
    ``,
    `2. Add a Subscription or Manual Source (requires sources:write):`,
    `   POST ${baseUrl}/api/v1/sources`,
    `   Body: {"name":"agent-import","kind":"manual","visibility":"private","trustClass":"T2","category":"unclassified"}`,
    ``,
    `3. Import Nodes into a Source (requires sources:write):`,
    `   POST ${baseUrl}/api/v1/sources/{sourceId}/import`,
    `   Body: {"content":"ss://...\\nvless://..."}`,
    ``,
    `4. Add a Detection Target (requires detection:write):`,
    `   POST ${baseUrl}/api/v1/detection-targets`,
    `   Body: {"name":"Grok / x.ai","category":"unlock","endpoint":"https://x.ai","matchDomains":["x.ai"],"tagSlug":"grok","enabled":true}`,
    ``,
    `5. Trigger Inspection Job (requires detection:write):`,
    `   POST ${baseUrl}/api/v1/inspection-jobs`,
    `   Body: {"scope":"enabled:true","checks":["probe","ip","unlock"]}`,
  ].join("\n")
}

export function ApiTokensPage() {
  // Paint the previous payload first, then revalidate, so returning to the page
  // never shows an empty token list while the load is in flight.
  const [tokens, setTokens] = useState<APIToken[]>(
    () => readCacheStale<{ tokens: APIToken[] }>("/api/v1/api-tokens")?.tokens ?? [],
  )
  const [loading, setLoading] = useState(
    () => readCacheStale<{ tokens: APIToken[] }>("/api/v1/api-tokens") === undefined,
  )
  const [error, setError] = useState<string | null>(null)
  const [actionError, setActionError] = useState<string | null>(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [revealed, setRevealed] = useState<{ token: APIToken; plaintext: string } | null>(null)
  const [editTarget, setEditTarget] = useState<APIToken | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<APIToken | null>(null)
  const [busyId, setBusyId] = useState<string | null>(null)
  const [copiedKey, setCopiedKey] = useState<string | null>(null)

  const baseUrl = typeof window !== "undefined" ? window.location.origin : ""

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const res = await listApiTokens()
      setTokens(res.tokens ?? [])
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to load API tokens"))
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
    let active = 0
    let revoked = 0
    let expired = 0
    for (const tok of tokens) {
      const status = tokenStatus(tok)
      if (status === "active") active += 1
      else if (status === "revoked") revoked += 1
      else expired += 1
    }
    return { total: tokens.length, active, inactive: revoked + expired }
  }, [tokens])

  const copyText = async (key: string, text: string) => {
    try {
      await copyToClipboard(text)
      setCopiedKey(key)
      window.setTimeout(() => {
        setCopiedKey((prev) => (prev === key ? null : prev))
      }, 1800)
    } catch {
      // Clipboard API may be unavailable in restricted contexts.
    }
  }

  const handleRevoke = async (token: APIToken) => {
    setBusyId(token.id)
    setActionError(null)
    try {
      await revokeApiToken(token.id)
      await load()
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to revoke API token"))
    } finally {
      setBusyId(null)
    }
  }

  const handleReveal = async (token: APIToken) => {
    setBusyId(token.id)
    setActionError(null)
    try {
      const res = await revealApiToken(token.id)
      setRevealed({ token, plaintext: res.plaintext })
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to reveal API token"))
    } finally {
      setBusyId(null)
    }
  }

  const handleRotate = async (token: APIToken) => {
    setBusyId(token.id)
    setActionError(null)
    try {
      const res = await rotateApiToken(token.id)
      setRevealed(res)
      await load()
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to rotate API token"))
    } finally {
      setBusyId(null)
    }
  }

  const handleDelete = async (token: APIToken) => {
    setBusyId(token.id)
    setActionError(null)
    try {
      await deleteApiToken(token.id)
      setDeleteTarget(null)
      await load()
    } catch (err) {
      setActionError(err instanceof Error ? err.message : t("Failed to delete API token"))
    } finally {
      setBusyId(null)
    }
  }

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("API Tokens & External Access")}
        description={t("Issue scoped bearer tokens so external agents or automation scripts can manage sources, import nodes and add detection targets.")}
        actions={
          <>
            <Button variant="outline" size="sm" onClick={() => void load()} disabled={loading}>
              <RefreshCw className={cn("size-4", loading && "animate-spin")} />
              {t("Refresh")}
            </Button>
            <Button size="sm" onClick={() => setCreateOpen(true)}>
              <Plus className="size-4" />
              {t("New API token")}
            </Button>
          </>
        }
      />

      <div className="grid grid-cols-2 gap-3 xl:grid-cols-3">
        <StatCard icon={KeyRound} label={t("Total tokens")} value={stats.total} />
        <StatCard icon={ShieldCheck} label={t("Active tokens")} value={stats.active} />
        <StatCard icon={Ban} label={t("Revoked / expired")} value={stats.inactive} />
      </div>

      <Card>
        <CardContent className="flex flex-col gap-3 py-4 sm:flex-row sm:items-center sm:justify-between">
          <div className="min-w-0 space-y-1">
            <div className="flex items-center gap-2 text-xs font-medium text-foreground">
              <Bot className="size-3.5 text-primary" aria-hidden="true" />
              {t("External Agent Endpoint")}
            </div>
            <p className="text-xs text-muted-foreground">
              {t("Pass Authorization: Bearer <token> or X-API-Key: <token> against the base URL below. Token management endpoints remain restricted to interactive browser login.")}
            </p>
            <div className="flex flex-wrap items-center gap-2 pt-1">
              <code className="rounded border border-border bg-muted/40 px-2 py-1 font-mono text-xs text-foreground">
                {baseUrl}/api/v1/mcp
              </code>
              <Button
                variant="outline"
                size="sm"
                className="h-7 px-2.5 text-xs"
                onClick={() => void copyText("mcp-json", buildMCPConfigJSON(baseUrl, "<YOUR_API_TOKEN>"))}
              >
                {copiedKey === "mcp-json" ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                {copiedKey === "mcp-json" ? t("Copied MCP JSON") : t("Copy MCP config (mcpServers)")}
              </Button>
              <Button
                variant="outline"
                size="sm"
                className="h-7 px-2.5 text-xs"
                onClick={() => void copyText("base-url", baseUrl)}
              >
                {copiedKey === "base-url" ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                {copiedKey === "base-url" ? t("Copied") : t("Copy site URL")}
              </Button>
              <Button
                variant="outline"
                size="sm"
                className="h-7 px-2.5 text-xs"
                onClick={() =>
                  void copyText(
                    "agent-spec",
                    buildAgentPrompt(baseUrl, "<YOUR_API_TOKEN>", ["sources:write", "detection:write"]),
                  )
                }
              >
                {copiedKey === "agent-spec" ? <Check className="size-3.5" /> : <Terminal className="size-3.5" />}
                {copiedKey === "agent-spec" ? t("Copied prompt") : t("Copy agent integration guide")}
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>

      {actionError ? (
        <p role="alert" className="text-sm text-destructive">
          {actionError}
        </p>
      ) : null}

      {error ? (
        <Card role="alert" className="border-destructive/30 bg-destructive/5">
          <CardContent className="flex flex-col gap-3 p-5 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex items-start gap-3">
              <AlertTriangle className="mt-0.5 size-5 text-destructive" />
              <div>
                <p className="font-medium">{t("Could not load API tokens")}</p>
                <p className="text-sm text-muted-foreground">{error}</p>
              </div>
            </div>
            <Button variant="outline" size="sm" onClick={() => void load()}>
              {t("Retry")}
            </Button>
          </CardContent>
        </Card>
      ) : loading ? (
        <div className="space-y-2 rounded-lg border border-border bg-card p-4" aria-busy="true">
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
        </div>
      ) : tokens.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-3 rounded-lg border border-hairline bg-sunken/40 px-6 py-12 text-center">
          <div className="flex size-11 items-center justify-center rounded-full bg-muted">
            <KeyRound className="size-5 text-muted-foreground" />
          </div>
          <div>
            <p className="text-base font-medium">{t("No API tokens yet")}</p>
            <p className="mt-1 max-w-md text-xs text-muted-foreground">
              {t("Create a scoped token to allow external agents to add sources, import node lists or configure detection targets.")}
            </p>
          </div>
          <Button size="sm" onClick={() => setCreateOpen(true)}>
            <Plus className="size-4" />
            {t("Create your first API token")}
          </Button>
        </div>
      ) : (
        <div className="overflow-x-auto rounded-lg border border-border bg-card">
          <table className="w-full border-collapse text-left text-xs" aria-label={t("API tokens")}>
            <thead>
              <tr className="border-b border-border bg-muted/30 text-[11px] font-medium text-muted-foreground">
                <th className="px-3.5 py-2.5">{t("Name")}</th>
                <th className="px-3.5 py-2.5">{t("Permissions (scopes)")}</th>
                <th className="px-3.5 py-2.5">{t("Last used")}</th>
                <th className="px-3.5 py-2.5">{t("Expiry & status")}</th>
                <th className="px-3.5 py-2.5 text-right">{t("Actions")}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border/70">
              {tokens.map((tok) => {
                const status = tokenStatus(tok)
                const busy = busyId === tok.id
                return (
                  <tr
                    key={tok.id}
                    className="transition-colors odd:bg-transparent even:bg-muted/[0.07] hover:bg-muted/20"
                  >
                    <td className="px-3.5 py-3 align-top">
                      <div className="font-medium text-foreground">{tok.name}</div>
                    </td>
                    <td className="px-3.5 py-3 align-top">
                      <div className="flex flex-wrap gap-1">
                        {tok.scopes.map((scope) => (
                          <Badge
                            key={scope}
                            variant="outline"
                            aria-label={formatScopeLabel(scope)}
                            title={formatScopeLabel(scope)}
                            className={cn(
                              "gap-1 px-1.5 text-[11px] leading-5",
                              scope === "admin:all" ? "border-primary/40 bg-primary/5 text-primary" : "",
                            )}
                          >
                            <span>{scopeCapabilityLabel(scope)}</span>
                            {scopeActionEmoji(scope) ? (
                              <span aria-hidden="true">{scopeActionEmoji(scope)}</span>
                            ) : null}
                          </Badge>
                        ))}
                      </div>
                    </td>
                    <td className="px-3.5 py-3 align-top text-muted-foreground">
                      <div>{formatDateTime(tok.lastUsedAt)}</div>
                      <div className="mt-0.5 text-[11px]">
                        {t("Created {date}", { date: formatDateTime(tok.createdAt) })}
                      </div>
                    </td>
                    <td className="px-3.5 py-3 align-top">
                      <div className="flex flex-col items-start gap-1">
                        <Badge
                          variant="outline"
                          className={cn(
                            status === "active"
                              ? "badge-success"
                              : status === "revoked"
                                ? "badge-danger"
                                : "badge-warning",
                          )}
                        >
                          {status === "active"
                            ? t("Active")
                            : status === "revoked"
                              ? t("Revoked")
                              : t("Expired")}
                        </Badge>
                        <span className="text-[11px] text-muted-foreground">
                          {tok.expiresAt
                            ? t("Expires: {date}", { date: formatDateTime(tok.expiresAt) })
                            : t("Never expires")}
                        </span>
                      </div>
                    </td>
                    <td className="px-3.5 py-3 text-right align-top">
                      <div className="inline-flex items-center justify-end gap-1">
                        {tok.recoverable ? (
                          <IconTooltip label={t("View token")}>
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              disabled={busy}
                              onClick={() => void handleReveal(tok)}
                              aria-label={t("View token")}
                            >
                              {busy ? <Loader2 className="size-4 animate-spin" /> : <Eye className="size-4" />}
                            </Button>
                          </IconTooltip>
                        ) : status === "active" ? (
                          <IconTooltip label={t("Rotate token to enable viewing")}>
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              disabled={busy}
                              onClick={() => void handleRotate(tok)}
                              aria-label={t("Rotate token to enable viewing")}
                            >
                              {busy ? <Loader2 className="size-4 animate-spin" /> : <RotateCw className="size-4" />}
                            </Button>
                          </IconTooltip>
                        ) : null}
                        <IconTooltip label={t("Edit token")}>
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            disabled={busy}
                            onClick={() => setEditTarget(tok)}
                            aria-label={t("Edit token")}
                          >
                            <Pencil className="size-4" />
                          </Button>
                        </IconTooltip>
                        {status === "active" ? (
                          <IconTooltip label={t("Revoke token")}>
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              disabled={busy}
                              onClick={() => void handleRevoke(tok)}
                              aria-label={t("Revoke token")}
                            >
                              {busy ? <Loader2 className="size-4 animate-spin" /> : <Ban className="size-4" />}
                            </Button>
                          </IconTooltip>
                        ) : null}
                        <IconTooltip label={t("Delete token")}>
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            className="text-muted-foreground hover:text-destructive"
                            disabled={busy}
                            onClick={() => setDeleteTarget(tok)}
                            aria-label={t("Delete token")}
                          >
                            <Trash2 className="size-4" />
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
      )}

      <CreateAPITokenDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        onCreated={(result) => {
          setCreateOpen(false)
          setRevealed(result)
          void load()
        }}
      />

      <RevealAPITokenDialog
        revealed={revealed}
        baseUrl={baseUrl}
        onClose={() => setRevealed(null)}
      />

      <EditAPITokenDialog
        key={editTarget?.id ?? "edit-token"}
        token={editTarget}
        onClose={() => setEditTarget(null)}
        onSaved={(updated) => {
          setTokens((current) => current.map((item) => (item.id === updated.id ? updated : item)))
          setEditTarget(null)
        }}
      />

      <Dialog open={Boolean(deleteTarget)} onOpenChange={(open) => (!open ? setDeleteTarget(null) : undefined)}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>{t("Delete API token")}</DialogTitle>
            <DialogDescription>
              {t("Permanently remove token \"{name}\"? Any external agent using it will immediately receive 401 Unauthorized.", {
                name: deleteTarget?.name ?? "",
              })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDeleteTarget(null)}>
              {t("Cancel")}
            </Button>
            <Button
              variant="destructive"
              disabled={!deleteTarget || busyId === deleteTarget.id}
              onClick={() => (deleteTarget ? void handleDelete(deleteTarget) : undefined)}
            >
              {busyId === deleteTarget?.id ? <Loader2 className="size-4 animate-spin" /> : <Trash2 className="size-4" />}
              {t("Delete permanently")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

function CreateAPITokenDialog({
  open,
  onOpenChange,
  onCreated,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onCreated: (result: { token: APIToken; plaintext: string }) => void
}) {
  const [name, setName] = useState("")
  const [selectedScopes, setSelectedScopes] = useState<APITokenScope[]>([
    "sources:read",
    "sources:write",
    "nodes:read",
  ])
  const [expiry, setExpiry] = useState<string>("never")
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const toggleScope = (scope: APITokenScope, checked: boolean) => {
    setSelectedScopes((prev) => {
      if (scope === "admin:all") {
        return checked ? ["admin:all"] : []
      }
      const filtered = prev.filter((item) => item !== "admin:all" && item !== scope)
      return checked ? [...filtered, scope] : filtered
    })
  }

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (!name.trim()) {
      setError(t("Token name is required"))
      return
    }
    if (selectedScopes.length === 0) {
      setError(t("Select at least one permission scope"))
      return
    }
    const expiryMeta = EXPIRY_OPTIONS.find((item) => item.value === expiry)
    setSaving(true)
    setError(null)
    try {
      const res = await createApiToken({
        name: name.trim(),
        scopes: selectedScopes,
        expiresInDays: expiryMeta?.days,
      })
      setName("")
      onCreated(res)
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to create API token"))
    } finally {
      setSaving(false)
    }
  }

  const isAdminAll = selectedScopes.includes("admin:all")

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[88vh] max-w-2xl overflow-y-auto">
        <form onSubmit={(event) => void handleSubmit(event)}>
          <DialogHeader>
            <DialogTitle>{t("New API token")}</DialogTitle>
            <DialogDescription>
              {t("Grant least-privilege scopes for external agents or scripts. Owners and admins can view the token again from the list.")}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-4 py-4">
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Token name")} htmlFor="new-token-name">
                <Input
                  id="new-token-name"
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                  placeholder={t("e.g. Claude Agent Ops")}
                  autoFocus
                />
              </Field>
              <Field label={t("Expiration")} htmlFor="new-token-expiry">
                <Select value={expiry} onValueChange={setExpiry}>
                  <SelectTrigger id="new-token-expiry" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {EXPIRY_OPTIONS.map((item) => (
                      <SelectItem key={item.value} value={item.value}>
                        {t(item.label)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
            </div>

            <div className="space-y-2">
              <p className="text-xs font-medium text-foreground">{t("Quick permission presets")}</p>
              <div className="flex flex-wrap gap-1.5">
                {TOKEN_PRESETS.map((preset) => (
                  <Button
                    key={preset.id}
                    type="button"
                    variant="outline"
                    size="sm"
                    className="h-7 px-2.5 text-xs"
                    title={t(preset.description)}
                    onClick={() => setSelectedScopes([...preset.scopes])}
                  >
                    {t(preset.label)}
                  </Button>
                ))}
              </div>
            </div>

            <div className="space-y-2">
              <p className="text-xs font-medium text-foreground">{t("Permission scopes")}</p>
              <div className="overflow-hidden rounded-lg border border-border">
                <div className="grid grid-cols-[minmax(0,1fr)_5rem_5rem] items-center gap-2 border-b border-border/70 bg-muted/20 px-3 py-1.5 text-[11px] font-medium text-muted-foreground">
                  <span>{t("Capability")}</span>
                  <span className="text-center text-sm" title={t("Read")} aria-label={t("Read")}>👁️</span>
                  <span className="text-center text-sm" title={t("Write")} aria-label={t("Write")}>✏️</span>
                </div>
                <div className="divide-y divide-border/70">
                  {SCOPE_GROUPS.map((group) => {
                    const readChecked = isAdminAll || selectedScopes.includes(group.readScope)
                    const writeChecked = isAdminAll || selectedScopes.includes(group.writeScope)
                    return (
                      <div
                        key={group.id}
                        className="grid grid-cols-[minmax(0,1fr)_5rem_5rem] items-center gap-2 px-3 py-2 text-xs odd:bg-transparent even:bg-muted/[0.07]"
                      >
                        <span className="font-medium text-foreground">{t(group.label)}</span>
                        <div className="flex justify-center">
                          <Checkbox
                            aria-label={`${t(group.label)} · ${t("Read")}`}
                            checked={readChecked}
                            disabled={isAdminAll}
                            onCheckedChange={(checked) => toggleScope(group.readScope, checked === true)}
                          />
                        </div>
                        <div className="flex justify-center">
                          <Checkbox
                            aria-label={`${t(group.label)} · ${t("Write")}`}
                            checked={writeChecked}
                            disabled={isAdminAll}
                            onCheckedChange={(checked) => toggleScope(group.writeScope, checked === true)}
                          />
                        </div>
                      </div>
                    )
                  })}
                </div>
                <div className="flex flex-wrap items-center gap-2 border-t border-border/70 bg-primary/[0.03] px-3 py-2 text-xs">
                  <Checkbox
                    aria-label={formatScopeLabel("admin:all")}
                    checked={isAdminAll}
                    onCheckedChange={(checked) => toggleScope("admin:all", checked === true)}
                  />
                  <div>
                    <span className="font-medium text-foreground">{formatScopeLabel("admin:all")}</span>
                    <p className="text-[11px] text-muted-foreground">
                      {t("Grants all operational scopes; cannot create or revoke API tokens.")}
                    </p>
                  </div>
                </div>
              </div>
            </div>

            {error ? (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            ) : null}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t("Cancel")}
            </Button>
            <Button type="submit" disabled={saving || !name.trim() || selectedScopes.length === 0}>
              {saving ? <Loader2 className="size-4 animate-spin" /> : <KeyRound className="size-4" />}
              {t("Generate token")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function EditAPITokenDialog({
  token,
  onClose,
  onSaved,
}: {
  token: APIToken | null
  onClose: () => void
  onSaved: (token: APIToken) => void
}) {
  const [name, setName] = useState(token?.name ?? "")
  const [selectedScopes, setSelectedScopes] = useState<APITokenScope[]>(token?.scopes ?? [])
  const [expiresLocal, setExpiresLocal] = useState(() => toDateTimeLocalInput(token?.expiresAt))
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  if (!token) return null

  const toggleScope = (scope: APITokenScope, checked: boolean) => {
    setSelectedScopes((prev) => {
      if (scope === "admin:all") return checked ? ["admin:all"] : []
      const filtered = prev.filter((item) => item !== "admin:all" && item !== scope)
      return checked ? [...filtered, scope] : filtered
    })
  }

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (!name.trim()) {
      setError(t("Token name is required"))
      return
    }
    if (selectedScopes.length === 0) {
      setError(t("Select at least one permission scope"))
      return
    }
    let expiresAt: string | undefined
    if (expiresLocal.trim()) {
      const parsed = new Date(expiresLocal)
      if (Number.isNaN(parsed.getTime())) {
        setError(t("Invalid expiry date"))
        return
      }
      expiresAt = parsed.toISOString()
    }
    setSaving(true)
    setError(null)
    try {
      const res = await updateApiToken(token.id, {
        name: name.trim(),
        scopes: selectedScopes,
        ...(expiresAt ? { expiresAt } : { clearExpiresAt: true }),
      })
      onSaved(res.token)
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to update API token"))
    } finally {
      setSaving(false)
    }
  }

  const isAdminAll = selectedScopes.includes("admin:all")

  return (
    <Dialog open onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent className="max-h-[88vh] max-w-2xl overflow-y-auto">
        <form onSubmit={(event) => void handleSubmit(event)}>
          <DialogHeader>
            <DialogTitle>{t("Edit API token")}</DialogTitle>
            <DialogDescription>
              {t("Update the token's name, permissions and expiry. The secret itself is not changed; rotate the token to issue a new secret.")}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-4 py-4">
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("Token name")} htmlFor="edit-token-name">
                <Input
                  id="edit-token-name"
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                  placeholder={t("e.g. Claude Agent Ops")}
                />
              </Field>
              <Field label={t("Expires at (optional)")} htmlFor="edit-token-expiry">
                <Input
                  id="edit-token-expiry"
                  type="datetime-local"
                  value={expiresLocal}
                  onChange={(event) => setExpiresLocal(event.target.value)}
                />
              </Field>
            </div>
            <div className="space-y-2">
              <p className="text-xs font-medium text-foreground">{t("Permission scopes")}</p>
              <div className="overflow-hidden rounded-lg border border-border">
                <div className="grid grid-cols-[minmax(0,1fr)_5rem_5rem] items-center gap-2 border-b border-border/70 bg-muted/20 px-3 py-1.5 text-[11px] font-medium text-muted-foreground">
                  <span>{t("Capability")}</span>
                  <span className="text-center text-sm" title={t("Read")} aria-label={t("Read")}>👁️</span>
                  <span className="text-center text-sm" title={t("Write")} aria-label={t("Write")}>✏️</span>
                </div>
                <div className="divide-y divide-border/70">
                  {SCOPE_GROUPS.map((group) => (
                    <div
                      key={group.id}
                      className="grid grid-cols-[minmax(0,1fr)_5rem_5rem] items-center gap-2 px-3 py-2 text-xs"
                    >
                      <span className="font-medium text-foreground">{t(group.label)}</span>
                      <div className="flex justify-center">
                        <Checkbox
                          aria-label={`${t(group.label)} · ${t("Read")}`}
                          checked={isAdminAll || selectedScopes.includes(group.readScope)}
                          disabled={isAdminAll}
                          onCheckedChange={(checked) => toggleScope(group.readScope, checked === true)}
                        />
                      </div>
                      <div className="flex justify-center">
                        <Checkbox
                          aria-label={`${t(group.label)} · ${t("Write")}`}
                          checked={isAdminAll || selectedScopes.includes(group.writeScope)}
                          disabled={isAdminAll}
                          onCheckedChange={(checked) => toggleScope(group.writeScope, checked === true)}
                        />
                      </div>
                    </div>
                  ))}
                </div>
                <div className="flex flex-wrap items-center gap-2 border-t border-border/70 bg-primary/[0.03] px-3 py-2 text-xs">
                  <Checkbox
                    aria-label={formatScopeLabel("admin:all")}
                    checked={isAdminAll}
                    onCheckedChange={(checked) => toggleScope("admin:all", checked === true)}
                  />
                  <span className="font-medium text-foreground">{formatScopeLabel("admin:all")}</span>
                </div>
              </div>
            </div>
            {error ? <p role="alert" className="text-sm text-destructive">{error}</p> : null}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t("Cancel")}
            </Button>
            <Button type="submit" disabled={saving} aria-busy={saving}>
              {saving ? <Loader2 className="size-4 animate-spin" /> : <Pencil className="size-4" />}
              {t("Save changes")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function RevealAPITokenDialog({
  revealed,
  baseUrl,
  onClose,
}: {
  revealed: { token: APIToken; plaintext: string } | null
  baseUrl: string
  onClose: () => void
}) {
  const [copiedToken, setCopiedToken] = useState(false)
  const [copiedMCP, setCopiedMCP] = useState(false)
  const [copiedBundle, setCopiedBundle] = useState(false)

  if (!revealed) return null

  const mcpConfig = buildMCPConfigJSON(baseUrl, revealed.plaintext)
  const agentPrompt = buildAgentPrompt(baseUrl, revealed.plaintext, revealed.token.scopes)

  const copyToken = async () => {
    try {
      await copyToClipboard(revealed.plaintext)
      setCopiedToken(true)
      window.setTimeout(() => setCopiedToken(false), 1800)
    } catch {
      // Ignore clipboard failures.
    }
  }

  const copyMCP = async () => {
    try {
      await copyToClipboard(mcpConfig)
      setCopiedMCP(true)
      window.setTimeout(() => setCopiedMCP(false), 1800)
    } catch {
      // Ignore clipboard failures.
    }
  }

  const copyBundle = async () => {
    try {
      await copyToClipboard(agentPrompt)
      setCopiedBundle(true)
      window.setTimeout(() => setCopiedBundle(false), 1800)
    } catch {
      // Ignore clipboard failures.
    }
  }

  return (
    <Dialog open={Boolean(revealed)} onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent className="max-h-[88vh] max-w-2xl overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{t("API token generated")}</DialogTitle>
          <DialogDescription>
            {t("Keep this token safe. Owners and admins can view it again from the list; rotate or revoke it if it leaks.")}
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4 py-3">
          <div className="space-y-1.5 rounded-lg border border-warn/40 bg-warn-soft/50 p-3">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-medium text-foreground">{revealed.token.name}</span>
              <Button type="button" size="sm" variant="outline" className="h-7 px-2.5 text-xs" onClick={() => void copyToken()}>
                {copiedToken ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                {copiedToken ? t("Copied") : t("Copy token")}
              </Button>
            </div>
            <code className="block break-all rounded border border-border bg-background px-2.5 py-2 font-mono text-xs text-foreground">
              {revealed.plaintext}
            </code>
          </div>

          <div className="space-y-1.5">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-medium text-foreground">{t("MCP Server config (Claude / Cursor / OpenClaw)")}</span>
              <Button type="button" size="sm" variant="outline" className="h-7 px-2.5 text-xs" onClick={() => void copyMCP()}>
                {copiedMCP ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                {copiedMCP ? t("Copied MCP JSON") : t("Copy MCP config (mcpServers)")}
              </Button>
            </div>
            <pre className="max-h-40 overflow-auto rounded-lg border border-border bg-muted/30 p-3 font-mono text-[11px] leading-relaxed text-foreground">
              {mcpConfig}
            </pre>
          </div>

          <div className="space-y-1.5">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-medium text-foreground">{t("Ready-to-paste external Agent config")}</span>
              <Button type="button" size="sm" variant="outline" className="h-7 px-2.5 text-xs" onClick={() => void copyBundle()}>
                {copiedBundle ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                {copiedBundle ? t("Copied bundle") : t("Copy site URL + token + guide")}
              </Button>
            </div>
            <pre className="max-h-52 overflow-auto rounded-lg border border-border bg-muted/30 p-3 font-mono text-[11px] leading-relaxed text-foreground">
              {agentPrompt}
            </pre>
          </div>
        </div>
        <DialogFooter>
          <Button type="button" onClick={onClose}>
            {t("Done")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
