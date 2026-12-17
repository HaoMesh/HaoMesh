import { useId } from "react"

import { Checkbox } from "@/components/ui/checkbox"
import type { InspectionCheckId } from "@/lib/api"
import { INSPECTION_CHECKS } from "@/lib/inspection-checks"
import { t } from "@/lib/i18n"

/**
 * Multi-select for the inspection check catalog. Each row states what the check
 * measures, so the list doubles as the reference for what a batch will report.
 * Used by the batch, schedule and node-list queue dialogs.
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
      <legend className="text-sm font-medium">
        {t("Checks")}
        <span className="ml-1.5 font-normal text-muted-foreground">
          {t("({count} of {total} selected)", {
            count: value.length,
            total: INSPECTION_CHECKS.length,
          })}
        </span>
      </legend>
      <div className="rounded-lg border bg-muted/20 p-3">
        <div className="flex min-h-11 items-center gap-2 border-b border-border/60 pb-2 text-sm font-medium">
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
        <ul className="mt-2 space-y-0.5">
          {INSPECTION_CHECKS.map((item) => {
            const checked = value.includes(item.id)
            return (
              <li key={item.id}>
                <label
                  className="flex cursor-pointer items-start gap-2 rounded-md px-1 py-1.5 text-sm hover:bg-muted/50"
                  htmlFor={`${idBase}-check-${item.id}`}
                >
                  <Checkbox
                    id={`${idBase}-check-${item.id}`}
                    aria-label={t(item.label)}
                    checked={checked}
                    onCheckedChange={(next) => toggle(item.id, next === true)}
                    disabled={disabled}
                    className="mt-0.5"
                  />
                  <span className="min-w-0">
                    <span className="font-medium text-foreground">
                      {t(item.label)}
                    </span>
                    <span className="mt-0.5 block text-xs leading-snug text-muted-foreground">
                      {t(item.description)}
                    </span>
                  </span>
                </label>
              </li>
            )
          })}
        </ul>
      </div>
      {hint ? <p className="text-xs text-muted-foreground">{hint}</p> : null}
    </fieldset>
  )
}
