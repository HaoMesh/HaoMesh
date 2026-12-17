import { useEffect, useId, useRef, useState, type FormEvent } from "react"
import { Loader2, Plus } from "lucide-react"

import { DetectionScopePicker } from "@/components/detection-scope-picker"
import { InspectionCheckPicker } from "@/components/inspection-check-picker"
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
  createInspectionJob,
  type CreateInspectionJobInput,
  type InspectionCheckId,
  type InspectionJob,
} from "@/lib/api"
import { ALL_INSPECTION_CHECK_IDS } from "@/lib/inspection-checks"
import { t } from "@/lib/i18n"
import {
  MAX_NAME_LENGTH,
  defaultBatchTime,
  inspectionErrorMessage,
} from "./inspection-helpers"

export function JobCreateDialog({
  open,
  nodeIds,
  initialScope = "",
  onOpenChange,
  onCreated,
}: {
  open: boolean
  nodeIds?: string[]
  initialScope?: string
  onOpenChange: (open: boolean) => void
  onCreated: (job: InspectionJob) => void
}) {
  const idBase = useId()
  const fixedNodes = Boolean(nodeIds && nodeIds.length > 0)
  const [name, setName] = useState("")
  const [scope, setScope] = useState("")
  const [checks, setChecks] = useState<InspectionCheckId[]>([
    ...ALL_INSPECTION_CHECK_IDS,
  ])
  const [concurrency, setConcurrency] = useState("")
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const returnFocusRef = useRef<HTMLElement | null>(null)

  useEffect(() => {
    if (!open) return
    returnFocusRef.current =
      document.activeElement instanceof HTMLElement
        ? document.activeElement
        : null
    const time = defaultBatchTime()
    let active = true
    queueMicrotask(() => {
      if (!active) return
      setName(
        fixedNodes
          ? t("Selected nodes inspection {time}", { time })
          : t("Inspection batch {time}", { time }),
      )
      setScope(initialScope)
      setChecks([...ALL_INSPECTION_CHECK_IDS])
      setConcurrency("")
      setSaving(false)
      setError(null)
    })
    return () => {
      active = false
    }
  }, [open, fixedNodes, initialScope])

  const nameValid =
    name.trim().length > 0 && name.trim().length <= MAX_NAME_LENGTH
  const scopeValid = fixedNodes || scope.trim().length > 0
  const checksValid = checks.length > 0
  const valid = nameValid && scopeValid && checksValid

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (!valid) return
    setSaving(true)
    setError(null)
    try {
      const input: CreateInspectionJobInput = {
        name: name.trim(),
        checks,
      }
      if (fixedNodes) input.nodeIds = nodeIds
      else input.scope = scope.trim()
      const parsedConcurrency = Number(concurrency)
      if (Number.isInteger(parsedConcurrency) && parsedConcurrency > 0) {
        input.concurrency = parsedConcurrency
      }
      const job = await createInspectionJob(input)
      onCreated(job)
      onOpenChange(false)
    } catch (err) {
      setError(inspectionErrorMessage(err, t("Failed to create batch")))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        onCloseAutoFocus={(event) => {
          const target = returnFocusRef.current
          if (!target?.isConnected) return
          event.preventDefault()
          target.focus()
        }}
      >
        <DialogHeader>
          <DialogTitle>
            {fixedNodes
              ? t("Queue selected nodes for inspection")
              : t("New inspection batch")}
          </DialogTitle>
          <DialogDescription>
            {fixedNodes
              ? t("Queued nodes: {count}", { count: nodeIds?.length ?? 0 })
              : t(
                  "The scope is expanded when the batch is created; flag:blocked nodes are excluded.",
                )}
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={(event) => void submit(event)} className="space-y-5">
          <Field label={t("Name")} htmlFor={`${idBase}-name`}>
            <Input
              id={`${idBase}-name`}
              value={name}
              maxLength={MAX_NAME_LENGTH}
              onChange={(event) => setName(event.target.value)}
              className="min-h-11"
              required
            />
          </Field>
          {!fixedNodes ? (
            <div className="space-y-3">
              <DetectionScopePicker
                value={scope}
                onChange={setScope}
                disabled={saving}
              />
              <div className="flex flex-wrap items-center gap-1.5">
                <span className="text-xs text-muted-foreground">
                  {t("Quick scopes:")}
                </span>
                {[
                  { label: t("All enabled"), expr: "enabled:true" },
                  {
                    label: t("Needs check (24h+)"),
                    expr: "enabled:true AND last_checked:>24h",
                  },
                  {
                    label: t("Probation"),
                    expr: "enabled:true AND tier:probation",
                  },
                  {
                    label: t("Core & Good"),
                    expr: "enabled:true AND (tier:core OR tier:good)",
                  },
                ].map((preset) => (
                  <Button
                    key={preset.expr}
                    type="button"
                    variant="outline"
                    size="xs"
                    onClick={() => setScope(preset.expr)}
                  >
                    {preset.label}
                  </Button>
                ))}
              </div>
            </div>
          ) : null}
          <InspectionCheckPicker
            value={checks}
            onChange={setChecks}
            disabled={saving}
            hint={t("Choose the checks this batch runs.")}
          />
          <Field
            label={t("Concurrency for this batch")}
            htmlFor={`${idBase}-concurrency`}
            hint={t("Leave blank to use the detection policy default.")}
          >
            <Input
              id={`${idBase}-concurrency`}
              type="number"
              min={1}
              max={32}
              placeholder={t("Policy default")}
              value={concurrency}
              onChange={(event) => setConcurrency(event.target.value)}
              className="min-h-11"
            />
          </Field>
          {!valid ? (
            <p className="text-xs text-ink-2">
              {t("A name, scope, and at least one check are required.")}
            </p>
          ) : null}
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
              disabled={saving}
            >
              {t("Cancel")}
            </Button>
            <Button type="submit" disabled={saving || !valid} aria-busy={saving}>
              {saving ? (
                <Loader2 className="size-4 animate-spin" />
              ) : (
                <Plus className="size-4" />
              )}
              {t("Create batch")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

