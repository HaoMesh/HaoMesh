import { useEffect, useRef } from "react"

import {
  subscribeInspectionEvents,
  type InspectionEventPayload,
} from "@/lib/api"

interface UseInspectionEventsOptions {
  enabled?: boolean
  /** Coalesces bursts (one event per finished item) into one refresh. */
  debounceMs?: number
  /** Reports whether the underlying event stream is currently connected. */
  onConnectionChange?: (connected: boolean) => void
}

/**
 * Subscribes to the tenant-scoped inspection event stream and invokes the
 * handler after a short debounce. Polling in the caller stays the fallback.
 */
export function useInspectionEvents(
  handler: (event: InspectionEventPayload) => void,
  options: UseInspectionEventsOptions = {},
) {
  const { enabled = true, debounceMs = 600, onConnectionChange } = options
  const handlerRef = useRef(handler)
  const onConnectionChangeRef = useRef(onConnectionChange)

  useEffect(() => {
    handlerRef.current = handler
  }, [handler])

  useEffect(() => {
    onConnectionChangeRef.current = onConnectionChange
  }, [onConnectionChange])

  useEffect(() => {
    if (!enabled) return
    let timer: number | null = null
    let pending: InspectionEventPayload | null = null
    const stop = subscribeInspectionEvents(
      (event) => {
        pending = event
        if (timer !== null) return
        timer = window.setTimeout(() => {
          timer = null
          const latest = pending
          pending = null
          if (latest) handlerRef.current(latest)
        }, debounceMs)
      },
      {
        onConnectionChange: (connected) => {
          onConnectionChangeRef.current?.(connected)
        },
      },
    )
    return () => {
      if (timer !== null) window.clearTimeout(timer)
      stop()
    }
  }, [debounceMs, enabled])
}