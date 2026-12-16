import { useCallback, useEffect, useMemo, useState } from "react"
import { CheckCheck, ClipboardPaste, Layers, Link2, Loader2, RefreshCw, X } from "lucide-react"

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
import { Textarea } from "@/components/ui/textarea"
import {
  diffUpstreamPresets,
  syncUpstreamPreset,
  type DiffUpstreamItem,
  type DiffUpstreamItemStatus,
  type DiffUpstreamPresetResult,
  type SyncUpstreamPresetResult,
  type UpstreamCompareSourceMode,
} from "@/lib/api"
import { useI18n } from "@/lib/i18n"
import { cn } from "@/lib/utils"

type StatusFilter = "all" | DiffUpstreamItemStatus

function statusBadgeClass(status: DiffUpstreamItemStatus): string {
  if (status === "added") return "badge-success"
  if (status === "modified") return "badge-warning"
  return "border-border text-muted-foreground"
}

export function UpstreamDiffDialog({
  open,
  onOpenChange,
  domain,
  ruleSetId,
  templateId,
  title,
  description,
  onApplied,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  domain: "routing" | "templates"
  ruleSetId?: string
  templateId?: string
  title?: string
  description?: string
  onApplied: (res: SyncUpstreamPresetResult) => void
}) {
  const { t } = useI18n()
  const [sourceMode, setSourceMode] = useState<UpstreamCompareSourceMode>("builtin")
  const [customUrl, setCustomUrl] = useState("")
  const [customContent, setCustomContent] = useState("")

  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [result, setResult] = useState<DiffUpstreamPresetResult | null>(null)
  const [selectedKeys, setSelectedKeys] = useState<Set<string>>(() => new Set())
  const [statusFilter, setStatusFilter] = useState<StatusFilter>("all")
  const [syncing, setSyncing] = useState<"add" | "replace" | null>(null)

  const runDiff = useCallback(
    async (
      modeOverride?: UpstreamCompareSourceMode,
      urlOverride?: string,
      contentOverride?: string,
    ) => {
      const activeMode = modeOverride ?? sourceMode
      const activeUrl = (urlOverride ?? customUrl).trim()
      const activeContent = (contentOverride ?? customContent).trim()

      if (activeMode === "url" && !activeUrl) {
        setError(t("Please enter a custom config URL to compare."))
        return
      }
      if (activeMode === "paste" && !activeContent) {
        setError(t("Please paste Clash YAML, sing-box JSON, or Surge config text."))
        return
      }

      setLoading(true)
      setError(null)
      try {
        const data = await diffUpstreamPresets({
          domain,
          ruleSetId,
          templateId,
          sourceMode: activeMode,
          customUrl: activeMode === "url" ? activeUrl : undefined,
          customContent: activeMode === "paste" ? activeContent : undefined,
        })
        setResult(data)
        const next = new Set<string>()
        for (const item of data.items) {
          if (item.status === "added" || item.status === "modified") {
            next.add(item.key)
          }
        }
        setSelectedKeys(next)
      } catch (err) {
        setError(err instanceof Error ? err.message : t("Failed to compare config"))
        setResult(null)
        setSelectedKeys(new Set())
      } finally {
        setLoading(false)
      }
    },
    [customContent, customUrl, domain, ruleSetId, sourceMode, templateId, t],
  )

  useEffect(() => {
    if (!open) return
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setError(null)
      if (sourceMode === "builtin") {
        void runDiff("builtin", customUrl, customContent)
      } else if (sourceMode === "url" && customUrl.trim()) {
        void runDiff("url", customUrl, customContent)
      } else if (sourceMode === "paste" && customContent.trim()) {
        void runDiff("paste", customUrl, customContent)
      } else {
        setResult(null)
        setSelectedKeys(new Set())
      }
    })
    return () => {
      active = false
    }
    // Intentionally trigger only when dialog opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  const switchSourceMode = (nextMode: UpstreamCompareSourceMode) => {
    setSourceMode(nextMode)
    setError(null)
    if (nextMode === "builtin") {
      void runDiff("builtin", customUrl, customContent)
    } else {
      setResult(null)
      setSelectedKeys(new Set())
    }
  }

  const summary = result?.summary ?? { added: 0, modified: 0, unchanged: 0 }

  const filteredItems = useMemo(() => {
    const all = result?.items ?? []
    if (statusFilter === "all") return all
    return all.filter((item) => item.status === statusFilter)
  }, [result, statusFilter])

  const selectedCount = useMemo(
    () => (result?.items ?? []).filter((item) => selectedKeys.has(item.key)).length,
    [result, selectedKeys],
  )

  const selectedAddedCount = useMemo(
    () =>
      (result?.items ?? []).filter(
        (item) => selectedKeys.has(item.key) && item.status === "added",
      ).length,
    [result, selectedKeys],
  )

  const statusLabel = (status: DiffUpstreamItemStatus) => {
    if (status === "added") return t("Added")
    if (status === "modified") return t("Modified")
    return t("Unchanged")
  }

  const itemNameFor = (item: DiffUpstreamItem) =>
    domain === "templates" && templateId ? item.key : item.name

  const toggleItem = (key: string, checked: boolean) => {
    setSelectedKeys((current) => {
      const next = new Set(current)
      if (checked) next.add(key)
      else next.delete(key)
      return next
    })
  }

  const selectAllDiff = () => {
    const next = new Set<string>()
    for (const item of result?.items ?? []) {
      if (item.status === "added" || item.status === "modified") next.add(item.key)
    }
    setSelectedKeys(next)
  }

  const clearSelection = () => setSelectedKeys(new Set())

  const handleSync = async (mode: "add" | "replace") => {
    const selected = (result?.items ?? []).filter((item) => selectedKeys.has(item.key))
    const targets =
      mode === "add" ? selected.filter((item) => item.status === "added") : selected
    if (targets.length === 0) return
    setSyncing(mode)
    setError(null)
    try {
      const res = await syncUpstreamPreset({
        domain,
        ruleSetId,
        templateId,
        itemNames: targets.map(itemNameFor),
        mode,
        sourceMode,
        customUrl: sourceMode === "url" ? customUrl.trim() : undefined,
        customContent: sourceMode === "paste" ? customContent.trim() : undefined,
      })
      onApplied(res)
      onOpenChange(false)
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to sync config"))
    } finally {
      setSyncing(null)
    }
  }

  const filters: Array<{ value: StatusFilter; label: string; count: number }> = [
    {
      value: "all",
      label: t("All"),
      count: summary.added + summary.modified + summary.unchanged,
    },
    { value: "added", label: t("Added"), count: summary.added },
    { value: "modified", label: t("Modified"), count: summary.modified },
    { value: "unchanged", label: t("Unchanged"), count: summary.unchanged },
  ]

  const busy = loading || syncing !== null

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex flex-col gap-0 overflow-hidden p-0">
        <DialogHeader className="border-b border-border px-5 py-4">
          <DialogTitle>{title ?? t("Compare & import config")}</DialogTitle>
          <DialogDescription>
            {description ??
              t("Compare built-in presets, custom subscription URLs, or pasted Clash / sing-box / Surge configs before applying changes.")}
          </DialogDescription>
        </DialogHeader>

        {/* Source mode switcher + custom URL / paste inputs */}
        <div className="space-y-2.5 border-b border-border bg-muted/20 px-5 py-3">
          <div className="flex flex-wrap items-center gap-1.5">
            <Button
              type="button"
              size="xs"
              variant={sourceMode === "builtin" ? "default" : "outline"}
              onClick={() => switchSourceMode("builtin")}
              disabled={busy}
            >
              <Layers className="size-3.5" aria-hidden="true" />
              {t("Built-in baseline")}
            </Button>
            <Button
              type="button"
              size="xs"
              variant={sourceMode === "url" ? "default" : "outline"}
              onClick={() => switchSourceMode("url")}
              disabled={busy}
            >
              <Link2 className="size-3.5" aria-hidden="true" />
              {t("Custom URL")}
            </Button>
            <Button
              type="button"
              size="xs"
              variant={sourceMode === "paste" ? "default" : "outline"}
              onClick={() => switchSourceMode("paste")}
              disabled={busy}
            >
              <ClipboardPaste className="size-3.5" aria-hidden="true" />
              {t("Paste config")}
            </Button>
          </div>

          {sourceMode === "url" ? (
            <div className="flex flex-wrap items-center gap-2">
              <Input
                value={customUrl}
                onChange={(e) => setCustomUrl(e.target.value)}
                placeholder="https://raw.githubusercontent.com/.../config.yaml"
                className="min-w-[240px] flex-1 font-mono text-xs"
                onKeyDown={(e) => {
                  if (e.key === "Enter") {
                    e.preventDefault()
                    void runDiff("url")
                  }
                }}
              />
              <Button
                type="button"
                size="sm"
                onClick={() => void runDiff("url")}
                disabled={busy || !customUrl.trim()}
              >
                {loading ? <Loader2 className="size-3.5 animate-spin" /> : <RefreshCw className="size-3.5" />}
                {t("Fetch & compare")}
              </Button>
            </div>
          ) : null}

          {sourceMode === "paste" ? (
            <div className="space-y-2">
              <Textarea
                rows={4}
                value={customContent}
                onChange={(e) => setCustomContent(e.target.value)}
                placeholder={t("Paste Clash / Mihomo YAML, sing-box JSON, Surge INI, or rule-provider payload here...")}
                className="max-h-36 font-mono text-xs"
              />
              <div className="flex justify-end">
                <Button
                  type="button"
                  size="sm"
                  onClick={() => void runDiff("paste")}
                  disabled={busy || !customContent.trim()}
                >
                  {loading ? <Loader2 className="size-3.5 animate-spin" /> : <RefreshCw className="size-3.5" />}
                  {t("Parse & compare")}
                </Button>
              </div>
            </div>
          ) : null}
        </div>

        <div className="flex flex-wrap items-center gap-2 border-b border-border px-5 py-2.5">
          <Badge className="badge-success">
            {t("Added")}: {summary.added}
          </Badge>
          <Badge className="badge-warning">
            {t("Modified")}: {summary.modified}
          </Badge>
          <Badge className="border-border text-muted-foreground">
            {t("Unchanged")}: {summary.unchanged}
          </Badge>
          {result ? (
            <>
              <Badge className="badge-info">
                {result.mode === "remote"
                  ? t("Remote URL")
                  : result.mode === "custom"
                    ? t("Pasted")
                    : t("Built-in")}
              </Badge>
              {result.detectedFormat ? (
                <Badge variant="outline" className="font-mono text-[11px]">
                  {result.detectedFormat}
                </Badge>
              ) : null}
              <span className="text-xs text-muted-foreground">
                {t("Checked at")}: {result.checkedAt}
              </span>
            </>
          ) : null}
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border px-5 py-2.5">
          <div className="flex flex-wrap items-center gap-1">
            {filters.map((filter) => (
              <button
                key={filter.value}
                type="button"
                onClick={() => setStatusFilter(filter.value)}
                className={cn(
                  "rounded-md border border-border px-2.5 py-1 text-xs text-muted-foreground transition-colors",
                  statusFilter === filter.value && "bg-muted text-foreground",
                )}
                aria-pressed={statusFilter === filter.value}
              >
                {filter.label} · {filter.count}
              </button>
            ))}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="xs"
              onClick={selectAllDiff}
              disabled={busy || !result}
            >
              <CheckCheck className="size-3.5" aria-hidden="true" />
              {t("Select all diff")}
            </Button>
            <Button
              type="button"
              variant="outline"
              size="xs"
              onClick={clearSelection}
              disabled={busy || selectedCount === 0}
            >
              <X className="size-3.5" aria-hidden="true" />
              {t("Clear")}
            </Button>
            <Button
              type="button"
              variant="outline"
              size="xs"
              onClick={() => void runDiff()}
              disabled={busy || (sourceMode === "url" && !customUrl.trim()) || (sourceMode === "paste" && !customContent.trim())}
            >
              {loading ? (
                <Loader2 className="size-3.5 animate-spin" aria-hidden="true" />
              ) : (
                <RefreshCw className="size-3.5" aria-hidden="true" />
              )}
              {t("Re-check")}
            </Button>
          </div>
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto px-5 py-3">
          {loading ? (
            <div className="flex items-center justify-center gap-2 py-12 text-sm text-muted-foreground">
              <Loader2 className="size-4 animate-spin" aria-hidden="true" />
              {t("Comparing config changes…")}
            </div>
          ) : error ? (
            <p
              role="alert"
              className="rounded-md border border-border bg-card px-3 py-2 text-sm text-destructive"
            >
              {error}
            </p>
          ) : !result ? (
            <p className="py-12 text-center text-sm text-muted-foreground">
              {sourceMode === "url"
                ? t("Enter a Clash / sing-box / Surge URL above and click Fetch & compare.")
                : t("Paste Clash YAML / sing-box JSON / Surge config above and click Parse & compare.")}
            </p>
          ) : filteredItems.length === 0 ? (
            <p className="py-12 text-center text-sm text-muted-foreground">
              {t("No items match this filter.")}
            </p>
          ) : (
            <ul className="space-y-2">
              {filteredItems.map((item) => {
                const checked = selectedKeys.has(item.key)
                return (
                  <li
                    key={item.key}
                    className="flex items-start gap-3 rounded-md border border-border bg-card px-3 py-2"
                  >
                    <Checkbox
                      checked={checked}
                      onCheckedChange={(value) => toggleItem(item.key, value === true)}
                      aria-label={item.name}
                    />
                    <div className="min-w-0 flex-1 space-y-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="truncate text-sm font-medium text-foreground">
                          {item.name}
                        </span>
                        <Badge className={statusBadgeClass(item.status)}>
                          {statusLabel(item.status)}
                        </Badge>
                        {item.sourceLabel ? (
                          <span className="text-[11px] text-muted-foreground">
                            {item.sourceLabel}
                          </span>
                        ) : null}
                      </div>
                      {item.diffSummary ? (
                        <p className="text-xs text-muted-foreground">{item.diffSummary}</p>
                      ) : null}
                    </div>
                  </li>
                )
              })}
            </ul>
          )}
        </div>

        <DialogFooter className="border-t border-border px-5 py-4">
          <Button
            type="button"
            variant="outline"
            onClick={() => onOpenChange(false)}
            disabled={syncing !== null}
          >
            {t("Cancel")}
          </Button>
          <Button
            type="button"
            variant="outline"
            onClick={() => void handleSync("add")}
            disabled={busy || selectedAddedCount === 0}
          >
            {syncing === "add" ? (
              <Loader2 className="size-4 animate-spin" aria-hidden="true" />
            ) : null}
            {t("Add missing only")}
          </Button>
          <Button
            type="button"
            onClick={() => void handleSync("replace")}
            disabled={busy || selectedCount === 0}
          >
            {syncing === "replace" ? (
              <Loader2 className="size-4 animate-spin" aria-hidden="true" />
            ) : null}
            {t("Apply & replace selected")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
