import { useState } from "react"
import { ArrowDown, ArrowUp, Search } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { IconTooltip } from "@/components/ui/icon-tooltip"
import { t } from "@/lib/i18n"
import {
  type NodeColumnKey,
  type NodeColumnPreferences,
  NODE_COLUMN_BY_KEY,
  NODE_COLUMN_GROUPS,
  NODE_COLUMNS,
  effectiveNodeColumns,
  isPinnedNodeColumn,
} from "@/lib/node-columns"

export function NodeColumnPicker({
  open,
  onOpenChange,
  preferences,
  maxPriority,
  onToggle,
  onSelectAll,
  onReset,
  onMove,
  onResetOrder,
  onResetWidths,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  preferences: NodeColumnPreferences
  maxPriority: 1 | 2 | 3
  onToggle: (key: NodeColumnKey, visible: boolean) => void
  onSelectAll: () => void
  onReset: () => void
  onMove: (key: NodeColumnKey, target: NodeColumnKey) => void
  onResetOrder: () => void
  onResetWidths: () => void
}) {
  const [search, setSearch] = useState("")
  const [orderAnnouncement, setOrderAnnouncement] = useState("")
  const effectiveColumns = effectiveNodeColumns(preferences, maxPriority)
  const effective = new Set(effectiveColumns.map((column) => column.key))
  const reorderable = effectiveColumns.filter(
    (column) => !isPinnedNodeColumn(column.key),
  )
  const needle = search.trim().toLocaleLowerCase()
  const matches = (key: NodeColumnKey) => {
    if (!needle) return true
    const column = NODE_COLUMN_BY_KEY[key]
    return (
      t(column.label).toLocaleLowerCase().includes(needle) ||
      column.key.toLocaleLowerCase().includes(needle)
    )
  }
  const groups = NODE_COLUMN_GROUPS.map((group) => ({
    ...group,
    columns: NODE_COLUMNS.filter(
      (column) => column.group === group.id && matches(column.key),
    ),
  })).filter((group) => group.columns.length > 0)
  const moveTo = (column: { key: NodeColumnKey; label: string }, target: NodeColumnKey) => {
    const position =
      effectiveColumns.findIndex((item) => item.key === target) + 1
    onMove(column.key, target)
    setOrderAnnouncement(
      t("{name} moved to position {position}", {
        name: t(column.label),
        position,
      }),
    )
    // Moving to the first or last position disables the button that was just
    // activated, which would drop keyboard focus to the document. Hand focus
    // to the still-enabled direction in the same row after the re-render.
    window.requestAnimationFrame(() => {
      window.requestAnimationFrame(() => {
        const row = document.querySelector<HTMLElement>(
          `[data-column-order-key="${column.key}"]`,
        )
        if (!row) return
        const buttons = Array.from(
          row.querySelectorAll<HTMLButtonElement>("[data-move]"),
        )
        const active = document.activeElement
        if (active instanceof HTMLButtonElement && row.contains(active)) return
        const next = buttons.find((button) => !button.disabled)
        next?.focus()
      })
    })
  }
  const resetOrder = () => {
    onResetOrder()
    setOrderAnnouncement(t("Column order reset"))
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) setSearch("")
        onOpenChange(next)
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("Columns")}</DialogTitle>
          <DialogDescription>
            {t("Choose which columns appear in the node table.")}
          </DialogDescription>
        </DialogHeader>
        <div className="relative">
          <Search
            className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
            aria-hidden="true"
          />
          <Input
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            placeholder={t("Search columns…")}
            className="pl-9"
            aria-label={t("Search columns")}
          />
        </div>
        <section
          className="space-y-1.5"
          aria-labelledby="node-column-order-title"
          data-node-column-order
        >
          <div className="flex items-center justify-between gap-2">
            <h3
              id="node-column-order-title"
              className="text-xs font-semibold text-muted-foreground"
            >
              {t("Column order")}
            </h3>
            <Button
              type="button"
              variant="ghost"
              size="xs"
              onClick={resetOrder}
              data-column-order-reset
            >
              {t("Reset column order")}
            </Button>
          </div>
          <p className="text-xs text-muted-foreground">
            {t("Visible columns in table order. Select and Node stay fixed.")}
          </p>
          {reorderable.length === 0 ? (
            <p className="rounded-md border bg-muted/20 px-2.5 py-2 text-xs text-muted-foreground">
              {t("No reorderable columns are visible at this width.")}
            </p>
          ) : (
            <ol className="max-h-48 space-y-1 overflow-y-auto pr-1">
              {reorderable.map((column, index) => {
                const up = reorderable[index - 1]
                const down = reorderable[index + 1]
                return (
                  <li
                    key={column.key}
                    data-column-order-key={column.key}
                    className="flex min-h-9 items-center gap-2 rounded-md border bg-muted/20 px-2 text-sm"
                  >
                    <span
                      aria-hidden="true"
                      className="w-5 shrink-0 text-right font-mono text-[11px] tabular-nums text-muted-foreground"
                    >
                      {effectiveColumns.findIndex(
                        (item) => item.key === column.key,
                      ) + 1}
                    </span>
                    <span className="min-w-0 flex-1 truncate">
                      {t(column.label)}
                    </span>
                    <IconTooltip
                      label={t("Move {name} up", {
                        name: t(column.label),
                      })}
                    >
                      <span className="inline-flex">
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-xs"
                          data-move="up"
                          disabled={!up}
                          aria-label={t("Move {name} up", {
                            name: t(column.label),
                          })}
                          onClick={() => {
                            if (up) moveTo(column, up.key)
                          }}
                        >
                          <ArrowUp aria-hidden="true" />
                        </Button>
                      </span>
                    </IconTooltip>
                    <IconTooltip
                      label={t("Move {name} down", {
                        name: t(column.label),
                      })}
                    >
                      <span className="inline-flex">
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-xs"
                          data-move="down"
                          disabled={!down}
                          aria-label={t("Move {name} down", {
                            name: t(column.label),
                          })}
                          onClick={() => {
                            if (down) moveTo(column, down.key)
                          }}
                        >
                          <ArrowDown aria-hidden="true" />
                        </Button>
                      </span>
                    </IconTooltip>
                  </li>
                )
              })}
            </ol>
          )}
          <span role="status" aria-live="polite" className="sr-only">
            {orderAnnouncement}
          </span>
        </section>
        <div className="max-h-[56dvh] space-y-4 overflow-y-auto py-1 pr-1">
          {groups.length === 0 ? (
            <p className="py-6 text-center text-sm text-muted-foreground">
              {t("No columns match your search.")}
            </p>
          ) : (
            groups.map((group) => (
              <section key={group.id} className="space-y-1.5">
                <h3 className="text-xs font-semibold text-muted-foreground">
                  {t(group.label)}
                </h3>
                {group.columns.map((column) => {
                  const checked = effective.has(column.key)
                  const autoHidden =
                    !column.required &&
                    column.defaultVisible &&
                    preferences.visible.has(column.key) &&
                    !preferences.forced.has(column.key) &&
                    column.priority > maxPriority
                  return (
                    <label
                      key={column.key}
                      className="flex min-h-9 cursor-pointer items-center gap-2.5 rounded-md px-1 text-sm hover:bg-muted/50"
                    >
                      <Checkbox
                        checked={checked}
                        disabled={column.required}
                        onCheckedChange={(next) => onToggle(column.key, next === true)}
                        aria-label={t(column.label)}
                      />
                      <span className="min-w-0 flex-1 truncate">{t(column.label)}</span>
                      {column.required ? (
                        <span className="shrink-0 text-xs text-muted-foreground">
                          {t("Always shown")}
                        </span>
                      ) : autoHidden ? (
                        <span className="shrink-0 text-xs text-muted-foreground">
                          {t("Auto-hidden at this width")}
                        </span>
                      ) : null}
                    </label>
                  )
                })}
              </section>
            ))
          )}
        </div>
        <DialogFooter className="gap-2 sm:justify-between">
          <div className="flex flex-wrap gap-2">
            <Button variant="outline" size="sm" onClick={onSelectAll}>
              {t("Select all")}
            </Button>
            <Button variant="ghost" size="sm" onClick={onReset}>
              {t("Reset")}
            </Button>
            <Button variant="ghost" size="sm" onClick={onResetWidths}>
              {t("Reset column widths")}
            </Button>
          </div>
          <Button variant="outline" size="sm" onClick={() => onOpenChange(false)}>
            {t("Close")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
