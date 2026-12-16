import * as React from "react"
import { cn } from "@/lib/utils"

function Input({ className, type, ...props }: React.ComponentProps<"input">) {
  return (
    <input
      type={type}
      data-slot="input"
      className={cn(
        "h-8 w-full min-w-0 rounded-md border border-line bg-surface dark:bg-inset px-2.5 py-1 text-[13px] text-fg t-color outline-none file:inline-flex file:h-6 file:border-0 file:bg-transparent file:text-[13px] file:font-medium file:text-fg placeholder:text-fg-tertiary hover:border-line-strong focus-visible:border-focus focus-visible:ring-3 focus-visible:ring-focus/25 disabled:pointer-events-none disabled:cursor-not-allowed disabled:bg-inset disabled:opacity-50 aria-invalid:border-[var(--red-solid)] aria-invalid:ring-3 aria-invalid:ring-[var(--red-bg)]",
        className
      )}
      {...props}
    />
  )
}

export { Input }
