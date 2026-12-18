import { useEffect, useMemo, useState } from "react"
import { ChevronDown, Filter, RotateCcw } from "lucide-react"

import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Field } from "@/components/ui/field"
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
import { formatTagLabel } from "@/lib/tag-labels"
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
    value: "transparent",
    label: "Transparent proxies",
    expr: "srccat:transparent",
  },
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
    case "transparent":
      return t("Transparent")
    default:
      return t("Unclassified")
  }
}

interface ParsedScope {
  group: string
  sourceId: string
  country: string
  tags: string[]
}

function parseScopeSelection(expr: string): ParsedScope {
  const trimmed = expr.trim()

  let group = ANY_VALUE
  for (const option of GROUP_OPTIONS) {
    if (option.expr && trimmed.includes(option.expr)) {
      group = option.value
      break
    }
  }

  const srcMatch = trimmed.match(/\b(?:src|source):([0-9a-f-]{36})\b/i)
  const countryMatch = trimmed.match(/\bcountry:([a-z]{2})\b/i)

  // Tags are written as bare `namespace:value` terms (the backend splits on the
  // first colon and looks the pair up in tag_keys), so collect every `a:b` term
  // that is not a field the picker owns itself.
  const owned: Record<string, true> = {
    enabled: true,
    src: true,
    source: true,
    country: true,
    srccat: true,
    tier: true,
  }
  const tags = new Set<string>()
  for (const match of trimmed.matchAll(/(?:^|[\s(])([a-z][a-z0-9_-]*:[^\s()]+)/gi)) {
    const term = match[1]
    if (owned[term.slice(0, term.indexOf(":")).toLowerCase()]) continue
    tags.add(term)
  }

  return {
    group,
    sourceId: srcMatch ? srcMatch[1] : ANY_VALUE,
    country: countryMatch ? countryMatch[1].toUpperCase() : ANY_VALUE,
    tags: [...tags],
  }
}

function composeScopeSelection(state: ParsedScope): string {
  // Disabled nodes are never inspected, so the scope always carries the flag
  // instead of offering it as a toggle the user could turn off by mistake.
  const parts: string[] = ["enabled:true"]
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
  // Bare `namespace:value` terms; the backend matches them against tag_keys.
  for (const tag of state.tags) {
    parts.push(tag)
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
    onChange(composeScopeSelection({ ...parsed, ...patch }))
  }

  const hasAnyStructured =
    parsed.group !== ANY_VALUE ||
    parsed.sourceId !== ANY_VALUE ||
    parsed.country !== ANY_VALUE ||
    parsed.tags.length > 0

  return (
    <div
      className={cn(
        flat ? "space-y-2.5" : "space-y-3 rounded-lg border border-hairline bg-inset/40 p-3",
        className,
      )}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 text-xs font-medium text-foreground">
          <Filter className="size-3.5 text-primary" aria-hidden="true" />
          <span>{t("Target nodes by group, source, country or tag")}</span>
        </div>
        {hasAnyStructured || value.trim() !== "" ? (
          <Button
            type="button"
            variant="ghost"
            size="xs"
            disabled={disabled}
            onClick={() => onChange("enabled:true")}
          >
            <RotateCcw className="size-3" />
            {t("Clear")}
          </Button>
        ) : null}
      </div>

      <div className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
        <Field label={t("Group / category")} htmlFor="scope-picker-group">
          <Select
            value={parsed.group}
            onValueChange={(next) => updateSelection({ group: next })}
            disabled={disabled}
          >
            <SelectTrigger id="scope-picker-group" className="h-9 w-full bg-surface">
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
            <SelectTrigger id="scope-picker-source" className="h-9 w-full bg-surface">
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
            <SelectTrigger id="scope-picker-country" className="h-9 w-full bg-surface">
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

        <Field label={t("Tags")} htmlFor="scope-picker-tag">
          <DropdownMenu>
            <DropdownMenuTrigger asChild disabled={disabled}>
              <Button
                id="scope-picker-tag"
                type="button"
                variant="outline"
                className="h-9 w-full justify-between bg-surface font-normal"
                disabled={disabled}
              >
                <span className="truncate text-left">
                  {parsed.tags.length === 0
                    ? t("Any tag")
                    : parsed.tags.map((tag) => formatTagLabel(tag)).join("、")}
                </span>
                <ChevronDown className="size-4 opacity-50" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent
              align="start"
              className="max-h-[min(50vh,22rem)] w-[var(--radix-dropdown-menu-trigger-width)] min-w-56 overflow-y-auto"
            >
              {ruleTags.map((tagKey) => (
                <DropdownMenuCheckboxItem
                  key={tagKey}
                  checked={parsed.tags.includes(tagKey)}
                  onCheckedChange={(checked) =>
                    updateSelection({
                      tags:
                        checked === true
                          ? [...parsed.tags, tagKey]
                          : parsed.tags.filter((item) => item !== tagKey),
                    })
                  }
                  onSelect={(event) => event.preventDefault()}
                >
                  {formatTagLabel(tagKey)}
                </DropdownMenuCheckboxItem>
              ))}
            </DropdownMenuContent>
          </DropdownMenu>
        </Field>
      </div>
    </div>
  )
}
