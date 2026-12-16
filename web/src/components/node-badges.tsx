import { Globe2, Lock } from "lucide-react"

import { Badge } from "@/components/ui/badge"
import type { TrustClass } from "@/lib/api"
import { t } from "@/lib/i18n"
import { cn } from "@/lib/utils"

export function VisibilityBadge({ value }: { value: string }) {
  return (
    <Badge variant={value === "public" ? "default" : "secondary"}>
      {value === "public" ? <Globe2 /> : <Lock />}
      {t(value)}
    </Badge>
  )
}

export function TrustBadge({ value }: { value: TrustClass }) {
  const className =
    value === "T0" || value === "T1"
      ? "badge-success"
      : value === "T2"
        ? "badge-warning"
        : "badge-danger"
  return (
    <Badge variant="outline" className={className}>
      {value}
    </Badge>
  )
}

export function TierBadge({ value }: { value: string }) {
  const className =
    value === "core"
      ? "badge-success"
      : value === "good"
        ? "badge-good"
        : value === "flaky" || value === "probation"
          ? "badge-warning"
          : value === "dead"
            ? "badge-danger"
            : "border-border text-muted-foreground"
  return (
    <Badge variant="outline" className={cn("capitalize", className)}>
      {t(value)}
    </Badge>
  )
}
