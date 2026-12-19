# Agent guide — HaoMesh

Read this before changing UI, API copy, or i18n.

## Non-negotiables

1. **Never render raw data IDs as visible labels.** No UUIDs, DB enums, or machine keys like
   `cap:ai`, `anon:elite`, `role:landing`, `flag:cn_blocked` in user-visible text. Raw values belong
   in `<SelectItem value>`, request payloads, React keys, or `title`/copy payloads — not in the label.
2. **Use the shared display helpers** instead of ad-hoc formatting:
   - tags → `web/src/lib/tag-labels.ts` (`formatTagLabel`) — add new namespaces to its zh+en maps,
     never fall back to `${namespace}:${value}` in UI.
   - countries → `countryLabel` / `COUNTRY_COORDS`
   - nodes → `nodePrimaryLabel` / `nodeTitle` (never fall back to a node UUID)
   - share formats → `FORMAT_OPTIONS` / `formatLabel`
3. **All user-visible strings go through `t()`** and must have a matching Chinese entry in
   `web/src/i18n/zh/*.ts` (English is the source key). No inline `lang === "zh" ? … : …` in TSX.
4. **Dropdowns populated from APIs show human labels and keep the raw ID only as the option value.**
   If the API returns only an ID, resolve the display name from its list endpoint first.
5. **Run the gates before finishing UI work**:
   `cd web && npx tsc -b && npx oxlint && npm test && npm run build`.
   For Go changes also run `go build ./...`, `go vet ./...`, and
   `go test ./... -p 1` with `TEST_DATABASE_URL` set.

## Full specification

See [`docs/UI-CONVENTIONS.md`](docs/UI-CONVENTIONS.md) for the complete UI copy & i18n rules,
the correct/incorrect examples, and the UI review checklist.

## Commands & constraints

- Do not commit or push unless the user explicitly asks.
- Git worktree changes are shared across agents on the same branch; coordinate file scopes.
