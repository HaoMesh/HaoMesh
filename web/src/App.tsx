import { lazy, memo, startTransition, Suspense, useEffect, useLayoutEffect, useRef, useState } from "react"
import {
  Boxes,
  ChevronDown,
  Database,
  FileCode2,
  FileText,
  GitBranch,
  Globe2,
  KeyRound,
  LayoutDashboard,
  LogOut,
  Map as MapIcon,
  Network,
  Plus,
  Route,
  ScanSearch,
  Search,
  Settings,
  Share2,
  SlidersHorizontal,
  type LucideIcon,
} from "lucide-react"

import { ErrorBoundary } from "@/components/error-boundary"
import { GlobalTaskPill } from "@/components/global-task-pill"
import { SiteLogoMark } from "@/components/site-logo"
import { Button } from "@/components/ui/button"
import { LanguageToggle } from "@/components/ui/language-toggle"
import { ThemeToggle } from "@/components/ui/theme-toggle"
import { Skeleton } from "@/components/ui/skeleton"
import { getNodeFacets } from "@/lib/api"
import { useAuth } from "@/lib/auth-context"
import { useI18n } from "@/lib/i18n"
import { buildHash } from "@/lib/use-url-state"
import { cn } from "@/lib/utils"

const CommandPalette = lazy(() =>
  import("@/components/command-palette").then((m) => ({
    default: m.CommandPalette,
  })),
)
const QuickActionDialog = lazy(() =>
  import("@/components/quick-action-dialog").then((m) => ({
    default: m.QuickActionDialog,
  })),
)
const ShortcutsHelp = lazy(() =>
  import("@/components/shortcuts-help").then((m) => ({
    default: m.ShortcutsHelp,
  })),
)

const loadChainsPage = () =>
  import("@/pages/chains-page").then((m) => ({ default: m.ChainsPage }))
const loadDetectionPage = () =>
  import("@/pages/detection-page").then((m) => ({ default: m.DetectionPage }))
const loadDetectionLogsPage = () =>
  import("@/pages/detection-page").then((m) => ({ default: m.DetectionLogsPage }))
const loadDetectionTargetsPage = () =>
  import("@/pages/detection-page").then((m) => ({
    default: m.DetectionTargetsPage,
  }))
const loadHostsPage = () =>
  import("@/pages/hosts-page").then((m) => ({ default: m.HostsPage }))
const loadNodesPage = () =>
  import("@/pages/nodes-page").then((m) => ({ default: m.NodesPage }))
const loadOverviewPage = () =>
  import("@/pages/overview-page").then((m) => ({ default: m.OverviewPage }))
const loadNodeMapPage = () =>
  import("@/pages/node-map-page").then((m) => ({ default: m.NodeMapPage }))
const loadPoolsPage = () =>
  import("@/pages/pools-page").then((m) => ({ default: m.PoolsPage }))
const loadRoutingPage = () =>
  import("@/pages/routing-page").then((m) => ({ default: m.RoutingPage }))
const loadSharesPage = () =>
  import("@/pages/shares-page").then((m) => ({ default: m.SharesPage }))
const loadSourcesPage = () =>
  import("@/pages/sources-page").then((m) => ({ default: m.SourcesPage }))
const loadTemplatesPage = () =>
  import("@/pages/templates-page").then((m) => ({ default: m.TemplatesPage }))
const loadTokensPage = () =>
  import("@/pages/api-tokens-page").then((m) => ({ default: m.ApiTokensPage }))
const loadSettingsPage = () =>
  import("@/pages/settings-page").then((m) => ({ default: m.SettingsPage }))

const ChainsPage = memo(lazy(loadChainsPage))
const DetectionPage = memo(lazy(loadDetectionPage))
const DetectionLogsPage = memo(lazy(loadDetectionLogsPage))
const DetectionTargetsPage = memo(lazy(loadDetectionTargetsPage))
const HostsPage = memo(lazy(loadHostsPage))
const NodesPage = memo(lazy(loadNodesPage))
const OverviewPage = memo(lazy(loadOverviewPage))
const NodeMapPage = memo(lazy(loadNodeMapPage))
const PoolsPage = memo(lazy(loadPoolsPage))
const RoutingPage = memo(lazy(loadRoutingPage))
const SharesPage = memo(lazy(loadSharesPage))
const SourcesPage = memo(lazy(loadSourcesPage))
const TemplatesPage = memo(lazy(loadTemplatesPage))
const ApiTokensPage = memo(lazy(loadTokensPage))
const SettingsPage = memo(lazy(loadSettingsPage))

function WorkspaceFallback() {
  return (
    <div className="space-y-4" aria-busy="true">
      <Skeleton className="h-8 w-48" />
      <div className="grid grid-cols-2 gap-3 xl:grid-cols-4">
        <Skeleton className="h-24 w-full" />
        <Skeleton className="h-24 w-full" />
        <Skeleton className="h-24 w-full" />
        <Skeleton className="h-24 w-full" />
      </div>
      <Skeleton className="h-64 w-full" />
    </div>
  )
}

type View =
  | "overview"
  | "node-map"
  | "sources"
  | "nodes"
  | "chains"
  | "detection"
  | "detection-logs"
  | "detection-targets"
  | "templates"
  | "shares"
  | "pools"
  | "routing"
  | "hosts"
  | "tokens"
  | "settings"

type NavItem = {
  view: View
  label: string
  icon: LucideIcon
}

type NavGroup = {
  id: string
  label: string
  items: NavItem[]
}

const NAV_GROUPS: NavGroup[] = [
  {
    id: "overview",
    label: "Overview",
    items: [
      {
        view: "overview",
        label: "Dashboard",
        icon: LayoutDashboard,
      },
      {
        view: "node-map",
        label: "Node map",
        icon: MapIcon,
      },
    ],
  },
  {
    id: "assets",
    label: "Node assets",
    items: [
      {
        view: "sources",
        label: "Sources",
        icon: Database,
      },
      {
        view: "nodes",
        label: "Node management",
        icon: Boxes,
      },
      {
        view: "chains",
        label: "Multi-hop chains",
        icon: GitBranch,
      },
    ],
  },
  {
    id: "quality",
    label: "Quality detection",
    items: [
      {
        view: "detection",
        label: "Management",
        icon: ScanSearch,
      },
      {
        view: "detection-logs",
        label: "Logs",
        icon: FileText,
      },
      {
        view: "detection-targets",
        label: "Targets",
        icon: SlidersHorizontal,
      },
    ],
  },
  {
    id: "rules",
    label: "Rules",
    items: [
      {
        view: "routing",
        label: "Routing",
        icon: Route,
      },
      {
        view: "hosts",
        label: "Host overrides",
        icon: Globe2,
      },
      {
        view: "templates",
        label: "Templates",
        icon: FileCode2,
      },
    ],
  },
  {
    id: "distribution",
    label: "Proxy distribution",
    items: [
      {
        view: "shares",
        label: "Subscriptions",
        icon: Share2,
      },
      {
        view: "pools",
        label: "Proxy gateways",
        icon: Network,
      },
    ],
  },
  {
    id: "system",
    label: "System & integrations",
    items: [
      {
        view: "tokens",
        label: "API tokens",
        icon: KeyRound,
      },
      {
        view: "settings",
        label: "System settings",
        icon: Settings,
      },
    ],
  },
]

const ALL_VIEWS: NavItem[] = NAV_GROUPS.flatMap((group) => group.items)
const VALID_VIEWS = new Set<string>(ALL_VIEWS.map((item) => item.view))

// Warm lazy page chunks on hover/focus so the first switch to a heavy page
// (especially Nodes) does not wait for the dev-server transform / chunk fetch.
const PAGE_LOADERS: Record<View, () => Promise<unknown>> = {
  overview: loadOverviewPage,
  "node-map": loadNodeMapPage,
  sources: loadSourcesPage,
  nodes: loadNodesPage,
  chains: loadChainsPage,
  detection: loadDetectionPage,
  "detection-logs": loadDetectionLogsPage,
  "detection-targets": loadDetectionTargetsPage,
  templates: loadTemplatesPage,
  shares: loadSharesPage,
  pools: loadPoolsPage,
  routing: loadRoutingPage,
  hosts: loadHostsPage,
  tokens: loadTokensPage,
  settings: loadSettingsPage,
}

function preloadView(view: View) {
  const loader = PAGE_LOADERS[view]
  if (!loader) return
  // A failed warm-up must not surface as an unhandled rejection; the lazy
  // route itself will retry when the user actually navigates.
  void loader().catch(() => {})
}

// Non-polling workspaces stay mounted after their first visit so returning to
// them is instant and preserves filters, table position and local state.
// Pages with background polling (detection/pools/chains/routing) are excluded.
const KEEP_ALIVE_VIEWS = new Set<View>()

// `g` sequence shortcuts across grouped pages.
const GO_TO_HASHES: Record<string, string> = {
  v: "#overview",
  n: "#nodes",
  s: "#sources",
  m: "#templates",
  k: "#shares",
  l: "#pools",
  c: "#chains",
  r: "#routing",
  h: "#hosts",
  t: "#detection?dtab=tags",
  d: "#detection",
  i: "#detection?dtab=tasks",
  a: "#tokens",
  e: "#settings",
  o: "#node-map",
}

function normalizeAppHash() {
  const raw = window.location.hash.replace(/^#/, "")
  const [hash] = raw.split("?")
  if (!hash || !VALID_VIEWS.has(hash)) return
}

function viewFromHash(): View {
  const raw = window.location.hash.replace(/^#/, "")
  const [hash] = raw.split("?")
  return VALID_VIEWS.has(hash) ? (hash as View) : "overview"
}

function paramsFromHash(): URLSearchParams {
  const hash = window.location.hash.replace(/^#/, "")
  const queryIndex = hash.indexOf("?")
  return new URLSearchParams(queryIndex >= 0 ? hash.slice(queryIndex + 1) : "")
}

function SidebarAssetSummary({ activeView }: { activeView: View }) {
  const { t } = useI18n()
  const [counts, setCounts] = useState<{
    total: number
    mainstream: number
    free: number
    transparent: number
  } | null>(null)
  const lastFetchedAtRef = useRef(0)
  const inFlightRef = useRef(false)
  const activeRef = useRef(false)
  const refreshRef = useRef<() => void>(() => {})

  useEffect(() => {
    activeRef.current = true

    const refresh = () => {
      if (
        !activeRef.current ||
        document.hidden ||
        inFlightRef.current ||
        Date.now() - lastFetchedAtRef.current < 30_000
      ) {
        return
      }

      inFlightRef.current = true
      getNodeFacets()
        .then((facets) => {
          if (!activeRef.current) return
          let mainstream = 0
          let free = 0
          let transparent = 0
          let total = 0
          for (const item of facets.sourceCategory ?? []) {
            total += item.count
            if (item.value === "public_free" || item.value === "wild") {
              free += item.count
            } else if (item.value === "transparent") {
              transparent += item.count
            } else {
              mainstream += item.count
            }
          }
          lastFetchedAtRef.current = Date.now()
          setCounts({ total, mainstream, free, transparent })
        })
        .catch(() => {
          // Summary widget is optional; keep sidebar clean on unauthenticated load.
        })
        .finally(() => {
          inFlightRef.current = false
        })
    }

    refreshRef.current = refresh

    const handleVisibilityChange = () => {
      if (!document.hidden) refresh()
    }

    document.addEventListener("visibilitychange", handleVisibilityChange)

    return () => {
      activeRef.current = false
      refreshRef.current = () => {}
      document.removeEventListener("visibilitychange", handleVisibilityChange)
    }
  }, [])

  useEffect(() => {
    if (activeView) refreshRef.current()
  }, [activeView])

  if (!counts) return null

  return (
    <div className="mx-2 mt-3 rounded-lg border border-hairline bg-surface p-2.5 text-xs">
      <div className="flex items-center justify-between text-fg-tertiary">
        <span>{t("Asset pools")}</span>
        <a
          href="#nodes"
          className="font-mono font-medium tabular-nums text-fg no-underline hover:underline"
        >
          {counts.total.toLocaleString()}
        </a>
      </div>
      <div className="mt-1.5 space-y-0.5">
        <a
          href={buildHash("nodes", {
            q: "srccat:paid_subscription OR srccat:unclassified OR promoted:mainstream",
          })}
          className="flex h-6 items-center justify-between rounded-[4px] px-1.5 text-fg-secondary no-underline t-color hover:bg-hover hover:text-fg"
        >
          <span>{t("Mainstream stable")}</span>
          <span className="font-mono tabular-nums text-status-success">
            {counts.mainstream.toLocaleString()}
          </span>
        </a>
        <a
          href={buildHash("nodes", { q: "srccat:public_free OR srccat:wild" })}
          className="flex h-6 items-center justify-between rounded-[4px] px-1.5 text-fg-secondary no-underline t-color hover:bg-hover hover:text-fg"
        >
          <span>{t("Free & wild pool")}</span>
          <span className="font-mono tabular-nums text-status-warning">
            {counts.free.toLocaleString()}
          </span>
        </a>
        <a
          href={buildHash("nodes", { q: "srccat:transparent" })}
          className="flex h-6 items-center justify-between rounded-[4px] px-1.5 text-fg-secondary no-underline t-color hover:bg-hover hover:text-fg"
        >
          <span>{t("Transparent pool")}</span>
          <span className="font-mono tabular-nums text-fg-tertiary">
            {counts.transparent.toLocaleString()}
          </span>
        </a>
      </div>
    </div>
  )
}

function App() {
  const { t } = useI18n()
  const [view, setView] = useState<View>(viewFromHash)
  const [hashParams, setHashParams] = useState<URLSearchParams>(paramsFromHash)
  const [mountedViews, setMountedViews] = useState<View[]>(() =>
    KEEP_ALIVE_VIEWS.has(view) ? [view] : [],
  )
  const [mobileNavOpen, setMobileNavOpen] = useState(false)
  const [paletteOpen, setPaletteOpen] = useState(false)
  const [quickOpen, setQuickOpen] = useState(false)
  const [shortcutsOpen, setShortcutsOpen] = useState(false)
  const [gPending, setGPending] = useState(false)
  const [scrolled, setScrolled] = useState(false)
  const mainRef = useRef<HTMLElement | null>(null)

  // Sticky topbar only turns into Apple Liquid Glass after the page actually scrolls.
  useEffect(() => {
    const onScroll = () => setScrolled(window.scrollY > 4)
    onScroll()
    window.addEventListener("scroll", onScroll, { passive: true })
    return () => window.removeEventListener("scroll", onScroll)
  }, [])
  const previousView = useRef(view)
  const { user, siteName, siteIcon, logout } = useAuth()
  const currentGroup =
    NAV_GROUPS.find((group) => group.items.some((item) => item.view === view)) ??
    NAV_GROUPS[0]
  const current = ALL_VIEWS.find((item) => item.view === view) ?? ALL_VIEWS[0]
  const CurrentIcon = current.icon
  const renderedViews =
    KEEP_ALIVE_VIEWS.has(view) && !mountedViews.includes(view)
      ? [...mountedViews, view]
      : mountedViews

  useEffect(() => {
    const sync = () => {
      normalizeAppHash()
      // Keep the previous page interactive while the next lazy page suspends;
      // React commits the new view once its component and data are ready.
      startTransition(() => {
        const nextView = viewFromHash()
        setView(nextView)
        setHashParams(paramsFromHash())
        if (KEEP_ALIVE_VIEWS.has(nextView)) {
          setMountedViews((prev) => (prev.includes(nextView) ? prev : [...prev, nextView]))
        }
      })
      setMobileNavOpen(false)
    }
    sync()
    window.addEventListener("hashchange", sync)
    return () => window.removeEventListener("hashchange", sync)
  }, [])

  // Warm the two highest-traffic workspaces shortly after mount so the first
  // navigation to Nodes or Sources does not pay the full lazy-chunk cost.
  useEffect(() => {
    const handle = window.setTimeout(() => {
      preloadView("nodes")
      preloadView("sources")
    }, 1800)
    return () => window.clearTimeout(handle)
  }, [])

  useEffect(() => {
    document.title = `${siteName || "HaoMesh"} · ${t(current.label)}`
  }, [current.label, siteName, t])

  // Kept-alive pages read this to gate global handlers without receiving an
  // `active` prop (which would re-render the whole page). useLayoutEffect keeps
  // it in sync before paint when a route transition commits.
  useLayoutEffect(() => {
    document.documentElement.dataset.activeView = view
  }, [view])

  // Reset scroll and move focus to the main landmark on page changes so
  // keyboard and screen-reader users start at the new page heading.
  useEffect(() => {
    if (previousView.current === view) return
    previousView.current = view
    window.scrollTo({ top: 0 })
    mainRef.current?.focus({ preventScroll: true })
  }, [view])

  // Global keyboard layer: Ctrl/Cmd+K toggles the command palette, Esc keeps
  // closing overlays, and every other shortcut is suppressed while typing or
  // while focus sits inside a Radix dialog, menu or listbox.
  useEffect(() => {
    let pendingG = false
    let gTimer: number | null = null

    const clearG = () => {
      pendingG = false
      if (gTimer !== null) {
        window.clearTimeout(gTimer)
        gTimer = null
      }
      setGPending(false)
    }

    const isTypingTarget = (target: EventTarget | null) => {
      if (!(target instanceof HTMLElement)) return false
      if (target.isContentEditable) return true
      return (
        target.tagName === "INPUT" ||
        target.tagName === "TEXTAREA" ||
        target.tagName === "SELECT"
      )
    }

    const insideOverlay = (target: EventTarget | null) =>
      target instanceof Element &&
      target.closest('[role="dialog"], [role="menu"], [role="listbox"]') !== null

    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "k") {
        event.preventDefault()
        clearG()
        setPaletteOpen((open) => !open)
        return
      }
      if (event.key === "Escape") {
        clearG()
        setMobileNavOpen(false)
        return
      }
      if (isTypingTarget(event.target) || insideOverlay(event.target)) return
      if (event.ctrlKey || event.metaKey || event.altKey) return

      if (event.key === "/") {
        clearG()
        const input = document.querySelector<HTMLInputElement>(
          "input[data-node-search]",
        )
        if (!input) return
        event.preventDefault()
        input.focus()
        input.select()
        return
      }
      if (event.key === "?") {
        event.preventDefault()
        clearG()
        setShortcutsOpen(true)
        return
      }
      if (event.key.toLocaleLowerCase() === "g") {
        event.preventDefault()
        pendingG = true
        setGPending(true)
        if (gTimer !== null) window.clearTimeout(gTimer)
        gTimer = window.setTimeout(() => {
          pendingG = false
          gTimer = null
          setGPending(false)
        }, 1000)
        return
      }
      if (pendingG) {
        const target = GO_TO_HASHES[event.key.toLocaleLowerCase()]
        clearG()
        if (target) {
          event.preventDefault()
          window.location.hash = target
        }
      }
    }

    window.addEventListener("keydown", onKeyDown)
    return () => {
      window.removeEventListener("keydown", onKeyDown)
      if (gTimer !== null) window.clearTimeout(gTimer)
    }
  }, [])

  const renderView = (target: View) => {
    switch (target) {
      case "overview":
        return <OverviewPage />
      case "node-map":
        return <NodeMapPage />
      case "sources":
        return <SourcesPage />
      case "nodes":
        return <NodesPage />
      case "detection":
        return <DetectionPage />
      case "detection-logs":
        return <DetectionLogsPage />
      case "detection-targets":
        return <DetectionTargetsPage />
      case "templates":
        return <TemplatesPage />
      case "shares":
        return <SharesPage />
      case "pools":
        return <PoolsPage />
      case "chains":
        return <ChainsPage />
      case "routing":
        return <RoutingPage focusRuleId={hashParams.get("rule")} />
      case "hosts":
        return <HostsPage />
      case "tokens":
        return <ApiTokensPage />
      case "settings":
        return <SettingsPage />
      default:
        return null
    }
  }

  return (
    <div className="min-h-screen bg-background">
      <a
        href="#main-content"
        onClick={(event) => {
          event.preventDefault()
          mainRef.current?.focus()
        }}
        className="sr-only focus:not-sr-only focus:absolute focus:top-4 focus:left-4 focus:z-50 focus:rounded-md focus:bg-background focus:px-3 focus:py-2 focus:text-sm focus:font-medium focus:ring-2 focus:ring-ring"
      >
        {t("Skip to content")}
      </a>
      <div className="flex min-h-screen w-full md:pl-60">
        <aside className="fixed inset-y-0 left-0 z-30 hidden h-screen w-60 shrink-0 flex-col border-r border-hairline bg-sunken md:flex">
          <a
            href="#overview"
            className="flex h-12 shrink-0 items-center gap-2 border-b border-hairline px-4 text-fg no-underline"
          >
            <SiteLogoMark siteIcon={siteIcon} />
            <span className="truncate text-[13px] font-semibold tracking-[-0.011em]">
              {siteName || "HaoMesh"}
            </span>
          </a>

          <nav
            className="flex-1 overflow-y-auto px-2 py-3"
            aria-label={t("Primary navigation")}
          >
            <div className="space-y-4">
              {NAV_GROUPS.map((group) => (
                <div key={group.id} className="space-y-0.5">
                  <p className="px-2.5 pb-1 text-[11px] font-medium tracking-[0.06em] text-fg-tertiary uppercase">
                    {t(group.label)}
                  </p>
                  {group.items.map((item) => {
                    const Icon = item.icon
                    const active = view === item.view
                    return (
                      <a
                        key={item.view}
                        href={`#${item.view}`}
                        onMouseEnter={() => preloadView(item.view)}
                        onFocus={() => preloadView(item.view)}
                        onPointerDown={() => preloadView(item.view)}
                        aria-current={active ? "page" : undefined}
                        className={cn(
                          "flex h-7 w-full items-center gap-2 rounded-md px-2 text-[13px] font-medium no-underline t-color",
                          active
                            ? "bg-hover text-fg"
                            : "text-fg-secondary hover:bg-hover/60 hover:text-fg",
                        )}
                      >
                        <Icon className="size-3.5 shrink-0" aria-hidden="true" />
                        <span className="min-w-0 flex-1 truncate">
                          {t(item.label)}
                        </span>
                      </a>
                    )
                  })}
                </div>
              ))}
            </div>
            <SidebarAssetSummary activeView={view} />
          </nav>

          <div className="shrink-0 border-t border-hairline px-4 py-3 text-xs text-fg-secondary">
            <div className="flex items-center justify-between gap-2">
              <div className="flex min-w-0 items-center gap-2">
                <span className="size-1.5 shrink-0 rounded-full bg-status-success" aria-hidden="true" />
                <span className="truncate" title={user.email}>
                  {user.displayName || user.email}
                </span>
              </div>
              <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                onClick={() => void logout()}
                aria-label={t("Sign out")}
                title={t("Sign out")}
              >
                <LogOut className="size-3.5" />
              </Button>
            </div>
            <div className="mt-2 flex items-center justify-between">
              <span>{t("Control plane")}</span>
              <div className="flex items-center gap-1">
                <LanguageToggle />
                <ThemeToggle />
              </div>
            </div>
          </div>
        </aside>

        <main
          id="main-content"
          ref={mainRef}
          tabIndex={-1}
          className="flex min-w-0 flex-1 flex-col outline-none"
        >
          <header
            className={cn(
              "sticky top-0 z-20 flex h-12 shrink-0 items-center justify-between gap-3 border-b border-hairline bg-app px-4 md:px-6",
              scrolled && "shadow-[var(--shadow-sm)]",
            )}
          >
            <div className="flex min-w-0 items-center gap-2">
              <a
                href="#overview"
                className="flex items-center gap-2 text-fg no-underline md:hidden"
              >
                <SiteLogoMark siteIcon={siteIcon} />
                <span className="truncate text-[13px] font-semibold tracking-[-0.011em]">
                  {siteName || "HaoMesh"}
                </span>
              </a>
              <nav
                aria-label={t("Breadcrumb")}
                className="hidden min-w-0 items-center gap-1.5 text-[13px] md:flex"
              >
                <a
                  href="#overview"
                  className="rounded-sm text-fg-tertiary no-underline t-color hover:text-fg hover:underline underline-offset-4"
                >
                  {t("Workspace")}
                </a>
                {currentGroup.id !== "overview" ? (
                  <>
                    <span className="text-fg-tertiary" aria-hidden="true">
                      ›
                    </span>
                    <span className="text-fg-tertiary">{t(currentGroup.label)}</span>
                  </>
                ) : null}
                <span className="text-fg-tertiary" aria-hidden="true">
                  ›
                </span>
                <a
                  href={`#${view}`}
                  className="truncate rounded-sm font-medium text-fg no-underline t-color hover:underline underline-offset-4"
                  aria-current="page"
                >
                  {t(current.label)}
                </a>
              </nav>
              {gPending ? (
                <span
                  role="status"
                  className="inline-flex items-center gap-1 rounded-[4px] border border-hairline bg-inset px-1.5 py-0.5 font-mono text-[11px] text-fg-secondary"
                >
                  g<span aria-hidden="true">…</span>
                  <span className="sr-only">
                    {t("Press a second key to navigate")}
                  </span>
                </span>
              ) : null}
            </div>
            <div className="flex items-center gap-2">
              <GlobalTaskPill />
              <Button
                variant="outline"
                size="sm"
                className="hidden gap-2 md:inline-flex"
                onClick={() => setPaletteOpen(true)}
              >
                <Search
                  className="size-3.5 text-fg-tertiary"
                  aria-hidden="true"
                />
                <span className="text-[13px] text-fg-secondary">
                  {t("Search or jump to…")}
                </span>
                <kbd className="ml-2 inline-flex h-5 items-center rounded-[4px] border border-hairline bg-inset px-1.5 font-mono text-[11px] text-fg-secondary">
                  ⌘K
                </kbd>
              </Button>
              <Button
                variant="ghost"
                size="icon-sm"
                className="md:hidden"
                onClick={() => setPaletteOpen(true)}
                aria-label={t("Search or jump to…")}
              >
                <Search className="size-4" />
              </Button>
              <Button
                size="sm"
                className="hidden gap-1.5 sm:inline-flex"
                onClick={() => setQuickOpen(true)}
              >
                <Plus className="size-3.5" aria-hidden="true" />
                {t("Quick action")}
              </Button>
              <div className="relative md:hidden">
                <Button
                  variant="outline"
                  size="sm"
                  className="gap-2"
                  onClick={() => setMobileNavOpen((open) => !open)}
                  aria-expanded={mobileNavOpen}
                  aria-controls="mobile-nav"
                  aria-haspopup="true"
                >
                  <CurrentIcon className="size-4" aria-hidden="true" />
                  <span>{t(current.label)}</span>
                  <ChevronDown
                    className={cn(
                      "size-4",
                      mobileNavOpen && "rotate-180",
                    )}
                    aria-hidden="true"
                  />
                </Button>
                {mobileNavOpen ? (
                  <>
                    <div
                      className="fixed inset-0 z-20"
                      aria-hidden="true"
                      onClick={() => setMobileNavOpen(false)}
                    />
                    <nav
                      id="mobile-nav"
                      aria-label={t("Primary navigation")}
                      className="surface-overlay absolute right-0 top-full z-30 mt-2 max-h-[calc(100dvh-5rem)] w-64 max-w-[calc(100vw-2rem)] overflow-y-auto rounded-xl p-2 text-fg"
                    >
                      <div className="space-y-3">
                        {NAV_GROUPS.map((group) => (
                          <div key={group.id} className="space-y-0.5">
                            <p className="px-2 pb-1 text-[11px] font-medium tracking-[0.06em] text-fg-tertiary uppercase">
                              {t(group.label)}
                            </p>
                            {group.items.map((item) => {
                              const Icon = item.icon
                              const active = view === item.view
                              return (
                                <a
                                  key={item.view}
                                  href={`#${item.view}`}
                                  onClick={() => setMobileNavOpen(false)}
                                  onPointerDown={() => preloadView(item.view)}
                                  onFocus={() => preloadView(item.view)}
                                  aria-current={active ? "page" : undefined}
                                  className={cn(
                                    "flex min-h-9 w-full items-center gap-2 rounded-md px-2 text-[13px] no-underline t-color",
                                    active
                                      ? "bg-hover font-medium text-fg"
                                      : "text-fg-secondary hover:bg-hover/60 hover:text-fg",
                                  )}
                                >
                                  <Icon className="size-4 shrink-0" aria-hidden="true" />
                                  <span className="flex-1 truncate">{t(item.label)}</span>
                                </a>
                              )
                            })}
                          </div>
                        ))}
                      </div>
                      <div className="mt-2 border-t border-hairline pt-2">
                        <button
                          type="button"
                          onClick={() => {
                            setMobileNavOpen(false)
                            setQuickOpen(true)
                          }}
                          className="flex min-h-9 w-full items-center gap-2 rounded-md px-2 text-left text-[13px] text-fg-secondary t-color hover:bg-hover hover:text-fg sm:hidden"
                        >
                          <Plus className="size-4 shrink-0" aria-hidden="true" />
                          <span className="flex-1">{t("Quick action")}</span>
                        </button>
                        <div className="mt-1 flex items-center justify-between gap-2 px-1">
                          <button
                            type="button"
                            onClick={() => {
                              setMobileNavOpen(false)
                              void logout()
                            }}
                            className="inline-flex min-h-9 items-center gap-1.5 rounded-md px-2 text-xs text-fg-secondary t-color hover:bg-hover hover:text-fg"
                          >
                            <LogOut className="size-3.5 shrink-0" aria-hidden="true" />
                            <span>{t("Sign out")}</span>
                          </button>
                          <LanguageToggle />
                        </div>
                      </div>
                    </nav>
                  </>
                ) : null}
              </div>
              <div className="md:hidden">
                <ThemeToggle />
              </div>
            </div>
          </header>

          <div className="relative mx-auto w-full max-w-[1400px] flex-1 px-4 py-5 md:px-6">
            <Suspense fallback={<WorkspaceFallback />}>
              {renderedViews.map((mountedView) => (
                <div
                  key={mountedView}
                  aria-hidden={mountedView !== view}
                  inert={mountedView !== view}
                  className={
                    mountedView === view
                      ? undefined
                      : "pointer-events-none invisible absolute inset-0 overflow-hidden"
                  }
                >
                  <ErrorBoundary resetKey={mountedView}>
                    <Suspense fallback={<WorkspaceFallback />}>
                      {renderView(mountedView)}
                    </Suspense>
                  </ErrorBoundary>
                </div>
              ))}
              {!KEEP_ALIVE_VIEWS.has(view) ? (
                <ErrorBoundary resetKey={view}>
                  <Suspense fallback={<WorkspaceFallback />}>
                    {renderView(view)}
                  </Suspense>
                </ErrorBoundary>
              ) : null}
            </Suspense>
          </div>
        </main>
      </div>
      <Suspense fallback={null}>
        {paletteOpen ? (
          <CommandPalette open={paletteOpen} onOpenChange={setPaletteOpen} />
        ) : null}
        {quickOpen ? (
          <QuickActionDialog open={quickOpen} onOpenChange={setQuickOpen} />
        ) : null}
        {shortcutsOpen ? (
          <ShortcutsHelp open={shortcutsOpen} onOpenChange={setShortcutsOpen} />
        ) : null}
      </Suspense>
    </div>
  )
}

export default App
