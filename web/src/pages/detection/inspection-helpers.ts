import { ApiError } from "@/lib/api"
import { t } from "@/lib/i18n"

export const MIN_SCHEDULE_SECONDS = 300
export const MAX_NAME_LENGTH = 128

/**
 * Fixed intervals offered by the schedule form, largest first. Anything not in
 * this list is entered as a whole number of hours.
 */
export const SCHEDULE_INTERVAL_PRESETS = [
  { seconds: 604_800, label: "Every 7 days" },
  { seconds: 259_200, label: "Every 3 days" },
  { seconds: 86_400, label: "Every day" },
  { seconds: 43_200, label: "Every 12 hours" },
  { seconds: 21_600, label: "Every 6 hours" },
  { seconds: 3_600, label: "Every hour" },
  { seconds: 1_800, label: "Every 30 minutes" },
  { seconds: 300, label: "Every 5 minutes" },
] as const

const UNIT_SECONDS = [
  { seconds: 604_800, one: "Week", many: "Weeks" },
  { seconds: 86_400, one: "Day", many: "Days" },
  { seconds: 3_600, one: "Hour", many: "Hours" },
  { seconds: 60, one: "Minute", many: "Minutes" },
] as const

/**
 * Human summary used in lists and the form hint. It picks the largest unit that
 * divides the interval evenly, so 3600 reads back as "1 hour" not "60 minutes".
 * A whole day is spelled "24 hours" (1440 minutes never shows as minutes), while
 * multi-day intervals stay in days: 7 days reads "Every 7 days".
 */
export function describeInterval(seconds: number): string {
  const safe = Math.max(MIN_SCHEDULE_SECONDS, Math.floor(seconds))
  if (safe === 86_400) {
    return t("Every {count} {unit}", { count: 24, unit: t("Hours") })
  }
  for (const unit of UNIT_SECONDS) {
    if (safe % unit.seconds === 0) {
      const amount = safe / unit.seconds
      return t("Every {count} {unit}", {
        count: amount,
        unit: t(amount === 1 ? unit.one : unit.many),
      })
    }
  }
  return t("Every {count} {unit}", {
    count: Math.ceil(safe / 60),
    unit: t("Minutes"),
  })
}

/**
 * Compact live countdown until the next scheduled run: "03:12:05", or
 * "2 d 03:12:05" once the wait spans days. Values under a second round up so
 * the display only reaches 00:00:00 at the deadline itself.
 */
export function formatCountdown(remainingMs: number): string {
  const total = Math.max(0, Math.ceil(remainingMs / 1000))
  const days = Math.floor(total / 86_400)
  const hours = Math.floor((total % 86_400) / 3_600)
  const minutes = Math.floor((total % 3_600) / 60)
  const seconds = total % 60
  const clock = [hours, minutes, seconds]
    .map((value) => String(value).padStart(2, "0"))
    .join(":")
  return days > 0 ? t("{days} d {clock}", { days, clock }) : clock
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
        return t("A batch may target at most {count} nodes.", { count: 50000 })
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
