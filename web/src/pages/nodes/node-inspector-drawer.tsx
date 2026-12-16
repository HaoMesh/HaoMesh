import { useCallback, useEffect, useId, useMemo, useRef, useState, type ReactNode } from "react"
import {
  AlertTriangle,
  ArrowUpRight,
  Cable,
  Check,
  ChevronLeft,
  ChevronRight,
  Copy,
  Download,
  Gauge,
  Globe2,
  History,
  Loader2,
  Pencil,
  Power,
  Radar,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  Tag,
  X,
} from "lucide-react"

import { LatencySparklineCard } from "@/components/latency-sparkline"
import { NodeReputationCard } from "@/components/node-reputation-card"
import { TierBadge, TrustBadge, VisibilityBadge } from "@/components/node-badges"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog"
import { IconTooltip } from "@/components/ui/icon-tooltip"
import { InspectionStatusBadge } from "@/components/ui/inspection-status-badge"
import { Progress } from "@/components/ui/progress"
import { Skeleton } from "@/components/ui/skeleton"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import {
  checkNodeUnlockTargets,
  createInspectionJob,
  getInspectionJob,
  listDetectionTargets,
  listNodeInspectionRuns,
  listNodeInspections,
  listNodeProbes,
  type DetectionTargetConfig,
  type Inspection,
  type InspectionCheckId,
  type InspectionCheckResult,
  type InspectionCheckStatus,
  type InspectionData,
  type NodeMux,
  type NodeSourceRef,
  type ProbeResult,
  type ProxyNode,
  type TagOrigin,
} from "@/lib/api"
import { copyToClipboard } from "@/lib/clipboard"
import { t, useI18n } from "@/lib/i18n"
import { ALL_INSPECTION_CHECK_IDS, INSPECTION_CHECKS } from "@/lib/inspection-checks"
import {
  countryLabel,
  formatDate,
  formatLatency,
  formatRelativeTime,
  formatSpeed,
  sourceCategoryLabel,
  sourceKindLabel,
  tagOriginLabel,
  visibleTags,
} from "@/lib/node-format"
import { formatTagLabel, isInternalSystemTag } from "@/lib/tag-labels"
import { buildHash } from "@/lib/use-url-state"
import { cn } from "@/lib/utils"
import {
  ROLE_LANDING_TAG,
  ROLE_RELAY_TAG,
  hasNodeTag,
  hasPromotedMainstreamTag,
  isFreeOrWildNode,
  nodeSourceLabel,
} from "./node-query-helpers"

const INSPECTION_GROUPS: ReadonlyArray<{
  title: string
  ids: InspectionCheckId[]
}> = [
  { title: "IP properties", ids: ["ip_properties"] },
  { title: "Geolocation", ids: ["geolocation", "multi_geo"] },
  { title: "Local network", ids: ["local_network"] },
  { title: "Connectivity", ids: ["connectivity"] },
  { title: "AI unlock matrix", ids: ["ai_unlock"] },
  { title: "WebRTC / DNS leak", ids: ["webrtc_leak", "dns_leak"] },
  { title: "Cloudflare / CDN", ids: ["cloudflare", "cdn_hit"] },
]

const BROWSER_ONLY_HINT = "Leak checks need browser-side RTCPeerConnection / DNS observation; the server cannot detect a real leak through a proxy. Re-test in a local browser."

function isBrowserOnlyCheck(id: InspectionCheckId) {
  return id === "webrtc_leak" || id === "dns_leak"
}

type InspectionDataRow = Record<string, unknown>

function isDataRow(value: unknown): value is InspectionDataRow {
  return typeof value === "object" && value !== null && !Array.isArray(value)
}

function stringifyValue(value: unknown): string {
  if (value === null || value === undefined) return "—"
  if (typeof value === "boolean") return value ? t("Yes") : t("No")
  if (typeof value === "number") return String(value)
  if (typeof value === "string") return value || "—"
  if (Array.isArray(value)) return value.map(stringifyValue).join(", ") || "—"
  if (isDataRow(value)) {
    const parts = Object.entries(value).map(([key, child]) => `${key}: ${stringifyValue(child)}`)
    return parts.join(" · ") || "—"
  }
  return String(value)
}

const INSPECTION_FIELD_LABELS: Partial<Record<InspectionCheckId, Record<string, string>>> = {
  ip_properties: {
    ip: "Exit IP",
    ipVersion: "IP version",
    hostname: "Hostname",
    asn: "ASN",
    asOrg: "AS organization",
    isp: "ISP",
    org: "Organization",
    domain: "Domain",
    country: "Country",
    countryName: "Country name",
    region: "Region",
    city: "City",
    postalCode: "Postal code",
    continent: "Continent",
    timezone: "Timezone",
    lat: "Latitude",
    lon: "Longitude",
    type: "IP type",
    fraudScore: "Fraud score",
    isResidential: "Residential",
    isBroadcast: "Broadcast IP",
    native: "Native IP",
    threat: "Threat",
    proxy: "Proxy",
    vpn: "VPN",
    tor: "Tor",
    hosting: "Hosting",
    relay: "Relay",
    mobile: "Mobile",
    sources: "Providers",
  },
  geolocation: {
    ip: "Exit IP",
    country: "Country",
    countryName: "Country name",
    region: "Region",
    regionCode: "Region code",
    city: "City",
    postalCode: "Postal code",
    lat: "Latitude",
    lon: "Longitude",
    tz: "Timezone",
    timezone: "Timezone",
    continent: "Continent",
    continentCode: "Continent code",
    sources: "Providers",
  },
  multi_geo: {
    perProvider: "Providers",
    countries: "Countries",
    agreement: "Agreement",
    mismatch: "Mismatch",
  },
  local_network: {
    visibleIp: "Visible IP",
    ipVersion: "IP version",
    protocol: "Protocol",
    tls: "TLS",
    warp: "WARP",
    cfNode: "Cloudflare colo",
    cfLoc: "Cloudflare country",
    http: "HTTP",
    sni: "SNI",
  },
  connectivity: {
    perTarget: "Targets",
    reachable: "Reachable",
    total: "Total",
  },
  ai_unlock: {
    granted: "Granted",
    total: "Total",
  },
  cloudflare: {
    viaCf: "Via Cloudflare",
    cfRayRegion: "CF-Ray region",
    cacheStatus: "Cache status",
    server: "Server",
    detail: "Detail",
  },
  cdn_hit: {
    cdn: "CDN",
    cacheStatus: "Cache status",
    pop: "Point of presence",
    viaCf: "Via Cloudflare",
  },
}

const BOOLEAN_FIELD_TEXT: Record<string, { yes: string; no: string }> = {
  threat: { yes: "Flagged", no: "Not flagged" },
  proxy: { yes: "Proxy", no: "Not a proxy" },
  isResidential: { yes: "Residential", no: "Non-residential" },
  isBroadcast: { yes: "Broadcast", no: "Not broadcast" },
  native: { yes: "Native", no: "Broadcast" },
  vpn: { yes: "VPN", no: "No VPN" },
  tor: { yes: "Tor", no: "Not Tor" },
  hosting: { yes: "Hosting", no: "Not hosting" },
  relay: { yes: "Relay", no: "No relay" },
  mobile: { yes: "Mobile", no: "Not mobile" },
  leaked: { yes: "Leak detected", no: "No leak detected" },
  agreement: { yes: "Yes", no: "No" },
  viaCf: { yes: "Yes", no: "No" },
}

function inspectionFieldLabel(checkId: InspectionCheckId, key: string) {
  const label = INSPECTION_FIELD_LABELS[checkId]?.[key]
  return label ? t(label) : key
}

function isTwoLetterCode(value: string) {
  return /^[A-Za-z]{2}$/.test(value.trim())
}

function formatInspectionValue(checkId: InspectionCheckId, key: string, value: unknown): string {
  const booleanText = BOOLEAN_FIELD_TEXT[key]
  if (value === null || value === undefined || value === "") {
    return booleanText ? t("Unknown") : "—"
  }
  if (typeof value === "boolean") {
    if (booleanText) return value ? t(booleanText.yes) : t(booleanText.no)
    return value ? t("Yes") : t("No")
  }
  if (typeof value === "number") {
    if (key === "latencyMs" || key === "durationMs") return formatLatency(value)
    if (key === "throughputBps") return formatSpeed(value)
    if (key === "lat" || key === "lon") return `${value}°`
    if (key === "asn") return `AS${value}`
    return String(value)
  }
  if (typeof value === "string") {
    const trimmed = value.trim()
    if (
      ((key === "country" && (checkId === "geolocation" || checkId === "multi_geo")) ||
        key === "exitCountry") &&
      isTwoLetterCode(trimmed)
    ) {
      return countryLabel(trimmed)
    }
    return value
  }
  if (Array.isArray(value)) {
    if (value.length === 0) return "—"
    return value
      .map((item) =>
        typeof item === "string" &&
        checkId === "multi_geo" &&
        (key === "mismatch" || key === "countries") &&
        isTwoLetterCode(item)
          ? countryLabel(item)
          : stringifyValue(item),
      )
      .join(", ")
  }
  return stringifyValue(value)
}

function normalizeInspectionStatus(value: unknown): InspectionCheckStatus {
  return value === "ok" || value === "blocked" || value === "error" ? value : "unknown"
}

function aiUnlockRows(data: InspectionData): InspectionDataRow[] {
  if (!isDataRow(data)) return []
  const source = data.perProvider ?? data.providers
  if (Array.isArray(source)) return source.filter(isDataRow)
  if (isDataRow(source)) {
    return Object.entries(source).map(([name, value]) =>
      isDataRow(value) ? { ...value, name } : { name, status: stringifyValue(value) },
    )
  }
  return []
}

function AiUnlockMatrix({ data }: { data: InspectionData }) {
  const rows = aiUnlockRows(data)
  if (!rows.length) return null
  return (
    <div className="mt-2 overflow-x-auto">
      <table className="w-full min-w-[420px] border-collapse text-left text-xs" aria-label={t("AI unlock matrix")}>
        <thead>
          <tr className="border-b text-muted-foreground">
            <th scope="col" className="py-1 pr-3 font-medium">{t("Provider")}</th>
            <th scope="col" className="py-1 pr-3 font-medium">{t("Status")}</th>
            <th scope="col" className="py-1 pr-3 font-medium">{t("Supported regions")}</th>
            <th scope="col" className="py-1 pr-3 font-medium">{t("Region source / updated")}</th>
            <th scope="col" className="py-1 font-medium">{t("Notes")}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((row, index) => {
            const name = String(row.name ?? row.provider ?? row.id ?? t("Provider {index}", { index: index + 1 }))
            const status = String(row.status ?? row.access ?? "unknown")
            const statusKey: InspectionCheckStatus =
              status === "ok" || status === "granted"
                ? "ok"
                : status === "blocked"
                  ? "blocked"
                  : status === "error"
                    ? "error"
                    : "unknown"
            return (
              <tr key={`${name}-${index}`} className="border-b last:border-b-0">
                <td className="py-1.5 pr-3 font-medium">{name}</td>
                <td className="py-1.5 pr-3"><InspectionStatusBadge status={statusKey} /></td>
                <td className="py-1.5 pr-3">{stringifyValue(row.regions ?? row.supportedRegions ?? row.supported_regions)}</td>
                <td className="py-1.5 pr-3 text-muted-foreground">
                  {stringifyValue(row.regionSource ?? row.region_source)}
                  {row.regionUpdatedAt || row.region_updated_at
                    ? ` · ${stringifyValue(row.regionUpdatedAt ?? row.region_updated_at)}`
                    : ""}
                </td>
                <td className="py-1.5 text-muted-foreground">{stringifyValue(row.evidence ?? row.reason)}</td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

function InspectionRunBadge({ status }: { status: Inspection["status"] }) {
  const meta =
    status === "completed"
      ? { label: "Completed", className: "badge-success" }
      : status === "failed"
        ? { label: "Failed", className: "badge-danger" }
        : status === "running"
          ? { label: "Running", className: "badge-info" }
          : { label: "Pending", className: "badge-info" }
  return (
    <Badge variant="outline" className={meta.className}>
      {status === "running" ? <Loader2 className="animate-spin" aria-hidden="true" /> : null}
      {t(meta.label)}
    </Badge>
  )
}

function inspectionStatusNote(inspection: Inspection): string {
  if (inspection.status === "pending" || inspection.status === "running") {
    return inspection.completedAt
      ? t("Checking now; showing the previous result ({date}).", {
          date: formatDate(inspection.completedAt),
        })
      : t("Checking now; no previous result yet.")
  }
  if (inspection.status === "failed") {
    return inspection.completedAt
      ? t("Last check failed; showing the result from {date}.", {
          date: formatDate(inspection.completedAt),
        })
      : t("Last check failed before producing results.")
  }
  return ""
}

function InspectionEvidence({ evidence }: { evidence?: string }) {
  const [open, setOpen] = useState(false)
  const id = useId()
  if (!evidence?.trim()) return null
  return (
    <div className="mt-2">
      <Button
        variant="ghost"
        size="xs"
        className="min-h-11 max-md:min-h-11"
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpen((current) => !current)}
      >
        <ChevronRight className={cn("size-3.5 transition-transform", open && "rotate-90")} />
        {open ? t("Hide evidence") : t("Show evidence")}
      </Button>
      {open ? (
        <pre
          id={id}
          className="overflow-x-auto whitespace-pre-wrap rounded-md bg-muted/60 p-2 font-mono text-xs leading-relaxed text-muted-foreground"
        >
          {evidence}
        </pre>
      ) : null}
    </div>
  )
}

function InspectionNestedValue({
  checkId,
  field,
  value,
}: {
  checkId: InspectionCheckId
  field: string
  value: unknown
}) {
  if (field === "perTarget" && isDataRow(value)) {
    const rows = Object.entries(value).filter(
      (entry): entry is [string, InspectionDataRow] => isDataRow(entry[1]),
    )
    if (rows.length === 0) return <span className="text-muted-foreground">—</span>
    return (
      <div className="mt-1 overflow-x-auto">
        <table className="w-full min-w-[320px] border-collapse text-left text-xs" aria-label={t("Targets")}>
          <thead>
            <tr className="border-b text-muted-foreground">
              <th scope="col" className="py-1 pr-3 font-medium">{t("Target")}</th>
              <th scope="col" className="py-1 pr-3 font-medium">{t("Status")}</th>
              <th scope="col" className="py-1 font-medium">{t("Latency")}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map(([target, row]) => (
              <tr key={target} className="border-b last:border-b-0">
                <td className="py-1.5 pr-3 font-mono">{target}</td>
                <td className="py-1.5 pr-3">
                  <InspectionStatusBadge status={normalizeInspectionStatus(row.status)} />
                  {typeof row.httpStatus === "number" ? (
                    <span className="ml-1.5 font-mono text-muted-foreground">HTTP {row.httpStatus}</span>
                  ) : null}
                </td>
                <td className="py-1.5 font-mono tabular-nums">
                  {formatLatency(typeof row.latencyMs === "number" ? row.latencyMs : undefined)}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    )
  }
  if (field === "perProvider" && isDataRow(value)) {
    const rows = Object.entries(value).filter(
      (entry): entry is [string, InspectionDataRow] => isDataRow(entry[1]),
    )
    if (rows.length === 0) return <span className="text-muted-foreground">—</span>
    return (
      <div className="mt-1 overflow-x-auto">
        <table className="w-full min-w-[320px] border-collapse text-left text-xs" aria-label={t("Providers")}>
          <thead>
            <tr className="border-b text-muted-foreground">
              <th scope="col" className="py-1 pr-3 font-medium">{t("Provider")}</th>
              <th scope="col" className="py-1 pr-3 font-medium">{t("Country")}</th>
              <th scope="col" className="py-1 font-medium">{t("Status")}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map(([provider, row]) => (
              <tr key={provider} className="border-b last:border-b-0">
                <td className="py-1.5 pr-3 font-mono">{provider}</td>
                <td className="py-1.5 pr-3">{formatInspectionValue(checkId, "country", row.country)}</td>
                <td className="py-1.5">
                  <InspectionStatusBadge status={normalizeInspectionStatus(row.status)} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    )
  }
  if (isDataRow(value)) {
    const entries = Object.entries(value)
    if (entries.length === 0) return <span className="text-muted-foreground">—</span>
    return (
      <dl className="mt-1 grid gap-x-3 gap-y-1 sm:grid-cols-2">
        {entries.map(([key, child]) => (
          <div key={key} className="flex min-w-0 gap-1.5">
            <dt className="shrink-0 font-mono text-muted-foreground">{key}</dt>
            <dd className="min-w-0 break-words font-mono">
              {formatInspectionValue(checkId, key, child)}
            </dd>
          </div>
        ))}
      </dl>
    )
  }
  return (
    <span className="font-mono">{formatInspectionValue(checkId, field, value)}</span>
  )
}

function InspectionResultCard({
  checkId,
  result,
}: {
  checkId: InspectionCheckId
  result: InspectionCheckResult | undefined
}) {
  const definition = INSPECTION_CHECKS.find((item) => item.id === checkId)
  const browserOnly = isBrowserOnlyCheck(checkId)
  if (!result) {
    return (
      <div className="rounded-lg border border-hairline bg-sunken/40 p-3">
        <p className="text-sm font-medium">{t(definition?.label ?? checkId)}</p>
        <p className="mt-1 text-xs text-muted-foreground">{t("Not checked in this run")}</p>
      </div>
    )
  }
  const status = browserOnly ? "unknown" : result.status
  const data = result.data
  const browserHint = browserOnly
    ? String(
        isDataRow(data)
          ? (data.hint ?? data.message ?? data.note ?? BROWSER_ONLY_HINT)
          : BROWSER_ONLY_HINT,
      )
    : ""
  return (
    <div className="rounded-lg border bg-muted/20 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm font-medium">{t(definition?.label ?? checkId)}</p>
        <InspectionStatusBadge
          status={status}
          label={browserOnly ? t("Unknown · browser-side check") : undefined}
        />
      </div>
      {browserOnly ? (
        <p className="mt-2 rounded-md bg-muted/60 px-2 py-1.5 text-xs text-muted-foreground">
          {t(browserHint)}
        </p>
      ) : null}
      {!browserOnly && isDataRow(data) ? (
        <dl className="mt-2 grid gap-x-3 gap-y-1 text-xs sm:grid-cols-2">
          {Object.entries(data).map(([key, value]) => {
            if (checkId === "ai_unlock" && (key === "perProvider" || key === "providers" || key === "supportedRegions")) return null
            const nested = isDataRow(value)
            return (
              <div
                key={key}
                className={cn("min-w-0", nested ? "sm:col-span-2" : "flex gap-1.5")}
              >
                <dt className={cn("shrink-0 text-muted-foreground", nested && "font-medium")}>
                  {inspectionFieldLabel(checkId, key)}
                </dt>
                {nested ? (
                  <dd className="mt-1 min-w-0">
                    <InspectionNestedValue checkId={checkId} field={key} value={value} />
                  </dd>
                ) : (
                  <dd className="min-w-0 break-words font-mono">
                    {formatInspectionValue(checkId, key, value)}
                  </dd>
                )}
              </div>
            )
          })}
        </dl>
      ) : !browserOnly && data != null ? (
        <p className="mt-2 break-words font-mono text-xs">{stringifyValue(data)}</p>
      ) : null}
      {checkId === "ai_unlock" ? <AiUnlockMatrix data={data ?? null} /> : null}
      <InspectionEvidence evidence={result.evidence} />
    </div>
  )
}

function InspectionResultView({ inspection }: { inspection: Inspection }) {
  const results = inspection.results ?? {}
  const note = inspectionStatusNote(inspection)
  return (
    <div className="space-y-4">
      <div role="status" aria-live="polite" className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        <InspectionRunBadge status={inspection.status} />
        <span>· {t("attempt started {date}", { date: formatDate(inspection.createdAt) })}</span>
        {inspection.completedAt ? <span>· {t("completed at {date}", { date: formatDate(inspection.completedAt) })}</span> : null}
      </div>
      {note ? (
        <p className="rounded-md bg-muted/60 px-2 py-1.5 text-xs text-muted-foreground">{note}</p>
      ) : null}
      {INSPECTION_GROUPS.map((group) => (
        <section key={group.title} className="space-y-2">
          <h3 className="text-sm font-semibold">{t(group.title)}</h3>
          <div className="grid gap-2">
            {group.ids.map((id) => (
              <InspectionResultCard key={id} checkId={id} result={results[id]} />
            ))}
          </div>
        </section>
      ))}
    </div>
  )
}

interface InspectionReadState {
  activeInspection: Inspection | null
  runs: Inspection[]
  loading: boolean
  error: string | null
  refresh: () => void
  running: boolean
  runError: string | null
  runJobId: string | null
  runInspection: () => void
  applyInspection: (next: Inspection) => void
}

/** Latest inspection with run history and one-click single-node re-run via inspection jobs. */
function useLatestInspection(node: ProxyNode): InspectionReadState {
  const nodeId = node.id
  const nodeLabel =
    node.note?.trim() ||
    node.alias?.trim() ||
    node.sourceName?.trim() ||
    node.displayName?.trim() ||
    `${node.server}:${node.port}`
  const [activeInspection, setActiveInspection] = useState<Inspection | null>(null)
  const [runs, setRuns] = useState<Inspection[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [running, setRunning] = useState(false)
  const [runError, setRunError] = useState<string | null>(null)
  const [runJobId, setRunJobId] = useState<string | null>(null)
  const requestRef = useRef(0)
  const mountedRef = useRef(true)

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
    }
  }, [])

  const refresh = useCallback(() => {
    const token = ++requestRef.current
    setLoading(true)
    setError(null)
    Promise.all([
      listNodeInspections(nodeId, 1),
      listNodeInspectionRuns(nodeId, 20),
    ])
      .then(([latestData, runsData]) => {
        if (token !== requestRef.current) return
        setActiveInspection(latestData.inspections?.[0] ?? null)
        setRuns(runsData.runs ?? [])
      })
      .catch((err: unknown) => {
        if (token !== requestRef.current) return
        setError(err instanceof Error ? err.message : t("Failed to load inspection history"))
      })
      .finally(() => {
        if (token === requestRef.current) setLoading(false)
      })
  }, [nodeId])

  useEffect(() => {
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setActiveInspection(null)
      setRuns([])
      setRunning(false)
      setRunError(null)
      setRunJobId(null)
      refresh()
    })
    return () => {
      active = false
      requestRef.current += 1
    }
  }, [refresh])

  const runInspection = useCallback(() => {
    if (running) return
    setRunning(true)
    setRunError(null)
    void (async () => {
      try {
        const job = await createInspectionJob({
          name: `${nodeLabel} · ${new Date().toLocaleTimeString()}`,
          nodeIds: [nodeId],
          checks: [...ALL_INSPECTION_CHECK_IDS],
        })
        if (!mountedRef.current) return
        setRunJobId(job.id)
        for (let attempt = 0; attempt < 90; attempt += 1) {
          await new Promise<void>((resolve) => window.setTimeout(resolve, 1500))
          if (!mountedRef.current) return
          const detail = await getInspectionJob(job.id)
          if (!mountedRef.current) return
          if (detail.status !== "queued" && detail.status !== "running") {
            refresh()
            return
          }
        }
      } catch (err) {
        if (mountedRef.current) {
          setRunError(err instanceof Error ? err.message : t("Failed to run inspection"))
        }
      } finally {
        if (mountedRef.current) setRunning(false)
      }
    })()
  }, [nodeId, nodeLabel, refresh, running])

  return {
    activeInspection,
    runs,
    loading,
    error,
    refresh,
    running,
    runError,
    runJobId,
    runInspection,
    applyInspection: (next: Inspection) => {
      setActiveInspection(next)
      setRuns((prev) => [next, ...prev.filter((r) => r.id !== next.id)])
    },
  }
}

function summarizeRunChecks(run: Inspection): { ok: number; total: number } {
  const results = run.results ?? {}
  const entries = Object.values(results)
  if (entries.length === 0) return { ok: 0, total: run.checks?.length ?? 0 }
  let ok = 0
  for (const item of entries) {
    if (item?.status === "ok") ok += 1
  }
  return { ok, total: entries.length }
}

function InspectionReadOnlyPanel({ controller }: { controller: InspectionReadState }) {
  const { lang } = useI18n()
  const { activeInspection, runs, loading, error, refresh, running, runError, runJobId, runInspection } =
    controller
  const [selectedRunId, setSelectedRunId] = useState<string | null>(null)
  const relativeFormatter = useMemo(
    () => new Intl.RelativeTimeFormat(lang, { numeric: "auto" }),
    [lang],
  )
  const selectedRun = useMemo(
    () => (selectedRunId ? runs.find((run) => run.runId === selectedRunId) ?? null : null),
    [runs, selectedRunId],
  )
  const displayedInspection = selectedRun ?? activeInspection
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-muted/20 p-3">
        <div>
          <p className="text-sm font-medium">{t("Run full node inspection")}</p>
          <p className="text-xs text-muted-foreground">
            {t("Runs IP, geolocation, connectivity and AI unlock checks for this node.")}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            size="sm"
            onClick={runInspection}
            disabled={running}
            aria-busy={running}
          >
            {running ? (
              <Loader2 className="size-4 animate-spin" />
            ) : (
              <Radar className="size-4" />
            )}
            {running ? t("Inspecting…") : t("Run inspection")}
          </Button>
          <Button asChild variant="outline" size="sm">
            <a href={runJobId ? buildHash("detection", { dtab: "logs", job: runJobId }) : "#detection?dtab=tasks"}>
              {runJobId ? t("View batch") : t("Inspection center")}
            </a>
          </Button>
        </div>
      </div>
      {runError ? (
        <p role="alert" className="text-sm text-destructive">{runError}</p>
      ) : null}
      <section className="space-y-2" aria-label={t("Inspection results")}>
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-sm font-semibold">{t("Inspection results")}</h3>
          <IconTooltip label={t("Refresh inspection results")}>
            <Button
              variant="ghost"
              size="icon-xs"
              onClick={refresh}
              disabled={loading}
              aria-busy={loading}
              aria-label={t("Refresh inspection results")}
            >
              <RefreshCw className={cn("size-3.5", loading && "animate-spin")} />
            </Button>
          </IconTooltip>
        </div>
        {loading ? (
          <div className="space-y-2" aria-busy="true">
            <span role="status" className="sr-only">{t("Loading inspection result…")}</span>
            {Array.from({ length: 3 }).map((_, index) => (
              <Skeleton key={index} className="h-20 w-full" />
            ))}
          </div>
        ) : error ? (
          <div className="space-y-2">
            <p role="alert" className="text-sm text-destructive">{error}</p>
            <Button variant="outline" size="sm" onClick={refresh}>{t("Retry")}</Button>
          </div>
        ) : displayedInspection ? (
          <div className="space-y-2">
            {selectedRun ? (
              <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-primary/30 bg-primary/5 px-3 py-1.5 text-xs">
                <span className="text-foreground">
                  {t("Viewing run {runId} · {time}", {
                    runId: selectedRun.runId.slice(0, 8),
                    time: formatDate(selectedRun.completedAt ?? selectedRun.createdAt),
                  })}
                </span>
                <Button
                  type="button"
                  variant="outline"
                  size="xs"
                  onClick={() => setSelectedRunId(null)}
                >
                  {t("Show latest retained report")}
                </Button>
              </div>
            ) : null}
            <InspectionResultView inspection={displayedInspection} />
          </div>
        ) : (
          <p className="rounded-md bg-muted/40 p-3 text-sm text-muted-foreground">
            {t("No inspections for this node yet. Queue one from the Detection center to see the result here.")}
          </p>
        )}
      </section>

      {runs.length > 0 ? (
        <section className="space-y-2" aria-label={t("Inspection run history")}>
          <div className="flex items-center justify-between gap-2">
            <h3 className="flex items-center gap-1.5 text-sm font-semibold">
              <History className="size-4 text-primary" aria-hidden="true" />
              {t("Inspection run history")}
            </h3>
            <span className="text-xs tabular-nums text-muted-foreground">
              {t("{count} runs", { count: runs.length })}
            </span>
          </div>
          <ul className="divide-y divide-border rounded-lg border border-border bg-card">
            {runs.map((run) => {
              const selected = selectedRun
                ? selectedRun.runId === run.runId
                : activeInspection?.runId === run.runId
              const summary = summarizeRunChecks(run)
              const timestamp = run.completedAt ?? run.createdAt
              return (
                <li key={run.runId}>
                  <button
                    type="button"
                    aria-pressed={selected}
                    onClick={() =>
                      setSelectedRunId((current) =>
                        current === run.runId ? null : run.runId,
                      )
                    }
                    className={cn(
                      "flex w-full items-center justify-between gap-3 px-3 py-2 text-left text-xs transition-colors outline-none hover:bg-muted/50 focus-visible:ring-3 focus-visible:ring-ring/50",
                      selected && "bg-primary/5",
                    )}
                  >
                    <div className="flex min-w-0 items-center gap-2">
                      <InspectionRunBadge status={run.status} />
                      <span className="truncate font-medium text-foreground">
                        {formatRelativeTime(timestamp, relativeFormatter)}
                      </span>
                      <span className="hidden truncate text-muted-foreground sm:inline">
                        {formatDate(timestamp)}
                      </span>
                    </div>
                    <div className="flex shrink-0 items-center gap-2 text-muted-foreground">
                      <span className="tabular-nums">
                        {Object.keys(run.results ?? {}).length > 0
                          ? t("{passed}/{total} ok", {
                              passed: summary.ok,
                              total: summary.total,
                            })
                          : t("{count} checks", { count: run.checks.length })}
                      </span>
                      <span className="font-mono text-[11px]">{run.runId.slice(0, 8)}</span>
                    </div>
                  </button>
                </li>
              )
            })}
          </ul>
        </section>
      ) : null}
    </div>
  )
}

type NodeDetailTab = "endpoint" | "unlocks" | "sources"

export function NodeInspectorDrawer({
  node,
  docked,
  position,
  canPrevious,
  canNext,
  onPrevious,
  onNext,
  onClose,
  onTag,
  onToggleEnabled,
  onEditDisplay,
  toggling,
  onTogglePromote,
  promoting,
  promoteError,
  onToggleRole,
  updatingRole,
}: {
  node: ProxyNode | null
  docked: boolean
  position?: { index: number; total: number }
  canPrevious: boolean
  canNext: boolean
  onPrevious: () => void
  onNext: () => void
  onClose: () => void
  onTag: () => void
  onToggleEnabled: () => void
  onEditDisplay: () => void
  toggling: boolean
  onTogglePromote: (promote: boolean) => void
  promoting: boolean
  promoteError: string | null
  onToggleRole: (roleTag: "role:relay" | "role:landing", enabled: boolean) => void
  updatingRole: string | null
}) {
  const nodeId = node?.id
  // Tab state lives here so switching nodes with arrows/j/k keeps the active tab
  // instead of remounting NodeInspectorBody back to the first tab.
  const [tab, setTab] = useState<NodeDetailTab>("endpoint")
  const [probeCache, setProbeCache] = useState<Record<string, ExitProbeEntry>>({})
  const probeCacheRef = useRef<Record<string, ExitProbeEntry>>({})
  const probePendingRef = useRef<Set<string>>(new Set())

  const handleClose = useCallback(() => {
    setTab("endpoint")
    onClose()
  }, [onClose])

  // The latest probe feeds the exit identity section; the latest inspection is
  // read-only and shared by the exit identity, unlocks and collapsible history panels.
  const loadProbe = useCallback((targetId: string, force = false) => {
    const cached = probeCacheRef.current[targetId]
    if (!force && cached && !cached.probeError) return
    if (probePendingRef.current.has(targetId)) return
    probePendingRef.current.add(targetId)
    listNodeProbes(targetId, 1)
      .then((data) => {
        const next: ExitProbeEntry = { probe: data.probes?.[0] }
        probeCacheRef.current[targetId] = next
        setProbeCache((current) => ({ ...current, [targetId]: next }))
      })
      .catch((err: unknown) => {
        const next: ExitProbeEntry = {
          probeError: err instanceof Error ? err.message : t("Failed to load exit details"),
        }
        probeCacheRef.current[targetId] = next
        setProbeCache((current) => ({ ...current, [targetId]: next }))
      })
      .finally(() => {
        probePendingRef.current.delete(targetId)
      })
  }, [])

  useEffect(() => {
    if (nodeId) loadProbe(nodeId)
  }, [nodeId, loadProbe])

  if (!node) return null

  const body = (
    <NodeInspectorBody
      key={node.id}
      node={node}
      inDialog={!docked}
      probeEntry={probeCache[node.id]}
      onClose={handleClose}
      onTag={onTag}
      onToggleEnabled={onToggleEnabled}
      onEditDisplay={onEditDisplay}
      toggling={toggling}
      onTogglePromote={onTogglePromote}
      promoting={promoting}
      promoteError={promoteError}
      onToggleRole={onToggleRole}
      updatingRole={updatingRole}
      tab={tab}
      onTabChange={setTab}
      position={position}
      canPrevious={canPrevious}
      canNext={canNext}
      onPrevious={onPrevious}
      onNext={onNext}
    />
  )

  if (docked) {
    return (
      <aside
        aria-label={t("Node inspector")}
        className="sticky top-4 flex h-[calc(100dvh-2rem)] max-h-[840px] min-h-[520px] min-w-0 flex-col overflow-hidden rounded-lg border border-hairline bg-surface shadow-none"
      >
        {body}
      </aside>
    )
  }

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) handleClose()
      }}
    >
      <DialogContent
        showCloseButton={false}
        className="fixed! inset-y-0! right-0! left-auto! top-0! flex! h-dvh! max-h-dvh! w-full! max-w-xl! translate-x-0! translate-y-0! flex-col gap-0 overflow-hidden! rounded-none! rounded-l-2xl! border-y-0 border-r-0 border-l p-0 shadow-2xl"
      >
        {body}
      </DialogContent>
    </Dialog>
  )
}

function NodePromotionSection({
  node,
  promoting,
  error,
  onTogglePromote,
}: {
  node: ProxyNode
  promoting: boolean
  error: string | null
  onTogglePromote: (promote: boolean) => void
}) {
  const promoted = hasPromotedMainstreamTag(node)
  return (
    <section
      className={cn(
        "rounded-lg border p-3",
        promoted
          ? "border-status-success/30 bg-status-success/5"
          : "border-status-warning/30 bg-status-warning/5",
      )}
    >
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0 flex-1 space-y-1">
          <div className="flex flex-wrap items-center gap-1.5">
            {promoted ? (
              <Badge variant="outline" className="badge-success">
                <ShieldCheck className="size-3" aria-hidden="true" />
                {t("Promoted to mainstream")}
              </Badge>
            ) : (
              <h3 className="flex items-center gap-1.5 text-sm font-semibold text-foreground">
                <ShieldAlert
                  className="size-4 shrink-0 text-status-warning"
                  aria-hidden="true"
                />
                {t("Free & wild pool isolation")}
              </h3>
            )}
          </div>
          <p className="text-xs text-muted-foreground">
            {promoted
              ? t("Included in the mainstream stable perspective via tag promoted:mainstream.")
              : t("This node comes from a free or wild source and stays isolated from mainstream pools unless promoted.")}
          </p>
        </div>
        <Button
          type="button"
          size="xs"
          variant={promoted ? "outline" : "default"}
          disabled={promoting}
          aria-busy={promoting}
          onClick={() => onTogglePromote(!promoted)}
          className="shrink-0"
        >
          {promoting ? (
            <Loader2 className="size-3.5 animate-spin" aria-hidden="true" />
          ) : promoted ? (
            <X className="size-3.5" aria-hidden="true" />
          ) : (
            <ArrowUpRight className="size-3.5" aria-hidden="true" />
          )}
          {promoted ? t("Remove promotion") : t("Promote to mainstream")}
        </Button>
      </div>
      {error ? (
        <p role="alert" className="mt-2 text-xs text-destructive">
          {error}
        </p>
      ) : null}
    </section>
  )
}

function NodeChainRoleSection({
  node,
  updatingRole,
  onToggleRole,
}: {
  node: ProxyNode
  updatingRole: string | null
  onToggleRole: (roleTag: "role:relay" | "role:landing", enabled: boolean) => void
}) {
  const isRelay = hasNodeTag(node, ROLE_RELAY_TAG)
  const isLanding = hasNodeTag(node, ROLE_LANDING_TAG)
  return (
    <section className="rounded-lg border border-border bg-muted/20 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="space-y-0.5">
          <h3 className="flex items-center gap-1.5 text-sm font-semibold text-foreground">
            <Cable className="size-4 text-primary" aria-hidden="true" />
            {t("Chain role")}
          </h3>
          <p className="text-xs text-muted-foreground">
            {t("Tag this node as a relay entry or landing exit for multi-hop chains.")}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          <Button
            type="button"
            size="xs"
            variant={isRelay ? "default" : "outline"}
            disabled={updatingRole !== null}
            onClick={() => onToggleRole(ROLE_RELAY_TAG, !isRelay)}
            className="gap-1"
          >
            {updatingRole === ROLE_RELAY_TAG ? (
              <Loader2 className="size-3 animate-spin" aria-hidden="true" />
            ) : isRelay ? (
              <Check className="size-3" aria-hidden="true" />
            ) : null}
            {t("Relay capable")}
          </Button>
          <Button
            type="button"
            size="xs"
            variant={isLanding ? "default" : "outline"}
            disabled={updatingRole !== null}
            onClick={() => onToggleRole(ROLE_LANDING_TAG, !isLanding)}
            className="gap-1"
          >
            {updatingRole === ROLE_LANDING_TAG ? (
              <Loader2 className="size-3 animate-spin" aria-hidden="true" />
            ) : isLanding ? (
              <Check className="size-3" aria-hidden="true" />
            ) : null}
            {t("Landing capable")}
          </Button>
        </div>
      </div>
    </section>
  )
}

function NodeInspectorBody({
  node,
  inDialog,
  probeEntry,
  onClose,
  onTag,
  onToggleEnabled,
  onEditDisplay,
  toggling,
  onTogglePromote,
  promoting,
  promoteError,
  onToggleRole,
  updatingRole,
  tab,
  onTabChange,
  position,
  canPrevious,
  canNext,
  onPrevious,
  onNext,
}: {
  node: ProxyNode
  inDialog: boolean
  probeEntry?: ExitProbeEntry
  onClose: () => void
  onTag: () => void
  onToggleEnabled: () => void
  onEditDisplay: () => void
  toggling: boolean
  onTogglePromote: (promote: boolean) => void
  promoting: boolean
  promoteError: string | null
  onToggleRole: (roleTag: "role:relay" | "role:landing", enabled: boolean) => void
  updatingRole: string | null
  tab: NodeDetailTab
  onTabChange: (tab: NodeDetailTab) => void
  position?: { index: number; total: number }
  canPrevious: boolean
  canNext: boolean
  onPrevious: () => void
  onNext: () => void
}) {
  const inspection = useLatestInspection(node)
  const showPromotion = isFreeOrWildNode(node)
  const noteName = node.note?.trim()
  const aliasName =
    node.alias?.trim() ||
    node.sourceName?.trim() ||
    node.displayName?.trim() ||
    ""
  const titleName =
    noteName ||
    aliasName ||
    `${node.server}:${node.port}`
  const subtitle = noteName
    ? aliasName || nodeSourceLabel(node)
    : nodeSourceLabel(node)

  const handleTabChange = (value: string) => {
    if (value === "endpoint" || value === "unlocks" || value === "sources") {
      onTabChange(value)
    }
  }

  return (
    <>
      <div className="shrink-0 border-b border-border px-4 py-3">
        <div className="flex items-start gap-2">
          <div className="min-w-0 flex-1">
            {inDialog ? (
              <DialogTitle className="truncate text-sm font-semibold">
                {titleName}
              </DialogTitle>
            ) : (
              <h2 className="truncate text-sm font-semibold text-foreground">
                {titleName}
              </h2>
            )}
            {inDialog ? (
              <DialogDescription
                className="mt-0.5 truncate text-xs"
                title={subtitle}
              >
                {subtitle}
              </DialogDescription>
            ) : (
              <p
                className="mt-0.5 truncate text-xs text-muted-foreground"
                title={subtitle}
              >
                {subtitle}
              </p>
            )}
          </div>
          <div className="flex shrink-0 items-center gap-0.5">
            <IconTooltip label={t("Edit display info")}>
<Button
              type="button"
              variant="ghost"
              size="icon-xs"
              onClick={onEditDisplay}
              aria-label={t("Edit display info")}
            >
              <Pencil className="size-3.5" />
            </Button>
            </IconTooltip>
            <IconTooltip label={t("Previous node")}>
<Button
              type="button"
              variant="ghost"
              size="icon-xs"
              onClick={onPrevious}
              disabled={!canPrevious}
              aria-disabled={!canPrevious}
              aria-label={t("Previous node")}
            >
              <ChevronLeft className="size-3.5" />
            </Button>
            </IconTooltip>
            <span
              className="min-w-10 text-center font-mono text-[11px] tabular-nums text-muted-foreground"
              aria-live="polite"
            >
              {position ? `${position.index}/${position.total}` : "—"}
            </span>
            <IconTooltip label={t("Next node")}>
<Button
              type="button"
              variant="ghost"
              size="icon-xs"
              onClick={onNext}
              disabled={!canNext}
              aria-disabled={!canNext}
              aria-label={t("Next node")}
            >
              <ChevronRight className="size-3.5" />
            </Button>
            </IconTooltip>
            <IconTooltip label={t("Close")}>
<Button
              type="button"
              variant="ghost"
              size="icon-xs"
              onClick={onClose}
              aria-label={t("Close")}
            >
              <X className="size-3.5" />
            </Button>
            </IconTooltip>
          </div>
        </div>
      </div>

      <Tabs
        value={tab}
        onValueChange={handleTabChange}
        className="flex min-h-0 flex-1 flex-col gap-3 px-4 pt-3"
      >
        <TabsList className="grid w-full shrink-0 grid-cols-3" aria-label={t("Node details")}>
          <TabsTrigger value="endpoint">{t("Line & exit")}</TabsTrigger>
          <TabsTrigger value="unlocks">{t("Unlocks")}</TabsTrigger>
          <TabsTrigger value="sources">{t("Sources & tags")}</TabsTrigger>
        </TabsList>

        <TabsContent value="endpoint" className="min-h-0 flex-1 space-y-3 overflow-y-auto pb-4 pr-0.5">
          <NodeReputationCard
            node={node}
            inspection={inspection.activeInspection}
            running={inspection.running}
            onRunInspection={inspection.runInspection}
            onOpenUnlocks={() => onTabChange("unlocks")}
          />
          <NodeChainRoleSection
            node={node}
            updatingRole={updatingRole}
            onToggleRole={onToggleRole}
          />
          <EndpointSummarySection node={node} inspection={inspection.activeInspection} />
          <LatencySparklineCard key={node.id} node={node} />
          <LinePropertiesSection node={node} />
          <section className="rounded-lg border border-border bg-muted/20 p-3">
            <h3 className="mb-3 flex items-center gap-1.5 text-sm font-semibold">
              <Globe2 className="size-4 text-primary" aria-hidden="true" />
              {t("Exit identity")}
            </h3>
            <ExitIdentityView entry={probeEntry} inspection={inspection.activeInspection} />
          </section>
        </TabsContent>

        <TabsContent value="unlocks" className="min-h-0 flex-1 space-y-4 overflow-y-auto pb-4 pr-0.5">
          <NodeUnlocksPanel key={node.id} node={node} inspection={inspection} />
        </TabsContent>

        <TabsContent value="sources" className="min-h-0 flex-1 space-y-3 overflow-y-auto pb-4 pr-0.5">
          {showPromotion ? (
            <NodePromotionSection
              node={node}
              promoting={promoting}
              error={promoteError}
              onTogglePromote={onTogglePromote}
            />
          ) : null}
          <NodeSourcesSection node={node} />
          <NodeTagsSection node={node} onTag={onTag} />
          <details className="group rounded-lg border border-border bg-muted/20">
            <summary className="flex cursor-pointer list-none items-center justify-between gap-2 px-3 py-2.5 text-sm font-semibold select-none hover:bg-muted/40 [&::-webkit-details-marker]:hidden">
              <span className="flex items-center gap-1.5">
                <Radar className="size-4 text-primary" aria-hidden="true" />
                {t("Full inspection report & history")}
              </span>
              <span className="flex items-center gap-2 text-xs font-normal text-muted-foreground">
                {inspection.runs.length > 0 ? (
                  <span className="tabular-nums">
                    {t("{count} runs", { count: inspection.runs.length })}
                  </span>
                ) : null}
                <ChevronRight
                  className="size-4 transition-transform group-open:rotate-90"
                  aria-hidden="true"
                />
              </span>
            </summary>
            <div className="border-t border-border p-3">
              <InspectionReadOnlyPanel key={node.id} controller={inspection} />
            </div>
          </details>
        </TabsContent>
      </Tabs>

      <div className="flex shrink-0 items-center justify-between gap-2 border-t border-border bg-muted/20 px-4 py-2.5">
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={onToggleEnabled}
          disabled={toggling}
          aria-busy={toggling}
          className="flex-1"
        >
          {toggling ? <Loader2 className="size-4 animate-spin" /> : <Power className="size-4" />}
          {node.enabled ? t("Disable node") : t("Enable node")}
        </Button>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={onTag}
          id="node-detail-tag-action"
          className="flex-1"
        >
          <Tag className="size-4" />{t("Tags")}
        </Button>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            const payload = JSON.stringify(node, null, 2)
            const blob = new Blob([payload], { type: "application/json;charset=utf-8" })
            const url = URL.createObjectURL(blob)
            const link = document.createElement("a")
            const safe = (node.alias || node.sourceName || node.server)
              .replace(/[^a-zA-Z0-9._-]+/g, "-")
              .replace(/^-|-$/g, "")
            link.href = url
            link.download = `${safe || "node"}.json`
            document.body.appendChild(link)
            link.click()
            link.remove()
            URL.revokeObjectURL(url)
          }}
          title={t("Export this node")}
        >
          <Download className="size-4" />
          {t("Export node")}
        </Button>
      </div>
    </>
  )
}

function EndpointSummarySection({
  node,
  inspection,
}: {
  node: ProxyNode
  inspection?: Inspection | null
}) {
  const [copiedNodeId, setCopiedNodeId] = useState<string | null>(null)
  const results = inspection?.results
  const ip = checkData(results, "ip_properties")
  const geo = checkData(results, "geolocation")
  const connectivity = checkData(results, "connectivity")
  const inspectionLatency =
    typeof connectivity?.avgLatencyMs === "number" ? connectivity.avgLatencyMs : null
  const inspectionCountry = typeof geo?.country === "string" ? geo.country : ""
  const inspectionExitIp = typeof ip?.ip === "string" ? ip.ip : ""
  const latency = node.latencyMs ?? inspectionLatency
  const country = node.country || inspectionCountry
  const exitIp = node.exitIp || inspectionExitIp
  const inspectionUsable = connectivity?.usable === true
  const reachability =
    node.lastProbeOk === true
      ? t("Reachable")
      : node.lastProbeOk === false
        ? t("Probe failed")
        : inspectionUsable
          ? `${t("Reachable")} · ${t("from inspection")}`
          : t("Not probed")

  return (
    <section className="rounded-lg border border-border bg-muted/20 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="flex items-center gap-1.5 text-sm font-semibold">
          <Gauge className="size-4 text-primary" aria-hidden="true" />
          {t("Status & metrics")}
        </h3>
        <div className="flex flex-wrap items-center gap-1.5">
          <TierBadge value={node.tier} />
          <TrustBadge value={node.trustClass} />
          <VisibilityBadge value={node.visibility} />
        </div>
      </div>
      <dl className="mt-3 grid grid-cols-2 gap-3 text-sm">
        <DetailItem label={t("Reachability")} value={reachability} />
        <DetailItem label={t("Latency")} mono>
          {formatLatency(latency)}
          {node.latencyMs == null && inspectionLatency != null ? (
            <span className="text-xs text-muted-foreground"> · {t("from inspection")}</span>
          ) : null}
        </DetailItem>
        <DetailItem label={t("Speed")} value={formatSpeed(node.throughputBps)} mono />
        <DetailItem label={t("Score")} value={node.score.toFixed(1)} mono />
        <DetailItem
          label={t("Enabled status")}
          value={node.enabled ? t("Enabled") : t("Disabled")}
        />
        <DetailItem label={t("Country")}>
          {countryLabel(country) || "—"}
          {!node.country && inspectionCountry ? (
            <span className="text-xs text-muted-foreground"> · {t("from inspection")}</span>
          ) : null}
        </DetailItem>
        <DetailItem label={t("Exit IP")} mono>
          {exitIp || "—"}
          {!node.exitIp && inspectionExitIp ? (
            <span className="text-xs text-muted-foreground"> · {t("from inspection")}</span>
          ) : null}
        </DetailItem>
        <DetailItem label={t("Last seen")} value={formatDate(node.lastSeenAt)} />
      </dl>
      <div className="mt-3 flex flex-wrap items-center justify-between gap-2 border-t border-border/60 pt-2">
        <span className="break-all font-mono text-xs text-muted-foreground">
          {t("Node ID")}: {node.id}
        </span>
        <Button
          type="button"
          variant="ghost"
          size="xs"
          className="h-6 gap-1 px-1.5 text-xs"
          onClick={() => {
            void copyToClipboard(node.id)
              .then(() => setCopiedNodeId(node.id))
              .catch(() => {})
          }}
        >
          {copiedNodeId === node.id ? (
            <Check className="size-3 text-status-success" aria-hidden="true" />
          ) : (
            <Copy className="size-3" aria-hidden="true" />
          )}
          {copiedNodeId === node.id ? t("Copied") : t("Copy ID")}
        </Button>
      </div>
    </section>
  )
}

const DEFAULT_UNLOCK_SITE_NAMES = [
  "OpenAI",
  "Anthropic",
  "Google Gemini",
  "Perplexity",
  "Tongyi",
  "Doubao",
  "Wenxin",
  "DeepSeek",
] as const

function NodeUnlocksPanel({
  node,
  inspection,
}: {
  node: ProxyNode
  inspection: InspectionReadState
}) {
  const [targets, setTargets] = useState<DetectionTargetConfig[]>([])
  const [loadingTargets, setLoadingTargets] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [checking, setChecking] = useState(false)
  const [progress, setProgress] = useState({ done: 0, total: 0, current: "" })
  const [statusMessage, setStatusMessage] = useState<string | null>(null)
  const mountedRef = useRef(true)

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
    }
  }, [])

  useEffect(() => {
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setLoadingTargets(true)
      setError(null)
      listDetectionTargets()
        .then((data) => {
          if (!active || !mountedRef.current) return
          const unlockTargets = (data.categories?.unlock ?? []).filter((item) => item.enabled)
          setTargets(unlockTargets)
        })
        .catch((err: unknown) => {
          if (!active || !mountedRef.current) return
          setError(err instanceof Error ? err.message : t("Failed to load detection targets"))
        })
        .finally(() => {
          if (mountedRef.current) setLoadingTargets(false)
        })
    })
    return () => {
      active = false
    }
  }, [])

  const aiData = checkData(inspection.activeInspection?.results, "ai_unlock")
  const connectivityData = checkData(inspection.activeInspection?.results, "connectivity")

  const aiRows = useMemo(() => (aiData ? aiUnlockRows(aiData) : []), [aiData])

  const rowBySiteName = useMemo(() => {
    const map = new Map<string, InspectionDataRow>()
    for (let i = 0; i < aiRows.length; i += 1) {
      const row = aiRows[i]
      const name = String(row.name ?? row.provider ?? row.id ?? "").trim()
      if (name) map.set(name, row)
    }
    return map
  }, [aiRows])

  const siteList = useMemo(() => {
    const ordered: string[] = []
    const seen = new Set<string>()
    const addSite = (name: string) => {
      const clean = name.trim()
      if (!clean || seen.has(clean)) return
      seen.add(clean)
      ordered.push(clean)
    }
    for (const target of targets) {
      addSite(target.name)
    }
    for (const row of aiRows) {
      const name = String(row.name ?? row.provider ?? row.id ?? "").trim()
      if (name) addSite(name)
    }
    if (ordered.length === 0) {
      for (const name of DEFAULT_UNLOCK_SITE_NAMES) addSite(name)
    }
    return ordered
  }, [targets, aiRows])

  const handleSelectAll = () => {
    if (selected.size === siteList.length && siteList.length > 0) {
      setSelected(new Set())
    } else {
      setSelected(new Set(siteList))
    }
  }

  const runTargetChecks = async (targetNames: string[]) => {
    if (checking || targetNames.length === 0) return
    setChecking(true)
    setError(null)
    setStatusMessage(null)
    setProgress({ done: 0, total: targetNames.length, current: targetNames[0] ?? "" })
    let completedCount = 0
    try {
      for (let i = 0; i < targetNames.length; i += 1) {
        const name = targetNames[i]
        setProgress({ done: i, total: targetNames.length, current: name })
        const res = await checkNodeUnlockTargets(node.id, [name])
        if (!mountedRef.current) return
        if (res.inspection) {
          inspection.applyInspection(res.inspection as Inspection)
        }
        completedCount += 1
        setProgress({ done: completedCount, total: targetNames.length, current: name })
      }
      if (mountedRef.current) {
        setStatusMessage(
          t("Unlock check completed: {done}/{total}", {
            done: completedCount,
            total: targetNames.length,
          }),
        )
      }
    } catch (err) {
      if (mountedRef.current) {
        setError(err instanceof Error ? err.message : t("Failed to check unlock target"))
      }
    } finally {
      if (mountedRef.current) {
        setChecking(false)
      }
    }
  }

  const progressPct =
    progress.total > 0 ? Math.round((progress.done / progress.total) * 100) : 0

  return (
    <div className="space-y-4">
      <section className="space-y-3 rounded-lg border border-border bg-muted/20 p-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="min-w-0 flex-1">
            <h3 className="flex items-center gap-1.5 text-sm font-semibold">
              <Radar className="size-4 text-primary" aria-hidden="true" />
              {t("AI & service unlock matrix")}
            </h3>
            <p className="text-xs text-muted-foreground">
              {inspection.activeInspection?.completedAt
                ? `${t("Latest inspection")}: ${formatDate(inspection.activeInspection.completedAt)}`
                : t("Select one or multiple sites below to test unlock availability.")}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <Button
              type="button"
              variant="outline"
              size="xs"
              onClick={handleSelectAll}
              disabled={checking || loadingTargets || siteList.length === 0}
            >
              {selected.size === siteList.length && siteList.length > 0
                ? t("Deselect all")
                : t("Select all")}
            </Button>
            <Button
              type="button"
              variant="default"
              size="xs"
              onClick={() => void runTargetChecks(siteList.filter((s) => selected.has(s)))}
              disabled={checking || inspection.running || selected.size === 0}
              aria-busy={checking}
            >
              {checking ? (
                <Loader2 className="size-3 animate-spin" />
              ) : (
                <RefreshCw className="size-3" />
              )}
              {checking
                ? t("Checking…")
                : t("Check selected ({count})", { count: selected.size })}
            </Button>
            <Button
              type="button"
              variant="outline"
              size="xs"
              onClick={inspection.runInspection}
              disabled={inspection.running || checking}
              aria-busy={inspection.running}
            >
              {inspection.running ? (
                <Loader2 className="size-3 animate-spin" />
              ) : (
                <Radar className="size-3" />
              )}
              {inspection.running ? t("Inspecting…") : t("Run inspection")}
            </Button>
          </div>
        </div>

        {checking ? (
          <div className="space-y-1.5 rounded-md border border-hairline bg-sunken/60 p-2.5">
            <div className="flex items-center justify-between gap-2 text-xs">
              <span className="truncate font-medium text-fg">
                {t("Checking ({done}/{total}): {target}", {
                  done: progress.done,
                  total: progress.total,
                  target: progress.current,
                })}
              </span>
              <span className="shrink-0 font-mono text-[11px] tabular-nums text-fg-secondary">
                {progressPct}%
              </span>
            </div>
            <Progress value={progressPct} />
          </div>
        ) : null}

        {statusMessage && !checking ? (
          <p role="status" aria-live="polite" className="text-xs text-status-success">
            {statusMessage}
          </p>
        ) : null}

        {error ? (
          <p role="alert" className="text-xs text-destructive">{error}</p>
        ) : null}

        {inspection.runError ? (
          <p role="alert" className="text-xs text-destructive">{inspection.runError}</p>
        ) : null}

        {loadingTargets && inspection.loading ? (
          <Skeleton className="h-32 w-full" />
        ) : (
          <div className="overflow-x-auto rounded-md border border-hairline">
            <table className="w-full min-w-[460px] border-collapse text-left text-xs" aria-label={t("AI unlock matrix")}>
              <thead>
                <tr className="nh-table-head">
                  <th scope="col" className="w-9 px-2.5 py-2 font-medium">
                    <Checkbox
                      checked={siteList.length > 0 && selected.size === siteList.length}
                      onCheckedChange={handleSelectAll}
                      disabled={checking || siteList.length === 0}
                      aria-label={t("Select all")}
                    />
                  </th>
                  <th scope="col" className="px-2.5 py-2 font-medium">{t("Provider")}</th>
                  <th scope="col" className="px-2.5 py-2 font-medium">{t("Status")}</th>
                  <th scope="col" className="px-2.5 py-2 font-medium">{t("Supported regions")}</th>
                  <th scope="col" className="px-2.5 py-2 font-medium">{t("Notes")}</th>
                  <th scope="col" className="w-20 px-2.5 py-2 text-right font-medium">{t("Action")}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border/60">
                {siteList.map((site) => {
                  const row = rowBySiteName.get(site)
                  const targetCfg = targets.find((item) => item.name === site)
                  const tagSlug = String(row?.tagSlug ?? targetCfg?.tagSlug ?? "").trim()
                  const statusRaw = row ? String(row.status ?? row.access ?? "unknown") : ""
                  const statusKey: InspectionCheckStatus | null = row
                    ? statusRaw === "ok" || statusRaw === "granted"
                      ? "ok"
                      : statusRaw === "blocked"
                        ? "blocked"
                        : statusRaw === "error"
                          ? "error"
                          : "unknown"
                    : null
                  const regionsValue = row
                    ? stringifyValue(row.regions ?? row.supportedRegions ?? row.supported_regions)
                    : "—"
                  const notesValue = row ? stringifyValue(row.evidence ?? row.reason) : "—"
                  const isCurrentTarget = checking && progress.current === site
                  return (
                    <tr key={site} className="nh-table-row t-color">
                      <td className="px-2.5 py-2 align-middle">
                        <Checkbox
                          checked={selected.has(site)}
                          onCheckedChange={(checked) => {
                            setSelected((prev) => {
                              const next = new Set(prev)
                              if (checked === true) {
                                next.add(site)
                              } else {
                                next.delete(site)
                              }
                              return next
                            })
                          }}
                          disabled={checking}
                          aria-label={t("Select {name}", { name: site })}
                        />
                      </td>
                      <td className="px-2.5 py-2 align-middle">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span className="font-medium text-fg">{site}</span>
                          {tagSlug ? (
                            <Badge variant="outline" className="font-mono text-[10px]">
                              cap:{tagSlug}
                            </Badge>
                          ) : null}
                        </div>
                      </td>
                      <td className="px-2.5 py-2 align-middle">
                        {statusKey ? (
                          <InspectionStatusBadge status={statusKey} />
                        ) : (
                          <Badge variant="outline" className="text-muted-foreground">
                            {t("Not checked yet")}
                          </Badge>
                        )}
                      </td>
                      <td className="px-2.5 py-2 align-middle text-muted-foreground">
                        {regionsValue}
                      </td>
                      <td className="px-2.5 py-2 align-middle text-muted-foreground">
                        {notesValue}
                      </td>
                      <td className="px-2.5 py-2 text-right align-middle">
                        <Button
                          type="button"
                          variant="ghost"
                          size="xs"
                          onClick={() => void runTargetChecks([site])}
                          disabled={checking || inspection.running}
                          aria-busy={isCurrentTarget}
                        >
                          {isCurrentTarget ? (
                            <Loader2 className="size-3 animate-spin" />
                          ) : null}
                          {t("Check")}
                        </Button>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}

        {connectivityData &&
        typeof connectivityData.reachable === "number" &&
        typeof connectivityData.total === "number" ? (
          <p className="text-xs text-muted-foreground">
            {t("Connectivity baseline")}:{" "}
            <span className="font-mono font-medium text-foreground">
              {connectivityData.reachable}/{connectivityData.total}
            </span>
          </p>
        ) : null}
      </section>
    </div>
  )
}

function LinePropertiesSection({ node }: { node: ProxyNode }) {
  const transport = node.transport
  const security = node.security
  return (
    <section className="rounded-lg border border-border bg-muted/20 p-3">
      <h3 className="flex items-center gap-1.5 text-sm font-semibold">
        <Cable className="size-4 text-primary" aria-hidden="true" />
        {t("Line properties")}
      </h3>
      <dl className="mt-3 grid grid-cols-2 gap-3 text-sm">
        <DetailItem label={t("Protocol")} value={node.protocol} mono />
        <DetailItem label={t("Endpoint")} value={`${node.server}:${node.port}`} mono />
        <DetailItem label={t("Transport")} value={transport?.type || "—"} mono />
        <DetailItem label={t("Path")} value={transport?.path || "—"} mono />
        <DetailItem label={t("Host")} value={transport?.host || "—"} mono />
        <DetailItem label={t("Service name")} value={transport?.serviceName || "—"} mono />
        <DetailItem label={t("TLS type")} value={security?.type || "—"} mono />
        <DetailItem label={t("SNI")} value={security?.sni || "—"} mono />
        <DetailItem label={t("Fingerprint")} value={security?.fingerprint || "—"} mono />
        <DetailItem
          label={t("ALPN")}
          value={security?.alpn?.length ? security.alpn.join(", ") : "—"}
          mono
        />
        <DetailItem
          label={t("Skip certificate verification")}
          value={
            security?.insecure == null
              ? "—"
              : security.insecure
                ? t("Yes")
                : t("No")
          }
        />
        <DetailItem label={t("Mux")} value={muxLabel(node.mux)} />
      </dl>
    </section>
  )
}

function TagChip({ tag, origin }: { tag: string; origin?: TagOrigin }) {
  const display = formatTagLabel(tag)
  return (
    <span className="inline-flex max-w-full items-center gap-1 rounded-md border border-border bg-card px-2 py-0.5 text-xs">
      <span className="truncate font-medium" title={tag}>{display}</span>
      {origin ? (
        <span className="shrink-0 font-normal text-muted-foreground">
          · {tagOriginLabel(origin)}
        </span>
      ) : null}
    </span>
  )
}

function NodeTagsSection({
  node,
  onTag,
}: {
  node: ProxyNode
  onTag: () => void
}) {
  const details = node.tagDetails ?? []
  const fallbackTags = visibleTags(node.tags).filter((tag) => !isInternalSystemTag(tag))
  const manual = details.filter((item) => item.origin === "manual")
  const generated = details.filter(
    (item) => item.origin !== "manual" && !isInternalSystemTag(item.key),
  )

  return (
    <section className="rounded-lg border border-border bg-muted/20 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="flex items-center gap-1.5 text-sm font-semibold">
          <Tag className="size-4 text-primary" aria-hidden="true" />
          {t("Tags")}
        </h3>
        <Button type="button" variant="outline" size="xs" onClick={onTag}>
          <Pencil className="size-3" />
          {t("Edit tags")}
        </Button>
      </div>
      {details.length === 0 ? (
        <div className="mt-2 flex flex-wrap gap-1">
          {fallbackTags.length > 0 ? (
            fallbackTags.map((tag) => <TagChip key={tag} tag={tag} />)
          ) : (
            <span className="text-xs text-muted-foreground">{t("No tags")}</span>
          )}
        </div>
      ) : (
        <div className="mt-2 space-y-2">
          <div>
            <p className="text-xs font-medium text-muted-foreground">{t("Manual tags")}</p>
            <div className="mt-1 flex flex-wrap gap-1">
              {manual.length > 0 ? (
                manual.map((item) => (
                  <TagChip key={item.key} tag={item.key} origin={item.origin} />
                ))
              ) : (
                <span className="text-xs text-muted-foreground">{t("No tags")}</span>
              )}
            </div>
          </div>
          <div>
            <p className="text-xs font-medium text-muted-foreground">{t("Generated tags")}</p>
            <div className="mt-1 flex flex-wrap gap-1">
              {generated.length > 0 ? (
                generated.map((item) => (
                  <TagChip key={item.key} tag={item.key} origin={item.origin} />
                ))
              ) : (
                <span className="text-xs text-muted-foreground">{t("No tags")}</span>
              )}
            </div>
          </div>
        </div>
      )}
    </section>
  )
}

function NodeSourcesSection({ node }: { node: ProxyNode }) {
  const sources = node.sources ?? []
  const primary = node.primarySource ?? null
  const hasExpired = sources.some((source) => isExpiredSource(source))

  if (sources.length === 0 && !primary) {
    return (
      <p className="rounded-lg border border-border bg-muted/20 p-4 text-sm text-muted-foreground">
        {t("No sources linked to this node.")}
      </p>
    )
  }

  return (
    <div className="space-y-3">
      {primary ? (
        <section className="rounded-lg border border-border bg-muted/20 p-3">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="text-sm font-semibold">{t("Primary source")}</h3>
            <Badge variant="secondary">{sourceCategoryLabel(primary.category)}</Badge>
          </div>
          <p className="mt-1 break-words text-sm font-medium">{primary.name}</p>
          <a
            href={`#sources?source=${encodeURIComponent(primary.id)}`}
            className="mt-1 inline-flex text-xs font-medium text-primary hover:underline underline-offset-4"
          >
            {t("View source")}
          </a>
          <dl className="mt-2 grid grid-cols-2 gap-2 text-sm">
            <DetailItem label={t("Kind")} value={sourceKindLabel(primary.kind)} />
            <DetailItem
              label={t("Expires")}
              value={primary.expiresAt ? formatDate(primary.expiresAt) : "—"}
            />
          </dl>
        </section>
      ) : null}

      <section className="rounded-lg border border-border bg-muted/20 p-3">
        <h3 className="text-sm font-semibold">{t("All sources")}</h3>
        {sources.length === 0 ? (
          <p className="mt-2 text-sm text-muted-foreground">{t("No sources linked to this node.")}</p>
        ) : (
          <ul className="mt-1 divide-y divide-border">
            {sources.map((source) => {
              const expired = isExpiredSource(source)
              const isPrimary = primary?.id === source.id
              const meta = [
                sourceKindLabel(source.kind),
                sourceCategoryLabel(source.category),
                `${t("Last seen")}: ${formatDate(source.lastSeenAt)}`,
                source.expiresAt ? t("expires {date}", { date: formatDate(source.expiresAt) }) : "",
              ]
                .filter(Boolean)
                .join(" · ")
              return (
                <li key={source.id} className="py-2.5 first:pt-0 last:pb-0">
                  <div className="flex flex-wrap items-start justify-between gap-2">
                    <div className="min-w-0 flex-1">
                      <p className="flex min-w-0 items-center gap-2 text-sm font-medium">
                        <span className="truncate" title={source.name}>{source.name}</span>
                        {isPrimary ? <Badge variant="outline">{t("Primary")}</Badge> : null}
                      </p>
                      <p className="mt-0.5 text-xs text-muted-foreground">{meta}</p>
                      <a
                        href={`#sources?source=${encodeURIComponent(source.id)}`}
                        className="mt-1 inline-flex text-xs font-medium text-primary hover:underline underline-offset-4"
                      >
                        {t("View source")}
                      </a>
                    </div>
                    {expired ? (
                      <Badge variant="outline" className="badge-warning shrink-0">
                        <AlertTriangle />
                        {t("Expired")}
                      </Badge>
                    ) : (
                      <Badge
                        variant="outline"
                        className={source.active ? "badge-success shrink-0" : "shrink-0 border-border text-muted-foreground"}
                      >
                        {source.active ? t("Active") : t("Inactive")}
                      </Badge>
                    )}
                  </div>
                </li>
              )
            })}
          </ul>
        )}
        {hasExpired ? (
          <p className="mt-2 text-xs text-muted-foreground">
            {t("Expired — availability is unchanged.")}
          </p>
        ) : null}
      </section>
    </div>
  )
}

function muxLabel(mux?: NodeMux) {
  if (!mux || mux.enabled == null) return "—"
  if (!mux.enabled) return t("Disabled")
  return [
    t("Enabled"),
    mux.protocol ?? "",
    mux.maxStreams == null ? "" : String(mux.maxStreams),
  ]
    .filter(Boolean)
    .join(" · ")
}

function isExpiredSource(source: NodeSourceRef) {
  if (!source.active || !source.expiresAt) return false
  const expiresAt = new Date(source.expiresAt).getTime()
  return !Number.isNaN(expiresAt) && expiresAt < Date.now()
}

function DetailItem({
  label,
  value,
  mono,
  children,
}: {
  label: string
  value?: string
  mono?: boolean
  children?: ReactNode
}) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className={cn("mt-0.5 break-words", mono && "font-mono")}>{children ?? value ?? "—"}</dd>
    </div>
  )
}

interface ExitProbeEntry {
  probe?: ProbeResult
  probeError?: string
}

function checkData(
  results: Record<string, InspectionCheckResult> | undefined,
  id: InspectionCheckId,
) {
  const data = results?.[id]?.data
  return isDataRow(data) && Object.keys(data).length > 0 ? data : null
}

function identityText(value: unknown): string {
  if (value === null || value === undefined) return "—"
  if (typeof value === "boolean") return value ? t("Yes") : t("No")
  if (typeof value === "string") return value.trim() || "—"
  if (typeof value === "number") return Number.isFinite(value) ? String(value) : "—"
  if (Array.isArray(value)) return value.length ? value.map(identityText).join(", ") : "—"
  return stringifyValue(value)
}

function countryText(value: unknown): string {
  if (typeof value === "string" && isTwoLetterCode(value)) return countryLabel(value)
  return identityText(value)
}

function formatTimezoneLocalTime(timeZone: string): string {
  try {
    return new Intl.DateTimeFormat(undefined, {
      timeZone,
      dateStyle: "medium",
      timeStyle: "short",
    }).format(new Date())
  } catch {
    return ""
  }
}

function ExitIdentityView({
  entry,
  inspection,
}: {
  entry?: ExitProbeEntry
  inspection?: Inspection | null
}) {
  if (!entry) {
    return (
      <div className="space-y-2" aria-busy="true">
        <span role="status" className="sr-only">{t("Loading exit details…")}</span>
        <Skeleton className="h-4 w-56" />
        <Skeleton className="h-4 w-full" />
        <Skeleton className="h-4 w-2/3" />
      </div>
    )
  }

  const results = inspection?.results
  const ip = checkData(results, "ip_properties")
  const geo = checkData(results, "geolocation")
  const multi = checkData(results, "multi_geo")
  const local = checkData(results, "local_network")
  const connectivity = checkData(results, "connectivity")
  const cloudflare = checkData(results, "cloudflare")
  const probe = entry.probe

  const probeAsn = probe?.asn == null ? "" : `AS${probe.asn}`
  const probeIpType = probe?.ipType ?? ""
  const inspectionAsn =
    ip && ip.asn != null && String(ip.asn).trim() !== "" ? String(ip.asn) : ""
  const inspectionIpType =
    ip && ip.type != null && String(ip.type).trim() !== "" ? String(ip.type) : ""
  const asnText = inspectionAsn || probeAsn
  const ipTypeText = inspectionIpType || probeIpType
  const asnSource = inspectionAsn
    ? probeAsn
      ? t("from inspection")
      : ""
    : probeAsn
      ? t("from probe")
      : ""
  const ipTypeSource = inspectionIpType
    ? probeIpType
      ? t("from inspection")
      : ""
    : probeIpType
      ? t("from probe")
      : ""
  const hasIp = ip !== null || asnText !== "" || ipTypeText !== ""

  const coordinates =
    geo?.lat != null && geo?.lon != null
      ? `${identityText(geo.lat)}, ${identityText(geo.lon)}`
      : "—"
  const timezone = typeof geo?.tz === "string" ? geo.tz.trim() : ""
  const localTime = timezone ? formatTimezoneLocalTime(timezone) : ""
  const timezoneText = timezone ? (localTime ? `${timezone} · ${localTime}` : timezone) : "—"

  const cfDetail = cloudflare && isDataRow(cloudflare.detail) ? cloudflare.detail : null
  const cfDetailEntries = cfDetail ? Object.entries(cfDetail) : []

  const multiProviders = multi && isDataRow(multi.perProvider) ? multi.perProvider : null
  const multiRows = multiProviders
    ? Object.entries(multiProviders).filter(
        (item): item is [string, InspectionDataRow] => isDataRow(item[1]),
      )
    : []
  const mismatchText =
    multi && Array.isArray(multi.mismatch) && multi.mismatch.length > 0
      ? formatInspectionValue("multi_geo", "mismatch", multi.mismatch)
      : ""

  const connectivityTargets =
    connectivity && isDataRow(connectivity.perTarget) ? connectivity.perTarget : null
  const connectivityRows = connectivityTargets
    ? Object.entries(connectivityTargets).filter(
        (item): item is [string, InspectionDataRow] => isDataRow(item[1]),
      )
    : []

  const inspectionAt = inspection?.completedAt ?? inspection?.createdAt
  const hasProbeMeta = Boolean(
    probe && (probe.exitIp || probe.country || probe.asn != null || probe.ipType),
  )
  const hasAny =
    hasIp || Boolean(geo) || Boolean(multi) || Boolean(local) ||
    Boolean(connectivity) || Boolean(cloudflare) || hasProbeMeta

  if (!hasAny) {
    return (
      <div className="space-y-2">
        {entry.probeError ? (
          <p role="alert" className="text-sm text-destructive">{entry.probeError}</p>
        ) : null}
        <p className="text-sm text-muted-foreground">
          {t("No inspection or probe data for this node yet.")}
        </p>
      </div>
    )
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
        {inspectionAt ? (
          <span>
            {inspection?.completedAt ? t("Latest completed inspection") : t("Latest inspection")}
            {" · "}
            {formatDate(inspectionAt)}
          </span>
        ) : null}
        {probe ? (
          <span>
            {t("Latest probe")} · {formatDate(probe.probedAt)}
            {probe.exitIp ? ` · ${probe.exitIp}` : ""}
            {probe.country ? ` · ${countryText(probe.country)}` : ""}
            {probe.asn != null ? ` · AS${probe.asn}` : ""}
            {probe.ipType ? ` · ${probe.ipType}` : ""}
          </span>
        ) : null}
      </div>
      {entry.probeError ? (
        <p role="alert" className="text-sm text-destructive">{entry.probeError}</p>
      ) : null}

      <div className="grid gap-4">
        {hasIp ? (
          <div>
            <h4 className="text-xs font-semibold text-muted-foreground">{t("IP properties")}</h4>
            <dl className="mt-2 grid grid-cols-2 gap-2 text-sm">
              {ip ? (
                <>
                  {typeof ip.ip === "string" && ip.ip.trim() !== "" ? (
                    <DetailItem label={t("Exit IP")} value={ip.ip.trim()} mono />
                  ) : null}
                  {typeof ip.hostname === "string" && ip.hostname.trim() !== "" ? (
                    <DetailItem label={t("Hostname")} value={ip.hostname.trim()} mono />
                  ) : null}
                  {typeof ip.domain === "string" && ip.domain.trim() !== "" ? (
                    <DetailItem label={t("Domain")} value={ip.domain.trim()} mono />
                  ) : null}
                  <DetailItem label={t("ASN")} mono>
                    {asnText || "—"}
                    {asnSource ? (
                      <span className="text-xs text-muted-foreground"> · {asnSource}</span>
                    ) : null}
                  </DetailItem>
                  <DetailItem label={t("ISP")} value={identityText(ip.isp)} />
                  <DetailItem label={t("Organization")} value={identityText(ip.org)} />
                  {ip.asOrg && identityText(ip.asOrg) !== identityText(ip.org) ? (
                    <DetailItem label={t("AS organization")} value={identityText(ip.asOrg)} />
                  ) : null}
                  <DetailItem label={t("IP type")} mono>
                    {ipTypeText || "—"}
                    {ipTypeSource ? (
                      <span className="text-xs text-muted-foreground"> · {ipTypeSource}</span>
                    ) : null}
                  </DetailItem>
                  {ip.native !== undefined || ip.isBroadcast !== undefined ? (
                    <DetailItem
                      label={t("Native IP")}
                      value={formatInspectionValue(
                        "ip_properties",
                        "native",
                        ip.native ?? (ip.isBroadcast === true ? false : ip.isBroadcast === false ? true : null),
                      )}
                    />
                  ) : null}
                  {ip.isResidential !== undefined ? (
                    <DetailItem
                      label={t("Residential")}
                      value={formatInspectionValue("ip_properties", "isResidential", ip.isResidential)}
                    />
                  ) : null}
                  {typeof ip.fraudScore === "number" ? (
                    <DetailItem
                      label={t("Fraud score")}
                      value={`${Math.round(ip.fraudScore)} / 100`}
                      mono
                    />
                  ) : null}
                  <DetailItem
                    label={t("Threat")}
                    value={formatInspectionValue("ip_properties", "threat", ip.threat)}
                  />
                  <DetailItem
                    label={t("Proxy")}
                    value={formatInspectionValue("ip_properties", "proxy", ip.proxy)}
                  />
                  {(["vpn", "tor", "hosting", "relay", "mobile"] as const).map((flagKey) =>
                    ip[flagKey] !== undefined ? (
                      <DetailItem
                        key={flagKey}
                        label={t(flagKey === "vpn" ? "VPN" : flagKey === "tor" ? "Tor" : flagKey === "hosting" ? "Hosting" : flagKey === "relay" ? "Relay" : "Mobile")}
                        value={formatInspectionValue("ip_properties", flagKey, ip[flagKey])}
                      />
                    ) : null,
                  )}
                  {ip.country !== undefined ? (
                    <DetailItem label={t("Country")} value={countryText(ip.country)} />
                  ) : null}
                  {Array.isArray(ip.sources) || isDataRow(ip.sources) ? (
                    <DetailItem label={t("Providers")} mono>
                      {Object.entries(isDataRow(ip.sources) ? ip.sources : {})
                        .filter((item): item is [string, InspectionDataRow] => isDataRow(item[1]))
                        .map(([provider, row]) =>
                          `${provider}: ${typeof row.status === "string" ? row.status : "?"}`,
                        )
                        .join(" · ") || "—"}
                    </DetailItem>
                  ) : null}
                </>
              ) : (
                <>
                  {asnText ? (
                    <DetailItem label={t("ASN")} mono>
                      {asnText}
                      <span className="text-xs text-muted-foreground"> · {t("from probe")}</span>
                    </DetailItem>
                  ) : null}
                  {ipTypeText ? (
                    <DetailItem label={t("IP type")} mono>
                      {ipTypeText}
                      <span className="text-xs text-muted-foreground"> · {t("from probe")}</span>
                    </DetailItem>
                  ) : null}
                </>
              )}
            </dl>
          </div>
        ) : null}

        {geo ? (
          <div>
            <h4 className="text-xs font-semibold text-muted-foreground">{t("Geolocation")}</h4>
            <dl className="mt-2 grid grid-cols-2 gap-2 text-sm">
              <DetailItem label={t("Country")} value={countryText(geo.country)} />
              {typeof geo.countryName === "string" && geo.countryName.trim() !== "" ? (
                <DetailItem label={t("Country name")} value={geo.countryName.trim()} />
              ) : null}
              <DetailItem label={t("Region")} value={identityText(geo.region)} />
              <DetailItem label={t("City")} value={identityText(geo.city)} />
              {typeof geo.postalCode === "string" && geo.postalCode.trim() !== "" ? (
                <DetailItem label={t("Postal code")} value={geo.postalCode.trim()} mono />
              ) : null}
              <DetailItem label={t("Coordinates")} value={coordinates} mono />
              <DetailItem label={t("Timezone")} value={timezoneText} mono />
              <DetailItem label={t("Continent")} value={identityText(geo.continent)} />
            </dl>
          </div>
        ) : null}

        {local ? (
          <div>
            <h4 className="text-xs font-semibold text-muted-foreground">{t("Local network")}</h4>
            <dl className="mt-2 grid grid-cols-2 gap-2 text-sm">
              <DetailItem label={t("Visible IP")} value={identityText(local.visibleIp)} mono />
              <DetailItem label={t("IP version")} value={identityText(local.ipVersion)} />
              <DetailItem label={t("Protocol")} value={identityText(local.protocol)} />
              <DetailItem label={t("TLS")} value={identityText(local.tls)} />
              <DetailItem label={t("WARP")} value={identityText(local.warp)} />
              <DetailItem label={t("Cloudflare colo")} value={identityText(local.cfNode)} mono />
              {typeof local.cfLoc === "string" && local.cfLoc.trim() !== "" ? (
                <DetailItem label={t("Cloudflare country")} value={countryText(local.cfLoc)} />
              ) : null}
              {typeof local.http === "string" && local.http.trim() !== "" ? (
                <DetailItem label={t("HTTP")} value={local.http.trim()} mono />
              ) : null}
              {typeof local.sni === "string" && local.sni.trim() !== "" ? (
                <DetailItem label={t("SNI")} value={local.sni.trim()} mono />
              ) : null}
            </dl>
          </div>
        ) : null}

        {cloudflare ? (
          <div>
            <h4 className="text-xs font-semibold text-muted-foreground">{t("Cloudflare")}</h4>
            <dl className="mt-2 grid grid-cols-2 gap-2 text-sm">
              <DetailItem
                label={t("Via Cloudflare")}
                value={formatInspectionValue("cloudflare", "viaCf", cloudflare.viaCf)}
              />
              <DetailItem label={t("CF-Ray region")} value={identityText(cloudflare.cfRayRegion)} mono />
              <DetailItem label={t("Cache status")} value={identityText(cloudflare.cacheStatus)} />
              <DetailItem label={t("Server")} value={identityText(cloudflare.server)} />
            </dl>
            {cfDetailEntries.length > 0 ? (
              <dl className="mt-2 grid gap-x-3 gap-y-1 text-xs sm:grid-cols-2">
                {cfDetailEntries.map(([key, value]) => (
                  <div key={key} className="flex min-w-0 gap-1.5">
                    <dt className="shrink-0 font-mono text-muted-foreground">{key}</dt>
                    <dd className="min-w-0 break-words font-mono">
                      {formatInspectionValue("cloudflare", key, value)}
                    </dd>
                  </div>
                ))}
              </dl>
            ) : null}
          </div>
        ) : null}

        {multi ? (
          <div>
            <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
              <h4 className="text-xs font-semibold text-muted-foreground">{t("Multi-source geo")}</h4>
              <span className="text-xs text-muted-foreground">
                {t("Agreement")}: {formatInspectionValue("multi_geo", "agreement", multi.agreement)}
                {mismatchText ? ` · ${t("Mismatch")}: ${mismatchText}` : ""}
              </span>
            </div>
            {multiRows.length > 0 ? (
              <div className="mt-2 overflow-x-auto">
                <table className="w-full min-w-[360px] border-collapse text-left text-xs" aria-label={t("Multi-source geo")}>
                  <thead>
                    <tr className="border-b text-muted-foreground">
                      <th scope="col" className="py-1 pr-3 font-medium">{t("Provider")}</th>
                      <th scope="col" className="py-1 pr-3 font-medium">{t("Country")}</th>
                      <th scope="col" className="py-1 font-medium">{t("Status")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {multiRows.map(([provider, row]) => (
                      <tr key={provider} className="border-b last:border-b-0">
                        <td className="py-1.5 pr-3 font-mono">{provider}</td>
                        <td className="py-1.5 pr-3">
                          {formatInspectionValue("multi_geo", "country", row.country)}
                        </td>
                        <td className="py-1.5">
                          <InspectionStatusBadge status={normalizeInspectionStatus(row.status)} />
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : (
              <p className="mt-2 text-sm text-muted-foreground">—</p>
            )}
          </div>
        ) : null}

        {connectivity ? (
          <div>
            <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
              <h4 className="text-xs font-semibold text-muted-foreground">{t("Connectivity")}</h4>
              <span className="text-xs text-muted-foreground">
                {t("Reachable")}: {identityText(connectivity.reachable)}/{identityText(connectivity.total)}
              </span>
            </div>
            {connectivityRows.length > 0 ? (
              <div className="mt-2 overflow-x-auto">
                <table className="w-full min-w-[360px] border-collapse text-left text-xs" aria-label={t("Connectivity")}>
                  <thead>
                    <tr className="border-b text-muted-foreground">
                      <th scope="col" className="py-1 pr-3 font-medium">{t("Target")}</th>
                      <th scope="col" className="py-1 pr-3 font-medium">{t("Status")}</th>
                      <th scope="col" className="py-1 font-medium">{t("Latency")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {connectivityRows.map(([target, row]) => (
                      <tr key={target} className="border-b last:border-b-0">
                        <td className="py-1.5 pr-3 font-mono">{target}</td>
                        <td className="py-1.5 pr-3">
                          <InspectionStatusBadge status={normalizeInspectionStatus(row.status)} />
                          {typeof row.httpStatus === "number" ? (
                            <span className="ml-1.5 font-mono text-muted-foreground">
                              HTTP {row.httpStatus}
                            </span>
                          ) : null}
                        </td>
                        <td className="py-1.5 font-mono tabular-nums">
                          {formatLatency(typeof row.latencyMs === "number" ? row.latencyMs : undefined)}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : (
              <p className="mt-2 text-sm text-muted-foreground">—</p>
            )}
          </div>
        ) : null}
      </div>
    </div>
  )
}
