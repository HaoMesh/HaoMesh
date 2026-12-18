import assert from "node:assert/strict"
import { describe, it } from "node:test"

import {
  activeToolbarFacets,
  clampToolbarCounts,
  toolbarFacetLabel,
} from "../data-toolbar.ts"

describe("activeToolbarFacets", () => {
  it("drops every empty placeholder value", () => {
    const kept = activeToolbarFacets([
      { key: "sourceCategory", label: "Category", value: "" },
      { key: "tier", label: "Tier", value: "all" },
      { key: "protocol", label: "Protocol", value: "__all" },
      { key: "trust", label: "Trust", value: "T1" },
    ])
    assert.deepEqual(kept.map((facet) => facet.key), ["trust"])
  })

  it("keeps a facet whose value is meaningful", () => {
    const facets = [{ key: "country", label: "Country", value: "JP" }]
    assert.equal(activeToolbarFacets(facets).length, 1)
  })
})

describe("toolbarFacetLabel", () => {
  it("prefers the display label for the value", () => {
    assert.equal(
      toolbarFacetLabel({ key: "protocol", label: "Protocol", value: "vless", valueLabel: "VLESS" }),
      "Protocol: VLESS",
    )
  })

  it("falls back to the raw value when no label exists", () => {
    assert.equal(
      toolbarFacetLabel({ key: "protocol", label: "Protocol", value: "vless" }),
      "Protocol: vless",
    )
  })
})

describe("clampToolbarCounts", () => {
  it("never shows more rows than the total", () => {
    assert.deepEqual(clampToolbarCounts(120, 40), { shown: 40, total: 40 })
  })

  it("normalises negative and non-finite input to zero", () => {
    assert.deepEqual(clampToolbarCounts(-3, Number.NaN), { shown: 0, total: 0 })
  })
})
