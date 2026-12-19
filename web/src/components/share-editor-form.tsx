import { useMemo, useState } from "react"
import {
  AlertTriangle,
  ArrowRight,
  Boxes,
  Check,
  Filter,
  GitBranch,
  Shield,
  Sliders,
} from "lucide-react"

import { NodeTransferPicker } from "@/components/node-transfer-picker"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Field } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import type {
  Chain,
  DeliveryTemplate,
  ProxyNode,
  SavedQuery,
  ShareFormat,
  ShareSelectionMode,
} from "@/lib/api"
import { t } from "@/lib/i18n"
import { nodePrimaryLabel } from "@/lib/node-format"
import { cn } from "@/lib/utils"

const DEFAULT_TEMPLATE_OPTION = "__default"
const DEFAULT_EXCLUDE_REGEX =
  "过期|剩余|流量|官网|测试|到期|套餐|expire|traffic|reset"
const REGION_INCLUDE_REGEX = "香港|台湾|日本|新加坡|美国|HK|TW|JP|SG|US"

const EXPIRY_DAY_PRESETS: Array<{ label: string; value: string }> = [
  { label: "Never", value: "" },
  { label: "7 days", value: "7" },
  { label: "30 days", value: "30" },
  { label: "90 days", value: "90" },
  { label: "365 days", value: "365" },
]

const DEVICE_LIMIT_PRESETS: Array<{ label: string; value: string }> = [
  { label: "Unlimited", value: "" },
  { label: "3 devices", value: "3" },
  { label: "5 devices", value: "5" },
  { label: "10 devices", value: "10" },
]

import type { EditorTab } from "@/components/share-editor-tabs"

export type { EditorTab }

const UUID_RE =
  /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/gi

function chainHopSummary(ch: Chain): string {
  const hops = [...(ch.hops ?? [])].sort((a, b) => a.position - b.position)
  if (hops.length === 2) {
    const rCount = (hops[0].expression.match(UUID_RE) ?? []).length
    const lCount = (hops[1].expression.match(UUID_RE) ?? []).length
    if (rCount > 0 || lCount > 0) {
      return `${t("{count} relay", { count: rCount || 1 })} → ${t("{count} landing", { count: lCount || 1 })}`
    }
  }
  return `${hops.length}H`
}

function safeRegex(pattern: string): { re: RegExp | null; invalid: boolean } {
  const trimmed = pattern.trim()
  if (!trimmed) return { re: null, invalid: false }
  try {
    return { re: new RegExp(trimmed, "i"), invalid: false }
  } catch {
    return { re: null, invalid: true }
  }
}

export interface ShareEditorFormProps {
  modeKind: "create" | "edit"
  idPrefix: string
  name: string
  onNameChange: (v: string) => void
  nameTemplate: string
  onNameTemplateChange: (v: string) => void
  nodeScript: string
  onNodeScriptChange: (v: string) => void
  templateId: string
  onTemplateIdChange: (v: string) => void
  formatTemplates: Record<string, string>
  onFormatTemplatesChange: (v: Record<string, string>) => void
  format: ShareFormat
  onFormatChange: (v: ShareFormat) => void
  selectionMode: ShareSelectionMode
  onSelectionModeChange: (v: ShareSelectionMode) => void
  selectedNodeIds: string[]
  onSelectedNodeIdsChange: (v: string[]) => void
  expression: string
  onExpressionChange: (v: string) => void
  savedQueryId: string
  onSavedQueryIdChange: (v: string) => void
  excludeRegex: string
  onExcludeRegexChange: (v: string) => void
  includeRegex: string
  onIncludeRegexChange: (v: string) => void
  deduplicate: boolean
  onDeduplicateChange: (v: boolean) => void
  onlyHealthy: boolean
  onOnlyHealthyChange: (v: boolean) => void
  maxLatencyMs: string
  onMaxLatencyMsChange: (v: string) => void
  chainIds: string[]
  onChainIdsChange: (v: string[]) => void
  // Quotas: create uses expiresInDays, edit uses expiresAt datetime-local
  expiresInDays?: string
  onExpiresInDaysChange?: (v: string) => void
  expiresAt?: string
  onExpiresAtChange?: (v: string) => void
  maxNodes: string
  onMaxNodesChange: (v: string) => void
  maxDevices: string
  onMaxDevicesChange: (v: string) => void
  allowPaid: boolean
  onAllowPaidChange: (v: boolean) => void
  savedQueries: SavedQuery[]
  templates: DeliveryTemplate[]
  chains: Chain[]
  nodes: ProxyNode[]
  loadingNodes: boolean
  error: string | null
  /** Controlled step; when set the dialog footer owns next/back navigation. */
  tab?: EditorTab
  onTabChange?: (tab: EditorTab) => void
}

export function ShareEditorForm(props: ShareEditorFormProps) {
  const [internalTab, setInternalTab] = useState<EditorTab>("nodes")
  const tab = props.tab ?? internalTab
  const setTab = (next: EditorTab) => {
    setInternalTab(next)
    props.onTabChange?.(next)
  }
  const namedTemplates = useMemo(
    () => props.templates.filter((item) => Boolean(item.id)),
    [props.templates],
  )
  const chainSet = useMemo(() => new Set(props.chainIds), [props.chainIds])

  const toggleChain = (id: string) => {
    if (chainSet.has(id)) {
      props.onChainIdsChange(props.chainIds.filter((c) => c !== id))
    } else {
      props.onChainIdsChange([...props.chainIds, id])
    }
  }

  // Live regex preview against manually selected nodes (or full enabled catalog for dynamic mode)
  const regexPreview = useMemo(() => {
    const ex = safeRegex(props.excludeRegex)
    const inc = safeRegex(props.includeRegex)
    const samplePool =
      props.selectionMode === "manual" && props.selectedNodeIds.length > 0
        ? props.nodes.filter((n) => props.selectedNodeIds.includes(n.id))
        : props.nodes
    let kept = 0
    for (const n of samplePool) {
      if (props.onlyHealthy && !n.lastProbeOk) continue
      const latencyCap = Number.parseInt(props.maxLatencyMs, 10)
      if (Number.isFinite(latencyCap) && latencyCap > 0) {
        if (typeof n.latencyMs !== "number" || n.latencyMs > latencyCap) continue
      }
      const label = nodePrimaryLabel(n)
      if (ex.re && ex.re.test(label)) continue
      if (inc.re && !inc.re.test(label)) continue
      kept += 1
    }
    return {
      total: samplePool.length,
      kept,
      excludeInvalid: ex.invalid,
      includeInvalid: inc.invalid,
    }
  }, [
    props.excludeRegex,
    props.includeRegex,
    props.nodes,
    props.onlyHealthy,
    props.maxLatencyMs,
    props.selectedNodeIds,
    props.selectionMode,
  ])

  const nodesTabBadge =
    props.selectionMode === "manual"
      ? t("Manual ({count})", { count: props.selectedNodeIds.length })
      : props.selectionMode === "hybrid"
        ? t("Hybrid ({count} pinned)", { count: props.selectedNodeIds.length })
        : t("Dynamic")

  const processingBadgeParts: string[] = []
  if (props.deduplicate) processingBadgeParts.push(t("Deduplicated"))
  if (props.onlyHealthy) processingBadgeParts.push(t("Healthy only"))
  if ((Number.parseInt(props.maxLatencyMs, 10) || 0) > 0) {
    processingBadgeParts.push(t("Latency ≤ {ms} ms", { ms: props.maxLatencyMs }))
  }
  if (props.chainIds.length > 0) {
    processingBadgeParts.push(t("{count} chains", { count: props.chainIds.length }))
  }

  const quotaBadge =
    props.modeKind === "create"
      ? props.expiresInDays?.trim()
        ? `${props.expiresInDays}d`
        : t("Never")
      : props.expiresAt?.trim()
        ? t("Timed")
        : t("Never")

  return (
    <div className="space-y-5">
      {/* Flat Always-visible Top Identity Row (no outer box wrapper) */}
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label={t("Name")} htmlFor={`${props.idPrefix}-name`}>
          <Input
            id={`${props.idPrefix}-name`}
            value={props.name}
            onChange={(event) => props.onNameChange(event.target.value)}
            placeholder={t("e.g. Daily Office Subscription")}
            autoFocus
          />
        </Field>
        <Field label={t("Template")} htmlFor={`${props.idPrefix}-template`}>
          <Select value={props.templateId} onValueChange={props.onTemplateIdChange}>
            <SelectTrigger id={`${props.idPrefix}-template`} className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={DEFAULT_TEMPLATE_OPTION}>
                {t("Use default template")}
              </SelectItem>
              {namedTemplates.map((tpl) => (
                <SelectItem key={tpl.id} value={tpl.id!}>
                  {tpl.name} {tpl.isDefault ? `(${t("Default")})` : ""}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field label={t("Node name template")} htmlFor={`${props.idPrefix}-name-template`} hint={t("Optional. Placeholders: {flag} {country} {name} {id} {latency} {fraud} {unlock}.")}>
          <Input
            id={`${props.idPrefix}-name-template`}
            value={props.nameTemplate}
            onChange={(event) => props.onNameTemplateChange(event.target.value)}
            placeholder="{flag} {country} {name}"
          />
        </Field>
        <Field label={t("Node script (Goja, optional)")} htmlFor={`${props.idPrefix}-node-script`} hint={t("Optional JavaScript run on the rendered document. Define function transform(content), return a string, or return {content, nodes}; 2s timeout.")}>
          <textarea
            id={`${props.idPrefix}-node-script`}
            className="min-h-20 w-full rounded-md border border-input bg-background px-3 py-2 font-mono text-xs"
            value={props.nodeScript}
            onChange={(event) => props.onNodeScriptChange(event.target.value)}
            placeholder="function transform(content) { return content }"
          />
        </Field>
      </div>

      {/* Linear-style flat underline step tabs (no card buttons) */}
      <div
        role="tablist"
        aria-label={t("Subscription setup steps")}
        className="flex flex-wrap items-center gap-6 border-b border-border/80"
      >
        {(
          [
            {
              id: "nodes" as const,
              step: "1",
              icon: Boxes,
              title: "Node selection",
              badge: nodesTabBadge,
            },
            {
              id: "processing" as const,
              step: "2",
              icon: Sliders,
              title: "Processing & relay chains",
              badge:
                processingBadgeParts.length > 0
                  ? processingBadgeParts.join(" · ")
                  : t("Optional"),
            },
            {
              id: "quotas" as const,
              step: "3",
              icon: Shield,
              title: "Expiry & security quotas",
              badge: quotaBadge,
            },
          ] as const
        ).map((item) => {
          const Icon = item.icon
          const active = tab === item.id
          return (
            <button
              key={item.id}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => setTab(item.id)}
              className={cn(
                "-mb-px inline-flex items-center gap-2 border-b-2 pb-2.5 text-left transition-colors",
                active
                  ? "border-primary text-foreground"
                  : "border-transparent text-muted-foreground hover:border-border hover:text-foreground",
              )}
            >
              <span
                className={cn(
                  "grid size-4 shrink-0 place-items-center rounded-full text-[10px] font-bold",
                  active
                    ? "bg-primary text-primary-foreground"
                    : "bg-muted text-muted-foreground",
                )}
              >
                {item.step}
              </span>
              <Icon className="size-3.5 shrink-0" aria-hidden="true" />
              <span className="text-xs font-semibold">{t(item.title)}</span>
              <span
                className={cn(
                  "max-w-32 truncate rounded-full px-1.5 py-0.5 font-mono text-[10px] leading-none",
                  active
                    ? "bg-primary/12 text-primary"
                    : "bg-muted text-muted-foreground",
                )}
              >
                {item.badge}
              </span>
            </button>
          )
        })}
      </div>

      {/* TAB 1: 节点选择 */}
      {tab === "nodes" ? (
        <NodeTransferPicker
          idPrefix={props.idPrefix}
          mode={props.selectionMode}
          onModeChange={props.onSelectionModeChange}
          nodes={props.nodes}
          loadingNodes={props.loadingNodes}
          selectedIds={props.selectedNodeIds}
          onSelectedIdsChange={props.onSelectedNodeIdsChange}
          expression={props.expression}
          onExpressionChange={props.onExpressionChange}
          savedQueries={props.savedQueries}
          savedQueryId={props.savedQueryId}
          onSavedQueryIdChange={props.onSavedQueryIdChange}
        />
      ) : null}

      {/* TAB 2: 节点处理与中转链 (flat hairline sections, zero nested cards) */}
      {tab === "processing" ? (
        <div className="divide-y divide-border/70">
          {/* Node processing section */}
          <div className="space-y-3 pb-5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="flex items-center gap-1.5 text-sm font-semibold text-foreground">
                <Filter className="size-4 text-primary" aria-hidden="true" />
                {t("Node processing (deduplicate & filter)")}
              </span>
              <span className="font-mono text-xs text-muted-foreground">
                {t("Preview keep: {kept} / {total}", {
                  kept: regexPreview.kept,
                  total: regexPreview.total,
                })}
              </span>
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <label className="flex cursor-pointer items-start gap-2.5 py-1 text-xs">
                <Checkbox
                  id={`${props.idPrefix}-dedupe`}
                  checked={props.deduplicate}
                  onCheckedChange={(v) => props.onDeduplicateChange(Boolean(v))}
                  className="mt-0.5"
                />
                <div className="space-y-0.5">
                  <p className="font-medium text-foreground">
                    {t("Deduplicate nodes (same protocol + host + port)")}
                  </p>
                  <p className="text-muted-foreground">
                    {t("Automatically removes duplicate endpoints merged from multiple sources.")}
                  </p>
                </div>
              </label>

              <label className="flex cursor-pointer items-start gap-2.5 py-1 text-xs">
                <Checkbox
                  id={`${props.idPrefix}-only-healthy`}
                  checked={props.onlyHealthy}
                  onCheckedChange={(v) => props.onOnlyHealthyChange(Boolean(v))}
                  className="mt-0.5"
                />
                <div className="space-y-0.5">
                  <p className="font-medium text-foreground">
                    {t("Only include healthy nodes (last probe OK)")}
                  </p>
                  <p className="text-muted-foreground">
                    {t("Skips unreachable or failed nodes automatically when clients update.")}
                  </p>
                </div>
              </label>
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <Field label={t("Max latency (ms)")} htmlFor={`${props.idPrefix}-max-latency`}>
                <Input
                  id={`${props.idPrefix}-max-latency`}
                  type="number"
                  min={0}
                  max={600000}
                  inputMode="numeric"
                  value={props.maxLatencyMs}
                  onChange={(event) => props.onMaxLatencyMsChange(event.target.value)}
                  placeholder={t("Unlimited")}
                />
              </Field>
              <p className="self-end pb-2 text-[11px] text-muted-foreground">
                {t("Nodes above this latency (or with no measurement) are left out. 0 or blank means no limit.")}
              </p>
            </div>

            {/* Regex quick presets */}
            <div className="flex flex-wrap items-center gap-1.5 pt-1 text-xs">
              <span className="text-muted-foreground">{t("Quick regex presets")}:</span>
              <Button
                type="button"
                variant="outline"
                size="xs"
                onClick={() => props.onExcludeRegexChange(DEFAULT_EXCLUDE_REGEX)}
              >
                {t("Fill default ad/traffic filter")}
              </Button>
              <Button
                type="button"
                variant="outline"
                size="xs"
                onClick={() => props.onIncludeRegexChange(REGION_INCLUDE_REGEX)}
              >
                {t("Keep HK/TW/JP/SG/US only")}
              </Button>
              {props.excludeRegex || props.includeRegex ? (
                <Button
                  type="button"
                  variant="ghost"
                  size="xs"
                  onClick={() => {
                    props.onExcludeRegexChange("")
                    props.onIncludeRegexChange("")
                  }}
                >
                  {t("Clear")}
                </Button>
              ) : null}
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <Field
                label={t("Exclude nodes matching regex")}
                htmlFor={`${props.idPrefix}-exclude-regex`}
              >
                <Input
                  id={`${props.idPrefix}-exclude-regex`}
                  value={props.excludeRegex}
                  onChange={(e) => props.onExcludeRegexChange(e.target.value)}
                  placeholder={DEFAULT_EXCLUDE_REGEX}
                  className={cn(
                    "font-mono text-xs",
                    regexPreview.excludeInvalid && "border-destructive",
                  )}
                />
              </Field>
              <Field
                label={t("Keep only nodes matching regex (optional)")}
                htmlFor={`${props.idPrefix}-include-regex`}
              >
                <Input
                  id={`${props.idPrefix}-include-regex`}
                  value={props.includeRegex}
                  onChange={(e) => props.onIncludeRegexChange(e.target.value)}
                  placeholder={t("Leave empty to keep all non-excluded nodes")}
                  className={cn(
                    "font-mono text-xs",
                    regexPreview.includeInvalid && "border-destructive",
                  )}
                />
              </Field>
            </div>
          </div>

          {/* Attached Relay Proxy Groups section */}
          <div className="space-y-3 pt-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <p className="flex items-center gap-1.5 text-sm font-semibold text-foreground">
                  <GitBranch className="size-4 text-status-warning" aria-hidden="true" />
                  {t("Attach relay chains (optional)")}
                </p>
                <p className="text-xs text-muted-foreground">
                  {t("Selected relay groups render natively as dialer-proxy / detour / underlying-proxy.")}
                </p>
              </div>
              <a
                href="#chains"
                className="inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline"
              >
                {t("Manage chains")}
                <ArrowRight className="size-3" />
              </a>
            </div>
            {props.chains.length === 0 ? (
              <p className="border-y border-hairline py-5 text-center text-xs text-muted-foreground">
                {t("No enabled relay chains yet. Build Relay × Landing pairs in Multi-hop chains.")}
              </p>
            ) : (
              <div className="divide-y divide-border/60 border-y border-border/70">
                {props.chains.map((ch) => {
                  const checked = chainSet.has(ch.id)
                  return (
                    <button
                      key={ch.id}
                      type="button"
                      onClick={() => toggleChain(ch.id)}
                      className={cn(
                        "flex w-full items-center justify-between gap-2 px-2 py-2 text-left text-xs transition-colors",
                        checked
                          ? "bg-status-warning/10 text-foreground"
                          : "text-foreground hover:bg-muted/40",
                      )}
                    >
                      <span className="flex min-w-0 items-center gap-2">
                        <span
                          className={cn(
                            "grid size-4 shrink-0 place-items-center rounded border",
                            checked
                              ? "border-status-warning bg-status-warning text-primary-foreground"
                              : "border-border",
                          )}
                        >
                          {checked ? <Check className="size-3" /> : null}
                        </span>
                        <span className="truncate font-medium">{ch.name}</span>
                      </span>
                      <Badge variant="outline" className="shrink-0 font-mono text-[10px]">
                        {chainHopSummary(ch)}
                      </Badge>
                    </button>
                  )
                })}
              </div>
            )}
          </div>
        </div>
      ) : null}

      {/* TAB 3: 有效期与安全配额 (flat hairline layout) */}
      {tab === "quotas" ? (
        <div className="space-y-4">
          {props.modeKind === "create" && props.onExpiresInDaysChange ? (
            <div className="space-y-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="text-xs font-semibold text-foreground">
                  {t("Expiry (days)")}
                </span>
                <div className="flex flex-wrap gap-1.5">
                  {EXPIRY_DAY_PRESETS.map((preset) => (
                    <button
                      key={preset.label}
                      type="button"
                      onClick={() => props.onExpiresInDaysChange?.(preset.value)}
                      className={cn(
                        "rounded-md border px-2 py-0.5 text-xs transition-colors",
                        (props.expiresInDays ?? "") === preset.value
                          ? "border-primary bg-primary/10 font-medium text-primary"
                          : "border-border bg-background text-muted-foreground hover:text-foreground",
                      )}
                    >
                      {t(preset.label)}
                    </button>
                  ))}
                </div>
              </div>
              <Input
                id={`${props.idPrefix}-expiry`}
                type="number"
                min={1}
                max={3650}
                inputMode="numeric"
                value={props.expiresInDays ?? ""}
                onChange={(e) => props.onExpiresInDaysChange?.(e.target.value)}
                placeholder={t("Leave blank for never expires")}
              />
            </div>
          ) : props.onExpiresAtChange ? (
            <div className="space-y-1.5">
              <div className="flex items-center justify-between gap-2">
                <label
                  htmlFor={`${props.idPrefix}-expiry`}
                  className="text-xs font-semibold text-foreground"
                >
                  {t("Expires at")}
                </label>
                {props.expiresAt ? (
                  <Button
                    type="button"
                    size="xs"
                    variant="ghost"
                    onClick={() => props.onExpiresAtChange?.("")}
                  >
                    {t("Set to never expire")}
                  </Button>
                ) : null}
              </div>
              <Input
                id={`${props.idPrefix}-expiry`}
                type="datetime-local"
                value={props.expiresAt ?? ""}
                onChange={(e) => props.onExpiresAtChange?.(e.target.value)}
              />
              <p className="text-xs text-muted-foreground">
                {t("Clear the date to remove the expiry. New expiries must be in the future and within 3650 days.")}
              </p>
            </div>
          ) : null}

          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t("Max nodes")} htmlFor={`${props.idPrefix}-max-nodes`}>
              <Input
                id={`${props.idPrefix}-max-nodes`}
                type="number"
                min={0}
                max={20000}
                inputMode="numeric"
                value={props.maxNodes}
                onChange={(event) => props.onMaxNodesChange(event.target.value)}
                placeholder={t("Unlimited")}
              />
            </Field>
            <div className="space-y-1.5">
              <div className="flex flex-wrap items-center justify-between gap-1.5">
                <label
                  htmlFor={`${props.idPrefix}-max-devices`}
                  className="text-xs font-medium text-foreground"
                >
                  {t("Device limit")}
                </label>
                <div className="flex flex-wrap gap-1">
                  {DEVICE_LIMIT_PRESETS.map((p) => (
                    <button
                      key={p.label}
                      type="button"
                      onClick={() => props.onMaxDevicesChange(p.value)}
                      className={cn(
                        "rounded border px-1.5 py-0.5 text-[11px] transition-colors",
                        props.maxDevices === p.value ||
                          (p.value === "" && (props.maxDevices === "" || props.maxDevices === "0"))
                          ? "border-primary bg-primary/10 font-medium text-primary"
                          : "border-border bg-background text-muted-foreground hover:text-foreground",
                      )}
                    >
                      {t(p.label)}
                    </button>
                  ))}
                </div>
              </div>
              <Input
                id={`${props.idPrefix}-max-devices`}
                type="number"
                min={0}
                max={10000}
                inputMode="numeric"
                value={props.maxDevices}
                onChange={(event) => props.onMaxDevicesChange(event.target.value)}
                placeholder={t("Unlimited")}
              />
              <p className="text-[11px] text-muted-foreground">
                {t("0 or blank means unlimited. A positive value caps distinct devices in the last 24 hours.")}
              </p>
            </div>
          </div>

          <label className="flex cursor-pointer items-start gap-2.5 rounded-lg border border-border bg-muted/30 p-3 text-xs">
            <Checkbox
              id={`${props.idPrefix}-allow-paid`}
              checked={props.allowPaid}
              onCheckedChange={(checked) => props.onAllowPaidChange(Boolean(checked))}
              className="mt-0.5"
            />
            <span className="space-y-0.5">
              <span className="block font-medium text-foreground">
                {t("Allow paid & unclassified sources")}
              </span>
              <span className="block text-muted-foreground">
                {t("Keep enabled for personal self-use with your own paid/airport subscriptions. Disable if sharing publicly.")}
              </span>
            </span>
          </label>
        </div>
      ) : null}

      {props.error ? (
        <p
          role="alert"
          className="flex items-center gap-1.5 rounded-lg border border-destructive/40 bg-destructive/5 px-3 py-2 text-xs text-destructive"
        >
          <AlertTriangle className="size-4 shrink-0" />
          <span>{props.error}</span>
        </p>
      ) : null}
    </div>
  )
}
