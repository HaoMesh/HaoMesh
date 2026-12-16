# HaoMesh NAS 部署 Agent — 一键部署 / 排错 / 回滚

架构前提：**开发机（本机）是开发与部署发起端，NAS 只是拉取镜像运行的生产环境**。因此不要求在 NAS 上安装 GitHub Actions runner，也不要求 NAS 暴露入站端口。

- **GitHub Actions（免费额度）**：只负责 CI 与构建多架构镜像推送到 GHCR（`ci.yml`、`docker.yml`）。
- **部署发起端（开发机 / 智能体 / 你的终端）**：通过 SSH 在 NAS 上执行 `deploy/nas-agent/nas-deploy.sh`，完成 `pull → up → 健康检查 → 迁移校验 → 失败自动回滚 → 诊断收集`。
- **`deploy-nas.yml`**：可选。仅在你想用 GitHub Actions 记录部署运行/产物时才需要，且必须有一个能访问 NAS 的 runner（自建在局域网机器上，**不要装在 NAS**）。默认不参与日常部署。

## 1. NAS 侧前置条件（一次性）

1. 部署目录，例如 `/opt/haomesh`，包含 `docker-compose.yml` 与 `.env`。
2. 运行用户能执行 `docker`（`docker info` 正常）。
3. 允许开发机 SSH 登录（推荐密钥登录）。NAS 无需任何入站 Web 端口暴露给公网。

建议的 compose 关键行（支持固定/回滚镜像）：

```yaml
services:
  haomesh:
    image: ${HAOMESH_IMAGE:-ghcr.io/haomesh/haomesh:latest}
```

> 旧 compose 把 `image:` 写死也能部署：脚本会 `docker compose pull` 后强制重建，并支持按上一 image ID 回滚。

## 2. 一键部署（开发机执行）

```bash
# 环境变量（或写进 shell profile / CI secret）
export HAOMESH_NAS_HOST=192.168.5.105
export HAOMESH_NAS_PORT=56180
export HAOMESH_NAS_USER=zaoss
export HAOMESH_NAS_DIR=/opt/haomesh
export HAOMESH_SSH_KEY=~/.ssh/haomesh_nas        # 私钥路径，勿提交仓库
export HAOMESH_REGISTRY_PROXY=http://127.0.0.1:7890  # 可选：NAS 上可达的 HTTP 代理

bash scripts/haomesh-nas deploy      # 部署 + 健康检查 + 迁移校验
bash scripts/haomesh-nas diagnose    # 只读诊断，输出到 ./haomesh-diag-<时间>
bash scripts/haomesh-nas rollback    # 回滚到上次部署前的镜像
```

`scripts/haomesh-nas` 会把 `deploy/nas-agent/nas-deploy.sh` 通过 SSH 流式传到 NAS 执行，并把诊断产物拉回本地；失败时退出码非 0 且打印可复制的诊断路径。

环境变量：

| 变量 | 默认 | 说明 |
|---|---|---|
| `HAOMESH_NAS_HOST` | 必填 | NAS 地址 |
| `HAOMESH_NAS_PORT` | `22` | SSH 端口 |
| `HAOMESH_NAS_USER` | 必填 | SSH 用户（需能跑 docker） |
| `HAOMESH_SSH_KEY` | — | 私钥路径；不设则用 ssh-agent/默认密钥 |
| `HAOMESH_NAS_DIR` | `/opt/haomesh` | compose + `.env` 目录 |
| `HAOMESH_IMAGE` | compose 默认 | 固定镜像 tag（如 `sha-ee7b3ae`） |
| `HAOMESH_HEALTH_TIMEOUT` | `180` | 部署后健康等待秒数 |
| `HAOMESH_ROLLBACK_TIMEOUT` | `90` | 回滚后健康等待秒数 |
| `HAOMESH_REGISTRY_PROXY` | — | 可选 HTTP 代理，如 `http://127.0.0.1:7890`；设置后 `docker compose pull` 经该代理拉取镜像 |

### 镜像拉取很慢或卡在 `Pulling fs layer 0B`

国内网络常见：GHCR 的 manifest API 秒回，但 blob 层（真正的镜像数据）被限速或阻断（`Pulling fs layer 0B` 长时间不动）。Docker CLI 会读取 `HTTPS_PROXY` 环境变量来处理 registry 流量，因此设置：

```bash
export HAOMESH_REGISTRY_PROXY=http://127.0.0.1:7890
bash scripts/haomesh-nas deploy
```

即可经代理拉取。**不需要改 `/etc/docker/daemon.json`，也不需要重启 Docker**，NAS 上其它容器不受影响。

探测可用代理：`ss -ltnp | grep -E ':(7890|1080|8080)'`，或测试 `curl -x http://127.0.0.1:7890 -sS -o /dev/null -w '%{http_code}\n' https://ghcr.io/v2/`（返回 401 即通）。

## 3. 智能体一键闭环

给智能体（Claude Code / Codex / 其他）的固定流程：

1. 修改代码 → 提交推送 `main`。
2. 等待 `ci` + `publish-docker` 成功（GitHub API 查询 run 状态；`publish-docker` 会产出 `sha-<短sha>` 不可变标签）。
3. 执行 `bash scripts/haomesh-nas deploy`（可固定 `HAOMESH_IMAGE=ghcr.io/haomesh/haomesh:sha-<短sha>` 保证幂等）。
4. 失败时读取脚本打印的诊断目录（容器状态、healthz/readyz、迁移版本、日志尾部），定位后修复并重跑步骤 1–3。
5. 无法修复则 `bash scripts/haomesh-nas rollback`。

诊断与凭据：脚本对日志做基本掩码（数据库 URL 密码、`*_KEY`、token）；诊断目录默认不写入仓库，请勿提交。

## 4. 可选的 GitHub Actions 记录（非必需）

`deploy-nas.yml` 保留给“想在 GitHub 上留部署记录”的场景。它要求 `runs-on: [self-hosted, haomesh-nas]` 的 runner，且该 runner **必须能访问 NAS 与 Docker**——通常放在局域网内的开发机/跳板机，而不是 NAS 本身。未配置 `HAOMESH_AUTO_DEPLOY=true` 时它不会自动运行。

## 5. 常见问题

- **`haomesh-migrate` 报 `TENANT_IDENTITY_KEY is required`**：镜像内密钥持久化在 `/data/.haomesh-secrets`；脚本已自动 source 该文件再执行迁移查询。
- **拉取镜像慢**：GHCR 通常可用；如超时可在 NAS 配置 registry mirror 或提前 `docker pull` 目标 tag。
- **端口映射**：代理池端口必须落在 `GATEWAY_LISTEN_PORTS` 映射范围内（默认 `10800-10820`）。
- **GEOIP/GEOSITE 规则预检失败**：把 `GeoIP.dat` / `GeoSite.dat` 放进数据卷 `/data/geodata`。
