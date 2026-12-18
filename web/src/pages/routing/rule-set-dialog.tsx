import { useState, type FormEvent } from "react"
import { Check, Loader2, Plus } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { useI18n } from "@/lib/i18n"
import { createRouteRuleSet, updateRouteRuleSet, type RouteRuleSet } from "@/lib/api"

export function RuleSetDialog({
  open,
  ruleSet,
  ruleSets,
  onOpenChange,
  onSaved,
}: {
  open: boolean
  ruleSet?: RouteRuleSet
  ruleSets: RouteRuleSet[]
  onOpenChange: (open: boolean) => void
  onSaved: () => void
}) {
  const { t } = useI18n()
  const isEdit = Boolean(ruleSet)
  const [name, setName] = useState(ruleSet?.name ?? "")
  const [description, setDescription] = useState(ruleSet?.description ?? "")
  const [isDefault, setIsDefault] = useState(ruleSet?.isDefault ?? false)
  const [copyFromId, setCopyFromId] = useState("")
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const trimmedName = name.trim()
  const canSubmit = trimmedName.length > 0

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (!canSubmit) return
    setSaving(true)
    setError(null)
    try {
      if (ruleSet) {
        await updateRouteRuleSet(ruleSet.id, {
          name: trimmedName,
          description: description.trim(),
          isDefault,
        })
      } else {
        await createRouteRuleSet({
          name: trimmedName,
          description: description.trim() || undefined,
          isDefault,
          copyFromId: copyFromId || undefined,
        })
      }
      onSaved()
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to save rule set"))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <form onSubmit={handleSubmit} className="space-y-4">
          <DialogHeader>
            <DialogTitle>{isEdit ? t("Rename rule set") : t("New rule set")}</DialogTitle>
            <DialogDescription>
              {isEdit
                ? t("Update the rule set name, description and default flag.")
                : t("Create a new routing rule set. Optionally clone rules from an existing set.")}
            </DialogDescription>
          </DialogHeader>
          <Field label={t("Name")}>
            <Input
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder={t("e.g. Streaming & AI")}
              autoFocus
            />
          </Field>
          <Field label={t("Description")}>
            <Input
              value={description}
              onChange={(event) => setDescription(event.target.value)}
              placeholder={t("Optional description")}
            />
          </Field>
          {!isEdit && ruleSets.length > 0 ? (
            <Field label={t("Clone rules from")}>
              <Select
                value={copyFromId || "none"}
                onValueChange={(value) => setCopyFromId(value === "none" ? "" : value)}
              >
                <SelectTrigger>
                  <SelectValue placeholder={t("Start empty")} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="none">{t("Start empty")}</SelectItem>
                  {ruleSets.map((set) => (
                    <SelectItem key={set.id} value={set.id}>
                      {set.name} · {set.ruleCount}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
          ) : null}
          <label className="flex items-center gap-2 text-sm font-medium">
            <Checkbox
              checked={isDefault}
              onCheckedChange={(checked) => setIsDefault(checked === true)}
            />
            {t("Make this the default rule set")}
          </label>
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t("Cancel")}
            </Button>
            <Button type="submit" disabled={saving || !canSubmit} aria-busy={saving}>
              {saving ? (
                <Loader2 className="size-4 animate-spin" />
              ) : isEdit ? (
                <Check className="size-4" />
              ) : (
                <Plus className="size-4" />
              )}
              {isEdit ? t("Save changes") : t("Create rule set")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
