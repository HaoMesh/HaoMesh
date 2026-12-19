import { getActiveLanguage } from "./i18n-core.ts"

const GROUP_ZH: Record<string, string> = {
  sources: "来源管理与节点导入",
  nodes: "节点、标签与链式代理",
  detection: "检测目标与巡检任务",
  routing: "分流规则与 Host",
  shares: "订阅链接与客户端模板",
  pools: "代理池与网关运行态",
  admin: "全权限",
}

const GROUP_EN: Record<string, string> = {
  sources: "Sources & node import",
  nodes: "Nodes, tags & chains",
  detection: "Detection targets & jobs",
  routing: "Routing rules & hosts",
  shares: "Subscriptions & templates",
  pools: "Proxy pools & runtime",
  admin: "Full access",
}

/**
 * Renders an API token permission scope as a readable label. Raw scope keys
 * (`sources:read`, `admin:all`) are API values and must never be the visible
 * label in the UI.
 */
export function formatScopeLabel(scope: string, lang = getActiveLanguage()): string {
  const zh = lang === "zh"
  const [group, action] = scope.split(":")
  if (group === "admin") return zh ? GROUP_ZH.admin : GROUP_EN.admin
  const title = (zh ? GROUP_ZH : GROUP_EN)[group] ?? (zh ? "其它能力" : "Other capability")
  if (action === "read") return zh ? `${title} · 只读` : `${title} · Read`
  if (action === "write") return zh ? `${title} · 读写` : `${title} · Write`
  return title
}

/** Human-readable capability name (no access suffix, no emoji). */
export function scopeCapabilityLabel(scope: string, lang = getActiveLanguage()): string {
  const zh = lang === "zh"
  const [group] = scope.split(":")
  if (group === "admin") return zh ? GROUP_ZH.admin : GROUP_EN.admin
  return (zh ? GROUP_ZH : GROUP_EN)[group] ?? (zh ? "其它能力" : "Other capability")
}

/**
 * Access-level emoji: 👁️ for read-only and ✏️ for read/write. The capability
 * itself stays as plain localized text; `admin:all` has no access marker.
 */
export function scopeActionEmoji(scope: string): string {
  const [group, action] = scope.split(":")
  if (group === "admin") return ""
  if (action === "read") return "👁️"
  if (action === "write") return "✏️"
  return ""
}
