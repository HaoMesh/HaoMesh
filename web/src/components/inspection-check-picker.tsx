import { ChevronDown } from "lucide-react"

import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import type { InspectionCheckId } from "@/lib/api"
import { INSPECTION_CHECKS } from "@/lib/inspection-checks"
import { t } from "@/lib/i18n"

/**
 * Multi-select for the inspection check catalog. A dropdown keeps the ten
 * checks on one line while each row still states what it measures, so the list
 * doubles as the reference for what a batch will report.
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
  const summary =
    value.length === 0
      ? t("No checks selected")
      : allSelected
        ? t("All {total} checks", { total: INSPECTION_CHECKS.length })
        : t("{count} of {total} checks", {
            count: value.length,
            total: INSPECTION_CHECKS.length,
          })

  const toggle = (id: InspectionCheckId, checked: boolean) => {
    if (checked) {
      if (value.includes(id)) return
      onChange([...value, id])
      return
    }
    onChange(value.filter((item) => item !== id))
  }

  return (
    <div className="space-y-1.5">
      <span className="text-sm font-medium">{t("Checks")}</span>
      <DropdownMenu>
        <DropdownMenuTrigger asChild disabled={disabled}>
          <Button
            type="button"
            variant="outline"
            className="w-full justify-between font-normal"
            disabled={disabled}
          >
            <span className="truncate text-left">{summary}</span>
            <ChevronDown className="size-4 opacity-50" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align="start"
          className="max-h-[min(60vh,26rem)] w-[var(--radix-dropdown-menu-trigger-width)] min-w-72 overflow-y-auto"
        >
          <DropdownMenuCheckboxItem
            checked={allSelected}
            onCheckedChange={(checked) =>
              onChange(checked === true ? INSPECTION_CHECKS.map((item) => item.id) : [])
            }
            onSelect={(event) => event.preventDefault()}
          >
            {t("Select all / clear all")}
          </DropdownMenuCheckboxItem>
          <DropdownMenuSeparator />
          {INSPECTION_CHECKS.map((item) => (
            <DropdownMenuCheckboxItem
              key={item.id}
              checked={value.includes(item.id)}
              onCheckedChange={(checked) => toggle(item.id, checked === true)}
              onSelect={(event) => event.preventDefault()}
              className="items-start border-b border-hairline/60 pb-2 last:border-b-0"
            >
              <span className="min-w-0">
                <span className="font-medium">{t(item.label)}</span>
                <span className="mt-0.5 block text-xs leading-snug text-fg-secondary">
                  {t(item.description)}
                </span>
              </span>
            </DropdownMenuCheckboxItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      {hint ? <p className="text-xs text-muted-foreground">{hint}</p> : null}
    </div>
  )
}
