import assert from "node:assert/strict"
import { afterEach, beforeEach, describe, it } from "node:test"

import { getAuthCaptcha } from "../api/auth.ts"
import { clearCache } from "../api/cache.ts"

// A CAPTCHA is single-use: the server consumes it on the first verify. A
// cached challenge would come back as a dead id, so every retry fails and the
// refresh button repaints the same image.
let issued = 0
let originalFetch: typeof globalThis.fetch

beforeEach(() => {
  clearCache()
  issued = 0
  originalFetch = globalThis.fetch
  globalThis.fetch = (async () => {
    issued += 1
    return new Response(JSON.stringify({ captchaId: `id-${issued}`, image: "data:image/png;base64,AAAA" }), {
      status: 200,
      headers: { "Content-Type": "application/json" },
    })
  }) as typeof globalThis.fetch
})

afterEach(() => {
  globalThis.fetch = originalFetch
})

describe("auth captcha", () => {
  it("asks the server for a new challenge every time", async () => {
    const first = await getAuthCaptcha()
    const second = await getAuthCaptcha()

    assert.equal(first.captchaId, "id-1")
    assert.equal(second.captchaId, "id-2")
    assert.equal(issued, 2)
  })
})
