// In-flight request coalescing.
//
// Several components mount together and ask the control plane for the same
// list (inspection schedules, pools, node facets). Without coalescing each
// mount opens its own HTTP request and its own database read. Only the pending
// promise is shared, and only while the request is in flight: no parsed result
// is cached, so nothing stale survives the call.
//
// The map is keyed by request identity (method + path). Callers that pass their
// own AbortSignal opt out, because cancellation is caller-specific.

const inFlight = new Map<string, Promise<unknown>>()

/** Returns the coalescing key for a request, or null when it must not be shared. */
export function dedupeKey(
  path: string,
  init?: { method?: string; signal?: AbortSignal | null },
): string | null {
  const method = (init?.method ?? "GET").toUpperCase()
  if (method !== "GET") return null
  if (init?.signal) return null
  return path
}

/** Runs `run` once per key while a call with the same key is pending. */
export function coalesce<T>(key: string, run: () => Promise<T>): Promise<T> {
  const existing = inFlight.get(key)
  if (existing) return existing as Promise<T>
  const pending = run().finally(() => {
    inFlight.delete(key)
  })
  inFlight.set(key, pending)
  return pending
}

/** Test hook: the number of requests currently being coalesced. */
export function inFlightCount(): number {
  return inFlight.size
}
