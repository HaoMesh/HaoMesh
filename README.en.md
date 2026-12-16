<div align="center">

<img src="docs/assets/logo.svg" width="96" height="96" alt="HaoMesh Logo" />

# HaoMesh

**Self-Hosted Proxy Control Plane · AI Unlock Inspection · Sticky Routing · Multi-Hop & Gateway Pools**

[简体中文](./README.md) | English

[![CI](https://github.com/HaoMesh/HaoMesh/actions/workflows/ci.yml/badge.svg)](https://github.com/HaoMesh/HaoMesh/actions/workflows/ci.yml)
[![Docker Publish](https://github.com/HaoMesh/HaoMesh/actions/workflows/docker.yml/badge.svg)](https://github.com/HaoMesh/HaoMesh/actions/workflows/docker.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![GHCR](https://img.shields.io/badge/Image-ghcr.io%2Fhaomesh%2Fhaomesh-2496ED.svg?logo=docker&logoColor=white)](https://github.com/HaoMesh/HaoMesh/pkgs/container/haomesh)
[![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8.svg)](go.mod)
[![Website](https://img.shields.io/badge/Site-haofq.com-111111.svg)](https://haofq.com)

</div>

---

### 🤖 One-Click AI Agent Prompt

```text
Deploy HaoMesh to /opt/haomesh via Docker Compose per https://github.com/HaoMesh/HaoMesh README. Ask me first whether to install PostgreSQL too: if not, ask for my existing DB host, port, database name, user, and password; otherwise generate a strong DB password. Verify health and return the Web UI URL.
```

---

### 🐳 Docker Compose Deployment + `.env`

**No git clone required.** Default install path is `/opt/haomesh`, using multi-arch pre-built images (`linux/amd64` & `linux/arm64`) with a single `haomesh` container running two processes (`haomesh-api` + `haomesh-worker`) and auto-generated persistent encryption keys in `/data/.haomesh-secrets`.

#### 1. Create `/opt/haomesh/docker-compose.yml`

```bash
mkdir -p /opt/haomesh && cd /opt/haomesh
```

```yaml
services:
  postgres:
    image: postgres:17-alpine
    profiles: ["db"]
    restart: unless-stopped
    environment:
      POSTGRES_DB: ${POSTGRES_DB:-haomesh}
      POSTGRES_USER: ${POSTGRES_USER:-haomesh}
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:-haomesh_change_me}
    volumes:
      - haomesh_pgdata:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U ${POSTGRES_USER:-haomesh} -d ${POSTGRES_DB:-haomesh}"]
      interval: 5s
      timeout: 3s
      retries: 12

  haomesh:
    image: ${HAOMESH_IMAGE:-ghcr.io/haomesh/haomesh:latest}
    restart: unless-stopped
    extra_hosts:
      - "host.docker.internal:host-gateway"
    depends_on:
      postgres:
        condition: service_healthy
        required: false
    ports:
      - "${WEB_PORT:-18080}:8080"
      - "${GATEWAY_LISTEN_PORTS:-10800-10820:10800-10820}"
    environment:
      DATABASE_URL: ${DATABASE_URL:-postgres://${POSTGRES_USER:-haomesh}:${POSTGRES_PASSWORD:-haomesh_change_me}@postgres:5432/${POSTGRES_DB:-haomesh}?sslmode=disable}
      TZ: ${TZ:-Asia/Shanghai}
      TENANT_IDENTITY_KEY: ${TENANT_IDENTITY_KEY:-}
      NODE_SECRET_KEY: ${NODE_SECRET_KEY:-}
      GATEWAY_GEODATA_DIR: /data/geodata
    volumes:
      - haomesh_data:/data
    healthcheck:
      test: ["CMD-SHELL", "wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1"]
      interval: 15s
      timeout: 5s
      retries: 5
      start_period: 15s

volumes:
  haomesh_pgdata:
  haomesh_data:
```

#### 2. Create `.env`

- **Option A · Bundle PostgreSQL (default)**:

```dotenv
COMPOSE_PROFILES=db
POSTGRES_PASSWORD=replace_with_strong_password
WEB_PORT=18080
GATEWAY_LISTEN_PORTS=10800-10820:10800-10820
TZ=Asia/Shanghai
```

- **Option B · Use Existing PostgreSQL** (use `host.docker.internal` for a DB on the same Docker host):

```dotenv
COMPOSE_PROFILES=
DATABASE_URL=postgres://user:password@db_host:5432/dbname?sslmode=disable
WEB_PORT=18080
GATEWAY_LISTEN_PORTS=10800-10820:10800-10820
TZ=Asia/Shanghai
```

#### 3. Pull & Start

```bash
docker compose up -d
```

Open `http://<your-server-ip>:18080` in your browser: **create your administrator email & password on first visit**. Subsequent sign-ins are protected by an **alphanumeric CAPTCHA + rate-limiting lockout**, optional master access key, and TOTP 2FA.

> To upgrade later: `docker compose pull && docker compose up -d`.

> **Operational notes**: v1 is single-replica (login rate limits, inspection queue and gateway reconciler are in-process); pool listen ports must fall inside `GATEWAY_LISTEN_PORTS`; place `GeoIP.dat` / `GeoSite.dat` in the data volume at `/data/geodata` before using GEOIP/GEOSITE routing; configuration backup excludes nodes, credentials, pools, chains, shares and API tokens. See [deploy/README.md](deploy/README.md) (Chinese) for details.
>
> **One-click NAS deploy / diagnose / rollback**: the development host is the only deploy initiator; the NAS just pulls and runs images — no GitHub runner and no inbound port required. GitHub Actions only builds and publishes images; deploy with `bash scripts/haomesh-nas deploy|diagnose|rollback`, which runs `pull → up → health → migration check` on the NAS over SSH, rolls back automatically on failure and copies redacted diagnostics back for an AI agent to read. See [deploy/nas-agent/README.md](deploy/nas-agent/README.md).

---

### ✨ Highlights

- **Subscription Ingestion & Cleanup**: Multi-source aggregation, regex renaming, protocol allow/block lists, and virtualized node catalog.
- **Unlock Probing & Auto-Tagging**: Built-in probes for OpenAI, ChatGPT, Claude, Gemini, Grok, Muse.ai, Netflix, etc., filtering false-healthy nodes and assigning `#cap:<service>` tags.
- **Sticky Routing & Kill-Switch**: Per-service policy groups with sticky sessions and strict Fail-Closed (`REJECT`) isolation to prevent IP risk leakage.
- **Multi-Hop Chains & Proxy Pools**: Visual 2–8 hop relay builder, managed multi-port Mihomo gateway pools, Host overrides, and custom DoH probe checks.
- **Universal Delivery & MCP Server**: Export Clash/Mihomo, sing-box, and Surge configs from one link; includes scoped REST API tokens and a native MCP endpoint.

---

### 🖼️ Product Showcase

<p align="center">
  <img src="docs/assets/promo-architecture.png" alt="HaoMesh Cloud-Native Architecture" width="100%" />
</p>
<p align="center">
  <img src="docs/assets/promo-unlock.png" alt="HaoMesh AI & Streaming Unlock Matrix" width="100%" />
</p>
<p align="center">
  <img src="docs/assets/promo-routing.png" alt="HaoMesh Sticky Routing & Multi-Hop Chains" width="100%" />
</p>

---

<details>
<summary>🛠️ Local Source Development (Optional)</summary>

```bash
git clone https://github.com/HaoMesh/HaoMesh.git && cd HaoMesh
cp .env.example .env                 # Uncomment local DATABASE_URL & dev keys
go run ./cmd/migrate -direction up   # Run database migrations
go run ./cmd/api                     # Start API server (:8080)
go run ./cmd/worker                  # Start worker (probes + embedded gateway; optional GATEWAY_ENABLED=true)
cd web && npm install && npm run dev # Start Vite dev server (:5173)
```

</details>

---

### 📄 License

Released under the [MIT License](LICENSE) · Copyright (c) 2026 HaoMesh
