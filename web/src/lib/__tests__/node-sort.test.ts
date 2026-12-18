import assert from "node:assert/strict"
import { describe, it } from "node:test"

import {
  clampWidth,
  sameServerSort,
  serverSortParams,
  sortStateValue,
} from "../node-sort.ts"

describe("serverSortParams", () => {
  it("maps a known sort key to its server name and direction", () => {
    assert.deepEqual(serverSortParams({ key: "latency", dir: "asc" }), {
      sort: "latency",
      dir: "asc",
    })
  })

  it("maps the speed key to the throughput column", () => {
    assert.deepEqual(serverSortParams({ key: "speed", dir: "desc" }), {
      sort: "throughput",
      dir: "desc",
    })
  })

  it("returns an empty object for the default order", () => {
    assert.deepEqual(serverSortParams({ key: null, dir: "asc" }), {})
  })

  it("keeps a distinct secondary sort", () => {
    assert.deepEqual(serverSortParams({ key: "latency", dir: "asc", key2: "score", dir2: "desc" }), {
      sort: "latency",
      dir: "asc",
      sort2: "score",
      dir2: "desc",
    })
  })

  it("defaults the secondary direction to desc", () => {
    assert.equal(serverSortParams({ key: null, dir: "asc", key2: "score" }).dir2, "desc")
  })

  it("drops a secondary key equal to the effective primary", () => {
    const params = serverSortParams({ key: "latency", dir: "asc", key2: "latency" })
    assert.equal(params.sort2, undefined)
  })

  it("treats last_seen as the effective primary when no key is set", () => {
    const params = serverSortParams({ key: null, dir: "asc", key2: "lastSeen" })
    assert.equal(params.sort2, undefined)
  })
})

describe("sameServerSort", () => {
  it("treats an explicit default key as a different request than no key", () => {
    // No key sends no params (server default); lastSeen sends an explicit
    // order, so the two states do not compare equal even though the resulting
    // ordering happens to match.
    assert.equal(
      sameServerSort({ key: null, dir: "asc" }, { key: "lastSeen", dir: "asc" }),
      false,
    )
    assert.equal(
      sameServerSort({ key: "lastSeen", dir: "asc" }, { key: "lastSeen", dir: "asc" }),
      true,
    )
  })

  it("detects a direction change", () => {
    assert.equal(
      sameServerSort({ key: "latency", dir: "asc" }, { key: "latency", dir: "desc" }),
      false,
    )
  })

  it("detects a secondary change", () => {
    assert.equal(
      sameServerSort({ key: "latency", dir: "asc" }, { key: "latency", dir: "asc", key2: "score" }),
      false,
    )
  })
})

describe("sortStateValue", () => {
  it("encodes key and direction", () => {
    assert.equal(sortStateValue({ key: "score", dir: "desc" }), "score:desc")
  })

  it("encodes the default order", () => {
    assert.equal(sortStateValue({ key: null, dir: "asc" }), "default")
  })
})

describe("clampWidth", () => {
  it("rounds to whole pixels", () => {
    assert.equal(clampWidth(120.4, 40, 600), 120)
    assert.equal(clampWidth(120.6, 40, 600), 121)
  })

  it("clamps into range", () => {
    assert.equal(clampWidth(10, 40, 600), 40)
    assert.equal(clampWidth(900, 40, 600), 600)
  })
})
