import { t } from "@/lib/i18n"

export interface NodeListCountsProps {
  loaded: string
  total: string
  privateCount: string
  publicCount: string
  protocolCount: string
}

/**
 * Inline counters above the node list: how many rows are loaded out of the
 * filtered catalog, plus the private / public / protocol totals.
 */
export function NodeListCounts({
  loaded,
  total,
  privateCount,
  publicCount,
  protocolCount,
}: NodeListCountsProps) {
  return (
    <div
      className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground"
      title={t("Private, public and protocol counts cover the full filtered catalog.")}
    >
      <span className="font-medium text-foreground">
        {t("Loaded {loaded} / {total}", { loaded, total })}
      </span>
      <span className="hidden h-3 w-px bg-border sm:block" aria-hidden="true" />
      <span>
        {t("Private")}{" "}
        <span className="font-medium tabular-nums text-foreground">
          {privateCount}
        </span>
      </span>
      <span>
        {t("Public")}{" "}
        <span className="font-medium tabular-nums text-foreground">
          {publicCount}
        </span>
      </span>
      <span>
        {t("Protocols")}{" "}
        <span className="font-medium tabular-nums text-foreground">
          {protocolCount}
        </span>
      </span>
    </div>
  )
}
