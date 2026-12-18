import { Search } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { t } from "@/lib/i18n"

export type RouteStatusFilterValue = "all" | "enabled" | "disabled"

export interface RoutingRulesToolbarProps {
  query: string
  status: RouteStatusFilterValue
  onQueryChange: (next: string) => void
  onStatusChange: (next: RouteStatusFilterValue) => void
  shown: number
  total: number
  hasFilters: boolean
  onClearFilters: () => void
}

/** Search + status filter row above the routing rule table. */
export function RoutingRulesToolbar({
  query,
  status,
  onQueryChange,
  onStatusChange,
  shown,
  total,
  hasFilters,
  onClearFilters,
}: RoutingRulesToolbarProps) {
  return (
    <div className="flex flex-wrap items-center gap-2">
      <div className="relative min-w-48 flex-1 sm:max-w-xs">
        <Search
          className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
          aria-hidden="true"
        />
        <Input
          value={query}
          onChange={(event) => onQueryChange(event.target.value)}
          placeholder={t("Search rules…")}
          aria-label={t("Search rules")}
          className="pl-9"
        />
      </div>
      <Select value={status} onValueChange={(value) => onStatusChange(value as RouteStatusFilterValue)}>
        <SelectTrigger className="w-36" aria-label={t("Filter by status")}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="all">{t("All statuses")}</SelectItem>
          <SelectItem value="enabled">{t("Enabled")}</SelectItem>
          <SelectItem value="disabled">{t("Disabled")}</SelectItem>
        </SelectContent>
      </Select>
      <span className="ml-auto text-xs text-muted-foreground">
        {t("Showing {shown} of {total}", { shown, total })}
      </span>
      {hasFilters ? (
        <Button variant="ghost" size="sm" onClick={onClearFilters}>
          {t("Clear filters")}
        </Button>
      ) : null}
    </div>
  )
}