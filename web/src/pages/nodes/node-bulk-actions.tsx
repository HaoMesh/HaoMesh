import { FolderPlus, Power, Radar, SlidersHorizontal, Tag, Trash2 } from "lucide-react"

import { Button } from "@/components/ui/button"
import { t } from "@/lib/i18n"

export interface NodeBulkActionsProps {
  selectedCount: number
  busy: "enable" | "disable" | null
  onClear: () => void
  onEnable: () => void
  onDisable: () => void
  onAddToQueue: () => void
  onTag: () => void
  onGroup: () => void
  onBulkEdit: () => void
  onDelete: () => void
}

/** Selection action bar shown beside the list header once rows are checked. */
export function NodeBulkActions({
  selectedCount,
  busy,
  onClear,
  onEnable,
  onDisable,
  onAddToQueue,
  onTag,
  onGroup,
  onBulkEdit,
  onDelete,
}: NodeBulkActionsProps) {
  if (selectedCount <= 0) return null
  return (
    <>
      <span className="text-xs text-muted-foreground">
        {t("{count} selected", { count: selectedCount })}
      </span>
      <Button variant="ghost" size="sm" onClick={onClear}>
        {t("Clear")}
      </Button>
      <Button variant="outline" size="sm" onClick={onEnable} disabled={busy !== null} aria-busy={busy === "enable"}>
        <Power className="size-4" />
        {t("Enable selected")}
      </Button>
      <Button variant="outline" size="sm" onClick={onDisable} disabled={busy !== null} aria-busy={busy === "disable"}>
        <Power className="size-4" />
        {t("Disable selected")}
      </Button>
      <Button variant="outline" size="sm" onClick={onAddToQueue} disabled={busy !== null}>
        <Radar className="size-4" />
        {t("Add to inspection queue")}
      </Button>
      <Button size="sm" variant="outline" onClick={onGroup} disabled={busy !== null}>
        <FolderPlus className="size-4" />
        {t("Group selected")}
      </Button>
      <Button size="sm" variant="outline" onClick={onBulkEdit} disabled={busy !== null}>
        <SlidersHorizontal className="size-4" />
        {t("Bulk edit")}
      </Button>
      <Button size="sm" onClick={onTag}>
        <Tag className="size-4" />
        {t("Tag selected")}
      </Button>
      <Button size="sm" variant="destructive" onClick={onDelete} disabled={busy !== null}>
        <Trash2 className="size-4" />
        {t("Delete selected")}
      </Button>
    </>
  )
}
