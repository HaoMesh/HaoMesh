import { Check } from "lucide-react"

import { Button } from "@/components/ui/button"
import type { InspectionCheckId } from "@/lib/api"
import { INSPECTION_CHECKS } from "@/lib/inspection-checks"
import { t } from "@/lib/i18n"
import { cn } from "@/lib/utils"

/**
 * Multi-select chips for the inspection check catalog. Each chip carries the
 * check name and its one-line description, so picking checks doubles as the
 * reference for what a batch reports. Every chip shares one visual treatment.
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
  const allSelected = value.length === INSPECTION_CHECKS.length

  const toggle = (id: InspectionCheckId) => {
    if (disabled) return
    onChange(
      value.includes(id) ? value.filter((item) => item !== id) : [...value, id],
    )
  }

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-sm font-medium">
          {t("Checks")}
          <span className="ml-1.5 font-normal text-fg-secondary">
            {t("({count} of {total} selected)", {
              count: value.length,
              total: INSPECTION_CHECKS.length,
            })}
          </span>
        </span>
        <div className="flex items-center gap-1.5">
          <Button
            type="button"
            variant="ghost"
            size="xs"
            disabled={disabled || allSelected}
            onClick={() => onChange(INSPECTION_CHECKS.map((item) => item.id))}
          >
            {t("Select all")}
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="xs"
            disabled={disabled || value.length === 0}
            onClick={() => onChange([])}
          >
            {t("Clear all")}
          </Button>
        </div>
      </div>

      <ul className="grid gap-2 sm:grid-cols-2">
        {INSPECTION_CHECKS.map((item) => {
          const checked = value.includes(item.id)
          return (
            <li key={item.id}>
              <button
                type="button"
                role="checkbox"
                aria-checked={checked}
                aria-label={t(item.label)}
                disabled={disabled}
                onClick={() => toggle(item.id)}
                className={cn(
                  "flex w-full items-start gap-2.5 rounded-lg border px-3 py-2.5 text-left t-color outline-none",
                  "focus-visible:border-focus focus-visible:ring-3 focus-visible:ring-focus/25",
                  "disabled:cursor-not-allowed disabled:opacity-50",
                  checked
                    ? "border-primary bg-primary/10"
                    : "border-line bg-surface hover:border-line-strong hover:bg-hover dark:bg-inset",
                )}
              >
                <span
                  aria-hidden="true"
                  className={cn(
                    "mt-0.5 flex size-4 shrink-0 items-center justify-center rounded-[4px] border",
                    checked
                      ? "border-primary bg-primary text-primary-foreground"
                      : "border-line bg-surface dark:bg-inset",
                  )}
                >
                  {checked ? <Check className="size-3" /> : null}
                </span>
                <span className="min-w-0">
                  <span className="block text-[13px] font-medium text-fg">
                    {t(item.label)}
                  </span>
                  <span className="mt-0.5 block text-xs leading-snug text-fg-secondary">
                    {t(item.description)}
                  </span>
                </span>
              </button>
            </li>
          )
        })}
      </ul>
      {hint ? <p className="text-xs text-fg-secondary">{hint}</p> : null}
    </div>
  )
}
