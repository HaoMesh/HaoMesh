import { request } from "./client"
import type { TrustClass } from "./nodes"

export type RouteMatchType = "domain" | "domain_suffix" | "ip_cidr" | "port" | "geoip" | "geosite" | "source"
export type RouteTargetType =
  | "pool"
  | "chain"
  | "proxy"
  | "group"
  | "nodes"
  | "tag"
  | "direct"
  | "reject"

export type RouteTargetStrategy =
  | ""
  | "url-test"
  | "sticky-sessions"
  | "consistent-hashing"
  | "round-robin"
  | "fallback"
  | "select"

export interface RouteMatch {
  type: RouteMatchType
  value: string
}

export interface RouteRuleSet {
  id: string
  tenantId?: string
  name: string
  description?: string
  isDefault: boolean
  ruleCount: number
  createdAt: string
  updatedAt: string
}

export interface CreateRouteRuleSetInput {
  name: string
  description?: string
  isDefault?: boolean
  copyFromId?: string
}

export interface UpdateRouteRuleSetInput {
  name?: string
  description?: string
  isDefault?: boolean
}

export interface RouteRule {
  id: string
  name: string
  ruleSetId?: string
  priority: number
  match: RouteMatch
  targetType: RouteTargetType
  targetId?: string
  targetGroup?: string
  targetName?: string
  targetNodeIds?: string[]
  targetTag?: string
  targetStrategy?: RouteTargetStrategy
  minTrustClass: TrustClass
  enabled: boolean
  version: number
  sourceLabel?: string
  sourceUrl?: string
  sourceSyncedAt?: string
  createdAt: string
  updatedAt: string
}

export interface CreateRouteRuleInput {
  name: string
  ruleSetId?: string
  priority: number
  match: RouteMatch
  targetType: RouteTargetType
  targetId?: string
  targetGroup?: string
  targetNodeIds?: string[]
  targetTag?: string
  targetStrategy?: RouteTargetStrategy
  minTrustClass: TrustClass
  enabled?: boolean
  sourceLabel?: string
  sourceUrl?: string
}

export interface UpdateRouteRuleInput {
  name?: string
  ruleSetId?: string
  priority?: number
  match?: RouteMatch
  targetType?: RouteTargetType
  targetId?: string
  targetGroup?: string
  targetNodeIds?: string[]
  targetTag?: string
  targetStrategy?: RouteTargetStrategy
  minTrustClass?: TrustClass
  enabled?: boolean
  sourceLabel?: string
  sourceUrl?: string
}

export interface RouteRulePriorityUpdate {
  id: string
  priority: number
}

export interface RouteTestInput {
  domain?: string
  ip?: string
  port?: number
  country?: string
  geosite?: string[]
  sourceIp?: string
  ruleSetId?: string
}

export interface RouteTestResult {
  matched: boolean
  rule?: { id: string; name: string; priority: number }
  targetType: RouteTargetType
  targetId?: string
  targetName?: string
  targetNodeIds?: string[]
  targetTag?: string
  minTrustClass: TrustClass
  reason: string
  targetTrustClass?: TrustClass
}

export function listRouteRules(ruleSetId?: string): Promise<{ rules: RouteRule[] }> {
  const qs = ruleSetId ? `?ruleSetId=${encodeURIComponent(ruleSetId)}` : ""
  return request(`/api/v1/route-rules${qs}`)
}

export function listRouteRuleSets(): Promise<{ ruleSets: RouteRuleSet[] }> {
  return request("/api/v1/route-rule-sets")
}

export function createRouteRuleSet(
  input: CreateRouteRuleSetInput,
): Promise<RouteRuleSet> {
  return request("/api/v1/route-rule-sets", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export function updateRouteRuleSet(
  id: string,
  input: UpdateRouteRuleSetInput,
): Promise<RouteRuleSet> {
  return request(`/api/v1/route-rule-sets/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(input),
  })
}

export function deleteRouteRuleSet(id: string): Promise<{ ok: boolean }> {
  return request(`/api/v1/route-rule-sets/${encodeURIComponent(id)}`, {
    method: "DELETE",
  })
}

export function createRouteRule(input: CreateRouteRuleInput): Promise<RouteRule> {
  return request("/api/v1/route-rules", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export function updateRouteRule(
  id: string,
  input: UpdateRouteRuleInput,
): Promise<RouteRule> {
  return request(`/api/v1/route-rules/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(input),
  })
}

export function reorderRouteRules(
  items: RouteRulePriorityUpdate[],
): Promise<{ rules: RouteRule[] }> {
  return request("/api/v1/route-rules/order", {
    method: "PATCH",
    body: JSON.stringify(items),
  })
}

export function deleteRouteRule(id: string): Promise<{ ok: boolean }> {
  return request(`/api/v1/route-rules/${encodeURIComponent(id)}`, { method: "DELETE" })
}

export function testRoute(input: RouteTestInput): Promise<RouteTestResult> {
  return request("/api/v1/route-rules/test", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export type RouteApplyPoolState = "pending" | "active" | "stopped" | "error" | "stopping"

export interface RouteApplyPool {
  poolId: string
  status: RouteApplyPoolState
  configVersionId?: string
  version: number
}

export interface RouteApplyResult {
  pools: RouteApplyPool[]
}

export function applyRouteRules(): Promise<RouteApplyResult> {
  return request("/api/v1/route-rules/apply", { method: "POST" })
}

export interface PolicyGroupHealthStat {
  id: string
  name: string
  category?: string
  type: string
  strategy?: string
  nodeMode: string
  pinNodeId?: string
  pinChainId?: string
  boundAccount?: string
  failClosed: boolean
  status: "ok" | "degraded" | "fail_closed_reject" | "empty" | "direct" | "reject"
  ruleCount: number
  totalMatched: number
  healthyCount: number
  riskBlockedCount: number
  sampleNodes: string[]
}

export interface RoutingAnalyticsSummary {
  templateId?: string
  templateName?: string
  totalGroups: number
  healthyGroups: number
  degradedGroups: number
  failClosedTriggeredCount: number
  totalEnabledNodes: number
  riskBlockedNodes: number
  totalRules: number
  enabledRules: number
  totalPools: number
  activePools: number
  totalShareAccesses: number
  groups: PolicyGroupHealthStat[]
  generatedAt: string
}

export function getRoutingAnalytics(templateId?: string): Promise<RoutingAnalyticsSummary> {
  const qs = templateId ? `?templateId=${encodeURIComponent(templateId)}` : ""
  return request(`/api/v1/routing/analytics${qs}`)
}
