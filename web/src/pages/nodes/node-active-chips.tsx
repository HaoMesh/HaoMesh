import { X } from "lucide-react"
import type { RefObject } from "react"

import { Button } from "@/components/ui/button"
import { IconTooltip } from "@/components/ui/icon-tooltip"
import { cn } from "@/lib/utils"
import { t } from "@/lib/i18n"
import type { ActiveChip } from "@/pages/nodes/node-query-helpers"

export interface NodeActiveChipsProps {
  chips: ActiveChip[]
  chipRemoveRefs: RefObject<Map<string, HTMLButtonElement>>
  onRemove: (event: React.MouseEvent<HTMLButtonElement>, index: number) => void
  onClearAll: () => void
}

/** The removable active-filter chip row under the node filter toolbar. */
export function NodeActiveChips({ chips, chipRemoveRefs, onRemove, onClearAll }: NodeActiveChipsProps) {
  return (
    <>
          {chips.length > 0 ? (
            <div className="flex items-center gap-2 border-t border-border px-3 py-1.5">
              <div className="flex min-w-0 flex-1 items-center gap-1.5 overflow-x-auto pb-0.5">
                {chips.map((chip, index) => (
                  <span
                    key={chip.key}
                    className="inline-flex h-7 shrink-0 items-center gap-1 rounded-full border border-border bg-muted/50 pr-1 pl-2.5 text-xs"
                    title={
                      chip.count == null
                        ? undefined
                        : chip.countScope === "loaded"
                          ? t("Count over the loaded rows only.")
                          : t("Count over the full filtered catalog.")
                    }
                  >
                    <span className="text-muted-foreground">{chip.label}</span>
                    {chip.value ? (
                      <span
                        className={cn("max-w-48 truncate", chip.mono && "font-mono")}
                        title={chip.value}
                      >
                        {chip.displayValue ?? chip.value}
                      </span>
                    ) : null}
                    {chip.count != null && chip.count > 0 ? (
                      <span className="font-mono text-xs tabular-nums text-muted-foreground">
                        · {chip.count}
                      </span>
                    ) : null}
                    <IconTooltip label={t("Remove filter {name}", { name: chip.label })}>
                      <Button
                        type="button"
                        size="icon-xs"
                        variant="ghost"
                        ref={(element) => {
                          if (element) chipRemoveRefs.current.set(chip.key, element)
                          else chipRemoveRefs.current.delete(chip.key)
                        }}
                        onClick={(event) => onRemove(event, index)}
                        aria-label={t("Remove filter {name}", { name: chip.label })}
                        className="size-5 rounded-full"
                      >
                        <X className="size-3" aria-hidden="true" />
                      </Button>
                    </IconTooltip>
                  </span>
                ))}
              </div>
              <Button variant="ghost" size="xs" onClick={onClearAll}>
                {t("Clear all")}
              </Button>
            </div>
          ) : null}
    </>
  )
}
