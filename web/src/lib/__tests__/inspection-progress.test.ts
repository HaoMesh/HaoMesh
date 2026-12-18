import assert from "node:assert/strict"
import { describe, it } from "node:test"

import {
  isActiveJob,
  isActiveStatus,
  mergeActiveJobs,
  progressDone,
  progressPercent,
} from "../inspection-progress.ts"

const job = (over) => ({
  id: "j1",
  createdAt: "2026-12-18T00:00:00.000Z",
  status: "running",
  total: 100,
  completed: 0,
  failed: 0,
  skipped: 0,
  cancelled: 0,
  ...over,
})

describe("isActiveStatus / isActiveJob", () => {
  it("treats queued and running as active", () => {
    assert.equal(isActiveStatus("queued"), true)
    assert.equal(isActiveStatus("running"), true)
    assert.equal(isActiveStatus("completed"), false)
    assert.equal(isActiveRoleSafe(), true)
  })

  it("reads the status off a job", () => {
    assert.equal(isActiveJob(job({ status: "queued" })), true)
    assert.equal(isActiveJob(job({ status: "partial" })), false)
  })
})

function isActiveRoleSafe() {
  return isActiveStatus("failed") === false && isActiveStatus("cancelled") === false
}

describe("progressDone / progressPercent", () => {
  it("sums every finished item", () => {
    assert.equal(progressDone(job({ completed: 3, failed: 2, skipped: 1, cancelled: 4 })), 10)
  })

  it("rounds the percentage and caps at 100", () => {
    assert.equal(progressPercent(job({ total: 3, completed: 1 })), 33)
    assert.equal(progressPercent(job({ total: 10, completed: 10, failed: 5 })), 100)
  })

  it("returns null when the batch has no items", () => {
    assert.equal(progressPercent(job({ total: 0 })), null)
  })
})

describe("mergeActiveJobs", () => {
  it("keeps only active jobs and sorts newest first", () => {
    const merged = mergeActiveJobs(
      [job({ id: "old", createdAt: "2026-12-17T00:00:00.000Z", status: "queued" })],
      [job({ id: "new", createdAt: "2026-12-18T00:00:00.000Z", status: "running" })],
    )
    assert.deepEqual(merged.map((item) => item.id), ["new", "old"])
  })

  it("collapses a job that appears in both lists", () => {
    const merged = mergeActiveJobs(
      [job({ id: "dup", status: "queued" })],
      [job({ id: "dup", status: "running" })],
    )
    assert.equal(merged.length, 1)
    assert.equal(merged[0].status, "running")
  })

  it("drops finished jobs", () => {
    const merged = mergeActiveJobs([job({ id: "done", status: "completed" })], [])
    assert.deepEqual(merged, [])
  })
})
