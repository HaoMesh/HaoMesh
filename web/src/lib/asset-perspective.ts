/**
 * Pure helpers for the node list's "asset perspective" presets: removing a
 * preset clause from a query, applying one, and detecting which preset a query
 * already carries. Free of app imports so they can be unit-tested directly.
 */

import { groupNodeQuery } from "./node-query.ts"

export type AssetPerspective = "all" | "mainstream" | "free" | "transparent"

export const MAINSTREAM_PERSPECTIVE_QUERY =
  "srccat:paid_subscription OR srccat:unclassified OR promoted:mainstream"
export const FREE_POOL_PERSPECTIVE_QUERY = "srccat:public_free OR srccat:wild"
export const TRANSPARENT_PERSPECTIVE_QUERY = "srccat:transparent"

export function stripOuterParens(expr: string): string {
  const trimmed = expr.trim()
  if (trimmed.startsWith("(") && trimmed.endsWith(")")) {
    return trimmed.slice(1, -1).trim()
  }
  return trimmed
}

const PERSPECTIVE_CLAUSES = [
  MAINSTREAM_PERSPECTIVE_QUERY,
  FREE_POOL_PERSPECTIVE_QUERY,
  TRANSPARENT_PERSPECTIVE_QUERY,
]

/** Drops a leading/trailing perspective clause, or the whole query when it is only that clause. */
export function stripPerspectiveClause(rawQuery: string): string {
  const trimmed = rawQuery.trim()
  if (!trimmed) return ""
  for (const clause of PERSPECTIVE_CLAUSES) {
    if (trimmed === clause || stripOuterParens(trimmed) === clause) {
      return ""
    }
    const grouped = `(${clause})`
    if (trimmed.startsWith(`${grouped} AND `)) {
      return trimmed.slice(`${grouped} AND `.length).trim()
    }
    if (trimmed.endsWith(` AND ${grouped}`)) {
      return trimmed.slice(0, -` AND ${grouped}`.length).trim()
    }
  }
  return trimmed
}

/** Rewrites the query so it carries exactly the requested perspective. */
export function applyPerspectiveToQuery(
  rawQuery: string,
  perspective: AssetPerspective,
): string {
  const base = stripPerspectiveClause(rawQuery)
  if (perspective === "all") {
    // A bare srccat: filter left over from a preset is dropped rather than
    // becoming a dangling single-term query.
    if (/^(?:srccat|sourcecategory):[^\s()]+$/i.test(base)) {
      return ""
    }
    return base
  }
  const clause =
    perspective === "mainstream"
      ? MAINSTREAM_PERSPECTIVE_QUERY
      : perspective === "transparent"
        ? TRANSPARENT_PERSPECTIVE_QUERY
        : FREE_POOL_PERSPECTIVE_QUERY
  if (!base) return clause
  return `(${clause}) AND ${groupNodeQuery(base)}`
}

/**
 * Which perspective preset the current query (or the srccat filter) represents.
 * An explicit preset clause wins over the dropdown value.
 */
export function detectAssetPerspective(
  rawQuery: string,
  sourceCategory: string,
): AssetPerspective {
  const trimmed = rawQuery.trim()
  if (
    trimmed === TRANSPARENT_PERSPECTIVE_QUERY ||
    trimmed.includes(TRANSPARENT_PERSPECTIVE_QUERY)
  ) {
    return "transparent"
  }
  if (trimmed === FREE_POOL_PERSPECTIVE_QUERY || trimmed.includes(FREE_POOL_PERSPECTIVE_QUERY)) {
    return "free"
  }
  if (
    trimmed === MAINSTREAM_PERSPECTIVE_QUERY ||
    trimmed.includes(MAINSTREAM_PERSPECTIVE_QUERY)
  ) {
    return "mainstream"
  }
  if (sourceCategory === "public_free" || sourceCategory === "wild") {
    return "free"
  }
  if (sourceCategory === "transparent") {
    return "transparent"
  }
  if (sourceCategory === "paid_subscription" || sourceCategory === "unclassified") {
    return "mainstream"
  }
  return "all"
}