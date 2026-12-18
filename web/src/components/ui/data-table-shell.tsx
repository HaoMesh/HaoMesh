import type { ReactNode, Ref, UIEventHandler } from "react"

import { cn } from "@/lib/utils"

/**
 * Shared shell for virtualized data tables: a sticky header slot, an inner
 * scroll container the page hands to its virtualizer, and an optional footer.
 * Kept presentational so every page keeps its own row renderer.
 */
export function DataTableShell({
  header,
  children,
  footer,
  bodyRef,
  bodyClassName,
  className,
  ariaLabel,
  ariaRowCount,
  ariaColCount,
  ariaBusy,
  onScroll,
}: {
  header?: ReactNode
  children: ReactNode
  footer?: ReactNode
  bodyRef?: Ref<HTMLDivElement>
  bodyClassName?: string
  className?: string
  ariaLabel?: string
  ariaRowCount?: number
  ariaColCount?: number
  ariaBusy?: boolean
  onScroll?: UIEventHandler<HTMLDivElement>
}) {
  return (
    <div
      role="table"
      aria-label={ariaLabel}
      aria-rowcount={ariaRowCount}
      aria-colcount={ariaColCount}
      aria-busy={ariaBusy}
      className={cn("overflow-hidden rounded-lg border border-border bg-card", className)}
    >
      {header ? <div className="border-b border-border bg-muted/30">{header}</div> : null}
      <div ref={bodyRef} className={cn("overflow-auto", bodyClassName)} onScroll={onScroll}>
        {children}
      </div>
      {footer ? <div className="border-t border-border bg-surface">{footer}</div> : null}
    </div>
  )
}
