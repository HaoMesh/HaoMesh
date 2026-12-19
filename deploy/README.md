# HaoMesh 运维说明

> **一键部署/排错**：见 [nas-agent/README.md](nas-agent/README.md)。架构是**开发机发起、NAS 只拉镜像运行**：GitHub Actions 只做 CI 与镜像构建，开发机用 `bash scripts/haomesh-nas deploy|diagnose|rollback` 通过 SSH 在 NAS 执行 `pull + up + 健康检查 + 迁移校验`，失败自动回滚并把脱敏诊断拉回本地。NAS 不需要安装 runner，也不需要入站端口。

生产部署无需克隆代码库，直接在部署目录放置 `docker-compose.yml` 与 `.env` 拉取 `ghcr.io/haomesh/haomesh:latest` 即可（内容见根目录 [README.md](../README.md)）。

## 镜像内进程

- `haomesh-api`：HTTP API + Web 静态文件 + **API 进程内检查队列**（`inspection_jobs`）+ 数据维护（分区/保留）。
- `haomesh-worker`：订阅调度、探针、标签规则周期重算、内嵌网关 reconciler（`GATEWAY_ENABLED=true` 时）。
- `haomesh-probe-sandbox`（镜像已构建，不随 compose 默认启动）：隔离探测服务；要启用 T3/T4 真实探测，需按 `cmd/probe-sandbox` 注释在具备外部出口防火墙的独立网络/主机运行，并配置 `PROBE_SANDBOX_URL` / `PROBE_SANDBOX_TOKEN`、`PROBE_L3_ENABLED=true`。默认容器部署会按设计跳过 T3/T4。
- `cmd/gateway` 独立网关未打进默认镜像入口；默认使用 worker 内嵌 reconciler。
- **不再需要外部 mihomo 二进制**：`GATEWAY_MIHOMO_BIN` / `PROBE_MIHOMO_BIN` 默认 `embedded`，网关与探测由 haomesh 二进制自身的 `kernel` 子命令承载（`internal/kernel`，进程内 `hub.Parse`）。仍可用绝对路径指回外部 mihomo 作为回退；每池仍是独立子进程（mihomo hub 为进程级单例）。
- `deploy/nas-agent/nas-deploy.sh` 由 `scripts/haomesh-nas` 通过 SSH 流式传输到 NAS 执行 `deploy` / `diagnose` / `rollback`。

## 安装与维护

- **自动密钥初始化**：首次启动时自动生成缺失的 `TENANT_IDENTITY_KEY` / `NODE_SECRET_KEY` 并写入 `/data/.haomesh-secrets`（0600）；已显式传入环境的密钥优先，不会被文件覆盖；只缺密钥时只补缺失项并持久化。
- **自动迁移**：启动时自动等待 PostgreSQL 就绪并运行最新数据库迁移（当前到 `000018_share_node_script`）。
- **健康检查**：`./deploy/healthcheck.sh` 默认探测 `http://127.0.0.1:8080/healthz`（容器内端口），主机脚本按需设置 `HEALTHCHECK_URL` 或 `HEALTHCHECK_PORT`（例如 `18080`），支持 `ALERT_WEBHOOK_URL`。
- **数据库备份**：`BACKUP_DIR=/var/backups/haomesh ./deploy/backup.sh` 在 postgres 容器内读取其 `POSTGRES_USER`/`POSTGRES_DB` 并导出 `pg_dump -Fc`，自动清理超过 14 天的历史文件。该方式要求使用 compose 内置 `postgres`（profile `db`）；复用外部数据库时请直接对目标库执行 `pg_dump` 并备份 `NODE_SECRET_KEY`/`TENANT_IDENTITY_KEY`。
- **配置备份（面板内）**：Settings → Backup & restore 只导出品牌、订阅源（含 URL/请求头，可能含订阅密钥）、Hosts、标签规则、检测目标、分流与模板；**不包含节点、凭据、代理池、链、分享与 API Token**，不能替代数据库物理备份。

## 数据保留与分区维护

API 进程启动后及 `MAINTENANCE_INTERVAL_SEC`（默认 3600 秒）周期执行，使用 PostgreSQL advisory lock/幂等删除，容器单副本即可：

| 环境变量 | 默认 | 作用 |
|---|---|---|
| `DATA_RETENTION_DAYS` | `30` | 清理 `probe_results`、`gateway_runtime_events`、`gateway_connection_logs`、`share_access_logs`、`ingest_errors`、`detection_results`、`tier_transitions`、`gateway_usage_daily` 中早于天数的数据；`0` 关闭这些表的清理。 |
| `SNAPSHOT_RETENTION_DAYS` | `7` | 清理 `source_snapshots` 旧记录，但保留每个来源最新一条供状态展示；`0` 关闭。 |
| `PROBE_PARTITION_MONTHS_AHEAD` | `3` | 按 UTC 月自动预建 `probe_results_YYYY_MM` 分区，并把 default 分区中落入新范围的行原子迁移到新分区；`0` 只保证当月分区。 |
| `MAINTENANCE_INTERVAL_SEC` | `3600` | 维护循环周期。 |

保留策略不会删除 `node_inspections`（D-047 生命周期内保留）与加密的 `node_secrets`。升级前历史写入的 `source_snapshots.content` 明文行与旧 `raw_entry` 不会被自动改密；建议升级后按 `SNAPSHOT_RETENTION_DAYS` 清理旧快照，或手动执行 `UPDATE source_snapshots SET content=NULL WHERE content IS NOT NULL` 并轮换相关订阅链接。

## GeoIP / GeoSite（GEOIP/GEOSITE 路由规则必需）

镜像默认 `GATEWAY_GEODATA_DIR=/data/geodata`。在数据卷的 `/data/geodata` 放置 `GeoIP.dat` 与 `GeoSite.dat`（`GeoIP.dat`、`GeoSite.dat` 或小写别名均可；见 `internal/gateway/runtime/geodata.go`）。缺失时应用配置的 renderer 预检会快速失败（`runtime: geodata is required for GEOIP/GEOSITE rules`），不会让 Mihomo 在运行时自行联网下载。可用挂载方式：

```yaml
volumes:
  - ./geodata:/data/geodata:ro
```

## 通知通道

| 环境变量 | 默认 | 作用 |
|---|---|---|
| `WEBHOOK_URL` | 空 | 逗号分隔的 webhook 目标；`WEBHOOK_SECRET` 用于 `X-HaoMesh-Signature` HMAC。 |
| `WEBHOOK_EVENTS` | `*` | 订阅的事件；可用 `gateway.error`、`gateway.quota_exceeded`、`gateway.active`、`source.refresh_failed`、`share.device_blocked`、`node.bulk_deleted`。 |
| `TELEGRAM_BOT_TOKEN` / `TELEGRAM_CHAT_ID` | 空 | 同时把事件摘要发到 Telegram；两者都设置才启用，token 不会写日志。 |
| `SMTP_HOST` / `SMTP_PORT` / `SMTP_FROM` / `SMTP_USERNAME` / `SMTP_PASSWORD` / `SMTP_TLS_MODE` | 空 / 587 / — / 空 / 空 / `starttls` | 成员邀请邮件；`SMTP_HOST` 与 `SMTP_FROM` 都配置才启用，`SMTP_TLS_MODE` 可选 `starttls`、`tls`、`none`。发送失败只记日志，不影响成员创建。 |

## 端口映射与单实例边界

- `docker-compose.yml` 默认只映射 `GATEWAY_LISTEN_PORTS` = `10800-10820`；池的 `listen_addr` / `listen_port` 必须落在这个范围（或修改 compose 映射），否则外部客户端无法访问池监听端口。
- **单实例部署**：登录限流/图形验证码为进程内状态；检查队列、订阅调度、标签规则周期任务、网关 reconciler 都按单副本设计。不要横向运行多个 API/worker 容器；不要同时运行 worker 内嵌网关与独立 `cmd/gateway`。多实例租约/HA 不在 v1 范围。

## 镜像更新应用说明

- `publish-docker` 成功只代表 GHCR 有了新镜像；NAS 需重新 `pull` 并重建容器。`nas-deploy.sh` 使用 `docker compose pull` + `up -d --no-deps --force-recreate`，并校验 `/healthz`、`/readyz` 与最新迁移版本。
- `docker-compose.yml` 支持 `${HAOMESH_IMAGE:-ghcr.io/haomesh/haomesh:latest}`；可固定到 `sha-<短sha>` 或版本 tag，回滚时 agent 会把上一镜像重新打 tag 并重建，不触碰 PostgreSQL 容器与数据卷。

## 正式更名 HaoMesh

仓库内已无 `nodehub` 残留：Go module、二进制/镜像名、MCP server 与工具前缀（`haomesh_*`）、Prometheus 指标（`haomesh_*`）、响应头 `X-HaoMesh-Client`/`X-HaoMesh-Signature`、User-Agent、会话 Cookie `haomesh_session`、前端本地存储键（`haomesh-*`）、数据库名与角色全部为 HaoMesh。

不保留任何 `nodehub_*` 别名。升级时需要处理两件事：

1. **重新登录**：旧 Cookie 与会话失效，主题/语言/列偏好恢复默认（本地存储键已改名）。
2. **加密域迁移**：改名同时把信封加密的派生标签与 AAD 从 `nodehub/*` 换到 `haomesh/*`。用旧标签封存的密文（节点凭据、配置版本、池密码、订阅快照、TOTP 密钥）必须先重加密：

   ```bash
   docker compose exec -T haomesh haomesh-migrate -direction rekey
   ```

   输出形如 `rekey: node_secrets=120 ... already_current=0 undecryptable=0`。`undecryptable>0` 时命令以退出码 2 结束并列出对象 ID；这些行是用更早的密钥封存的，需要在 UI 中重新导入订阅或重新设置 TOTP。

   **不执行 rekey 的后果**：所有节点凭据无法解密，节点检查会以 `node_credentials_unavailable: no usable nodes in scope` 失败，节点详情页显示不出 IP/ASN/地理位置。
