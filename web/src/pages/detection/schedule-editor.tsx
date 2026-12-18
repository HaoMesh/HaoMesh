import { useId, useState, type FormEvent } from "react"
import { Check, Loader2, Plus } from "lucide-react"

import { DetectionScopePicker } from "@/components/detection-scope-picker"
import { InspectionCheckPicker } from "@/components/inspection-check-picker"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Field } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import {
  createInspectionSchedule,
  updateInspectionSchedule,
  type CreateInspectionScheduleInput,
  type InspectionCheckId,
  type InspectionSchedule,
  type UpdateInspectionScheduleInput,
} from "@/lib/api"
import { t } from "@/lib/i18n"
import {
  MAX_NAME_LENGTH,
  MIN_SCHEDULE_SECONDS,
  SCHEDULE_INTERVAL_PRESETS,
  describeInterval,
  inspectionErrorMessage,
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
  const [name, setName] = useState(schedule?.name ?? "")
  // A fresh schedule targets enabled nodes so the form is valid from the first
  // keystroke instead of requiring the user to touch the scope picker.
  const [scope, setScope] = useState(
    schedule?.scopeExpression ?? (initialScope || "enabled:true"),
  )
  const [checks, setChecks] = useState<InspectionCheckId[]>(
    schedule ? [...schedule.checks] : [],
  )
  // The interval is either one of the presets or a custom hour count. A stored
  // value that matches no preset reopens as the custom branch.
  const storedSeconds = schedule?.intervalSec ?? 0
  const storedPreset = SCHEDULE_INTERVAL_PRESETS.find(
    (preset) => preset.seconds === storedSeconds,
  )
  const [intervalMode, setIntervalMode] = useState<"preset" | "custom">(
    storedPreset || !schedule ? "preset" : "custom",
  )
  const [presetSeconds, setPresetSeconds] = useState(
    String(storedPreset?.seconds ?? SCHEDULE_INTERVAL_PRESETS[0].seconds),
  )
  const [customHours, setCustomHours] = useState(
    storedPreset || !schedule ? "" : String(Math.round(storedSeconds / 3600)),
  )
  const [concurrency, setConcurrency] = useState(
    schedule?.concurrency && schedule.concurrency > 0
      ? String(schedule.concurrency)
      : "",
  )
  // Rolling sweep: blank keeps the server default (2000).
  const [waveSize, setWaveSize] = useState(
    schedule?.waveSize && schedule.waveSize > 0
      ? String(schedule.waveSize)
      : "",
  )
  const [enabled, setEnabled] = useState(schedule?.enabled ?? true)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const intervalSec =
    intervalMode === "preset"
      ? Number(presetSeconds)
      : Math.round(Number(customHours) * 3600)
  const intervalValid =
    intervalMode === "preset"
      ? Number(presetSeconds) > 0
      : Number.isFinite(Number(customHours)) &&
        Number(customHours) > 0 &&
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
      const parsedWave = Number(waveSize)
      if (waveSize.trim() !== "" && Number.isInteger(parsedWave) && parsedWave >= 100 && parsedWave <= 5000) {
        input.waveSize = parsedWave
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
      className="space-y-4 rounded-lg border border-line-strong bg-inset p-4 shadow-[var(--shadow-sm)]"
    >
      <h3 className="text-sm font-semibold text-fg">
        {editing ? t("Edit inspection schedule") : t("New inspection schedule")}
      </h3>

      <div className="grid gap-3 sm:grid-cols-2">
        <Field label={t("Name")} htmlFor={`${idBase}-name`}>
          <Input
            id={`${idBase}-name`}
            value={name}
            maxLength={MAX_NAME_LENGTH}
            onChange={(event) => setName(event.target.value)}
            className="h-9"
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
            className="h-9"
          />
        </Field>
      </div>

      <Field
        label={t("Nodes per wave")}
        htmlFor={`${idBase}-wave-size`}
        hint={t("Rolling sweep: each wave covers at most this many nodes (100-5000). Leave blank for 2000; large pools finish a full pass in several waves instead of one huge batch.")}
      >
        <Input
          id={`${idBase}-wave-size`}
          type="number"
          min={100}
          max={5000}
          step={100}
          placeholder="2000"
          value={waveSize}
          onChange={(event) => setWaveSize(event.target.value)}
          className="h-9"
        />
      </Field>

      <DetectionScopePicker
        value={scope}
        onChange={setScope}
        disabled={saving}
        flat
      />

      <InspectionCheckPicker
        value={checks}
        onChange={setChecks}
        disabled={saving}
        hint={t("Choose the checks each scheduled batch runs.")}
      />

      <fieldset className="space-y-2">
        <legend className="text-sm font-medium">{t("Run every")}</legend>
        <div className="flex flex-wrap items-center gap-2">
          <Select
            value={intervalMode === "preset" ? presetSeconds : "custom"}
            onValueChange={(next) => {
              if (next === "custom") {
                setIntervalMode("custom")
                return
              }
              setIntervalMode("preset")
              setPresetSeconds(next)
            }}
            disabled={saving}
          >
            <SelectTrigger
              id={`${idBase}-interval`}
              aria-label={t("Run every")}
              className="h-9 w-48"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {SCHEDULE_INTERVAL_PRESETS.map((preset) => (
                <SelectItem key={preset.seconds} value={String(preset.seconds)}>
                  {t(preset.label)}
                </SelectItem>
              ))}
              <SelectItem value="custom">{t("Custom (hours)")}</SelectItem>
            </SelectContent>
          </Select>
          {intervalMode === "custom" ? (
            <div className="flex items-center gap-2">
              <Input
                id={`${idBase}-custom-hours`}
                aria-label={t("Custom interval in hours")}
                type="number"
                min={1}
                step={1}
                inputMode="numeric"
                placeholder="24"
                value={customHours}
                onChange={(event) => setCustomHours(event.target.value)}
                className="h-9 w-24"
                required
              />
              <span className="text-sm text-fg-secondary">{t("Hours")}</span>
            </div>
          ) : null}
        </div>
        <p className="text-xs text-fg-secondary">
          {intervalValid
            ? describeInterval(intervalSec)
            : t("Enter a whole number of hours.")}
        </p>
      </fieldset>

      {!valid ? (
        <p className="text-xs text-fg-secondary">
          {t(
            "Name, scope, at least one check, and an interval are required.",
          )}
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      ) : null}

      <div className="flex flex-wrap items-center justify-end gap-3">
        <label className="mr-auto flex items-center gap-2 text-sm font-medium">
          <Checkbox
            checked={enabled}
            onCheckedChange={(checked) => setEnabled(checked === true)}
            disabled={saving}
          />
          {t("Enabled")}
        </label>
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
