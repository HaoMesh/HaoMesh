import { request } from "./client"

export interface TagRule {
  id: string
  name: string
  condition: string
  add: string[]
  remove: string[]
  priority: number
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export interface TagUsage {
  namespace: string
  value: string
  system: boolean
  nodeCount: number
}

export interface TagRuleSuggestion {
  name: string
  condition: string
  add: string[]
  matchedNodes: number
  reason: "country" | "name" | "latency" | string
}

export interface CreateTagRuleInput {
  name: string
  condition: string
  add: string[]
  remove: string[]
  priority: number
  enabled: boolean
}

export interface UpdateTagRuleInput {
  name?: string
  condition?: string
  add?: string[]
  remove?: string[]
  priority?: number
  enabled?: boolean
}

export interface TagRulePriorityUpdate {
  id: string
  priority: number
}

export interface ApplyTagRulesResult {
  matchedNodes: number
  added: number
  removed: number
}

export function listTags(): Promise<{ tags: TagUsage[] }> {
  return request("/api/v1/tags")
}

export function listTagRuleSuggestions(): Promise<{ suggestions: TagRuleSuggestion[] }> {
  return request("/api/v1/tag-rules/suggestions")
}

export function listTagRules(): Promise<{ rules: TagRule[] }> {
  return request("/api/v1/tag-rules")
}

export function createTagRule(input: CreateTagRuleInput): Promise<TagRule> {
  return request("/api/v1/tag-rules", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

export function updateTagRule(id: string, input: UpdateTagRuleInput): Promise<TagRule> {
  return request(`/api/v1/tag-rules/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(input),
  })
}

export function reorderTagRules(items: TagRulePriorityUpdate[]): Promise<{ rules: TagRule[] }> {
  return request("/api/v1/tag-rules/order", {
    method: "PATCH",
    body: JSON.stringify(items),
  })
}

export function deleteTagRule(id: string): Promise<{ ok: boolean }> {
  return request(`/api/v1/tag-rules/${encodeURIComponent(id)}`, { method: "DELETE" })
}

export function applyTagRules(): Promise<ApplyTagRulesResult> {
  return request("/api/v1/tag-rules/apply", { method: "POST" })
}
