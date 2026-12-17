import assert from "node:assert/strict"
import { describe, it } from "node:test"
import { FIRST_SCREEN, SLICE, nextVisibleCount } from "../use-progressive-count.ts"

describe("progressive list rendering", () => {
  it("shows a whole short list at once", () => {
    assert.equal(Math.min(10, FIRST_SCREEN), 10)
  })

  it("grows by one slice and stops at the total", () => {
    assert.equal(nextVisibleCount(FIRST_SCREEN, 350), FIRST_SCREEN + SLICE)
    assert.equal(nextVisibleCount(350 - 10, 350), 350)
    assert.equal(nextVisibleCount(350, 350), 350)
  })

  it("never exceeds the total when it shrinks mid-render", () => {
    assert.equal(nextVisibleCount(300, 20), 20)
  })
})
