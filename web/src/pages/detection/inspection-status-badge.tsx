import { Badge } from "@/components/ui/badge"
import { t } from "@/lib/i18n"
import { STATUS_META, type InspectionStatusValue } from "@/pages/detection/inspection-format"

export function StatusBadge({ status }: { status: InspectionStatusValue }) {
  const meta = STATUS_META[status] ?? {
    label: status,
    className: "border-border text-ink-2",
  }
  return (
    <Badge variant="outline" className={meta.className}>
      {t(meta.label)}
    </Badge>
  )
}
