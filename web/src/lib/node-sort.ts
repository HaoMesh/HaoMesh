/**
 * Pure sort-state helpers for the node list: mapping the UI sort to server
 * query parameters, comparing two sort states and clamping column widths.
 * Free of app imports so they can be unit-tested directly.
 */

export type SortDirectionLike = "asc" | "desc"

export interface SortStateLike {
  key: string | null
  dir: SortDirectionLike
  key2?: string | null
  dir2?: SortDirectionLike
}

export const SERVER_SORT_KEYS: Record<string, string | undefined> = {
  endpoint: "endpoint",
  country: "country",
  protocol: "protocol",
  latency: "latency",
  speed: "throughput",
  unlock: "unlock",
  unlockCount: "unlock_count",
  trust: "trust",
  tier: "tier",
  lastSeen: "last_seen",
  name: "name",
  score: "score",
  lastChecked: "last_checked",
  reachability: "reachability",
}

export interface ServerSortParams {
  sort?: string
  dir?: SortDirectionLike
  sort2?: string
  dir2?: SortDirectionLike
}

/**
 * Maps the UI sort state to list query parameters; an empty object means the
 * server default. A secondary key equal to the effective primary is dropped so
 * the API never receives a redundant ORDER BY.
 */
export function serverSortParams(sort: SortStateLike): ServerSortParams {
  const out: ServerSortParams = {}
  const serverKey = sort.key ? SERVER_SORT_KEYS[sort.key] : undefined
  if (serverKey) {
    out.sort = serverKey
    out.dir = sort.dir
  }
  const effectivePrimary = serverKey ?? "last_seen"
  const secondaryKey = sort.key2 ? SERVER_SORT_KEYS[sort.key2] : undefined
  if (secondaryKey && secondaryKey !== effectivePrimary) {
    out.sort2 = secondaryKey
    out.dir2 = sort.dir2 ?? "desc"
  }
  return out
}

/** True when two sort states request the same server ordering. */
export function sameServerSort(a: SortStateLike, b: SortStateLike): boolean {
  const left = serverSortParams(a)
  const right = serverSortParams(b)
  return (
    left.sort === right.sort &&
    left.dir === right.dir &&
    left.sort2 === right.sort2 &&
    left.dir2 === right.dir2
  )
}

/** URL value for the sort dropdown: `"<key>:<dir>"`, or "default". */
export function sortStateValue(sort: SortStateLike): string {
  return sort.key ? `${sort.key}:${sort.dir}` : "default"
}

/** Rounds and clamps a column width into [min, max]. */
export function clampWidth(width: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, Math.round(width)))
}