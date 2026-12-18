import { Search } from "lucide-react"

import { cn } from "@/lib/utils"
import { Input } from "@/components/ui/input"
import { t } from "@/lib/i18n"
import { JOB_STATUS_FILTERS, STATUS_META, type JobStatusFilter } from "@/lib/inspection-format"

export interface BatchFilterBarProps {
  query: string
  onQueryChange: (next: string) => void
  statusFilter: JobStatusFilter
  onStatusFilterChange: (next: JobStatusFilter) => void
}

/** Title, search box and status chips above the detection batch list. */
export function BatchFilterBar({
  query,
  onQueryChange,
  statusFilter,
  onStatusFilterChange,
}: BatchFilterBarProps) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h2 className="text-sm font-semibold text-foreground">{t("Detection logs")}</h2>
      <div className="relative w-full sm:max-w-xs">
        <Search
          className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
          aria-hidden="true"
        />
        <Input
          value={query}
          onChange={(event) => onQueryChange(event.target.value)}
          placeholder={t("Search batches…")}
          aria-label={t("Search batches")}
          className="h-8 pl-9 text-xs"
        />
      </div>
      <div role="group" aria-label={t("Filter logs by status")} className="flex flex-wrap gap-1">
        {JOB_STATUS_FILTERS.map((status) => {
          const selected = statusFilter === status
          return (
            <button
              key={status}
              type="button"
              aria-pressed={selected}
              onClick={() => onStatusFilterChange(status)}
              className={cn(
                "rounded-md px-2 py-0.5 text-xs transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring",
                selected
                  ? "bg-primary/12 font-medium text-primary"
                  : "text-muted-foreground hover:bg-muted/60 hover:text-foreground",
              )}
            >
              {status === "all" ? t("All") : t(STATUS_META[status].label)}
            </button>
          )
        })}
      </div>
    </div>
  )
}