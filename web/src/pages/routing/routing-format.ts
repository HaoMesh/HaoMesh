import { t } from "@/lib/i18n"
import type { RouteMatchType, RouteRule, RouteTargetType, TrustClass } from "@/lib/api"

export {
  MATCH_TYPE_LABELS,
  TARGET_STRATEGY_SHORT_LABELS,
  applyStatusClass,
  isValidPortValue,
  matchTypeLabel,
  matchValueValid,
  normalizeMatchValue,
  targetClassNames,
  targetStrategyShortLabel,
} from "@/lib/route-match"

export const TARGET_STRATEGY_OPTIONS: Array<{ value: string; label: string }> = [
  { value: "__default", label: "Auto lowest latency (url-test)" },
  { value: "sticky-sessions", label: "Sticky sessions (anti-risk for AI)" },
  { value: "consistent-hashing", label: "Consistent hashing" },
  { value: "round-robin", label: "Round robin" },
  { value: "fallback", label: "Fallback (failover)" },
  { value: "select", label: "Manual select" },
]

export const PRIORITY_MIN = -1000
export const PRIORITY_MAX = 1000
export const NO_POOL = "__none"
export const NO_CHAIN = "__none_chain"

export const TRUST_OPTIONS: TrustClass[] = ["T0", "T1", "T2", "T3", "T4"]

// T0 is the strictest (highest trust), T4 is the loosest.
export const TRUST_RANK: Record<TrustClass, number> = {
  T0: 0,
  T1: 1,
  T2: 2,
  T3: 3,
  T4: 4,
}

export const MATCH_TYPE_OPTIONS: Array<{ value: RouteMatchType; label: string }> = [
  { value: "domain", label: "Domain · exact hostname" },
  { value: "domain_suffix", label: "Domain suffix · domain and subdomains" },
  { value: "ip_cidr", label: "IP CIDR · IPv4 or IPv6 range" },
  { value: "port", label: "Port · single destination port" },
  { value: "geoip", label: "GeoIP · two-letter country code" },
  { value: "geosite", label: "GeoSite · Mihomo category" },
  { value: "source", label: "Source IP · client CIDR" },
]

export const MATCH_VALUE_HINTS: Record<RouteMatchType, string> = {
  domain: "Exact lowercase hostname with no wildcard, e.g. api.example.com.",
  domain_suffix: "Matches the domain and every subdomain, e.g. example.com.",
  ip_cidr: "CIDR range, e.g. 192.0.2.0/24 or 2001:db8::/32.",
  port: "Whole destination port between 1 and 65535, e.g. 443.",
  geoip: "Two-letter ISO country code, e.g. CN or US.",
  geosite: "Mihomo GeoSite category, e.g. category-ads or apple.",
  source: "Client source CIDR, e.g. 192.0.2.0/24.",
}

export const TARGET_TYPE_OPTIONS: Array<{ value: RouteTargetType; label: string }> = [
  { value: "group", label: "Policy group · e.g. AI / Streaming / Telegram" },
  { value: "proxy", label: "PROXY · default subscription proxy group" },
  { value: "pool", label: "Proxy pool" },
  { value: "chain", label: "Chained proxy" },
  { value: "nodes", label: "Specific nodes · pin to chosen nodes" },
  { value: "tag", label: "Node tag group · route to tagged nodes" },
  { value: "direct", label: "DIRECT · bypass the proxy" },
  { value: "reject", label: "REJECT · block the traffic" },
]


export const BUILTIN_POLICY_GROUPS = [
  "AI 服务",
  "流媒体",
  "电报消息",
  "GitHub 与开发",
  "金融与支付",
  "游戏低延迟",
  "Apple 服务",
  "国内直连",
  "广告拦截",
] as const

export const QUICK_TARGET_GROUPS = [
  "AI 服务",
  "ChatGPT / OpenAI",
  "Claude",
  "Gemini",
  "Grok / xAI",
  "流媒体",
  "电报消息",
  "GitHub 与开发",
  "金融与支付",
  "游戏低延迟",
  "Apple 服务",
  "国内直连",
  "广告拦截",
] as const

export function encodeRuleTargetValue(rule: RouteRule): string {
  if (rule.targetType === "group") {
    return `group:${rule.targetGroup || rule.targetName || "AI 服务"}`
  }
  if (rule.targetType === "pool" && rule.targetId) {
    return `pool:${rule.targetId}`
  }
  if (rule.targetType === "chain" && rule.targetId) {
    return `chain:${rule.targetId}`
  }
  if (rule.targetType === "nodes") {
    return "nodes"
  }
  if (rule.targetType === "tag") {
    return `tag:${rule.targetTag ?? ""}`
  }
  return rule.targetType
}

export function targetLabel(target: {
  targetType: RouteTargetType
  targetId?: string
  targetGroup?: string
  targetName?: string
  targetNodeIds?: string[]
  targetTag?: string
}) {
  if (target.targetType === "group") {
    return target.targetGroup || target.targetName || "PROXY"
  }
  if (target.targetType === "pool" || target.targetType === "chain") {
    return target.targetName || target.targetId || t("Unknown target")
  }
  if (target.targetType === "nodes") {
    return (
      target.targetName ||
      t("{count} nodes", { count: target.targetNodeIds?.length ?? 0 })
    )
  }
  if (target.targetType === "tag") {
    return target.targetTag ? `#${target.targetTag}` : target.targetName || t("Tag group")
  }
  if (target.targetType === "proxy") return "PROXY"
  return target.targetType === "reject" ? "REJECT" : "DIRECT"
}

export const ROUTE_STATUS_FILTERS = ["all", "enabled", "disabled"] as const
export type RouteStatusFilter = (typeof ROUTE_STATUS_FILTERS)[number]

export const ROUTE_WORKSPACE_TABS = ["rules", "groups"] as const

export const AI_DOMAIN_TARGET_MAP: Record<string, string> = {
  "grok.com": "Grok / xAI",
  "x.ai": "Grok / xAI",
  "gemini.google.com": "Gemini",
  "generativelanguage.googleapis.com": "Gemini",
  "aistudio.google.com": "Gemini",
  "ai.google.dev": "Gemini",
  "claude.ai": "Claude",
  "anthropic.com": "Claude",
  "claudeusercontent.com": "Claude",
  "clau.de": "Claude",
  "openai.com": "ChatGPT / OpenAI",
  "chatgpt.com": "ChatGPT / OpenAI",
  "oaistatic.com": "ChatGPT / OpenAI",
  "oaiusercontent.com": "ChatGPT / OpenAI",
  "auth0.openai.com": "ChatGPT / OpenAI",
  "sora.com": "ChatGPT / OpenAI",
}

export function expectedAiGroupForRule(rule: RouteRule): string | null {
  if (rule.targetType !== "group") return null
  const val = rule.match.value.trim().toLowerCase()
  const expected = AI_DOMAIN_TARGET_MAP[val]
  if (!expected) return null
  const currentGroup = (rule.targetGroup || rule.targetName || "").trim()
  if (currentGroup && currentGroup !== "AI 服务") return null
  return expected
}

export interface RouteRuleDraft {
  name: string
  matchType: RouteMatchType
  matchValue: string
  targetType?: RouteTargetType
  targetGroup?: string
  priority?: number
}
