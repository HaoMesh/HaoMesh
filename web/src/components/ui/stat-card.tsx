import type { LucideIcon } from "lucide-react"

import { cn } from "@/lib/utils"
import { Card, CardContent } from "@/components/ui/card"

function StatCard({
  icon: Icon,
  label,
  value,
  hint,
  href,
  onClick,
  active = false,
  compact = false,
  bordered = true,
}: {
  icon: LucideIcon
  label: string
  value: number | string
  hint?: string
  href?: string
  onClick?: () => void
  active?: boolean
  compact?: boolean
  bordered?: boolean
}) {
  const displayValue =
    typeof value === "number" ? value.toLocaleString() : value
  const interactive = Boolean(href || onClick)
  const card = (
    <Card
      className={cn(
        "rounded-lg bg-surface py-0 shadow-none",
        bordered ? "border-hairline" : "border-transparent",
        interactive &&
          "t-color hover:border-line-strong hover:bg-hover/40",
        active && "border-line-strong bg-hover/60",
      )}
    >
      <CardContent
        className={cn(
          "flex items-center",
          compact ? "gap-2.5 p-3" : "gap-3 p-4",
        )}
      >
        <div
          className={cn(
            "flex shrink-0 items-center justify-center bg-inset text-fg-secondary",
            compact ? "size-8 rounded-md" : "size-9 rounded-lg",
            active && "bg-primary text-primary-foreground",
          )}
        >
          <Icon className={compact ? "size-3.5" : "size-4"} aria-hidden="true" />
        </div>
        <div className="min-w-0">
          <p className="text-xs text-fg-secondary">{label}</p>
          <p
            className={cn(
              "font-semibold tabular-nums tracking-[-0.015em] text-fg",
              compact ? "text-base" : "text-lg",
            )}
          >
            {displayValue}
          </p>
          {hint ? (
            <p className="mt-0.5 text-xs leading-snug text-fg-secondary">
              {hint}
            </p>
          ) : null}
        </div>
      </CardContent>
    </Card>
  )

  const accessibleName = hint
    ? `${label}: ${displayValue} · ${hint}`
    : `${label}: ${displayValue}`

  if (href) {
    return (
      <a
        href={href}
        aria-label={accessibleName}
        className="block h-full min-w-0 rounded-lg outline-none focus-visible:ring-3 focus-visible:ring-focus/25"
      >
        {card}
      </a>
    )
  }

  if (onClick) {
    return (
      <button
        type="button"
        onClick={onClick}
        aria-pressed={active}
        aria-label={accessibleName}
        className="block h-full w-full min-w-0 cursor-pointer rounded-lg text-left outline-none focus-visible:ring-3 focus-visible:ring-focus/25"
      >
        {card}
      </button>
    )
  }

  return card
}

export { StatCard }
