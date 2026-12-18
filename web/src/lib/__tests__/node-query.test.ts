import assert from "node:assert/strict"
import { describe, it } from "node:test"

import { composeNodeQuery, groupNodeQuery, hasTopLevelQueryOr } from "../node-query.ts"

describe("hasTopLevelQueryOr", () => {
  it("sees a bare OR operator", () => {
    assert.equal(hasTopLevelQueryOr("a OR b"), true)
    assert.equal(hasTopLevelQueryOr("a or b"), true)
  })

  it("ignores an OR nested inside parentheses", () => {
    assert.equal(hasTopLevelQueryOr("(a OR b) AND c"), false)
  })

  it("ignores a word that merely contains 'or'", () => {
    assert.equal(hasTopLevelQueryOr("country:jp"), false)
    assert.equal(hasTopLevelQueryOr("proto:orion"), false)
  })
})

describe("groupNodeQuery", () => {
  it("returns an empty string for blank input", () => {
    assert.equal(groupNodeQuery("   "), "")
  })

  it("wraps an expression with a top-level OR", () => {
    assert.equal(groupNodeQuery("a OR b"), "(a OR b)")
  })

  it("leaves an ordinary expression untouched", () => {
    assert.equal(groupNodeQuery("proto:vless AND tier:core"), "proto:vless AND tier:core")
  })
})

describe("composeNodeQuery", () => {
  it("returns only the terms when the raw expression is empty", () => {
    assert.equal(composeNodeQuery("", ["proto:vless", "tier:core"]), "proto:vless AND tier:core")
  })

  it("returns the raw expression when there are no terms", () => {
    assert.equal(composeNodeQuery("proto:vless", []), "proto:vless")
  })

  it("groups a top-level OR before ANDing the terms", () => {
    assert.equal(composeNodeQuery("a OR b", ["tier:core"]), "(a OR b) AND tier:core")
  })

  it("drops blank terms", () => {
    assert.equal(composeNodeQuery("", ["  ", "tier:core"]), "tier:core")
  })
})
