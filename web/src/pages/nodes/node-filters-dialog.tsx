import type { RefObject } from "react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Field } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import type { NodeFacets } from "@/lib/api"
import { cn } from "@/lib/utils"
import { t } from "@/lib/i18n"
import { countryLabel } from "@/lib/node-format"
import {
  NODE_PROTOCOLS as PROTOCOLS,
  NODE_TIERS as TIERS,
  NODE_TRUSTS as TRUSTS,
  NODE_UNLOCK_STATES as UNLOCK_STATES,
} from "@/lib/node-columns"
import {
  ALL_VALUE,
  LAST_CHECKED_WITHIN,
  LAST_SEEN_WITHIN,
  REACHABILITY_FACETS,
  facetCount,
  facetCountSuffix,
  nodeCountLabel,
  rangeDraftErrors,
  type NodeFilterState,
  type NodeRangeKey,
  type NodeRangeState,
} from "@/pages/nodes/node-query-helpers"

export interface NodeFiltersDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  returnFocusRef: RefObject<HTMLButtonElement | null>
  busy: boolean
  status: "idle" | "loading" | "done"
  error: string | null
  totalCount: number | null
  filters: NodeFilterState
  rangeState: NodeRangeState
  rangeErrorText: string
  facets: NodeFacets | null | undefined
  loadedUnlockCounts: Map<string, number | undefined>
  countryOptions: string[]
  onFilterChange: (key: keyof NodeFilterState, value: string) => void
  onRangeChoice: (key: NodeRangeKey, value: string) => void
  onRangeInput: (key: NodeRangeKey, raw: string) => void
  onRangeKeyDown: (event: React.KeyboardEvent<HTMLInputElement>) => void
  onRangeFlush: () => void
  onClearFilters: () => void
}

/**
 * The advanced filter dialog: every facet selector, the numeric range inputs
 * with inline validation, and the clear/close footer.
 */
export function NodeFiltersDialog({
  open,
  onOpenChange,
  returnFocusRef,
  busy,
  status,
  error,
  totalCount,
  filters,
  rangeState,
  rangeErrorText,
  facets,
  loadedUnlockCounts,
  countryOptions,
  onFilterChange,
  onRangeChoice,
  onRangeInput,
  onRangeKeyDown,
  onRangeFlush,
  onClearFilters,
}: NodeFiltersDialogProps) {
  const rangeErrorFields = new Set(
    rangeDraftErrors(rangeState).map((item) => item.field),
  )
  return (
<Dialog open={open} onOpenChange={onOpenChange}>
  <DialogContent
    aria-busy={busy}
    onCloseAutoFocus={(event) => {
      const target = returnFocusRef.current
      if (!target) return
      event.preventDefault()
      target.focus()
    }}
  >
    <span role="status" aria-live="polite" className="sr-only">
      {status === "loading"
        ? t("Loading…")
        : status === "done"
          ? error
            ? t("Failed to load nodes")
            : t("Updated, {count}", {
                count: nodeCountLabel(totalCount),
              })
          : ""}
    </span>
    <DialogHeader>
      <DialogTitle>{t("Filters")}</DialogTitle>
      <DialogDescription>
        {t("Filter the catalog by the selected fields. Unlock applies to loaded rows only.")}
      </DialogDescription>
    </DialogHeader>
    <div className="grid gap-4 py-4 sm:grid-cols-2">
      <Field label={t("Protocol")} htmlFor="node-filter-protocol">
        <Select
          value={filters.protocol || ALL_VALUE}
          onValueChange={(value) =>
            onFilterChange("protocol", value === ALL_VALUE ? "" : value)
          }
        >
          <SelectTrigger id="node-filter-protocol" className="w-full">
            <SelectValue placeholder={t("Protocol")} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL_VALUE}>{t("All protocols")}</SelectItem>
            {PROTOCOLS.map((protocol) => (
              <SelectItem key={protocol} value={protocol}>
                {protocol}
                {facetCountSuffix(facetCount(facets?.protocol, protocol))}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
      <Field label={t("Visibility")} htmlFor="node-filter-visibility">
        <Select
          value={filters.visibility || ALL_VALUE}
          onValueChange={(value) =>
            onFilterChange("visibility", value === ALL_VALUE ? "" : value)
          }
        >
          <SelectTrigger id="node-filter-visibility" className="w-full">
            <SelectValue placeholder={t("Visibility")} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL_VALUE}>{t("All visibility")}</SelectItem>
            <SelectItem value="private">
              {t("Private")}
              {facetCountSuffix(facetCount(facets?.visibility, "private"))}
            </SelectItem>
            <SelectItem value="public">
              {t("Public")}
              {facetCountSuffix(facetCount(facets?.visibility, "public"))}
            </SelectItem>
          </SelectContent>
        </Select>
      </Field>
      <Field label={t("Trust")} htmlFor="node-filter-trust">
        <Select
          value={filters.trust || ALL_VALUE}
          onValueChange={(value) =>
            onFilterChange("trust", value === ALL_VALUE ? "" : value)
          }
        >
          <SelectTrigger id="node-filter-trust" className="w-full">
            <SelectValue placeholder={t("Trust")} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL_VALUE}>{t("All trust")}</SelectItem>
            {TRUSTS.map((trust) => (
              <SelectItem key={trust} value={trust}>
                {trust}
                {facetCountSuffix(facetCount(facets?.trustClass, trust))}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
      <Field label={t("Tier")} htmlFor="node-filter-tier">
        <Select
          value={filters.tier || ALL_VALUE}
          onValueChange={(value) =>
            onFilterChange("tier", value === ALL_VALUE ? "" : value)
          }
        >
          <SelectTrigger id="node-filter-tier" className="w-full">
            <SelectValue placeholder={t("Tier")} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL_VALUE}>{t("All tiers")}</SelectItem>
            {TIERS.map((tier) => (
              <SelectItem key={tier} value={tier}>
                {t(tier)}
                {facetCountSuffix(facetCount(facets?.tier, tier))}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
      <Field label={t("Region")} htmlFor="node-filter-region">
        <Select
          value={filters.country || ALL_VALUE}
          onValueChange={(value) =>
            onFilterChange("country", value === ALL_VALUE ? "" : value)
          }
        >
          <SelectTrigger id="node-filter-region" className="w-full">
            <SelectValue placeholder={t("Region")} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL_VALUE}>{t("All regions")}</SelectItem>
            {countryOptions.map((code) => (
              <SelectItem key={code} value={code}>
                {countryLabel(code)}
                {facetCountSuffix(
                  facetCount(facets?.country, code),
                )}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
      <Field
        label={t("Unlock")}
        htmlFor="node-filter-unlock"
        hint={t("Filters loaded rows only; totals are unchanged.")}
      >
        <Select
          value={filters.unlockStatus || ALL_VALUE}
          onValueChange={(value) =>
            onFilterChange("unlockStatus", value === ALL_VALUE ? "" : value)
          }
        >
          <SelectTrigger id="node-filter-unlock" className="w-full">
            <SelectValue placeholder={t("Unlock")} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL_VALUE}>{t("All unlock states")}</SelectItem>
            {UNLOCK_STATES.map((state) => (
              <SelectItem key={state} value={state}>
                {t(state)}
                {facetCountSuffix(loadedUnlockCounts.get(state))}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
      <Field
        label={t("Reachability")}
        hint={t("Counts over the full filtered catalog.")}
      >
        <div className="flex min-h-9 flex-wrap items-center gap-1.5 rounded-lg border bg-muted/20 px-2 py-1">
          {REACHABILITY_FACETS.map((entry) => {
            const count = facetCount(facets?.reachability, entry.value)
            const active = filters.reachability === entry.value
            if (!active && (count == null || count === 0)) return null
            return (
              <button
                key={entry.value}
                type="button"
                aria-pressed={active}
                onClick={() =>
                  onFilterChange("reachability", active ? "" : entry.value)
                }
                className={cn(
                  "inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-medium transition-colors",
                  active
                    ? "border-primary bg-primary text-primary-foreground"
                    : "border-border bg-background text-foreground hover:bg-muted",
                )}
              >
                {t(entry.label)}
                {count != null ? ` · ${count}` : ""}
              </button>
            )
          })}
          {!filters.reachability &&
          !REACHABILITY_FACETS.some((entry) => {
            const count = facetCount(facets?.reachability, entry.value)
            return count != null && count > 0
          }) ? (
            <span className="text-xs text-muted-foreground">—</span>
          ) : null}
        </div>
      </Field>
    </div>
    <div
      className="space-y-3 border-t border-border pt-4"
      data-node-range-filters
    >
      <div>
        <h3 className="text-sm font-medium">{t("Metrics & time")}</h3>
        <p className="text-xs text-muted-foreground">
          {t(
            "Range filters apply to the full catalog. Leave a field blank for no bound.",
          )}
        </p>
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field
          label={t("Latency min (ms)")}
          htmlFor="node-filter-latency-min"
          hint={t("Milliseconds (ms)")}
        >
          <Input
            id="node-filter-latency-min"
            inputMode="numeric"
            autoComplete="off"
            value={rangeState.latencyMin}
            onChange={(event) =>
              onRangeInput("latencyMin", event.target.value)
            }
            onBlur={onRangeFlush}
            onKeyDown={onRangeKeyDown}
            aria-invalid={rangeErrorFields.has("latencyMin") || undefined}
            aria-describedby={`node-filter-latency-min-hint${
              rangeErrorFields.has("latencyMin")
                ? " node-filter-range-error"
                : ""
            }`}
          />
        </Field>
        <Field
          label={t("Latency max (ms)")}
          htmlFor="node-filter-latency-max"
          hint={t("Milliseconds (ms)")}
        >
          <Input
            id="node-filter-latency-max"
            inputMode="numeric"
            autoComplete="off"
            value={rangeState.latencyMax}
            onChange={(event) =>
              onRangeInput("latencyMax", event.target.value)
            }
            onBlur={onRangeFlush}
            onKeyDown={onRangeKeyDown}
            aria-invalid={rangeErrorFields.has("latencyMax") || undefined}
            aria-describedby={`node-filter-latency-max-hint${
              rangeErrorFields.has("latencyMax")
                ? " node-filter-range-error"
                : ""
            }`}
          />
        </Field>
        <Field
          label={t("Min speed (Mbps)")}
          htmlFor="node-filter-speed-min"
          hint={t("Megabits per second (Mbps)")}
        >
          <Input
            id="node-filter-speed-min"
            inputMode="decimal"
            autoComplete="off"
            value={rangeState.minSpeedMbps}
            onChange={(event) =>
              onRangeInput("minSpeedMbps", event.target.value)
            }
            onBlur={onRangeFlush}
            onKeyDown={onRangeKeyDown}
            aria-invalid={rangeErrorFields.has("minSpeedMbps") || undefined}
            aria-describedby={`node-filter-speed-min-hint${
              rangeErrorFields.has("minSpeedMbps")
                ? " node-filter-range-error"
                : ""
            }`}
          />
        </Field>
        <Field
          label={t("Score min (0–100)")}
          htmlFor="node-filter-score-min"
          hint={t("0–100")}
        >
          <Input
            id="node-filter-score-min"
            inputMode="numeric"
            autoComplete="off"
            value={rangeState.minScore}
            onChange={(event) =>
              onRangeInput("minScore", event.target.value)
            }
            onBlur={onRangeFlush}
            onKeyDown={onRangeKeyDown}
            aria-invalid={rangeErrorFields.has("minScore") || undefined}
            aria-describedby={`node-filter-score-min-hint${
              rangeErrorFields.has("minScore")
                ? " node-filter-range-error"
                : ""
            }`}
          />
        </Field>
        <Field
          label={t("Unlock count min")}
          htmlFor="node-filter-unlock-min"
          hint={t("Minimum granted unlock checks")}
        >
          <Input
            id="node-filter-unlock-min"
            inputMode="numeric"
            autoComplete="off"
            value={rangeState.minUnlockCount}
            onChange={(event) =>
              onRangeInput("minUnlockCount", event.target.value)
            }
            onBlur={onRangeFlush}
            onKeyDown={onRangeKeyDown}
            aria-invalid={
              rangeErrorFields.has("minUnlockCount") || undefined
            }
            aria-describedby={`node-filter-unlock-min-hint${
              rangeErrorFields.has("minUnlockCount")
                ? " node-filter-range-error"
                : ""
            }`}
          />
        </Field>
        <Field
          label={t("Last seen within")}
          htmlFor="node-filter-last-seen"
          hint={t("Relative to now")}
        >
          <Select
            value={rangeState.lastSeenWithin || ALL_VALUE}
            onValueChange={(value) =>
              onRangeChoice(
                "lastSeenWithin",
                value === ALL_VALUE ? "" : value,
              )
            }
          >
            <SelectTrigger
              id="node-filter-last-seen"
              className="w-full"
              aria-describedby="node-filter-last-seen-hint"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL_VALUE}>{t("Any time")}</SelectItem>
              {LAST_SEEN_WITHIN.map((value) => (
                <SelectItem key={value} value={value}>
                  {t(
                    value === "24h"
                      ? "24 hours"
                      : value === "7d"
                        ? "7 days"
                        : value === "30d"
                          ? "30 days"
                          : "90 days",
                  )}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field
          label={t("Last checked within")}
          htmlFor="node-filter-last-checked"
          hint={t("Relative to now")}
        >
          <Select
            value={rangeState.lastCheckedWithin || ALL_VALUE}
            onValueChange={(value) =>
              onRangeChoice(
                "lastCheckedWithin",
                value === ALL_VALUE ? "" : value,
              )
            }
          >
            <SelectTrigger
              id="node-filter-last-checked"
              className="w-full"
              aria-describedby="node-filter-last-checked-hint"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL_VALUE}>{t("Any time")}</SelectItem>
              {LAST_CHECKED_WITHIN.map((value) => (
                <SelectItem key={value} value={value}>
                  {t(
                    value === "24h"
                      ? "24 hours"
                      : value === "7d"
                        ? "7 days"
                        : "30 days",
                  )}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
      </div>
      {rangeErrorText ? (
        <p
          id="node-filter-range-error"
          role="alert"
          className="text-xs text-destructive"
        >
          {t(rangeErrorText)}
        </p>
      ) : null}
    </div>
    <DialogFooter>
      <Button variant="ghost" onClick={onClearFilters}>
        {t("Clear filters")}
      </Button>
      <Button variant="outline" onClick={() => onOpenChange(false)}>
        {t("Close")}
      </Button>
    </DialogFooter>
  </DialogContent>
</Dialog>
  )
}
