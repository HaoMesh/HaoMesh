import assert from "node:assert/strict"
import { describe, it } from "node:test"

import {
  clientConnectHost,
  errorMessage,
  formatListen,
  formatQuota,
  formatRate,
  ruleSetLabel,
  runtimeBadge,
  usagePercent,
} from "../pool-format.ts"

describe("formatListen", () => {
  it("joins address and port", () => {
    assert.equal(formatListen("127.0.0.1", 7890), "127.0.0.1:7890")
  })

  it("defaults the bind address to 0.0.0.0", () => {
    assert.equal(formatListen("", 8080), "0.0.0.0:8080")
    assert.equal(formatListen("   ", 8080), "0.0.0.0:8080")
  })
})

describe("clientConnectHost", () => {
  it("falls back to loopback for wildcard binds", () => {
    assert.equal(clientConnectHost("0.0.0.0"), "127.0.0.1")
    assert.equal(clientConnectHost("::"), "127.0.0.1")
    assert.equal(clientConnectHost("[::]"), "127.0.0.1")
    assert.equal(clientConnectHost(undefined), "127.0.0.1")
  })

  it("keeps a concrete host", () => {
    assert.equal(clientConnectHost(" 10.0.0.5 "), "10.0.0.5")
  })
})

describe("formatQuota", () => {
  it("renders GiB with two decimals at most", () => {
    assert.equal(formatQuota(2 * 1024 ** 3, "unlimited"), "2 GiB")
    assert.equal(formatQuota(1.5 * 1024 ** 3, "unlimited"), "1.5 GiB")
  })

  it("uses the injected unlimited label for zero, negative and non-finite", () => {
    assert.equal(formatQuota(0, "ul"), "ul")
    assert.equal(formatQuota(-1, "ul"), "ul")
    assert.equal(formatQuota(Number.NaN, "ul"), "ul")
  })
})

describe("formatRate", () => {
  it("converts bps to Mbps", () => {
    // 1 Mbps = 1_000_000 bits/s, so 1_250_000 bps is 10 Mbps.
    assert.equal(formatRate(1_250_000, "ul"), "10 Mbps")
    assert.equal(formatRate(500_000, "ul"), "4 Mbps")
  })

  it("uses the unlimited label for zero", () => {
    assert.equal(formatRate(0, "ul"), "ul")
  })
})

describe("usagePercent", () => {
  it("computes a clamped percentage", () => {
    assert.equal(usagePercent({ totalBytes: 512, dailyQuotaBytes: 1024 }), 50)
  })

  it("clamps overflow to 100", () => {
    assert.equal(usagePercent({ totalBytes: 4096, dailyQuotaBytes: 1024 }), 100)
  })

  it("returns 0 without a quota", () => {
    assert.equal(usagePercent({ totalBytes: 100, dailyQuotaBytes: 0 }), 0)
    assert.equal(usagePercent({ totalBytes: 100, dailyQuotaBytes: Number.NaN }), 0)
  })
})

describe("errorMessage", () => {
  it("reads the message off an Error", () => {
    assert.equal(errorMessage(new Error("boom"), "fallback"), "boom")
  })

  it("falls back for non-Error reasons", () => {
    assert.equal(errorMessage("nope", "fallback"), "fallback")
    assert.equal(errorMessage(null, "fallback"), "fallback")
  })
})

describe("ruleSetLabel", () => {
  it("resolves a known id to its name", () => {
    assert.equal(ruleSetLabel([{ id: "abc", name: "Default" }], "abc"), "Default")
  })

  it("shortens an unknown id and blanks a missing one", () => {
    assert.equal(ruleSetLabel([], "0123456789abcdef"), "01234567")
    assert.equal(ruleSetLabel([], undefined), "")
  })
})

describe("runtimeBadge", () => {
  it("maps each runtime status to a badge", () => {
    assert.deepEqual(runtimeBadge({ status: "active" }), { label: "running", className: "badge-success" })
    assert.deepEqual(runtimeBadge({ status: "pending" }), { label: "pending", className: "badge-warning", spinning: true })
    assert.deepEqual(runtimeBadge({ status: "error" }), { label: "error", className: "badge-danger" })
  })

  it("treats a missing status as unknown", () => {
    assert.equal(runtimeBadge(undefined).label, "unknown")
    assert.equal(runtimeBadge({}).label, "unknown")
  })
})
