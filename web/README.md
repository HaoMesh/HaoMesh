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

- **Sources** — create manual/subscription sources, refresh URL subscriptions with ETag/SSRF protection and a 15s cooldown, import share links, Clash YAML/JSON, sing-box JSON/outbound arrays, base64 lists, plain HTTP proxy lines and SIP008; inspect quota/expiry, source health, active nodes/delivery yield, and rejected entries with raw payloads.
- **Nodes** — query the canonical node catalog with `proto:`, `vis:`, `trust:`, `tier:`, `src:`, manual tags and `AND/OR/NOT`, rendered in a virtualized table; save/apply queries, edit tags per row or in bulk, and load the full result set for 100k-row virtualization checks.
- **Probes** — P3 probe monitoring: node/schedule counts, due queue and queue lag, 24h success and p95 latency, tier distribution, recent L0–L3 results with country/ASN/exit IP, and tier transitions.
- **Shares** — create tokenized subscriptions from a saved query or expression, render Mihomo/Clash YAML, sing-box JSON, base64 or links, show the token once, preview configs, and revoke/delete shares.
- **Pools** — create credentialed proxy pools from a saved query or expression, choose select/url-test/fallback/load-balance strategy, trust floor, node cap, listen address/port, optional daily quota and rate limit; edit those limits later; preview the generated authenticated Mihomo gateway config; apply/stop/rollback the desired gateway runtime and watch pending/active/error plus today's usage/remaining quota/active connections/rate; inspect recent controller-observed connection logs. The separate `cmd/gateway` daemon reconciles all of it.
- **Chains** — create 2–8 hop chained proxies in traffic order, derive entry/relay/exit roles, resolve each hop against live nodes, preview the `dialer-proxy` Mihomo config with its worst trust class, and delete chains; inspect per-hop probe/tier health.
- **Hosts** — create global/pool/share fixed-IP hostname overrides, resolve scoped targets, and delete entries; scoped entries override global for the same hostname in rendered Clash/Mihomo configs.
- **Tag rules** — create priority-ordered condition → add/remove tag rules with manual > rule > auto precedence, review the rule set, and run Apply now to rebuild rule-origin tags across the tenant.
- **Routing** — create priority-ordered domain/suffix/CIDR/port/GeoIP/GeoSite/source → pool/chain/DIRECT/REJECT rules with a minimum trust floor, test where a domain/IP/port/country/geosite/source would route, and apply the rule set to enabled pool gateways as pending config versions for the `cmd/gateway` daemon.

The 100k import/query/UI benchmark was run during G2; the historical report was removed under D-044.
