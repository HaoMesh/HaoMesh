import assert from "node:assert/strict"
import { describe, it } from "node:test"

import { rangeChipDescriptors } from "../../pages/nodes/node-filter-chips.ts"
import type { NodeFilterState } from "../../pages/nodes/node-query-helpers.ts"

const EMPTY_FILTERS: NodeFilterState = {
  protocol: "",
  visibility: "",
  trust: "",
  tier: "",
  sourceCategory: "",
  reachability: "",
  country: "",
  unlockStatus: "",
  latencyMin: "",
  latencyMax: "",
  minSpeedMbps: "",
  minScore: "",
  minUnlockCount: "",
  lastSeenWithin: "",
  lastCheckedWithin: "",
}

describe("rangeChipDescriptors", () => {
  it("returns nothing for an empty filter state", () => {
    assert.deepEqual(rangeChipDescriptors(EMPTY_FILTERS), [])
  })

  it("formats latency and speed ranges with units", () => {
    const chips = rangeChipDescriptors({
      ...EMPTY_FILTERS,
      latencyMin: "50",
      latencyMax: "300",
      minSpeedMbps: "10",
    })
    assert.deepEqual(chips, [
      { key: "latencyMin", labelKey: "Latency min", value: "≥ 50 ms" },
      { key: "latencyMax", labelKey: "Latency max", value: "≤ 300 ms" },
      { key: "minSpeedMbps", labelKey: "Speed", value: "≥ 10 Mbps" },
    ])
  })
})
