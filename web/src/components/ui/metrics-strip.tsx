import type { ReactNode } from "react"

import { cn } from "@/lib/utils"

export type MetricTone = "default" | "success" | "warning" | "danger"

export interface MetricItem {
  key: string
  label: string
  value: number | string
  hint?: string
  tone?: MetricTone
  onClick?: () => void
  active?: boolean
}

const TONE_DOT: Record<MetricTone, string> = {
  default: "bg-fg-tertiary",
  success: "bg-status-success",
  warning: "bg-status-warning",
  danger: "bg-status-danger",
}

const TONE_VALUE: Record<MetricTone, string> = {
  default: "text-fg",
  success: "text-status-success",
  warning: "text-status-warning",
  danger: "text-status-danger",
}

function displayValue(value: number | string): string {
  return typeof value === "number" ? value.toLocaleString() : value
}

/**
 * Compact height for a row of counters. One line per metric instead of a card
 * grid keeps the table visible on short screens and leaves the vertical space
 * to the list itself.
 */
export function MetricsStrip({
  items,
  busy = false,
  className,
}: {
  items: readonly MetricItem[]
  busy?: boolean
  className?: string
}) {
  const content = (item: MetricItem): ReactNode => {
    const tone = item.tone ?? "default"
    return (
      <>
        <span className="flex min-w-0 items-center gap-1.5">
          <span className={cn("size-1.5 shrink-0 rounded-full", TONE_DOT[tone])} aria-hidden="true" />
          <span className="truncate text-[11px] text-fg-secondary">{item.label}</span>
        </span>
        <span className="flex items-baseline gap-1.5">
          <span className={cn("font-semibold tabular-nums text-sm", TONE_VALUE[tone])}>
            {displayValue(item.value)}
          </span>
          {item.hint ? (
            <span className="hidden truncate text-[11px] text-fg-tertiary xl:inline">{item.hint}</span>
          ) : null}
        </span>
      </>
    )
  }
  return (
    <div
      role="list"
      aria-busy={busy}
      className={cn(
        "flex flex-wrap items-stretch gap-0.5 rounded-lg border border-hairline bg-surface px-1.5 py-1",
        className,
      )}
    >
      {items.map((item) => {
        const shared = "flex min-w-0 flex-1 basis-40 items-center justify-between gap-3 rounded-md px-2 py-1"
        if (item.onClick) {
          return (
            <button
              key={item.key}
              type="button"
              role="listitem"
              aria-pressed={item.active ?? false}
              aria-label={
                item.hint
                  ? `${item.label}: ${displayValue(item.value)} · ${item.hint}`
                  : `${item.label}: ${displayValue(item.value)}`
              }
              onClick={item.onClick}
              className={cn(shared, "cursor-pointer text-left t-color hover:bg-hover/60", item.active && "bg-hover/70")}
            >
              {content(item)}
            </button>
          )
        }
        return (
          <div key={item.key} role="listitem" className={shared}>
            {content(item)}
          </div>
        )
      })}
    </div>
  )
}
