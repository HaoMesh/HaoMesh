import { useMemo, useState } from "react"
import {
  ArrowRight,
  Code2,
  Download,
  Filter,
  List,
  Search,
  ShieldCheck,
  Sparkles,
} from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import type { Share, ShareFormat } from "@/lib/api"
import { useI18n } from "@/lib/i18n"
import { cn } from "@/lib/utils"

export interface ParsedShareNode {
  index: number
  name: string
  protocol: string
  endpoint: string
}

function safeDecodeBase64(input: string): string {
  const cleaned = input.replace(/\s+/g, "")
  if (!cleaned) return ""
  try {
    const normalized = cleaned.replace(/-/g, "+").replace(/_/g, "/")
    const pad = normalized.length % 4 === 0 ? "" : "=".repeat(4 - (normalized.length % 4))
    const bin = window.atob(normalized + pad)
    const bytes = Uint8Array.from(bin, (ch) => ch.charCodeAt(0))
    return new TextDecoder("utf-8", { fatal: false }).decode(bytes)
  } catch {
    return input
  }
}

function parseUriLine(rawLine: string, index: number): ParsedShareNode | null {
  const line = rawLine.trim()
  if (!line || line.startsWith("#")) return null
  const schemeIdx = line.indexOf("://")
  if (schemeIdx <= 0) return null
  const protocol = line.slice(0, schemeIdx).toLowerCase()
  const rest = line.slice(schemeIdx + 3)

  if (protocol === "vmess") {
    const decoded = safeDecodeBase64(rest)
    try {
      const obj = JSON.parse(decoded) as Record<string, unknown>
      const name = String(obj.ps || obj.add || `vmess-${index + 1}`)
      const host = String(obj.add || "")
      const port = obj.port != null ? `:${String(obj.port)}` : ""
      return {
        index: index + 1,
        name,
        protocol: "vmess",
        endpoint: host ? `${host}${port}` : "—",
      }
    } catch {
      // Fall through to generic URI parser.
    }
  }

  let name = ""
  const hashIdx = rest.lastIndexOf("#")
  const mainPart = hashIdx >= 0 ? rest.slice(0, hashIdx) : rest
  if (hashIdx >= 0) {
    const frag = rest.slice(hashIdx + 1)
    try {
      name = decodeURIComponent(frag)
    } catch {
      name = frag
    }
  }

  const withoutQuery = mainPart.split("?")[0]
  const atIdx = withoutQuery.lastIndexOf("@")
  const hostPart = (atIdx >= 0 ? withoutQuery.slice(atIdx + 1) : withoutQuery).split("/")[0]

  return {
    index: index + 1,
    name: name.trim() || hostPart || `${protocol}-${index + 1}`,
    protocol,
    endpoint: hostPart || "—",
  }
}

function parseClashYaml(content: string): ParsedShareNode[] {
  const lines = content.split(/\r?\n/)
  const nodes: ParsedShareNode[] = []
  let inProxies = false
  let current: Partial<ParsedShareNode> & { server?: string; port?: string } | null = null

  const flush = () => {
    if (!current || (!current.name && !current.server)) return
    nodes.push({
      index: nodes.length + 1,
      name: current.name || current.server || `proxy-${nodes.length + 1}`,
      protocol: (current.protocol || "proxy").toLowerCase(),
      endpoint: current.server
        ? `${current.server}${current.port ? `:${current.port}` : ""}`
        : "—",
    })
    current = null
  }

  const unquote = (v: string) =>
    v.trim().replace(/^["'](.*)["']$/, "$1").trim()

  for (const raw of lines) {
    const trimmed = raw.trim()
    if (!trimmed || trimmed.startsWith("#")) continue
    if (/^proxies:\s*$/.test(trimmed)) {
      inProxies = true
      continue
    }
    if (inProxies && /^[^\s-]/.test(raw)) {
      flush()
      inProxies = false
      continue
    }
    if (!inProxies) continue

    // Inline flow-style YAML proxy: - { name: ..., type: ..., server: ..., port: ... }
    if (trimmed.startsWith("- {")) {
      flush()
      const nameMatch = trimmed.match(/name:\s*([^,}]+)/)
      const typeMatch = trimmed.match(/type:\s*([^,}]+)/)
      const serverMatch = trimmed.match(/server:\s*([^,}]+)/)
      const portMatch = trimmed.match(/port:\s*([^,}]+)/)
      current = {
        name: nameMatch ? unquote(nameMatch[1]) : undefined,
        protocol: typeMatch ? unquote(typeMatch[1]) : undefined,
        server: serverMatch ? unquote(serverMatch[1]) : undefined,
        port: portMatch ? unquote(portMatch[1]) : undefined,
      }
      flush()
      continue
    }

    if (trimmed.startsWith("- ")) {
      flush()
      current = {}
      const rest = trimmed.slice(2)
      const sep = rest.indexOf(":")
      if (sep > 0) {
        const k = rest.slice(0, sep).trim()
        const v = unquote(rest.slice(sep + 1))
        if (k === "name") current.name = v
        else if (k === "type") current.protocol = v
        else if (k === "server") current.server = v
        else if (k === "port") current.port = v
      }
      continue
    }

    if (current) {
      const sep = trimmed.indexOf(":")
      if (sep > 0) {
        const k = trimmed.slice(0, sep).trim()
        const v = unquote(trimmed.slice(sep + 1))
        if (k === "name") current.name = v
        else if (k === "type") current.protocol = v
        else if (k === "server") current.server = v
        else if (k === "port") current.port = v
      }
    }
  }
  flush()
  return nodes
}

function parseSingboxJson(content: string): ParsedShareNode[] {
  try {
    const parsed = JSON.parse(content) as {
      outbounds?: Array<Record<string, unknown>>
    }
    const skip = new Set(["selector", "urltest", "direct", "block", "dns"])
    const nodes: ParsedShareNode[] = []
    for (const ob of parsed.outbounds ?? []) {
      const type = String(ob.type || "").toLowerCase()
      if (!type || skip.has(type)) continue
      const server = ob.server ? String(ob.server) : ""
      const port = ob.server_port != null ? `:${String(ob.server_port)}` : ""
      nodes.push({
        index: nodes.length + 1,
        name: String(ob.tag || server || `${type}-${nodes.length + 1}`),
        protocol: type,
        endpoint: server ? `${server}${port}` : "—",
      })
    }
    return nodes
  } catch {
    return []
  }
}

function parseSurgeIni(content: string): ParsedShareNode[] {
  const lines = content.split(/\r?\n/)
  const nodes: ParsedShareNode[] = []
  let inProxy = false
  for (const raw of lines) {
    const trimmed = raw.trim()
    if (!trimmed || trimmed.startsWith("#") || trimmed.startsWith(";")) continue
    if (trimmed.startsWith("[") && trimmed.endsWith("]")) {
      inProxy = trimmed.toLowerCase() === "[proxy]"
      continue
    }
    if (!inProxy) continue
    const eq = trimmed.indexOf("=")
    if (eq <= 0) continue
    const name = trimmed.slice(0, eq).trim()
    const rest = trimmed.slice(eq + 1).trim()
    const parts = rest.split(",").map((part) => part.trim())
    const protocol = (parts[0] || "proxy").toLowerCase()
    if (protocol === "direct" || protocol === "reject" || protocol === "reject-tinygif") {
      continue
    }
    const server = parts[1] || ""
    const port = parts[2] || ""
    nodes.push({
      index: nodes.length + 1,
      name: name || server || `proxy-${nodes.length + 1}`,
      protocol,
      endpoint: server ? `${server}${port ? `:${port}` : ""}` : "—",
    })
  }
  return nodes
}

function parseRenderedShareNodes(
  content: string,
  format: ShareFormat,
): ParsedShareNode[] {
  if (!content.trim()) return []
  const effective = format === "auto" ? "clash" : format
  if (effective === "clash") return parseClashYaml(content)
  if (effective === "singbox") return parseSingboxJson(content)
  if (effective === "surge") return parseSurgeIni(content)
  const text =
    effective === "base64" || effective === "v2ray"
      ? safeDecodeBase64(content)
      : content
  return text
    .split(/\r?\n/)
    .map((line, index) => parseUriLine(line, index))
    .filter((item): item is ParsedShareNode => item !== null)
}

function fileExtensionForFormat(format: ShareFormat): string {
  const effective = format === "auto" ? "clash" : format
  if (effective === "clash") return "yaml"
  if (effective === "singbox") return "json"
  if (effective === "surge") return "conf"
  return "txt"
}

function formatByteCount(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`
}

export function SharePreviewWorkbench({
  share,
  effectiveFormat,
  formatLabel,
  content,
  loading,
  error,
}: {
  share: Share
  effectiveFormat?: ShareFormat
  formatLabel: string
  content: string
  loading: boolean
  error: string | null
}) {
  const { t } = useI18n()
  const [tab, setTab] = useState<"nodes" | "raw">("nodes")
  const [search, setSearch] = useState("")
  const [protoFilter, setProtoFilter] = useState<string>("all")
  const renderFormat = effectiveFormat ?? share.format

  const parsedNodes = useMemo(
    () => parseRenderedShareNodes(content, renderFormat),
    [content, renderFormat],
  )

  const protocolCounts = useMemo(() => {
    const map = new Map<string, number>()
    for (const node of parsedNodes) {
      map.set(node.protocol, (map.get(node.protocol) ?? 0) + 1)
    }
    return [...map.entries()].sort((a, b) => b[1] - a[1])
  }, [parsedNodes])

  const filteredNodes = useMemo(() => {
    const needle = search.trim().toLowerCase()
    return parsedNodes.filter((node) => {
      if (protoFilter !== "all" && node.protocol !== protoFilter) return false
      if (needle) {
        const hay = `${node.name} ${node.protocol} ${node.endpoint}`.toLowerCase()
        if (!hay.includes(needle)) return false
      }
      return true
    })
  }, [parsedNodes, protoFilter, search])

  const byteSize = useMemo(() => new TextEncoder().encode(content).length, [content])
  const lineCount = useMemo(
    () => (content ? content.split(/\r?\n/).length : 0),
    [content],
  )

  const handleDownload = () => {
    if (!content) return
    const ext = fileExtensionForFormat(renderFormat)
    const safeName = share.name.replace(/[^a-zA-Z0-9._-]+/g, "-").replace(/^-|-$/g, "") || "share"
    const blob = new Blob([content], { type: "text/plain;charset=utf-8" })
    const url = URL.createObjectURL(blob)
    const link = document.createElement("a")
    link.href = url
    link.download = `${safeName}.${ext}`
    document.body.appendChild(link)
    link.click()
    link.remove()
    URL.revokeObjectURL(url)
  }

  return (
    <div className="space-y-3 py-3">
      {/* Sub-Store style 3-stage delivery pipeline */}
      <div className="grid grid-cols-1 gap-2 rounded-xl border border-border bg-muted/25 p-2.5 sm:grid-cols-[1fr_auto_1fr_auto_1fr] sm:items-center">
        <div className="min-w-0 rounded-lg border border-border bg-card px-2.5 py-2">
          <p className="flex items-center gap-1 text-[10px] font-medium uppercase tracking-wide text-muted-foreground">
            <Filter className="size-3 text-primary" aria-hidden="true" />
            <span>{t("1 · Selector")}</span>
          </p>
          <p
            className="mt-1 truncate font-mono text-xs text-foreground"
            title={share.expression?.trim() || t("all visible nodes")}
          >
            {share.expression?.trim() || t("all visible nodes")}
          </p>
        </div>
        <ArrowRight className="mx-auto hidden size-4 text-muted-foreground sm:block" aria-hidden="true" />
        <div className="min-w-0 rounded-lg border border-border bg-card px-2.5 py-2">
          <p className="flex items-center gap-1 text-[10px] font-medium uppercase tracking-wide text-muted-foreground">
            <ShieldCheck className="size-3 text-status-success" aria-hidden="true" />
            <span>{t("2 · Policy guard")}</span>
          </p>
          <p className="mt-1 truncate text-xs text-foreground">
            {share.allowPaid ? t("Paid sources allowed") : t("Public/free safe mode")}
            {share.maxNodes ? ` · ≤${share.maxNodes}` : ""}
          </p>
        </div>
        <ArrowRight className="mx-auto hidden size-4 text-muted-foreground sm:block" aria-hidden="true" />
        <div className="min-w-0 rounded-lg border border-border bg-card px-2.5 py-2">
          <p className="flex items-center gap-1 text-[10px] font-medium uppercase tracking-wide text-muted-foreground">
            <Sparkles className="size-3 text-primary" aria-hidden="true" />
            <span>{t("3 · Output")}</span>
          </p>
          <p className="mt-1 truncate text-xs font-medium text-foreground">
            {formatLabel}
            {!loading && !error ? (
              <span className="ml-1.5 font-mono text-primary tabular-nums">
                ({parsedNodes.length})
              </span>
            ) : null}
          </p>
        </div>
      </div>

      {/* Mode toggle + Download */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div
          role="group"
          aria-label={t("Preview view")}
          className="inline-flex items-center rounded-md border border-border bg-muted/40 p-0.5"
        >
          <button
            type="button"
            onClick={() => setTab("nodes")}
            aria-pressed={tab === "nodes"}
            className={cn(
              "inline-flex h-7 items-center gap-1.5 rounded px-2.5 text-xs transition-colors",
              tab === "nodes"
                ? "bg-card font-medium text-foreground shadow-[var(--shadow-sm)]"
                : "text-muted-foreground hover:text-foreground",
            )}
          >
            <List className="size-3.5" aria-hidden="true" />
            <span>
              {t("Rendered nodes")} ({parsedNodes.length})
            </span>
          </button>
          <button
            type="button"
            onClick={() => setTab("raw")}
            aria-pressed={tab === "raw"}
            className={cn(
              "inline-flex h-7 items-center gap-1.5 rounded px-2.5 text-xs transition-colors",
              tab === "raw"
                ? "bg-card font-medium text-foreground shadow-[var(--shadow-sm)]"
                : "text-muted-foreground hover:text-foreground",
            )}
          >
            <Code2 className="size-3.5" aria-hidden="true" />
            <span>{t("Raw config")}</span>
          </button>
        </div>

        <div className="flex items-center gap-2 text-xs text-muted-foreground">
          {content ? (
            <span className="tabular-nums">
              {t("{lines} lines · {size}", {
                lines: lineCount.toLocaleString(),
                size: formatByteCount(byteSize),
              })}
            </span>
          ) : null}
          <Button
            type="button"
            variant="outline"
            size="xs"
            onClick={handleDownload}
            disabled={loading || !content}
          >
            <Download className="size-3.5" aria-hidden="true" />
            {t("Download")}
          </Button>
        </div>
      </div>

      {/* Body */}
      {loading ? (
        <div className="space-y-2 rounded-lg border bg-muted/30 p-4" aria-busy="true">
          <span role="status" className="sr-only">
            {t("Loading preview")}
          </span>
          {Array.from({ length: 7 }).map((_, index) => (
            <Skeleton key={index} className="h-5 w-full" />
          ))}
        </div>
      ) : error ? (
        <p role="alert" className="rounded-lg border border-destructive/30 bg-destructive/5 p-4 text-sm text-destructive">
          {error}
        </p>
      ) : tab === "nodes" ? (
        <div className="space-y-2">
          {parsedNodes.length > 0 ? (
            <div className="flex flex-wrap items-center gap-2">
              <div className="relative min-w-44 flex-1">
                <Search
                  className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground"
                  aria-hidden="true"
                />
                <Input
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  placeholder={t("Filter rendered nodes…")}
                  aria-label={t("Filter rendered nodes")}
                  className="h-8 pl-8 text-xs"
                />
              </div>
              <div className="flex flex-wrap items-center gap-1">
                <button
                  type="button"
                  onClick={() => setProtoFilter("all")}
                  aria-pressed={protoFilter === "all"}
                  className={cn(
                    "rounded-full border px-2 py-0.5 text-[11px] transition-colors",
                    protoFilter === "all"
                      ? "border-primary/40 bg-primary/10 font-medium text-primary"
                      : "border-border bg-background text-muted-foreground hover:bg-muted",
                  )}
                >
                  {t("All")} ({parsedNodes.length})
                </button>
                {protocolCounts.map(([proto, count]) => (
                  <button
                    key={proto}
                    type="button"
                    onClick={() =>
                      setProtoFilter((cur) => (cur === proto ? "all" : proto))
                    }
                    aria-pressed={protoFilter === proto}
                    className={cn(
                      "rounded-full border px-2 py-0.5 font-mono text-[11px] uppercase transition-colors",
                      protoFilter === proto
                        ? "border-primary/40 bg-primary/10 font-medium text-primary"
                        : "border-border bg-background text-muted-foreground hover:bg-muted",
                    )}
                  >
                    {proto} {count}
                  </button>
                ))}
              </div>
            </div>
          ) : null}

          <div className="max-h-[46vh] overflow-auto rounded-lg border border-border bg-card">
            {filteredNodes.length === 0 ? (
              <p className="py-10 text-center text-xs text-muted-foreground">
                {parsedNodes.length === 0
                  ? t("No proxy nodes matched this share configuration.")
                  : t("No rendered nodes match your search.")}
              </p>
            ) : (
              <ul className="divide-y divide-border/60">
                {filteredNodes.map((node) => (
                  <li
                    key={`${node.index}-${node.name}`}
                    className="flex items-center justify-between gap-3 px-3 py-2 text-xs hover:bg-muted/30"
                  >
                    <div className="flex min-w-0 items-center gap-2.5">
                      <span className="w-6 shrink-0 text-right font-mono text-[11px] tabular-nums text-muted-foreground">
                        #{node.index}
                      </span>
                      <Badge
                        variant="outline"
                        className="shrink-0 font-mono text-[10px] uppercase"
                      >
                        {node.protocol}
                      </Badge>
                      <span className="truncate font-medium text-foreground" title={node.name}>
                        {node.name}
                      </span>
                    </div>
                    <span
                      className="max-w-48 shrink-0 truncate font-mono text-[11px] text-muted-foreground"
                      title={node.endpoint}
                    >
                      {node.endpoint}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </div>
      ) : (
        <div className="max-h-[52vh] min-h-40 overflow-auto rounded-lg border bg-muted/40">
          <pre className="whitespace-pre p-4 font-mono text-xs leading-relaxed">
            {content || t("(empty config)")}
          </pre>
        </div>
      )}
    </div>
  )
}
