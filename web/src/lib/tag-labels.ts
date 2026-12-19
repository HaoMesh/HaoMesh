import { COUNTRY_COORDS } from "./geo-regions.ts"
import { getActiveLanguage } from "./i18n-core.ts"

type LabelMap = Record<string, string>

const LABELS_ZH: Record<string, LabelMap> = {
  cap: {
    ai: "AI 解锁", openai: "OpenAI / ChatGPT", chatgpt: "ChatGPT", claude: "Claude",
    gemini: "Gemini", copilot: "Copilot", grok: "Grok", perplexity: "Perplexity",
    mistral: "Mistral", poe: "Poe", muse: "Muse.ai", emby: "Emby / Plex",
    streaming: "流媒体解锁", netflix: "Netflix", disney: "Disney+", youtube: "YouTube",
    tiktok: "TikTok", baha: "巴哈姆特", spotify: "Spotify",
  },
  role: { landing: "落地节点", relay: "中转节点", backup: "备用节点" },
  line: {
    iplc: "IPLC / IEPL 专线", cn2: "CN2 GIA", bgp: "BGP 多线", residential: "住宅家宽",
    datacenter: "机房 IP", mobile: "移动 IP", fast: "低延迟 (<150ms)",
    "low-rate": "低倍率省流", "high-rate": "高倍率",
  },
  risk: { low: "低风险 IP", mid: "中风险 IP", high: "高风险 IP" },
  hint: {
    ai: "AI 服务", openai: "OpenAI / ChatGPT", chatgpt: "ChatGPT", claude: "Claude",
    gemini: "Gemini", copilot: "Copilot", grok: "Grok", streaming: "流媒体",
    netflix: "Netflix", disney: "Disney+", youtube: "YouTube", tiktok: "TikTok", spotify: "Spotify",
  },
  iptype: {
    residential: "住宅 IP", business: "商业 IP", datacenter: "机房 IP", hosting: "托管 IP",
    mobile: "移动 IP", education: "教育网 IP", government: "政府 IP", military: "军事 IP",
    library: "图书馆 IP", cdn: "CDN IP", anycast: "任播 IP",
  },
  vis: { private: "私有节点", public: "公开节点", shared: "共享节点" },
  anon: { anonymous: "匿名池 · 匿名节点", elite: "匿名池 · 精英节点", transparent: "匿名池 · 透明节点" },
  latencyband: { fast: "延迟档 · 快", mid: "延迟档 · 中", slow: "延迟档 · 慢" },
  flag: { cn_blocked: "中国大陆阻断", risk_blocked: "假健康隔离", blocked: "已阻断" },
  promoted: { mainstream: "主力稳定区" },
}

const LABELS_EN: Record<string, LabelMap> = {
  cap: {
    ai: "AI unlock", openai: "OpenAI / ChatGPT", chatgpt: "ChatGPT", claude: "Claude",
    gemini: "Gemini", copilot: "Copilot", grok: "Grok", perplexity: "Perplexity",
    mistral: "Mistral", poe: "Poe", muse: "Muse.ai", emby: "Emby / Plex",
    streaming: "Streaming unlock", netflix: "Netflix", disney: "Disney+", youtube: "YouTube",
    tiktok: "TikTok", baha: "Bahamut", spotify: "Spotify",
  },
  role: { landing: "Landing node", relay: "Relay node", backup: "Backup node" },
  line: {
    iplc: "IPLC / IEPL", cn2: "CN2 GIA", bgp: "BGP multi-homing", residential: "Residential broadband",
    datacenter: "Datacenter IP", mobile: "Mobile IP", fast: "Low latency (<150ms)",
    "low-rate": "Low rate", "high-rate": "High rate",
  },
  risk: { low: "Low-risk IP", mid: "Medium-risk IP", high: "High-risk IP" },
  hint: {
    ai: "AI service", openai: "OpenAI / ChatGPT", chatgpt: "ChatGPT", claude: "Claude",
    gemini: "Gemini", copilot: "Copilot", grok: "Grok", streaming: "Streaming",
    netflix: "Netflix", disney: "Disney+", youtube: "YouTube", tiktok: "TikTok", spotify: "Spotify",
  },
  iptype: {
    residential: "Residential IP", business: "Business IP", datacenter: "Datacenter IP",
    hosting: "Hosting IP", mobile: "Mobile IP", education: "Education IP", government: "Government IP",
    military: "Military IP", library: "Library IP", cdn: "CDN IP", anycast: "Anycast IP",
  },
  vis: { private: "Private node", public: "Public node", shared: "Shared node" },
  anon: { anonymous: "Anonymous pool · anonymous", elite: "Anonymous pool · elite", transparent: "Anonymous pool · transparent" },
  latencyband: { fast: "Latency band · fast", mid: "Latency band · medium", slow: "Latency band · slow" },
  flag: { cn_blocked: "Blocked in mainland China", risk_blocked: "Risk blocked", blocked: "Blocked" },
  promoted: { mainstream: "Mainstream stable" },
}

const NAMESPACE_TITLES_ZH: Record<string, string> = {
  pool: "代理池", tag: "标签", src: "来源", tier: "等级",
}
const NAMESPACE_TITLES_EN: Record<string, string> = {
  pool: "Pool", tag: "Tag", src: "Source", tier: "Tier",
}

const UUID_LIKE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

/**
 * Returns true if the tag is an internal system metadata key (like `src:<uuid>`)
 * that should not be shown as raw UUID noise in tag chips.
 */
export function isInternalSystemTag(tag: string): boolean {
  const lower = tag.toLowerCase()
  if (lower.startsWith("src:")) return true
  if (lower.startsWith("vis:")) return true
  if (lower.startsWith("trust:")) return true
  if (lower.startsWith("tier:")) return true
  if (lower.startsWith("proto:")) return true
  const idx = tag.indexOf(":")
  if (idx > 0 && UUID_LIKE.test(tag.slice(idx + 1))) return true
  return false
}

/**
 * Formats a tag (`region:tw`, `cap:ai`, `role:landing`, `anon:elite`, ...) into
 * a human-readable label for the active UI language.
 *
 * UI rule: never render a raw `namespace:value` machine key as visible text.
 * Internal identifiers belong in tooltips/titles/API values, not in labels.
 */
export function formatTagLabel(tag: string, lang = getActiveLanguage()): string {
  const trimmed = tag.trim()
  if (!trimmed) return trimmed
  const colonIdx = trimmed.indexOf(":")
  if (colonIdx <= 0) return trimmed
  const ns = trimmed.slice(0, colonIdx).toLowerCase()
  const val = trimmed.slice(colonIdx + 1).trim()
  const valLower = val.toLowerCase()
  const zh = lang === "zh"

  if (ns === "region" || ns === "country") {
    const code = val.toUpperCase()
    const geo = COUNTRY_COORDS[code]
    if (zh) return geo ? `${geo.zhName} (${code})` : code
    return geo ? `${geo.name} (${code})` : code
  }

  // Explicit `tag:namespace:value` (legacy/compat) delegates to the same label map.
  if (ns === "tag" && val.includes(":")) return formatTagLabel(val, lang)

  const mapped = (zh ? LABELS_ZH[ns] : LABELS_EN[ns])?.[valLower]
  if (mapped) return mapped

  if (ns === "trust") {
    return zh ? `可信 ${val.toUpperCase()}` : `Trust ${val.toUpperCase()}`
  }
  if (ns === "proto") {
    return val.toUpperCase()
  }
  if (ns === "src") {
    if (UUID_LIKE.test(val)) return zh ? "来源绑定" : "Source binding"
    return val
  }
  if (ns === "pool") {
    const title = zh ? NAMESPACE_TITLES_ZH[ns] : NAMESPACE_TITLES_EN[ns]
    return `${title} · ${val}`
  }
  // Unknown custom namespace: prefix with a neutral label rather than showing
  // the raw machine identifier alone; the raw key remains available in title.
  return zh ? `自定义标签 · ${val}` : `Custom tag · ${val}`
}