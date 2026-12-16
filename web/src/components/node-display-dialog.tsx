import { useId, useState } from "react"
import { Loader2, Save } from "lucide-react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Field } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { updateNode, type ProxyNode } from "@/lib/api"
import { t } from "@/lib/i18n"

const MAX_LENGTH = 128

function runeLength(value: string) {
  return Array.from(value).length
}

export function NodeDisplayEditDialog({
  node,
  onClose,
  onSaved,
}: {
  node: ProxyNode | null
  onClose: () => void
  onSaved: (node: ProxyNode) => void
}) {
  const [alias, setAlias] = useState(node?.alias ?? "")
  const [note, setNote] = useState(node?.note ?? "")
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const baseId = useId()
  const aliasId = `${baseId}-alias`
  const noteId = `${baseId}-note`

  const aliasLength = runeLength(alias)
  const noteLength = runeLength(note)
  const tooLong = aliasLength > MAX_LENGTH || noteLength > MAX_LENGTH

  const handleSave = async () => {
    if (!node || saving || tooLong) return
    setSaving(true)
    setError(null)
    try {
      // Empty strings are intentional: the backend clears alias/note to NULL.
      const updated = await updateNode(node.id, { alias, note })
      onSaved(updated)
    } catch (err) {
      setError(
        err instanceof Error ? err.message : t("Failed to update display info"),
      )
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={Boolean(node)} onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("Edit display info")}</DialogTitle>
          <DialogDescription>
            {t("Alias and note are display metadata only; they never change the node's identity or routing.")}
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4 py-1">
          <Field
            label={t("Alias")}
            htmlFor={aliasId}
            hint={t("Up to 128 characters. Leave blank to clear.")}
          >
            <Input
              id={aliasId}
              value={alias}
              onChange={(event) => setAlias(event.target.value)}
              autoFocus
              autoComplete="off"
              aria-invalid={aliasLength > MAX_LENGTH}
            />
            <p className="mt-1 text-right text-xs text-muted-foreground tabular-nums">
              {aliasLength}/{MAX_LENGTH}
            </p>
          </Field>
          <Field
            label={t("Note")}
            htmlFor={noteId}
            hint={t("Shown in place of the node address in the node list.")}
          >
            <Input
              id={noteId}
              value={note}
              onChange={(event) => setNote(event.target.value)}
              autoComplete="off"
              aria-invalid={noteLength > MAX_LENGTH}
            />
            <p className="mt-1 text-right text-xs text-muted-foreground tabular-nums">
              {noteLength}/{MAX_LENGTH}
            </p>
          </Field>
          {tooLong ? (
            <p role="alert" className="text-sm text-destructive">
              {t("Alias and note must be at most 128 characters.")}
            </p>
          ) : null}
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={saving}>
            {t("Cancel")}
          </Button>
          <Button onClick={() => void handleSave()} disabled={saving || tooLong} aria-busy={saving}>
            {saving ? <Loader2 className="size-4 animate-spin" /> : <Save className="size-4" />}
            {t("Save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
