// Short-lived list cache.
//
// Every admin page loads its list on mount. Without a cache, walking back to a
// page re-issues the same GET and re-renders from an empty state, which is what
// makes the first paint feel slow on a large list. A cached response lets the
// page paint its previous contents immediately and refresh behind the paint.
//
// Entries are keyed by request path and hold the parsed payload plus the time
// it was stored. A caller may accept a stale entry (paint it, then revalidate)
// or demand a fresh one.
//
// Writes invalidate the paths they touch: any mutation clears the cached lists
// that could contain the changed row, so a refresh after an edit can never
// serve the pre-edit payload.

interface Entry {
  value: unknown
  storedAt: number
}

const entries = new Map<string, Entry>()

// A list is considered fresh for this long: long enough that walking between
// pages never refetches, short enough that another operator's edit shows up
// without a manual refresh.
const FRESH_MS = 30_000

export function readCache<T>(key: string, maxAgeMs = FRESH_MS): T | undefined {
  const entry = entries.get(key)
  if (!entry) return undefined
  if (Date.now() - entry.storedAt > maxAgeMs) return undefined
  return entry.value as T
}

/** Reads a cached value regardless of age, for paint-then-revalidate. */
export function readCacheStale<T>(key: string): T | undefined {
  return entries.get(key)?.value as T | undefined
}

export function writeCache(key: string, value: unknown): void {
  entries.set(key, { value, storedAt: Date.now() })
}

/**
 * Drops cached lists whose path starts with one of the prefixes.
 *
 * Mutations call this with the resource they touched (for example
 * "/api/v1/route-rules"), which also clears the list endpoints nested under it.
 */
export function invalidateCache(...prefixes: string[]): void {
  if (prefixes.length === 0) {
    entries.clear()
    return
  }
  for (const key of entries.keys()) {
    if (prefixes.some((prefix) => key.startsWith(prefix))) entries.delete(key)
  }
}

/** Test hook. */
export function clearCache(): void {
  entries.clear()
}
