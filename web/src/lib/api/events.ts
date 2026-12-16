import { API_BASE, ApiError, notifyAuthRequired } from "./client"

/**
 * Lightweight change notification from GET /events. The payload carries IDs
 * and a status only; subscribers refetch the affected endpoints.
 */
export interface InspectionEventPayload {
  type: "inspection.job" | "inspection.item" | "inspection.schedule" | "inspection.cleanup" | string
  jobId?: string
  scheduleId?: string
  itemId?: number
  status?: string
  at?: string
}

export interface InspectionEventStreamOptions {
  signal?: AbortSignal
  /** Called with true when a stream is established and false when it drops. */
  onConnectionChange?: (connected: boolean) => void
}

const INSPECTION_EVENT_INITIAL_RETRY_MS = 3_000
const INSPECTION_EVENT_MAX_RETRY_MS = 30_000

function sleepUntilRetry(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    const timer = window.setTimeout(done, ms)
    function done() {
      window.clearTimeout(timer)
      signal.removeEventListener("abort", done)
      resolve()
    }
    signal.addEventListener("abort", done, { once: true })
  })
}

async function consumeInspectionStream(
  response: Response,
  onEvent: (event: InspectionEventPayload) => void,
): Promise<void> {
  if (!response.body) return
  const reader = response.body.getReader()
  const decoder = new TextDecoder()
  let buffer = ""
  try {
    for (;;) {
      const { value, done } = await reader.read()
      if (done) break
      // Normalize CRLF so a proxy that rewrites line endings cannot stall the
      // frame parser; a split \r\n across chunks is completed next round.
      buffer = (buffer + decoder.decode(value, { stream: true })).replace(
        /\r\n/g,
        "\n",
      )
      let boundary = buffer.indexOf("\n\n")
      while (boundary >= 0) {
        const chunk = buffer.slice(0, boundary)
        buffer = buffer.slice(boundary + 2)
        let eventName = "message"
        const dataLines: string[] = []
        for (const line of chunk.split("\n")) {
          if (line.startsWith("event:")) {
            eventName = line.slice(6).trim()
          } else if (line.startsWith("data:")) {
            dataLines.push(line.slice(5).replace(/^ /, ""))
          }
        }
        if (eventName === "inspection" && dataLines.length > 0) {
          try {
            onEvent(JSON.parse(dataLines.join("\n")) as InspectionEventPayload)
          } catch {
            // Ignore a malformed event; the next poll still reconciles state.
          }
        }
        boundary = buffer.indexOf("\n\n")
      }
    }
  } finally {
    reader.releaseLock()
  }
}

interface InspectionEventSubscriber {
  onEvent: (event: InspectionEventPayload) => void
  onConnectionChange?: (connected: boolean) => void
}

const inspectionEventSubscribers = new Set<InspectionEventSubscriber>()
let inspectionEventController: AbortController | null = null
let inspectionEventConnected = false
let inspectionEventRunId = 0

function notifyInspectionConnection(connected: boolean): void {
  for (const subscriber of [...inspectionEventSubscribers]) {
    try {
      subscriber.onConnectionChange?.(connected)
    } catch {
      // A single subscriber must never break the others.
    }
  }
}

function dispatchInspectionEvent(event: InspectionEventPayload): void {
  for (const subscriber of [...inspectionEventSubscribers]) {
    try {
      subscriber.onEvent(event)
    } catch {
      // A single subscriber must never break the others.
    }
  }
}

function runInspectionEventLoop(controller: AbortController, runId: number): void {
  const isCurrent = () =>
    !controller.signal.aborted &&
    inspectionEventController === controller &&
    runId === inspectionEventRunId

  void (async () => {
    let retryMs = INSPECTION_EVENT_INITIAL_RETRY_MS
    while (isCurrent()) {
      const headers = new Headers()
      headers.set("Accept", "text/event-stream")
      try {
        const response = await fetch(`${API_BASE}/api/v1/events`, {
          method: "GET",
          headers,
          cache: "no-store",
          signal: controller.signal,
        })
        notifyAuthRequired(response)
        if (!response.ok) {
          throw new ApiError(`Event stream failed (${response.status})`, response.status)
        }
        if (!isCurrent()) return
        retryMs = INSPECTION_EVENT_INITIAL_RETRY_MS
        inspectionEventConnected = true
        notifyInspectionConnection(true)
        await consumeInspectionStream(response, dispatchInspectionEvent)
      } catch {
        if (!isCurrent()) return
      } finally {
        // Only the currently active run may flip the shared connection state.
        if (isCurrent() && inspectionEventConnected) {
          inspectionEventConnected = false
          notifyInspectionConnection(false)
        }
      }
      if (!isCurrent()) return
      await sleepUntilRetry(retryMs, controller.signal)
      retryMs = Math.min(retryMs * 2, INSPECTION_EVENT_MAX_RETRY_MS)
    }
  })()
}

/**
 * Subscribes to inspection change events with automatic reconnect. Returns an
 * unsubscribe function. Polling remains the fallback whenever the stream is
 * unavailable (proxy buffering, older server, offline tab).
 *
 * All subscribers share a single SSE connection (reference counted); the
 * connection is torn down when the last subscriber unsubscribes.
 */
export function subscribeInspectionEvents(
  onEvent: (event: InspectionEventPayload) => void,
  options: InspectionEventStreamOptions = {},
): () => void {
  if (options.signal?.aborted) return () => {}

  const subscriber: InspectionEventSubscriber = {
    onEvent,
    onConnectionChange: options.onConnectionChange,
  }
  inspectionEventSubscribers.add(subscriber)

  if (inspectionEventController === null) {
    const controller = new AbortController()
    inspectionEventController = controller
    inspectionEventConnected = false
    inspectionEventRunId += 1
    runInspectionEventLoop(controller, inspectionEventRunId)
  } else if (inspectionEventConnected) {
    try {
      options.onConnectionChange?.(true)
    } catch {
      // A single subscriber must never break the others.
    }
  }

  let unsubscribed = false
  const unsubscribe = () => {
    if (unsubscribed) return
    unsubscribed = true
    options.signal?.removeEventListener("abort", abort)
    if (!inspectionEventSubscribers.delete(subscriber)) return
    try {
      options.onConnectionChange?.(false)
    } catch {
      // A single subscriber must never break the others.
    }
    if (inspectionEventSubscribers.size === 0) {
      const controller = inspectionEventController
      inspectionEventController = null
      inspectionEventConnected = false
      inspectionEventRunId += 1
      controller?.abort()
    }
  }
  const abort = () => {
    unsubscribe()
  }
  if (options.signal) {
    options.signal.addEventListener("abort", abort, { once: true })
    if (options.signal.aborted) abort()
  }

  return unsubscribe
}
