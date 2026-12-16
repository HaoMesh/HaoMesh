import type { ReactNode } from "react"

import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { t } from "@/lib/i18n"

interface ShortcutRow {
  keys: string[]
  description: string
}

interface ShortcutGroup {
  title: string
  scope: string
  rows: ShortcutRow[]
}

function Kbd({ children }: { children: ReactNode }) {
  return (
    <kbd className="inline-flex h-5 min-w-5 items-center justify-center rounded-md border border-border bg-muted px-1.5 font-mono text-xs text-ink-2">
      {children}
    </kbd>
  )
}

function ShortcutTable({ group }: { group: ShortcutGroup }) {
  return (
    <section className="space-y-2">
      <h3 className="text-sm font-semibold">{group.title}</h3>
      <table className="w-full border-collapse text-left text-sm">
        <thead>
          <tr className="border-b border-border text-xs text-muted-foreground">
            <th scope="col" className="py-1.5 pr-3 font-normal">
              {t("Shortcut")}
            </th>
            <th scope="col" className="py-1.5 pr-3 font-normal">
              {t("Function")}
            </th>
            <th scope="col" className="py-1.5 font-normal">
              {t("Scope")}
            </th>
          </tr>
        </thead>
        <tbody>
          {group.rows.map((row) => (
            <tr
              key={`${row.keys.join("+")}-${row.description}`}
              className="border-b border-border last:border-0"
            >
              <td className="py-1.5 pr-3 align-top">
                <span className="flex flex-wrap items-center gap-1">
                  {row.keys.map((key) => (
                    <Kbd key={key}>{key}</Kbd>
                  ))}
                </span>
              </td>
              <td className="py-2 pr-3 align-top text-ink-2">
                {row.description}
              </td>
              <td className="py-2 align-top text-xs text-muted-foreground">
                {group.scope}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  )
}

export function ShortcutsHelp({
  open,
  onOpenChange,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const global = t("Global")
  const nodeList = t("Node list")
  const nodeDetails = t("Node details")
  const commandPalette = t("Command palette")
  const goTo = (page: string) => t("Go to {page}", { page })

  const groups: ShortcutGroup[] = [
    {
      title: global,
      scope: global,
      rows: [
        {
          keys: ["Ctrl / ⌘", "K"],
          description: t("Open the command palette"),
        },
        { keys: ["/"], description: t("Focus the node search") },
        { keys: ["?"], description: t("Show this help") },
        { keys: ["g", "v"], description: goTo(t("Dashboard")) },
        { keys: ["g", "s"], description: goTo(t("Sources")) },
        { keys: ["g", "n"], description: goTo(t("Node management")) },
        { keys: ["g", "c"], description: goTo(t("Multi-hop chains")) },
        { keys: ["g", "t"], description: goTo(t("Tag rules")) },
        { keys: ["g", "d"], description: goTo(t("Detection")) },
        { keys: ["g", "i"], description: goTo(t("Detection policies")) },
        { keys: ["g", "m"], description: goTo(t("Templates")) },
        { keys: ["g", "k"], description: goTo(t("Subscriptions")) },
        { keys: ["g", "l"], description: goTo(t("Proxy gateways")) },
        { keys: ["g", "r"], description: goTo(t("Routing rules")) },
        { keys: ["g", "h"], description: goTo(t("Host overrides")) },
        {
          keys: ["Esc"],
          description: t("Close the top overlay or mobile navigation"),
        },
      ],
    },
    {
      title: nodeList,
      scope: nodeList,
      rows: [
        { keys: ["Enter"], description: t("Open node details from the node name") },
        { keys: ["Space"], description: t("Toggle the focused row checkbox") },
        { keys: ["X"], description: t("Toggle the focused row checkbox") },
      ],
    },
    {
      title: nodeDetails,
      scope: nodeDetails,
      rows: [
        { keys: ["↑", "←", "K"], description: t("Previous node") },
        { keys: ["↓", "→", "J"], description: t("Next node") },
        { keys: ["Esc"], description: t("Close node details") },
      ],
    },
    {
      title: commandPalette,
      scope: commandPalette,
      rows: [
        { keys: ["↑", "↓"], description: t("Move highlight") },
        { keys: ["Enter"], description: t("Run selected item") },
        { keys: ["Esc"], description: t("Close the command palette") },
        {
          keys: ["Ctrl / ⌘", "K"],
          description: t("Toggle the command palette"),
        },
      ],
    },
  ]

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("Keyboard shortcuts")}</DialogTitle>
          <DialogDescription>
            {t("Shortcuts are ignored while typing in a field or while a dialog is open.")}
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-5">
          {groups.map((group) => (
            <ShortcutTable key={group.title} group={group} />
          ))}
        </div>
      </DialogContent>
    </Dialog>
  )
}
