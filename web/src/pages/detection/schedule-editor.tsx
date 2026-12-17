import { useId, useState, type FormEvent } from "react"
import { Check, Loader2, Plus, X } from "lucide-react"

import { DetectionScopePicker } from "@/components/detection-scope-picker"
import { InspectionCheckPicker } from "@/components/inspection-check-picker"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Field } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  createInspectionSchedule,
  updateInspectionSchedule,
  type CreateInspectionScheduleInput,
  type InspectionCheckId,
  type InspectionSchedule,
  type UpdateInspectionScheduleInput,
} from "@/lib/api"
import { ALL_INSPECTION_CHECK_IDS } from "@/lib/inspection-checks"
import { t } from "@/lib/i18n"
import {
  MAX_NAME_LENGTH,
  MIN_SCHEDULE_SECONDS,
  SCHEDULE_INTERVAL_PRESETS,
  SCHEDULE_INTERVAL_UNITS,
  describeInterval,
  inspectionErrorMessage,
  joinInterval,
  splitInterval,
  type ScheduleIntervalUnit,
} from "./inspection-helpers"

/**
 * Inline schedule editor. It lives inside the schedules section instead of a
 * modal so creating a schedule keeps the list (and its last-run columns) on
 * screen while the form is filled in.
 */
export function ScheduleEditor({
  schedule,
  initialScope = "",
  onCancel,
  onSaved,
}: {
  schedule: InspectionSchedule | null
  initialScope?: string
  onCancel: () => void
  onSaved: (schedule: InspectionSchedule, created: boolean) => void
}) {
  const idBase = useId()
  const editing = Boolean(schedule)
  const seedInterval = splitInterval(
    Math.max(
      MIN_SCHEDULE_SECONDS,
      schedule?.intervalSec ?? MIN_SCHEDULE_SECONDS,
    ),
  )
  const [name, setName] = useState(schedule?.name ?? "")
  // A fresh schedule targets enabled nodes so the form is valid from the first
  // keystroke instead of requiring the user to touch the scope picker.
  const [scope, setScope] = useState(
    schedule?.scopeExpression ?? (initialScope || "enabled:true"),
  )
  const [checks, setChecks] = useState<InspectionCheckId[]>(
    schedule ? [...schedule.checks] : [...ALL_INSPECTION_CHECK_IDS],
  )
  const [intervalAmount, setIntervalAmount] = useState(
    String(seedInterval.amount),
  )
  const [intervalUnit, setIntervalUnit] = useState<ScheduleIntervalUnit>(
    seedInterval.unit,
  )
  const [concurrency, setConcurrency] = useState(
    schedule?.concurrency && schedule.concurrency > 0
      ? String(schedule.concurrency)
      : "",
  )
  const [enabled, setEnabled] = useState(schedule?.enabled ?? true)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const intervalSec = joinInterval(Number(intervalAmount), intervalUnit)
  const intervalValid =
    Number.isInteger(Number(intervalAmount)) &&
    Number(intervalAmount) > 0 &&
    intervalSec >= MIN_SCHEDULE_SECONDS
  const valid =
    name.trim().length > 0 &&
    name.trim().length <= MAX_NAME_LENGTH &&
    scope.trim().length > 0 &&
    checks.length > 0 &&
    intervalValid

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (!valid) return
    setSaving(true)
    setError(null)
    try {
      const input: CreateInspectionScheduleInput = {
        name: name.trim(),
        scopeExpression: scope.trim(),
        checks,
        intervalSec,
        enabled,
      }
      const parsedConcurrency = Number(concurrency)
      if (Number.isInteger(parsedConcurrency) && parsedConcurrency > 0) {
        input.concurrency = parsedConcurrency
      }
      if (schedule) {
        const patch: UpdateInspectionScheduleInput = input
        const saved = await updateInspectionSchedule(schedule.id, patch)
        onSaved(saved, false)
      } else {
        const saved = await createInspectionSchedule(input)
        onSaved(saved, true)
      }
    } catch (err) {
      setError(inspectionErrorMessage(err, t("Failed to save schedule")))
    } finally {
      setSaving(false)
    }
  }

  return (
    <form
      onSubmit={(event) => void submit(event)}
      className="space-y-4 border-y border-border/70 bg-muted/15 px-3 py-4"
    >
      <div className="flex items-center justify-between gap-3">
        <h3 className="text-sm font-semibold text-foreground">
          {editing ? t("Edit inspection schedule") : t("New inspection schedule")}
        </h3>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={onCancel}
          disabled={saving}
        >
          <X className="size-4" />
          {t("Cancel")}
        </Button>
      </div>

      <div className="grid gap-3 sm:grid-cols-2">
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
        <Field
          label={t("Concurrency for this schedule")}
          htmlFor={`${idBase}-concurrency`}
          hint={t("Leave blank to use the default of 2.")}
        >
          <Input
            id={`${idBase}-concurrency`}
            type="number"
            min={1}
            max={32}
            placeholder="2"
            value={concurrency}
            onChange={(event) => setConcurrency(event.target.value)}
            className="min-h-11"
          />
        </Field>
      </div>

      <DetectionScopePicker value={scope} onChange={setScope} disabled={saving} />

      <InspectionCheckPicker
        value={checks}
        onChange={setChecks}
        disabled={saving}
        hint={t("Choose the checks each scheduled batch runs.")}
      />

      <fieldset className="space-y-2">
        <legend className="text-sm font-medium">{t("Run every")}</legend>
        <div className="flex flex-wrap gap-1.5">
          {SCHEDULE_INTERVAL_PRESETS.map((preset) => {
            const active = intervalSec === preset.seconds
            return (
              <Button
                key={preset.id}
                type="button"
                size="sm"
                variant={active ? "default" : "outline"}
                aria-pressed={active}
                disabled={saving}
                onClick={() => {
                  const split = splitInterval(preset.seconds)
                  setIntervalAmount(String(split.amount))
                  setIntervalUnit(split.unit)
                }}
              >
                {t(preset.label)}
              </Button>
            )
          })}
        </div>
        <div className="flex flex-wrap items-end gap-2 pt-1">
          <Field label={t("Custom")} htmlFor={`${idBase}-interval-amount`}>
            <Input
              id={`${idBase}-interval-amount`}
              type="number"
              min={1}
              step={1}
              value={intervalAmount}
              onChange={(event) => setIntervalAmount(event.target.value)}
              className="min-h-11 w-24"
              required
            />
          </Field>
          <Field label={t("Unit")} htmlFor={`${idBase}-interval-unit`}>
            <select
              id={`${idBase}-interval-unit`}
              value={intervalUnit}
              onChange={(event) =>
                setIntervalUnit(event.target.value as ScheduleIntervalUnit)
              }
              disabled={saving}
              className="min-h-11 rounded-md border border-border bg-background px-3 text-sm focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            >
              {SCHEDULE_INTERVAL_UNITS.map((unit) => (
                <option key={unit.id} value={unit.id}>
                  {t(unit.label)}
                </option>
              ))}
            </select>
          </Field>
          <label className="flex min-h-11 items-center gap-2 text-sm font-medium">
            <Checkbox
              checked={enabled}
              onCheckedChange={(checked) => setEnabled(checked === true)}
              disabled={saving}
            />
            {t("Enabled")}
          </label>
        </div>
        <p className="text-xs text-ink-2">
          {intervalValid
            ? describeInterval(intervalSec)
            : t("Minimum interval is 300 seconds (5 minutes).")}
        </p>
      </fieldset>

      {!valid ? (
        <p className="text-xs text-ink-2">
          {t(
            "Name, scope, at least one check, and a 300-second minimum interval are required.",
          )}
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      ) : null}

      <div className="flex justify-end gap-2">
        <Button
          type="button"
          variant="outline"
          onClick={onCancel}
          disabled={saving}
        >
          {t("Cancel")}
        </Button>
        <Button type="submit" disabled={saving || !valid} aria-busy={saving}>
          {saving ? (
            <Loader2 className="size-4 animate-spin" />
          ) : editing ? (
            <Check className="size-4" />
          ) : (
            <Plus className="size-4" />
          )}
          {editing ? t("Save changes") : t("Create schedule")}
        </Button>
      </div>
    </form>
  )
}
