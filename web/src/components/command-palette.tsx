import {
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent as ReactKeyboardEvent,
} from "react"
import {
  Boxes,
  ClipboardCheck,
  Database,
  FileCode2,
  FileText,
  GitBranch,
  Globe2,
  KeyRound,
  LayoutDashboard,
  Network,
  Plus,
  Route,
  ScanSearch,
  Search,
  Settings,
  Share2,
  SlidersHorizontal,
  Tags,
  type LucideIcon,
} from "lucide-react"

import { Badge } from "@/components/ui/badge"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import {
  listChains,
  listNodes,
  listPools,
  listShares,
  listSources,
  type Chain,
  type Pool,
  type ProxyNode,
  type Share,
  type Source,
  type SourceCategory,
  type SourceKind,
} from "@/lib/api"
import { t } from "@/lib/i18n"
import { cn } from "@/lib/utils"

type PaletteGroupKey =
  | "nodes"
  | "sources"
  | "shares"
  | "pools"
  | "chains"
  | "pages"
  | "actions"

interface PaletteBadge {
  label: string
  variant?: "secondary" | "outline"
  className?: string
}

interface PaletteItem {
  id: string
  group: PaletteGroupKey
  label: string
  hint?: string
  badges?: PaletteBadge[]
  icon: LucideIcon
  hash: string
}

interface PageDefinition {
  view: string
  hash?: string
  label: string
  icon: LucideIcon
}

interface EntityResult<T> {
  items: T[]
  failed: boolean
}

const EMPTY_RESULT: EntityResult<never> = { items: [], failed: false }

const PAGES: PageDefinition[] = [
  { view: "overview", label: "Dashboard", icon: LayoutDashboard },
  { view: "sources", label: "Sources", icon: Database },
  { view: "nodes", label: "Node management", icon: Boxes },
  { view: "chains", label: "Multi-hop chains", icon: GitBranch },
  { view: "tag-rules", label: "Tag rules", icon: Tags },
  { view: "detection", label: "Management", icon: ScanSearch },
  { view: "detection-tasks", hash: "#detection?dtab=tasks", label: "Detection policies", icon: ClipboardCheck },
  { view: "detection-logs", hash: "#detection-logs", label: "Detection logs", icon: FileText },
  { view: "detection-targets", hash: "#detection-targets", label: "Detection targets", icon: SlidersHorizontal },
  { view: "templates", label: "Templates", icon: FileCode2 },
  { view: "shares", label: "Subscriptions", icon: Share2 },
  { view: "pools", label: "Proxy gateways", icon: Network },
  { view: "routing", label: "Routing rules", icon: Route },
  { view: "hosts", label: "Host overrides", icon: Globe2 },
  { view: "tokens", label: "API tokens", icon: KeyRound },
  { view: "settings", label: "System settings", icon: Settings },
]

const ACTIONS: PageDefinition[] = [
  { view: "sources", label: "New source", icon: Plus },
  { view: "tag-rules", hash: "#tag-rules?new=1", label: "New tag rule", icon: Plus },
  { view: "inspections", hash: "#detection?dtab=tasks&new=1", label: "Run detection task", icon: Plus },
  { view: "shares", hash: "#shares?new=1", label: "New share", icon: Plus },
  { view: "pools", hash: "#pools?new=1", label: "New pool", icon: Plus },
  { view: "chains", hash: "#chains?new=1", label: "New chain", icon: Plus },
  { view: "routing", hash: "#routing?new=1", label: "New route rule", icon: Plus },
  { view: "hosts", hash: "#hosts?new=1", label: "New host", icon: Plus },
]

const MAX_PER_GROUP = 8

function sourceKindLabel(kind: SourceKind) {
  switch (kind) {
    case "subscription_url":
      return t("Subscription URL")
    case "file":
      return t("File")
    case "api":
      return t("API")
    case "manual":
      return t("Manual")
    default:
      return kind
  }
}

function sourceCategoryLabel(category: SourceCategory) {
  switch (category) {
    case "paid_subscription":
      return t("Paid subscription")
    case "public_free":
      return t("Public free")
    case "wild":
      return t("Wild")
    case "transparent":
      return t("Transparent")
    case "unclassified":
      return t("Unclassified")
    default:
      return String(category)
  }
}

function sourceHealth(source: Source) {
  switch (source.healthState) {
    case "cooling":
      return { label: t("cooling"), className: "badge-warning" }
    case "paused":
      return { label: t("paused by policy"), className: "badge-warning" }
    case "couldNotFetch":
      return { label: t("could not fetch"), className: "badge-danger" }
    default:
      return { label: t("active"), className: "badge-success" }
  }
}

function tierBadgeClass(tier: string) {
  switch (tier) {
    case "core":
      return "badge-success"
    case "good":
      return "badge-good"
    case "probation":
    case "flaky":
      return "badge-warning"
    case "dead":
      return "badge-danger"
    default:
      return "border-border text-muted-foreground"
  }
}

function matchesTerm(term: string, values: Array<string | undefined>) {
  const needle = term.toLocaleLowerCase()
  return values.some(
    (value) => value != null && value.toLocaleLowerCase().includes(needle),
  )
}

function optionId(index: number) {
  return `command-palette-option-${index}`
}

function PaletteBody({ onClose }: { onClose: () => void }) {
  const [query, setQuery] = useState("")
  const [activeIndex, setActiveIndex] = useState(0)
  const [sources, setSources] = useState<EntityResult<Source>>(EMPTY_RESULT)
  const [shares, setShares] = useState<EntityResult<Share>>(EMPTY_RESULT)
  const [pools, setPools] = useState<EntityResult<Pool>>(EMPTY_RESULT)
  const [chains, setChains] = useState<EntityResult<Chain>>(EMPTY_RESULT)
  const [nodeResult, setNodeResult] = useState<{
    term: string
    nodes: ProxyNode[]
    failed: boolean
  } | null>(null)
  const nodeRequest = useRef(0)
  const listRef = useRef<HTMLDivElement>(null)
  const listId = useId()

  // Lists are small (single tenant) and fetched once when the palette opens;
  // each failure is tracked separately so one broken endpoint never hides the
  // other groups.
  useEffect(() => {
    let alive = true
    listSources()
      .then((data) => {
        if (alive) setSources({ items: data.sources ?? [], failed: false })
      })
      .catch(() => {
        if (alive) setSources({ items: [], failed: true })
      })
    listShares()
      .then((data) => {
        if (alive) setShares({ items: data.shares ?? [], failed: false })
      })
      .catch(() => {
        if (alive) setShares({ items: [], failed: true })
      })
    listPools()
      .then((data) => {
        if (alive) setPools({ items: data.pools ?? [], failed: false })
      })
      .catch(() => {
        if (alive) setPools({ items: [], failed: true })
      })
    listChains()
      .then((data) => {
        if (alive) setChains({ items: data.chains ?? [], failed: false })
      })
      .catch(() => {
        if (alive) setChains({ items: [], failed: true })
      })
    return () => {
      alive = false
    }
  }, [])

  const term = query.trim()

  // Node search is the only query-driven API call. The debounce and the request
  // sequence together ensure a slow response can never overwrite a newer term.
  useEffect(() => {
    const request = ++nodeRequest.current
    if (term.length < 2) return
    const handle = window.setTimeout(() => {
      listNodes({ q: term, limit: 8 })
        .then((data) => {
          if (nodeRequest.current !== request) return
          setNodeResult({ term, nodes: data.nodes ?? [], failed: false })
        })
        .catch(() => {
          if (nodeRequest.current !== request) return
          setNodeResult({ term, nodes: [], failed: true })
        })
    }, 250)
    return () => {
      window.clearTimeout(handle)
    }
  }, [term])

  const groups = useMemo(() => {
    const entityTerm = term.length > 0
    const nodeReady = term.length >= 2 && nodeResult?.term === term
    const nodeFailed = Boolean(nodeReady && nodeResult?.failed)

    const nodeItems: PaletteItem[] = nodeReady
      ? (nodeResult?.nodes ?? []).map((node) => ({
          id: `node-${node.id}`,
          group: "nodes" as const,
          label:
            node.note?.trim() ||
            node.alias?.trim() ||
            node.sourceName?.trim() ||
            node.displayName?.trim() ||
            `${node.server}:${node.port}`,
          hint: node.note?.trim()
            ? node.alias?.trim() || node.sourceName?.trim() || node.primarySource?.name
            : node.primarySource?.name || node.country,
          badges: [
            { label: node.protocol, variant: "secondary" as const },
            {
              label: node.tier,
              variant: "outline" as const,
              className: tierBadgeClass(node.tier),
            },
          ],
          icon: Boxes,
          hash: `#nodes?node=${encodeURIComponent(node.id)}`,
        }))
      : []

    const sourceItems: PaletteItem[] = !entityTerm
      ? []
      : sources.items
          .filter((source) =>
            matchesTerm(term, [
              source.name,
              sourceKindLabel(source.kind),
              sourceCategoryLabel(source.category),
            ]),
          )
          .slice(0, MAX_PER_GROUP)
          .map((source) => {
            const health = sourceHealth(source)
            return {
              id: `source-${source.id}`,
              group: "sources" as const,
              label: source.name,
              hint: sourceKindLabel(source.kind),
              badges: [
                {
                  label: sourceCategoryLabel(source.category),
                  variant: "outline" as const,
                },
                {
                  label: health.label,
                  variant: "outline" as const,
                  className: health.className,
                },
              ],
              icon: Database,
              hash: `#sources?source=${encodeURIComponent(source.id)}`,
            }
          })

    const shareItems: PaletteItem[] = !entityTerm
      ? []
      : shares.items
          .filter((share) =>
            matchesTerm(term, [share.name, share.expression, share.format]),
          )
          .slice(0, MAX_PER_GROUP)
          .map((share) => ({
            id: `share-${share.id}`,
            group: "shares" as const,
            label: share.name,
            hint: share.format,
            icon: Share2,
            hash: `#shares?share=${encodeURIComponent(share.id)}`,
          }))

    const poolItems: PaletteItem[] = !entityTerm
      ? []
      : pools.items
          .filter((pool) =>
            matchesTerm(term, [pool.name, pool.expression, pool.strategy]),
          )
          .slice(0, MAX_PER_GROUP)
          .map((pool) => ({
            id: `pool-${pool.id}`,
            group: "pools" as const,
            label: pool.name,
            hint: `${pool.strategy} · :${pool.listenPort}`,
            icon: Network,
            hash: `#pools?pool=${encodeURIComponent(pool.id)}`,
          }))

    const chainItems: PaletteItem[] = !entityTerm
      ? []
      : chains.items
          .filter(
            (chain) =>
              matchesTerm(term, [
                chain.name,
                ...chain.hops.map((hop) => hop.expression),
              ]),
          )
          .slice(0, MAX_PER_GROUP)
          .map((chain) => ({
            id: `chain-${chain.id}`,
            group: "chains" as const,
            label: chain.name,
            hint: t("{count} hops", { count: chain.hops.length }),
            icon: GitBranch,
            hash: `#chains?chain=${encodeURIComponent(chain.id)}`,
          }))

    const pageItems: PaletteItem[] = PAGES.filter((page) =>
      matchesTerm(term, [page.label, t(page.label), page.view]),
    ).map((page) => ({
      id: `page-${page.view}`,
      group: "pages" as const,
      label: t(page.label),
      icon: page.icon,
      hash: page.hash ?? `#${page.view}`,
    }))

    const actionItems: PaletteItem[] = ACTIONS.filter((action) =>
      matchesTerm(term, [action.label, t(action.label)]),
    ).map((action) => ({
      id: `action-${action.label}`,
      group: "actions" as const,
      label: t(action.label),
      icon: action.icon,
      hash: action.hash ?? `#${action.view}?new=1`,
    }))

    const definitions: Array<{
      key: PaletteGroupKey
      label: string
      items: PaletteItem[]
      failed: boolean
    }> = [
      { key: "nodes", label: t("Nodes"), items: nodeItems, failed: nodeFailed },
      {
        key: "sources",
        label: t("Sources"),
        items: sourceItems,
        failed: entityTerm && sources.failed,
      },
      {
        key: "shares",
        label: t("Shares"),
        items: shareItems,
        failed: entityTerm && shares.failed,
      },
      {
        key: "pools",
        label: t("Pools"),
        items: poolItems,
        failed: entityTerm && pools.failed,
      },
      {
        key: "chains",
        label: t("Chains"),
        items: chainItems,
        failed: entityTerm && chains.failed,
      },
      { key: "pages", label: t("Pages"), items: pageItems, failed: false },
      { key: "actions", label: t("Actions"), items: actionItems, failed: false },
    ]

    return definitions.filter((group) => group.items.length > 0 || group.failed)
  }, [term, nodeResult, sources, shares, pools, chains])

  const flatItems = useMemo(
    () => groups.flatMap((group) => group.items),
    [groups],
  )
  const active =
    flatItems.length === 0 ? -1 : Math.min(activeIndex, flatItems.length - 1)

  useEffect(() => {
    const list = listRef.current
    if (!list) return
    const element = list.querySelector<HTMLElement>('[data-active="true"]')
    element?.scrollIntoView({ block: "nearest" })
  }, [active, term])

  const choose = (item: PaletteItem | undefined) => {
    if (!item) return
    onClose()
    window.location.hash = item.hash
  }

  const move = (delta: number) => {
    if (flatItems.length === 0) return
    setActiveIndex((current) => {
      const base = Math.min(Math.max(current, 0), flatItems.length - 1)
      return (base + delta + flatItems.length) % flatItems.length
    })
  }

  const handleInputKeyDown = (event: ReactKeyboardEvent<HTMLInputElement>) => {
    if (event.nativeEvent.isComposing) return
    if (event.key === "ArrowDown") {
      event.preventDefault()
      event.stopPropagation()
      move(1)
    } else if (event.key === "ArrowUp") {
      event.preventDefault()
      event.stopPropagation()
      move(-1)
    } else if (event.key === "Enter") {
      event.preventDefault()
      event.stopPropagation()
      choose(flatItems[active])
    }
  }

  return (
    <>
      <DialogTitle className="sr-only">{t("Command palette")}</DialogTitle>
      <DialogDescription className="sr-only">
        {t("Search pages, nodes, sources and actions.")}
      </DialogDescription>
      <div className="flex items-center gap-2 border-b border-hairline px-3">
        <Search
          className="size-4 shrink-0 text-fg-tertiary"
          aria-hidden="true"
        />
        <Input
          autoFocus
          value={query}
          onChange={(event) => {
            setQuery(event.target.value)
            setActiveIndex(0)
          }}
          onKeyDown={handleInputKeyDown}
          role="combobox"
          aria-expanded={true}
          aria-controls={listId}
          aria-activedescendant={active >= 0 ? optionId(active) : undefined}
          aria-autocomplete="list"
          aria-label={t("Search or jump to…")}
          placeholder={t("Search or jump to…")}
          className="h-11 border-0 bg-transparent px-0 text-[13px] shadow-none focus-visible:ring-0 dark:bg-transparent"
        />
        <kbd className="inline-flex h-5 shrink-0 items-center rounded-[4px] border border-hairline bg-inset px-1.5 font-mono text-[11px] text-fg-secondary">
          esc
        </kbd>
      </div>

      <div
        ref={listRef}
        id={listId}
        role="listbox"
        aria-label={t("Command results")}
        className="max-h-[60vh] overflow-y-auto p-2"
      >
        {groups.map((group) => (
          <div
            key={group.key}
            role="group"
            aria-label={group.label}
            className="mb-1 last:mb-0"
          >
            <p
              className="px-2 pt-2 pb-1 text-[11px] font-medium tracking-[0.04em] text-fg-tertiary uppercase"
              aria-hidden="true"
            >
              {group.label}
            </p>
            {group.items.length === 0 && group.failed ? (
              <p className="px-2 py-1.5 text-xs text-fg-tertiary">
                {t("Search unavailable")}
              </p>
            ) : null}
            {group.items.map((item) => {
              const index = flatItems.indexOf(item)
              const Icon = item.icon
              const selected = index === active
              return (
                <div
                  key={item.id}
                  id={optionId(index)}
                  role="option"
                  aria-selected={selected}
                  data-active={selected ? "true" : undefined}
                  onMouseEnter={() => setActiveIndex(index)}
                  onMouseDown={(event) => event.preventDefault()}
                  onClick={() => choose(item)}
                  className={cn(
                    "flex h-7 min-h-7 cursor-pointer items-center gap-2 rounded-[4px] px-2 text-[13px] t-color",
                    selected ? "bg-hover text-fg" : "text-fg-secondary",
                  )}
                >
                  <Icon className="size-3.5 shrink-0" aria-hidden="true" />
                  <span className="min-w-0 flex-1 truncate">{item.label}</span>
                  {item.badges?.map((badge, badgeIndex) => (
                    <Badge
                      key={`${badge.label}-${badgeIndex}`}
                      variant={badge.variant ?? "outline"}
                      className={cn(
                        "hidden shrink-0 sm:inline-flex",
                        badge.className,
                      )}
                    >
                      {badge.label}
                    </Badge>
                  ))}
                  {item.hint ? (
                    <span
                      className={cn(
                        "max-w-44 shrink-0 truncate text-[11px]",
                        selected ? "text-fg-secondary" : "text-fg-tertiary",
                      )}
                    >
                      {item.hint}
                    </span>
                  ) : null}
                </div>
              )
            })}
          </div>
        ))}
        {flatItems.length === 0 && !groups.some((group) => group.failed) ? (
          <p className="px-2 py-6 text-center text-[13px] text-fg-tertiary">
            {t("No results")}
          </p>
        ) : null}
      </div>

      <div className="flex items-center justify-between gap-2 border-t border-hairline px-3 py-2 text-xs text-fg-secondary">
        <span className="flex items-center gap-1.5">
          <kbd className="inline-flex h-5 min-w-5 items-center justify-center rounded-[4px] border border-hairline bg-inset px-1 font-mono">
            ↑
          </kbd>
          <kbd className="inline-flex h-5 min-w-5 items-center justify-center rounded-[4px] border border-hairline bg-inset px-1 font-mono">
            ↓
          </kbd>
          {t("Navigate")}
        </span>
        <span className="flex items-center gap-1.5">
          <kbd className="inline-flex h-5 min-w-5 items-center justify-center rounded-[4px] border border-hairline bg-inset px-1 font-mono">
            ↵
          </kbd>
          {t("Select")}
        </span>
      </div>

      <div aria-live="polite" className="sr-only">
        {flatItems.length === 0
          ? t("No results")
          : t("{count} results", { count: flatItems.length })}
      </div>
    </>
  )
}

export function CommandPalette({
  open,
  onOpenChange,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        showCloseButton={false}
        className="top-[18%] !h-auto !max-h-[75vh] translate-y-0 gap-0 overflow-hidden! p-0 sm:!max-w-[640px]"
      >
        {open ? <PaletteBody onClose={() => onOpenChange(false)} /> : null}
      </DialogContent>
    </Dialog>
  )
}
