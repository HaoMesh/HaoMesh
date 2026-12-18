import type { NodeFilterState, NodeRangeKey } from "./node-query-helpers"

export interface RangeChipDescriptor {
  key: NodeRangeKey
  labelKey: string
  value: string
}

/**
 * Range filters rendered as removable filter chips. Pure so the value/label
 * formatting is unit-tested without mounting the page.
 */
export function rangeChipDescriptors(filters: NodeFilterState): RangeChipDescriptor[] {
  const out: RangeChipDescriptor[] = []
  if (filters.latencyMin) out.push({ key: "latencyMin", labelKey: "Latency min", value: `≥ ${filters.latencyMin} ms` })
  if (filters.latencyMax) out.push({ key: "latencyMax", labelKey: "Latency max", value: `≤ ${filters.latencyMax} ms` })
  if (filters.minSpeedMbps) out.push({ key: "minSpeedMbps", labelKey: "Speed", value: `≥ ${filters.minSpeedMbps} Mbps` })
  if (filters.minScore) out.push({ key: "minScore", labelKey: "Score", value: `≥ ${filters.minScore}` })
  if (filters.minUnlockCount) out.push({ key: "minUnlockCount", labelKey: "Unlock count", value: `≥ ${filters.minUnlockCount}` })
  if (filters.lastSeenWithin) out.push({ key: "lastSeenWithin", labelKey: "Last seen within", value: filters.lastSeenWithin })
  if (filters.lastCheckedWithin) out.push({ key: "lastCheckedWithin", labelKey: "Last checked within", value: filters.lastCheckedWithin })
  return out
}
