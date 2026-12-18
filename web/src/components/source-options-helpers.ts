export const SOURCE_PROTOCOLS = [
  "http",
  "https",
  "socks5",
  "ss",
  "vmess",
  "vless",
  "trojan",
  "hysteria2",
  "tuic",
  "anytls",
] as const

export const SOURCE_SCHEDULE_PRESETS = [
  { label: "Every 30 minutes", seconds: 1800 },
  { label: "Every hour", seconds: 3600 },
  { label: "Every 6 hours", seconds: 21600 },
  { label: "Every 12 hours", seconds: 43200 },
  { label: "Daily", seconds: 86400 },
  { label: "Weekly", seconds: 604800 },
] as const

export interface SourceHeaderRow {
  id: string
  key: string
  value: string
}

export interface SourceNameReplacementRow {
  id: string
  pattern: string
  replacement: string
}

export interface SourceOptionsDraft {
  scheduleEnabled: boolean
  refreshInterval: string
  refreshCron: string
  userAgent: string
  headers: SourceHeaderRow[]
  note: string
  nameFilter: string
  nameExclude: string
  protocolAllow: string[]
  protocolDeny: string[]
  logo: string
  groupName: string
  parseUsage: boolean
  insecureTls: boolean
  recheckAfterRefresh: boolean
  autoCountry: boolean
  nameReplacements: SourceNameReplacementRow[]
  uniqueNames: boolean
  useProxy: boolean
  proxyNodeId: string
}

let headerRowID = 0
export function newHeaderRow(key = "", value = ""): SourceHeaderRow {
  headerRowID += 1
  return { id: `header-${headerRowID}`, key, value }
}

let replacementRowID = 0
export function newReplacementRow(pattern = "", replacement = ""): SourceNameReplacementRow {
  replacementRowID += 1
  return { id: `replacement-${replacementRowID}`, pattern, replacement }
}

export function sourceNameReplacements(
  rows: SourceNameReplacementRow[],
): Array<{ pattern: string; replacement: string }> {
  return rows
    .filter((row) => row.pattern.trim() !== "")
    .map((row) => ({ pattern: row.pattern.trim(), replacement: row.replacement }))
}

export function createSourceOptionsDraft(source?: {
  refreshIntervalSec?: number
  refreshCron?: string
  scheduleEnabled?: boolean
  userAgent?: string
  headers?: Record<string, string>
  note?: string
  nameFilter?: string
  nameExclude?: string
  protocolAllow?: string[]
  protocolDeny?: string[]
  logo?: string
  groupName?: string
  parseUsage?: boolean
  insecureTls?: boolean
  recheckAfterRefresh?: boolean
  autoCountry?: boolean
  nameReplacements?: Array<{ pattern: string; replacement: string }>
  uniqueNames?: boolean
  proxyNodeId?: string
}): SourceOptionsDraft {
  const headers = Object.entries(source?.headers ?? {}).map(([key, value]) =>
    newHeaderRow(key, value),
  )
  return {
    scheduleEnabled: source?.scheduleEnabled ?? true,
    refreshInterval: String(source?.refreshIntervalSec ?? 3600),
    refreshCron: source?.refreshCron ?? "",
    userAgent: source?.userAgent ?? "",
    headers: headers.length > 0 ? headers : [],
    note: source?.note ?? "",
    nameFilter: source?.nameFilter ?? "",
    nameExclude: source?.nameExclude ?? "",
    protocolAllow: source?.protocolAllow ?? [],
    protocolDeny: source?.protocolDeny ?? [],
    logo: source?.logo ?? "",
    groupName: source?.groupName ?? "",
    parseUsage: source?.parseUsage ?? true,
    insecureTls: source?.insecureTls ?? false,
    recheckAfterRefresh: source?.recheckAfterRefresh ?? false,
    autoCountry: source?.autoCountry ?? false,
    nameReplacements: (source?.nameReplacements ?? []).map((item) => newReplacementRow(item.pattern, item.replacement)),
    uniqueNames: source?.uniqueNames ?? false,
    useProxy: Boolean(source?.proxyNodeId),
    proxyNodeId: source?.proxyNodeId ?? "",
  }
}

export function sourceHeadersObject(rows: SourceHeaderRow[]): Record<string, string> {
  const out: Record<string, string> = {}
  for (const row of rows) {
    const key = row.key.trim()
    const value = row.value.trim()
    if (!key && !value) continue
    if (!key) continue
    out[key] = value
  }
  return out
}
