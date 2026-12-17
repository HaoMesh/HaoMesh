import assert from "node:assert/strict"
import { afterEach, beforeEach, describe, it } from "node:test"

import { request, requestFresh } from "../api/client.ts"
import { clearCache } from "../api/cache.ts"

// `request` reads the network through the global `fetch`, so a stub lets the
// tests count real calls without a server.
interface Call {
  path: string
  init?: RequestInit
}

const calls: Call[] = []
let payload: unknown = { ok: true }
let originalFetch: typeof globalThis.fetch

function installFetch() {
  originalFetch = globalThis.fetch
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    calls.push({ path: String(input), init })
    return new Response(JSON.stringify(payload), {
      status: 200,
      headers: { "Content-Type": "application/json" },
    })
  }) as typeof globalThis.fetch
}

beforeEach(() => {
  calls.length = 0
  payload = { ok: true }
  clearCache()
  installFetch()
})

afterEach(() => {
  globalThis.fetch = originalFetch
})

describe("request cache policy", () => {
  it("serves a repeated GET from cache without touching the network", async () => {
    const first = await request<{ ok: boolean }>("/api/v1/sources")
    const second = await request<{ ok: boolean }>("/api/v1/sources")

    assert.deepEqual(first, { ok: true })
    assert.deepEqual(second, { ok: true })
    assert.equal(calls.length, 1)
  })

  it("refetches a GET marked no-store instead of serving a cached entry", async () => {
    await request<{ ok: boolean }>("/api/v1/pools/overview")
    payload = { ok: false }
    const second = await request<{ ok: boolean }>("/api/v1/pools/overview", {
      cache: "no-store",
    })

    // A polled runtime value must never be answered from a 30s-old entry.
    assert.deepEqual(second, { ok: false })
    assert.equal(calls.length, 2)
  })

  it("does not store a no-store response", async () => {
    await request<{ ok: boolean }>("/api/v1/pools/overview", { cache: "no-store" })
    payload = { ok: false }
    const second = await request<{ ok: boolean }>("/api/v1/pools/overview")

    // The live value must not leak into the cache for a later plain GET.
    assert.deepEqual(second, { ok: false })
    assert.equal(calls.length, 2)
  })

  it("bypasses the read cache for requestFresh", async () => {
    await request<{ ok: boolean }>("/api/v1/chains")
    payload = { ok: false }
    const fresh = await requestFresh<{ ok: boolean }>("/api/v1/chains")

    assert.deepEqual(fresh, { ok: false })
    assert.equal(calls.length, 2)
  })

  it("clears the cached list of a resource after a successful write", async () => {
    await request<{ ok: boolean }>("/api/v1/route-rules")
    await request<{ ok: boolean }>("/api/v1/route-rules/abc", { method: "PATCH" })
    payload = { ok: false }
    const afterWrite = await request<{ ok: boolean }>("/api/v1/route-rules")

    // The list was invalidated by the PATCH, so it must be fetched again.
    assert.deepEqual(afterWrite, { ok: false })
    assert.equal(calls.length, 3)
  })
})
