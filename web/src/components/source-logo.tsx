import { useState, type ReactNode } from "react"

import { cn } from "@/lib/utils"

export function SourceLogo({
  logo,
  fallback,
  className,
}: {
  logo?: string
  fallback?: ReactNode
  className?: string
}) {
  const [brokenUrl, setBrokenUrl] = useState<string | null>(null)
  const trimmed = logo?.trim() ?? ""

  if (trimmed.startsWith("emoji:")) {
    const glyph = trimmed.slice("emoji:".length).trim()
    if (glyph) {
      return (
        <div
          className={cn(
            "grid size-8 shrink-0 place-items-center rounded-md border border-border bg-muted/40 text-base leading-none select-none",
            className,
          )}
          aria-hidden="true"
        >
          {glyph}
        </div>
      )
    }
  }

  if (trimmed && brokenUrl !== trimmed) {
    return (
      <img
        src={trimmed}
        alt=""
        onError={() => setBrokenUrl(trimmed)}
        className={cn("size-8 shrink-0 rounded-md border border-border object-cover", className)}
      />
    )
  }

  return (
    <div
      className={cn(
        "grid size-8 shrink-0 place-items-center rounded-md border border-border bg-muted/40 text-xs font-semibold text-muted-foreground",
        className,
      )}
      aria-hidden="true"
    >
      {fallback ?? "?"}
    </div>
  )
}
