import type { ReactNode } from "react"

import { cn } from "@/lib/utils"

function PageHeader({
  title,
  description,
  actions,
  className,
}: {
  title: string
  description: ReactNode
  actions?: ReactNode
  className?: string
}) {
  return (
    <header
      className={cn(
        "flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between",
        className,
      )}
    >
      <div className="min-w-0">
        <h1 className="text-base leading-6 font-semibold tracking-[-0.011em] text-fg">
          {title}
        </h1>
        <p className="mt-0.5 max-w-[75ch] text-[13px] leading-5 text-fg-secondary">
          {description}
        </p>
      </div>
      {actions ? (
        <div className="flex w-full flex-wrap items-center gap-2 sm:w-auto sm:shrink-0 sm:justify-end">
          {actions}
        </div>
      ) : null}
    </header>
  )
}

export { PageHeader }
