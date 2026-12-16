import * as React from "react"
import { Progress as ProgressPrimitive } from "radix-ui"

import { cn } from "@/lib/utils"

function Progress({
  className,
  value,
  ...props
}: React.ComponentProps<typeof ProgressPrimitive.Root>) {
  return (
    <ProgressPrimitive.Root
      data-slot="progress"
      className={cn(
        "relative h-1.5 w-full overflow-hidden rounded-full bg-inset",
        className
      )}
      value={value}
      {...props}
    >
      <ProgressPrimitive.Indicator
        data-slot="progress-indicator"
        className="h-full w-full flex-1 bg-primary t-color"
        style={{ transform: `translateX(-${100 - (value ?? 0)}%)` }}
      />
    </ProgressPrimitive.Root>
  )
}

function ProgressLabel({
  label,
  children,
}: {
  label: string
  children?: React.ReactNode
}) {
  return (
    <span
      data-slot="progress-label"
      className="inline-flex flex-col gap-0.5 text-fg-secondary"
    >
      <span className="text-[11px] tracking-wide uppercase">{label}</span>
      {children}
    </span>
  )
}

function ProgressValue({ value }: { value: string }) {
  return (
    <strong
      data-slot="progress-value"
      className="font-mono text-sm font-semibold tabular-nums text-fg"
    >
      {value}
    </strong>
  )
}

export { Progress, ProgressLabel, ProgressValue }
