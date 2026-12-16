import assert from "node:assert/strict"
import { describe, it } from "node:test"
import { buildHash, choiceParam, textParam } from "../use-url-state.ts"

describe("url-state", () => {
  describe("textParam", () => {
    it("parses missing and present values", () => {
      const param = textParam()
      assert.equal(param.parse(null), "")
      assert.equal(param.parse("abc"), "abc")
    })

    it("serializes blank values as null", () => {
      const param = textParam()
      assert.equal(param.serialize("   "), null)
      assert.equal(param.serialize("abc"), "abc")
    })
  })

  describe("choiceParam", () => {
    const param = choiceParam(["all", "enabled", "disabled"] as const, "all")

    it("parses allowed values", () => {
      assert.equal(param.parse("enabled"), "enabled")
      assert.equal(param.parse("disabled"), "disabled")
    })

    it("falls back for missing or disallowed values", () => {
      assert.equal(param.parse("invalid"), "all")
      assert.equal(param.parse(null), "all")
    })

    it("serializes the fallback as null", () => {
      assert.equal(param.serialize("all"), null)
      assert.equal(param.serialize("enabled"), "enabled")
    })
  })

  describe("buildHash", () => {
    it("builds a hash with no parameters", () => {
      assert.equal(buildHash("nodes"), "#nodes")
    })

    it("filters null, undefined and empty values", () => {
      assert.equal(
        buildHash("nodes", {
          a: null,
          b: undefined,
          c: "",
          d: "x",
        }),
        "#nodes?d=x",
      )
    })

    it("encodes special characters", () => {
      assert.equal(
        buildHash("nodes", {
          q: "a b",
          x: "a&b",
          y: "a=b",
        }),
        "#nodes?q=a+b&x=a%26b&y=a%3Db",
      )
    })
  })
})
