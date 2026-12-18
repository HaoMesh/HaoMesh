<div align="center">

<img src="docs/assets/logo.svg" width="96" height="96" alt="HaoMesh Logo" />

# HaoMesh

**自部署代理控制面板 · AI 解锁检测 · 粘性精准分流 · 多跳中转与代理池网关**

简体中文 | [English](./README.en.md)

[![CI](https://github.com/HaoMesh/HaoMesh/actions/workflows/ci.yml/badge.svg)](https://github.com/HaoMesh/HaoMesh/actions/workflows/ci.yml)
[![Docker Publish](https://github.com/HaoMesh/HaoMesh/actions/workflows/docker.yml/badge.svg)](https://github.com/HaoMesh/HaoMesh/actions/workflows/docker.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![GHCR](https://img.shields.io/badge/Image-ghcr.io%2Fhaomesh%2Fhaomesh-2496ED.svg?logo=docker&logoColor=white)](https://github.com/HaoMesh/HaoMesh/pkgs/container/haomesh)
[![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8.svg)](go.mod)
[![Website](https://img.shields.io/badge/Site-haofq.com-111111.svg)](https://haofq.com)

</div>

---

### 🤖 一键复制给 AI Agent 部署

```text
请按 https://github.com/HaoMesh/HaoMesh 的 README，通过 Docker Compose 将 HaoMesh 部署到 /opt/haomesh。先询问我是否一并安装 PostgreSQL：若选不安装，则询问我现有数据库的连接地址、端口、库名、用户名和密码；若安装则随机生成强密码。启动并验证健康后把面板地址发给我。
```

---

### 🐳 Docker Compose 部署 + `.env`

**无需克隆仓库**，默认部署在 `/opt/haomesh`，支持 `linux/amd64` 与 `linux/arm64` 双架构预构建镜像（单容器双进程：`haomesh-api` + `haomesh-worker`，加密密钥首次启动自动生成并持久化到 `/data/.haomesh-secrets`）。

#### 1. 创建目录并写入 `docker-compose.yml`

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

#### 2. 写入 `.env`

- **方式 A · 一并安装内置 PostgreSQL（默认）**：

```dotenv
COMPOSE_PROFILES=db
POSTGRES_PASSWORD=请改为强随机数据库密码
WEB_PORT=18080
GATEWAY_LISTEN_PORTS=10800-10820:10800-10820
TZ=Asia/Shanghai
```

- **方式 B · 已有 PostgreSQL，跳过内置数据库容器**（宿主机本地库可用 `host.docker.internal`）：

```dotenv
COMPOSE_PROFILES=
DATABASE_URL=postgres://用户名:密码@数据库地址:5432/数据库名?sslmode=disable
WEB_PORT=18080
GATEWAY_LISTEN_PORTS=10800-10820:10800-10820
TZ=Asia/Shanghai
```

#### 3. 拉取镜像并启动

```bash
docker compose up -d
```

打开浏览器访问 `http://<服务器IP>:18080`：**首次进入自行设置管理员邮箱与密码**；后续后台登录配备**字母数字图形验证码 + 失败锁定防爆破**、一次性主访问密钥与 TOTP 两步验证。

> 日常升级版本只需在目录内执行：`docker compose pull && docker compose up -d`。

> **运维提示**：默认单副本部署（登录限流/检查队列/网关 reconciler 为进程内状态）；池监听端口须落在 `GATEWAY_LISTEN_PORTS` 映射范围内；使用 GEOIP/GEOSITE 分流规则前在数据卷 `/data/geodata` 放入 `GeoIP.dat` / `GeoSite.dat`；配置备份不包含节点/凭据/代理池/分享/Token。完整说明见 [deploy/README.md](deploy/README.md)。
>
> **NAS 一键部署 / 排错 / 回滚**：开发机（本机）是唯一部署发起端，NAS 只负责拉取镜像运行，无需安装 GitHub Actions runner、无需入站端口。GitHub Actions 只做 CI 与镜像构建；部署用 `bash scripts/haomesh-nas deploy|diagnose|rollback` 通过 SSH 在 NAS 上执行 `pull → up → 健康检查 → 迁移校验`，失败自动回滚并把脱敏诊断拉回本地，供智能体读取排错。详见 [deploy/nas-agent/README.md](deploy/nas-agent/README.md)。


---

### ✨ 核心能力

- **订阅清洗与资产管理**：多源聚合、正则改名、协议黑白名单与虚拟化节点检索。
- **解锁检测与自动打标**：内置 OpenAI / ChatGPT / Claude / Gemini / Grok / Muse.ai / Netflix 等探测与假健康剔除，自动打标 `#cap:<service>`。
- **粘性精准分流 & Kill-Switch**：支持各 AI / 流媒体独立策略组与会话粘滞；关键分组不可用时严格输出 `REJECT` 阻断防风控。
- **多跳链式与代理池网关**：可视化 2–8 跳中转链、受管 Mihomo 多端口代理池（内核内嵌，无需外部 mihomo 二进制），并支持 Host 映射与自定义 DoH 可用性探针。
- **全格式分发 & MCP 自动化**：一键导出 Clash/Mihomo、sing-box、Surge、Loon、Quantumult X、Egern、Stash、Surfboard 与通用链接/Base64 订阅，支持节点命名模板、延迟上限与设备白名单；内置 REST API Token 与原生 MCP 服务端。

---

### 🖼️ 产品概览

<p align="center">
  <img src="docs/assets/promo-architecture.png" alt="HaoMesh 全栈智能代理网格架构" width="100%" />
</p>
<p align="center">
  <img src="docs/assets/promo-unlock.png" alt="HaoMesh AI 与流媒体真解锁探测矩阵" width="100%" />
</p>
<p align="center">
  <img src="docs/assets/promo-routing.png" alt="HaoMesh 粘性精准分流与多跳链式代理" width="100%" />
</p>

---

<details>
<summary>🛠️ 本地源码开发 / 自行构建镜像（可选）</summary>

```bash
git clone https://github.com/HaoMesh/HaoMesh.git && cd HaoMesh
cp .env.example .env                 # 取消注释本地 DATABASE_URL / DEV KEYS 配置
go run ./cmd/migrate -direction up   # 初始化数据库结构
go run ./cmd/api                     # 启动 API（默认 :8080）
go run ./cmd/worker                  # 启动 worker（探测与内嵌网关；可选 GATEWAY_ENABLED=true）
cd web && npm install && npm run dev # 启动前端（默认 :5173）
```
</details>

---

### 📄 开源协议

基于 [MIT License](LICENSE) 开源发布 · Copyright (c) 2026 HaoMesh
