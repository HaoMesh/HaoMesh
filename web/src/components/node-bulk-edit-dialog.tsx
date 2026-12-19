import { useEffect, useState } from "react"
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { bulkMutateNodes, listSources, type Source, type TrustClass, type Visibility } from "@/lib/api"
import { t } from "@/lib/i18n"

export function NodeBulkEditDialog({
  open,
  nodeIds,
  onClose,
  onChanged,
}: {
  open: boolean
  nodeIds: string[]
  onClose: () => void
  onChanged: () => void
}) {
  const [visibility, setVisibility] = useState<string>("__keep")
  const [trustClass, setTrustClass] = useState<string>("__keep")
  const [country, setCountry] = useState("")
  const [dialerProxyNodeId, setDialerProxyNodeId] = useState("")
  const [tagsAdd, setTagsAdd] = useState("")
  const [tagsRemove, setTagsRemove] = useState("")
  const [sourceId, setSourceId] = useState("__keep")
  const [sources, setSources] = useState<Source[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!open) return
    let active = true
    void listSources()
      .then((result) => {
        if (active) setSources(result.sources ?? [])
      })
      .catch(() => {})
    return () => {
      active = false
    }
  }, [open])

  const submit = async () => {
    if (nodeIds.length === 0 || busy) return
    const payload: Parameters<typeof bulkMutateNodes>[0] = { nodeIds }
    if (visibility !== "__keep") payload.visibility = visibility as Visibility
    if (trustClass !== "__keep") payload.trustClass = trustClass as TrustClass
    if (country.trim() !== "") payload.country = country.trim()
    if (dialerProxyNodeId.trim() !== "") payload.dialerProxyNodeId = dialerProxyNodeId.trim()
    if (sourceId !== "" && sourceId !== "__keep") payload.sourceId = sourceId
    const addedTags = tagsAdd.split(/[\s,]+/).map((tag) => tag.trim()).filter(Boolean)
    const removedTags = tagsRemove.split(/[\s,]+/).map((tag) => tag.trim()).filter(Boolean)
    if (addedTags.length > 0) payload.tagsAdd = addedTags
    if (removedTags.length > 0) payload.tagsRemove = removedTags
    if (payload.visibility === undefined && payload.trustClass === undefined && payload.country === undefined && payload.dialerProxyNodeId === undefined && payload.sourceId === undefined && payload.tagsAdd === undefined && payload.tagsRemove === undefined) {
      setError(t("Pick at least one field to change."))
      return
    }
    setBusy(true)
    setError(null)
    try {
      await bulkMutateNodes(payload)
      setVisibility("__keep")
      setTrustClass("__keep")
      setCountry("")
      setDialerProxyNodeId("")
      setTagsAdd("")
      setTagsRemove("")
      setSourceId("__keep")
      onChanged()
      onClose()
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to update nodes"))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(value) => (!value ? onClose() : undefined)}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("Bulk edit {count} nodes", { count: nodeIds.length })}</DialogTitle>
          <DialogDescription>
            {t("Only filled fields are applied. Leave a field untouched to keep its current value.")}
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-3 py-1 sm:grid-cols-2">
          <Field label={t("Visibility")} htmlFor="bulk-visibility">
            <Select value={visibility} onValueChange={setVisibility}>
              <SelectTrigger id="bulk-visibility"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="__keep">{t("Keep unchanged")}</SelectItem>
                <SelectItem value="private">private</SelectItem>
                <SelectItem value="public">public</SelectItem>
              </SelectContent>
            </Select>
          </Field>
          <Field label={t("Trust class")} htmlFor="bulk-trust">
            <Select value={trustClass} onValueChange={setTrustClass}>
              <SelectTrigger id="bulk-trust"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="__keep">{t("Keep unchanged")}</SelectItem>
                <SelectItem value="T0">T0</SelectItem>
                <SelectItem value="T1">T1</SelectItem>
                <SelectItem value="T2">T2</SelectItem>
                <SelectItem value="T3">T3</SelectItem>
                <SelectItem value="T4">T4</SelectItem>
              </SelectContent>
            </Select>
          </Field>
          <Field label={t("Country (ISO code)")} htmlFor="bulk-country">
            <Input id="bulk-country" value={country} onChange={(event) => setCountry(event.target.value)} placeholder="JP" />
          </Field>
          <Field label={t("Upstream dialer node ID")} htmlFor="bulk-dialer">
            <Input id="bulk-dialer" value={dialerProxyNodeId} onChange={(event) => setDialerProxyNodeId(event.target.value)} />
          </Field>
          <Field label={t("Move to source")} htmlFor="bulk-source">
            <Select value={sourceId} onValueChange={setSourceId}>
              <SelectTrigger id="bulk-source"><SelectValue placeholder={t("Keep unchanged")} /></SelectTrigger>
              <SelectContent>
                <SelectItem value="__keep">{t("Keep unchanged")}</SelectItem>
                {sources.map((source) => (
                  <SelectItem key={source.id} value={source.id}>{source.name}</SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          <Field label={t("Add tags (namespace:value)")} htmlFor="bulk-tags-add">
            <Input id="bulk-tags-add" value={tagsAdd} onChange={(event) => setTagsAdd(event.target.value)} placeholder="region:hk, use:manual" />
          </Field>
          <Field label={t("Remove tags (namespace:value)")} htmlFor="bulk-tags-remove">
            <Input id="bulk-tags-remove" value={tagsRemove} onChange={(event) => setTagsRemove(event.target.value)} placeholder="use:old" />
          </Field>
        </div>
        {error ? <p role="alert" className="text-sm text-destructive">{error}</p> : null}
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={busy}>{t("Cancel")}</Button>
          <Button onClick={() => void submit()} disabled={busy} aria-busy={busy}>
            {busy ? <Loader2 className="size-4 animate-spin" /> : <Save className="size-4" />}
            {t("Apply")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}