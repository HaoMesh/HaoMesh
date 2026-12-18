import assert from "node:assert/strict"
import { afterEach, describe, it } from "node:test"
import { readShareCredentials, writeShareCredentials } from "../share-credentials.ts"

const store = new Map<string, string>()
const originalWindow = globalThis.window

afterEach(() => {
  store.clear()
  Object.defineProperty(globalThis, "window", { value: originalWindow, configurable: true })
})

function installWindow() {
  Object.defineProperty(globalThis, "window", {
    configurable: true,
    value: {
      sessionStorage: {
        getItem: (key: string) => store.get(key) ?? null,
        setItem: (key: string, value: string) => store.set(key, value),
        removeItem: (key: string) => store.delete(key),
      },
    },
  })
}

describe("share credentials session storage", () => {
  it("round-trips credentials inside the tab session", () => {
    installWindow()
    const credentials = { a: { token: "tok", path: "/api/v1/share/tok", url: "http://x/api/v1/share/tok" } }
    writeShareCredentials(credentials)
    assert.deepEqual(readShareCredentials(), credentials)
    writeShareCredentials({})
    assert.deepEqual(readShareCredentials(), {})
  })

  it("ignores malformed storage", () => {
    installWindow()
    store.set("haomesh-share-credentials", "{bad")
    assert.deepEqual(readShareCredentials(), {})
  })
})