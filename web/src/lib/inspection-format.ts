/**
 * Pure constants and formatting for the detection center: page sizes, request
 * caps, status badge metadata and the JSON/text flattening used by the item
 * inspector. Free of app imports so they can be unit-tested directly.
 */

export const AUTO_REFRESH_MS = 3000
export const ITEM_PAGE_SIZE = 100
// Backend cap per request; item offsets are supported up to 1e6.
export const MAX_ITEM_REQUEST = 500
export const JOBS_PAGE_SIZE = 50
export const MAX_JOBS_REQUEST = 200
// The running strip asks for queued and running batches directly instead of
// deriving them from the status-filtered Batches list.
export const ACTIVE_JOBS_LIMIT = 50
export const MAX_NAME_LENGTH = 128

export const JOB_STATUS_FILTERS = [
  "all",
  "queued",
  "running",
  "completed",
  "partial",
  "failed",
  "cancelled",
] as const

export type JobStatusFilter = (typeof JOB_STATUS_FILTERS)[number]

/** Badge label (translated at render) and class per inspection status. */
export const STATUS_META: Record<string, { label: string; className: string }> = {
  queued: { label: "Queued", className: "badge-warning" },
  running: { label: "Running", className: "badge-info" },
  completed: { label: "Completed", className: "badge-success" },
  partial: { label: "Partially completed", className: "badge-warning" },
  failed: { label: "Failed", className: "badge-danger" },
  skipped: { label: "Skipped", className: "badge-warning" },
  cancelled: { label: "Cancelled", className: "border-border text-ink-2" },
}

export interface DurationParts {
  /** Which translation key the caller should use. */
  unit: "seconds" | "minutes" | "hours"
  value: number
  /** Remainder for the compound units (seconds for minutes, minutes for hours). */
  extra: number
}

/**
 * Splits an elapsed duration into the largest sensible unit. Negative or
 * non-finite input collapses to zero so a clock skew never renders "-3s".
 */
export function durationParts(elapsedSeconds: number): DurationParts {
  const seconds = Number.isFinite(elapsedSeconds)
    ? Math.max(0, Math.floor(elapsedSeconds))
    : 0
  if (seconds < 60) return { unit: "seconds", value: seconds, extra: 0 }
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return { unit: "minutes", value: minutes, extra: seconds % 60 }
  const hours = Math.floor(minutes / 60)
  return { unit: "hours", value: hours, extra: minutes % 60 }
}

/** Seconds between two ISO timestamps; null when either is unusable. */
export function elapsedSeconds(start?: string, end?: string, now = Date.now()): number | null {
  if (!start) return null
  const startMs = new Date(start).getTime()
  if (Number.isNaN(startMs)) return null
  const endMs = end ? new Date(end).getTime() : now
  if (Number.isNaN(endMs)) return null
  return Math.max(0, Math.floor((endMs - startMs) / 1000))
}

/** Pretty-prints an inspection payload; strings pass through untouched. */
export function inspectionDataText(data: unknown): string {
  if (typeof data === "string") return data
  try {
    return JSON.stringify(data, null, 2) ?? String(data)
  } catch {
    return String(data)
  }
}

/** Truncates a name so the retry suffix still fits the server's 128-char cap. */
export function withRetrySuffix(name: string, suffix: string): string {
  const limit = MAX_NAME_LENGTH - suffix.length
  return `${name.slice(0, Math.max(1, limit))}${suffix}`
}