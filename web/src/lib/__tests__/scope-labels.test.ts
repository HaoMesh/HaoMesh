import assert from "node:assert/strict"
import { describe, it } from "node:test"
import { formatScopeLabel, scopeActionEmoji, scopeCapabilityLabel } from "../scope-labels.ts"

describe("formatScopeLabel", () => {
  it("never exposes raw API scope IDs in Chinese", () => {
    assert.equal(formatScopeLabel("sources:read", "zh"), "来源管理与节点导入 · 只读")
    assert.equal(formatScopeLabel("pools:write", "zh"), "代理池与网关运行态 · 读写")
    assert.equal(formatScopeLabel("admin:all", "zh"), "全权限")
    assert.ok(!formatScopeLabel("nodes:write", "zh").includes("nodes:"))
  })

  it("returns readable English labels", () => {
    assert.equal(formatScopeLabel("shares:write", "en"), "Subscriptions & templates · Write")
    assert.equal(formatScopeLabel("admin:all", "en"), "Full access")
  })
})
describe("scopeCapabilityLabel / scopeActionEmoji", () => {
  it("keeps capabilities as plain text and only marks read/write with emoji", () => {
    assert.equal(scopeCapabilityLabel("sources:read", "zh"), "来源管理与节点导入")
    assert.equal(scopeCapabilityLabel("pools:write", "zh"), "代理池与网关运行态")
    assert.equal(scopeCapabilityLabel("admin:all", "zh"), "全权限")
    assert.equal(scopeActionEmoji("sources:read"), "👁️")
    assert.equal(scopeActionEmoji("pools:write"), "✏️")
    assert.equal(scopeActionEmoji("admin:all"), "")
  })
})
