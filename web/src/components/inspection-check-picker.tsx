import { useId } from "react"

import { Checkbox } from "@/components/ui/checkbox"
import type { InspectionCheckId } from "@/lib/api"
import { INSPECTION_CHECKS } from "@/lib/inspection-checks"
import { t } from "@/lib/i18n"

/**
 * Multi-select for the inspection check catalog. Used by the batch, schedule
 * and node-list queue dialogs so the ids and labels only live in one place.
 */
export function InspectionCheckPicker({
  value,
  onChange,
  disabled = false,
  hint,
}: {
  value: InspectionCheckId[]
  onChange: (value: InspectionCheckId[]) => void
  disabled?: boolean
  hint?: string
}) {
  const idBase = useId()
  const selectAllId = `${idBase}-select-all`
  const allSelected = value.length === INSPECTION_CHECKS.length

  const toggle = (id: InspectionCheckId, checked: boolean) => {
    if (checked) {
      if (value.includes(id)) return
      onChange([...value, id])
      return
    }
    onChange(value.filter((item) => item !== id))
  }

  return (
    <fieldset className="space-y-2">
      <legend className="text-sm font-medium">{t("Checks")}</legend>
      <div className="rounded-lg border bg-muted/20 p-3">
        <div className="flex min-h-11 items-center gap-2 text-sm font-medium">
          <Checkbox
            id={selectAllId}
            aria-label={t("Select all / clear all")}
            checked={allSelected ? true : value.length > 0 ? "indeterminate" : false}
            onCheckedChange={(checked) => {
              onChange(checked === true ? INSPECTION_CHECKS.map((item) => item.id) : [])
            }}
            disabled={disabled}
          />
          <span>{t("Select all / clear all")}</span>
        </div>
        <div className="mt-2 grid gap-1 sm:grid-cols-2">
          {INSPECTION_CHECKS.map((item) => (
            <div
              key={item.id}
              title={t(item.description)}
              className="flex min-h-9 items-center gap-2 rounded-md px-1 text-sm max-md:min-h-11"
            >
              <Checkbox
                id={`${idBase}-check-${item.id}`}
                aria-label={t(item.label)}
                checked={value.includes(item.id)}
                onCheckedChange={(checked) => toggle(item.id, checked === true)}
                disabled={disabled}
              />
              <span className="min-w-0 font-medium">{t(item.label)}</span>
            </div>
          ))}
        </div>
      </div>
      {hint ? <p className="text-xs text-muted-foreground">{hint}</p> : null}
    </fieldset>
  )
}
