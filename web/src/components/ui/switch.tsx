import * as React from "react"

import { cn } from "@/lib/utils"

/** Accessible on/off switch rendered as a role="switch" button. */
function Switch({
  className,
  checked,
  onCheckedChange,
  disabled,
  onClick,
  ...props
}: Omit<React.ComponentProps<"button">, "onChange" | "children"> & {
  checked: boolean
  onCheckedChange?: (checked: boolean) => void
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      data-slot="switch"
      data-state={checked ? "checked" : "unchecked"}
      disabled={disabled}
      {...props}
      onClick={(event) => {
        // Radix TooltipTrigger (asChild) injects its own onClick through props.
        // Run it first, then toggle unless another handler cancelled the click.
        onClick?.(event)
        if (event.defaultPrevented) return
        onCheckedChange?.(!checked)
      }}
      className={cn(
        "relative inline-flex h-5 w-9 shrink-0 items-center rounded-full border transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/50 disabled:cursor-not-allowed disabled:opacity-60",
        checked ? "border-primary bg-primary" : "border-border bg-muted",
        className
      )}
    >
      <span
        aria-hidden="true"
        className={cn(
          "size-4 rounded-full bg-card shadow-sm transition-transform",
          checked ? "translate-x-[16px]" : "translate-x-[2px]"
        )}
      />
    </button>
  )
}

export { Switch }
