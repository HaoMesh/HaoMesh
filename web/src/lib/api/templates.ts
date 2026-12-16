import { request, requestText } from "./client"
import type { ShareFormat } from "./shares"

export type DeliveryTemplatePreset = "minimal" | "standard" | "full" | "custom"

export type PolicyGroupType = "select" | "url-test" | "fallback" | "load-balance"
export type PolicyNodeMode = "groups" | "tag" | "regex" | "manual" | "chain"
export type PolicyLBStrategy = "consistent-hashing" | "round-robin" | "sticky-sessions"

export interface PolicyGroupSpec {
  id: string
  name: string
  category?: string
  type: PolicyGroupType
  strategy?: PolicyLBStrategy | ""
  nodeMode: PolicyNodeMode
  groupRefs?: string[]
  matchTags?: string[]
  matchAllTags?: boolean
  filterRegex?: string
  excludeRegex?: string
  nodeIds?: string[]
  chainIds?: string[]
  fallbackTarget?: string
  failClosed?: boolean
  pinNodeId?: string
  pinChainId?: string
  boundAccount?: string
  sourceLabel?: string
  sourceUrl?: string
}

export interface DeliveryTemplate {
  id?: string
  name: string
  preset: DeliveryTemplatePreset
  proxyGroupName: string
  enableAutoGroup: boolean
  autoGroupName: string
  urlTestUrl: string
  urlTestIntervalSec: number
  urlTestToleranceMs: number
  enableFallbackGroup: boolean
  enableRegionGroups: boolean
  antiDnsLeak: boolean
  excludeRegex: string
  includeRegex: string
  includeSharedRoutingRules: boolean
  defaultFinalAction: "proxy" | "direct"
  dnsMode: "fake-ip" | "redir-host"
  dnsNameservers: string[]
  policyGroups?: PolicyGroupSpec[]
  routeRuleSetId?: string
  sourceLabel?: string
  sourceUrl?: string
  sourceSyncedAt?: string
  createdAt?: string
  updatedAt?: string
  isDefault?: boolean
  builtin?: boolean
  sharedRulesCount?: number
}

export type DeliveryTemplateInput = Omit<
  DeliveryTemplate,
  "id" | "createdAt" | "updatedAt" | "builtin" | "sharedRulesCount" | "sourceSyncedAt"
>

export function listDeliveryTemplates(): Promise<{ templates: DeliveryTemplate[] }> {
  return request("/api/v1/delivery-templates")
}

export function createDeliveryTemplate(
  input: DeliveryTemplateInput,
): Promise<DeliveryTemplate> {
  return request("/api/v1/delivery-templates", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export function updateDeliveryTemplateById(
  id: string,
  input: DeliveryTemplateInput,
): Promise<DeliveryTemplate> {
  return request(`/api/v1/delivery-templates/${encodeURIComponent(id)}`, {
    method: "PUT",
    body: JSON.stringify(input),
  })
}

export function deleteDeliveryTemplateById(id: string): Promise<void> {
  return request(`/api/v1/delivery-templates/${encodeURIComponent(id)}`, {
    method: "DELETE",
  })
}

export function updateDeliveryTemplate(
  input: DeliveryTemplateInput,
): Promise<DeliveryTemplate> {
  return request("/api/v1/delivery-template", {
    method: "PUT",
    body: JSON.stringify(input),
  })
}

export function previewDeliveryTemplate(input: {
  format: Exclude<ShareFormat, "auto">
  limit?: number
  template?: DeliveryTemplateInput
}): Promise<string> {
  return requestText("/api/v1/delivery-template/preview", {
    method: "POST",
    body: JSON.stringify(input),
  })
}
