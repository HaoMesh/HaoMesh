import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { t } from "@/lib/i18n"

export interface NodeQueryHelpDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  onPickToken: (token: string) => void
}

/**
 * Query-language cheat sheet: grouped example tokens that append themselves to
 * the query bar when clicked.
 */
export function NodeQueryHelpDialog({
  open,
  onOpenChange,
  onPickToken,
}: NodeQueryHelpDialogProps) {
  return (
<Dialog open={open} onOpenChange={onOpenChange}>
  <DialogContent>
    <DialogHeader>
      <DialogTitle>{t("Query syntax reference")}</DialogTitle>
      <DialogDescription>
        {t("Click any token to append it to the query bar, or combine terms with AND, OR, NOT and parentheses.")}
      </DialogDescription>
    </DialogHeader>
    <div className="space-y-4 py-2 text-xs">
      {(
        [
          {
            title: "Attributes & health",
            tokens: [
              "probe:ok",
              "probe:failed",
              "probe:unknown",
              "tier:core",
              "trust:T1",
              "vis:public",
              "srccat:paid_subscription",
              "enabled:true",
              "country:jp",
              "proto:vless",
              "group:<group-uuid>",
            ],
          },
          {
            title: "Metrics & time ranges",
            tokens: [
              "latency:<=150",
              "throughput:>=1000000",
              "score:>=80",
              "unlock_count:>=2",
              "last_seen:>24h",
              "last_checked:<7d",
            ],
          },
          {
            title: "Expressions & wildcards",
            tokens: [
              "NOT vis:private",
              "proto:vless OR proto:trojan",
              "*hk*",
            ],
          },
        ] as const
      ).map((group) => (
        <div key={group.title} className="space-y-1.5">
          <p className="font-medium text-muted-foreground">{t(group.title)}</p>
          <div className="flex flex-wrap gap-1.5">
            {group.tokens.map((token) => (
              <button
                key={token}
                type="button"
                onClick={() => onPickToken(token)}
                className="rounded-md border border-border bg-muted/40 px-2 py-1 font-mono text-xs text-foreground transition-colors hover:border-primary/40 hover:bg-muted"
              >
                {token}
              </button>
            ))}
          </div>
        </div>
      ))}
    </div>
    <DialogFooter>
      <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
        {t("Close")}
      </Button>
    </DialogFooter>
  </DialogContent>
</Dialog>
  )
}
