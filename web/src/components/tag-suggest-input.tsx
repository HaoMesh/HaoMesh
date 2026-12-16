import { useEffect, useMemo, useState } from "react"

import { Input } from "@/components/ui/input"
import { listTags, type TagUsage } from "@/lib/api"
import { t } from "@/lib/i18n"
import { formatTagLabel } from "@/lib/tag-labels"
import { cn } from "@/lib/utils"

// The catalog is tenant-wide and changes slowly; share one load per page
// session instead of refetching it for every dialog open.
let catalogPromise: Promise<TagUsage[]> | null = null

function loadCatalog(): Promise<TagUsage[]> {
  if (!catalogPromise) {
    catalogPromise = listTags()
      .then((res) => (res.tags ?? []).filter((tag) => !tag.system && tag.nodeCount > 0))
      .catch(() => {
        catalogPromise = null
        return []
      })
  }
  return catalogPromise
}

function splitTags(value: string): string[] {
  return value
    .split(/[\s,]+/)
    .map((item) => item.trim())
    .filter(Boolean)
}

/**
 * A free-text tag input with existing-tag suggestions. Users can still type a
 * brand-new `namespace:value`, but the most common path is clicking a tag that
 * already exists elsewhere in the tenant.
 */
export function TagSuggestInput({
  id,
  value,
  onChange,
  placeholder,
  limit = 10,
}: {
  id: string
  value: string
  onChange: (value: string) => void
  placeholder?: string
  limit?: number
}) {
  const [catalog, setCatalog] = useState<TagUsage[]>([])

  useEffect(() => {
    let cancelled = false
    void loadCatalog().then((tags) => {
      if (!cancelled) setCatalog(tags)
    })
    return () => {
      cancelled = true
    }
  }, [])

  const selected = useMemo(() => new Set(splitTags(value)), [value])
  const top = useMemo(
    () =>
      catalog
        .filter((tag) => !selected.has(`${tag.namespace}:${tag.value}`))
        .slice(0, limit),
    [catalog, selected, limit],
  )
  const datalistId = `${id}-options`

  const append = (key: string) => {
    if (selected.has(key)) return
    onChange([...splitTags(value), key].join(", "))
  }

  return (
    <div className="space-y-1.5">
      <Input
        id={id}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        placeholder={placeholder}
        list={datalistId}
        className="font-mono text-sm"
      />
      <datalist id={datalistId}>
        {catalog.map((tag) => {
          const key = `${tag.namespace}:${tag.value}`
          return (
            <option key={key} value={key}>
              {formatTagLabel(key)} ({tag.nodeCount})
            </option>
          )
        })}
      </datalist>
      {top.length > 0 ? (
        <div className="flex flex-wrap items-center gap-1">
          <span className="text-[11px] text-muted-foreground">{t("Common tags")}</span>
          {top.map((tag) => {
            const key = `${tag.namespace}:${tag.value}`
            return (
              <button
                key={key}
                type="button"
                onClick={() => append(key)}
                title={`${key} · ${t("{count} nodes", { count: tag.nodeCount })}`}
                className={cn(
                  "rounded border border-border bg-background px-1.5 py-0.5 text-[11px] text-foreground",
                  "hover:border-primary/50 hover:text-primary",
                )}
              >
                {formatTagLabel(key)}
                <span className="ml-1 font-mono text-[10px] text-muted-foreground">{tag.nodeCount}</span>
              </button>
            )
          })}
        </div>
      ) : null}
    </div>
  )
}
