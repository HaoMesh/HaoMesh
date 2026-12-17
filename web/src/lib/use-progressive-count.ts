import { useEffect, useState } from "react"

// Progressive list rendering.
//
// A routing rule list is 350 rows of about twenty elements each, so mounting it
// in one commit spends most of a frame on DOM the user cannot see yet. This
// renders a first screen synchronously, then appends the rest in slices on
// animation frames, so the page paints immediately and fills in while the user
// is already reading.
//
// The slice size is chosen so each frame stays well inside a 16ms budget; a
// larger first screen would paint later, a smaller one would leave visible
// gaps while scrolling.

export const FIRST_SCREEN = 40
export const SLICE = 60

/** The slice schedule for a list of `total` items, used by the hook and tests. */
export function nextVisibleCount(current: number, total: number): number {
  if (current >= total) return total
  return Math.min(current + SLICE, total)
}

/**
 * Returns how many items of a list of `total` should be rendered right now.
 *
 * It grows to `total` in slices after the first paint, and jumps straight to
 * `total` when the list shrinks (a filter narrowed it) so a filtered result is
 * never partially rendered.
 */
export function useProgressiveCount(total: number): number {
  const [count, setCount] = useState(() => Math.min(total, FIRST_SCREEN))

  useEffect(() => {
    if (count >= total) return
    let cancelled = false
    let handle = 0
    const step = () => {
      if (cancelled) return
      setCount((current) => {
        const next = nextVisibleCount(current, total)
        if (next < total) handle = requestAnimationFrame(step)
        return next
      })
    }
    handle = requestAnimationFrame(step)
    return () => {
      cancelled = true
      cancelAnimationFrame(handle)
    }
    // `count` is deliberately absent: the effect restarts only when the list
    // size changes, otherwise every slice would cancel the previous frame.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [total])

  // A narrower list (a filter narrowed it) renders in full at once.
  return Math.min(count, total)
}
