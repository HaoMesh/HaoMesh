/**
 * Pure progress/status helpers for the detection center. Typed against the
 * minimal job shape they read so they stay testable without app imports.
 */

export interface InspectionJobLike {
  id: string
  createdAt: string
  status: string
  total: number
  completed: number
  failed: number
  skipped: number
  cancelled: number
}

/** Queued or running — the states the running strip and polling care about. */
export function isActiveStatus(status: string): boolean {
  return status === "queued" || status === "running"
}

export function isActiveJob(job: { status: string }): boolean {
  return isActiveStatus(job.status)
}

/** Items already finished (successfully or not). */
export function progressDone(job: InspectionJobLike): number {
  return job.completed + job.failed + job.skipped + job.cancelled
}

/** Rounded done percentage, or null when the batch has no items yet. */
export function progressPercent(job: InspectionJobLike): number | null {
  if (job.total <= 0) return null
  return Math.min(100, Math.round((progressDone(job) / job.total) * 100))
}

/**
 * Merge the queued and running lists into one newest-first active snapshot.
 * Duplicates (a job that moved from queued to running) collapse by id.
 */
export function mergeActiveJobs<T extends { id: string; createdAt: string; status: string }>(
  queued: readonly T[] = [],
  running: readonly T[] = [],
): T[] {
  const byId = new Map<string, T>()
  // Running entries come last so a job that just started overwrites its stale
  // queued copy instead of the other way round.
  for (const job of [...queued, ...running]) {
    if (isActiveJob(job)) byId.set(job.id, job)
  }
  return [...byId.values()].sort(
    (a, b) => new Date(b.createdAt).getTime() - new Date(a.createdAt).getTime(),
  )
}