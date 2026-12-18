import { useEffect, useState } from "react"
import { Loader2, Plus, ShieldCheck, Trash2 } from "lucide-react"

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
  addShareDevice,
  deleteShareDevice,
  listShareAccessLogs,
  listShareDevices,
  type Share,
  type ShareAccessLog,
  type ShareDevice,
} from "@/lib/api"
import { t } from "@/lib/i18n"

export function ShareDevicesDialog({
  share,
  onClose,
}: {
  share: Share | null
  onClose: () => void
}) {
  const [devices, setDevices] = useState<ShareDevice[]>([])
  const [recent, setRecent] = useState<ShareAccessLog[]>([])
  const [hash, setHash] = useState("")
  const [label, setLabel] = useState("")
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const refresh = async (shareId: string) => {
    setLoading(true)
    try {
      const [result, logs] = await Promise.all([
        listShareDevices(shareId),
        listShareAccessLogs(shareId, 200).catch(() => ({ accesses: [] as ShareAccessLog[] })),
      ])
      setDevices(result.devices ?? [])
      setRecent((logs.accesses ?? []).filter((item) => Boolean(item.remoteHash)))
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to load share devices"))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    if (!share) return
    const timer = window.setTimeout(() => {
      setHash("")
      setLabel("")
      setError(null)
      void refresh(share.id)
    }, 0)
    return () => window.clearTimeout(timer)
  }, [share])

  const add = async () => {
    if (!share || busy || !hash.trim()) return
    setBusy(true)
    setError(null)
    try {
      await addShareDevice(share.id, hash.trim(), label.trim())
      setHash("")
      setLabel("")
      await refresh(share.id)
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to add share device"))
    } finally {
      setBusy(false)
    }
  }

  const remove = async (device: ShareDevice) => {
    if (!share || busy) return
    setBusy(true)
    setError(null)
    try {
      await deleteShareDevice(share.id, device.deviceHash)
      await refresh(share.id)
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to remove share device"))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={Boolean(share)} onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("Device allowlist")}</DialogTitle>
          <DialogDescription>
            {t("When this list is non-empty, only matching device hashes may fetch the subscription.")}
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4 py-1">
          <div className="grid gap-2 sm:grid-cols-[1fr_auto]">
            <Input value={hash} onChange={(event) => setHash(event.target.value)} placeholder={t("Device hash (64 hex)")} />
            <Input value={label} onChange={(event) => setLabel(event.target.value)} placeholder={t("Label (optional)")} />
            <Button onClick={() => void add()} disabled={busy || !hash.trim()}>
              {busy ? <Loader2 className="size-4 animate-spin" /> : <Plus className="size-4" />}
              {t("Add device")}
            </Button>
          </div>
          <div className="max-h-72 space-y-2 overflow-y-auto">
            {loading ? (
              <p className="text-sm text-muted-foreground">{t("Loading…")}</p>
            ) : devices.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t("No device bindings; the share is unrestricted.")}</p>
            ) : (
              devices.map((device) => (
                <div key={device.deviceHash} className="flex items-center gap-2 rounded-md border border-border p-2">
                  <ShieldCheck className="size-4 shrink-0 text-muted-foreground" />
                  <div className="min-w-0 flex-1">
                    <p className="truncate font-mono text-xs">{device.deviceHash}</p>
                    <p className="truncate text-xs text-muted-foreground">
                      {device.label || t("Unlabeled device")} · {new Date(device.createdAt).toLocaleString()}
                    </p>
                  </div>
                  <Button size="sm" variant="ghost" onClick={() => void remove(device)} disabled={busy}>
                    <Trash2 className="size-4" />
                  </Button>
                </div>
              ))
            )}
          </div>
          {recent.length > 0 ? (
            <div className="space-y-1.5">
              <p className="text-xs font-medium text-foreground">{t("Recent devices from access logs")}</p>
              <div className="max-h-44 space-y-1 overflow-y-auto">
                {recent.slice(0, 12).map((log) => (
                  <div key={log.id} className="flex items-center gap-2 rounded border border-border/70 px-2 py-1 text-xs">
                    <span className="min-w-0 flex-1 truncate font-mono text-[11px]">{log.remoteHash}</span>
                    <span className="shrink-0 text-muted-foreground">{log.clientKind || "—"}</span>
                    <Button
                      size="xs"
                      variant="outline"
                      onClick={() => {
                        setHash(log.remoteHash ?? "")
                        setLabel(log.clientKind ?? "")
                      }}
                    >
                      {t("Use")}
                    </Button>
                  </div>
                ))}
              </div>
            </div>
          ) : null}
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