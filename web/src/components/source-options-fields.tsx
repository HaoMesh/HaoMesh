import { useEffect, useMemo, useState, type ReactNode } from "react"
import { ChevronDown, Globe, Loader2, Plus, X } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Field } from "@/components/ui/field"
import { IconTooltip } from "@/components/ui/icon-tooltip"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Textarea } from "@/components/ui/textarea"
import { SourceLogo } from "@/components/source-logo"
import { fetchSourceFavicon, listNodes, type ProxyNode } from "@/lib/api"
import { t } from "@/lib/i18n"
import { cn } from "@/lib/utils"
import {
  SOURCE_PROTOCOLS,
  SOURCE_SCHEDULE_PRESETS,
  newHeaderRow,
  newReplacementRow,
  type SourceHeaderRow,
  type SourceOptionsDraft,
} from "./source-options-helpers"

const PRESET_EMOJIS = [
  "✈️",
  "🚀",
  "⚡",
  "🌐",
  "🦊",
  "🛡️",
  "🔥",
  "💎",
  "🛰️",
  "🌊",
  "🍀",
  "⭐",
] as const

function toggleProtocol(list: string[], value: string): string[] {
  return list.includes(value) ? list.filter((item) => item !== value) : [...list, value]
}

function formatRunTime(date: Date): string {
  return date.toLocaleString(undefined, {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  })
}

function formatRelative(seconds: number): string {
  if (seconds < 3600) return t("in {count} min", { count: Math.round(seconds / 60) })
  if (seconds < 86400) return t("in {count} h", { count: Math.round(seconds / 3600) })
  return t("in {count} d", { count: Math.round(seconds / 86400) })
}

function AccordionSection({
  title,
  summaryBadge,
  defaultOpen = false,
  children,
}: {
  title: string
  summaryBadge?: string
  defaultOpen?: boolean
  children: ReactNode
}) {
  return (
    <details
      open={defaultOpen || undefined}
      className="group rounded-lg border border-border/80 bg-card/40 open:bg-card/80"
    >
      <summary className="flex cursor-pointer list-none items-center justify-between gap-2 px-3 py-2.5 text-xs font-semibold text-foreground select-none hover:bg-muted/30 [&::-webkit-details-marker]:hidden">
        <span className="flex items-center gap-2">
          <ChevronDown
            className="size-3.5 text-muted-foreground transition-transform duration-150 -rotate-90 group-open:rotate-0"
            aria-hidden="true"
          />
          {title}
        </span>
        {summaryBadge ? (
          <span className="rounded bg-muted px-1.5 py-0.5 font-normal text-[11px] text-muted-foreground">
            {summaryBadge}
          </span>
        ) : null}
      </summary>
      <div className="space-y-3 border-t border-border/60 px-3 py-3">{children}</div>
    </details>
  )
}

/**
 * Branding, schedule, request and ingest-filter sections organized into
 * collapsible accordion panels for create/edit source dialogs.
 */
export function SourceOptionsFields({
  draft,
  onChange,
  lastFetchAt,
  showSchedule = true,
  subscriptionUrl,
  existingGroups = [],
  onBackfillCountry,
  backfillBusy = false,
  backfillNotice,
}: {
  draft: SourceOptionsDraft
  onChange: (draft: SourceOptionsDraft) => void
  lastFetchAt?: string
  showSchedule?: boolean
  subscriptionUrl?: string
  existingGroups?: string[]
  onBackfillCountry?: () => void
  backfillBusy?: boolean
  backfillNotice?: string | null
}) {
  const [headerError, setHeaderError] = useState<string | null>(null)
  const [nowMs, setNowMs] = useState(() => Date.now())
  const [logoError, setLogoError] = useState<string | null>(null)
  const [faviconBusy, setFaviconBusy] = useState(false)
  const [customEmoji, setCustomEmoji] = useState("")
  const [proxyNodes, setProxyNodes] = useState<ProxyNode[]>([])
  const [proxyNodesLoaded, setProxyNodesLoaded] = useState(false)

  useEffect(() => {
    if (!showSchedule || !draft.scheduleEnabled) return
    const timer = window.setInterval(() => setNowMs(Date.now()), 60_000)
    return () => window.clearInterval(timer)
  }, [showSchedule, draft.scheduleEnabled])

  const interval = Number(draft.refreshInterval)
  const intervalValid =
    Number.isInteger(interval) && interval >= 60 && interval <= 2_592_000

  const hasCron = draft.refreshCron.trim() !== ""
  const nextRuns = useMemo(() => {
    if (!showSchedule || !draft.scheduleEnabled || !intervalValid || hasCron) return []
    const base = lastFetchAt ? new Date(lastFetchAt).getTime() : nowMs
    let previous = base
    return [1, 2, 3].map((n) => {
      const at = n === 1 ? Math.max(nowMs, previous + interval * 1000) : previous + interval * 1000
      previous = at
      return {
        at: formatRunTime(new Date(at)),
        relative: formatRelative(Math.max(0, Math.round((at - nowMs) / 1000))),
      }
    })
  }, [showSchedule, draft.scheduleEnabled, intervalValid, interval, lastFetchAt, nowMs, hasCron])

  const update = (patch: Partial<SourceOptionsDraft>) => onChange({ ...draft, ...patch })

  const setHeader = (id: string, patch: Partial<SourceHeaderRow>) => {
    update({
      headers: draft.headers.map((row) => (row.id === id ? { ...row, ...patch } : row)),
    })
  }

  const addHeader = () => {
    if (draft.headers.length >= 20) {
      setHeaderError(t("At most 20 custom headers are allowed"))
      return
    }
    setHeaderError(null)
    update({ headers: [...draft.headers, newHeaderRow()] })
  }

  const removeHeader = (id: string) => {
    update({ headers: draft.headers.filter((row) => row.id !== id) })
  }

  const selectAllow = (protocol: string) => {
    update({
      protocolAllow: toggleProtocol(draft.protocolAllow, protocol),
      protocolDeny: draft.protocolDeny.filter((item) => item !== protocol),
    })
  }

  const selectDeny = (protocol: string) => {
    update({
      protocolDeny: toggleProtocol(draft.protocolDeny, protocol),
      protocolAllow: draft.protocolAllow.filter((item) => item !== protocol),
    })
  }

  const proxyNodesLoading = showSchedule && draft.useProxy && !proxyNodesLoaded

  useEffect(() => {
    if (!showSchedule || !draft.useProxy || proxyNodesLoaded) return
    let cancelled = false
    void listNodes({ q: "enabled:true", limit: 200 })
      .then((res) => {
        if (cancelled) return
        setProxyNodes(res.nodes ?? [])
        setProxyNodesLoaded(true)
      })
      .catch(() => {
        if (cancelled) return
        setProxyNodes([])
        setProxyNodesLoaded(true)
      })
    return () => {
      cancelled = true
    }
  }, [showSchedule, draft.useProxy, proxyNodesLoaded])

  const handleLogoFile = (file: File | undefined) => {
    if (!file) return
    if (!["image/png", "image/jpeg", "image/webp"].includes(file.type)) {
      setLogoError(t("Logo must be PNG, JPEG or WebP"))
      return
    }
    if (file.size > 120 * 1024) {
      setLogoError(t("Logo must be smaller than 120 KB"))
      return
    }
    setLogoError(null)
    const reader = new FileReader()
    reader.onload = () => update({ logo: String(reader.result ?? "") })
    reader.readAsDataURL(file)
  }

  const canFetchFavicon = Boolean(
    subscriptionUrl && /^https?:\/\/[^/\s]+/i.test(subscriptionUrl.trim()),
  )

  const handleFetchFavicon = async () => {
    if (!subscriptionUrl || !canFetchFavicon || faviconBusy) return
    setFaviconBusy(true)
    setLogoError(null)
    try {
      const res = await fetchSourceFavicon(subscriptionUrl.trim())
      update({ logo: res.logo })
    } catch (err) {
      setLogoError(err instanceof Error ? err.message : t("Could not fetch site icon"))
    } finally {
      setFaviconBusy(false)
    }
  }

  const currentEmoji = draft.logo.startsWith("emoji:") ? draft.logo.slice("emoji:".length) : ""

  const scheduleSummary = draft.scheduleEnabled
    ? t(
        SOURCE_SCHEDULE_PRESETS.find((item) => item.seconds === interval)?.label ??
          `${draft.refreshInterval}s`,
      )
    : t("Manual only")

  const requestSummary = [
    draft.userAgent.trim() ? "UA" : null,
    draft.headers.length > 0 ? t("{count} headers", { count: draft.headers.length }) : null,
    draft.useProxy ? t("Proxy fetch") : null,
  ]
    .filter(Boolean)
    .join(" · ")

  const filterSummary = [
    draft.nameExclude.trim() ? t("Exclude regex") : null,
    draft.nameFilter.trim() ? t("Allow regex") : null,
    draft.protocolAllow.length > 0 ? `+${draft.protocolAllow.length}` : null,
    draft.protocolDeny.length > 0 ? `-${draft.protocolDeny.length}` : null,
  ]
    .filter(Boolean)
    .join(" · ")

  const normalizedExistingGroups = useMemo(() => {
    const seen = new Set<string>()
    const out: string[] = []
    for (const raw of existingGroups) {
      const trimmed = raw.trim()
      if (!trimmed || seen.has(trimmed)) continue
      seen.add(trimmed)
      out.push(trimmed)
    }
    return out
  }, [existingGroups])

  return (
    <div className="space-y-2.5">
      <AccordionSection
        title={t("Branding, group & note")}
        summaryBadge={draft.groupName.trim() || (draft.logo ? t("Logo set") : undefined)}
        defaultOpen
      >
        <div className="flex flex-wrap items-center gap-3">
          <SourceLogo
            logo={draft.logo}
            fallback={(draft.groupName || "?").slice(0, 1).toUpperCase()}
            className="size-11 text-lg"
          />
          <div className="flex flex-wrap items-center gap-1.5">
            <label className="inline-flex h-7 cursor-pointer items-center rounded-md border border-border px-2.5 text-xs hover:bg-muted/50">
              {t("Upload image")}
              <input
                type="file"
                accept="image/png,image/jpeg,image/webp"
                className="sr-only"
                onChange={(event) => {
                  handleLogoFile(event.target.files?.[0])
                  event.target.value = ""
                }}
              />
            </label>
            {showSchedule ? (
              <Button
                type="button"
                variant="outline"
                size="xs"
                onClick={() => void handleFetchFavicon()}
                disabled={!canFetchFavicon || faviconBusy}
                title={
                  canFetchFavicon
                    ? t("Fetch website icon from subscription URL")
                    : t("Enter subscription URL first")
                }
              >
                {faviconBusy ? (
                  <Loader2 className="size-3 animate-spin" />
                ) : (
                  <Globe className="size-3" />
                )}
                {t("Fetch site icon")}
              </Button>
            ) : null}
            {draft.logo ? (
              <Button type="button" variant="ghost" size="xs" onClick={() => update({ logo: "" })}>
                {t("Clear")}
              </Button>
            ) : null}
          </div>
        </div>

        <div className="space-y-1.5">
          <p className="text-[11px] text-muted-foreground">{t("Or pick an emoji icon:")}</p>
          <div className="flex flex-wrap items-center gap-1">
            {PRESET_EMOJIS.map((emoji) => {
              const selected = currentEmoji === emoji
              return (
                <button
                  key={emoji}
                  type="button"
                  onClick={() => {
                    setLogoError(null)
                    update({ logo: selected ? "" : `emoji:${emoji}` })
                  }}
                  aria-pressed={selected}
                  className={cn(
                    "grid size-7 place-items-center rounded border text-sm transition-colors",
                    selected
                      ? "border-primary bg-primary/10"
                      : "border-border hover:bg-muted/50",
                  )}
                >
                  {emoji}
                </button>
              )
            })}
            <Input
              value={customEmoji}
              onChange={(event) => {
                const val = event.target.value
                setCustomEmoji(val)
                const clean = val.trim()
                if (clean) {
                  setLogoError(null)
                  update({ logo: `emoji:${clean}` })
                }
              }}
              placeholder={t("Custom")}
              maxLength={8}
              className="h-7 w-16 px-2 text-center text-xs"
              aria-label={t("Custom emoji icon")}
            />
          </div>
        </div>

        {logoError ? <p className="text-[11px] text-destructive">{logoError}</p> : null}

        <Field label={t("Source group")} htmlFor="source-group">
          <Input
            id="source-group"
            value={draft.groupName}
            onChange={(event) => update({ groupName: event.target.value })}
            placeholder={t("e.g. Primary airports")}
            maxLength={64}
          />
          {normalizedExistingGroups.length > 0 ? (
            <div className="flex flex-wrap items-center gap-1 pt-1">
              <span className="text-[11px] text-muted-foreground">{t("Existing groups:")}</span>
              {normalizedExistingGroups.map((group) => {
                const active = draft.groupName.trim() === group
                return (
                  <button
                    key={group}
                    type="button"
                    onClick={() => update({ groupName: active ? "" : group })}
                    className={cn(
                      "rounded-full border px-2 py-0.5 text-[11px] transition-colors",
                      active
                        ? "border-primary bg-primary/10 text-primary"
                        : "border-border text-muted-foreground hover:text-foreground",
                    )}
                  >
                    {group}
                  </button>
                )
              })}
            </div>
          ) : null}
        </Field>

        <Field label={t("Note")} htmlFor="source-note">
          <Textarea
            id="source-note"
            value={draft.note}
            onChange={(event) => update({ note: event.target.value })}
            placeholder={t("Some notes to help manage this source and its subscription.")}
            className="min-h-14"
            maxLength={2000}
          />
        </Field>
      </AccordionSection>

      {showSchedule ? (
        <AccordionSection title={t("Scheduled updates")} summaryBadge={scheduleSummary}>
          <div className="flex items-center justify-between gap-3">
            <p className="text-[11px] text-muted-foreground">
              {t("When off, the source is only refreshed manually.")}
            </p>
            <Checkbox
              id="source-schedule-enabled"
              checked={draft.scheduleEnabled}
              onCheckedChange={(checked) => update({ scheduleEnabled: checked === true })}
              aria-label={t("Enable scheduled updates")}
            />
          </div>
          <div className={cn("space-y-2", !draft.scheduleEnabled && "opacity-50")}>
            <div className="flex flex-wrap gap-1.5">
              {SOURCE_SCHEDULE_PRESETS.map((preset) => (
                <button
                  key={preset.seconds}
                  type="button"
                  disabled={!draft.scheduleEnabled}
                  onClick={() => update({ refreshInterval: String(preset.seconds) })}
                  className={cn(
                    "rounded-full border px-2.5 py-1 text-[11px] transition-colors",
                    interval === preset.seconds
                      ? "border-primary bg-primary/10 text-primary"
                      : "border-border text-muted-foreground hover:text-foreground",
                  )}
                >
                  {t(preset.label)}
                </button>
              ))}
            </div>
            <div className="flex items-center gap-2">
              <Input
                id="source-interval"
                type="number"
                min={60}
                max={2592000}
                value={draft.refreshInterval}
                onChange={(event) => update({ refreshInterval: event.target.value })}
                disabled={!draft.scheduleEnabled}
                className="h-8 w-32 font-mono text-xs"
                aria-label={t("Refresh interval (seconds)")}
              />
              <span className="text-[11px] text-muted-foreground">
                {t("seconds (60 – 2592000)")}
              </span>
            </div>
            {!intervalValid ? (
              <p className="text-[11px] text-destructive">
                {t("Refresh interval must be between 60 and 2592000 seconds")}
              </p>
            ) : null}
            <div className="space-y-1">
              <Field label={t("Cron expression (optional, UTC)")} htmlFor="source-cron">
                <Input
                  id="source-cron"
                  value={draft.refreshCron}
                  onChange={(event) => update({ refreshCron: event.target.value })}
                  disabled={!draft.scheduleEnabled}
                  placeholder="*/30 * * * *"
                  className="h-8 w-56 font-mono text-xs"
                />
              </Field>
              <p className="text-[11px] text-muted-foreground">
                {t("When set, takes precedence over the interval: minute hour day-of-month month weekday.")}
              </p>
            </div>
            {hasCron ? (
              <p className="text-[11px] text-muted-foreground">
                {t("Cron is evaluated by the server in UTC; the interval preview above is ignored.")}
              </p>
            ) : null}
            {nextRuns.length > 0 ? (
              <div className="grid gap-1 rounded-md bg-muted/30 p-2 text-[11px] text-muted-foreground">
                <span className="font-medium text-foreground">{t("Next runs")}</span>
                {nextRuns.map((run, index) => (
                  <span key={run.at + index} className="flex items-center justify-between gap-2">
                    <span>{t("Run {n}", { n: index + 1 })}</span>
                    <span className="font-mono text-foreground">{run.at}</span>
                    <span>{run.relative}</span>
                  </span>
                ))}
              </div>
            ) : null}
          </div>
        </AccordionSection>
      ) : null}

      {showSchedule ? (
        <AccordionSection
          title={t("Request settings & proxy download")}
          summaryBadge={requestSummary || undefined}
        >
          <Field label={t("User agent")} htmlFor="source-user-agent">
            <Input
              id="source-user-agent"
              value={draft.userAgent}
              onChange={(event) => update({ userAgent: event.target.value })}
              placeholder="HaoMesh/1.0"
            />
          </Field>
          <div className="space-y-2">
            <div className="flex items-center justify-between gap-2">
              <div>
                <p className="text-xs font-medium text-foreground">{t("Custom request headers")}</p>
                <p className="text-[11px] text-muted-foreground">
                  {t("Empty rows are ignored. User-Agent is controlled above.")}
                </p>
              </div>
              <Button type="button" variant="outline" size="xs" onClick={addHeader}>
                <Plus className="size-3" />
                {t("Add header")}
              </Button>
            </div>
            {draft.headers.length === 0 ? (
              <p className="text-[11px] text-muted-foreground">{t("No custom headers")}</p>
            ) : (
              <div className="space-y-1.5">
                {draft.headers.map((row) => (
                  <div key={row.id} className="flex items-center gap-1.5">
                    <Input
                      value={row.key}
                      onChange={(event) => setHeader(row.id, { key: event.target.value })}
                      placeholder="Header Key"
                      className="h-8 flex-1 font-mono text-xs"
                      aria-label={t("Header key")}
                    />
                    <Input
                      value={row.value}
                      onChange={(event) => setHeader(row.id, { value: event.target.value })}
                      placeholder="Header Value"
                      className="h-8 flex-1 font-mono text-xs"
                      aria-label={t("Header value")}
                    />
                    <IconTooltip label={t("Remove header")}>
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        className="size-8 text-destructive"
                        onClick={() => removeHeader(row.id)}
                        aria-label={t("Remove header")}
                      >
                        <X className="size-3.5" />
                      </Button>
                    </IconTooltip>
                  </div>
                ))}
              </div>
            )}
            {headerError ? <p className="text-[11px] text-destructive">{headerError}</p> : null}
          </div>
          <div className="space-y-2 border-t border-border/60 pt-2">
            <label className="flex cursor-pointer items-start gap-2 text-xs">
              <Checkbox
                checked={draft.useProxy}
                onCheckedChange={(checked) =>
                  update({ useProxy: checked === true, proxyNodeId: checked === true ? draft.proxyNodeId : "" })
                }
              />
              <span>
                <span className="font-medium text-foreground">{t("Download through a proxy node")}</span>
                <span className="block text-[11px] text-muted-foreground">
                  {t("Fetch the subscription through the selected node instead of the host network.")}
                </span>
              </span>
            </label>
            {draft.useProxy ? (
              <div className="space-y-1.5">
                <Select
                  value={draft.proxyNodeId}
                  onValueChange={(value) => update({ proxyNodeId: value })}
                >
                  <SelectTrigger className="w-full" aria-label={t("Proxy node")}>
                    <SelectValue placeholder={t("Select a node")} />
                  </SelectTrigger>
                  <SelectContent>
                    {proxyNodes.map((node) => (
                      <SelectItem key={node.id} value={node.id}>
                        {node.note?.trim() || node.alias?.trim() || node.sourceName?.trim() || node.displayName} · {node.protocol}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {proxyNodesLoading ? (
                  <p className="text-[11px] text-muted-foreground">{t("Loading nodes…")}</p>
                ) : proxyNodes.length === 0 ? (
                  <p className="text-[11px] text-destructive">{t("No enabled nodes available")}</p>
                ) : null}
                <p className="text-[11px] text-muted-foreground">
                  {t("The node session starts on each refresh; a failing node makes the fetch fail.")}
                </p>
              </div>
            ) : null}
          </div>
        </AccordionSection>
      ) : null}

      <AccordionSection
        title={t("Name preprocessing")}
        summaryBadge={
          draft.nameReplacements.length > 0
            ? t("{count} rules", { count: draft.nameReplacements.length })
            : draft.uniqueNames
              ? t("Unique")
              : undefined
        }
      >
        <p className="text-[11px] text-muted-foreground">
          {t("Regular-expression replacements applied to generated display names, in order.")}
        </p>
        <div className="space-y-1.5">
          {draft.nameReplacements.map((row) => (
            <div key={row.id} className="flex items-center gap-1.5">
              <Input
                value={row.pattern}
                onChange={(event) =>
                  update({
                    nameReplacements: draft.nameReplacements.map((item) =>
                      item.id === row.id ? { ...item, pattern: event.target.value } : item,
                    ),
                  })
                }
                placeholder={t("Pattern")}
                className="h-8 flex-1 font-mono text-xs"
                aria-label={t("Name replacement pattern")}
              />
              <Input
                value={row.replacement}
                onChange={(event) =>
                  update({
                    nameReplacements: draft.nameReplacements.map((item) =>
                      item.id === row.id ? { ...item, replacement: event.target.value } : item,
                    ),
                  })
                }
                placeholder={t("Replacement")}
                className="h-8 flex-1 font-mono text-xs"
                aria-label={t("Name replacement value")}
              />
              <IconTooltip label={t("Remove name replacement")}>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="size-8 text-destructive"
                  onClick={() =>
                    update({
                      nameReplacements: draft.nameReplacements.filter((item) => item.id !== row.id),
                    })
                  }
                  aria-label={t("Remove name replacement")}
                >
                  <X className="size-3.5" />
                </Button>
              </IconTooltip>
            </div>
          ))}
          <Button
            type="button"
            variant="outline"
            size="xs"
            onClick={() =>
              update({ nameReplacements: [...draft.nameReplacements, newReplacementRow()] })
            }
          >
            <Plus className="size-3" />
            {t("Add name replacement")}
          </Button>
        </div>
        <label className="flex cursor-pointer items-start gap-2 text-xs">
          <Checkbox
            checked={draft.uniqueNames}
            onCheckedChange={(checked) => update({ uniqueNames: checked === true })}
          />
          <span>
            <span className="font-medium text-foreground">{t("Unique display names within one import")}</span>
            <span className="block text-[11px] text-muted-foreground">
              {t("Duplicate names get a #2, #3 suffix. Combine with the name prefix to distinguish airports.")}
            </span>
          </span>
        </label>
      </AccordionSection>

      <AccordionSection
        title={t("Node processing (applied at fetch time)")}
        summaryBadge={filterSummary || undefined}
      >
        <p className="text-[11px] text-muted-foreground">
          {t("Excluded entries are not stored and are not recorded as ingest errors. Exclude rules take precedence over allow rules.")}
        </p>
        <Field label={t("Name exclude list (drop matching regex)")} htmlFor="source-name-exclude">
          <Input
            id="source-name-exclude"
            value={draft.nameExclude}
            onChange={(event) => update({ nameExclude: event.target.value })}
            placeholder="剩余|到期|流量|官网|过期"
            className="font-mono text-xs"
            maxLength={256}
          />
          <p className="text-[11px] text-muted-foreground">
            {t("Matching node names will be dropped immediately at fetch time (e.g. airport info/expiry lines).")}
          </p>
        </Field>
        <Field label={t("Name allow list (keep matching regex)")} htmlFor="source-name-filter">
          <Input
            id="source-name-filter"
            value={draft.nameFilter}
            onChange={(event) => update({ nameFilter: event.target.value })}
            placeholder="(?i)netflix|disney"
            className="font-mono text-xs"
            maxLength={256}
          />
          <p className="text-[11px] text-muted-foreground">
            {t("Optional: when filled, ONLY nodes whose name matches this regex are kept.")}
          </p>
        </Field>
        <div className="space-y-1.5">
          <p className="text-[11px] font-medium text-foreground">{t("Protocol allow list")}</p>
          <div className="flex flex-wrap gap-1">
            {SOURCE_PROTOCOLS.map((protocol) => (
              <button
                key={`allow-${protocol}`}
                type="button"
                onClick={() => selectAllow(protocol)}
                aria-pressed={draft.protocolAllow.includes(protocol)}
                className={cn(
                  "rounded border px-1.5 py-0.5 font-mono text-[11px]",
                  draft.protocolAllow.includes(protocol)
                    ? "border-primary bg-primary/10 text-primary"
                    : "border-border text-muted-foreground hover:text-foreground",
                )}
              >
                {protocol}
              </button>
            ))}
          </div>
          <p className="text-[10px] text-muted-foreground">
            {t("Only the selected protocols are kept. Leave empty to keep all.")}
          </p>
        </div>
        <div className="space-y-1.5">
          <p className="text-[11px] font-medium text-foreground">{t("Protocol deny list")}</p>
          <div className="flex flex-wrap gap-1">
            {SOURCE_PROTOCOLS.map((protocol) => (
              <button
                key={`deny-${protocol}`}
                type="button"
                onClick={() => selectDeny(protocol)}
                aria-pressed={draft.protocolDeny.includes(protocol)}
                className={cn(
                  "rounded border px-1.5 py-0.5 font-mono text-[11px]",
                  draft.protocolDeny.includes(protocol)
                    ? "border-danger/40 bg-danger-soft text-status-danger"
                    : "border-border text-muted-foreground hover:text-foreground",
                )}
              >
                {protocol}
              </button>
            ))}
          </div>
          <p className="text-[10px] text-muted-foreground">
            {t("The deny list wins over the allow list.")}
          </p>
        </div>
      </AccordionSection>

      <AccordionSection title={t("Advanced options & country auto-fill")}>
        {showSchedule ? (
          <>
            <label className="flex cursor-pointer items-start gap-2 text-xs">
              <Checkbox
                checked={draft.parseUsage}
                onCheckedChange={(checked) => update({ parseUsage: checked === true })}
              />
              <span>
                <span className="font-medium text-foreground">{t("Parse usage information")}</span>
                <span className="block text-[11px] text-muted-foreground">
                  {t("Read quota and expiry from the Subscription-Userinfo response header.")}
                </span>
              </span>
            </label>
            <label className="flex cursor-pointer items-start gap-2 text-xs">
              <Checkbox
                checked={draft.insecureTls}
                onCheckedChange={(checked) => update({ insecureTls: checked === true })}
              />
              <span>
                <span className="font-medium text-foreground">{t("Skip TLS certificate verification")}</span>
                <span className="block text-[11px] text-muted-foreground">
                  {t("Only enable for a subscription host with a broken certificate; SSRF protection still applies.")}
                </span>
              </span>
            </label>
          </>
        ) : null}
        <label className="flex cursor-pointer items-start gap-2 text-xs">
          <Checkbox
            checked={draft.recheckAfterRefresh}
            onCheckedChange={(checked) => update({ recheckAfterRefresh: checked === true })}
          />
          <span>
            <span className="font-medium text-foreground">{t("Recheck after refresh")}</span>
            <span className="block text-[11px] text-muted-foreground">
              {t("Make freshly imported nodes due for probing immediately.")}
            </span>
          </span>
        </label>
        <div className="space-y-2 border-t border-border/60 pt-2">
          <p className="text-xs font-medium text-foreground">{t("Country auto-fill")}</p>
          <p className="text-[11px] text-muted-foreground">
            {t("Guess the country from node names and emoji flags when no measured country exists. Probes always win.")}
          </p>
          <label className="flex cursor-pointer items-start gap-2 text-xs">
            <Checkbox
              checked={draft.autoCountry}
              onCheckedChange={(checked) => update({ autoCountry: checked === true })}
            />
            <span>
              <span className="font-medium text-foreground">{t("Fill new nodes automatically")}</span>
              <span className="block text-[11px] text-muted-foreground">
                {t("Applied at ingest; only fills an empty measured country.")}
              </span>
            </span>
          </label>
          {onBackfillCountry ? (
            <div className="flex flex-wrap items-center gap-2">
              <Button
                type="button"
                variant="outline"
                size="xs"
                onClick={onBackfillCountry}
                disabled={backfillBusy}
              >
                {backfillBusy ? <Loader2 className="size-3 animate-spin" /> : null}
                {t("Backfill existing nodes")}
              </Button>
              {backfillNotice ? (
                <span className="text-[11px] text-muted-foreground">{backfillNotice}</span>
              ) : null}
            </div>
          ) : null}
        </div>
      </AccordionSection>
    </div>
  )
}
