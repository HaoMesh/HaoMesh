import { useEffect, useMemo, useState } from "react"
import { Filter, RotateCcw } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Field } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import {
  getNodeFacets,
  listSources,
  listTagRules,
  type NodeFacetValue,
  type Source,
  type SourceCategory,
} from "@/lib/api"
import { t } from "@/lib/i18n"
import { countryLabel } from "@/lib/node-format"
import { cn } from "@/lib/utils"

const ANY_VALUE = "__any"

const GROUP_OPTIONS: Array<{ value: string; label: string; expr: string }> = [
  { value: ANY_VALUE, label: "All groups", expr: "" },
  {
    value: "paid_subscription",
    label: "Paid subscriptions",
    expr: "srccat:paid_subscription",
  },
  {
    value: "public_free",
    label: "Public free sources",
    expr: "srccat:public_free",
  },
  { value: "wild", label: "Wild / unstable sources", expr: "srccat:wild" },
  {
    value: "tier_core_good",
    label: "Core & Good tiers",
    expr: "(tier:core OR tier:good)",
  },
  { value: "tier_probation", label: "Probation tier", expr: "tier:probation" },
  { value: "probe_ok", label: "Probe reachable", expr: "probe:ok" },
]

function categoryShortLabel(category: SourceCategory): string {
  switch (category) {
    case "paid_subscription":
      return t("Paid subscription")
    case "public_free":
      return t("Public free")
    case "wild":
      return t("Wild")
    default:
      return t("Unclassified")
  }
}

interface ParsedScope {
  enabledOnly: boolean
  group: string
  sourceId: string
  country: string
  tag: string
}

function parseScopeSelection(expr: string): ParsedScope {
  const trimmed = expr.trim()
  const enabledOnly = /\benabled:true\b/i.test(trimmed)

  let group = ANY_VALUE
  for (const option of GROUP_OPTIONS) {
    if (option.expr && trimmed.includes(option.expr)) {
      group = option.value
      break
    }
  }

  const srcMatch = trimmed.match(/\b(?:src|source):([0-9a-f-]{36})\b/i)
  const countryMatch = trimmed.match(/\bcountry:([a-z]{2})\b/i)
  const tagMatch = trimmed.match(/\btag:([^\s()]+)/i)

  return {
    enabledOnly,
    group,
    sourceId: srcMatch ? srcMatch[1] : ANY_VALUE,
    country: countryMatch ? countryMatch[1].toUpperCase() : ANY_VALUE,
    tag: tagMatch ? tagMatch[1] : "",
  }
}

function composeScopeSelection(state: ParsedScope): string {
  const parts: string[] = []
  if (state.enabledOnly) {
    parts.push("enabled:true")
  }
  const groupExpr = GROUP_OPTIONS.find((item) => item.value === state.group)?.expr
  if (groupExpr) {
    parts.push(groupExpr)
  }
  if (state.sourceId !== ANY_VALUE) {
    parts.push(`src:${state.sourceId}`)
  }
  if (state.country !== ANY_VALUE) {
    parts.push(`country:${state.country}`)
  }
  const tag = state.tag.trim()
  if (tag) {
    parts.push(tag.includes(":") ? tag : `tag:${tag}`)
  }
  return parts.join(" AND ")
}

export function DetectionScopePicker({
  value,
  onChange,
  disabled = false,
  flat = false,
  className,
}: {
  value: string
  onChange: (nextExpression: string) => void
  disabled?: boolean
  flat?: boolean
  className?: string
}) {
  const [sources, setSources] = useState<Source[]>([])
  const [countries, setCountries] = useState<NodeFacetValue[]>([])
  const [ruleTags, setRuleTags] = useState<string[]>([])

  useEffect(() => {
    let active = true
    Promise.allSettled([listSources(), getNodeFacets(), listTagRules()]).then(
      ([sourcesRes, facetsRes, rulesRes]) => {
        if (!active) return
        if (sourcesRes.status === "fulfilled") {
          setSources(
            (sourcesRes.value.sources ?? []).filter((item) => !item.archivedAt),
          )
        }
        if (facetsRes.status === "fulfilled") {
          setCountries(
            (facetsRes.value.country ?? []).filter(
              (item) => item.value.trim() !== "",
            ),
          )
        }
        if (rulesRes.status === "fulfilled") {
          const unique = new Set<string>()
          for (const rule of rulesRes.value.rules ?? []) {
            for (const tagKey of rule.add ?? []) {
              const trimmed = tagKey.trim()
              if (trimmed) unique.add(trimmed)
            }
          }
          setRuleTags([...unique].sort())
        }
      },
    )
    return () => {
      active = false
    }
  }, [])

  const parsed = useMemo(() => parseScopeSelection(value), [value])

  const updateSelection = (patch: Partial<ParsedScope>) => {
    const next: ParsedScope = {
      ...parsed,
      // When selecting any structured filter from an empty scope, default enabledOnly on
      // unless explicitly toggled off.
      enabledOnly:
        patch.enabledOnly !== undefined
          ? patch.enabledOnly
          : value.trim() === ""
            ? true
            : parsed.enabledOnly,
      ...patch,
    }
    onChange(composeScopeSelection(next))
  }

  const hasAnyStructured =
    parsed.group !== ANY_VALUE ||
    parsed.sourceId !== ANY_VALUE ||
    parsed.country !== ANY_VALUE ||
    parsed.tag.trim() !== "" ||
    parsed.enabledOnly

  return (
    <div
      className={cn(
        flat
          ? "space-y-2.5"
          : "space-y-3 rounded-lg border border-border bg-muted/20 p-3",
        className,
      )}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 text-xs font-medium text-foreground">
          <Filter className="size-3.5 text-primary" aria-hidden="true" />
          <span>{t("Target nodes by group, source, country or tag")}</span>
        </div>
        <div className="flex items-center gap-3">
          <label className="flex cursor-pointer items-center gap-1.5 text-xs text-muted-foreground">
            <Checkbox
              checked={parsed.enabledOnly}
              onCheckedChange={(checked) =>
                updateSelection({ enabledOnly: checked === true })
              }
              disabled={disabled}
            />
            {t("Enabled nodes only")}
          </label>
          {hasAnyStructured || value.trim() !== "" ? (
            <Button
              type="button"
              variant="ghost"
              size="xs"
              disabled={disabled}
              onClick={() => onChange("")}
            >
              <RotateCcw className="size-3" />
              {t("Clear")}
            </Button>
          ) : null}
        </div>
      </div>

      <div className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
        <Field label={t("Group / category")} htmlFor="scope-picker-group">
          <Select
            value={parsed.group}
            onValueChange={(next) => updateSelection({ group: next })}
            disabled={disabled}
          >
            <SelectTrigger id="scope-picker-group" className="h-9 w-full bg-background">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {GROUP_OPTIONS.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {t(option.label)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>

        <Field label={t("Source / airport")} htmlFor="scope-picker-source">
          <Select
            value={parsed.sourceId}
            onValueChange={(next) => updateSelection({ sourceId: next })}
            disabled={disabled}
          >
            <SelectTrigger id="scope-picker-source" className="h-9 w-full bg-background">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ANY_VALUE}>{t("All sources")}</SelectItem>
              {sources.map((src) => (
                <SelectItem key={src.id} value={src.id}>
                  {src.name} ({categoryShortLabel(src.category)})
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>

        <Field label={t("Country / region")} htmlFor="scope-picker-country">
          <Select
            value={parsed.country}
            onValueChange={(next) => updateSelection({ country: next })}
            disabled={disabled}
          >
            <SelectTrigger id="scope-picker-country" className="h-9 w-full bg-background">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ANY_VALUE}>{t("All countries")}</SelectItem>
              {countries.map((item) => {
                const code = item.value.toUpperCase()
                return (
                  <SelectItem key={code} value={code}>
                    {countryLabel(code)} ({item.count})
                  </SelectItem>
                )
              })}
            </SelectContent>
          </Select>
        </Field>

        <Field label={t("Tag")} htmlFor="scope-picker-tag">
          <Input
            id="scope-picker-tag"
            list="scope-picker-tag-options"
            value={parsed.tag}
            onChange={(event) => updateSelection({ tag: event.target.value })}
            placeholder={t("Any tag (e.g. streaming)")}
            disabled={disabled}
            className="h-9 bg-background"
          />
          {ruleTags.length > 0 ? (
            <datalist id="scope-picker-tag-options">
              {ruleTags.map((tagKey) => (
                <option key={tagKey} value={tagKey} />
              ))}
            </datalist>
          ) : null}
        </Field>
      </div>
    </div>
  )
}
