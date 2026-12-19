import { getActiveLanguage } from "./i18n-core.ts"
import { formatTagLabel } from "./tag-labels.ts"

const TIER_ZH: Record<string, string> = {
  core: "核心节点", good: "优质节点", probation: "观察期节点", flaky: "不稳定节点",
  dead: "失效节点", archived: "已归档节点",
}
const TIER_EN: Record<string, string> = {
  core: "Core node", good: "Good node", probation: "Probation node", flaky: "Flaky node",
  dead: "Dead node", archived: "Archived node",
}
const SRCCAT_ZH: Record<string, string> = {
  paid_subscription: "付费订阅", public_free: "公开免费", wild: "打野池",
  transparent: "透明池", unclassified: "未分类",
}
const SRCCAT_EN: Record<string, string> = {
  paid_subscription: "Paid subscription", public_free: "Public free", wild: "Wild pool",
  transparent: "Transparent pool", unclassified: "Unclassified",
}
const OP_ZH: Record<string, string> = { "<=": "≤", ">=": "≥", "<": "<", ">": ">", "=": "=" }
const OP_EN: Record<string, string> = { "<=": "≤", ">=": "≥", "<": "<", ">": ">", "=": "=" }

function formatRange(ns: string, value: string, zh: boolean): string | null {
  const match = value.match(/^(<=|>=|<|>|=)\s*(.+)$/)
  if (!match) return null
  const op = (zh ? OP_ZH : OP_EN)[match[1]] ?? match[1]
  const raw = match[2]
  switch (ns) {
    case "latency": return zh ? `延迟 ${op} ${raw} ms` : `latency ${op} ${raw} ms`
    case "score": return zh ? `评分 ${op} ${raw}` : `score ${op} ${raw}`
    case "unlock_count": return zh ? `解锁数 ${op} ${raw}` : `unlocked services ${op} ${raw}`
    case "fraud_score": return zh ? `欺诈分 ${op} ${raw}` : `fraud score ${op} ${raw}`
    case "throughput": return zh ? `吞吐 ${op} ${raw} bps` : `throughput ${op} ${raw} bps`
    case "last_seen": return zh ? `最近活跃 ${op} ${raw}` : `last seen ${op} ${raw}`
    case "last_checked": return zh ? `最近检查 ${op} ${raw}` : `last checked ${op} ${raw}`
    default: return null
  }
}

function formatTerm(term: string, zh: boolean): string {
  const lower = term.toLowerCase()
  const idx = lower.indexOf(":")
  if (idx <= 0) return zh ? `关键词“${term}”` : `Keyword “${term}”`
  const ns = lower.slice(0, idx)
  const rawValue = term.slice(idx + 1)
  const value = rawValue.toLowerCase()

  if (ns === "enabled") {
    if (value === "true") return zh ? "已启用" : "Enabled"
    if (value === "false") return zh ? "已停用" : "Disabled"
  }
  if (ns === "probe" || ns === "reachability") {
    if (value === "ok") return zh ? "探测健康" : "Probe OK"
    if (value === "failed") return zh ? "探测失败" : "Probe failed"
    if (value === "unknown") return zh ? "探测未知" : "Probe unknown"
  }
  if (ns === "srccat" || ns === "sourcecategory") {
    const map = zh ? SRCCAT_ZH : SRCCAT_EN
    return map[value] ?? (zh ? `来源分类 · ${value}` : `Source category · ${value}`)
  }
  if (ns === "tier") {
    const map = zh ? TIER_ZH : TIER_EN
    return map[value] ?? (zh ? `等级 · ${value}` : `Tier · ${value}`)
  }
  if (ns === "id") return zh ? "指定节点 ID" : "Specific node ID"
  if (ns === "group" || ns === "nodegroup") return zh ? "指定分组" : "Specific group"
  if (ns === "src" || ns === "source") return zh ? "指定来源" : "Specific source"
  if (ns === "tag") return formatTagLabel(term.slice(4), zh ? "zh" : "en")
  const range = formatRange(ns, rawValue, zh)
  if (range) return range
  return formatTagLabel(term, zh ? "zh" : "en")
}

/**
 * Converts the machine query language into a readable sentence for the share
 * filter builder. The canonical expression string is still what the API stores
 * and evaluates; this helper is display-only and never shows raw IDs.
 */
export function formatQueryExpression(expression: string, lang = getActiveLanguage()): string {
  const trimmed = expression.trim()
  if (!trimmed) return ""
  const zh = lang === "zh"
  const tokens = trimmed.match(/\(|\)|\bAND\b|\bOR\b|\bNOT\b|[^\s()]+/gi) ?? []
  let out = ""
  for (const token of tokens) {
    const upper = token.toUpperCase()
    if (token === "(") { out += "("; continue }
    if (token === ")") { out = out.replace(/\s+$/, "") + ")"; continue }
    let label: string
    if (upper === "AND") label = zh ? "且" : "AND"
    else if (upper === "OR") label = zh ? "或" : "OR"
    else if (upper === "NOT") label = zh ? "非" : "NOT"
    else label = formatTerm(token, zh)
    if (out && !out.endsWith("(")) out += " "
    out += label
  }
  return out.trim()
}