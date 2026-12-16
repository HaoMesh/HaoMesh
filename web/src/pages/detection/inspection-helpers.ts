import { ApiError } from "@/lib/api"
import { t } from "@/lib/i18n"

export const MIN_SCHEDULE_SECONDS = 300
export const MAX_NAME_LENGTH = 128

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
