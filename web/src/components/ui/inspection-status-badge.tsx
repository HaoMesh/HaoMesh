import type { InspectionCheckStatus } from "@/lib/api"
import { Badge } from "@/components/ui/badge"
import { t } from "@/lib/i18n"
import { cn } from "@/lib/utils"

const STATUS_LABEL: Record<InspectionCheckStatus, string> = {
  ok: "Normal",
  blocked: "Restricted",
  unknown: "Unknown",
  error: "Error",
}

const STATUS_CLASS: Record<InspectionCheckStatus, string> = {
  ok: "badge-success",
  blocked: "badge-warning",
  unknown: "badge-info",
  error: "badge-danger",
}

export function InspectionStatusBadge({
  status,
  label,
  className,
}: {
  status: InspectionCheckStatus | string
  /** Override the visible text without changing the semantic status colour. */
  label?: string
  className?: string
}) {
  const key: InspectionCheckStatus =
    status === "ok" || status === "blocked" || status === "unknown" || status === "error"
      ? status
      : "unknown"
  return (
    <Badge variant="outline" className={cn("w-fit", STATUS_CLASS[key], className)}>
      {label ?? t(STATUS_LABEL[key])}
    </Badge>
  )
}
