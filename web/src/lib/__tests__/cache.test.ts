import assert from "node:assert/strict"
import { beforeEach, describe, it } from "node:test"
import {
  clearCache,
  invalidateCache,
  readCache,
  readCacheStale,
  writeCache,
} from "../api/cache.ts"

beforeEach(() => clearCache())

describe("list cache", () => {
  it("returns a value stored within the freshness window", () => {
    writeCache("/api/v1/pools", { pools: [1] })
    assert.deepEqual(readCache("/api/v1/pools"), { pools: [1] })
  })

  it("expires past the window but still serves the stale copy", () => {
    const realNow = Date.now
    try {
      let clock = 1_000_000
      Date.now = () => clock
      writeCache("/api/v1/pools", { pools: [1] })
      clock += 31_000
      assert.equal(readCache("/api/v1/pools"), undefined)
      assert.deepEqual(readCacheStale("/api/v1/pools"), { pools: [1] })
    } finally {
      Date.now = realNow
    }
  })

  it("drops every path under an invalidated prefix", () => {
    writeCache("/api/v1/route-rules?ruleSetId=a", { rules: [] })
    writeCache("/api/v1/route-rules/abc", { id: "abc" })
    writeCache("/api/v1/hosts", { hosts: [] })
    invalidateCache("/api/v1/route-rules")
    assert.equal(readCacheStale("/api/v1/route-rules?ruleSetId=a"), undefined)
    assert.equal(readCacheStale("/api/v1/route-rules/abc"), undefined)
    assert.deepEqual(readCacheStale("/api/v1/hosts"), { hosts: [] })
  })

  it("clears everything when no prefix is given", () => {
    writeCache("/a", 1)
    writeCache("/b", 2)
    invalidateCache()
    assert.equal(readCacheStale("/a"), undefined)
    assert.equal(readCacheStale("/b"), undefined)
  })
})
