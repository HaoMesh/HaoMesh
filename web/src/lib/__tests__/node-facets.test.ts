import assert from "node:assert/strict"
import { describe, it } from "node:test"

import { facetCount, facetCountSuffix, sumFacetCounts } from "../node-facets.ts"

const buckets = [
  { value: "core", count: 120 },
  { value: "JP", count: 40 },
  { value: "dead", count: 0 },
]

describe("facetCount", () => {
  it("finds a bucket by exact value", () => {
    assert.equal(facetCount(buckets, "core"), 120)
  })

  it("matches case-insensitively", () => {
    assert.equal(facetCount(buckets, "jp"), 40)
  })

  it("returns undefined for a missing bucket or facet", () => {
    assert.equal(facetCount(buckets, "nope"), undefined)
    assert.equal(facetCount(undefined, "core"), undefined)
  })

  it("returns 0 (not undefined) for an empty bucket", () => {
    assert.equal(facetCount(buckets, "dead"), 0)
  })
})

describe("sumFacetCounts", () => {
  it("sums the buckets it finds", () => {
    assert.equal(sumFacetCounts(buckets, ["core", "jp"]), 160)
  })

  it("ignores missing buckets but keeps the rest", () => {
    assert.equal(sumFacetCounts(buckets, ["core", "nope"]), 120)
  })

  it("returns undefined when nothing matched or there is no facet", () => {
    assert.equal(sumFacetCounts(buckets, ["nope"]), undefined)
    assert.equal(sumFacetCounts(undefined, ["core"]), undefined)
  })

  it("counts an empty bucket as found", () => {
    assert.equal(sumFacetCounts(buckets, ["dead"]), 0)
  })
})

describe("facetCountSuffix", () => {
  it("renders the count for a positive bucket", () => {
    assert.equal(facetCountSuffix(120), " · 120")
  })

  it("stays empty for zero and undefined", () => {
    assert.equal(facetCountSuffix(0), "")
    assert.equal(facetCountSuffix(undefined), "")
  })
})
