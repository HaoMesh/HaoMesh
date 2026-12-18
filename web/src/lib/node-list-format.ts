/** Label for the loaded-row counter above the list; "—" while a fetch runs. */
export function loadedCountLabel(
  groupBy: string,
  groupsLoading: boolean,
  displayCount: number,
  loading: boolean,
  nodeCount: number,
): string {
  if (groupBy) {
    return groupsLoading ? "—" : displayCount.toLocaleString()
  }
  return loading ? "—" : nodeCount.toLocaleString()
}

/** Statistic tile value: "—" until the stats response arrives. */
export function statValue(value: number | undefined): string {
  return value == null ? "—" : value.toLocaleString()
}

/** Group bucket label, or the raw key when no grouping is active. */
export function groupValueLabel(
  groupBy: string,
  key: string,
  labeler: (groupBy: string, key: string) => string,
): string {
  return groupBy ? labeler(groupBy, key) : key
}

/** Formats a nullable count; null/undefined renders as an em dash. */
export function formatCount(value: number | null | undefined): string {
  return value == null ? "—" : value.toLocaleString()
}

export interface ListShowingInput {
  /** A group dimension is active (rows come from per-group pages). */
  grouped: boolean
  /** Group pages are still loading. */
  groupsLoading: boolean
  /** The flat list is still loading. */
  loading: boolean
  /** Rows currently on screen. */
  shown: number
  /** Rows loaded into the client buffer. */
  loaded: number
  /** Rows matching the query on the server. */
  total: number | null
}

export interface ListShowingCounts {
  /** Formatted "shown" value, or an em dash while loading. */
  shown: string
  /** Formatted total. */
  total: string
  /** True when the list shows only the loaded slice of a bigger result set. */
  loadedOnly: boolean
}

/**
 * Decides the "Showing X of Y" numbers for the list footer. Grouped lists count
 * per-group pages, ungrouped lists know whether the buffer covers the total.
 */
export function listShowingCounts(input: ListShowingInput): ListShowingCounts {
  const total = formatCount(input.total)
  if (input.grouped) {
    return {
      shown: input.groupsLoading ? "—" : input.shown.toLocaleString(),
      total,
      loadedOnly: false,
    }
  }
  if (input.loading) {
    return { shown: "—", total, loadedOnly: false }
  }
  if (input.shown !== input.loaded) {
    return { shown: input.shown.toLocaleString(), total: formatCount(input.loaded), loadedOnly: true }
  }
  return { shown: input.loaded.toLocaleString(), total, loadedOnly: false }
}
