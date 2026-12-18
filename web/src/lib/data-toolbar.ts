/**
 * Pure helpers shared by the high-density operations toolbars. They stay free
 * of React so the chip/summary rules can be unit-tested without a DOM.
 */

/** One facet filter rendered as a removable chip under the toolbar row. */
export interface ToolbarFacet {
  key: string
  label: string
  value: string
  valueLabel?: string
}

/** Values that mean "no filter" for a facet. */
const EMPTY_FACET_VALUES = new Set(["", "all", "__all", "__any", "__none"])

/** Keeps only facets that actually narrow the result set. */
export function activeToolbarFacets(facets: readonly ToolbarFacet[]): ToolbarFacet[] {
  return facets.filter((facet) => !EMPTY_FACET_VALUES.has(facet.value))
}

/** "协议: vless" style chip text; falls back to the raw value. */
export function toolbarFacetLabel(facet: ToolbarFacet): string {
  const value = facet.valueLabel?.trim() || facet.value
  return `${facet.label}: ${value}`
}

/** Non-negative counts with shown never exceeding the total. */
export function clampToolbarCounts(
  shown: number,
  total: number,
): { shown: number; total: number } {
  const safeTotal = Number.isFinite(total) ? Math.max(0, Math.floor(total)) : 0
  const safeShown = Number.isFinite(shown) ? Math.max(0, Math.floor(shown)) : 0
  return { shown: Math.min(safeShown, safeTotal), total: safeTotal }
}
