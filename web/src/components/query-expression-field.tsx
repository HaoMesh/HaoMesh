import { useEffect, useId, useRef, useState, type ReactNode } from "react"
import { ChevronDown, ChevronUp, Loader2 } from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Field } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Textarea } from "@/components/ui/textarea"
import {
  getNodeStats,
  listNodes,
  listSavedQueries,
  type ProxyNode,
  type SavedQuery,
} from "@/lib/api"
import { t } from "@/lib/i18n"
import { buildHash } from "@/lib/use-url-state"
import { cn } from "@/lib/utils"

const NO_SAVED_QUERY = "__manual"

interface PreviewState {
  query: string
  status: "loading" | "ok" | "error"
  total?: number
  error?: string
}

export function QueryExpressionField({
  id,
  label,
  value,
  onChange,
  placeholder = "trust:T1 AND tier:core",
  hint,
  allowEmpty = false,
  compact = false,
  savedQueries: externalSavedQueries,
  selectedSavedQueryId,
  onSelectSavedQuery,
  className,
  hideEditor = false,
  summary,
}: {
  id?: string
  label: string
  value: string
  onChange: (value: string) => void
  placeholder?: string
  hint?: string
  allowEmpty?: boolean
  compact?: boolean
  savedQueries?: SavedQuery[]
  selectedSavedQueryId?: string
  onSelectSavedQuery?: (saved: SavedQuery | null) => void
  className?: string
  /** Hide the raw query editor; the caller renders its own filter controls. */
  hideEditor?: boolean
  /** Optional readable filter summary shown above the editor. */
  summary?: ReactNode
}) {
  const generatedId = useId()
  const fieldId = id ?? generatedId
  const hintId = `${fieldId}-hint`
  const [fetchedQueries, setFetchedQueries] = useState<SavedQuery[]>([])
  const [preview, setPreview] = useState<PreviewState | null>(null)
  const [sampleOpen, setSampleOpen] = useState(false)
  const [sampleLoading, setSampleLoading] = useState(false)
  const [sampleNodes, setSampleNodes] = useState<ProxyNode[]>([])
  const [sampleError, setSampleError] = useState<string | null>(null)
  const [sampleQuery, setSampleQuery] = useState("")
  const requestSeq = useRef(0)
  const sampleSeq = useRef(0)

  const savedQueries = externalSavedQueries ?? fetchedQueries

  useEffect(() => {
    if (externalSavedQueries !== undefined) return
    let active = true
    listSavedQueries()
      .then((data) => {
        if (active) setFetchedQueries(data.queries ?? [])
      })
      .catch(() => {
        // Saved queries are optional; manual entry stays available.
      })
    return () => {
      active = false
    }
  }, [externalSavedQueries])

  const trimmed = value.trim()

  useEffect(() => {
    const seq = ++requestSeq.current
    if (!trimmed && !allowEmpty) return
    const timer = window.setTimeout(() => {
      setPreview({ query: trimmed, status: "loading" })
      getNodeStats(trimmed)
        .then((stats) => {
          if (requestSeq.current !== seq) return
          setPreview({ query: trimmed, status: "ok", total: stats.total })
        })
        .catch((err: unknown) => {
          if (requestSeq.current !== seq) return
          setPreview({
            query: trimmed,
            status: "error",
            error: err instanceof Error ? err.message : t("Invalid query expression"),
          })
        })
    }, 280)
    return () => {
      window.clearTimeout(timer)
    }
  }, [trimmed, allowEmpty])

  const activePreview =
    !trimmed && !allowEmpty
      ? null
      : preview && preview.query === trimmed
        ? preview
        : null

  useEffect(() => {
    const seq = ++sampleSeq.current
    if (!sampleOpen || (!trimmed && !allowEmpty)) {
      return
    }
    if (activePreview?.status === "error") {
      return
    }
    const timer = window.setTimeout(() => {
      setSampleLoading(true)
      setSampleError(null)
      listNodes({ q: trimmed || undefined, limit: 20 })
        .then((page) => {
          if (sampleSeq.current !== seq) return
          setSampleNodes(page.nodes ?? [])
          setSampleQuery(trimmed)
        })
        .catch((err: unknown) => {
          if (sampleSeq.current !== seq) return
          setSampleNodes([])
          setSampleError(
            err instanceof Error ? err.message : t("Failed to load sample nodes"),
          )
        })
        .finally(() => {
          if (sampleSeq.current === seq) setSampleLoading(false)
        })
    }, 180)
    return () => {
      window.clearTimeout(timer)
    }
  }, [sampleOpen, trimmed, allowEmpty, activePreview?.status])

  const handleSavedPick = (pickedId: string) => {
    if (pickedId === NO_SAVED_QUERY) {
      onSelectSavedQuery?.(null)
      if (selectedSavedQueryId !== undefined) onChange("")
      return
    }
    const found = savedQueries.find((item) => item.id === pickedId) ?? null
    if (found) {
      onSelectSavedQuery?.(found)
      onChange(found.expression)
    }
  }

  return (
    <div className={className}>
      <Field label={label} htmlFor={fieldId}>
      {summary}
      {(() => {
        if (hideEditor) return null
        const savedPicker = savedQueries.length > 0 ? (
          <div className="mb-1.5 flex items-center gap-2">
            <Select
              value={selectedSavedQueryId ?? NO_SAVED_QUERY}
              onValueChange={handleSavedPick}
            >
              <SelectTrigger className="h-8 text-xs" aria-label={t("Insert from saved query")}>
                <SelectValue placeholder={t("Insert from saved query…")} />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NO_SAVED_QUERY}>
                  {selectedSavedQueryId !== undefined
                    ? t("Manual expression")
                    : t("Insert from saved query…")}
                </SelectItem>
                {savedQueries.map((saved) => (
                  <SelectItem key={saved.id} value={saved.id}>
                    {saved.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        ) : null
        const editorInput = compact ? (
          <Input
            id={fieldId}
            value={value}
            onChange={(event) => onChange(event.target.value)}
            placeholder={placeholder}
            className="font-mono text-xs"
            spellCheck={false}
            aria-describedby={hint ? hintId : undefined}
          />
        ) : (
          <Textarea
            id={fieldId}
            value={value}
            onChange={(event) => onChange(event.target.value)}
            placeholder={placeholder}
            className="min-h-20 font-mono text-xs"
            spellCheck={false}
            aria-describedby={hint ? hintId : undefined}
          />
        )
        return (
          <>
            {savedPicker}
            {editorInput}
          </>
        )
      })()}

      <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5 text-xs">
        <div className="flex flex-wrap items-center gap-2">
          {activePreview?.status === "loading" ? (
            <span className="inline-flex items-center gap-1 text-muted-foreground">
              <Loader2 className="size-3 animate-spin" aria-hidden="true" />
              {t("Checking matches…")}
            </span>
          ) : activePreview?.status === "ok" ? (
            <>
              <Badge
                variant="outline"
                className={cn(
                  "tabular-nums",
                  (activePreview.total ?? 0) === 0
                    ? "badge-warning"
                    : "badge-info",
                )}
              >
                {t("{count} matching nodes", {
                  count: (activePreview.total ?? 0).toLocaleString(),
                })}
              </Badge>
              {(activePreview.total ?? 0) > 0 ? (
                <Button
                  type="button"
                  variant="ghost"
                  size="xs"
                  className="h-6 px-1.5 text-xs text-muted-foreground"
                  onClick={() => setSampleOpen((open) => !open)}
                  aria-expanded={sampleOpen}
                >
                  {sampleOpen ? t("Hide sample") : t("Preview sample")}
                  {sampleOpen ? (
                    <ChevronUp className="size-3" aria-hidden="true" />
                  ) : (
                    <ChevronDown className="size-3" aria-hidden="true" />
                  )}
                </Button>
              ) : null}
            </>
          ) : activePreview?.status === "error" ? (
            <span role="alert" className="text-destructive">
              {activePreview.error}
            </span>
          ) : null}
        </div>
      </div>

      {sampleOpen && activePreview?.status === "ok" && (activePreview.total ?? 0) > 0 ? (
        <div className="mt-1.5 rounded-md border border-border bg-muted/25 p-2 text-xs">
          {sampleLoading || (!sampleError && sampleQuery !== trimmed) ? (
            <p className="inline-flex items-center gap-1.5 text-muted-foreground">
              <Loader2 className="size-3 animate-spin" aria-hidden="true" />
              {t("Loading sample nodes…")}
            </p>
          ) : sampleError ? (
            <p className="text-destructive">{sampleError}</p>
          ) : sampleNodes.length === 0 ? (
            <p className="text-muted-foreground">{t("No sample nodes returned.")}</p>
          ) : (
            <ul className="max-h-60 space-y-1 overflow-y-auto">
              {sampleNodes.map((node) => (
                <li
                  key={node.id}
                  className="flex flex-wrap items-center justify-between gap-2 rounded bg-background/70 px-2 py-1"
                >
                  <a
                    href={buildHash("nodes", { node: node.id })}
                    className="min-w-0 flex-1 truncate font-medium text-foreground underline-offset-4 hover:underline"
                    title={
                      node.note?.trim() ||
                      node.alias?.trim() ||
                      node.sourceName?.trim() ||
                      node.displayName?.trim() ||
                      node.id
                    }
                  >
                    {node.note?.trim() ||
                      node.alias?.trim() ||
                      node.sourceName?.trim() ||
                      node.displayName?.trim() ||
                      node.id}
                  </a>
                  <span className="flex shrink-0 items-center gap-1.5 font-mono text-[11px] text-muted-foreground">
                    <span>{node.protocol}</span>
                    {node.country ? <span>· {node.country}</span> : null}
                    <span>· {t(node.tier)}</span>
                    <span>· {t(node.visibility)}</span>
                  </span>
                </li>
              ))}
            </ul>
          )}
        </div>
      ) : null}

      {hint ? (
        <p id={hintId} className="text-xs text-muted-foreground">
          {hint}
        </p>
      ) : null}
    </Field>
    </div>
  )
}
