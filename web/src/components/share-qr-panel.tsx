import { useMemo, useState } from "react"
import { ExternalLink, QrCode } from "lucide-react"
import { encode } from "uqr"

import { Button } from "@/components/ui/button"
import { useI18n } from "@/lib/i18n"
import { cn } from "@/lib/utils"

type ClientQrMode = "url" | "shadowrocket" | "clash" | "singbox"

function toBase64Utf8(value: string): string {
  const bytes = new TextEncoder().encode(value)
  let binary = ""
  for (const b of bytes) binary += String.fromCharCode(b)
  return window.btoa(binary)
}

function QrSvg({ value, label }: { value: string; label: string }) {
  const { size, pathD } = useMemo(() => {
    const result = encode(value, { ecc: "M", border: 2 })
    const parts: string[] = []
    for (let y = 0; y < result.size; y++) {
      for (let x = 0; x < result.size; x++) {
        if (result.data[y]?.[x]) {
          parts.push(`M${x},${y}h1v1h-1z`)
        }
      }
    }
    return { size: result.size, pathD: parts.join("") }
  }, [value])

  return (
    <div className="inline-flex rounded-xl border border-border bg-white p-2.5 shadow-none">
      <svg
        viewBox={`0 0 ${size} ${size}`}
        className="size-36 sm:size-40"
        shapeRendering="crispEdges"
        role="img"
        aria-label={label}
      >
        <rect width={size} height={size} fill="#ffffff" />
        <path d={pathD} fill="#0f172a" />
      </svg>
    </div>
  )
}

export function ShareQrPanel({
  shareName,
  fullUrl,
}: {
  shareName: string
  fullUrl: string
}) {
  const { t } = useI18n()
  const [mode, setMode] = useState<ClientQrMode>("url")
  const [expanded, setExpanded] = useState(true)

  const encodedUrl = encodeURIComponent(fullUrl)
  const encodedName = encodeURIComponent(shareName)

  const clashLink = `clash://install-config?url=${encodedUrl}&name=${encodedName}`
  const singboxLink = `sing-box://import-remote-profile?url=${encodedUrl}#${encodedName}`
  const shadowrocketQr = useMemo(
    () => `sub://${toBase64Utf8(fullUrl)}?remarks=${encodedName}`,
    [encodedName, fullUrl],
  )

  const qrValue =
    mode === "shadowrocket"
      ? shadowrocketQr
      : mode === "clash"
        ? clashLink
        : mode === "singbox"
          ? singboxLink
          : fullUrl

  return (
    <div className="space-y-3 rounded-xl border border-border bg-muted/25 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="text-xs font-medium text-muted-foreground">
            {t("One-click client import:")}
          </span>
          <Button variant="outline" size="xs" asChild>
            <a href={clashLink}>
              <ExternalLink className="size-3" aria-hidden="true" />
              {t("Clash / Mihomo")}
            </a>
          </Button>
          <Button variant="outline" size="xs" asChild>
            <a href={singboxLink}>
              <ExternalLink className="size-3" aria-hidden="true" />
              {t("sing-box")}
            </a>
          </Button>
          <Button variant="outline" size="xs" asChild>
            <a href={shadowrocketQr}>
              <ExternalLink className="size-3" aria-hidden="true" />
              {t("Shadowrocket")}
            </a>
          </Button>
        </div>
        <Button
          type="button"
          variant="ghost"
          size="xs"
          onClick={() => setExpanded((open) => !open)}
          aria-expanded={expanded}
        >
          <QrCode className="size-3.5" aria-hidden="true" />
          {expanded ? t("Hide QR") : t("Show QR")}
        </Button>
      </div>

      {expanded ? (
        <div className="flex flex-col items-center gap-3 border-t border-border/70 pt-3 sm:flex-row sm:items-start">
          <QrSvg
            value={qrValue}
            label={t("Subscription QR code for {name}", { name: shareName })}
          />
          <div className="min-w-0 flex-1 space-y-2 text-center sm:text-left">
            <p className="text-xs font-medium text-foreground">
              {t("Scan with mobile client (generated locally)")}
            </p>
            <p className="text-[11px] leading-relaxed text-muted-foreground">
              {t("Rendered in your browser with zero external requests so the subscription token never leaves this page.")}
            </p>
            <div
              role="group"
              aria-label={t("QR code target format")}
              className="flex flex-wrap justify-center gap-1 sm:justify-start"
            >
              {(
                [
                  { id: "url", label: "Standard URL" },
                  { id: "shadowrocket", label: "Shadowrocket" },
                  { id: "clash", label: "Clash / Mihomo" },
                  { id: "singbox", label: "sing-box" },
                ] as const
              ).map((opt) => (
                <button
                  key={opt.id}
                  type="button"
                  onClick={() => setMode(opt.id)}
                  aria-pressed={mode === opt.id}
                  className={cn(
                    "rounded-full border px-2.5 py-0.5 text-[11px] transition-colors",
                    mode === opt.id
                      ? "border-primary/40 bg-primary/10 font-medium text-primary"
                      : "border-border bg-card text-muted-foreground hover:text-foreground",
                  )}
                >
                  {t(opt.label)}
                </button>
              ))}
            </div>
          </div>
        </div>
      ) : null}
    </div>
  )
}
