import type {
  Chain,
  DeliveryTemplate,
  PolicyGroupSpec,
  ProxyNode,
  RouteRule,
} from "@/lib/api"

export function nodeFriendlyLabel(node: ProxyNode): string {
  return (
    node.note?.trim() ||
    node.alias?.trim() ||
    node.sourceName?.trim() ||
    node.displayName?.trim() ||
    `${node.protocol}-${node.server}:${node.port}`
  )
}

export const BUILTIN_POLICY_GROUP_PRESETS: PolicyGroupSpec[] = [
  {
    id: "openai",
    name: "ChatGPT / OpenAI",
    category: "ai",
    type: "load-balance",
    strategy: "sticky-sessions",
    nodeMode: "tag",
    matchTags: ["cap:openai"],
    matchAllTags: true,
    failClosed: true,
    fallbackTarget: "REJECT",
    groupRefs: ["US", "JP", "SG", "TW"],
  },
  {
    id: "claude",
    name: "Claude",
    category: "ai",
    type: "load-balance",
    strategy: "sticky-sessions",
    nodeMode: "tag",
    matchTags: ["cap:claude"],
    matchAllTags: true,
    failClosed: true,
    fallbackTarget: "REJECT",
    groupRefs: ["US", "JP", "SG", "EU"],
  },
  {
    id: "gemini",
    name: "Gemini",
    category: "ai",
    type: "url-test",
    nodeMode: "tag",
    matchTags: ["cap:gemini"],
    matchAllTags: true,
    failClosed: true,
    fallbackTarget: "REJECT",
    groupRefs: ["US", "JP", "SG", "TW"],
  },
  {
    id: "grok",
    name: "Grok / xAI",
    category: "ai",
    type: "load-balance",
    strategy: "sticky-sessions",
    nodeMode: "tag",
    matchTags: ["cap:grok"],
    matchAllTags: true,
    failClosed: true,
    fallbackTarget: "REJECT",
    groupRefs: ["US", "JP", "SG", "EU"],
  },
  {
    id: "ai",
    name: "AI 服务",
    category: "ai",
    type: "select",
    nodeMode: "tag",
    groupRefs: ["US", "JP", "SG", "TW", "EU", "AUTO", "PROXY"],
    matchTags: ["cap:ai"],
    filterRegex: "US|美国|JP|日本|SG|新加坡|TW|台湾|DE|德国|GB|UK|英国",
    excludeRegex: "HK|香港|CN|中国|过期|剩余",
    fallbackTarget: "PROXY",
  },
  {
    id: "streaming",
    name: "流媒体",
    category: "streaming",
    type: "select",
    nodeMode: "tag",
    groupRefs: ["HK", "TW", "JP", "SG", "US", "PROXY"],
    matchTags: ["cap:streaming"],
    fallbackTarget: "PROXY",
  },
  {
    id: "telegram",
    name: "电报消息",
    category: "social",
    type: "select",
    nodeMode: "groups",
    groupRefs: ["AUTO", "SG", "HK", "JP", "US", "PROXY"],
    fallbackTarget: "PROXY",
  },
  {
    id: "dev",
    name: "GitHub 与开发",
    category: "dev",
    type: "select",
    nodeMode: "groups",
    groupRefs: ["PROXY", "AUTO", "JP", "SG", "US", "DIRECT"],
    fallbackTarget: "PROXY",
  },
  {
    id: "finance",
    name: "金融与支付",
    category: "custom",
    type: "select",
    nodeMode: "tag",
    groupRefs: ["US", "SG", "HK", "PROXY"],
    matchTags: ["line:residential", "role:landing"],
    failClosed: true,
    fallbackTarget: "REJECT",
  },
  {
    id: "gaming",
    name: "游戏低延迟",
    category: "gaming",
    type: "url-test",
    nodeMode: "tag",
    matchTags: ["line:fast", "line:iplc"],
    fallbackTarget: "PROXY",
  },
  {
    id: "apple",
    name: "Apple 服务",
    category: "custom",
    type: "select",
    nodeMode: "groups",
    groupRefs: ["DIRECT", "PROXY", "US", "HK"],
    fallbackTarget: "DIRECT",
  },
  {
    id: "direct",
    name: "国内直连",
    category: "direct",
    type: "select",
    nodeMode: "groups",
    groupRefs: ["DIRECT", "PROXY"],
    fallbackTarget: "DIRECT",
  },
  {
    id: "reject",
    name: "广告拦截",
    category: "reject",
    type: "select",
    nodeMode: "groups",
    groupRefs: ["REJECT", "DIRECT"],
    fallbackTarget: "REJECT",
  },
]

const GROUP_ORDER_RANK: Record<string, number> = {
  openai: 10,
  claude: 11,
  gemini: 12,
  grok: 13,
  ai: 19,
  streaming: 30,
  telegram: 40,
  dev: 50,
  finance: 60,
  gaming: 70,
  apple: 90,
  direct: 95,
  reject: 99,
}

function policyGroupRank(pg: PolicyGroupSpec): number {
  const id = (pg.id || "").toLowerCase()
  if (id in GROUP_ORDER_RANK) return GROUP_ORDER_RANK[id]
  const name = (pg.name || "").toLowerCase()
  if (name.includes("openai") || name.includes("chatgpt")) return 10
  if (name.includes("claude")) return 11
  if (name.includes("gemini")) return 12
  if (name.includes("grok")) return 13
  if (name === "ai 服务") return 19
  if (name.includes("apple")) return 90
  if (pg.category === "direct" || name.includes("直连")) return 95
  if (pg.category === "reject" || name.includes("拦截") || name.includes("广告")) return 99
  switch (pg.category) {
    case "ai":
      return 15
    case "streaming":
      return 32
    case "social":
      return 42
    case "dev":
      return 52
    case "gaming":
      return 72
    default:
      return 80
  }
}

export function sortPolicyGroupsRecommended(groups: PolicyGroupSpec[]): PolicyGroupSpec[] {
  return groups
    .map((pg, idx) => ({ pg, idx, rank: policyGroupRank(pg) }))
    .sort((a, b) => a.rank - b.rank || a.idx - b.idx)
    .map((item) => item.pg)
}

const REGION_PATTERNS: Record<string, RegExp> = {
  HK: /(🇭🇰|\bhk\b|hong\s*kong|香港)/i,
  TW: /(🇹🇼|\btw\b|taiwan|台湾|台灣)/i,
  JP: /(🇯🇵|\bjp\b|japan|tokyo|osaka|日本|东京|大阪)/i,
  SG: /(🇸🇬|\bsg\b|singapore|新加坡|狮城)/i,
  US: /(🇺🇸|\bus\b|united\s*states|america|los\s*angeles|san\s*jose|seattle|new\s*york|美国|洛杉矶|圣何塞)/i,
  KR: /(🇰🇷|\bkr\b|korea|seoul|首尔|韩国|韓國)/i,
  AU: /(🇦🇺|\bau\b|australia|sydney|melbourne|悉尼|墨尔本|澳大利亚|澳洲)/i,
  UK: /(🇬🇧|\buk\b|\bgb\b|united\s*kingdom|britain|london|伦敦|英国|英國)/i,
  DE: /(🇩🇪|\bde\b|germany|frankfurt|法兰克福|德国|德國)/i,
  EU: /(🇫🇷|🇳🇱|🇨🇭|🇮🇹|🇪🇸|🇸🇪|\bfr\b|\bnl\b|\bch\b|\bit\b|\bes\b|\bse\b|france|netherlands|switzerland|paris|amsterdam|zurich|europe|欧洲|法国|荷兰|瑞士|意大利|西班牙|瑞典)/i,
}

export function nodeTagsSet(node: ProxyNode): Set<string> {
  const set = new Set<string>()
  for (const tag of node.tags ?? []) {
    if (tag) set.add(tag.toLowerCase())
  }
  const country = node.country?.trim().toLowerCase()
  if (country) {
    set.add(`region:${country}`)
  }
  return set
}

export function sortNodesBySpeed(nodes: ProxyNode[]): ProxyNode[] {
  return [...nodes].sort((a, b) => {
    const aOk = a.lastProbeOk ? 0 : 1
    const bOk = b.lastProbeOk ? 0 : 1
    if (aOk !== bOk) return aOk - bOk
    const aLat = a.latencyMs ?? 99999
    const bLat = b.latencyMs ?? 99999
    if (aLat !== bLat) return aLat - bLat
    return nodeFriendlyLabel(a).localeCompare(nodeFriendlyLabel(b))
  })
}

export interface PolicyGroupMatchResult {
  matchedNodes: ProxyNode[]
  matchedChains: Chain[]
  groupRefs: string[]
  isDirectOnly: boolean
  isRejectOnly: boolean
  usesFallback: boolean
}

export function matchNodesForPolicyGroup(
  group: PolicyGroupSpec,
  nodes: ProxyNode[],
  chains: Chain[] = [],
): PolicyGroupMatchResult {
  const refs = (group.groupRefs ?? []).map((r) => r.trim()).filter(Boolean)
  const pinnedId = (group.pinNodeId ?? "").trim()
  if (pinnedId) {
    const pinnedNode = nodes.find((n) => n.id === pinnedId)
    return {
      matchedNodes: pinnedNode ? [pinnedNode] : [],
      matchedChains: [],
      groupRefs: refs,
      isDirectOnly: false,
      isRejectOnly: false,
      usesFallback: false,
    }
  }
  const pinnedChainId = (group.pinChainId ?? "").trim()
  if (pinnedChainId) {
    const matchedChains = chains.filter((c) => c.id === pinnedChainId)
    return {
      matchedNodes: [],
      matchedChains,
      groupRefs: refs,
      isDirectOnly: false,
      isRejectOnly: false,
      usesFallback: false,
    }
  }
  const mode = group.nodeMode || "groups"
  const isDirectOnly =
    mode === "groups" &&
    refs.length > 0 &&
    refs[0].toUpperCase() === "DIRECT"
  const isRejectOnly =
    mode === "groups" &&
    refs.length > 0 &&
    refs[0].toUpperCase() === "REJECT"

  if (mode === "groups") {
    if (isDirectOnly || isRejectOnly) {
      return {
        matchedNodes: [],
        matchedChains: [],
        groupRefs: refs,
        isDirectOnly,
        isRejectOnly,
        usesFallback: false,
      }
    }
    const regionRefs = refs.filter((r) => Boolean(REGION_PATTERNS[r.toUpperCase()]))
    if (refs.some((r) => ["AUTO", "PROXY", "FALLBACK"].includes(r.toUpperCase()))) {
      return {
        matchedNodes: sortNodesBySpeed(nodes),
        matchedChains: [],
        groupRefs: refs,
        isDirectOnly: false,
        isRejectOnly: false,
        usesFallback: nodes.length === 0,
      }
    }
    if (regionRefs.length > 0) {
      const matched = nodes.filter((n) => {
        const hay = `${nodeFriendlyLabel(n)} ${n.displayName || ""} ${n.country || ""}`
        return regionRefs.some((code) => REGION_PATTERNS[code.toUpperCase()]?.test(hay))
      })
      return {
        matchedNodes: sortNodesBySpeed(matched),
        matchedChains: [],
        groupRefs: refs,
        isDirectOnly: false,
        isRejectOnly: false,
        usesFallback: matched.length === 0,
      }
    }
    return {
      matchedNodes: sortNodesBySpeed(nodes),
      matchedChains: [],
      groupRefs: refs,
      isDirectOnly: false,
      isRejectOnly: false,
      usesFallback: refs.length === 0,
    }
  }

  if (mode === "tag") {
    const want = (group.matchTags ?? []).map((t) => t.trim().toLowerCase()).filter(Boolean)
    const matched =
      want.length === 0
        ? []
        : nodes.filter((n) => {
            const set = nodeTagsSet(n)
            return group.matchAllTags
              ? want.every((w) => set.has(w))
              : want.some((w) => set.has(w))
          })
    return {
      matchedNodes: sortNodesBySpeed(matched),
      matchedChains: [],
      groupRefs: refs,
      isDirectOnly: false,
      isRejectOnly: false,
      usesFallback: matched.length === 0 && refs.length === 0,
    }
  }

  if (mode === "regex") {
    let incRe: RegExp | null = null
    let excRe: RegExp | null = null
    try {
      if (group.filterRegex?.trim()) incRe = new RegExp(group.filterRegex.trim(), "i")
      if (group.excludeRegex?.trim()) excRe = new RegExp(group.excludeRegex.trim(), "i")
    } catch {
      return {
        matchedNodes: [],
        matchedChains: [],
        groupRefs: refs,
        isDirectOnly: false,
        isRejectOnly: false,
        usesFallback: true,
      }
    }
    const matched = nodes.filter((n) => {
      const hay = `${nodeFriendlyLabel(n)} ${n.displayName || ""} ${n.country || ""}`
      if (excRe && excRe.test(hay)) return false
      if (incRe && !incRe.test(hay)) return false
      return true
    })
    return {
      matchedNodes: sortNodesBySpeed(matched),
      matchedChains: [],
      groupRefs: refs,
      isDirectOnly: false,
      isRejectOnly: false,
      usesFallback: matched.length === 0 && refs.length === 0,
    }
  }

  if (mode === "manual") {
    const idSet = new Set(group.nodeIds ?? [])
    const matched = nodes.filter((n) => idSet.has(n.id))
    return {
      matchedNodes: sortNodesBySpeed(matched),
      matchedChains: [],
      groupRefs: refs,
      isDirectOnly: false,
      isRejectOnly: false,
      usesFallback: matched.length === 0,
    }
  }

  if (mode === "chain") {
    const cidSet = new Set(group.chainIds ?? [])
    const matchedChains = chains.filter((c) => cidSet.has(c.id))
    return {
      matchedNodes: [],
      matchedChains,
      groupRefs: refs,
      isDirectOnly: false,
      isRejectOnly: false,
      usesFallback: matchedChains.length === 0,
    }
  }

  return {
    matchedNodes: [],
    matchedChains: [],
    groupRefs: refs,
    isDirectOnly: false,
    isRejectOnly: false,
    usesFallback: true,
  }
}

const GEOSITE_HEURISTICS: Record<string, RegExp> = {
  private: /(^|\.)(localhost|local|lan|home\.arpa|internal)$/i,
  "category-ads-all": /(doubleclick|googlesyndication|adservice|adsystem|taboola|outbrain|ads\.)/i,
  "category-ads": /(doubleclick|googlesyndication|adservice|adsystem|ads\.)/i,
  github: /(^|\.)(github\.com|githubusercontent\.com|github\.io|ghcr\.io)$/i,
  google: /(^|\.)(google\.com|googleapis\.com|gstatic\.com|gemini\.google\.com|gmail\.com)$/i,
  telegram: /(^|\.)(t\.me|telegram\.org|telegram\.me|telegra\.ph)$/i,
  youtube: /(^|\.)(youtube\.com|youtu\.be|googlevideo\.com|ytimg\.com)$/i,
  netflix: /(^|\.)(netflix\.com|nflxvideo\.net|nflximg\.net|fast\.com)$/i,
  steam: /(^|\.)(steampowered\.com|steamcommunity\.com|steamstatic\.com)$/i,
  cn: /(^|\.)(baidu\.com|qq\.com|weixin\.qq\.com|taobao\.com|tmall\.com|jd\.com|bilibili\.com|zhihu\.com|163\.com|sina\.com\.cn|cn)$/i,
  "apple-cn": /(^|\.)(apple\.com\.cn|icloud\.com\.cn|mzstatic\.com)$/i,
  "microsoft-cn": /(^|\.)(msn\.cn|bing\.cn|microsoft\.com\.cn)$/i,
}

export interface TrafficTraceResult {
  query: string
  matchedRule: RouteRule | null
  destiny: "group" | "proxy" | "direct" | "reject" | "pool" | "chain" | "tag" | "nodes"
  groupName: string
  policyGroup: PolicyGroupSpec | null
  matchResult: PolicyGroupMatchResult
  tone: "accent" | "success" | "info" | "danger"
}

export function traceTrafficDomain(
  rawQuery: string,
  rules: RouteRule[],
  policyGroups: PolicyGroupSpec[],
  nodes: ProxyNode[],
  chains: Chain[],
  template?: Pick<DeliveryTemplate, "proxyGroupName" | "defaultFinalAction">,
): TrafficTraceResult {
  const cleaned = rawQuery
    .trim()
    .toLowerCase()
    .replace(/^https?:\/\//, "")
    .split("/")[0]
    .split(":")[0]

  const proxyName = template?.proxyGroupName?.trim() || "PROXY"
  const finalDirect = template?.defaultFinalAction === "direct"

  const enabledRules = [...rules]
    .filter((r) => r.enabled)
    .sort((a, b) => a.priority - b.priority || a.id.localeCompare(b.id))

  let matchedRule: RouteRule | null = null
  if (cleaned) {
    for (const r of enabledRules) {
      const val = (r.match.value || "").trim().toLowerCase()
      if (!val) continue
      if (r.match.type === "domain" && cleaned === val) {
        matchedRule = r
        break
      }
      if (
        r.match.type === "domain_suffix" &&
        (cleaned === val || cleaned.endsWith(`.${val}`))
      ) {
        matchedRule = r
        break
      }
      if (r.match.type === "geosite") {
        const re = GEOSITE_HEURISTICS[val]
        if (re && re.test(cleaned)) {
          matchedRule = r
          break
        }
      }
      if (r.match.type === "ip_cidr" && /^\d+\.\d+\.\d+\.\d+$/.test(cleaned)) {
        if (
          (val === "10.0.0.0/8" && cleaned.startsWith("10.")) ||
          (val === "192.168.0.0/16" && cleaned.startsWith("192.168.")) ||
          (val === "172.16.0.0/12" && /^172\.(1[6-9]|2\d|3[0-1])\./.test(cleaned))
        ) {
          matchedRule = r
          break
        }
      }
    }
  }

  let destiny: TrafficTraceResult["destiny"] = finalDirect ? "direct" : "proxy"
  let groupName = finalDirect ? "DIRECT" : proxyName

  if (matchedRule) {
    if (matchedRule.targetType === "direct") {
      destiny = "direct"
      groupName = "DIRECT"
    } else if (matchedRule.targetType === "reject") {
      destiny = "reject"
      groupName = "REJECT"
    } else if (matchedRule.targetType === "group") {
      destiny = "group"
      groupName = matchedRule.targetGroup || matchedRule.targetName || proxyName
    } else if (matchedRule.targetType === "chain") {
      destiny = "chain"
      groupName = matchedRule.targetName || "Chain"
    } else if (matchedRule.targetType === "pool") {
      destiny = "pool"
      groupName = matchedRule.targetName || "Pool"
    } else if (matchedRule.targetType === "tag") {
      destiny = "tag"
      groupName = matchedRule.targetTag ? `TAG · ${matchedRule.targetTag}` : proxyName
    } else if (matchedRule.targetType === "nodes") {
      destiny = "nodes"
      groupName = matchedRule.name ? `RULE · ${matchedRule.name}` : proxyName
    } else {
      destiny = "proxy"
      groupName = proxyName
    }
  }

  const policyGroup =
    policyGroups.find((g) => g.name.toLowerCase() === groupName.toLowerCase()) ?? null

  let matchResult: PolicyGroupMatchResult
  if (policyGroup) {
    matchResult = matchNodesForPolicyGroup(policyGroup, nodes, chains)
  } else if (destiny === "direct") {
    matchResult = {
      matchedNodes: [],
      matchedChains: [],
      groupRefs: ["DIRECT"],
      isDirectOnly: true,
      isRejectOnly: false,
      usesFallback: false,
    }
  } else if (destiny === "reject") {
    matchResult = {
      matchedNodes: [],
      matchedChains: [],
      groupRefs: ["REJECT"],
      isDirectOnly: false,
      isRejectOnly: true,
      usesFallback: false,
    }
  } else if (destiny === "chain" && matchedRule?.targetId) {
    const ch = chains.find((c) => c.id === matchedRule?.targetId)
    matchResult = {
      matchedNodes: [],
      matchedChains: ch ? [ch] : [],
      groupRefs: [],
      isDirectOnly: false,
      isRejectOnly: false,
      usesFallback: !ch,
    }
  } else if (destiny === "tag" && matchedRule) {
    const tag = (matchedRule.targetTag || "").trim().toLowerCase()
    const matched = sortNodesBySpeed(
      nodes.filter((node) => {
        if (!tag) return false
        const tagSet = nodeTagsSet(node)
        if (tag.includes(":")) return tagSet.has(tag)
        for (const candidate of tagSet) {
          if (candidate === tag || candidate.endsWith(`:${tag}`)) return true
        }
        return false
      }),
    )
    matchResult = {
      matchedNodes: matched,
      matchedChains: [],
      groupRefs: tag ? [tag] : [],
      isDirectOnly: false,
      isRejectOnly: false,
      usesFallback: matched.length === 0,
    }
  } else if (destiny === "nodes" && matchedRule) {
    const targetIds = new Set(matchedRule.targetNodeIds ?? [])
    const matched = sortNodesBySpeed(nodes.filter((node) => targetIds.has(node.id)))
    matchResult = {
      matchedNodes: matched,
      matchedChains: [],
      groupRefs: [],
      isDirectOnly: false,
      isRejectOnly: false,
      usesFallback: matched.length === 0,
    }
  } else {
    matchResult = {
      matchedNodes: sortNodesBySpeed(nodes),
      matchedChains: [],
      groupRefs: [proxyName],
      isDirectOnly: false,
      isRejectOnly: false,
      usesFallback: nodes.length === 0,
    }
  }

  let tone: TrafficTraceResult["tone"] = "accent"
  if (destiny === "direct" || matchResult.isDirectOnly) {
    tone = "info"
  } else if (destiny === "reject" || matchResult.isRejectOnly) {
    tone = "danger"
  } else if (policyGroup?.category === "streaming" || policyGroup?.category === "gaming") {
    tone = "success"
  }

  return {
    query: cleaned || "chatgpt.com",
    matchedRule,
    destiny,
    groupName,
    policyGroup,
    matchResult,
    tone,
  }
}
