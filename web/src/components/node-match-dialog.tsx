import { useEffect, useRef, useState } from "react"
import { Loader2 } from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { listNodes, type ProxyNode } from "@/lib/api"
import { t } from "@/lib/i18n"

const PAGE_SIZE = 100

function nodeLabel(node: ProxyNode) {
  return (
    node.displayName?.trim() ||
    node.alias?.trim() ||
    node.note?.trim() ||
    node.sourceName?.trim() ||
    node.id
  )
}

/**
 * Lists the nodes matching a dynamic query without leaving the current page.
 * Pages are loaded on demand (100 per request) so a 700+ match shares keep the
 * dialog fast.
 */
export function NodeMatchDialog({
  open,
  query,
  onOpenChange,
}: {
  open: boolean
  query: string
  onOpenChange: (open: boolean) => void
}) {
  const [nodes, setNodes] = useState<ProxyNode[]>([])
  const [total, setTotal] = useState(0)
  const [cursor, setCursor] = useState("")
  const [loading, setLoading] = useState(false)
  const [loadingMore, setLoadingMore] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const requestSeq = useRef(0)

  useEffect(() => {
    if (!open) return
    const seq = ++requestSeq.current
    queueMicrotask(() => {
      if (requestSeq.current !== seq) return
      setNodes([])
      setTotal(0)
      setCursor("")
      setError(null)
      setLoading(true)
    })
    listNodes({ q: query.trim() || undefined, limit: PAGE_SIZE, total: true })
      .then((page) => {
        if (requestSeq.current !== seq) return
        const list = page.nodes ?? []
        setNodes(list)
        setCursor(page.nextCursor ?? "")
        setTotal(page.total ?? list.length)
      })
      .catch((err: unknown) => {
        if (requestSeq.current !== seq) return
        setError(err instanceof Error ? err.message : t("Failed to load matching nodes"))
      })
      .finally(() => {
        if (requestSeq.current === seq) setLoading(false)
      })
    return () => {
      requestSeq.current += 1
    }
  }, [open, query])

  const loadMore = async () => {
    if (!cursor || loadingMore) return
    const seq = requestSeq.current
    setLoadingMore(true)
    setError(null)
    try {
      const page = await listNodes({ q: query.trim() || undefined, limit: PAGE_SIZE, cursor })
      if (requestSeq.current !== seq) return
      setNodes((current) => [...current, ...(page.nodes ?? [])])
      setCursor(page.nextCursor ?? "")
    } catch (err) {
      if (requestSeq.current !== seq) return
      setError(err instanceof Error ? err.message : t("Failed to load matching nodes"))
    } finally {
      if (requestSeq.current === seq) setLoadingMore(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-3xl">
        <DialogHeader>
          <DialogTitle>{t("Matching nodes")}</DialogTitle>
          <DialogDescription>
            {loading
              ? t("Loading matching nodes…")
              : total > nodes.length
                ? t("Showing {shown} of {total} matching nodes", {
                    shown: nodes.length.toLocaleString(),
                    total: total.toLocaleString(),
                  })
                : t("{count} matching nodes", { count: total.toLocaleString() })}
          </DialogDescription>
        </DialogHeader>

        <div className="min-h-0 flex-1 space-y-1 overflow-y-auto py-2" style={{ maxHeight: "60vh" }}>
          {loading ? (
            <p className="flex items-center gap-2 py-6 text-sm text-muted-foreground">
              <Loader2 className="size-4 animate-spin" aria-hidden="true" />
              {t("Loading matching nodes…")}
            </p>
          ) : error ? (
            <p role="alert" className="py-4 text-sm text-destructive">{error}</p>
          ) : nodes.length === 0 ? (
            <p className="py-6 text-sm text-muted-foreground">{t("No nodes match this query.")}</p>
          ) : (
            nodes.map((node) => (
              <div
                key={node.id}
                className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border/60 px-2.5 py-1.5 text-xs"
              >
                <span className="min-w-0 flex-1 truncate font-medium text-foreground" title={nodeLabel(node)}>
                  {nodeLabel(node)}
                </span>
                <span className="flex shrink-0 items-center gap-1.5 font-mono text-[11px] text-muted-foreground">
                  <Badge variant="outline" className="font-mono text-[10px]">{node.protocol}</Badge>
                  {node.country ? <span>{node.country}</span> : null}
                  <span>{t(node.tier)}</span>
                  <span>
                    {typeof node.latencyMs === "number"
                      ? `${node.latencyMs} ms`
                      : t("No latency")}
                  </span>
                </span>
              </div>
            ))
          )}
        </div>

        <DialogFooter className="items-center justify-between gap-2 sm:justify-between">
          <div>
            {cursor ? (
              <Button type="button" variant="outline" size="sm" onClick={() => void loadMore()} disabled={loadingMore}>
                {loadingMore ? <Loader2 className="size-3.5 animate-spin" aria-hidden="true" /> : null}
                {t("Load more")}
              </Button>
            ) : null}
          </div>
          <Button type="button" variant="outline" size="sm" onClick={() => onOpenChange(false)}>
            {t("Close")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}