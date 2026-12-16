import * as React from "react"
import { cn } from "@/lib/utils"

function Textarea({ className, ...props }: React.ComponentProps<"textarea">) {
  return (
    <textarea
      data-slot="textarea"
      className={cn(
        "flex field-sizing-content min-h-16 w-full rounded-md border border-line bg-surface dark:bg-inset px-2.5 py-1.5 text-[13px] text-fg t-color outline-none placeholder:text-fg-tertiary hover:border-line-strong focus-visible:border-focus focus-visible:ring-3 focus-visible:ring-focus/25 disabled:pointer-events-none disabled:cursor-not-allowed disabled:bg-inset disabled:opacity-50 aria-invalid:border-[var(--red-solid)] aria-invalid:ring-3 aria-invalid:ring-[var(--red-bg)]",
        className
      )}
      {...props}
    />
  )
}

export { Textarea }
