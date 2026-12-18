import { useId, useMemo, useState } from "react"
import { Loader2, Save } from "lucide-react"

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
import { updateNode, type ProxyNode, type UpdateNodeInput } from "@/lib/api"
import { t } from "@/lib/i18n"

const MAX_LENGTH = 128

function runeLength(value: string) {
  return Array.from(value).length
}

function parseALPN(value: string) {
  return value.split(",").map((item) => item.trim()).filter(Boolean)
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
  const [protocol, setProtocol] = useState(node?.protocol ?? "")
  const [server, setServer] = useState(node?.server ?? "")
  const [port, setPort] = useState(String(node?.port ?? ""))
  const [transportType, setTransportType] = useState(node?.transport?.type ?? "")
  const [transportPath, setTransportPath] = useState(node?.transport?.path ?? "")
  const [transportHost, setTransportHost] = useState(node?.transport?.host ?? "")
  const [transportServiceName, setTransportServiceName] = useState(node?.transport?.serviceName ?? "")
  const [securityType, setSecurityType] = useState(node?.security?.type ?? "")
  const [securitySNI, setSecuritySNI] = useState(node?.security?.sni ?? "")
  const [securityFingerprint, setSecurityFingerprint] = useState(node?.security?.fingerprint ?? "")
  const [securityPublicKey, setSecurityPublicKey] = useState(node?.security?.publicKey ?? "")
  const [securityShortID, setSecurityShortID] = useState(node?.security?.shortId ?? "")
  const [securityALPN, setSecurityALPN] = useState((node?.security?.alpn ?? []).join(", "))
  const [securityInsecure, setSecurityInsecure] = useState(Boolean(node?.security?.insecure))
  const [muxEnabled, setMuxEnabled] = useState(Boolean(node?.mux?.enabled))
  const [muxProtocol, setMuxProtocol] = useState(node?.mux?.protocol ?? "")
  const [muxMaxStreams, setMuxMaxStreams] = useState(String(node?.mux?.maxStreams ?? ""))
  const [method, setMethod] = useState("")
  const [uuid, setUUID] = useState("")
  const [username, setUsername] = useState("")
  const [password, setPassword] = useState("")
  const [flow, setFlow] = useState("")
  const [dialerProxyNodeId, setDialerProxyNodeId] = useState(node?.dialerProxyNodeId ?? "")
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const baseId = useId()

  const aliasLength = runeLength(alias)
  const noteLength = runeLength(note)
  const tooLong = aliasLength > MAX_LENGTH || noteLength > MAX_LENGTH
  const advancedChanged = useMemo(() => {
    if (!node) return false
    return protocol !== node.protocol || server !== node.server || String(node.port) !== port ||
      transportType !== (node.transport?.type ?? "") || transportPath !== (node.transport?.path ?? "") ||
      transportHost !== (node.transport?.host ?? "") || transportServiceName !== (node.transport?.serviceName ?? "") ||
      securityType !== (node.security?.type ?? "") || securitySNI !== (node.security?.sni ?? "") ||
      securityFingerprint !== (node.security?.fingerprint ?? "") || securityPublicKey !== (node.security?.publicKey ?? "") ||
      securityShortID !== (node.security?.shortId ?? "") || securityALPN !== (node.security?.alpn ?? []).join(", ") ||
      securityInsecure !== Boolean(node.security?.insecure) || muxEnabled !== Boolean(node.mux?.enabled) ||
      muxProtocol !== (node.mux?.protocol ?? "") || muxMaxStreams !== String(node.mux?.maxStreams ?? "") ||
      method.trim() !== "" || uuid.trim() !== "" || username.trim() !== "" || password !== "" || flow.trim() !== "" ||
      dialerProxyNodeId !== (node.dialerProxyNodeId ?? "")
  }, [node, protocol, server, port, transportType, transportPath, transportHost, transportServiceName,
    securityType, securitySNI, securityFingerprint, securityPublicKey, securityShortID, securityALPN,
    securityInsecure, muxEnabled, muxProtocol, muxMaxStreams, method, uuid, username, password, flow, dialerProxyNodeId])

  const handleSave = async () => {
    if (!node || saving || tooLong) return
    setSaving(true)
    setError(null)
    try {
      const input: UpdateNodeInput = { alias, note }
      if (protocol !== node.protocol) input.protocol = protocol
      if (server !== node.server) input.server = server
      const parsedPort = Number.parseInt(port, 10)
      if (Number.isFinite(parsedPort) && parsedPort !== node.port) input.port = parsedPort
      if (
        transportType !== (node.transport?.type ?? "") ||
        transportPath !== (node.transport?.path ?? "") ||
        transportHost !== (node.transport?.host ?? "") ||
        transportServiceName !== (node.transport?.serviceName ?? "")
      ) {
        input.transport = {
          type: transportType,
          path: transportPath,
          host: transportHost,
          serviceName: transportServiceName,
        }
      }
      if (
        securityType !== (node.security?.type ?? "") ||
        securitySNI !== (node.security?.sni ?? "") ||
        securityFingerprint !== (node.security?.fingerprint ?? "") ||
        securityPublicKey !== (node.security?.publicKey ?? "") ||
        securityShortID !== (node.security?.shortId ?? "") ||
        securityALPN !== (node.security?.alpn ?? []).join(", ") ||
        securityInsecure !== Boolean(node.security?.insecure)
      ) {
        input.security = {
          type: securityType,
          sni: securitySNI,
          fingerprint: securityFingerprint,
          publicKey: securityPublicKey,
          shortId: securityShortID,
          alpn: parseALPN(securityALPN),
          insecure: securityInsecure,
        }
      }
      if (
        muxEnabled !== Boolean(node.mux?.enabled) ||
        muxProtocol !== (node.mux?.protocol ?? "") ||
        muxMaxStreams !== String(node.mux?.maxStreams ?? "")
      ) {
        const parsedMax = Number.parseInt(muxMaxStreams, 10)
        input.mux = {
          enabled: muxEnabled,
          protocol: muxProtocol,
          maxStreams: Number.isFinite(parsedMax) ? parsedMax : 0,
        }
      }
      if (method.trim() !== "") input.method = method.trim()
      if (uuid.trim() !== "") input.uuid = uuid.trim()
      if (username.trim() !== "") input.username = username.trim()
      if (password !== "") input.password = password
      if (flow.trim() !== "") input.flow = flow.trim()
      if (dialerProxyNodeId !== (node.dialerProxyNodeId ?? "")) input.dialerProxyNodeId = dialerProxyNodeId.trim()
      const updated = await updateNode(node.id, input)
      onSaved(updated)
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Failed to update node"))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={Boolean(node)} onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent className="max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{t("Edit node")}</DialogTitle>
          <DialogDescription>
            {t("Display fields are metadata. Endpoint edits recompute identity and re-seal credentials; blank credentials keep the current values.")}
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4 py-1">
          <Field label={t("Alias")} htmlFor={`${baseId}-alias`} hint={t("Up to 128 characters. Leave blank to clear.")}>
            <Input id={`${baseId}-alias`} value={alias} onChange={(event) => setAlias(event.target.value)} autoComplete="off" />
          </Field>
          <Field label={t("Note")} htmlFor={`${baseId}-note`} hint={t("Shown in place of the node address in the node list.")}>
            <Input id={`${baseId}-note`} value={note} onChange={(event) => setNote(event.target.value)} autoComplete="off" />
          </Field>

          <details className="rounded-lg border border-border bg-muted/20 p-3" open={advancedChanged}>
            <summary className="cursor-pointer text-sm font-medium text-foreground">
              {t("Endpoint & protocol (advanced)")}
            </summary>
            <div className="mt-3 grid gap-3 sm:grid-cols-2">
              <Field label={t("Protocol")} htmlFor={`${baseId}-protocol`}>
                <Input id={`${baseId}-protocol`} value={protocol} onChange={(event) => setProtocol(event.target.value)} placeholder="vless / vmess / trojan / ss / hysteria2 / tuic / anytls" />
              </Field>
              <Field label={t("Port")} htmlFor={`${baseId}-port`}>
                <Input id={`${baseId}-port`} type="number" min={1} max={65535} value={port} onChange={(event) => setPort(event.target.value)} />
              </Field>
              <Field label={t("Server")} htmlFor={`${baseId}-server`}>
                <Input id={`${baseId}-server`} value={server} onChange={(event) => setServer(event.target.value)} />
              </Field>
              <Field label={t("Transport type")} htmlFor={`${baseId}-transport-type`}>
                <Input id={`${baseId}-transport-type`} value={transportType} onChange={(event) => setTransportType(event.target.value)} placeholder="tcp / ws / grpc / http / h2" />
              </Field>
              <Field label={t("Transport path")} htmlFor={`${baseId}-transport-path`}>
                <Input id={`${baseId}-transport-path`} value={transportPath} onChange={(event) => setTransportPath(event.target.value)} />
              </Field>
              <Field label={t("Transport host")} htmlFor={`${baseId}-transport-host`}>
                <Input id={`${baseId}-transport-host`} value={transportHost} onChange={(event) => setTransportHost(event.target.value)} />
              </Field>
              <Field label={t("gRPC service name")} htmlFor={`${baseId}-transport-service`}>
                <Input id={`${baseId}-transport-service`} value={transportServiceName} onChange={(event) => setTransportServiceName(event.target.value)} />
              </Field>
              <Field label={t("Security type")} htmlFor={`${baseId}-security-type`}>
                <Input id={`${baseId}-security-type`} value={securityType} onChange={(event) => setSecurityType(event.target.value)} placeholder="tls / reality / none" />
              </Field>
              <Field label={t("SNI")} htmlFor={`${baseId}-sni`}>
                <Input id={`${baseId}-sni`} value={securitySNI} onChange={(event) => setSecuritySNI(event.target.value)} />
              </Field>
              <Field label={t("Fingerprint")} htmlFor={`${baseId}-fingerprint`}>
                <Input id={`${baseId}-fingerprint`} value={securityFingerprint} onChange={(event) => setSecurityFingerprint(event.target.value)} placeholder="chrome / firefox / safari" />
              </Field>
              <Field label={t("REALITY public key")} htmlFor={`${baseId}-public-key`}>
                <Input id={`${baseId}-public-key`} value={securityPublicKey} onChange={(event) => setSecurityPublicKey(event.target.value)} />
              </Field>
              <Field label={t("REALITY short ID")} htmlFor={`${baseId}-short-id`}>
                <Input id={`${baseId}-short-id`} value={securityShortID} onChange={(event) => setSecurityShortID(event.target.value)} />
              </Field>
              <Field label={t("ALPN (comma separated)")} htmlFor={`${baseId}-alpn`}>
                <Input id={`${baseId}-alpn`} value={securityALPN} onChange={(event) => setSecurityALPN(event.target.value)} placeholder="h2, http/1.1" />
              </Field>
              <label className="flex items-center gap-2 pt-6 text-xs">
                <Checkbox checked={securityInsecure} onCheckedChange={(value) => setSecurityInsecure(Boolean(value))} />
                {t("Allow insecure TLS")}
              </label>
              <Field label={t("Mux protocol")} htmlFor={`${baseId}-mux-protocol`}>
                <Input id={`${baseId}-mux-protocol`} value={muxProtocol} onChange={(event) => setMuxProtocol(event.target.value)} placeholder="h2mux / smux / yamux" />
              </Field>
              <Field label={t("Mux max streams")} htmlFor={`${baseId}-mux-max`}>
                <Input id={`${baseId}-mux-max`} type="number" min={0} value={muxMaxStreams} onChange={(event) => setMuxMaxStreams(event.target.value)} />
              </Field>
              <label className="flex items-center gap-2 pt-6 text-xs">
                <Checkbox checked={muxEnabled} onCheckedChange={(value) => setMuxEnabled(Boolean(value))} />
                {t("Enable mux")}
              </label>
            </div>
            <div className="mt-3 grid gap-3 sm:grid-cols-2">
              <Field label={t("Method (SS cipher)")} htmlFor={`${baseId}-method`}>
                <Input id={`${baseId}-method`} value={method} onChange={(event) => setMethod(event.target.value)} placeholder={t("Leave blank to keep")} autoComplete="off" />
              </Field>
              <Field label={t("UUID")} htmlFor={`${baseId}-uuid`}>
                <Input id={`${baseId}-uuid`} value={uuid} onChange={(event) => setUUID(event.target.value)} placeholder={t("Leave blank to keep")} autoComplete="off" />
              </Field>
              <Field label={t("Username")} htmlFor={`${baseId}-username`}>
                <Input id={`${baseId}-username`} value={username} onChange={(event) => setUsername(event.target.value)} placeholder={t("Leave blank to keep")} autoComplete="off" />
              </Field>
              <Field label={t("Password")} htmlFor={`${baseId}-password`}>
                <Input id={`${baseId}-password`} type="password" value={password} onChange={(event) => setPassword(event.target.value)} placeholder={t("Leave blank to keep")} autoComplete="new-password" />
              </Field>
              <Field label={t("Flow")} htmlFor={`${baseId}-flow`}>
                <Input id={`${baseId}-flow`} value={flow} onChange={(event) => setFlow(event.target.value)} placeholder="xtls-rprx-vision" autoComplete="off" />
              </Field>
              <Field label={t("Upstream dialer node ID")} htmlFor={`${baseId}-dialer`}>
                <Input id={`${baseId}-dialer`} value={dialerProxyNodeId} onChange={(event) => setDialerProxyNodeId(event.target.value)} placeholder={t("Leave blank for none")} autoComplete="off" />
              </Field>
            </div>
          </details>

          {tooLong ? <p role="alert" className="text-sm text-destructive">{t("Alias and note must be at most 128 characters.")}</p> : null}
          {error ? <p role="alert" className="text-sm text-destructive">{error}</p> : null}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={saving}>{t("Cancel")}</Button>
          <Button onClick={() => void handleSave()} disabled={saving || tooLong} aria-busy={saving}>
            {saving ? <Loader2 className="size-4 animate-spin" /> : <Save className="size-4" />}
            {t("Save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
