import assert from "node:assert/strict"
import { describe, it } from "node:test"

import {
  FREE_POOL_PERSPECTIVE_QUERY,
  MAINSTREAM_PERSPECTIVE_QUERY,
  TRANSPARENT_PERSPECTIVE_QUERY,
  applyPerspectiveToQuery,
  detectAssetPerspective,
  stripOuterParens,
  stripPerspectiveClause,
} from "../asset-perspective.ts"

describe("stripOuterParens", () => {
  it("unwraps one pair of parens", () => {
    assert.equal(stripOuterParens("(a OR b)"), "a OR b")
  })

  it("leaves bare expressions alone", () => {
    assert.equal(stripOuterParens("a OR b"), "a OR b")
  })
})

describe("stripPerspectiveClause", () => {
  it("returns an empty query when it is only a preset", () => {
    assert.equal(stripPerspectiveClause(TRANSPARENT_PERSPECTIVE_QUERY), "")
    assert.equal(stripPerspectiveClause(`(${FREE_POOL_PERSPECTIVE_QUERY})`), "")
  })

  it("drops a leading preset clause", () => {
    assert.equal(
      stripPerspectiveClause(`(${MAINSTREAM_PERSPECTIVE_QUERY}) AND proto:vless`),
      "proto:vless",
    )
  })

  it("drops a trailing preset clause", () => {
    assert.equal(
      stripPerspectiveClause(`proto:vless AND (${TRANSPARENT_PERSPECTIVE_QUERY})`),
      "proto:vless",
    )
  })

  it("keeps an unrelated query untouched and trims it", () => {
    assert.equal(stripPerspectiveClause("  proto:vless  "), "proto:vless")
  })

  it("blanks empty input", () => {
    assert.equal(stripPerspectiveClause("   "), "")
  })
})

describe("applyPerspectiveToQuery", () => {
  it("returns the preset clause for an empty query", () => {
    assert.equal(applyPerspectiveToQuery("", "transparent"), TRANSPARENT_PERSPECTIVE_QUERY)
    assert.equal(applyPerspectiveToQuery("", "free"), FREE_POOL_PERSPECTIVE_QUERY)
    assert.equal(applyPerspectiveToQuery("", "mainstream"), MAINSTREAM_PERSPECTIVE_QUERY)
  })

  it("groups the preset before ANDing the base query", () => {
    assert.equal(
      applyPerspectiveToQuery("proto:vless", "transparent"),
      `(${TRANSPARENT_PERSPECTIVE_QUERY}) AND proto:vless`,
    )
  })

  it("groups a base query that itself has a top-level OR", () => {
    assert.equal(
      applyPerspectiveToQuery("proto:vless OR proto:trojan", "free"),
      `(${FREE_POOL_PERSPECTIVE_QUERY}) AND (proto:vless OR proto:trojan)`,
    )
  })

  it("swaps one preset for another instead of stacking them", () => {
    const once = applyPerspectiveToQuery("proto:vless", "free")
    const twice = applyPerspectiveToQuery(once, "transparent")
    assert.equal(twice, `(${TRANSPARENT_PERSPECTIVE_QUERY}) AND proto:vless`)
  })

  it("drops a dangling srccat filter when switching back to all", () => {
    assert.equal(applyPerspectiveToQuery("srccat:public_free", "all"), "")
  })

  it("keeps a real query when switching back to all", () => {
    assert.equal(
      applyPerspectiveToQuery(`(${FREE_POOL_PERSPECTIVE_QUERY}) AND proto:vless`, "all"),
      "proto:vless",
    )
  })
})

describe("detectAssetPerspective", () => {
  it("detects a preset carried by the query", () => {
    assert.equal(detectAssetPerspective(TRANSPARENT_PERSPECTIVE_QUERY, ""), "transparent")
    assert.equal(detectAssetPerspective(FREE_POOL_PERSPECTIVE_QUERY, ""), "free")
    assert.equal(detectAssetPerspective(MAINSTREAM_PERSPECTIVE_QUERY, ""), "mainstream")
  })

  it("falls back to the source-category filter", () => {
    assert.equal(detectAssetPerspective("", "public_free"), "free")
    assert.equal(detectAssetPerspective("", "wild"), "free")
    assert.equal(detectAssetPerspective("", "transparent"), "transparent")
    assert.equal(detectAssetPerspective("", "paid_subscription"), "mainstream")
    assert.equal(detectAssetPerspective("", "unclassified"), "mainstream")
  })

  it("returns all for anything else", () => {
    assert.equal(detectAssetPerspective("", ""), "all")
    assert.equal(detectAssetPerspective("proto:vless", ""), "all")
  })

  it("lets an explicit preset win over the dropdown value", () => {
    assert.equal(detectAssetPerspective(TRANSPARENT_PERSPECTIVE_QUERY, "paid_subscription"), "transparent")
  })
})
