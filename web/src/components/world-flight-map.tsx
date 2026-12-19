import { useId, useMemo, useState } from "react"
import { feature, mesh } from "topojson-client"
import type { FeatureCollection, MultiPolygon, Polygon } from "geojson"
import { Globe2 } from "lucide-react"
import countriesTopology from "world-atlas/countries-50m.json"

import { Badge } from "@/components/ui/badge"
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card"
import { COUNTRY_COORDS } from "@/lib/geo-regions"
import { useI18n } from "@/lib/i18n"
import { countryLabel } from "@/lib/node-format"
import { WORLD_COUNTRIES_BY_NUM } from "@/lib/world-country-meta"
import type { NodeFacetValue } from "@/lib/api"

const WIDTH = 960
const HEIGHT = 430
const MAX_LAT = 84
const MIN_LAT = -58

function project(lon: number, lat: number): [number, number] {
  const x = ((lon + 180) / 360) * WIDTH
  const y = ((MAX_LAT - lat) / (MAX_LAT - MIN_LAT)) * HEIGHT
  return [x, y]
}

function polygonsToPath(polygons: number[][][][]): string {
  let path = ""
  for (const polygon of polygons) {
    for (const ring of polygon) {
      for (let i = 0; i < ring.length; i += 1) {
        const [x, y] = project(ring[i][0], ring[i][1])
        path += `${i === 0 ? "M" : "L"}${x.toFixed(1)} ${y.toFixed(1)}`
      }
      path += "Z"
    }
  }
  return path
}

function linesToPath(lines: number[][][]): string {
  let path = ""
  for (const line of lines) {
    for (let i = 0; i < line.length; i += 1) {
      const [x, y] = project(line[i][0], line[i][1])
      path += `${i === 0 ? "M" : "L"}${x.toFixed(1)} ${y.toFixed(1)}`
    }
  }
  return path
}

interface CountryShape {
  key: string
  code: string
  name: string
  zhName: string
  d: string
}

const { SHAPES, SHAPE_BY_KEY, BORDERS_PATH } = (() => {
  const topology = countriesTopology as unknown as { objects: { countries: unknown } }
  const collection = feature(topology as never, topology.objects.countries as never) as unknown as FeatureCollection<
    Polygon | MultiPolygon
  >
  const shapes: CountryShape[] = []
  for (const item of collection.features) {
    if (!item.geometry) continue
    const id = String((item as unknown as { id?: string | number }).id ?? "")
    const meta = WORLD_COUNTRIES_BY_NUM[id]
    const code = meta?.code?.toUpperCase() ?? ""
    const polygons =
      item.geometry.type === "Polygon"
        ? ([item.geometry.coordinates] as unknown as number[][][][])
        : (item.geometry.coordinates as unknown as number[][][][])
    const d = polygonsToPath(polygons)
    if (!d) continue
    shapes.push({
      key: code || `id:${id}`,
      code,
      name: meta?.name ?? String((item.properties as { name?: string } | null)?.name ?? id),
      zhName: meta?.zhName ?? String((item.properties as { name?: string } | null)?.name ?? id),
      d,
    })
  }
  const borderGeometry = mesh(topology as never, topology.objects.countries as never, (a, b) => a !== b) as unknown as {
    coordinates: number[][][]
  }
  return {
    SHAPES: shapes,
    SHAPE_BY_KEY: new Map(shapes.map((shape) => [shape.key, shape])),
    BORDERS_PATH: linesToPath(borderGeometry.coordinates),
  }
})()

const GRATICULE = (() => {
  const lines: string[] = []
  for (let lon = -180; lon <= 180; lon += 30) {
    const [x] = project(lon, 0)
    lines.push(`M${x.toFixed(1)} 0V${HEIGHT}`)
  }
  for (let lat = -40; lat <= 80; lat += 20) {
    const [, y] = project(0, lat)
    lines.push(`M0 ${y.toFixed(1)}H${WIDTH}`)
  }
  return lines.join("")
})()

interface MapPoint {
  code: string
  count: number
  x: number
  y: number
  radius: number
  isHub: boolean
}

interface FlightArc {
  id: string
  d: string
  fromCode: string
  toCode: string
  duration: number
  delay: number
}

function buildNetwork(countries: NodeFacetValue[]): {
  points: MapPoint[]
  arcs: FlightArc[]
  totalMapped: number
  countriesWithNodes: number
} {
  const merged = new Map<string, number>()
  for (const item of countries) {
    const code = (item.value ?? "").trim().toUpperCase()
    if (!code || !COUNTRY_COORDS[code] || !(item.count > 0)) continue
    merged.set(code, (merged.get(code) ?? 0) + item.count)
  }
  const entries = [...merged.entries()]
    .map(([code, count]) => ({ code, count }))
    .sort((a, b) => b.count - a.count || a.code.localeCompare(b.code))
  if (entries.length === 0) {
    return { points: [], arcs: [], totalMapped: 0, countriesWithNodes: 0 }
  }
  const maxCount = entries[0].count
  const points: MapPoint[] = entries.map((item, index) => {
    const geo = COUNTRY_COORDS[item.code]
    const [x, y] = project(geo.lng, geo.lat)
    return {
      code: item.code,
      count: item.count,
      x,
      y,
      radius: 2.6 + Math.sqrt(item.count / maxCount) * 4.2,
      isHub: index === 0,
    }
  })
  const hub = points[0]
  const arcs: FlightArc[] = points.slice(1, 11).map((target, index) => {
    let x2 = target.x
    let y2 = target.y
    // Shortest route across the date line: allow the arc to leave one edge
    // and let the wrapped copies re-enter from the other edge.
    while (x2 - hub.x > WIDTH / 2) x2 -= WIDTH
    while (hub.x - x2 > WIDTH / 2) x2 += WIDTH
    const cx = (hub.x + x2) / 2
    const cy = (hub.y + y2) / 2 - Math.min(170, Math.max(30, Math.abs(x2 - hub.x) * 0.2 + Math.abs(y2 - hub.y) * 0.32))
    return {
      id: `flight-${hub.code}-${target.code}-${index}`,
      d: `M${hub.x.toFixed(1)} ${hub.y.toFixed(1)} Q${cx.toFixed(1)} ${cy.toFixed(1)} ${x2.toFixed(1)} ${y2.toFixed(1)}`,
      fromCode: hub.code,
      toCode: target.code,
      duration: 3.8 + (index % 5) * 0.55,
      delay: 0.35 + index * 0.45,
    }
  })
  return {
    points,
    arcs,
    totalMapped: points.reduce((sum, point) => sum + point.count, 0),
    countriesWithNodes: points.length,
  }
}

/**
 * Self-built 2D world node map: Natural Earth country polygons (world-atlas
 * 1:50m) with distinct borders, glowing region markers sized by node count,
 * and animated flight arcs from the largest region to the other regions.
 * Hovering a country polygon, a marker, or a legend chip highlights all three.
 */
export function WorldFlightMap({
  countries,
  totalNodes,
}: {
  countries: NodeFacetValue[]
  totalNodes?: number
}) {
  const { t, lang } = useI18n()
  const gradientId = useId().replace(/:/g, "")
  const network = useMemo(() => buildNetwork(countries), [countries])
  const [hoveredKey, setHoveredKey] = useState<string | null>(null)
  const countByCode = useMemo(() => new Map(network.points.map((point) => [point.code, point.count])), [network.points])
  const hoveredShape = hoveredKey ? SHAPE_BY_KEY.get(hoveredKey) : undefined
  const hoveredCount = hoveredShape?.code ? (countByCode.get(hoveredShape.code) ?? 0) : 0
  const mappedCount = network.totalMapped
  const unknownCount = Math.max(0, (totalNodes ?? mappedCount) - mappedCount)
  const hub = network.points[0]
  const shifts = [-WIDTH, 0, WIDTH]

  return (
    <Card className="overflow-hidden">
      <CardHeader className="flex flex-row flex-wrap items-start justify-between gap-3 space-y-0">
        <div className="space-y-1">
          <CardTitle className="flex items-center gap-2 text-base">
            <Globe2 className="size-4 text-primary" aria-hidden="true" />
            {t("Global node flight map")}
          </CardTitle>
          <CardDescription>
            {t("Animated arcs connect the largest node region with the next regions; marker size shows node count.")}
          </CardDescription>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          <Badge variant="outline" className="text-[11px]">
            {t("{count} regions", { count: network.countriesWithNodes })}
          </Badge>
          <Badge variant="outline" className="text-[11px]">
            {t("{count} nodes located", { count: mappedCount.toLocaleString() })}
          </Badge>
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        <div
          className="relative overflow-hidden rounded-xl border border-border/70 shadow-[inset_0_1px_0_rgba(255,255,255,0.04),0_18px_40px_-28px_rgba(0,0,0,0.7)]"
          style={{
            background:
              "radial-gradient(120% 120% at 20% 0%, color-mix(in oklab, var(--blue-4) 55%, transparent), transparent 58%), linear-gradient(160deg, var(--bg-inset), var(--bg-surface))",
          }}
        >
          <svg
            viewBox={`0 0 ${WIDTH} ${HEIGHT}`}
            className="block h-auto w-full"
            role="img"
            aria-label={t("World map with node regions and animated flight routes")}
            onMouseLeave={() => setHoveredKey(null)}
          >
            <defs>
              <linearGradient id={gradientId} x1="0" y1="0" x2="1" y2="0">
                <stop offset="0%" stopColor="var(--accent-link)" />
                <stop offset="55%" stopColor="var(--blue-9)" />
                <stop offset="100%" stopColor="var(--green-9)" />
              </linearGradient>
              <radialGradient id={`${gradientId}-hub`} cx="50%" cy="50%" r="50%">
                <stop offset="0%" stopColor="var(--amber-9)" stopOpacity="0.55" />
                <stop offset="100%" stopColor="var(--amber-9)" stopOpacity="0" />
              </radialGradient>
            </defs>

            <path
              d={GRATICULE}
              fill="none"
              stroke="var(--border-hairline)"
              strokeWidth="0.7"
              strokeDasharray="2 6"
              vectorEffect="non-scaling-stroke"
            />

            {/* Country polygons: the fill reads as elevation and the shared
                borders are drawn separately below so every frontier stays crisp. */}
            {SHAPES.map((shape) => {
              const count = shape.code ? countByCode.get(shape.code) : 0
              const active = hoveredKey === shape.key
              return (
                <path
                  key={shape.key}
                  d={shape.d}
                  fillRule="evenodd"
                  onMouseEnter={() => setHoveredKey(shape.key)}
                  style={{
                    fill: active
                      ? "color-mix(in oklab, var(--amber-9) 62%, transparent)"
                      : count
                        ? "color-mix(in oklab, var(--blue-9) 34%, transparent)"
                        : "color-mix(in oklab, var(--blue-11) 17%, transparent)",
                    stroke: "transparent",
                    cursor: "pointer",
                    transition: "fill 120ms ease",
                  }}
                />
              )
            })}
            <path
              d={BORDERS_PATH}
              fill="none"
              stroke="color-mix(in oklab, var(--fg-primary) 46%, transparent)"
              strokeWidth="0.7"
              strokeLinejoin="round"
              vectorEffect="non-scaling-stroke"
              pointerEvents="none"
            />

            {hoveredShape ? (
              <path
                d={hoveredShape.d}
                fill="none"
                stroke="var(--amber-9)"
                strokeWidth="1.7"
                strokeLinejoin="round"
                vectorEffect="non-scaling-stroke"
                pointerEvents="none"
                style={{ filter: "drop-shadow(0 0 5px var(--amber-9))" }}
              />
            ) : null}

            {network.arcs.map((arc) => {
              const related = hoveredKey === arc.fromCode || hoveredKey === arc.toCode
              const dimmed = hoveredKey !== null && !related
              return shifts.map((shift) => (
                <g key={`${arc.id}-${shift}`} transform={`translate(${shift} 0)`} pointerEvents="none">
                  <path
                    d={arc.d}
                    fill="none"
                    stroke={`url(#${gradientId})`}
                    strokeOpacity={related ? 0.98 : dimmed ? 0.14 : 0.55}
                    strokeWidth={related ? 2.4 : 1.5}
                    strokeLinecap="round"
                    strokeDasharray={related ? "3 6" : "2 8"}
                    vectorEffect="non-scaling-stroke"
                  >
                    <animate
                      attributeName="stroke-dashoffset"
                      from="0"
                      to="-20"
                      dur={`${(arc.duration / 3).toFixed(2)}s`}
                      repeatCount="indefinite"
                    />
                  </path>
                  <circle r={related ? 2.8 : 2.1} fill="var(--blue-11)" style={{ filter: "drop-shadow(0 0 3px var(--blue-9))" }}>
                    <animateMotion
                      path={arc.d}
                      dur={`${arc.duration}s`}
                      begin={`-${arc.delay}s`}
                      repeatCount="indefinite"
                    />
                  </circle>
                </g>
              ))
            })}

            {network.points.map((point) => {
              const isHovered = hoveredKey === point.code
              const isHubHover = hub && isHovered && point.isHub
              return (
                <g
                  key={point.code}
                  onMouseEnter={() => setHoveredKey(point.code)}
                  style={{ cursor: "pointer" }}
                >
                  <title>{`${countryLabel(point.code)} · ${point.count} ${t("nodes")}`}</title>
                  {point.isHub ? (
                    <circle cx={point.x} cy={point.y} r={point.radius * 4} fill={`url(#${gradientId}-hub)`}>
                      <animate attributeName="r" values={`${point.radius * 3};${point.radius * 5};${point.radius * 3}`} dur="3.2s" repeatCount="indefinite" />
                      <animate attributeName="opacity" values="0.8;0.25;0.8" dur="3.2s" repeatCount="indefinite" />
                    </circle>
                  ) : (
                    <circle cx={point.x} cy={point.y} r={point.radius + 2} fill="var(--blue-9)" opacity="0.18">
                      <animate
                        attributeName="r"
                        values={`${point.radius};${point.radius + 5};${point.radius}`}
                        dur={`${2.6 + (point.count % 4) * 0.3}s`}
                        repeatCount="indefinite"
                      />
                      <animate attributeName="opacity" values="0.28;0;0.28" dur={`${2.6 + (point.count % 4) * 0.3}s`} repeatCount="indefinite" />
                    </circle>
                  )}
                  <circle
                    cx={point.x}
                    cy={point.y}
                    r={point.radius + (isHovered || isHubHover ? 1.8 : 0)}
                    fill={point.isHub ? "var(--amber-9)" : "var(--blue-9)"}
                    stroke={isHovered ? "var(--fg-primary)" : "var(--bg-surface)"}
                    strokeWidth={isHovered ? 1.8 : 1.3}
                  />
                </g>
              )
            })}
          </svg>

          {hoveredShape ? (
            <div className="pointer-events-none absolute right-3 top-3 z-10 min-w-28 rounded-md border border-border bg-background/95 px-2.5 py-1.5 text-xs shadow-sm backdrop-blur">
              <div className="font-medium text-foreground">
                {lang === "zh" ? hoveredShape.zhName : hoveredShape.name}
              </div>
              <div className="text-[11px] text-muted-foreground">
                {hoveredCount > 0
                  ? t("{count} nodes", { count: hoveredCount.toLocaleString() })
                  : t("No nodes yet")}
              </div>
            </div>
          ) : null}

          {network.points.length === 0 ? (
            <div className="absolute inset-0 flex items-center justify-center p-6 text-center text-sm text-muted-foreground">
              {t("No node regions with measured country yet. Run an L2 probe or node inspection to plot the map.")}
            </div>
          ) : null}
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-muted-foreground">
          <div className="flex flex-wrap items-center gap-1.5">
            {hub ? (
              <span
                onMouseEnter={() => setHoveredKey(hub.code)}
                onMouseLeave={() => setHoveredKey(null)}
                className="inline-flex cursor-pointer items-center gap-1.5 rounded-full border border-border bg-background px-2 py-0.5"
              >
                <span className="size-2 rounded-full bg-[var(--amber-9)]" aria-hidden="true" />
                {t("Hub: {country}", { country: countryLabel(hub.code) })}
                <span className="font-mono">({hub.count})</span>
              </span>
            ) : null}
            {network.points.slice(1, 7).map((point) => (
              <span
                key={point.code}
                onMouseEnter={() => setHoveredKey(point.code)}
                onMouseLeave={() => setHoveredKey(null)}
                className="inline-flex cursor-pointer items-center gap-1 rounded-full border border-border/70 bg-background px-2 py-0.5 hover:border-primary/50"
              >
                <span className="size-1.5 rounded-full bg-[var(--blue-9)]" aria-hidden="true" />
                {countryLabel(point.code)}
                <span className="font-mono">({point.count})</span>
              </span>
            ))}
            {network.points.length > 7 ? <span>+{network.points.length - 7}</span> : null}
          </div>
          <div className="flex items-center gap-3">
            {unknownCount > 0 ? (
              <span>{t("{count} nodes without a measured country", { count: unknownCount.toLocaleString() })}</span>
            ) : null}
            <a href="#nodes" className="hover:text-foreground hover:underline">
              {t("Open node catalog")}
            </a>
          </div>
        </div>
      </CardContent>
    </Card>
  )
}