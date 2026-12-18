/**
 * Pure helpers for the node list's numeric range filters: parse/validate the
 * typed drafts, normalize them before applying, and turn them into URL params.
 * Free of app imports so they can be unit-tested directly.
 */

/** Bound enough for the backend int32 range columns. */
export const RANGE_INTEGER_MAX = 2_147_483_647

export type NodeRangeKeyLike =
  | "latencyMin"
  | "latencyMax"
  | "minSpeedMbps"
  | "minScore"
  | "minUnlockCount"
  | "lastSeenWithin"
  | "lastCheckedWithin"

export interface NodeRangeStateLike {
  latencyMin: string
  latencyMax: string
  minSpeedMbps: string
  minScore: string
  minUnlockCount: string
  lastSeenWithin: string
  lastCheckedWithin: string
}

export type NodeRangeField = Exclude<NodeRangeKeyLike, "lastSeenWithin" | "lastCheckedWithin">

export interface NodeRangeDraftError {
  field: NodeRangeField
  message: string
}

/** Mbps text to integer bps, or null when the value is unusable. */
export function mbpsToBps(value: string): number | null {
  if (!value.trim()) return null
  const mbps = Number(value)
  if (!Number.isFinite(mbps) || mbps < 0) return null
  const bps = Math.round(mbps * 1_000_000)
  return Number.isSafeInteger(bps) ? bps : null
}

/** Strips a Mbps draft to digits, one dot and at most six decimals. */
export function sanitizeSpeedText(raw: string): string {
  const negative = raw.trimStart().startsWith("-")
  let cleaned = raw.replace(/[^\d.]/g, "")
  const dot = cleaned.indexOf(".")
  if (dot >= 0) {
    const whole = cleaned.slice(0, dot) || "0"
    const fraction = cleaned
      .slice(dot + 1)
      .replace(/\./g, "")
      .slice(0, 6)
    cleaned = `${whole}.${fraction}`
  }
  if (!/\d/.test(cleaned)) return negative ? "-" : ""
  return (negative ? "-" : "") + cleaned.slice(0, 12)
}

/** Canonical Mbps text: no leading/trailing zeros and at most six decimals. */
export function normalizeSpeedText(value: string): string {
  return String(Number(value))
}

export const RANGE_INTEGER_DRAFT = /^\d{1,9}$/
// A trailing decimal point is a typeable intermediate state, not an error.
export const RANGE_SPEED_DRAFT = /^\d{1,12}(\.\d{0,6})?$/
export const RANGE_SPEED_COMPLETE = /^\d{1,12}(\.\d{1,6})?$/

export function isRangeIntegerDraft(value: string): boolean {
  return value === "" || RANGE_INTEGER_DRAFT.test(value)
}

export const RANGE_ORDER_MESSAGE =
  "Minimum latency must be less than or equal to maximum latency."
export const RANGE_SCORE_MESSAGE = "Score must be between 0 and 100."
export const RANGE_INTEGER_MESSAGE = "Enter a whole number."
export const RANGE_SPEED_MESSAGE = "Enter a non-negative speed in Mbps."

/** Field-level draft errors; each input marks itself invalid from this list. */
export function rangeDraftErrors(state: NodeRangeStateLike): NodeRangeDraftError[] {
  const errors: NodeRangeDraftError[] = []
  for (const field of [
    "latencyMin",
    "latencyMax",
    "minScore",
    "minUnlockCount",
  ] as const) {
    if (!isRangeIntegerDraft(state[field])) {
      errors.push({ field, message: RANGE_INTEGER_MESSAGE })
    }
  }
  if (state.minSpeedMbps && !RANGE_SPEED_DRAFT.test(state.minSpeedMbps)) {
    errors.push({ field: "minSpeedMbps", message: RANGE_SPEED_MESSAGE })
  } else if (
    state.minSpeedMbps &&
    RANGE_SPEED_COMPLETE.test(state.minSpeedMbps) &&
    mbpsToBps(state.minSpeedMbps) === null
  ) {
    // Values whose bps form exceeds a safe integer would silently drop the
    // throughput token on apply; reject them while the user can still fix it.
    errors.push({ field: "minSpeedMbps", message: RANGE_SPEED_MESSAGE })
  }
  if (
    isRangeIntegerDraft(state.latencyMin) &&
    isRangeIntegerDraft(state.latencyMax) &&
    state.latencyMin &&
    state.latencyMax &&
    Number(state.latencyMin) > Number(state.latencyMax)
  ) {
    errors.push(
      { field: "latencyMin", message: RANGE_ORDER_MESSAGE },
      { field: "latencyMax", message: RANGE_ORDER_MESSAGE },
    )
  }
  if (
    isRangeIntegerDraft(state.minScore) &&
    state.minScore &&
    Number(state.minScore) > 100
  ) {
    errors.push({ field: "minScore", message: RANGE_SCORE_MESSAGE })
  }
  return errors
}

/** A draft applies only when every field is complete and no error is showing. */
export function rangeStateApplicable(state: NodeRangeStateLike): boolean {
  if (rangeDraftErrors(state).length > 0) return false
  // "1." is a typeable intermediate state; defer until a decimal digit lands.
  if (state.minSpeedMbps.endsWith(".")) return false
  return true
}

/** Collapses leading zeros and trailing decimals before applying. */
export function normalizeRangeState(state: NodeRangeStateLike): NodeRangeStateLike {
  const integer = (value: string) =>
    value && Number.isSafeInteger(Number(value)) ? String(Number(value)) : ""
  const speed =
    state.minSpeedMbps && RANGE_SPEED_COMPLETE.test(state.minSpeedMbps)
      ? normalizeSpeedText(state.minSpeedMbps)
      : ""
  return {
    latencyMin: integer(state.latencyMin),
    latencyMax: integer(state.latencyMax),
    minSpeedMbps: speed,
    minScore: integer(state.minScore),
    minUnlockCount: integer(state.minUnlockCount),
    lastSeenWithin: state.lastSeenWithin,
    lastCheckedWithin: state.lastCheckedWithin,
  }
}

/** Keeps numeric drafts typeable. Whole-number fields keep the raw text so a
 * pasted "1.5" stays visible and invalid instead of silently becoming 15. */
export function sanitizeRangeInput(key: NodeRangeKeyLike, raw: string): string {
  if (key === "lastSeenWithin" || key === "lastCheckedWithin") return raw
  if (key === "minSpeedMbps") return sanitizeSpeedText(raw)
  return raw.slice(0, 12)
}

export function rangeIntegerParam(raw: string | null): string {
  const value = (raw ?? "").trim()
  if (!/^\d{1,9}$/.test(value)) return ""
  const parsed = Number(value)
  if (!Number.isSafeInteger(parsed) || parsed > RANGE_INTEGER_MAX) return ""
  return String(parsed)
}

export function rangeSpeedParam(raw: string | null): string {
  // Same cleaning as the input: over-precise URLs are normalized to six
  // decimals instead of dropping the filter entirely.
  const value = sanitizeSpeedText(raw ?? "")
  if (!value || !RANGE_SPEED_COMPLETE.test(value)) return ""
  const normalized = normalizeSpeedText(value)
  return mbpsToBps(normalized) == null ? "" : normalized
}