import type { ReactNode } from "react"

import { cn } from "@/lib/utils"

export interface DataToolbarChip {
  key: string
  label: string
  value?: string
  onRemove?: () => void
}

/**
 * Aggregated filter bar for high-density lists: one row holds the search box,
 * the facet controls and trailing actions; a second row, shown only when
 * filters are active, holds them as removable chips next to the counts.
 */
export function DataToolbar({
  children,
  actions,
  chips,
  onClearChips,
  summary,
  className,
}: {
  children?: ReactNode
  actions?: ReactNode
  chips?: readonly DataToolbarChip[]
  onClearChips?: () => void
  summary?: ReactNode
  className?: string
}) {
  const visibleChips = chips?.filter((chip) => chip.value !== "" && chip.value !== undefined) ?? []
  return (
    <div
      className={cn(
        "space-y-1.5 rounded-lg border border-hairline bg-surface px-2.5 py-1.5",
        className,
      )}
    >
      <div className="flex flex-wrap items-center gap-1.5">
        {children}
        {actions ? <div className="ml-auto flex flex-wrap items-center gap-1.5">{actions}</div> : null}
      </div>
      {visibleChips.length > 0 || summary ? (
        <div className="flex flex-wrap items-center gap-1.5 border-t border-hairline/70 pt-1.5 text-[11px] text-fg-secondary">
          {visibleChips.map((chip) => (
            <span
              key={chip.key}
              className="inline-flex h-6 items-center gap-1 rounded-full border border-hairline bg-inset pr-1 pl-2.5"
            >
              <span className="text-fg-tertiary">{chip.label}</span>
              {chip.value ? <span className="max-w-40 truncate font-mono text-fg">{chip.value}</span> : null}
              {chip.onRemove ? (
                <button
                  type="button"
                  aria-label={`Remove ${chip.label}`}
                  onClick={chip.onRemove}
                  className="grid size-4 place-items-center rounded-full text-fg-tertiary t-color hover:bg-hover hover:text-fg"
                >
                  <span aria-hidden="true">×</span>
                </button>
              ) : null}
            </span>
          ))}
          {visibleChips.length > 0 && onClearChips ? (
            <button
              type="button"
              onClick={onClearChips}
              className="h-6 rounded-full px-2 text-fg-tertiary t-color hover:bg-hover hover:text-fg"
            >
              Clear filters
            </button>
          ) : null}
          {summary ? <span className="ml-auto tabular-nums">{summary}</span> : null}
        </div>
      ) : null}
    </div>
  )
}
