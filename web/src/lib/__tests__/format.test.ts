import assert from "node:assert/strict"
import { describe, it } from "node:test"
import { formatBytes, formatDateTime, shortId } from "../format.ts"

describe("format", () => {
  describe("formatBytes", () => {
    it("returns 0 B for non-positive or non-finite values", () => {
      assert.equal(formatBytes(0), "0 B")
      assert.equal(formatBytes(-1), "0 B")
      assert.equal(formatBytes(Number.NaN), "0 B")
      assert.equal(formatBytes(Number.POSITIVE_INFINITY), "0 B")
    })

    it("formats byte values", () => {
      assert.equal(formatBytes(512), "512 B")
    })

    it("formats KB values", () => {
      assert.equal(formatBytes(1024), "1.0 KB")
      assert.equal(formatBytes(1536), "1.5 KB")
      assert.equal(formatBytes(10 * 1024), "10 KB")
    })

    it("formats MB, GB and TB values", () => {
      assert.equal(formatBytes(10 * 1024 ** 2), "10 MB")
      assert.equal(formatBytes(1024 ** 3), "1.0 GB")
      assert.equal(formatBytes(2 * 1024 ** 3), "2.0 GB")
      assert.equal(formatBytes(1024 ** 4), "1.0 TB")
    })
  })

  describe("shortId", () => {
    it("keeps short identifiers unchanged", () => {
      assert.equal(shortId("abc"), "abc")
      assert.equal(shortId("12345678"), "12345678")
    })

    it("truncates long identifiers to the first 8 characters", () => {
      assert.equal(shortId("123456789"), "12345678")
    })

    it("supports a custom max length", () => {
      assert.equal(shortId("123456789", 4), "1234")
    })
  })

  describe("formatDateTime", () => {
    it("returns an em dash for missing values", () => {
      assert.equal(formatDateTime(undefined), "—")
      assert.equal(formatDateTime(""), "—")
    })

    it("returns invalid date input unchanged", () => {
      assert.equal(formatDateTime("not-a-date"), "not-a-date")
    })

    it("formats valid ISO date strings", () => {
      const formatted = formatDateTime("2024-01-02T03:04:05.000Z")
      assert.notEqual(formatted, "")
      assert.notEqual(formatted, "—")
    })
  })
})
