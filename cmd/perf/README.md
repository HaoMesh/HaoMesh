# cmd/perf — reproducible ingest/query benchmark

Measures the real ingest pipeline and the node search path against PostgreSQL.
It creates an isolated temporary tenant (`haomesh-perf`) and a manual `perf`
source, imports N synthetic VLESS share links, runs the query benchmark, and
deletes the tenant unless `-keep` is set.

This is a benchmark tool, not production code. Run it against a disposable or
development database only.

## Usage

```bash
# From the repository root; .env supplies DATABASE_URL and TENANT_IDENTITY_KEY.
go run ./cmd/perf -n 100000

# 300k multi-chunk scale run (splits into 100k-node chunks < 20 MiB per snapshot).
go run ./cmd/perf -n 300000 -chunk-size 100000 -iterations 5 -export-scan 50000

# Override the database without editing .env (password is never printed).
go run ./cmd/perf -n 100000 -db 'postgres://user:pass@host:5432/db?sslmode=disable'

# Smaller sanity run.
go run ./cmd/perf -n 100 -iterations 3

# Keep the generated tenant/source for inspection; delete it manually later.
go run ./cmd/perf -n 100000 -keep
```

## Flags

| Flag | Default | Meaning |
|---|---|---|
| `-n` | `100000` | Number of synthetic nodes to generate and import |
| `-chunk-size` | `100000` | Max nodes per source snapshot (keeps each snapshot < 20 MiB) |
| `-db` | `""` | Overrides `DATABASE_URL`; full DSN is never printed |
| `-keep` | `false` | Keep the temporary tenant and source |
| `-limit` | `50` | Page size for the main query measurements (max 500) |
| `-iterations` | `20` | Timed runs per query, after one discarded warm-up |
| `-export-scan` | `10000` | Rows to scan via 500-row keyset cursor (`0` skips) |

## What is generated

One VLESS link per line, deterministic per index:

```
vless://<uuid>@h<i>.example.com:443?security=tls&type=ws&path=%2Fws#p<i>
```

At `-n 100000` the corpus is roughly 10 MiB, below the 20 MB snapshot cap. The
command refuses to continue if the generated content reaches the cap.

## What is measured

- `ImportContent` wall time, returned node/sighting/error counts, nodes/second.
  The timer includes snapshot persistence, node/sighting upserts, and system
  tag materialization (proto/vis/trust/src).
- A second `ImportContent` of the same content checks that the result counts and
  node identity set are unchanged (idempotent re-import), and reports its wall
  time.
- First-page `NodeRepository.Search` latency for `vis:private`, `proto:vless`,
  `trust:T1`, `src:<sourceID>`, and bare `h1`; rows, avg, p50, p95, max in ms.
- First-page latency at limit 50 vs 100 for `vis:private`.

Each query runs one untimed warm-up, then `-iterations` timed calls. No numbers
are baked into this repository; record actual runs in the task card or a gate
report.

## Cleanup and safety

- On success, or on error after tenant creation, the tenant is deleted with
  `TenantRepository.Delete` (FK cascades) using a fresh 5-minute context, so
  Ctrl+C still cleans up. A failed cleanup makes the command exit non-zero.
- With `-keep`, the printed tenant and source IDs identify the data to inspect
  or delete later.
- Only the database host is printed. Errors from opening the database have the
  full DSN and password scrubbed.

## Known cost hotspots at 100k nodes

- The node/sighting upsert runs in one transaction; expect a large WAL burst.
- System tags are materialized for every ingested node: 4 tags x N rows. The
  insert is chunked at 2,000 rows; the delete and tag-key recalculation still
  pass N-sized UUID arrays, and the recalculation updates every touched node.
  This step is likely to dominate import time and should be profiled before
  treating the result as a pure codec/upsert number.
- Bare text queries (`h1`) use `ILIKE '%...%'` and cannot use the existing
  indexes; that is intentional as the worst-case first-page measurement.
