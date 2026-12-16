import type { InspectionCheckId } from "@/lib/api"

/**
 * The check catalog shared by the inspection center and read-only inspection
 * views. Labels and descriptions are English source strings; zh.ts owns the
 * translations so both entry points stay in sync.
 */
export const INSPECTION_CHECKS: ReadonlyArray<{
  id: InspectionCheckId
  label: string
  description: string
}> = [
  { id: "ip_properties", label: "IP properties", description: "Merges exit IP, ASN, ISP, IP type, fraud score and proxy/VPN/Tor flags across multiple providers." },
  { id: "geolocation", label: "Geolocation", description: "Resolves country, region, city, coordinates and timezone from multiple providers." },
  { id: "multi_geo", label: "Multi-source geo", description: "Compares country results across ipinfo, IP2Location, DB-IP and ipwho.is." },
  { id: "local_network", label: "Local network", description: "Echoes client-visible IP, HTTP/TLS, SNI, Cloudflare colo and WARP state." },
  { id: "connectivity", label: "Connectivity", description: "Reaches a set of targets and records status codes and latency." },
  { id: "ai_unlock", label: "AI unlock", description: "Checks whether each AI provider is reachable and reports supported regions." },
  { id: "webrtc_leak", label: "WebRTC leak", description: "Client-side check: compares WebRTC candidate IPs with the exit IP. The server cannot detect a real leak." },
  { id: "dns_leak", label: "DNS leak", description: "Client-side check: compares browser DNS region with the exit region. Server results are indicative only." },
  { id: "cloudflare", label: "Cloudflare", description: "Checks whether traffic passes through Cloudflare and the cache hit state." },
  { id: "cdn_hit", label: "CDN hit", description: "Checks generic CDN headers, cache state and edge node." },
]

export const ALL_INSPECTION_CHECK_IDS: readonly InspectionCheckId[] =
  INSPECTION_CHECKS.map((item) => item.id)

export function inspectionCheckLabel(id: string): string {
  const check = INSPECTION_CHECKS.find((item) => item.id === id)
  return check ? check.label : id
}
