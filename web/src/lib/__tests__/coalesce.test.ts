import assert from "node:assert/strict"
import { describe, it } from "node:test"

import { coalesce, dedupeKey, inFlightCount } from "../api/coalesce.ts"

describe("api request coalescing", () => {
  it("shares one call while a GET is in flight", async () => {
    let calls = 0
    const gate = Promise.withResolvers<string>()
    const run = () => {
      calls += 1
      return gate.promise
    }

    const pending = [
      coalesce("/api/v1/pools", run),
      coalesce("/api/v1/pools", run),
      coalesce("/api/v1/pools", run),
    ]
    gate.resolve("ok")
    const [a, b, c] = await Promise.all(pending)

    assert.equal(calls, 1, "duplicate GETs must share one call")
    assert.equal(a, "ok")
    assert.equal(b, "ok")
    assert.equal(c, "ok")
    assert.equal(inFlightCount(), 0, "the entry must be released after settling")
  })

  it("runs again once the previous call settled", async () => {
    let calls = 0
    const run = () => {
      calls += 1
      return Promise.resolve(calls)
    }
    await coalesce("/api/v1/schedules", run)
    await coalesce("/api/v1/schedules", run)
    assert.equal(calls, 2, "nothing may be cached past the request")
  })

  it("does not share different paths", async () => {
    let calls = 0
    const run = () => {
      calls += 1
      return Promise.resolve(calls)
    }
    await Promise.all([coalesce("/a", run), coalesce("/b", run)])
    assert.equal(calls, 2)
  })

  it("releases the entry when the call rejects", async () => {
    const failing = () => Promise.reject(new Error("boom"))
    await assert.rejects(coalesce("/api/v1/fail", failing))
    assert.equal(inFlightCount(), 0)
  })

  it("only coalesces plain GETs", () => {
    assert.equal(dedupeKey("/api/v1/nodes"), "/api/v1/nodes")
    assert.equal(dedupeKey("/api/v1/nodes", { method: "get" }), "/api/v1/nodes")
    assert.equal(dedupeKey("/api/v1/nodes", { method: "POST" }), null)
    assert.equal(dedupeKey("/api/v1/nodes", { method: "PATCH" }), null)
  })

  it("opts out when the caller passes a signal", () => {
    const controller = new AbortController()
    assert.equal(dedupeKey("/api/v1/nodes", { signal: controller.signal }), null)
  })
})
