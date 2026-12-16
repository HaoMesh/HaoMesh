import { useCallback, useEffect, useState, type FormEvent } from "react"
import {
  AlertTriangle,
  CopyPlus,
  GitBranch,
  Globe2,
  Loader2,
  Pencil,
  Plus,
  RefreshCw,
  RotateCcw,
  ShieldAlert,
  ShieldCheck,
  Timer,
  Trash2,
  type LucideIcon,
} from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  ConfirmDialog,
  type ConfirmRequest,
} from "@/components/ui/confirm-dialog"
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
import { Skeleton } from "@/components/ui/skeleton"
import {
  createDetectionTarget,
  deleteDetectionTarget,
  generateDetectionTargetRoute,
  listDetectionTargets,
  resetDetectionTargets,
  updateDetectionTarget,
  type DetectionTargetCategory,
  type DetectionTargetConfig,
} from "@/lib/api"
import { useI18n } from "@/lib/i18n"
import { cn } from "@/lib/utils"

interface CategoryMeta {
  category: DetectionTargetCategory
  title: string
  description: string
  singleton?: boolean
  icon: LucideIcon
  namePlaceholder: string
  endpointPlaceholder: string
}

const CATEGORIES: CategoryMeta[] = [
  {
    category: "unlock",
    title: "Unlock judgment",
    description:
      "One row per service: probes whether the node exit can access the site, using optional allow/deny response markers.",
    icon: ShieldCheck,
    namePlaceholder: "OpenAI",
    endpointPlaceholder: "https://api.openai.com/compliance/cookie_requirements",
  },
  {
    category: "region",
    title: "Region checkpoints",
    description:
      "One 204 checkpoint per region to verify the node's real exit location and regional reachability.",
    icon: Globe2,
    namePlaceholder: "jp",
    endpointPlaceholder: "https://www.google.co.jp/generate_204",
  },
  {
    category: "ip_profile",
    title: "IP profile endpoint",
    description:
      "Queries exit IP fraud score, ASN, ISP and residential/datacenter type (e.g. IPPure). One request per check, so only one row is used.",
    singleton: true,
    icon: ShieldAlert,
    namePlaceholder: "default",
    endpointPlaceholder: "https://my.ippure.com/v1/info",
  },
  {
    category: "latency",
    title: "Traffic latency & usability checkpoints",
    description:
      "Multi-endpoint real usability checks through the proxy (Google 204 + gstatic 204 + Cloudflare trace) to catch false-positive latency where Google is unreachable.",
    icon: Timer,
    namePlaceholder: "Google 真实连通",
    endpointPlaceholder: "https://www.google.com/generate_204",
  },
]

interface EditorState {
  category: DetectionTargetCategory
  editing: DetectionTargetConfig | null
  prefill?: {
    name: string
    endpoint: string
    expectMarker?: string
    tagSlug?: string
    matchDomains?: string[]
  }
}

function deriveTagSlug(name: string): string {
  return name
    .toLowerCase()
    .replace(/[^a-z0-9_-]+/g, "-")
    .replace(/^-+|-+$/g, "")
}

function deriveDomainFromEndpoint(endpoint: string): string {
  try {
    const url = new URL(endpoint)
    return url.hostname.replace(/^www\./, "")
  } catch {
    return ""
  }
}

function parseDomainList(raw: string): string[] {
  const seen = new Set<string>()
  const result: string[] = []
  for (const part of raw.split(/[\s,]+/)) {
    const normalized = part.trim().toLowerCase().replace(/^\*\./, "")
    if (!normalized || seen.has(normalized)) continue
    seen.add(normalized)
    result.push(normalized)
  }
  return result
}

const EMPTY_CATEGORIES: Record<DetectionTargetCategory, DetectionTargetConfig[]> = {
  unlock: [],
  region: [],
  ip_profile: [],
  latency: [],
}

const DEFAULT_BUILTIN_FLAGS: Record<DetectionTargetCategory, boolean> = {
  unlock: true,
  region: true,
  ip_profile: true,
  latency: true,
}

export function DetectionTargetsPanel() {
  const { t } = useI18n()
  const [grouped, setGrouped] =
    useState<Record<DetectionTargetCategory, DetectionTargetConfig[]>>(EMPTY_CATEGORIES)
  const [usingBuiltin, setUsingBuiltin] =
    useState<Record<DetectionTargetCategory, boolean>>(DEFAULT_BUILTIN_FLAGS)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [notice, setNotice] = useState<string | null>(null)
  const [busyId, setBusyId] = useState<string | null>(null)
  const [activeCategory, setActiveCategory] = useState<DetectionTargetCategory>("unlock")
  const [editor, setEditor] = useState<EditorState | null>(null)
  const [confirm, setConfirm] = useState<ConfirmRequest | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const data = await listDetectionTargets()
      setGrouped({
        unlock: data.categories?.unlock ?? [],
        region: data.categories?.region ?? [],
        ip_profile: data.categories?.ip_profile ?? [],
        latency: data.categories?.latency ?? [],
      })
      setUsingBuiltin({
        unlock: data.usingBuiltin?.unlock ?? true,
        region: data.usingBuiltin?.region ?? true,
        ip_profile: data.usingBuiltin?.ip_profile ?? true,
        latency: data.usingBuiltin?.latency ?? true,
      })
    } catch (err) {
      setError(
        err instanceof Error ? err.message : t("Failed to load detection targets"),
      )
    } finally {
      setLoading(false)
    }
  }, [t])

  useEffect(() => {
    queueMicrotask(() => void load())
  }, [load])

  const handleToggleEnabled = async (item: DetectionTargetConfig) => {
    if (item.builtin) return
    setBusyId(item.id)
    setError(null)
    setNotice(null)
    try {
      await updateDetectionTarget(item.id, { enabled: !item.enabled })
      await load()
      setNotice(
        item.enabled
          ? t('Disabled "{name}". Takes effect on the next check.', {
              name: item.name,
            })
          : t('Enabled "{name}". Takes effect on the next check.', {
              name: item.name,
            }),
      )
    } catch (err) {
      setError(
        err instanceof Error ? err.message : t("Failed to update detection target"),
      )
    } finally {
      setBusyId(null)
    }
  }

  const handleDelete = (item: DetectionTargetConfig) => {
    setConfirm({
      title: t('Delete target "{name}"?', { name: item.name }),
      description: t(
        "Removing a custom row stops using it. If this is the last custom row in this category, checks automatically fall back to the built-in defaults.",
      ),
      confirmLabel: t("Delete"),
      destructive: true,
      action: async () => {
        setBusyId(item.id)
        setError(null)
        setNotice(null)
        try {
          await deleteDetectionTarget(item.id)
          await load()
          setNotice(t('Deleted "{name}".', { name: item.name }))
        } catch (err) {
          setError(
            err instanceof Error
              ? err.message
              : t("Failed to delete detection target"),
          )
        } finally {
          setBusyId(null)
        }
      },
    })
  }

  const handleResetCategory = (meta: CategoryMeta) => {
    setConfirm({
      title: t("Restore built-in defaults for {title}?", { title: t(meta.title) }),
      description: t(
        "All custom rows in this category will be removed and the built-in default endpoints will take effect immediately on the next check.",
      ),
      confirmLabel: t("Restore defaults"),
      destructive: true,
      action: async () => {
        setBusyId(`reset:${meta.category}`)
        setError(null)
        setNotice(null)
        try {
          await resetDetectionTargets(meta.category)
          await load()
          setNotice(
            t("Restored built-in defaults for {title}.", { title: t(meta.title) }),
          )
        } catch (err) {
          setError(
            err instanceof Error ? err.message : t("Failed to restore defaults"),
          )
        } finally {
          setBusyId(null)
        }
      },
    })
  }

  const handleGenerateRoute = async (target: DetectionTargetConfig) => {
    setBusyId(`route:${target.id}`)
    setError(null)
    setNotice(null)
    try {
      const result = await generateDetectionTargetRoute({
        name: target.name,
        endpoint: target.endpoint,
        tagSlug: target.tagSlug,
        matchDomains: target.matchDomains,
        targetStrategy: "sticky-sessions",
        createPolicyGroup: true,
        failClosed: true,
      })
      const groupSuffix = result.policyGroupName
        ? t(' + Target group "{group}"', { group: result.policyGroupName })
        : ""
      setNotice(
        `${t(
          'Generated route "{tagKey}" for {name}: {created} created, {updated} updated.',
          {
            tagKey: result.tagKey,
            name: target.name,
            created: String(result.created),
            updated: String(result.updated),
          },
        )}${groupSuffix}`,
      )
    } catch (err) {
      setError(
        err instanceof Error ? err.message : t("Failed to generate route"),
      )
    } finally {
      setBusyId(null)
    }
  }

  const editorKey = editor
    ? `${editor.category}:${editor.editing?.id ?? editor.prefill?.name ?? "new"}`
    : "closed"

  return (
    <div className="space-y-4">
      {error ? (
        <div
          role="alert"
          className="flex items-start gap-2 border-y border-destructive/30 bg-destructive/5 px-3 py-2.5 text-sm text-destructive"
        >
          <AlertTriangle className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          <span>{error}</span>
        </div>
      ) : null}

      {notice ? (
        <p role="status" aria-live="polite" className="text-sm text-status-success">
          {notice}
        </p>
      ) : null}

      {/* Tailscale / Linear style flat left category rail + right 1px hairline table */}
      <div className="grid min-w-0 gap-6 lg:grid-cols-[220px_minmax(0,1fr)]">
        <aside className="space-y-1 lg:border-r lg:border-border/70 lg:pr-4">
          <div className="flex items-center justify-between px-2 pb-1.5">
            <span className="text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
              {t("Detection target categories")}
            </span>
            <IconTooltip label={t("Reload")}>
              <span className="inline-flex">
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-xs"
                  onClick={() => void load()}
                  disabled={loading}
                  aria-busy={loading}
                  aria-label={t("Reload")}
                >
                  <RefreshCw className={cn("size-3.5", loading && "animate-spin")} />
                </Button>
              </span>
            </IconTooltip>
          </div>
          <nav
            role="tablist"
            aria-label={t("Detection target categories")}
            className="flex flex-row gap-1 overflow-x-auto pb-1 lg:flex-col lg:overflow-visible lg:pb-0"
          >
            {CATEGORIES.map((meta) => {
              const Icon = meta.icon
              const selected = activeCategory === meta.category
              const count = (grouped[meta.category] ?? []).length
              const isCustom = !usingBuiltin[meta.category]
              return (
                <button
                  key={meta.category}
                  type="button"
                  role="tab"
                  aria-selected={selected}
                  onClick={() => setActiveCategory(meta.category)}
                  className={cn(
                    "flex shrink-0 items-center justify-between gap-2 rounded-md px-2.5 py-2 text-left text-xs font-medium transition-colors lg:w-full",
                    selected
                      ? "bg-primary/10 text-primary"
                      : "text-muted-foreground hover:bg-muted/50 hover:text-foreground",
                  )}
                >
                  <span className="flex min-w-0 items-center gap-2">
                    <Icon className="size-3.5 shrink-0" aria-hidden="true" />
                    <span className="truncate">{t(meta.title)}</span>
                  </span>
                  <span className="flex shrink-0 items-center gap-1.5">
                    {isCustom ? (
                      <span
                        className="size-1.5 rounded-full bg-primary"
                        title={t("Custom")}
                      />
                    ) : null}
                    <span className="font-mono text-[11px] tabular-nums opacity-75">
                      {count}
                    </span>
                  </span>
                </button>
              )
            })}
          </nav>
        </aside>

        <div className="min-w-0">
          {loading ? (
            <Skeleton className="h-64 w-full" aria-busy="true" />
          ) : (
            CATEGORIES.filter((meta) => meta.category === activeCategory).map((meta) => {
              const Icon = meta.icon
              const rows = grouped[meta.category] ?? []
              const hasCustom = !usingBuiltin[meta.category]
              const firstRow = rows[0]

              return (
                <section key={meta.category} className="space-y-4">
                  <div className="flex flex-wrap items-start justify-between gap-2 border-b border-border/70 pb-3">
                    <div className="min-w-0 space-y-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <Icon className="size-4 text-primary" aria-hidden="true" />
                        <h3 className="text-sm font-semibold text-foreground">
                          {t(meta.title)}
                        </h3>
                        <span className="font-mono text-xs text-muted-foreground">
                          ({rows.length})
                        </span>
                        <span
                          className={cn(
                            "rounded px-1.5 py-0.5 text-[11px] font-medium",
                            hasCustom
                              ? "bg-status-success/12 text-status-success"
                              : "bg-muted text-muted-foreground",
                          )}
                        >
                          {hasCustom
                            ? t("Custom endpoints active")
                            : t("Using built-in defaults")}
                        </span>
                      </div>
                      <p className="text-xs text-muted-foreground">
                        {t(meta.description)}
                      </p>
                    </div>
                    <div className="flex shrink-0 flex-wrap items-center gap-2">
                      {hasCustom ? (
                        <Button
                          type="button"
                          variant="ghost"
                          size="xs"
                          onClick={() => handleResetCategory(meta)}
                          disabled={busyId === `reset:${meta.category}`}
                        >
                          {busyId === `reset:${meta.category}` ? (
                            <Loader2 className="size-3.5 animate-spin" />
                          ) : (
                            <RotateCcw className="size-3.5" />
                          )}
                          {t("Restore defaults")}
                        </Button>
                      ) : null}
                      {!meta.singleton ? (
                        <Button
                          type="button"
                          variant="outline"
                          size="xs"
                          onClick={() =>
                            setEditor({ category: meta.category, editing: null })
                          }
                        >
                          <Plus className="size-3.5" />
                          {t("Add")}
                        </Button>
                      ) : null}
                    </div>
                  </div>

                  <div className="overflow-x-auto">
                    <table aria-label={t("Detection targets")} className="w-full table-fixed border-collapse text-left text-xs">
                      <thead>
                        <tr className="nh-table-head">
                          <th scope="col" className="w-[22%] px-3 py-2.5 font-medium">
                            {t("Name")}
                          </th>
                          <th scope="col" className="w-[46%] px-3 py-2.5 font-medium">
                            {t("Endpoint")}
                          </th>
                          <th scope="col" className="w-[14%] px-3 py-2.5 font-medium">
                            {t("Status")}
                          </th>
                          <th scope="col" className="w-[18%] px-3 py-2.5 text-right font-medium">
                            {t("Actions")}
                          </th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-border/60">
                        {rows.map((item) => {
                          const rowBusy = busyId === item.id
                          const routeBusy = busyId === `route:${item.id}`
                          return (
                            <tr key={item.id} className="nh-table-row t-color">
                              <td className="px-3 py-2.5 align-middle">
                                <div className="flex flex-wrap items-center gap-1.5">
                                  <span className="font-medium text-foreground">
                                    {item.name}
                                  </span>
                                  {item.builtin ? (
                                    <Badge
                                      variant="outline"
                                      className="text-[10px] text-muted-foreground"
                                    >
                                      {t("Built-in default")}
                                    </Badge>
                                  ) : null}
                                </div>
                                {item.expectMarker ? (
                                  <p className="mt-0.5 truncate font-mono text-[10px] text-muted-foreground">
                                    allow: {item.expectMarker}
                                  </p>
                                ) : null}
                                {meta.category === "unlock" ? (
                                  <div className="mt-0.5 flex flex-wrap items-center gap-1.5">
                                    <span className="rounded bg-primary/10 px-1 py-0.5 font-mono text-[10px] text-primary">
                                      cap:{item.tagSlug || deriveTagSlug(item.name)}
                                    </span>
                                    {item.matchDomains?.length ? (
                                      <span className="truncate font-mono text-[10px] text-muted-foreground">
                                        {item.matchDomains.join(", ")}
                                      </span>
                                    ) : null}
                                  </div>
                                ) : null}
                              </td>
                              <td className="px-2 py-2.5 align-middle">
                                <span
                                  className="block truncate font-mono text-ink-2"
                                  title={item.endpoint}
                                >
                                  {item.endpoint}
                                </span>
                              </td>
                              <td className="px-3 py-2.5 align-middle">
                                {item.builtin ? (
                                  <Badge
                                    variant="outline"
                                    className="border-primary/40 bg-primary/10 text-primary"
                                  >
                                    {t("Enabled")}
                                  </Badge>
                                ) : (
                                  <button
                                    type="button"
                                    onClick={() => void handleToggleEnabled(item)}
                                    disabled={rowBusy}
                                    className={cn(
                                      "inline-flex items-center rounded-full border px-2.5 py-0.5 text-[11px] font-medium transition-colors",
                                      item.enabled
                                        ? "border-primary/40 bg-primary/10 text-primary hover:bg-primary/20"
                                        : "border-border bg-muted text-muted-foreground hover:text-foreground",
                                    )}
                                  >
                                    {item.enabled ? t("Enabled") : t("Disabled")}
                                  </button>
                                )}
                              </td>
                              <td className="px-3 py-2.5 text-right align-middle">
                                <div className="inline-flex flex-wrap items-center justify-end gap-1">
                                  {meta.category === "unlock" ? (
                                    <Button
                                      type="button"
                                      variant="ghost"
                                      size="xs"
                                      onClick={() => void handleGenerateRoute(item)}
                                      disabled={routeBusy}
                                      title={t("Generate fine-grained sticky route rule")}
                                    >
                                      {routeBusy ? (
                                        <Loader2 className="size-3.5 animate-spin" />
                                      ) : (
                                        <GitBranch className="size-3.5" />
                                      )}
                                      {t("Route")}
                                    </Button>
                                  ) : null}
                                  {item.builtin ? (
                                    meta.singleton ? (
                                      <span className="text-muted-foreground">
                                        {t("Default")}
                                      </span>
                                    ) : (
                                      <Button
                                        type="button"
                                        variant="ghost"
                                        size="xs"
                                        onClick={() =>
                                          setEditor({
                                            category: meta.category,
                                            editing: null,
                                            prefill: {
                                              name: item.name,
                                              endpoint: item.endpoint,
                                              expectMarker: item.expectMarker,
                                              tagSlug: item.tagSlug,
                                              matchDomains: item.matchDomains,
                                            },
                                          })
                                        }
                                        title={t("Customize from built-in")}
                                      >
                                        <CopyPlus className="size-3.5" />
                                        {t("Customize")}
                                      </Button>
                                    )
                                  ) : (
                                    <>
                                      <IconTooltip
                                        label={t("Edit {name}", { name: item.name })}
                                      >
                                        <Button
                                          type="button"
                                          variant="ghost"
                                          size="icon-xs"
                                          onClick={() =>
                                            setEditor({
                                              category: meta.category,
                                              editing: item,
                                            })
                                          }
                                          aria-label={t("Edit {name}", {
                                            name: item.name,
                                          })}
                                        >
                                          <Pencil className="size-3.5" />
                                        </Button>
                                      </IconTooltip>
                                      <IconTooltip
                                        label={t("Delete {name}", { name: item.name })}
                                      >
                                        <span className="inline-flex">
                                          <Button
                                            type="button"
                                            variant="ghost"
                                            size="icon-xs"
                                            onClick={() => handleDelete(item)}
                                            disabled={rowBusy}
                                            aria-label={t("Delete {name}", {
                                              name: item.name,
                                            })}
                                          >
                                            {rowBusy ? (
                                              <Loader2 className="size-3.5 animate-spin" />
                                            ) : (
                                              <Trash2 className="size-3.5 text-destructive" />
                                            )}
                                          </Button>
                                        </span>
                                      </IconTooltip>
                                    </>
                                  )}
                                </div>
                              </td>
                            </tr>
                          )
                        })}
                      </tbody>
                    </table>
                  </div>

                  {meta.singleton && firstRow ? (
                    <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
                      <span>
                        {t(
                          "This category keeps a single endpoint row; editing it changes the URL used on the next check.",
                        )}
                      </span>
                      <div className="flex flex-wrap items-center gap-2">
                        <Button
                          type="button"
                          variant="outline"
                          size="xs"
                          onClick={() =>
                            setEditor({
                              category: meta.category,
                              editing: firstRow.builtin ? null : firstRow,
                              prefill: firstRow.builtin
                                ? {
                                    name: firstRow.name,
                                    endpoint: firstRow.endpoint,
                                  }
                                : undefined,
                            })
                          }
                        >
                          <Pencil className="size-3.5" />
                          {t("Edit current endpoint")}
                        </Button>
                        {!firstRow.builtin ? (
                          <Button
                            type="button"
                            variant="outline"
                            size="xs"
                            className="text-destructive hover:text-destructive"
                            onClick={() => handleDelete(firstRow)}
                          >
                            <Trash2 className="size-3.5" />
                            {t("Reset to built-in")}
                          </Button>
                        ) : null}
                      </div>
                    </div>
                  ) : null}
                </section>
              )
            })
          )}
        </div>
      </div>

      <TargetEditorDialog
        key={editorKey}
        editor={editor}
        onClose={() => setEditor(null)}
        onSaved={(message) => {
          setEditor(null)
          setNotice(message)
          void load()
        }}
      />

      <ConfirmDialog
        request={confirm}
        onOpenChange={(open) => {
          if (!open) setConfirm(null)
        }}
      />
    </div>
  )
}

function TargetEditorDialog({
  editor,
  onClose,
  onSaved,
}: {
  editor: EditorState | null
  onClose: () => void
  onSaved: (message: string) => void
}) {
  const { t } = useI18n()
  const meta = editor
    ? CATEGORIES.find((c) => c.category === editor.category) ?? CATEGORIES[0]
    : null
  const [name, setName] = useState(
    () =>
      editor?.editing?.name ??
      editor?.prefill?.name ??
      (meta?.singleton ? "default" : ""),
  )
  const [endpoint, setEndpoint] = useState(
    () => editor?.editing?.endpoint ?? editor?.prefill?.endpoint ?? "",
  )
  const [expectMarker, setExpectMarker] = useState(
    () => editor?.editing?.expectMarker ?? editor?.prefill?.expectMarker ?? "",
  )
  const [enabled, setEnabled] = useState(() => editor?.editing?.enabled ?? true)
  const [tagSlug, setTagSlug] = useState(
    () => editor?.editing?.tagSlug ?? editor?.prefill?.tagSlug ?? "",
  )
  const [tagSlugTouched, setTagSlugTouched] = useState(false)
  const [domainsText, setDomainsText] = useState(() =>
    (editor?.editing?.matchDomains ?? editor?.prefill?.matchDomains ?? []).join(", "),
  )
  const [domainsTouched, setDomainsTouched] = useState(false)
  const [autoCreateRoute, setAutoCreateRoute] = useState(() => !editor?.editing)
  const [createPolicyGroup, setCreatePolicyGroup] = useState(true)
  const [failClosedGroup, setFailClosedGroup] = useState(true)
  const [stickyRoute, setStickyRoute] = useState(true)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (!editor) return
    if (!name.trim() || !endpoint.trim()) {
      setError(t("Name and endpoint URL are required."))
      return
    }

    setSaving(true)
    setError(null)
    const isUnlock = editor.category === "unlock"
    const trimmedTagSlug = tagSlug.trim()
    const parsedDomains = parseDomainList(domainsText)
    const shouldAutoRoute = isUnlock && autoCreateRoute
    const unlockFields: { tagSlug?: string; matchDomains?: string[] } = isUnlock
      ? {
          ...(trimmedTagSlug ? { tagSlug: trimmedTagSlug } : {}),
          matchDomains: parsedDomains,
        }
      : {}
    const runAutoRoute = async (baseMessage: string): Promise<string> => {
      if (!shouldAutoRoute) return baseMessage
      try {
        const result = await generateDetectionTargetRoute({
          name: name.trim(),
          endpoint: endpoint.trim(),
          tagSlug: trimmedTagSlug || undefined,
          matchDomains: parsedDomains,
          targetStrategy: stickyRoute ? "sticky-sessions" : "url-test",
          createPolicyGroup,
          failClosed: failClosedGroup,
        })
        const groupSuffix = result.policyGroupName
          ? t(' (target group "{group}")', { group: result.policyGroupName })
          : ""
        return `${baseMessage} ${t(
          'Route "{tagKey}" ready ({created} created, {updated} updated).',
          {
            tagKey: result.tagKey,
            created: String(result.created),
            updated: String(result.updated),
          },
        )}${groupSuffix}`
      } catch (err) {
        const detail = err instanceof Error ? err.message : String(err)
        return `${baseMessage} ${t("Route generation failed: {detail}", {
          detail,
        })}`
      }
    }
    try {
      if (editor.editing) {
        await updateDetectionTarget(editor.editing.id, {
          name: name.trim(),
          endpoint: endpoint.trim(),
          expectMarker: expectMarker.trim(),
          enabled,
          ...unlockFields,
        })
        const base = t('Updated "{name}". Takes effect on the next check.', {
          name: name.trim(),
        })
        onSaved(await runAutoRoute(base))
      } else {
        await createDetectionTarget({
          category: editor.category,
          name: name.trim(),
          endpoint: endpoint.trim(),
          expectMarker: expectMarker.trim() || undefined,
          enabled,
          ...unlockFields,
        })
        const base = t('Saved "{name}". Takes effect on the next check.', {
          name: name.trim(),
        })
        onSaved(await runAutoRoute(base))
      }
    } catch (err) {
      setError(
        err instanceof Error ? err.message : t("Failed to save detection target"),
      )
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={Boolean(editor)} onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent>
        <form onSubmit={(event) => void handleSubmit(event)} className="space-y-4">
          <DialogHeader>
            <DialogTitle>
              {editor?.editing
                ? t("Edit {category}", { category: meta ? t(meta.title) : "" })
                : t("Add {category}", { category: meta ? t(meta.title) : "" })}
            </DialogTitle>
            <DialogDescription>
              {t("Changes apply immediately on the next node check.")}
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-3">
            <Field label={t("Name")} htmlFor="target-name">
              <Input
                id="target-name"
                value={name}
                onChange={(e) => {
                  const val = e.target.value
                  setName(val)
                  if (!tagSlugTouched) {
                    setTagSlug(deriveTagSlug(val))
                  }
                }}
                placeholder={meta?.namePlaceholder}
                required
              />
            </Field>
            <Field label={t("Endpoint URL")} htmlFor="target-endpoint">
              <Input
                id="target-endpoint"
                type="url"
                value={endpoint}
                onChange={(e) => {
                  const val = e.target.value
                  setEndpoint(val)
                  if (!domainsTouched) {
                    setDomainsText(deriveDomainFromEndpoint(val))
                  }
                }}
                placeholder={meta?.endpointPlaceholder}
                className="font-mono text-xs"
                required
              />
            </Field>
            {editor?.category === "unlock" ? (
              <>
                <Field label={t("Allow keyword (optional)")} htmlFor="target-allow">
                  <Input
                    id="target-allow"
                    value={expectMarker}
                    onChange={(e) => setExpectMarker(e.target.value)}
                    placeholder="loc="
                    className="font-mono text-xs"
                  />
                </Field>
                <Field label={t("Auto tag slug")} htmlFor="target-tag-slug">
                  <div className="flex items-center gap-1.5">
                    <span className="font-mono text-xs text-muted-foreground">
                      cap:
                    </span>
                    <Input
                      id="target-tag-slug"
                      value={tagSlug}
                      onChange={(e) => {
                        setTagSlugTouched(true)
                        setTagSlug(e.target.value)
                      }}
                      placeholder={deriveTagSlug(name) || "grok"}
                      className="font-mono text-xs"
                    />
                  </div>
                </Field>
                <Field
                  label={t("Routing domains (comma-separated)")}
                  htmlFor="target-domains"
                >
                  <Input
                    id="target-domains"
                    value={domainsText}
                    onChange={(e) => {
                      setDomainsTouched(true)
                      setDomainsText(e.target.value)
                    }}
                    placeholder="x.ai, grok.com"
                    className="font-mono text-xs"
                  />
                </Field>
                <div className="space-y-2 rounded-md border border-border/60 p-3">
                  <label className="flex items-center gap-2 text-sm font-medium">
                    <Checkbox
                      checked={autoCreateRoute}
                      onCheckedChange={(checked) =>
                        setAutoCreateRoute(checked === true)
                      }
                    />
                    {t("Auto-create fine-grained route rule after saving")}
                  </label>
                  {autoCreateRoute ? (
                    <div className="ml-6 space-y-1.5">
                      <label className="flex items-center gap-2 text-xs text-muted-foreground">
                        <Checkbox
                          checked={createPolicyGroup}
                          onCheckedChange={(checked) =>
                            setCreatePolicyGroup(checked === true)
                          }
                        />
                        {t("Simultaneously create an isolated target group")}
                      </label>
                      {createPolicyGroup ? (
                        <label className="flex items-center gap-2 text-xs text-muted-foreground">
                          <Checkbox
                            checked={failClosedGroup}
                            onCheckedChange={(checked) =>
                              setFailClosedGroup(checked === true)
                            }
                          />
                          {t("Fail-closed when no nodes match (REJECT to prevent IP risk)")}
                        </label>
                      ) : null}
                      <label className="flex items-center gap-2 text-xs text-muted-foreground">
                        <Checkbox
                          checked={stickyRoute}
                          onCheckedChange={(checked) =>
                            setStickyRoute(checked === true)
                          }
                        />
                        {t("Enable sticky sessions (sticky-sessions)")}
                      </label>
                    </div>
                  ) : null}
                </div>
              </>
            ) : null}
            <label className="flex items-center gap-2 text-sm font-medium">
              <Checkbox
                checked={enabled}
                onCheckedChange={(checked) => setEnabled(checked === true)}
              />
              {t("Enabled")}
            </label>
          </div>

          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}

          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose} disabled={saving}>
              {t("Cancel")}
            </Button>
            <Button type="submit" disabled={saving} aria-busy={saving}>
              {saving ? <Loader2 className="size-4 animate-spin" /> : null}
              {t("Save")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
