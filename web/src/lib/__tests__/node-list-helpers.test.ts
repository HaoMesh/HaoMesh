import assert from "node:assert/strict"
import { describe, it } from "node:test"

import {
  formatCount,
  groupValueLabel,
  listShowingCounts,
  loadedCountLabel,
  statValue,
} from "../node-list-format.ts"

describe("loadedCountLabel", () => {
  it("shows a dash while the ungrouped list is loading", () => {
    assert.equal(loadedCountLabel("", false, 0, true, 12357), "—")
  })

  it("formats the loaded node count once loaded", () => {
    assert.equal(loadedCountLabel("", false, 0, false, 12357), (12357).toLocaleString())
  })

  it("uses the display count while grouping", () => {
    assert.equal(loadedCountLabel("tier", false, 42, false, 12357), (42).toLocaleString())
  })

  it("shows a dash while groups are loading", () => {
    assert.equal(loadedCountLabel("tier", true, 42, false, 12357), "—")
  })
})

describe("statValue", () => {
  it("returns a dash for an absent value", () => {
    assert.equal(statValue(undefined), "—")
  })

  it("formats a present value", () => {
    assert.equal(statValue(2915), (2915).toLocaleString())
  })
})

describe("groupValueLabel", () => {
  it("returns the raw key when no grouping is active", () => {
    assert.equal(groupValueLabel("", "jp", () => "ignored"), "jp")
  })

  it("delegates to the labeler while grouping", () => {
    assert.equal(groupValueLabel("country", "jp", (dim, key) => `${dim}:${key}`), "country:jp")
  })
})

describe("listShowingCounts", () => {
  it("shows an em dash for the shown count while a grouped page loads", () => {
    const counts = listShowingCounts({
      grouped: true,
      groupsLoading: true,
      loading: false,
      shown: 40,
      loaded: 40,
      total: 12357,
    })
    assert.equal(counts.shown, "—")
    assert.equal(counts.total, (12357).toLocaleString())
    assert.equal(counts.loadedOnly, false)
  })

  it("uses the shown count when groups are loaded", () => {
    const counts = listShowingCounts({
      grouped: true,
      groupsLoading: false,
      loading: false,
      shown: 40,
      loaded: 40,
      total: 12357,
    })
    assert.equal(counts.shown, (40).toLocaleString())
  })

  it("reports loaded-only when the buffer is smaller than the result set", () => {
    const counts = listShowingCounts({
      grouped: false,
      groupsLoading: false,
      loading: false,
      shown: 100,
      loaded: 200,
      total: 12357,
    })
    assert.equal(counts.loadedOnly, true)
    assert.equal(counts.shown, (100).toLocaleString())
    assert.equal(counts.total, (200).toLocaleString())
  })

  it("uses the server total once the buffer covers it", () => {
    const counts = listShowingCounts({
      grouped: false,
      groupsLoading: false,
      loading: false,
      shown: 200,
      loaded: 200,
      total: 200,
    })
    assert.equal(counts.loadedOnly, false)
    assert.equal(counts.total, (200).toLocaleString())
  })

  it("hides the shown count while the flat list loads", () => {
    const counts = listShowingCounts({
      grouped: false,
      groupsLoading: false,
      loading: true,
      shown: 0,
      loaded: 0,
      total: 500,
    })
    assert.equal(counts.shown, "—")
  })
})

describe("formatCount", () => {
  it("renders an em dash for nullish values", () => {
    assert.equal(formatCount(null), "—")
    assert.equal(formatCount(undefined), "—")
  })

  it("formats real numbers", () => {
    assert.equal(formatCount(2915), (2915).toLocaleString())
  })
})
