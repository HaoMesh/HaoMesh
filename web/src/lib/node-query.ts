/**
 * Pure query-string assembly for the node list. Kept free of app imports so the
 * grouping/AND-joining rules can be unit-tested directly.
 */

/**
 * True when the expression contains an OR at parenthesis depth zero. Words are
 * split on whitespace and parentheses, and OR is case-insensitive — mirroring
 * the backend lexer (internal/query/query.go).
 */
export function hasTopLevelQueryOr(expression: string): boolean {
  let depth = 0
  let word = ""
  const flushWord = () => {
    const isOr = depth === 0 && word.toUpperCase() === "OR"
    word = ""
    return isOr
  }
  for (const char of expression) {
    if (char === "(") {
      if (flushWord()) return true
      depth += 1
    } else if (char === ")") {
      if (flushWord()) return true
      depth = Math.max(0, depth - 1)
    } else if (/\s/.test(char)) {
      if (flushWord()) return true
    } else {
      word += char
    }
  }
  return flushWord()
}

/**
 * Groups a raw q expression before it is ANDed with another term.
 *
 * The query language parses AND tighter than OR, so appending `AND <term>` to
 * `a OR b` would otherwise only constrain the `b` branch. Expressions without a
 * top-level OR are returned unchanged so ordinary queries keep their original
 * spelling.
 */
export function groupNodeQuery(expression: string): string {
  const trimmed = expression.trim()
  if (!trimmed) return ""
  return hasTopLevelQueryOr(trimmed) ? `(${trimmed})` : trimmed
}

/**
 * Joins the grouped raw expression with the filter terms by AND. Empty inputs
 * contribute nothing, so an empty filter set returns the raw expression as-is.
 */
export function composeNodeQuery(rawExpression: string, terms: readonly string[]): string {
  const rawQuery = groupNodeQuery(rawExpression)
  const active = terms.filter((term) => term.trim() !== "")
  if (!rawQuery) return active.join(" AND ")
  if (active.length === 0) return rawQuery
  return [rawQuery, ...active].join(" AND ")
}