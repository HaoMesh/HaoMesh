# HaoMesh NAS Agent — 一键部署 / 排错 / 回滚

`deploy-nas.yml` + `deploy/nas-agent/nas-deploy.sh` 让 **GitHub Actions 免费工作流** 在 NAS 本机执行部署；无需公网入站端口，部署/诊断产物全部走 GitHub Actions artifact 和 job summary。任何有仓库权限的智能体（或你用 `gh` / curl 调 GitHub API）都可以一键触发并读取排错结果。

## 1. 一次性准备（只在 NAS 上做一次）

1. 确认 NAS 部署目录（包含 `docker-compose.yml` 和 `.env`），例如 `/volume1/docker/haomesh`。
   建议使用本仓库最新 `docker-compose.yml`（支持 `HAOMESH_IMAGE` 固定标签/回滚）。
2. 在能运行 `docker` 的 NAS 用户下安装 GitHub Actions self-hosted runner（官方 linux-x64/arm64 runner，仅主动出站 HTTPS）：

   ```bash
   export GITHUB_TOKEN=<具有 repo/actions 权限的 PAT>   # 不要写进仓库
   export HAOMESH_NAS_DIR=/volume1/docker/haomesh
   bash setup-runner.sh
   ```

   脚本会从 GitHub 下载官方 runner、注册标签 `haomesh-nas`、配置目录 `~/actions-runner-haomesh`。有 systemd 的 NAS 可装为服务；群晖等无 systemd 的 NAS 用计划任务/`nohup ./run.sh &` 持久化运行（脚本会打印命令）。
   - runner 用户必须能执行 `docker`（`docker info` 正常）；如权限不足先加入 docker 组。
   - self-hosted runner 任务 **不消耗 GitHub 托管分钟数**；仓库公开时 GitHub-hosted 的构建/CI 也免费，私有仓库使用 2,000 分钟/月额度。
3. 在 GitHub 仓库 `Settings → Secrets and variables → Actions → Variables` 设置：

   | 变量 | 示例 | 说明 |
   |---|---|---|
   | `HAOMESH_NAS_DIR` | `/volume1/docker/haomesh` | NAS 上 compose + .env 所在目录（runner 可读可写） |
   | `HAOMESH_COMPOSE_FILE` | `docker-compose.yml` | 可选 |
   | `HAOMESH_ENV_FILE` | `.env` | 可选 |
   | `HAOMESH_SERVICE` | `haomesh` | 可选，compose 中 app 服务名 |
   | `HAOMESH_IMAGE` | `ghcr.io/haomesh/haomesh:latest` | 可选，固定镜像；默认最新 latest |
   | `HAOMESH_AUTO_DEPLOY` | `true` | 可选；`publish-docker` 成功后自动部署 main 最新镜像。不设则仅手动 `workflow_dispatch` |

> 旧版 NAS compose 若仍把 `image:` 写死为 `ghcr.io/haomesh/haomesh:latest` 也可正常工作：agent 会 `docker compose pull` 后 `up -d --no-deps --force-recreate`，并支持回滚到上一个 image ID。建议同步换成带 `${HAOMESH_IMAGE:-ghcr.io/haomesh/haomesh:latest}` 的模板以支持固定 tag。

## 2. 一键操作

GitHub UI：`Actions → deploy-nas → Run workflow`，选择 `action`：

- `deploy`（默认）：`docker compose pull` → 强制重建 app 容器 → 等待 `/healthz` + `/readyz` → 校验 `haomesh-migrate -direction version` 等于仓库最新迁移（且非 dirty）→ 不健康/迁移不匹配时自动回滚到上一镜像并收集诊断。
- `diagnose`：只读收集容器状态、healthz/readyz、日志、迁移版本、镜像/重启次数、geodata/磁盘信息到 artifact。
- `rollback`：使用上次 `deploy` 保存的上一镜像 ID 回滚并等待健康。

每次运行 summary 写入 job summary；诊断日志 artifact 名 `nas-diagnostics-<run_id>-<run_attempt>`（保留 14 天）。`deploy` 失败也会上传诊断并自动尝试回滚。

### 智能体 / 脚本一键触发（无需界面）

Agent 需要仓库权限的 token（`actions:write`，不要把 token 写入日志或仓库）：

```bash
# 触发
curl -fsSL -X POST \
  -H "Authorization: Bearer $GITHUB_TOKEN" \
  -H "Accept: application/vnd.github+json" \
  -H "X-GitHub-Api-Version: 2022-11-28" \
  "https://api.github.com/repos/HaoMesh/HaoMesh/actions/workflows/deploy-nas.yml/dispatches" \
  -d '{"ref":"main","inputs":{"action":"deploy"}}'

# 查看最近一次运行
curl -fsSL -H "Authorization: Bearer $GITHUB_TOKEN" \
  "https://api.github.com/repos/HaoMesh/HaoMesh/actions/workflows/deploy-nas.yml/runs?per_page=1"

# 下载诊断 artifact（列出后按 archive_download_url 下载 zip）
curl -fsSL -H "Authorization: Bearer $GITHUB_TOKEN" \
  "https://api.github.com/repos/HaoMesh/HaoMesh/actions/runs/<run_id>/artifacts"
```

如果安装了 `gh` CLI 则更短：`gh workflow run deploy-nas.yml -f action=deploy`，`gh run watch`，失败时 `gh run download <run_id> -n nas-diagnostics-<run_id>-1`。

**智能体排错闭环**：

1. dispatch `action=deploy` → 轮询 workflow run 结论。
2. 成功：核对 job summary 的 health/migration/image，结束。
3. 失败：下载 `nas-diagnostics-*` artifact，阅读 `context.txt`（容器状态/日志/health/迁移/最后镜像引用）；按错误修复代码并提交 → 等 `publish-docker` 完成 → 再 dispatch deploy。
4. 新版本回归且需立即恢复：dispatch `action=rollback`（或重新部署上一个 `ghcr.io/haomesh/haomesh@sha256:...`/tag）；确认 summary 中 `Rollback=succeeded`。
5. 只需要现场信息时 dispatch `action=diagnose`，读取 artifact 的 `context.txt` + `metadata.txt`。

## 3. 本次“更新不能直接应用”的常见原因

- **GHCR 没有新镜像**：`publish-docker` 只在 `main` push/tag/手动触发时发布；本地未提交/未 push 时 NAS `docker compose pull` 只能拿到旧 `latest`。本仓库修复已提交并触发构建，之后 `deploy-nas` 才可应用新版本。
- **容器未重建**：仅 `docker compose pull` 不会替换旧容器；agent 使用 `up -d --no-deps --force-recreate`。
- **迁移/启动失败**：入口脚本自动迁移时若失败容器会反复重启；`diagnose` 会收集 `haomesh-migrate -direction version`、日志和 health，deploy 失败会校验期望迁移号并自动回滚。
- **旧 compose 硬编码镜像/缺 env**：建议采用新 `docker-compose.yml`（`HAOMESH_IMAGE`、`GATEWAY_GEODATA_DIR`、单实例提示）；临时仍可使用旧 compose，agent 通过本地 image ID 记录回滚。
- **本地命令直接操作 NAS（不走 GitHub）**：

  ```bash
  cd /volume1/docker/haomesh
  export HAOMESH_NAS_DIR=$PWD HAOMESH_EXPECTED_MIGRATION=2
  GITHUB_TOKEN=... bash nas-deploy.sh deploy      # 或 diagnose / rollback
  ```

  该方式需要已在 NAS 上 `docker login ghcr.io`（私有包时）及仓库脚本副本。

## 4. 安全边界

- runner 只需出站访问 GitHub/GHCR；不要为 runner 开公网入站端口。
- 工作流只在 `main` push（`publish-docker` 成功且 `HAOMESH_AUTO_DEPLOY=true`）或人工 `workflow_dispatch` 时执行，不响应 PR。
- 诊断 artifact 会做基本凭据掩码（DB URL、token/key/password 字段、Authorization），但日志可能含业务信息；artifact 仅仓库成员可见。不要上传 `.env` 或 `docker compose config` 输出。
- `setup-runner.sh` 使用一次性 registration token 注册，不在磁盘保存 PAT；GitHub token 保存在 `~/.docker/config.json`（若 `docker login`）或 runner 凭据目录，请限制 NAS 文件权限。
