import * as React from "react"
import { cn } from "@/lib/utils"

function Section({
  title,
  description,
  actions,
  className,
  children,
  bordered = true,
}: {
  title: string
  description?: React.ReactNode
  actions?: React.ReactNode
  className?: string
  children: React.ReactNode
  bordered?: boolean
}) {
  return (
    <section
      data-slot="section"
      className={cn(
        bordered && "border-t border-hairline pt-5",
        "space-y-3",
        className
      )}
    >
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <h2 className="text-[13px] font-semibold text-fg leading-5">{title}</h2>
          {description ? (
            <p className="mt-0.5 text-[13px] leading-5 text-fg-secondary">
              {description}
            </p>
          ) : null}
        </div>
        {actions ? (
          <div className="flex shrink-0 items-center gap-2">{actions}</div>
        ) : null}
      </div>
      <div className="min-w-0">{children}</div>
    </section>
  )
}

export { Section }
