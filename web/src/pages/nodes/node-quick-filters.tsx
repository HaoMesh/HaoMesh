import { Check } from "lucide-react"

import { Button } from "@/components/ui/button"
import { t } from "@/lib/i18n"
import { QUICK_FILTERS, type QuickFilterId } from "@/lib/node-columns"
import { facetCountSuffix } from "@/pages/nodes/node-query-helpers"

export interface NodeQuickFiltersProps {
  quick: ReadonlySet<QuickFilterId>
  count: (id: QuickFilterId) => number | undefined
  onToggle: (id: QuickFilterId) => void
}

/** One row of quick-filter chips below the node filter toolbar. */
export function NodeQuickFilters({ quick, count, onToggle }: NodeQuickFiltersProps) {
  return (
    <div className="flex items-center gap-2 border-t border-border px-3 py-1.5">
      <span className="shrink-0 text-xs font-medium text-muted-foreground">{t("Quick filters")}</span>
      <div className="flex min-w-0 flex-1 items-center gap-1.5 overflow-x-auto pb-0.5">
        {QUICK_FILTERS.map((def) => {
          const active = quick.has(def.id)
          return (
            <Button
              key={def.id}
              type="button"
              size="xs"
              variant={active ? "secondary" : "outline"}
              aria-pressed={active}
              onClick={() => onToggle(def.id)}
              title={
                def.loadedOnly
                  ? t("Count over the loaded rows only.")
                  : t("Count over the full filtered catalog.")
              }
              className="rounded-full"
            >
              {active ? <Check className="size-3" aria-hidden="true" /> : null}
              {t(def.label)}
              {facetCountSuffix(count(def.id))}
            </Button>
          )
        })}
      </div>
    </div>
  )
}
