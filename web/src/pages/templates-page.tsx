import { useCallback, useEffect, useMemo, useState, type FormEvent } from "react"
import {
  AlertTriangle,
  Check,
  Code2,
  Copy,
  Download,
  ExternalLink,
  Eye,
  FileCode2,
  GitCompareArrows,
  Globe2,
  Layers,
  Loader2,
  Plus,
  RefreshCw,
  Settings2,
  Shield,
  ShieldCheck,
  Star,
  Trash2,
  Zap,
} from "lucide-react"

import { CodeHighlightBlock, type CodeHighlightLanguage } from "@/components/code-highlight"
import { PolicyGroupStudio } from "@/components/policy-group-studio"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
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
import { PageHeader } from "@/components/ui/page-header"
import { Field } from "@/components/ui/field"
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
import { UpstreamDiffDialog } from "@/components/upstream-diff-dialog"
import {
  createDeliveryTemplate,
  deleteDeliveryTemplateById,
  listChains,
  listDeliveryTemplates,
  listNodes,
  listRouteRuleSets,
  listRouteRules,
  previewDeliveryTemplate,
  updateDeliveryTemplate,
  updateDeliveryTemplateById,
  type Chain,
  type DeliveryTemplate,
  type DeliveryTemplateInput,
  type PolicyGroupSpec,
  type ProxyNode,
  type RouteRule,
  type RouteRuleSet,
  type ShareFormat,
} from "@/lib/api"
import { readCacheStale } from "@/lib/api/cache"
import { withTimeout } from "@/lib/async"
import { BUILTIN_POLICY_GROUP_PRESETS } from "@/lib/policy-group-eval"
import { copyToClipboard } from "@/lib/clipboard"
import { useI18n } from "@/lib/i18n"
import { cn } from "@/lib/utils"

type PreviewFormat = Exclude<ShareFormat, "auto">

const PREVIEW_FORMATS: Array<{ id: PreviewFormat; label: string; ext: string }> = [
  { id: "clash", label: "Clash / Mihomo", ext: "yaml" },
  { id: "singbox", label: "sing-box", ext: "json" },
  { id: "surge", label: "Surge", ext: "conf" },
  { id: "v2ray", label: "V2Ray / Base64", ext: "txt" },
  { id: "links", label: "Plain links", ext: "txt" },
  { id: "stash", label: "Stash", ext: "yaml" },
  { id: "surfboard", label: "Surfboard", ext: "conf" },
  { id: "loon", label: "Loon", ext: "conf" },
  { id: "quantumultx", label: "Quantumult X", ext: "conf" },
  { id: "egern", label: "Egern", ext: "yaml" },
]

// Reuse the closest highlighter grammar for client dialects without their own.
const PREVIEW_LANGUAGE: Record<PreviewFormat, CodeHighlightLanguage> = {
  clash: "clash",
  stash: "clash",
  egern: "clash",
  singbox: "singbox",
  surge: "surge",
  surfboard: "surge",
  loon: "surge",
  quantumultx: "surge",
  v2ray: "v2ray",
  base64: "base64",
  links: "links",
}

const REGION_DEFS: Array<{ code: string; label: string; zhLabel: string }> = [
  { code: "HK", label: "Hong Kong", zhLabel: "香港" },
  { code: "TW", label: "Taiwan", zhLabel: "台湾" },
  { code: "JP", label: "Japan", zhLabel: "日本" },
  { code: "SG", label: "Singapore", zhLabel: "新加坡" },
  { code: "US", label: "United States", zhLabel: "美国" },
  { code: "KR", label: "South Korea", zhLabel: "韩国" },
  { code: "AU", label: "Australia", zhLabel: "澳大利亚" },
  { code: "UK", label: "United Kingdom", zhLabel: "英国" },
  { code: "DE", label: "Germany", zhLabel: "德国" },
  { code: "EU", label: "Europe", zhLabel: "欧洲其它" },
]

function emptyDraftTemplate(index: number): DeliveryTemplate {
  return {
    id: undefined,
    name: index <= 1 ? "默认通用模板" : `自定义模板 ${index}`,
    preset: "custom",
    proxyGroupName: "PROXY",
    enableAutoGroup: true,
    autoGroupName: "AUTO",
    urlTestUrl: "https://www.gstatic.com/generate_204",
    urlTestIntervalSec: 300,
    urlTestToleranceMs: 50,
    enableFallbackGroup: false,
    enableRegionGroups: true,
    antiDnsLeak: true,
    excludeRegex: "",
    includeRegex: "",
    includeSharedRoutingRules: true,
    defaultFinalAction: "proxy",
    dnsMode: "fake-ip",
    dnsNameservers: ["https://1.1.1.1/dns-query", "https://dns.google/dns-query"],
    policyGroups: BUILTIN_POLICY_GROUP_PRESETS,
    isDefault: false,
    builtin: false,
  }
}

function templateBaselinePayload(tpl: DeliveryTemplate, defaultId: string): DeliveryTemplateInput {
  return {
    name: (tpl.name || "默认通用模板").trim() || "默认通用模板",
    preset: "custom",
    proxyGroupName: (tpl.proxyGroupName || "PROXY").trim() || "PROXY",
    enableAutoGroup: tpl.enableAutoGroup,
    autoGroupName: (tpl.autoGroupName || "AUTO").trim() || "AUTO",
    urlTestUrl: (tpl.urlTestUrl || "https://www.gstatic.com/generate_204").trim() || "https://www.gstatic.com/generate_204",
    urlTestIntervalSec: Math.max(30, Number(tpl.urlTestIntervalSec) || 300),
    urlTestToleranceMs: Math.max(0, Number(tpl.urlTestToleranceMs ?? 50) || 0),
    enableFallbackGroup: tpl.enableFallbackGroup,
    enableRegionGroups: tpl.enableRegionGroups ?? true,
    antiDnsLeak: tpl.antiDnsLeak ?? true,
    excludeRegex: tpl.excludeRegex || "",
    includeRegex: tpl.includeRegex || "",
    includeSharedRoutingRules: tpl.includeSharedRoutingRules,
    defaultFinalAction: tpl.defaultFinalAction === "direct" ? "direct" : "proxy",
    dnsMode: tpl.dnsMode === "redir-host" ? "redir-host" : "fake-ip",
    dnsNameservers: (tpl.dnsNameservers ?? []).map((l) => l.trim()).filter(Boolean),
    policyGroups: tpl.policyGroups ?? [],
    isDefault: Boolean(tpl.isDefault),
    routeRuleSetId: (tpl.routeRuleSetId || defaultId) || undefined,
  }
}

export function TemplatesPage() {
  const { lang, t } = useI18n()
  // Paint the previous payload first, then revalidate, so returning to the page
  // never shows an empty template list while the load is in flight.
  const [templates, setTemplates] = useState<DeliveryTemplate[]>(
    () => readCacheStale<{ templates: DeliveryTemplate[] }>("/api/v1/delivery-templates")?.templates ?? [],
  )
  const [activeId, setActiveId] = useState<string | "new">("")
  const [isNewDraft, setIsNewDraft] = useState(false)
  const [rules, setRules] = useState<RouteRule[]>([])
  const [nodes, setNodes] = useState<ProxyNode[]>([])
  const [chains, setChains] = useState<Chain[]>([])
  const [loading, setLoading] = useState(
    () => readCacheStale<{ templates: DeliveryTemplate[] }>("/api/v1/delivery-templates") === undefined,
  )
  const [saving, setSaving] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [notice, setNotice] = useState<string | null>(null)
  const [confirmDelete, setConfirmDelete] = useState<ConfirmRequest | null>(null)
  const [confirmSwitch, setConfirmSwitch] = useState<ConfirmRequest | null>(null)
  const [savedPayloadJson, setSavedPayloadJson] = useState("")
  const [advancedOpen, setAdvancedOpen] = useState(false)

  // Editable form state
  const [name, setName] = useState("默认通用模板")
  const [isDefault, setIsDefault] = useState(true)
  const [proxyGroupName, setProxyGroupName] = useState("PROXY")
  const [enableAutoGroup, setEnableAutoGroup] = useState(true)
  const [autoGroupName, setAutoGroupName] = useState("AUTO")
  const [urlTestUrl, setUrlTestUrl] = useState("https://www.gstatic.com/generate_204")
  const [urlTestIntervalSec, setUrlTestIntervalSec] = useState("300")
  const [urlTestToleranceMs, setUrlTestToleranceMs] = useState("50")
  const [enableFallbackGroup, setEnableFallbackGroup] = useState(false)
  const [enableRegionGroups, setEnableRegionGroups] = useState(true)
  const [antiDnsLeak, setAntiDnsLeak] = useState(true)
  const [includeSharedRoutingRules, setIncludeSharedRoutingRules] = useState(true)
  const [excludeRegex, setExcludeRegex] = useState("")
  const [includeRegex, setIncludeRegex] = useState("")
  const [defaultFinalAction, setDefaultFinalAction] = useState<"proxy" | "direct">("proxy")
  const [dnsMode, setDnsMode] = useState<"fake-ip" | "redir-host">("fake-ip")
  const [dnsText, setDnsText] = useState(
    "https://1.1.1.1/dns-query\nhttps://dns.google/dns-query",
  )
  const [policyGroups, setPolicyGroups] = useState<PolicyGroupSpec[]>([])

  // Right preview state (Visual vs Code)
  const [previewTab, setPreviewTab] = useState<"visual" | "code">("visual")
  const [previewFormat, setPreviewFormat] = useState<PreviewFormat>("clash")
  const [previewText, setPreviewText] = useState("")
  const [previewLoading, setPreviewLoading] = useState(false)
  const [previewError, setPreviewError] = useState<string | null>(null)
  const [selectedStudioGroupId, setSelectedStudioGroupId] = useState<string | null>(null)
  const [copied, setCopied] = useState(false)
  const [ruleSets, setRuleSets] = useState<RouteRuleSet[]>([])
  const [routeRuleSetId, setRouteRuleSetId] = useState("")
  const [diffOpen, setDiffOpen] = useState(false)

  const activeTemplate = useMemo(
    () => (isNewDraft ? null : templates.find((item) => (item.id || "builtin") === activeId) ?? null),
    [activeId, isNewDraft, templates],
  )

  const defaultRuleSetId = useMemo(
    () => ruleSets.find((rs) => rs.isDefault)?.id ?? ruleSets[0]?.id ?? "",
    [ruleSets],
  )

  const syncForm = useCallback((tpl: DeliveryTemplate, defaultId: string) => {
    setName(tpl.name || "默认通用模板")
    setIsDefault(Boolean(tpl.isDefault))
    setProxyGroupName(tpl.proxyGroupName || "PROXY")
    setEnableAutoGroup(tpl.enableAutoGroup)
    setAutoGroupName(tpl.autoGroupName || "AUTO")
    setUrlTestUrl(tpl.urlTestUrl || "https://www.gstatic.com/generate_204")
    setUrlTestIntervalSec(String(tpl.urlTestIntervalSec || 300))
    setUrlTestToleranceMs(String(tpl.urlTestToleranceMs ?? 50))
    setEnableFallbackGroup(tpl.enableFallbackGroup)
    setEnableRegionGroups(tpl.enableRegionGroups ?? true)
    setAntiDnsLeak(tpl.antiDnsLeak ?? true)
    setIncludeSharedRoutingRules(tpl.includeSharedRoutingRules)
    setExcludeRegex(tpl.excludeRegex || "")
    setIncludeRegex(tpl.includeRegex || "")
    setDefaultFinalAction(tpl.defaultFinalAction === "direct" ? "direct" : "proxy")
    setDnsMode(tpl.dnsMode === "redir-host" ? "redir-host" : "fake-ip")
    setDnsText((tpl.dnsNameservers ?? []).join("\n"))
    setPolicyGroups(tpl.policyGroups ?? [])
    setRouteRuleSetId(tpl.routeRuleSetId || defaultId)
    setSavedPayloadJson(JSON.stringify(templateBaselinePayload(tpl, defaultId)))
  }, [])

  const buildPayload = useCallback(
    (overrides?: Partial<DeliveryTemplateInput>): DeliveryTemplateInput => ({
      name: name.trim() || "默认通用模板",
      preset: "custom",
      proxyGroupName: proxyGroupName.trim() || "PROXY",
      enableAutoGroup,
      autoGroupName: autoGroupName.trim() || "AUTO",
      urlTestUrl: urlTestUrl.trim() || "https://www.gstatic.com/generate_204",
      urlTestIntervalSec: Math.max(30, Number(urlTestIntervalSec) || 300),
      urlTestToleranceMs: Math.max(0, Number(urlTestToleranceMs) || 0),
      enableFallbackGroup,
      enableRegionGroups,
      antiDnsLeak,
      excludeRegex,
      includeRegex,
      includeSharedRoutingRules,
      defaultFinalAction,
      dnsMode,
      dnsNameservers: dnsText
        .split(/\r?\n/)
        .map((line) => line.trim())
        .filter(Boolean),
      policyGroups,
      isDefault,
      routeRuleSetId: routeRuleSetId || undefined,
      ...overrides,
    }),
    [
      antiDnsLeak,
      autoGroupName,
      defaultFinalAction,
      dnsMode,
      dnsText,
      enableAutoGroup,
      enableFallbackGroup,
      enableRegionGroups,
      excludeRegex,
      includeRegex,
      includeSharedRoutingRules,
      isDefault,
      name,
      policyGroups,
      proxyGroupName,
      routeRuleSetId,
      urlTestIntervalSec,
      urlTestToleranceMs,
      urlTestUrl,
    ],
  )

  const loadPreview = useCallback(
    async (format: PreviewFormat, overridePayload?: DeliveryTemplateInput) => {
      setPreviewLoading(true)
      setPreviewError(null)
      try {
        const text = await previewDeliveryTemplate({
          format,
          limit: 12,
          template: overridePayload,
        })
        setPreviewText(text)
      } catch (err) {
        setPreviewError(
          err instanceof Error ? err.message : t("Failed to render preview"),
        )
      } finally {
        setPreviewLoading(false)
      }
    },
    [t],
  )

  const loadAll = useCallback(
    async (selectId?: string) => {
      setLoading(true)
      setError(null)
      try {
        const [tplRes, ruleSetRes] = await Promise.all([
          withTimeout(
            listDeliveryTemplates(),
            10_000,
            t("Failed to load delivery template"),
          ),
          withTimeout(
            listRouteRuleSets(),
            10_000,
            t("Failed to load route rule sets"),
          ).catch(() => ({ ruleSets: [] as RouteRuleSet[] })),
        ])
        const list = tplRes.templates ?? []
        const rsList = ruleSetRes.ruleSets ?? []
        setTemplates(list)
        setRuleSets(rsList)
        const fallbackRuleSetId =
          rsList.find((rs) => rs.isDefault)?.id ?? rsList[0]?.id ?? ""
        const chosen =
          (selectId ? list.find((item) => item.id === selectId) : null) ??
          list.find((item) => item.isDefault) ??
          list[0]
        const chosenRuleSetId = chosen?.routeRuleSetId || fallbackRuleSetId
        if (chosen) {
          setIsNewDraft(false)
          setActiveId(chosen.id || "builtin")
          syncForm(chosen, fallbackRuleSetId)
          void loadPreview("clash", {
            name: chosen.name,
            preset: "custom",
            proxyGroupName: chosen.proxyGroupName,
            enableAutoGroup: chosen.enableAutoGroup,
            autoGroupName: chosen.autoGroupName,
            urlTestUrl: chosen.urlTestUrl,
            urlTestIntervalSec: chosen.urlTestIntervalSec,
            urlTestToleranceMs: chosen.urlTestToleranceMs,
            enableFallbackGroup: chosen.enableFallbackGroup,
            enableRegionGroups: chosen.enableRegionGroups,
            antiDnsLeak: chosen.antiDnsLeak,
            excludeRegex: chosen.excludeRegex ?? "",
            includeRegex: chosen.includeRegex ?? "",
            includeSharedRoutingRules: chosen.includeSharedRoutingRules,
            defaultFinalAction: chosen.defaultFinalAction,
            dnsMode: chosen.dnsMode,
            dnsNameservers: chosen.dnsNameservers,
            policyGroups: chosen.policyGroups ?? [],
            isDefault: chosen.isDefault,
            routeRuleSetId: chosenRuleSetId || undefined,
          })
        }
        // The template list is the page's primary data; render it immediately.
        setLoading(false)
        // Rules/nodes/chains only enrich the editor and preview. A slow or
        // stalled optional request must not keep the page behind a skeleton.
        void Promise.allSettled([
          withTimeout(
            listRouteRules(chosenRuleSetId || undefined),
            6_000,
            t("Failed to load route rules"),
          )
            .then((res) => setRules(res.rules ?? []))
            .catch(() => {}),
          withTimeout(listNodes({ limit: 300 }), 6_000, t("Failed to load nodes"))
            .then((res) => setNodes(res.nodes ?? []))
            .catch(() => {}),
          withTimeout(listChains(), 6_000, t("Failed to load chains"))
            .then((res) => setChains(res.chains ?? []))
            .catch(() => {}),
        ])
      } catch (err) {
        setError(
          err instanceof Error ? err.message : t("Failed to load delivery template"),
        )
        setLoading(false)
      }
    },
    [loadPreview, syncForm, t],
  )

  useEffect(() => {
    queueMicrotask(() => void loadAll())
  }, [loadAll])

  const dirty = useMemo(
    () => savedPayloadJson !== "" && JSON.stringify(buildPayload()) !== savedPayloadJson,
    [buildPayload, savedPayloadJson],
  )

  const enabledRules = useMemo(() => rules.filter((r) => r.enabled), [rules])

  const applySelectTemplate = (tpl: DeliveryTemplate) => {
    setIsNewDraft(false)
    setActiveId(tpl.id || "builtin")
    const nextRuleSetId = tpl.routeRuleSetId || defaultRuleSetId
    syncForm(tpl, defaultRuleSetId)
    setSelectedStudioGroupId(null)
    setNotice(null)
    setError(null)
    void withTimeout(
      listRouteRules(nextRuleSetId || undefined),
      6_000,
      t("Failed to load route rules"),
    )
      .then((res) => setRules(res.rules ?? []))
      .catch(() => {})
    void loadPreview(previewFormat, {
      name: tpl.name,
      preset: "custom",
      proxyGroupName: tpl.proxyGroupName,
      enableAutoGroup: tpl.enableAutoGroup,
      autoGroupName: tpl.autoGroupName,
      urlTestUrl: tpl.urlTestUrl,
      urlTestIntervalSec: tpl.urlTestIntervalSec,
      urlTestToleranceMs: tpl.urlTestToleranceMs,
      enableFallbackGroup: tpl.enableFallbackGroup,
      enableRegionGroups: tpl.enableRegionGroups,
      antiDnsLeak: tpl.antiDnsLeak,
      excludeRegex: tpl.excludeRegex ?? "",
      includeRegex: tpl.includeRegex ?? "",
      includeSharedRoutingRules: tpl.includeSharedRoutingRules,
      defaultFinalAction: tpl.defaultFinalAction,
      dnsMode: tpl.dnsMode,
      dnsNameservers: tpl.dnsNameservers,
      policyGroups: tpl.policyGroups ?? [],
      isDefault: tpl.isDefault,
      routeRuleSetId: nextRuleSetId || undefined,
    })
  }

  const applyStartNewTemplate = () => {
    const draft = emptyDraftTemplate(templates.length + 1)
    setIsNewDraft(true)
    setActiveId("new")
    syncForm(draft, defaultRuleSetId)
    setNotice(null)
    setError(null)
  }

  const withUnsavedCheck = (action: () => void) => {
    if (!dirty) {
      action()
      return
    }
    setConfirmSwitch({
      title: t("Discard unsaved changes?"),
      description: t("Switching templates will discard the current unsaved edits."),
      confirmLabel: t("Discard"),
      destructive: true,
      action,
    })
  }

  const handleSelectTemplate = (tpl: DeliveryTemplate) =>
    withUnsavedCheck(() => applySelectTemplate(tpl))

  const handleStartNewTemplate = () =>
    withUnsavedCheck(() => applyStartNewTemplate())

  const handleOrderChange = async (nextGroups: PolicyGroupSpec[]) => {
    setPolicyGroups(nextGroups)
    if (isNewDraft) return
    setSaving(true)
    setError(null)
    setNotice(null)
    try {
      const payload = buildPayload({ policyGroups: nextGroups })
      const saved = activeTemplate?.id
        ? await updateDeliveryTemplateById(activeTemplate.id, payload)
        : await updateDeliveryTemplate({ ...payload, isDefault: true })
      setNotice(t("Policy group order saved."))
      await loadAll(saved.id)
      await loadPreview(previewFormat, payload)
    } catch (err) {
      setError(
        err instanceof Error ? err.message : t("Failed to save delivery template"),
      )
    } finally {
      setSaving(false)
    }
  }

  const handleSave = async (event?: FormEvent) => {
    event?.preventDefault()
    setSaving(true)
    setError(null)
    setNotice(null)
    try {
      const payload = buildPayload()
      let saved: DeliveryTemplate
      if (isNewDraft) {
        saved = await createDeliveryTemplate(payload)
      } else if (activeTemplate?.id) {
        saved = await updateDeliveryTemplateById(activeTemplate.id, payload)
      } else {
        saved = await updateDeliveryTemplate({ ...payload, isDefault: true })
      }
      setNotice(
        isNewDraft
          ? t("New template created. You can now pick it when creating or editing subscriptions.")
          : t("Template saved. Subscriptions using this template will render the updated rules."),
      )
      await loadAll(saved.id)
      await loadPreview(previewFormat, payload)
    } catch (err) {
      setError(
        err instanceof Error ? err.message : t("Failed to save delivery template"),
      )
    } finally {
      setSaving(false)
    }
  }

  const handleSetDefault = async () => {
    if (!activeTemplate?.id) return
    setSaving(true)
    setError(null)
    try {
      const payload = buildPayload({ isDefault: true })
      const saved = await updateDeliveryTemplateById(activeTemplate.id, payload)
      setNotice(t("Set as default template."))
      await loadAll(saved.id)
    } catch (err) {
      setError(
        err instanceof Error ? err.message : t("Failed to save delivery template"),
      )
    } finally {
      setSaving(false)
    }
  }

  const handleDeleteTemplate = async (tplId?: string) => {
    const targetId = tplId || activeTemplate?.id
    if (!targetId) return
    setDeleting(true)
    setError(null)
    try {
      await deleteDeliveryTemplateById(targetId)
      setNotice(t("Template deleted."))
      await loadAll(targetId === activeTemplate?.id ? undefined : activeTemplate?.id)
    } catch (err) {
      setError(
        err instanceof Error ? err.message : t("Failed to delete delivery template"),
      )
    } finally {
      setDeleting(false)
    }
  }

  const handleDeleteActive = async () => handleDeleteTemplate(activeTemplate?.id)

  const handleRouteRuleSetChange = useCallback(
    (value: string) => {
      setRouteRuleSetId(value)
      void withTimeout(
        listRouteRules(value || undefined),
        6_000,
        t("Failed to load route rules"),
      )
        .then((res) => setRules(res.rules ?? []))
        .catch(() => {})
    },
    [t],
  )

  const handleCopyPreview = async () => {
    if (!previewText) return
    try {
      await copyToClipboard(previewText)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1800)
    } catch {
      // ignore clipboard errors
    }
  }

  const handleDownloadPreview = () => {
    if (!previewText) return
    const fmt = PREVIEW_FORMATS.find((item) => item.id === previewFormat)
    const ext = fmt?.ext ?? "txt"
    const blob = new Blob([previewText], { type: "text/plain;charset=utf-8" })
    const url = URL.createObjectURL(blob)
    const a = document.createElement("a")
    a.href = url
    a.download = `haomesh-${(name || "template").replace(/\s+/g, "-").toLowerCase()}-${previewFormat}.${ext}`
    document.body.appendChild(a)
    a.click()
    document.body.removeChild(a)
    URL.revokeObjectURL(url)
  }

  if (loading) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-12 w-full" />
        <div className="space-y-4">
          <Skeleton className="h-28 w-full" />
          <Skeleton className="h-[520px] w-full" />
        </div>
      </div>
    )
  }

  const canDeleteActive = Boolean(activeTemplate?.id && !isNewDraft)

  const requestDeleteActive = () => {
    setConfirmDelete({
      title: t("Delete template?"),
      description: t(
        'Subscriptions pointing to "{name}" will fall back to the default template.',
        { name: activeTemplate?.name ?? "" },
      ),
      confirmLabel: t("Delete"),
      destructive: true,
      action: handleDeleteActive,
    })
  }

  return (
    <div className="space-y-4">
      <PageHeader
        title={t("Templates")}
        description={t(
          "Build reusable config skeletons (policy groups, shared routing rules, DNS). Nodes, filtering, deduplication, and chains are bound per subscription.",
        )}
        actions={
          <>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => void loadAll(activeTemplate?.id)}
            >
              <RefreshCw className="size-3.5" aria-hidden="true" />
              {t("Refresh")}
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => setDiffOpen(true)}
            >
              <GitCompareArrows className="size-3.5" aria-hidden="true" />
              {t("Compare & import config")}
            </Button>
            <Button type="button" size="sm" onClick={handleStartNewTemplate}>
              <Plus className="size-4" aria-hidden="true" />
              {t("New template")}
            </Button>
            {canDeleteActive ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={deleting}
                className="border-destructive/50 text-destructive hover:bg-destructive/10 hover:text-destructive"
                onClick={requestDeleteActive}
              >
                <Trash2 className="size-3.5" aria-hidden="true" />
                {t("Delete")}
              </Button>
            ) : null}
          </>
        }
      />

      {/* Saved template switcher */}
      <div className="space-y-2.5 border-b border-border/70 pb-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="inline-flex items-center gap-1.5 text-xs font-medium text-muted-foreground">
            <FileCode2 className="size-3.5 text-primary" aria-hidden="true" />
            {t("Saved templates")} ({templates.length})
          </span>
          <span className="text-[11px] text-muted-foreground">
            {t("One template shared across Clash / Mihomo, sing-box, Surge, Loon, Quantumult X, Egern and more.")}
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          {templates.map((tpl) => {
            const key = tpl.id || "builtin"
            const selected = !isNewDraft && activeId === key
            return (
              <div
                key={key}
                className={cn(
                  "inline-flex items-center gap-1 rounded-md border px-2.5 py-1 text-xs font-medium t-color",
                  selected
                    ? "border-line-strong bg-hover text-fg"
                    : "border-border bg-background text-foreground hover:bg-muted/60",
                )}
              >
                <button
                  type="button"
                  onClick={() => handleSelectTemplate(tpl)}
                  className="inline-flex items-center gap-1.5 text-left"
                >
                  {tpl.isDefault ? (
                    <Star className="size-3 fill-status-warning text-status-warning" aria-hidden="true" />
                  ) : null}
                  <span>{tpl.name}</span>
                  {tpl.isDefault ? (
                    <Badge variant="outline" className="badge-info px-1 py-0 text-[10px]">
                      {t("Default")}
                    </Badge>
                  ) : null}
                  {tpl.builtin ? (
                    <Badge variant="outline" className="px-1 py-0 text-[10px]">
                      {t("Unsaved default")}
                    </Badge>
                  ) : null}
                </button>
                {tpl.id ? (
                  <button
                    type="button"
                    disabled={deleting}
                    aria-label={t("Delete template")}
                    title={t("Delete template")}
                    onClick={(event) => {
                      event.stopPropagation()
                      setConfirmDelete({
                        title: t("Delete template?"),
                        description: t(
                          'Subscriptions pointing to "{name}" will fall back to the default template.',
                          { name: tpl.name },
                        ),
                        confirmLabel: t("Delete"),
                        destructive: true,
                        action: () => handleDeleteTemplate(tpl.id),
                      })
                    }}
                    className="ml-0.5 rounded p-0.5 text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                  >
                    <Trash2 className="size-3" aria-hidden="true" />
                  </button>
                ) : null}
              </div>
            )
          })}
          {isNewDraft ? (
            <span className="inline-flex items-center gap-1.5 rounded-md border border-hairline bg-inset px-3 py-1 text-xs font-medium text-fg">
              <Plus className="size-3" aria-hidden="true" />
              {name.trim() || t("New template draft")}
            </span>
          ) : null}
        </div>
      </div>

      {error ? (
        <div
          role="alert"
          className="flex items-center gap-2 rounded-lg border border-destructive/40 bg-destructive/5 px-4 py-3 text-sm text-destructive"
        >
          <AlertTriangle className="size-4 shrink-0" />
          <span>{error}</span>
        </div>
      ) : null}
      {notice ? (
        <div
          role="status"
          className="flex items-center gap-2 rounded-lg border border-status-success/40 bg-status-success/5 px-4 py-3 text-sm text-status-success"
        >
          <Check className="size-4 shrink-0" />
          <span>{notice}</span>
        </div>
      ) : null}

      {/* Vertical Visual Template Builder: Compact 1-bar controls above, Preview & Policy Groups hero below */}
      <div className="space-y-4">
        {/* TOP PANE: Compact Essential Control Strip */}
        <form onSubmit={handleSave}>
          <Card className="overflow-hidden border-hairline">
            <div className="space-y-3 p-4">
              <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-12 xl:items-end">
                <div className="xl:col-span-3">
                  <Field label={t("Template name")} htmlFor="tpl-name">
                    <Input
                      id="tpl-name"
                      value={name}
                      onChange={(e) => setName(e.target.value)}
                      placeholder={t("e.g. Daily Office / Mobile Lightweight")}
                      className="h-8.5 text-xs"
                    />
                  </Field>
                </div>

                {ruleSets.length > 0 ? (
                  <div className="xl:col-span-3">
                    <Field label={t("Route rule set")} htmlFor="tpl-route-rule-set">
                      <Select value={routeRuleSetId} onValueChange={handleRouteRuleSetChange}>
                        <SelectTrigger id="tpl-route-rule-set" className="h-8.5 text-xs">
                          <SelectValue placeholder={t("Select a route rule set")} />
                        </SelectTrigger>
                        <SelectContent>
                          {ruleSets.map((rs) => (
                            <SelectItem key={rs.id} value={rs.id}>
                              <span className="flex items-center gap-2">
                                <span>{rs.name}</span>
                                <span className="font-mono text-[10px] text-muted-foreground">
                                  {t("{count} rules", { count: rs.ruleCount })}
                                </span>
                              </span>
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </Field>
                  </div>
                ) : null}

                <div className="xl:col-span-3">
                  <Field label={t("Unmatched traffic (FINAL)")} htmlFor="tpl-final">
                    <Select
                      value={defaultFinalAction}
                      onValueChange={(val) =>
                        setDefaultFinalAction(val === "direct" ? "direct" : "proxy")
                      }
                    >
                      <SelectTrigger id="tpl-final" className="h-8.5 text-xs">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="proxy">
                          {t("Route via primary group")} ({proxyGroupName || "PROXY"})
                        </SelectItem>
                        <SelectItem value="direct">{t("Direct connection")}</SelectItem>
                      </SelectContent>
                    </Select>
                  </Field>
                </div>

                <div className="flex flex-wrap items-center justify-end gap-1.5 xl:col-span-3">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => setAdvancedOpen(true)}
                  >
                    <Settings2 className="size-3.5" aria-hidden="true" />
                    高级内核与 DNS
                  </Button>
                  {!isNewDraft && activeTemplate?.id && !activeTemplate.isDefault ? (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={saving}
                      onClick={() => void handleSetDefault()}
                    >
                      <Star className="size-3.5" aria-hidden="true" />
                      {t("Set as default")}
                    </Button>
                  ) : null}
                  {canDeleteActive ? (
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      disabled={deleting}
                      aria-label={t("Delete template")}
                      title={t("Delete template")}
                      className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                      onClick={requestDeleteActive}
                    >
                      <Trash2 className="size-3.5" aria-hidden="true" />
                    </Button>
                  ) : null}
                  <Button type="submit" size="sm" disabled={saving}>
                    {saving ? <Loader2 className="size-4 animate-spin" /> : null}
                    {isNewDraft ? t("Create template") : t("Save template")}
                  </Button>
                </div>
              </div>

              <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border/60 pt-2.5">
                <div className="flex flex-wrap items-center gap-3">
                  <label className="flex cursor-pointer items-center gap-2 text-xs font-medium">
                    <Checkbox
                      checked={enableRegionGroups}
                      onCheckedChange={(v) => setEnableRegionGroups(Boolean(v))}
                    />
                    <Globe2 className="size-3.5 text-status-success" />
                    <span>按地区自动生成测速分组（仅生成有节点的国家）</span>
                  </label>
                  <div className="flex flex-wrap gap-1">
                    {REGION_DEFS.map((r) => (
                      <Badge
                        key={r.code}
                        variant="outline"
                        className={cn(
                          "px-1.5 py-0 text-[10px]",
                          enableRegionGroups ? "badge-success" : "opacity-45",
                        )}
                      >
                        {r.code} {lang === "zh" ? r.zhLabel : r.label}
                      </Badge>
                    ))}
                  </div>
                </div>
                <label className="flex cursor-pointer items-center gap-2 text-xs font-medium text-muted-foreground">
                  <Checkbox
                    checked={isDefault}
                    onCheckedChange={(v) => setIsDefault(Boolean(v))}
                  />
                  <span>{t("Use as default template for new subscriptions")}</span>
                </label>
              </div>
            </div>
          </Card>
        </form>

        {/* BOTTOM PANE: Visual Policy Group Preview vs Live Client Code */}
        <Card className="flex flex-col overflow-hidden border-hairline">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border px-4 py-3">
            <div className="flex items-center gap-2">
              <Eye className="size-4 text-primary" aria-hidden="true" />
              <span className="text-sm font-semibold text-foreground">
                {t("Template preview")}
              </span>
            </div>
            <div className="inline-flex items-center rounded-lg border border-border bg-muted/50 p-0.5 text-xs">
              <button
                type="button"
                onClick={() => setPreviewTab("visual")}
                className={cn(
                  "inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 font-medium transition-colors",
                  previewTab === "visual"
                    ? "bg-surface text-fg shadow-[var(--shadow-sm)]"
                    : "text-muted-foreground hover:text-foreground",
                )}
              >
                <Layers className="size-3.5" />
                {t("Visual")}
              </button>
              <button
                type="button"
                onClick={() => {
                  setPreviewTab("code")
                  void loadPreview(previewFormat, buildPayload())
                }}
                className={cn(
                  "inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 font-medium transition-colors",
                  previewTab === "code"
                    ? "bg-surface text-fg shadow-[var(--shadow-sm)]"
                    : "text-muted-foreground hover:text-foreground",
                )}
              >
                <Code2 className="size-3.5" />
                {t("Code")}
              </button>
            </div>
          </div>

          {previewTab === "visual" ? (
            <div className="flex flex-1 flex-col space-y-3.5 p-4">
              {/* Compact hairline summary strip */}
              <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/70 pb-2.5 text-xs">
                <div className="flex flex-wrap items-center gap-3 text-muted-foreground">
                  <span>
                    {t("Main group:")} <strong className="font-mono text-foreground">{proxyGroupName || "PROXY"}</strong>
                  </span>
                  {enableAutoGroup ? (
                    <span>
                      {t("Auto test:")} <strong className="font-mono text-foreground">{autoGroupName || "AUTO"}</strong>
                    </span>
                  ) : null}
                  <span>
                    {t("Region groups:")} <strong className="font-mono text-foreground">{enableRegionGroups ? REGION_DEFS.length : 0}</strong>
                  </span>
                  <span>
                    {t("Policy groups:")} <strong className="font-mono text-primary">{policyGroups.length}</strong>
                  </span>
                  <span>
                    {t("Shared rules:")} <strong className="font-mono text-foreground">{includeSharedRoutingRules ? enabledRules.length : 0}</strong>
                  </span>
                </div>
                {antiDnsLeak ? (
                  <Badge variant="outline" className="badge-success text-[11px]">
                    <ShieldCheck className="size-3" />
                    {t("Anti-DNS-Leak")}
                  </Badge>
                ) : null}
              </div>

              {/* Interactive Policy Group & 5-Mode Exit Selector Studio */}
              <div className="flex-1">
                <PolicyGroupStudio
                  groups={policyGroups}
                  onChange={setPolicyGroups}
                  onOrderChange={(next) => void handleOrderChange(next)}
                  nodes={nodes}
                  chains={chains}
                  selectedGroupId={selectedStudioGroupId}
                  onSelectGroupId={setSelectedStudioGroupId}
                  dirty={dirty}
                  saving={saving}
                  onSave={() => void handleSave()}
                />
              </div>

              <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border/60 pt-2 text-[11px] text-muted-foreground">
                <span>{t("After changing policy groups or node selection, click Save template on the left. Switch to Config code to preview the compiled output for each client format.")}</span>
                <a href="#routing" className="inline-flex items-center gap-1 text-primary hover:underline">
                  {t("Manage routing rule bindings")}
                  <ExternalLink className="size-3" />
                </a>
              </div>
            </div>
          ) : (
            <div className="flex flex-1 flex-col space-y-3 p-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-1.5">
                  {PREVIEW_FORMATS.map((fmt) => (
                    <Button
                      key={fmt.id}
                      type="button"
                      size="xs"
                      variant={previewFormat === fmt.id ? "default" : "outline"}
                      onClick={() => {
                        setPreviewFormat(fmt.id)
                        void loadPreview(fmt.id, buildPayload())
                      }}
                    >
                      {t(fmt.label)}
                    </Button>
                  ))}
                </div>
                <div className="flex items-center gap-1.5">
                  <Button
                    type="button"
                    size="xs"
                    variant="outline"
                    onClick={() => void handleCopyPreview()}
                    disabled={!previewText}
                  >
                    {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                    {copied ? t("Copied") : t("Copy")}
                  </Button>
                  <Button
                    type="button"
                    size="xs"
                    variant="outline"
                    onClick={handleDownloadPreview}
                    disabled={!previewText}
                  >
                    <Download className="size-3.5" />
                    {t("Download config")}
                  </Button>
                </div>
              </div>

              {previewError ? (
                <div className="rounded-lg border border-destructive/40 bg-destructive/5 p-3 text-xs text-destructive">
                  {previewError}
                </div>
              ) : null}

              <div className="relative min-h-[420px] flex-1">
                {previewLoading ? (
                  <div className="flex h-[420px] items-center justify-center rounded-lg border border-border bg-muted/30">
                    <Loader2 className="size-5 animate-spin text-muted-foreground" />
                  </div>
                ) : (
                  <CodeHighlightBlock
                    code={previewText}
                    language={PREVIEW_LANGUAGE[previewFormat]}
                    emptyText={t("Click Save or switch client format to preview rendered config.")}
                  />
                )}
              </div>
            </div>
          )}

          {/* Bottom preview action bar */}
          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border bg-muted/15 px-4 py-3">
            <span className="text-xs text-muted-foreground">
              {t("One template shared across Clash / Mihomo, sing-box, Surge, Loon, Quantumult X, Egern and more.")}
            </span>
            <div className="flex items-center gap-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={handleDownloadPreview}
                disabled={!previewText}
              >
                <Download className="size-3.5" />
                {t("Download config")}
              </Button>
              <Button asChild size="sm">
                <a href="#shares?new=1">
                  {t("Create subscription with template")}
                  <ExternalLink className="size-3.5" />
                </a>
              </Button>
            </div>
          </div>
        </Card>
      </div>

      <Dialog open={advancedOpen} onOpenChange={setAdvancedOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>高级内核与 DNS 参数</DialogTitle>
            <DialogDescription>
              默认值已按主流 Clash / sing-box / Surge 防泄露规范预填；仅需调优测速与 DNS 细节时再调整。
            </DialogDescription>
          </DialogHeader>

          <div className="max-h-[60vh] space-y-4 overflow-y-auto pr-1 text-xs">
            <div className="grid gap-3 sm:grid-cols-2">
              <Field label={t("Primary proxy group")} htmlFor="adv-proxy-group">
                <Input
                  id="adv-proxy-group"
                  value={proxyGroupName}
                  onChange={(e) => setProxyGroupName(e.target.value)}
                  placeholder="PROXY"
                />
              </Field>
              <Field label={t("DNS mode")} htmlFor="adv-dns-mode">
                <Select
                  value={dnsMode}
                  onValueChange={(val) =>
                    setDnsMode(val === "redir-host" ? "redir-host" : "fake-ip")
                  }
                >
                  <SelectTrigger id="adv-dns-mode">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="fake-ip">fake-ip ({t("Recommended")})</SelectItem>
                    <SelectItem value="redir-host">redir-host</SelectItem>
                  </SelectContent>
                </Select>
              </Field>
            </div>

            <div className="space-y-2 rounded-lg border border-border/70 bg-muted/15 p-3">
              <label className="flex cursor-pointer items-center gap-2.5 font-medium">
                <Checkbox
                  checked={enableAutoGroup}
                  onCheckedChange={(v) => setEnableAutoGroup(Boolean(v))}
                />
                <Zap className="size-3.5 text-status-warning" />
                <span>{t("Auto speed-test group (url-test)")}</span>
              </label>
              {enableAutoGroup ? (
                <div className="grid gap-2.5 pt-1 sm:grid-cols-3">
                  <Field label={t("Group name")} htmlFor="adv-auto-name">
                    <Input
                      id="adv-auto-name"
                      value={autoGroupName}
                      onChange={(e) => setAutoGroupName(e.target.value)}
                    />
                  </Field>
                  <Field label={t("Interval (sec)")} htmlFor="adv-interval">
                    <Input
                      id="adv-interval"
                      type="number"
                      min={30}
                      max={86400}
                      value={urlTestIntervalSec}
                      onChange={(e) => setUrlTestIntervalSec(e.target.value)}
                    />
                  </Field>
                  <Field label={t("Tolerance (ms)")} htmlFor="adv-tolerance">
                    <Input
                      id="adv-tolerance"
                      type="number"
                      min={0}
                      max={5000}
                      value={urlTestToleranceMs}
                      onChange={(e) => setUrlTestToleranceMs(e.target.value)}
                    />
                  </Field>
                </div>
              ) : null}
            </div>

            <Field label={t("Speed-test URL")} htmlFor="adv-urltest">
              <Input
                id="adv-urltest"
                value={urlTestUrl}
                onChange={(e) => setUrlTestUrl(e.target.value)}
                className="font-mono text-xs"
              />
            </Field>

            <div className="space-y-2 rounded-lg border border-border/70 bg-muted/15 p-3">
              <label className="flex cursor-pointer items-center gap-2.5 font-medium">
                <Checkbox
                  checked={enableFallbackGroup}
                  onCheckedChange={(v) => setEnableFallbackGroup(Boolean(v))}
                />
                <Shield className="size-3.5 text-primary" />
                <span>{t("Generate auto-failover group (FALLBACK)")}</span>
              </label>
              <label className="flex cursor-pointer items-center gap-2.5 font-medium">
                <Checkbox
                  checked={includeSharedRoutingRules}
                  onCheckedChange={(v) => setIncludeSharedRoutingRules(Boolean(v))}
                />
                <span>{t("Compile shared routing rules into this template")}</span>
              </label>
              <label className="flex cursor-pointer items-center gap-2.5 font-medium">
                <Checkbox
                  checked={antiDnsLeak}
                  onCheckedChange={(v) => setAntiDnsLeak(Boolean(v))}
                />
                <ShieldCheck className="size-3.5 text-status-success" />
                <span>{t("Enable Anti-DNS-Leak protection")}</span>
              </label>
            </div>

            <Field label={t("Upstream DNS servers (one per line)")} htmlFor="adv-dns-list">
              <Textarea
                id="adv-dns-list"
                rows={3}
                value={dnsText}
                onChange={(e) => setDnsText(e.target.value)}
                className="font-mono text-xs"
              />
            </Field>
          </div>

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setAdvancedOpen(false)}>
              {t("Done")}
            </Button>
            <Button
              type="button"
              disabled={saving}
              onClick={() => {
                setAdvancedOpen(false)
                void handleSave()
              }}
            >
              {saving ? <Loader2 className="size-4 animate-spin" /> : null}
              保存模板
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <UpstreamDiffDialog
        open={diffOpen}
        onOpenChange={setDiffOpen}
        domain="templates"
        templateId={activeTemplate?.id}
        title={t("Compare & import template config")}
        description={t(
          "Compare against built-in defaults, a custom URL, or pasted Clash / sing-box / Surge config text, then apply selected policy groups.",
        )}
        onApplied={() => {
          void loadAll(activeTemplate?.id)
        }}
      />
      <ConfirmDialog
        request={confirmDelete}
        onOpenChange={(open) => {
          if (!open) setConfirmDelete(null)
        }}
      />
      <ConfirmDialog
        request={confirmSwitch}
        onOpenChange={(open) => {
          if (!open) setConfirmSwitch(null)
        }}
      />
    </div>
  )
}
