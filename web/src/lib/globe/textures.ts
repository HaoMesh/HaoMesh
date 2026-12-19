import { feature } from "topojson-client"
import type { FeatureCollection, Geometry, Position } from "geojson"
import countriesTopology from "world-atlas/countries-50m.json"

import { WORLD_COUNTRIES_BY_NUM } from "../world-country-meta"

/**
 * Bakes the globe textures at runtime from Natural Earth 1:50m country
 * shapes: a land coverage mask, coast/border distance fields and a country-id
 * map. The distance fields use a 2-pass chamfer transform, cheap enough to
 * build once at 2048×1024 without shipping pre-baked binaries.
 */
export interface GlobeTextures {
  width: number
  height: number
  /** Land coverage: 255 inside land, 0 in the ocean. */
  land: Uint8Array
  /** Coast distance field, encoded like telluric's land.png (127.5 = coast). */
  coast: Uint8Array
  /** Border distance field normalised to BORDER_RANGE. */
  borders: Uint8Array
  /** Country index per texel (0 = ocean). */
  countries: Uint8Array
  /** Country code for each index, index 0 = ocean. */
  countryCodes: string[]
}

const LAND_RANGE = 16
const BORDER_RANGE = 7

function toCode(id: unknown, _name: unknown): string {
  const raw = String(id ?? "")
  const normalized = /^-?\d+$/.test(raw) ? String(Number(raw)) : raw
  return WORLD_COUNTRIES_BY_NUM[normalized]?.code ?? ""
}

function rasterizeRing(
  ring: Position[],
  width: number,
  height: number,
  onInside: (index: number) => void,
) {
  if (ring.length < 3) return
  // Scanline fill on the equirectangular grid. Longitudes are unwrapped so
  // rings crossing the date line (US Aleutians, Russia, Fiji, …) close over
  // the Pacific instead of smearing a polygon across the whole map. Each
  // ring is then stamped at -width/0/+width so the wrapped copy appears on
  // the opposite edge.
  const xs: number[] = []
  const ys: number[] = []
  let previousLon: number | null = null
  let offset = 0
  for (const point of ring) {
    let lon = point[0]
    if (previousLon !== null) {
      while (lon + offset - previousLon > 180) offset -= 360
      while (previousLon - (lon + offset) > 180) offset += 360
    }
    const unwrapped = lon + offset
    previousLon = unwrapped
    xs.push(((unwrapped + 180) / 360) * width)
    ys.push(((90 - point[1]) / 180) * height)
  }
  if (xs.length === 0) return
  const minX = Math.min(...xs)
  const maxX = Math.max(...xs)
  const minY = Math.max(0, Math.floor(Math.min(...ys)))
  const maxY = Math.min(height - 1, Math.ceil(Math.max(...ys)))
  const count = xs.length
  const PAD = 2
  for (const shift of [-width, 0, width]) {
    if (maxX + shift < -PAD || minX + shift > width + PAD) continue
    for (let y = minY; y <= maxY; y += 1) {
      const crossings: number[] = []
      const py = y + 0.5
      for (let i = 0; i < count; i += 1) {
        const j = (i + 1) % count
        const y1 = ys[i]
        const y2 = ys[j]
        if ((y1 <= py && y2 > py) || (y2 <= py && y1 > py)) {
          const t = (py - y1) / (y2 - y1)
          crossings.push(xs[i] + shift + t * (xs[j] - xs[i]))
        }
      }
      crossings.sort((a, b) => a - b)
      for (let k = 0; k + 1 < crossings.length; k += 2) {
        const startX = Math.max(0, Math.ceil(crossings[k] - 0.5))
        const endX = Math.min(width - 1, Math.floor(crossings[k + 1] - 0.5))
        for (let x = startX; x <= endX; x += 1) onInside(y * width + x)
      }
    }
  }
}

/** Two-pass chamfer distance transform (in texels) over a binary mask. */
function chamfer(mask: Uint8Array, width: number, height: number): Float32Array {
  const INF = 1e9
  const dist = new Float32Array(mask.length)
  for (let i = 0; i < mask.length; i += 1) dist[i] = mask[i] ? 0 : INF
  const d1 = 1
  const d2 = Math.SQRT2
  for (let y = 0; y < height; y += 1) {
    for (let x = 0; x < width; x += 1) {
      const i = y * width + x
      let best = dist[i]
      if (x > 0) best = Math.min(best, dist[i - 1] + d1)
      if (y > 0) {
        best = Math.min(best, dist[i - width] + d1)
        if (x > 0) best = Math.min(best, dist[i - width - 1] + d2)
        if (x < width - 1) best = Math.min(best, dist[i - width + 1] + d2)
      }
      dist[i] = best
    }
  }
  for (let y = height - 1; y >= 0; y -= 1) {
    for (let x = width - 1; x >= 0; x -= 1) {
      const i = y * width + x
      let best = dist[i]
      if (x < width - 1) best = Math.min(best, dist[i + 1] + d1)
      if (y < height - 1) {
        best = Math.min(best, dist[i + width] + d1)
        if (x < width - 1) best = Math.min(best, dist[i + width + 1] + d2)
        if (x > 0) best = Math.min(best, dist[i + width - 1] + d2)
      }
      dist[i] = best
    }
  }
  return dist
}

let cached: GlobeTextures | null = null

export function buildGlobeTextures(width = 2048, height = 1024): GlobeTextures {
  if (cached) return cached
  const topology = countriesTopology as unknown as { objects: { countries: unknown } }
  const collection = feature(topology as never, topology.objects.countries as never) as unknown as FeatureCollection<Geometry>

  const land = new Uint8Array(width * height)
  const countryIdx = new Uint8Array(width * height)
  const countryCodes: string[] = [""]
  const codeToIndex = new Map<string, number>()

  for (const item of collection.features) {
    const rawId = String(item.id ?? "")
    if (rawId === "010" || Number(rawId) === 10) continue // Antarctica
    const code = toCode(item.id, (item.properties as { name?: string } | null)?.name)
    const key = code || `id:${rawId}`
    let index = codeToIndex.get(key)
    if (index === undefined) {
      if (countryCodes.length > 255) continue
      index = countryCodes.length
      countryCodes.push(key)
      codeToIndex.set(key, index)
    }
    const geometry = item.geometry
    if (!geometry) continue
    const polygons: Position[][][] =
      geometry.type === "Polygon"
        ? [geometry.coordinates as Position[][]]
        : geometry.type === "MultiPolygon"
          ? (geometry.coordinates as Position[][][])
          : []
    for (const polygon of polygons) {
      for (const ring of polygon) {
        rasterizeRing(ring, width, height, (index_) => {
          land[index_] = 1
          countryIdx[index_] = index
        })
      }
    }
  }

  // Coast distance: inside = distance to ocean, outside = distance to land.
  const oceanMask = new Uint8Array(land.length)
  const landMask = new Uint8Array(land.length)
  for (let i = 0; i < land.length; i += 1) {
    oceanMask[i] = land[i] ? 0 : 1
    landMask[i] = land[i]
  }
  // chamfer(mask) treats cells where mask=1 as seeds (distance 0) and
  // propagates into the other cells. oceanMask=1 on ocean, so it yields the
  // inside-land distance to ocean; landMask=1 on land yields the outside
  // ocean distance to land.
  const distInsideToOcean = chamfer(oceanMask, width, height)
  const distOutsideToLand = chamfer(landMask, width, height)

  const coast = new Uint8Array(land.length)
  for (let i = 0; i < land.length; i += 1) {
    const signed = land[i] ? distInsideToOcean[i] : -distOutsideToLand[i]
    const clamped = Math.max(-LAND_RANGE, Math.min(LAND_RANGE, signed))
    coast[i] = Math.round(((clamped / LAND_RANGE) * 127.5 + 127.5))
  }

  // Borders: distance to a texel whose country index differs from a
  // neighbour. Mark both sides so borders stay visible to ~3 texels.
  const borderMask = new Uint8Array(land.length)
  for (let y = 0; y < height; y += 1) {
    for (let x = 0; x < width; x += 1) {
      const i = y * width + x
      const value = countryIdx[i]
      if (!value) continue
      const right = x + 1 < width ? countryIdx[i + 1] : 0
      const down = y + 1 < height ? countryIdx[i + width] : 0
      if (right && right !== value) {
        borderMask[i] = 1
        borderMask[i + 1] = 1
      }
      if (down && down !== value) {
        borderMask[i] = 1
        borderMask[i + width] = 1
      }
    }
  }
  const borderDist = chamfer(borderMask, width, height)
  const borders = new Uint8Array(land.length)
  for (let i = 0; i < land.length; i += 1) {
    const value = Math.min(BORDER_RANGE, borderDist[i]) / BORDER_RANGE
    borders[i] = Math.round(value * 255)
  }

  const landBytes = new Uint8Array(land.length)
  for (let i = 0; i < land.length; i += 1) landBytes[i] = land[i] ? 255 : 0

  cached = { width, height, land: landBytes, coast, borders, countries: countryIdx, countryCodes }
  return cached
}