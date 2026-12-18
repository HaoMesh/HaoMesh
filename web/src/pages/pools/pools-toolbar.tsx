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

export type PoolStatusFilterValue =
  | "all"
  | "enabled"
  | "disabled"
  | "active"
  | "error"
  | "stopped"

export interface PoolsToolbarProps {
  query: string
  status: PoolStatusFilterValue
  onQueryChange: (next: string) => void
  onStatusChange: (next: PoolStatusFilterValue) => void
  shown: number
  total: number
  hasFilters: boolean
  onClearFilters: () => void
}

/**
 * Search + status filter row above the pool list, with the shown/total counter
 * and a clear-filters action when a filter is active.
 */
export function PoolsToolbar({
  query,
  status,
  onQueryChange,
  onStatusChange,
  shown,
  total,
  hasFilters,
  onClearFilters,
}: PoolsToolbarProps) {
  return (
    <div className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-card px-3 py-2">
      <div className="relative min-w-48 flex-1 sm:max-w-xs">
        <Search
          className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
          aria-hidden="true"
        />
        <Input
          value={query}
          onChange={(event) => onQueryChange(event.target.value)}
          placeholder={t("Search pools…")}
          aria-label={t("Search pools")}
          className="pl-9"
        />
      </div>
      <Select value={status} onValueChange={(value) => onStatusChange(value as PoolStatusFilterValue)}>
        <SelectTrigger className="w-40" aria-label={t("Filter by status")}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="all">{t("All statuses")}</SelectItem>
          <SelectItem value="enabled">{t("Config enabled")}</SelectItem>
          <SelectItem value="disabled">{t("Config disabled")}</SelectItem>
          <SelectItem value="active">{t("Gateway active")}</SelectItem>
          <SelectItem value="error">{t("Gateway error")}</SelectItem>
          <SelectItem value="stopped">{t("Gateway stopped")}</SelectItem>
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