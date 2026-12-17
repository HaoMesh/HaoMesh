import { coalesce, dedupeKey } from "./coalesce.ts"
import { invalidateCache, readCache, writeCache } from "./cache.ts"

// `import.meta.env` exists only under Vite; reading it unguarded would throw
// when the module is loaded by `node --test`.
const rawBase =
  "env" in import.meta && typeof import.meta.env === "object"
    ? (import.meta.env.VITE_API_BASE ?? "")
    : ""
export const API_BASE = rawBase.replace(/\/$/, "")

// The admin API authenticates with an HttpOnly session cookie. The browser
// attaches it automatically for same-origin requests; no credential is ever
// stored in JavaScript.
export const AUTH_REQUIRED_EVENT = "haomesh:auth-required"

export function notifyAuthRequired(response: Response) {
  if (response.status !== 401) return
  if (!response.headers.get("WWW-Authenticate")) return
  if (typeof window !== "undefined") {
    window.dispatchEvent(new Event(AUTH_REQUIRED_EVENT))
  }
}

export interface ApiErrorPayload {
  code?: string
  message?: string
  error?: string
  requestId?: string
  inspectionId?: string
  status?: string
}

export class ApiError extends Error {
  status: number
  code?: string
  payload?: ApiErrorPayload

  constructor(message: string, status: number, payload?: ApiErrorPayload) {
    super(message)
    this.name = "ApiError"
    this.status = status
    this.code = payload?.code
    this.payload = payload
  }
}

const REQUEST_TIMEOUT_MS = 10_000

// AbortSignal.any is not available in every supported TS lib / runtime, so
// resolve it once behind a type-safe guard and fall back to manual forwarding.
type AbortSignalAnyFn = (signals: AbortSignal[]) => AbortSignal

const abortSignalAny: AbortSignalAnyFn | undefined =
  typeof AbortSignal !== "undefined" &&
  typeof (AbortSignal as unknown as { any?: unknown }).any === "function"
    ? (AbortSignal as unknown as { any: AbortSignalAnyFn }).any.bind(AbortSignal)
    : undefined

// A stalled control-plane or database connection must reject the client call
// instead of leaving a page skeleton spinning forever.
async function fetchWithTimeout(
  input: RequestInfo | URL,
  init: RequestInit = {},
): Promise<Response> {
  const controller = new AbortController()
  const externalSignal = init.signal ?? undefined
  let detachExternal: (() => void) | undefined
  let signal: AbortSignal = controller.signal

  if (externalSignal) {
    if (externalSignal.aborted) {
      controller.abort()
    } else if (abortSignalAny) {
      // Both the caller's cancellation and our 10s timeout stay effective.
      signal = abortSignalAny([externalSignal, controller.signal])
    } else {
      // Graceful degradation: forward external aborts into our controller and
      // remember to detach the listener so it cannot leak.
      const forwardAbort = () => controller.abort()
      externalSignal.addEventListener("abort", forwardAbort)
      detachExternal = () => externalSignal.removeEventListener("abort", forwardAbort)
    }
  }

  const timer = globalThis.setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS)
  try {
    return await fetch(input, {
      ...init,
      signal,
    })
  } catch (error) {
    // Only a timeout-triggered abort is reported as a timeout; an external
    // cancellation must surface as-is.
    if (controller.signal.aborted && !externalSignal?.aborted) {
      throw new ApiError("Request timed out", 0)
    }
    throw error
  } finally {
    globalThis.clearTimeout(timer)
    detachExternal?.()
  }
}

// Shared error parser so `request` and `requestText` cannot drift apart.
function parseApiError(status: number, text: string): ApiError {
  let payload: ApiErrorPayload | undefined
  if (text) {
    try {
      const parsed: unknown = JSON.parse(text)
      if (parsed && typeof parsed === "object") {
        payload = parsed as ApiErrorPayload
      }
    } catch {
      // Raw (non-JSON) error body; keep the status message.
    }
  }
  const message = payload?.message ?? payload?.error ?? `Request failed (${status})`
  return new ApiError(message, status, payload)
}

// Identical in-flight GETs are coalesced (see ./coalesce): several components
// mount together and ask for the same list, and each duplicate request would
// otherwise be its own database read.
export async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const key = dedupeKey(path, init)
  if (!key) return requestOnce<T>(path, init)

  // `cache: "no-store"` marks a live value (a polled runtime status, a health
  // probe, a credential view): answering it from a 30-second-old entry would
  // show stale state as if it were current, so it skips the read cache and is
  // never stored either.
  if (init?.cache === "no-store") return requestOnce<T>(path, init)

  // A cached GET answers immediately; the caller may then revalidate.
  const cached = readCache<T>(key)
  if (cached !== undefined) return cached

  return coalesce(key, async () => {
    const value = await requestOnce<T>(path, init)
    writeCache(key, value)
    return value
  })
}

/**
 * Requests a GET and stores the payload, bypassing the read cache.
 *
 * Pages that paint a stale entry first call this to revalidate: they must see
 * the server's current answer, not the copy they just rendered.
 */
export async function requestFresh<T>(path: string, init?: RequestInit): Promise<T> {
  const key = dedupeKey(path, init)
  if (!key) return requestOnce<T>(path, init)
  return coalesce(key, async () => {
    const value = await requestOnce<T>(path, init)
    writeCache(key, value)
    return value
  })
}

async function requestOnce<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers)
  const body = init?.body
  // Only JSON bodies need this header: FormData must keep the browser-generated
  // multipart boundary, and callers may already have set their own type.
  if (body != null && !(body instanceof FormData) && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json")
  }

  const response = await fetchWithTimeout(`${API_BASE}${path}`, { ...init, headers })
  notifyAuthRequired(response)
  const text = await response.text()

  if (!response.ok) {
    throw parseApiError(response.status, text)
  }

  // A successful write makes every cached list of that resource stale. The
  // path's first two segments name the resource ("/api/v1/route-rules/abc" ->
  // "/api/v1/route-rules"), so a single edit clears the list it belongs to.
  const method = (init?.method ?? "GET").toUpperCase()
  if (method !== "GET" && method !== "HEAD") {
    const segments = path.split("?")[0].split("/").filter(Boolean)
    if (segments.length >= 2) {
      invalidateCache("/" + segments.slice(0, 2).join("/"))
    }
  }

  if (!text) {
    return null as T
  }
  try {
    return JSON.parse(text) as T
  } catch {
    return text as unknown as T
  }
}

export async function requestText(path: string, init?: RequestInit): Promise<string> {
  const headers = new Headers(init?.headers)

  const response = await fetchWithTimeout(`${API_BASE}${path}`, { ...init, headers })
  notifyAuthRequired(response)
  const body = await response.text()

  if (!response.ok) {
    throw parseApiError(response.status, body)
  }
  return body
}
