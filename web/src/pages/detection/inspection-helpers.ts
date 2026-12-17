import { ApiError } from "@/lib/api"
import { t } from "@/lib/i18n"

export const MIN_SCHEDULE_SECONDS = 300
export const MAX_NAME_LENGTH = 128

/** Interval units offered by the schedule form, largest first. */
export const SCHEDULE_INTERVAL_UNITS = [
  { id: "week", seconds: 604_800, label: "Weeks" },
  { id: "day", seconds: 86_400, label: "Days" },
  { id: "hour", seconds: 3_600, label: "Hours" },
  { id: "minute", seconds: 60, label: "Minutes" },
] as const

export type ScheduleIntervalUnit = (typeof SCHEDULE_INTERVAL_UNITS)[number]["id"]

/** One-tap intervals for the common cadences. */
export const SCHEDULE_INTERVAL_PRESETS: ReadonlyArray<{
  id: string
  seconds: number
  label: string
}> = [
  { id: "15m", seconds: 900, label: "Every 15 minutes" },
  { id: "30m", seconds: 1_800, label: "Every 30 minutes" },
  { id: "1h", seconds: 3_600, label: "Every hour" },
  { id: "6h", seconds: 21_600, label: "Every 6 hours" },
  { id: "12h", seconds: 43_200, label: "Every 12 hours" },
  { id: "1d", seconds: 86_400, label: "Every day" },
  { id: "7d", seconds: 604_800, label: "Every 7 days" },
]

/**
 * Splits an interval into the largest unit that divides it evenly, so a stored
 * 3600 seconds reads back as "1 hour" instead of "60 minutes".
 */
export function splitInterval(seconds: number): {
  amount: number
  unit: ScheduleIntervalUnit
} {
  const safe = Math.max(MIN_SCHEDULE_SECONDS, Math.floor(seconds))
  for (const candidate of SCHEDULE_INTERVAL_UNITS) {
    if (safe % candidate.seconds === 0) {
      return { amount: safe / candidate.seconds, unit: candidate.id }
    }
  }
  return { amount: Math.ceil(safe / 60), unit: "minute" }
}

/** Multiplies an amount/unit pair back into seconds for the API. */
export function joinInterval(amount: number, unit: ScheduleIntervalUnit): number {
  const found = SCHEDULE_INTERVAL_UNITS.find((item) => item.id === unit)
  if (!found) return MIN_SCHEDULE_SECONDS
  return Math.max(MIN_SCHEDULE_SECONDS, Math.round(amount) * found.seconds)
}

/** Human summary used in lists and the form hint. */
export function describeInterval(seconds: number): string {
  const { amount, unit } = splitInterval(seconds)
  // Singular unit keys are the labels shown in the unit picker.
  const unitKey = amount === 1 ? unit.slice(0, -1) : unit
  const labels: Record<string, string> = {
    minute: "Minutes",
    minutes: "Minutes",
    hour: "Hours",
    hours: "Hours",
    day: "Days",
    days: "Days",
    week: "Weeks",
    weeks: "Weeks",
  }
  return t("Every {count} {unit}", {
    count: amount,
    unit: t(labels[unitKey] ?? "Minutes"),
  })
}

export function defaultBatchTime() {
  return new Date().toLocaleString(undefined, {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  })
}

export function inspectionErrorMessage(err: unknown, fallback: string) {
  if (err instanceof ApiError) {
    switch (err.code) {
      case "job_limit":
        return t("Too many queued or running batches (limit 20).")
      case "too_many_nodes":
        return t("A batch may target at most 5000 nodes.")
      case "name_conflict":
        return t("A schedule with this name already exists.")
      case "invalid_scope":
        return t("The scope expression is not valid.")
      default:
        return err.message || fallback
    }
  }
  return err instanceof Error ? err.message : fallback
}
