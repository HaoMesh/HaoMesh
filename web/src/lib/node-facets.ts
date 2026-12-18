/**
 * Pure facet helpers for the node list filters: looking a bucket up case
 * insensitively, summing several buckets, and rendering the " · N" suffix.
 * Free of app imports so they can be unit-tested directly.
 */

export interface FacetBucketLike {
  value: string
  count: number
}

/**
 * Count for one facet value, or undefined when the facet has no such bucket.
 * Comparison ignores case because country facets come back uppercase from the
 * API while the URL keeps lowercase-friendly semantics.
 */
export function facetCount(
  buckets: ReadonlyArray<FacetBucketLike> | undefined,
  value: string,
): number | undefined {
  if (!buckets) return undefined
  const needle = value.toLowerCase()
  const bucket = buckets.find((item) => item.value.toLowerCase() === needle)
  return bucket ? bucket.count : undefined
}

/** Sum over several facet values; undefined when none of them has a bucket. */
export function sumFacetCounts(
  buckets: ReadonlyArray<FacetBucketLike> | undefined,
  values: ReadonlyArray<string>,
): number | undefined {
  if (!buckets) return undefined
  let found = false
  let total = 0
  for (const value of values) {
    const count = facetCount(buckets, value)
    if (count == null) continue
    found = true
    total += count
  }
  return found ? total : undefined
}

/** Appends " · N" only when the facet actually has rows, never " · 0". */
export function facetCountSuffix(count: number | undefined): string {
  return count != null && count > 0 ? ` · ${count}` : ""
}