import { Link2, Radar, Share2 } from "lucide-react"

import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { t } from "@/lib/i18n"

interface QuickActionItem {
  id: string
  title: string
  description: string
  href: string
  icon: typeof Link2
}

const QUICK_ACTIONS: QuickActionItem[] = [
  {
    id: "paid-sub",
    title: "Add paid airport subscription",
    description: "Sync nodes from a subscription URL into your mainstream catalog.",
    href: "#sources?stab=subscriptions&new=1",
    icon: Link2,
  },
  {
    id: "detect-nodes",
    title: "Run targeted node inspection",
    description: "Check nodes by group, airport, country or tag.",
    href: "#detection?dtab=tasks&new=1",
    icon: Radar,
  },
  {
    id: "new-share",
    title: "Create share subscription",
    description: "Publish one subscription link that works across Clash, sing-box, Surge, Loon, Quantumult X, Egern and V2Ray.",
    href: "#shares?new=1",
    icon: Share2,
  },
]

export function QuickActionDialog({
  open,
  onOpenChange,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("Quick actions")}</DialogTitle>
          <DialogDescription>
            {t("Jump straight into a common HaoMesh workflow from anywhere.")}
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-2.5 sm:grid-cols-2">
          {QUICK_ACTIONS.map((item) => {
            const Icon = item.icon
            return (
              <a
                key={item.id}
                href={item.href}
                onClick={() => onOpenChange(false)}
                className="flex flex-col gap-1.5 rounded-lg border border-hairline bg-sunken/50 p-3.5 text-left no-underline t-color hover:border-line-strong hover:bg-hover/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-focus/40"
              >
                <div className="flex items-center gap-2 text-sm font-medium text-foreground">
                  <Icon className="size-4 shrink-0 text-fg-secondary" aria-hidden="true" />
                  <span>{t(item.title)}</span>
                </div>
                <p className="text-xs leading-relaxed text-muted-foreground">
                  {t(item.description)}
                </p>
              </a>
            )
          })}
        </div>
      </DialogContent>
    </Dialog>
  )
}
