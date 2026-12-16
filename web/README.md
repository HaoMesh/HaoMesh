# HaoMesh Web UI

React + TypeScript + Vite + Tailwind CSS + Radix UI dashboard for the HaoMesh control plane.

## Development

```bash
npm install
npm run dev
```

The Vite dev server runs on `http://127.0.0.1:5173` and proxies `/api` to `http://127.0.0.1:8080` by default. Override with `VITE_API_PROXY` when the API runs elsewhere.

The first visit shows a create-administrator form (email + password); after that the console shows a sign-in form. The session is an HttpOnly cookie set by the API, so no credential is stored in JavaScript.

Optional environment variables:

```bash
VITE_API_BASE=http://127.0.0.1:8080   # bypass the dev proxy
```

## Build and lint

```bash
npm run build
npm run lint
```

## Visual direction

Panel-style operations console (D-031): light grey-blue workspace, white surfaces, a single blue accent, 1 px dividers, restrained radii/shadows, and accessible light/dark themes. The UI is bilingual (D-032), uses a full-width workspace on 1920 screens, and switches to virtualized cards below 1440 px.

## Pages

- **Overview** — sources, node facets, probe health, pool runtime/usage, shares and inspection job activity in one workspace.
- **Sources** — create manual/subscription sources, refresh URL subscriptions with ETag/SSRF protection and a 15s cooldown, import share links, Clash YAML/JSON, sing-box JSON/outbound arrays, base64 lists, plain HTTP proxy lines and SIP008; inspect quota/expiry, source health, active nodes/delivery yield, and rejected entries (raw payload credentials are redacted).
- **Nodes** — query the canonical node catalog with `proto:`, `vis:`, `trust:`, `tier:`, `src:`, manual tags and `AND/OR/NOT`, rendered in a virtualized table/cards; save/apply queries, edit tags per row or in bulk, inspect an ip.cx-style node detail drawer (multi-provider IP profile, fraud score, proxy/VPN/Tor flags, geolocation, Cloudflare colo, connectivity, AI/streaming unlock matrix, multi-source geo agreement) and run the full inspection checks on demand.
- **Detection** — Inspection Center: single-node and batch jobs, recurring schedules, inspection policy presets, job progress/cancellation, retained per-node reports and run history; detection target catalog (unlock / region / ip_profile / latency); tag rules (`#cap:<slug>` etc.); live events.
- **Templates** — delivery templates for Clash/Mihomo/sing-box/Surge with policy groups, region groups, DNS anti-leak and shared rule sets; template preview.
- **Shares** — create tokenized subscriptions from a saved query or expression, render Clash/Mihomo YAML, sing-box JSON, Surge INI, base64, links or v2ray; show the token once, preview configs, inspect access audit logs, and revoke/rotate/delete shares.
- **Pools** — create credentialed proxy pools from a saved query or expression, choose select/url-test/fallback/load-balance strategy, trust floor, node cap, listen address/port, optional daily quota and rate limit; edit limits later; preview the generated authenticated Mihomo gateway config; apply/stop/rollback the desired gateway runtime and watch pending/active/error plus today's usage/remaining quota/active connections/rate; inspect recent controller-observed connection logs.
- **Chains** — create 2–8 hop chained proxies in traffic order, derive entry/relay/exit roles, resolve each hop against live nodes, preview the `dialer-proxy` Mihomo config with its worst trust class, edit/delete chains, and inspect per-hop probe/tier health.
- **Hosts** — create global/pool/share fixed-IP hostname overrides (optional custom DoH), resolve scoped targets, test DoH, and delete entries; scoped entries override global for the same hostname in rendered configs.
- **Routing** — create priority-ordered domain/suffix/CIDR/port/GeoIP/GeoSite/source → pool/chain/DIRECT/REJECT rules with a minimum trust floor, test where a domain/IP/port/country/geosite/source would route, and apply the rule set to enabled pool gateways as pending config versions.
- **API Tokens** — issue scoped `nh_` API tokens (SHA-256 stored, shown once), review scopes/last-used state and revoke.
- **Settings** — site branding, session TTL, administrator password, login access key, TOTP setup/enable/disable, and configuration backup/restore (branding, sources, hosts, tag rules, detection targets, routing, templates; no credentials/nodes/pools/chains/shares/tokens).

## Tests

```bash
npm test    # node --test pure utility tests (no browser/component runner in v1)
```

Older P0–P5 benchmark/gate sign-off reports were removed under D-044; history remains in git tags.
