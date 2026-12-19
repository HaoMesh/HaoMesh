import { useEffect, useState } from "react"
import { Check, FolderPlus, Loader2, Pencil, Plus, Users, X } from "lucide-react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import {
  createManualNodeGroup,
  deleteManualNodeGroup,
  listManualNodeGroups,
  mutateManualNodeGroupMembers,
  updateManualNodeGroup,
  type NodeGroup,
} from "@/lib/api"
import { t } from "@/lib/i18n"

export function NodeGroupsDialog({
  open,
  nodeIds,
  onClose,
  onChanged,
  onFilter,
}: {
  open: boolean
  nodeIds: string[]
  onClose: () => void
  onChanged: () => void
  onFilter?: (groupId: string) => void
}) {
  const [groups, setGroups] = useState<NodeGroup[]>([])
  const [name, setName] = useState("")
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [editingId, setEditingId] = useState<string | null>(null)
  const [editName, setEditName] = useState("")
  const [editColor, setEditColor] = useState("")
  const [editSort, setEditSort] = useState("0")

  const refresh = async () => {
    setLoading(true)
    try {
      const result = await listManualNodeGroups()
      setGroups(result.groups)
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to load node groups"))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    if (!open) return
    const timer = window.setTimeout(() => void refresh(), 0)
    return () => window.clearTimeout(timer)
  }, [open])

  const createAndAdd = async () => {
    if (!name.trim() || busy) return
    setBusy(true)
    setError(null)
    try {
      const group = await createManualNodeGroup({ name: name.trim() })
      if (nodeIds.length > 0) {
        await mutateManualNodeGroupMembers(group.id, nodeIds, "add")
      }
      setName("")
      onChanged()
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to create node group"))
    } finally {
      setBusy(false)
    }
  }

  const addToGroup = async (group: NodeGroup) => {
    if (busy || nodeIds.length === 0) return
    setBusy(true)
    setError(null)
    try {
      await mutateManualNodeGroupMembers(group.id, nodeIds, "add")
      onChanged()
      await refresh()
      onClose()
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to update node group"))
    } finally {
      setBusy(false)
    }
  }

  const startEdit = (group: NodeGroup) => {
    setEditingId(group.id)
    setEditName(group.name)
    setEditColor(group.color ?? "")
    setEditSort(String(group.sortOrder ?? 0))
  }

  const saveEdit = async (group: NodeGroup) => {
    if (!editName.trim() || busy) return
    setBusy(true)
    setError(null)
    try {
      const parsed = Number(editSort)
      await updateManualNodeGroup(group.id, {
        name: editName.trim(),
        color: editColor.trim(),
        sortOrder: Number.isFinite(parsed) ? Math.trunc(parsed) : 0,
      })
      setEditingId(null)
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to update node group"))
    } finally {
      setBusy(false)
    }
  }

  const removeGroup = async (group: NodeGroup) => {
    if (busy) return
    setBusy(true)
    setError(null)
    try {
      await deleteManualNodeGroup(group.id)
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to delete node group"))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(value) => (!value ? onClose() : undefined)}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("Node groups")}</DialogTitle>
          <DialogDescription>
            {t("Manual groups organize nodes for browsing and bulk actions. They do not affect routing.")}
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4 py-1">
          <div className="flex gap-2">
            <Input
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder={t("New group name")}
              onKeyDown={(event) => {
                if (event.key === "Enter") {
                  event.preventDefault()
                  void createAndAdd()
                }
              }}
            />
            <Button onClick={() => void createAndAdd()} disabled={busy || !name.trim()}>
              {busy ? <Loader2 className="size-4 animate-spin" /> : <Plus className="size-4" />}
              {t("Create & add")}
            </Button>
          </div>
          <div className="max-h-72 space-y-2 overflow-y-auto">
            {loading ? (
              <p className="text-sm text-muted-foreground">{t("Loading…")}</p>
            ) : groups.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t("No groups yet.")}</p>
            ) : (
              groups.map((group) => (
                <div key={group.id} className="flex items-center gap-2 rounded-md border border-border p-2">
                  {editingId === group.id ? (
                    <>
                      <Input className="min-w-0 flex-1" value={editName} onChange={(event) => setEditName(event.target.value)} aria-label={t("Group name")} />
                      <Input className="w-24" value={editColor} onChange={(event) => setEditColor(event.target.value)} placeholder={t("Color")} aria-label={t("Color")} />
                      <Input className="w-20" type="number" value={editSort} onChange={(event) => setEditSort(event.target.value)} aria-label={t("Sort order")} />
                      <Button size="sm" variant="outline" onClick={() => void saveEdit(group)} disabled={busy || !editName.trim()} aria-label={t("Save")}>
                        <Check className="size-4" />
                      </Button>
                      <Button size="sm" variant="ghost" onClick={() => setEditingId(null)} disabled={busy} aria-label={t("Cancel")}>
                        <X className="size-4" />
                      </Button>
                    </>
                  ) : (
                    <>
                      <Users className="size-4" style={{ color: group.color || undefined }} />
                      <div className="min-w-0 flex-1">
                        <p className="truncate text-sm font-medium">{group.name}</p>
                        <p className="text-xs text-muted-foreground">
                          {t("{count} nodes", { count: group.nodeCount })}
                          {group.sortOrder ? ` · #${group.sortOrder}` : ""}
                        </p>
                        <p className="truncate font-mono text-[10px] text-muted-foreground/80">{group.id}</p>
                      </div>
                      <Button size="sm" variant="ghost" onClick={() => startEdit(group)} disabled={busy} aria-label={t("Edit")}>
                        <Pencil className="size-4" />
                      </Button>
                      <Button size="sm" variant="outline" onClick={() => void addToGroup(group)} disabled={busy || nodeIds.length === 0}>
                        <FolderPlus className="size-4" />
                        {t("Add selected ({count})", { count: nodeIds.length })}
                      </Button>
                      <Button size="sm" variant="outline" onClick={() => onFilter?.(group.id)} disabled={busy}>
                        {t("View members")}
                      </Button>
                      <Button size="sm" variant="ghost" onClick={() => void removeGroup(group)} disabled={busy}>
                        {t("Delete")}
                      </Button>
                    </>
                  )}
                </div>
              ))
            )}
          </div>
          {error ? <p role="alert" className="text-sm text-destructive">{error}</p> : null}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={busy}>
            {t("Close")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
