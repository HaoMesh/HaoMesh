import { Columns3, LayoutGrid, Table2 } from "lucide-react"

import { Button } from "@/components/ui/button"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import type { NodeFacets, NodeGroupDimension } from "@/lib/api"
import type { NodeView } from "@/pages/nodes/node-query-helpers"
import { t } from "@/lib/i18n"
import {
  GROUP_BY_NONE,
  GROUP_BY_OPTIONS,
  SORT_OPTIONS,
  facetCount,
  facetCountSuffix,
} from "@/pages/nodes/node-query-helpers"

export interface NodeListToolbarProps {
  facets: NodeFacets | null | undefined
  sourceCategory: string
  onSourceCategoryChange: (value: string) => void
  view: NodeView
  onViewChange: (value: NodeView) => void
  tableEnabled: boolean
  onOpenColumns: () => void
  groupBy: NodeGroupDimension | ""
  onGroupByChange: (value: NodeGroupDimension | "") => void
  sortValue: string
  onSortChange: (value: string) => void
  standardSort: boolean
  customSortLabel: string
}

/**
 * Source-category segmented control plus the view / columns / group-by / sort
 * controls of the node list. Sits on the same row as the Filters button.
 */
export function NodeListToolbar({
  facets,
  sourceCategory,
  onSourceCategoryChange,
  view,
  onViewChange,
  tableEnabled,
  onOpenColumns,
  groupBy,
  onGroupByChange,
  sortValue,
  onSortChange,
  standardSort,
  customSortLabel,
}: NodeListToolbarProps) {
  return (
    <>
      <div className="max-w-full overflow-x-auto">
        <ToggleGroup
          type="single"
          value={sourceCategory || "all"}
          onValueChange={(value) =>
            onSourceCategoryChange(value === "all" ? "" : value)
          }
          aria-label={t("Source category")}
        >
          <ToggleGroupItem value="all">{t("All")}</ToggleGroupItem>
          <ToggleGroupItem value="paid_subscription">
            {t("Paid subscription")}
            {facetCountSuffix(facetCount(facets?.sourceCategory, "paid_subscription"))}
          </ToggleGroupItem>
          <ToggleGroupItem value="public_free">
            {t("Public free")}
            {facetCountSuffix(facetCount(facets?.sourceCategory, "public_free"))}
          </ToggleGroupItem>
          <ToggleGroupItem value="wild">
            {t("Wild")}
            {facetCountSuffix(facetCount(facets?.sourceCategory, "wild"))}
          </ToggleGroupItem>
          <ToggleGroupItem value="transparent">
            {t("Transparent")}
            {facetCountSuffix(facetCount(facets?.sourceCategory, "transparent"))}
          </ToggleGroupItem>
          <ToggleGroupItem value="unclassified">
            {t("Unclassified")}
            {facetCountSuffix(facetCount(facets?.sourceCategory, "unclassified"))}
          </ToggleGroupItem>
        </ToggleGroup>
      </div>
      <div className="ml-auto flex flex-wrap items-center gap-2">
        <ToggleGroup
          type="single"
          value={view}
          onValueChange={(value) => {
            if (value === "table" || value === "cards") onViewChange(value)
          }}
          aria-label={t("View mode")}
          className="shrink-0"
        >
          <ToggleGroupItem
            value="table"
            disabled={!tableEnabled}
            aria-label={t("Table view")}
            title={
              tableEnabled
                ? t("Table view")
                : t("Table view requires at least 1024px")
            }
          >
            <Table2 className="size-3.5" aria-hidden="true" />
            <span className="hidden sm:inline">{t("Table")}</span>
          </ToggleGroupItem>
          <ToggleGroupItem value="cards" aria-label={t("Card view")} title={t("Card view")}>
            <LayoutGrid className="size-3.5" aria-hidden="true" />
            <span className="hidden sm:inline">{t("Cards")}</span>
          </ToggleGroupItem>
        </ToggleGroup>
        <Button variant="outline" size="sm" onClick={onOpenColumns}>
          <Columns3 className="size-4" aria-hidden="true" />
          {t("Columns")}
        </Button>
        <Select
          value={groupBy || GROUP_BY_NONE}
          onValueChange={(value) =>
            onGroupByChange(
              value === GROUP_BY_NONE ? "" : (value as NodeGroupDimension),
            )
          }
        >
          <SelectTrigger className="h-8 w-40" aria-label={t("Group by")}>
            <SelectValue placeholder={t("Group by")} />
          </SelectTrigger>
          <SelectContent align="end">
            {GROUP_BY_OPTIONS.map((option) => (
              <SelectItem
                key={option.value || GROUP_BY_NONE}
                value={option.value || GROUP_BY_NONE}
              >
                <span className="inline-flex items-center gap-2">
                  {option.icon ? (
                    <option.icon
                      className="size-3.5 text-muted-foreground"
                      aria-hidden="true"
                    />
                  ) : null}
                  {t(option.label)}
                </span>
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select value={sortValue} onValueChange={onSortChange}>
          <SelectTrigger className="h-8 w-56" aria-label={t("Sort")}>
            <SelectValue placeholder={t("Sort")} />
          </SelectTrigger>
          <SelectContent align="end">
            {standardSort ? null : (
              <SelectItem value={sortValue}>{customSortLabel}</SelectItem>
            )}
            {SORT_OPTIONS.map((option) => (
              <SelectItem key={option.value} value={option.value}>
                {t(option.label)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
    </>
  )
}
