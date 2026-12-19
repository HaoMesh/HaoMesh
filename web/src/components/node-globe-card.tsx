import { useEffect, useMemo, useRef, useState } from "react"
import { RotateCcw } from "lucide-react"

import { WorldFlightMap } from "@/components/world-flight-map"
import { COUNTRY_COORDS } from "@/lib/geo-regions"
import { useI18n } from "@/lib/i18n"
import { createGlobe, GLOBE_PALETTES, type GlobeController, type GlobeNode } from "@/lib/globe/renderer"
import { countryLabel } from "@/lib/node-format"
import { worldCountryName } from "@/lib/world-country-meta"
import type { NodeFacetValue } from "@/lib/api"

const HUB_CODE = "CN"

interface GlobeEntry extends GlobeNode {
  label: string
  lon: number
  lat: number
}

function buildGlobeEntries(countries: NodeFacetValue[]): {
  entries: GlobeEntry[]
  totalMapped: number
  countriesCovered: number
  hubCount: number
} {
  const merged = new Map<string, number>()
  for (const item of countries) {
    const code = (item.value ?? "").trim().toUpperCase()
    if (!code || !COUNTRY_COORDS[code] || !(item.count > 0)) continue
    merged.set(code, (merged.get(code) ?? 0) + item.count)
  }
  const hubGeo = COUNTRY_COORDS[HUB_CODE]
  if (hubGeo && !merged.has(HUB_CODE)) merged.set(HUB_CODE, 0)
  const pairs = [...merged.entries()].sort(
    (a, b) => (b[0] === HUB_CODE ? 1 : 0) - (a[0] === HUB_CODE ? 1 : 0) || b[1] - a[1] || a[0].localeCompare(b[0]),
  )
  const entries: GlobeEntry[] = pairs.map(([code, count]) => {
    const geo = COUNTRY_COORDS[code]
    return {
      code,
      count,
      lon: geo.lng,
      lat: geo.lat,
      hub: code === HUB_CODE,
      label: countryLabel(code),
    }
  })
  return {
    entries,
    totalMapped: pairs.filter(([code]) => code !== HUB_CODE || (merged.get(code) ?? 0) > 0).reduce((sum, [, count]) => sum + count, 0),
    countriesCovered: pairs.filter(([code, count]) => count > 0 || code === HUB_CODE).length,
    hubCount: merged.get(HUB_CODE) ?? 0,
  }
}

/**
 * Dashboard 3D globe: WebGL2 sphere with 50m country polygons, stronger
 * border distance field, GPU arcs flying into the China hub, ray-picked
 * country hover (amber highlight) and a pointer-following tooltip.
 * Falls back to the self-built 2D SVG world map when WebGL2 is unavailable.
 */
export function NodeGlobeCard({
  countries,
  totalNodes,
  large = false,
}: {
  countries: NodeFacetValue[]
  totalNodes?: number
  /** Taller viewport for the dedicated node map page. */
  large?: boolean
}) {
  const { t, lang } = useI18n()
  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  const wrapRef = useRef<HTMLDivElement | null>(null)
  const controllerRef = useRef<GlobeController | null>(null)
  const [ready, setReady] = useState(false)
  const [failed, setFailed] = useState(false)
  const [hover, setHover] = useState<{ code: string; x?: number; y?: number; width?: number } | null>(null)

  const network = useMemo(() => buildGlobeEntries(countries), [countries])
  const countByCode = useMemo(() => new Map(network.entries.map((entry) => [entry.code, entry.count])), [network.entries])
  const located = network.totalMapped
  const unlocated = Math.max(0, (totalNodes ?? located) - located)
  const topCountries = network.entries.filter((entry) => !entry.hub && entry.count > 0).slice(0, 6)

  useEffect(() => {
    const canvas = canvasRef.current
    if (!canvas) return
    let controller: GlobeController
    try {
      controller = createGlobe(canvas)
    } catch {
      queueMicrotask(() => setFailed(true))
      return
    }
    controllerRef.current = controller
    const applyTheme = () => {
      const dark = document.documentElement.classList.contains("dark")
      controller.setPalette(dark ? GLOBE_PALETTES.dark : GLOBE_PALETTES.light)
    }
    applyTheme()
    controller.resize()
    const themeObserver = new MutationObserver(applyTheme)
    themeObserver.observe(document.documentElement, { attributes: true, attributeFilter: ["class", "data-theme"] })
    queueMicrotask(() => setReady(true))
    const onResize = () => controller.resize()
    window.addEventListener("resize", onResize)
    return () => {
      themeObserver.disconnect()
      window.removeEventListener("resize", onResize)
      controller.dispose()
      controllerRef.current = null
    }
  }, [])

  // Canvas CSS size may settle after fonts/layout; resize once shortly after.
  useEffect(() => {
    if (!ready) return
    const timer = window.setTimeout(() => {
      controllerRef.current?.resize()
    }, 120)
    return () => window.clearTimeout(timer)
  }, [ready])

  useEffect(() => {
    if (!ready) return
    controllerRef.current?.setNodes(network.entries)
    controllerRef.current?.resize()
  }, [network.entries, ready])

  const applyHover = (code: string | null, x?: number, y?: number) => {
    controllerRef.current?.setHover(code)
    if (!code) {
      setHover(null)
      return
    }
    const width = wrapRef.current?.clientWidth ?? 640
    setHover((current) =>
      current && current.code === code && current.x === x && current.y === y ? current : { code, x, y, width },
    )
  }

  const handlePointerMove = (event: React.PointerEvent<HTMLCanvasElement>) => {
    if (event.buttons !== 0) {
      if (hover) applyHover(null)
      return
    }
    const controller = controllerRef.current
    if (!controller) return
    const hit = controller.pick(event.clientX, event.clientY)
    if (!hit) {
      if (hover) applyHover(null)
      return
    }
    applyHover(hit.code, hit.x, hit.y)
  }

  if (failed) {
    return <WorldFlightMap countries={countries} totalNodes={totalNodes} />
  }

  const hoverName = hover ? worldCountryName(hover.code, lang) : ""
  const hoverCount = hover ? (countByCode.get(hover.code) ?? 0) : 0
  const showTooltip = hover && hover.x !== undefined && hover.y !== undefined

  return (
    <div
      ref={wrapRef}
      className="relative overflow-hidden rounded-xl border border-border/70 bg-surface text-foreground shadow-sm"
    >
      <div
        className="pointer-events-none absolute inset-0"
        style={{
          background:
            "radial-gradient(62% 78% at 58% 45%, color-mix(in oklab, var(--blue-4) 70%, transparent), transparent 66%), linear-gradient(160deg, var(--bg-inset), var(--bg-surface))",
        }}
      />
      <div className={large ? "relative h-[560px] w-full sm:h-[680px] xl:h-[760px]" : "relative h-[430px] w-full sm:h-[480px]"}>
        <canvas
          ref={canvasRef}
          role="img"
          aria-label={t("3D Globe")}
          className={`absolute inset-0 h-full w-full touch-none ${ready ? "opacity-100" : "opacity-0"} cursor-grab transition-opacity duration-500 active:cursor-grabbing`}
          onPointerMove={handlePointerMove}
          onPointerLeave={() => applyHover(null)}
        />

        {!ready ? (
          <div className="absolute inset-0 flex items-center justify-center text-xs text-muted-foreground">{t("Loading…")}</div>
        ) : null}

        <div className="pointer-events-none absolute left-5 top-5 max-w-[500px] space-y-1.5">
          <p className="flex items-center gap-1.5 text-[10px] font-semibold tracking-[0.22em] text-muted-foreground">
            <span className="size-1.5 rounded-full bg-[var(--blue-9)]" aria-hidden="true" />
            {t("GLOBAL NODE TELEMETRY")}
          </p>
          <h2 className="text-xl font-semibold tracking-tight text-foreground sm:text-2xl">{t("Global node distribution")}</h2>
          <p className="text-xs leading-relaxed text-muted-foreground">
            {t("Every region flies into the China hub. Drag to rotate, scroll to zoom, hover a region for details.")}
          </p>
        </div>

        <button
          type="button"
          onClick={() => {
            controllerRef.current?.resetView()
            applyHover(null)
          }}
          className="absolute right-5 top-5 grid size-9 place-items-center rounded-lg border border-border/80 bg-background/70 text-muted-foreground transition-colors hover:bg-hover hover:text-foreground"
          aria-label={t("Reset view")}
          title={t("Reset view")}
        >
          <RotateCcw className="size-4" aria-hidden="true" />
        </button>

        <div className="pointer-events-none absolute bottom-5 left-5 flex max-w-[calc(100%-2.5rem)] flex-wrap gap-1.5 pr-[220px]">
          {network.entries[0]?.hub ? (
            <button
              type="button"
              onMouseEnter={() => applyHover(HUB_CODE)}
              onMouseLeave={() => applyHover(null)}
              onFocus={() => applyHover(HUB_CODE)}
              onBlur={() => applyHover(null)}
              className="pointer-events-auto inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-[11px] transition-[filter] hover:brightness-95"
              style={{ borderColor: "var(--amber-border)", backgroundColor: "var(--amber-soft)", color: "var(--amber-fg)" }}
            >
              <span className="font-mono text-[10px] opacity-70">{HUB_CODE}</span>
              {t("China hub")}
              <span className="font-mono opacity-80">{network.hubCount}</span>
            </button>
          ) : null}
          {topCountries.map((entry) => (
            <button
              key={entry.code}
              type="button"
              onMouseEnter={() => applyHover(entry.code)}
              onMouseLeave={() => applyHover(null)}
              onFocus={() => applyHover(entry.code)}
              onBlur={() => applyHover(null)}
              className="pointer-events-auto inline-flex items-center gap-1.5 rounded-full border border-border/70 bg-background/70 px-2.5 py-1 text-[11px] text-muted-foreground transition-colors hover:border-primary/40 hover:bg-hover hover:text-foreground"
            >
              <span className="font-mono text-[10px] opacity-60">{entry.code}</span>
              {entry.label}
              <span className="font-mono opacity-70">{entry.count}</span>
            </button>
          ))}
        </div>

        <div className="pointer-events-none absolute bottom-5 right-5 w-[190px] rounded-xl border border-border/70 bg-background/75 p-3.5 backdrop-blur">
          <p className="text-[10px] uppercase tracking-[0.16em] text-muted-foreground">{t("Regions covered")}</p>
          <p className="mt-0.5 text-2xl font-semibold tabular-nums text-foreground">{network.countriesCovered}</p>
          <dl className="mt-2 space-y-1 text-[11px]">
            <div className="flex items-center justify-between gap-2">
              <dt className="text-muted-foreground">{t("Located nodes")}</dt>
              <dd className="font-mono tabular-nums text-foreground">{located.toLocaleString()}</dd>
            </div>
            <div className="flex items-center justify-between gap-2">
              <dt className="text-muted-foreground">{t("Unlocated nodes")}</dt>
              <dd className="font-mono tabular-nums text-muted-foreground">{unlocated.toLocaleString()}</dd>
            </div>
          </dl>
        </div>

        {showTooltip ? (
          <div
            data-globe-tooltip="true"
            className="pointer-events-none absolute z-10 min-w-28 rounded-md border border-border bg-background/95 px-2.5 py-1.5 text-xs text-foreground shadow-lg backdrop-blur"
            style={{
              left: Math.max(8, Math.min((hover.width ?? 640) - 170, (hover.x ?? 0) + 14)),
              top: Math.max(8, (hover.y ?? 0) - 40),
            }}
          >
            <div className="font-medium">{hoverName}</div>
            <div className="text-[11px] text-muted-foreground">
              {hoverCount > 0 ? t("{count} nodes", { count: hoverCount.toLocaleString() }) : t("No nodes yet")}
            </div>
          </div>
        ) : null}
      </div>
    </div>
  )
}