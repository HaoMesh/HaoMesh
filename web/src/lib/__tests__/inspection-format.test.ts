import assert from "node:assert/strict"
import { describe, it } from "node:test"

import {
  STATUS_META,
  durationParts,
  elapsedSeconds,
  inspectionDataText,
  withRetrySuffix,
} from "../inspection-format.ts"

describe("durationParts", () => {
  it("uses seconds under a minute", () => {
    assert.deepEqual(durationParts(42), { unit: "seconds", value: 42, extra: 0 })
  })

  it("uses minutes under an hour with the second remainder", () => {
    assert.deepEqual(durationParts(125), { unit: "minutes", value: 2, extra: 5 })
  })

  it("uses hours with the minute remainder", () => {
    assert.deepEqual(durationParts(3 * 3600 + 14 * 60), { unit: "hours", value: 3, extra: 14 })
  })

  it("collapses negative and non-finite input to zero", () => {
    assert.deepEqual(durationParts(-5), { unit: "seconds", value: 0, extra: 0 })
    assert.deepEqual(durationParts(Number.NaN), { unit: "seconds", value: 0, extra: 0 })
  })
})

describe("elapsedSeconds", () => {
  it("measures between two timestamps", () => {
    assert.equal(
      elapsedSeconds("2026-12-18T00:00:00.000Z", "2026-12-18T00:01:30.000Z"),
      90,
    )
  })

  it("returns null for a missing or malformed start", () => {
    assert.equal(elapsedSeconds(undefined), null)
    assert.equal(elapsedSeconds("not-a-date"), null)
  })

  it("never returns a negative value when the clock skews", () => {
    assert.equal(
      elapsedSeconds("2026-12-18T00:02:00.000Z", "2026-12-18T00:00:00.000Z"),
      0,
    )
  })
})

describe("inspectionDataText", () => {
  it("passes strings through", () => {
    assert.equal(inspectionDataText("plain"), "plain")
  })

  it("pretty-prints objects", () => {
    assert.equal(inspectionDataText({ a: 1 }), JSON.stringify({ a: 1 }, null, 2))
  })

  it("falls back to String() for unserialisable values", () => {
    const cyclic = {}
    cyclic.self = cyclic
    assert.equal(typeof inspectionDataText(cyclic), "string")
  })
})

describe("withRetrySuffix", () => {
  it("keeps short names intact", () => {
    assert.equal(withRetrySuffix("batch", " (retry)"), "batch (retry)")
  })

  it("truncates so the suffix still fits the 128-char cap", () => {
    const name = "x".repeat(200)
    const result = withRetrySuffix(name, " (retry)")
    assert.equal(result.length, 128)
    assert.ok(result.endsWith(" (retry)"))
  })
})

describe("STATUS_META", () => {
  it("covers every job/item status with a badge", () => {
    for (const status of ["queued", "running", "completed", "partial", "failed", "skipped", "cancelled"]) {
      const meta = STATUS_META[status]
      assert.ok(meta, `missing meta for ${status}`)
      assert.ok(meta.label.length > 0)
      assert.ok(meta.className.length > 0)
    }
  })
})
