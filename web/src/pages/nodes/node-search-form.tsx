import type { FormEvent } from "react"
import { CircleHelp, Loader2, Search, X } from "lucide-react"

import { Button } from "@/components/ui/button"
import { IconTooltip } from "@/components/ui/icon-tooltip"
import { Input } from "@/components/ui/input"
import { t } from "@/lib/i18n"

export interface NodeSearchFormProps {
  value: string
  /** Loading state of the list or of the grouped pages. */
  busy: boolean
  onChange: (next: string) => void
  onSubmit: (event: FormEvent<HTMLFormElement>) => void
  onClear: () => void
  onOpenHelp: () => void
}

/**
 * The node query bar: typeahead input with a busy spinner, a clear affordance
 * and the query-syntax help button. Query state itself stays in the page.
 */
export function NodeSearchForm({
  value,
  busy,
  onChange,
  onSubmit,
  onClear,
  onOpenHelp,
}: NodeSearchFormProps) {
  return (
    <form onSubmit={onSubmit} className="flex w-full min-w-0 gap-2 sm:max-w-xl" aria-busy={busy}>
      <div className="relative min-w-0 flex-1">
        <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
        <Input
          value={value}
          onChange={(event) => onChange(event.target.value)}
          placeholder="proto:vless AND NOT vis:private"
          className="pr-9 pl-9 font-mono text-sm"
          aria-label={t("Node query")}
          data-node-search
        />
        {busy ? (
          <Loader2
            className="pointer-events-none absolute right-3 top-1/2 size-4 -translate-y-1/2 animate-spin text-muted-foreground"
            aria-hidden="true"
          />
        ) : value.trim().length > 0 ? (
          <IconTooltip label={t("Clear query")}>
            <button
              type="button"
              onClick={onClear}
              aria-label={t("Clear query")}
              className="absolute top-1/2 right-2.5 grid size-5 -translate-y-1/2 place-items-center rounded text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            >
              <X className="size-3.5" aria-hidden="true" />
            </button>
          </IconTooltip>
        ) : null}
      </div>
      <Button type="submit">{t("Search")}</Button>
      <IconTooltip label={t("Query syntax reference")}>
        <Button
          type="button"
          variant="outline"
          size="icon"
          onClick={onOpenHelp}
          aria-label={t("Query syntax reference")}
        >
          <CircleHelp className="size-4" aria-hidden="true" />
        </Button>
      </IconTooltip>
    </form>
  )
}