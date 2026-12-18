import { Loader2, Save } from "lucide-react"

import { Button } from "@/components/ui/button"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { t } from "@/lib/i18n"
import type { DeliveryTemplate } from "@/lib/api"

export interface RoutingGroupsToolbarProps {
  templates: ReadonlyArray<DeliveryTemplate>
  selectedTemplateId: string
  onSelectTemplate: (id: string) => void
  dirty: boolean
  saving: boolean
  canSave: boolean
  onDiscard: () => void
  onSave: () => void
}

/** Template picker + save/discard bar above the target-group studio. */
export function RoutingGroupsToolbar({
  templates,
  selectedTemplateId,
  onSelectTemplate,
  dirty,
  saving,
  canSave,
  onDiscard,
  onSave,
}: RoutingGroupsToolbarProps) {
  return (
<div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-card px-3.5 py-3">
  <div className="space-y-0.5">
    <p className="text-xs font-medium text-foreground">
      {t("Configure which nodes belong to each routing target group (such as Grok / xAI, Claude, or ChatGPT / OpenAI)")}
    </p>
    <p className="text-[11px] text-muted-foreground">
      {t("You can bind detection tags (like #cap:grok or #cap:claude), pick individual nodes manually, or filter by region/regex. Rules in the Rules tab route domains into these groups.")}
    </p>
  </div>
  <div className="flex flex-wrap items-center gap-2">
    {templates.length > 1 ? (
      <Select
        value={selectedTemplateId}
        onValueChange={onSelectTemplate}
      >
        <SelectTrigger className="h-8 w-44 text-xs" aria-label={t("Target template")}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {templates.map((tpl) => (
            <SelectItem key={tpl.id || "builtin"} value={tpl.id || "builtin"}>
              {tpl.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    ) : null}
    {dirty ? (
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={onDiscard}
        disabled={saving}
      >
        {t("Discard")}
      </Button>
    ) : null}
    <Button
      type="button"
      size="sm"
      onClick={onSave}
      disabled={!canSave}
      aria-busy={saving}
    >
      {saving ? <Loader2 className="size-4 animate-spin" /> : <Save className="size-4" />}
      {t("Save target groups")}
    </Button>
  </div>
</div>
  )
}
