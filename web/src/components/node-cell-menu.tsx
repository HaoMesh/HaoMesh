import {
  Fragment,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type KeyboardEvent as ReactKeyboardEvent,
  type RefObject,
} from "react"
import { createPortal } from "react-dom"
import { Ban, Copy, Filter } from "lucide-react"

import { t } from "@/lib/i18n"
import type {
  NodeCellMenuEntry,
  NodeCellMenuModel,
} from "@/lib/node-cell-filter"
import { cn } from "@/lib/utils"

export type NodeCellMenuAction = "filter" | "exclude" | "copy"

function menuItems(container: HTMLElement | null) {
  if (!container) return [] as HTMLButtonElement[]
  return Array.from(
    container.querySelectorAll<HTMLButtonElement>(
      "button[data-cell-menu-item]:not(:disabled)",
    ),
  )
}

/**
 * Pointer-positioned cell context menu. Radix dropdowns anchor to a trigger,
 * but a context menu is positioned at the right-click point (or at the focused
 * cell for Shift+F10 / ContextMenu). Focus moves to the first item on open,
 * arrow keys and Tab cycle items, Enter activates and Escape closes and
 * returns focus to the originating cell.
 */
export function NodeCellMenu({
  x,
  y,
  model,
  scrollContainerRef,
  onAction,
  onClose,
}: {
  x: number
  y: number
  model: NodeCellMenuModel
  /** Ref to the table scroller; only its scroll closes the menu. */
  scrollContainerRef?: RefObject<HTMLElement | null>
  onAction: (
    action: NodeCellMenuAction,
    entry: NodeCellMenuEntry,
  ) => void | Promise<void>
  onClose: (restoreFocus: boolean) => void
}) {
  const panelRef = useRef<HTMLDivElement>(null)
  const menuRef = useRef<HTMLDivElement>(null)
  const [position, setPosition] = useState({ left: x, top: y })
  // The parent recreates onClose every render; keep the listener effect stable
  // so its open-time scroll grace period is not restarted by unrelated renders.
  const onCloseRef = useRef(onClose)
  useEffect(() => {
    onCloseRef.current = onClose
  }, [onClose])

  useLayoutEffect(() => {
    const panel = panelRef.current
    if (!panel) return
    const rect = panel.getBoundingClientRect()
    const margin = 8
    setPosition({
      left: Math.max(
        margin,
        Math.min(x, window.innerWidth - rect.width - margin),
      ),
      top: Math.max(
        margin,
        Math.min(y, window.innerHeight - rect.height - margin),
      ),
    })
    const first = menuItems(menuRef.current)[0]
    if (first) first.focus()
    else menuRef.current?.focus()
  }, [x, y, model])

  useEffect(() => {
    const close = () => onCloseRef.current(false)
    const closeOutside = (event: PointerEvent) => {
      if (panelRef.current?.contains(event.target as Node)) return
      close()
    }
    // Scrolling the page, the search box or any other region must not close
    // the menu (focusing the first item can itself scroll the document). Only
    // the table's own scroll container, a window resize or a route change
    // invalidates the anchor position this menu was opened at. Capture is
    // needed because scroll events do not bubble; the target check keeps
    // other scrollers from closing it.
    //
    // Scroll events caused while the menu is opening (focus moving into the
    // menu, the browser scrolling the clicked cell into view, scroll
    // anchoring) are not user intent, so the handler is armed one tick later.
    let armed = false
    const armTimer = window.setTimeout(() => {
      armed = true
    }, 250)
    const closeOnScroll = (event: Event) => {
      const container = scrollContainerRef?.current
      if (!armed || !container || event.target !== container) return
      close()
    }
    const closeOnResize = () => close()
    const closeOnRoute = () => close()
    document.addEventListener("pointerdown", closeOutside, true)
    document.addEventListener("scroll", closeOnScroll, true)
    window.addEventListener("resize", closeOnResize)
    window.addEventListener("hashchange", closeOnRoute)
    window.addEventListener("popstate", closeOnRoute)
    return () => {
      window.clearTimeout(armTimer)
      document.removeEventListener("pointerdown", closeOutside, true)
      document.removeEventListener("scroll", closeOnScroll, true)
      window.removeEventListener("resize", closeOnResize)
      window.removeEventListener("hashchange", closeOnRoute)
      window.removeEventListener("popstate", closeOnRoute)
    }
  }, [scrollContainerRef])

  const moveFocus = (delta: number) => {
    const items = menuItems(menuRef.current)
    if (items.length === 0) return
    const current = items.findIndex((item) => item === document.activeElement)
    const next =
      current < 0
        ? delta > 0
          ? 0
          : items.length - 1
        : (current + delta + items.length) % items.length
    items[next]?.focus()
  }

  const handleKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    switch (event.key) {
      case "Escape":
        event.preventDefault()
        event.stopPropagation()
        onClose(true)
        return
      case "ArrowDown":
        event.preventDefault()
        moveFocus(1)
        return
      case "ArrowUp":
        event.preventDefault()
        moveFocus(-1)
        return
      case "Home":
        event.preventDefault()
        menuItems(menuRef.current)[0]?.focus()
        return
      case "End": {
        event.preventDefault()
        const items = menuItems(menuRef.current)
        items[items.length - 1]?.focus()
        return
      }
      case "Tab":
        // Keep focus inside the open menu; Esc is the documented exit.
        event.preventDefault()
        moveFocus(event.shiftKey ? -1 : 1)
        return
      default:
        return
    }
  }

  // Copy awaits the clipboard write (and its legacy fallback) before the menu
  // closes and focus returns, so the fallback textarea cannot steal focus and
  // leave it on <body>.
  const run = async (action: NodeCellMenuAction, entry: NodeCellMenuEntry) => {
    await onAction(action, entry)
    onClose(true)
  }

  const itemClass =
    "flex min-h-8 w-full items-center gap-2 rounded-md px-2 py-1 text-left text-sm outline-hidden select-none hover:bg-accent focus:bg-accent focus:text-accent-foreground disabled:pointer-events-none disabled:opacity-40 max-sm:min-h-10"

  const renderEntry = (entry: NodeCellMenuEntry) => (
    <div key={entry.key} role="group" aria-label={t(entry.display)}>
      {entry.mappable ? (
        <button
          type="button"
          role="menuitem"
          data-cell-menu-item
          className={itemClass}
          disabled={!entry.filterable}
          onClick={() => void run("filter", entry)}
        >
          <Filter className="size-4 shrink-0" aria-hidden="true" />
          <span>
            {entry.unlockStatus
              ? t("Filter by unlock status")
              : t("Filter by this value")}
          </span>
          <span className="ml-auto max-w-32 truncate font-mono text-xs text-ink-2">
            {t(entry.display)}
          </span>
        </button>
      ) : null}
      {entry.mappable && !entry.unlockStatus ? (
        <button
          type="button"
          role="menuitem"
          data-cell-menu-item
          className={itemClass}
          disabled={!entry.excludable}
          onClick={() => void run("exclude", entry)}
        >
          <Ban className="size-4 shrink-0" aria-hidden="true" />
          <span>{t("Exclude this value")}</span>
          <span className="ml-auto max-w-32 truncate font-mono text-xs text-ink-2">
            {t(entry.display)}
          </span>
        </button>
      ) : null}
      <button
        type="button"
        role="menuitem"
        data-cell-menu-item
        className={itemClass}
        disabled={!entry.copyable}
        onClick={() => void run("copy", entry)}
      >
        <Copy className="size-4 shrink-0" aria-hidden="true" />
        <span>{t("Copy value")}</span>
        <span className="ml-auto max-w-32 truncate font-mono text-xs text-muted-foreground">
          {t(entry.copy)}
        </span>
      </button>
    </div>
  )

  return createPortal(
    <div
      ref={panelRef}
      className="fixed z-[100] w-72 rounded-lg border border-border bg-popover p-1 text-popover-foreground shadow-[var(--shadow-overlay)]"
      style={{ left: position.left, top: position.top }}
      onContextMenu={(event) => event.preventDefault()}
      data-node-cell-menu
    >      <div className="px-2 py-1 text-xs font-semibold text-muted-foreground">
        {t(model.label)}
      </div>
      <div
        ref={menuRef}
        role="menu"
        aria-label={t("Cell actions for {name}", { name: t(model.label) })}
        tabIndex={-1}
        className={cn("max-h-[60dvh] overflow-y-auto outline-none")}
        onKeyDown={handleKeyDown}
      >
        {model.entries.length === 0 ? (
          <button
            type="button"
            role="menuitem"
            className={itemClass}
            disabled
          >
            {t("No values")}
          </button>
        ) : (
          model.entries.map((entry, index) => (
            <Fragment key={entry.key}>
              {index > 0 ? (
                <div role="separator" className="-mx-1 my-1 h-px bg-border" />
              ) : null}
              {renderEntry(entry)}
            </Fragment>
          ))
        )}
      </div>
    </div>,
    document.getElementById("main-content") ?? document.body,
  )
}
