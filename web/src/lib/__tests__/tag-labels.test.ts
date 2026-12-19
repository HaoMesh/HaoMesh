import assert from "node:assert/strict"
import { describe, it } from "node:test"
import { formatTagLabel, isInternalSystemTag } from "../tag-labels.ts"
import { formatQueryExpression } from "../query-expression-labels.ts"

describe("formatTagLabel", () => {
  it("never exposes raw tag keys in Chinese", () => {
    assert.equal(formatTagLabel("cap:ai", "zh"), "AI 解锁")
    assert.equal(formatTagLabel("anon:elite", "zh"), "匿名池 · 精英节点")
    assert.equal(formatTagLabel("anon:transparent", "zh"), "匿名池 · 透明节点")
    assert.equal(formatTagLabel("flag:cn_blocked", "zh"), "中国大陆阻断")
    assert.equal(formatTagLabel("latencyband:fast", "zh"), "延迟档 · 快")
    assert.equal(formatTagLabel("promoted:mainstream", "zh"), "主力稳定区")
    assert.equal(formatTagLabel("tag:role:landing", "zh"), "落地节点")
    assert.equal(formatTagLabel("country:jp", "zh"), "日本 (JP)")
    assert.ok(!formatTagLabel("anon:anonymous", "zh").includes("anon:"))
  })

  it("returns readable English labels too", () => {
    assert.equal(formatTagLabel("cap:ai", "en"), "AI unlock")
    assert.equal(formatTagLabel("flag:risk_blocked", "en"), "Risk blocked")
    assert.equal(formatTagLabel("country:jp", "en"), "Japan (JP)")
  })

  it("falls back to a neutral label for unknown namespaces", () => {
    const zh = formatTagLabel("custom:thing", "zh")
    assert.equal(zh, "自定义标签 · thing")
    assert.ok(!zh.includes("custom:"))
  })

  it("keeps internal system tags out of user-facing tag pickers", () => {
    assert.equal(isInternalSystemTag("src:123e4567-e89b-12d3-a456-426614174000"), true)
    assert.equal(isInternalSystemTag("proto:vless"), true)
    assert.equal(isInternalSystemTag("cap:ai"), false)
  })
})

describe("formatQueryExpression", () => {
  it("renders machine expressions as readable conditions", () => {
    assert.equal(formatQueryExpression("enabled:true", "zh"), "已启用")
    assert.equal(
      formatQueryExpression("enabled:true AND latency:<=150", "zh"),
      "已启用 且 延迟 ≤ 150 ms",
    )
    assert.equal(
      formatQueryExpression("srccat:paid_subscription OR promoted:mainstream", "en"),
      "Paid subscription OR Mainstream stable",
    )
  })
})