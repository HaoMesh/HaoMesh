import assert from "node:assert/strict"
import { describe, it } from "node:test"

import {
  mbpsToBps,
  normalizeRangeState,
  normalizeSpeedText,
  rangeDraftErrors,
  rangeIntegerParam,
  rangeSpeedParam,
  rangeStateApplicable,
  sanitizeRangeInput,
  sanitizeSpeedText,
} from "../node-range.ts"

const EMPTY = {
  latencyMin: "",
  latencyMax: "",
  minSpeedMbps: "",
  minScore: "",
  minUnlockCount: "",
  lastSeenWithin: "",
  lastCheckedWithin: "",
}

describe("mbpsToBps", () => {
  it("converts Mbps to integer bps", () => {
    assert.equal(mbpsToBps("10"), 10_000_000)
    assert.equal(mbpsToBps("0.5"), 500_000)
  })

  it("rejects empty, negative and non-finite values", () => {
    assert.equal(mbpsToBps(""), null)
    assert.equal(mbpsToBps("-1"), null)
    assert.equal(mbpsToBps("abc"), null)
  })
})

describe("sanitizeSpeedText", () => {
  it("keeps one dot and at most six decimals", () => {
    assert.equal(sanitizeSpeedText("12.3456789"), "12.345678")
  })

  it("tolerates a trailing dot while typing", () => {
    assert.equal(sanitizeSpeedText("12."), "12.")
  })

  it("returns empty text when nothing numeric remains", () => {
    assert.equal(sanitizeSpeedText("abc"), "")
  })
})

describe("normalizeSpeedText", () => {
  it("drops leading zeros and trailing zeros", () => {
    assert.equal(normalizeSpeedText("010.500"), "10.5")
  })
})

describe("rangeDraftErrors", () => {
  it("is empty for a complete valid draft", () => {
    assert.deepEqual(rangeDraftErrors({ ...EMPTY, latencyMin: "10", latencyMax: "20" }), [])
  })

  it("flags an inverted latency range on both bounds", () => {
    const fields = rangeDraftErrors({ ...EMPTY, latencyMin: "30", latencyMax: "20" }).map((e) => e.field)
    assert.deepEqual(fields.sort(), ["latencyMax", "latencyMin"])
  })

  it("flags a score above 100", () => {
    assert.equal(rangeDraftErrors({ ...EMPTY, minScore: "101" })[0]?.message, "Score must be between 0 and 100.")
  })

  it("flags a non-integer whole-number field", () => {
    assert.equal(rangeDraftErrors({ ...EMPTY, latencyMin: "1.5" })[0]?.message, "Enter a whole number.")
  })
})

describe("rangeStateApplicable", () => {
  it("defers a trailing decimal point", () => {
    assert.equal(rangeStateApplicable({ ...EMPTY, minSpeedMbps: "1." }), false)
  })

  it("accepts a complete draft", () => {
    assert.equal(rangeStateApplicable({ ...EMPTY, minSpeedMbps: "1.5" }), true)
  })
})

describe("normalizeRangeState", () => {
  it("collapses leading zeros and keeps only complete speed text", () => {
    assert.deepEqual(normalizeRangeState({ ...EMPTY, latencyMin: "007", minSpeedMbps: "1." }), {
      ...EMPTY,
      latencyMin: "7",
    })
  })
})

describe("sanitizeRangeInput", () => {
  it("passes preset windows through untouched", () => {
    assert.equal(sanitizeRangeInput("lastSeenWithin", "7d"), "7d")
  })

  it("caps whole-number input length", () => {
    assert.equal(sanitizeRangeInput("latencyMin", "1234567890123456"), "123456789012")
  })
})

describe("rangeIntegerParam / rangeSpeedParam", () => {
  it("rejects values that are not plain small integers", () => {
    assert.equal(rangeIntegerParam("42"), "42")
    assert.equal(rangeIntegerParam("1.5"), "")
    assert.equal(rangeIntegerParam("9999999999999"), "")
  })

  it("normalizes a complete speed parameter", () => {
    assert.equal(rangeSpeedParam("010.5"), "10.5")
    assert.equal(rangeSpeedParam("1."), "")
  })
})
