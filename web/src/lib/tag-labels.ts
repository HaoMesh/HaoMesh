import { COUNTRY_COORDS } from "@/lib/geo-regions"
import { getActiveLanguage } from "@/lib/i18n"

const CAP_LABELS_ZH: Record<string, string> = {
  ai: "AI 解锁",
  openai: "OpenAI / ChatGPT",
  chatgpt: "ChatGPT",
  claude: "Claude",
  gemini: "Gemini",
  copilot: "Copilot",
  grok: "Grok",
  perplexity: "Perplexity",
  mistral: "Mistral",
  poe: "Poe",
  muse: "Muse.ai",
  emby: "Emby / Plex",
  streaming: "流媒体解锁",
  netflix: "Netflix",
  disney: "Disney+",
  youtube: "YouTube",
  tiktok: "TikTok",
  baha: "巴哈姆特",
  spotify: "Spotify",
}

const ROLE_LABELS_ZH: Record<string, string> = {
  landing: "落地节点",
  relay: "中转节点",
  backup: "备用节点",
}

const LINE_LABELS_ZH: Record<string, string> = {
  iplc: "IPLC / IEPL 专线",
  cn2: "CN2 GIA",
  bgp: "BGP 多线",
  residential: "住宅家宽",
  datacenter: "机房 IP",
  mobile: "移动 IP",
  fast: "低延迟 (<150ms)",
  "low-rate": "低倍率省流",
  "high-rate": "高倍率",
}

const RISK_LABELS_ZH: Record<string, string> = {
  low: "低风险 IP",
  mid: "中风险 IP",
  high: "高风险 IP",
}

const HINT_LABELS_ZH: Record<string, string> = {
  ai: "AI 服务",
  openai: "OpenAI / ChatGPT",
  chatgpt: "ChatGPT",
  claude: "Claude",
  gemini: "Gemini",
  copilot: "Copilot",
  grok: "Grok",
  streaming: "流媒体",
  netflix: "Netflix",
  disney: "Disney+",
  youtube: "YouTube",
  tiktok: "TikTok",
  spotify: "Spotify",
}

const IPTYPE_LABELS_ZH: Record<string, string> = {
  residential: "住宅 IP",
  business: "商业 IP",
  datacenter: "机房 IP",
  hosting: "托管 IP",
  mobile: "移动 IP",
  education: "教育网 IP",
  government: "政府 IP",
  military: "军事 IP",
  library: "图书馆 IP",
  cdn: "CDN IP",
  anycast: "任播 IP",
}

const VIS_LABELS_ZH: Record<string, string> = {
  private: "私有节点",
  public: "公开节点",
  shared: "共享节点",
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
 * Formats a tag (`region:tw`, `cap:ai`, `role:landing`, `line:iplc`, etc.) into
 * a clean human-readable label based on the active UI language:
 * - Chinese (`zh`): displays Chinese names (e.g. `台湾 (TW)`, `AI 解锁`, `落地节点`)
 * - English (`en`): displays concise region letters / normalized tokens (e.g. `TW`, `AI`, `landing`)
 */
export function formatTagLabel(tag: string, lang = getActiveLanguage()): string {
  const trimmed = tag.trim()
  if (!trimmed) return trimmed
  const colonIdx = trimmed.indexOf(":")
  if (colonIdx <= 0) return trimmed

  const ns = trimmed.slice(0, colonIdx).toLowerCase()
  const val = trimmed.slice(colonIdx + 1).trim()
  const valLower = val.toLowerCase()

  if (ns === "region" || ns === "country") {
    const code = val.toUpperCase()
    const geo = COUNTRY_COORDS[code]
    if (lang === "zh") {
      return geo ? `${geo.zhName} (${code})` : code
    }
    return code
  }

  if (ns === "cap") {
    if (lang === "zh") return CAP_LABELS_ZH[valLower] ?? `能力: ${val}`
    return val.toUpperCase()
  }

  if (ns === "role") {
    if (lang === "zh") return ROLE_LABELS_ZH[valLower] ?? val
    return val
  }

  if (ns === "line") {
    if (lang === "zh") return LINE_LABELS_ZH[valLower] ?? val
    return val
  }

  if (ns === "risk") {
    if (lang === "zh") return RISK_LABELS_ZH[valLower] ?? val
    return val
  }

  if (ns === "hint") {
    if (lang === "zh") return HINT_LABELS_ZH[valLower] ?? val
    return val
  }

  if (ns === "iptype") {
    if (lang === "zh") return IPTYPE_LABELS_ZH[valLower] ?? val
    return val
  }

  if (ns === "vis") {
    if (lang === "zh") return VIS_LABELS_ZH[valLower] ?? val
    return val
  }

  if (ns === "trust") {
    return lang === "zh" ? `可信 ${val.toUpperCase()}` : val.toUpperCase()
  }

  if (ns === "proto") {
    return val.toUpperCase()
  }

  if (ns === "flag") {
    if (valLower === "risk_blocked") {
      return lang === "zh" ? "假健康隔离" : "Risk blocked"
    }
    if (valLower === "blocked") {
      return lang === "zh" ? "已阻断" : "Blocked"
    }
    return val
  }

  if (ns === "src") {
    if (UUID_LIKE.test(val)) {
      return lang === "zh" ? "来源绑定" : "source"
    }
    return val
  }

  return val
}
