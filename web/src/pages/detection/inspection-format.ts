import { t } from "@/lib/i18n"
import { getInspectionJob } from "@/lib/api"
import type { InspectionItemStatus, InspectionJob, InspectionJobStatus } from "@/lib/api"

import {
  isActiveJob,
  isActiveStatus,
  mergeActiveJobs,
  progressDone,
  progressPercent,
} from "@/lib/inspection-progress"
import {
  ACTIVE_JOBS_LIMIT,
  AUTO_REFRESH_MS,
  ITEM_PAGE_SIZE,
  JOBS_PAGE_SIZE,
  JOB_STATUS_FILTERS,
  MAX_ITEM_REQUEST,
  MAX_JOBS_REQUEST,
  MAX_NAME_LENGTH,
  STATUS_META,
  durationParts,
  elapsedSeconds,
  inspectionDataText,
  withRetrySuffix,
  type JobStatusFilter,
} from "@/lib/inspection-format"

export {
  ACTIVE_JOBS_LIMIT,
  AUTO_REFRESH_MS,
  ITEM_PAGE_SIZE,
  JOBS_PAGE_SIZE,
  JOB_STATUS_FILTERS,
  MAX_ITEM_REQUEST,
  MAX_JOBS_REQUEST,
  MAX_NAME_LENGTH,
  STATUS_META,
  inspectionDataText,
  isActiveJob,
  isActiveStatus,
  mergeActiveJobs,
  progressDone,
  progressPercent,
  type JobStatusFilter,
}

export type InspectionStatusValue = InspectionJobStatus | InspectionItemStatus

export function formatDuration(start?: string, end?: string) {
  const seconds = elapsedSeconds(start, end)
  if (seconds == null) return "—"
  const parts = durationParts(seconds)
  if (parts.unit === "seconds") return t("{seconds}s", { seconds: parts.value })
  if (parts.unit === "minutes") {
    return t("{minutes}m {seconds}s", { minutes: parts.value, seconds: parts.extra })
  }
  return t("{hours}h {minutes}m", { hours: parts.value, minutes: parts.extra })
}

export function retryJobName(name: string) {
  return withRetrySuffix(name, t(" (retry)"))
}

export async function collectFailedNodeIds(job: InspectionJob) {
  const nodeIds: string[] = []
  for (
    let offset = 0;
    offset < job.total && nodeIds.length < job.failed;
    offset += MAX_ITEM_REQUEST
  ) {
    const page = await getInspectionJob(job.id, {
      itemLimit: MAX_ITEM_REQUEST,
      itemOffset: offset,
    })
    for (const item of page.items) {
      if (item.status === "failed") nodeIds.push(item.nodeId)
    }
    if (page.items.length === 0) break
  }
  return nodeIds
}
