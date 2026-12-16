# HaoMesh 运维脚本说明

生产部署无需克隆代码库，直接在部署目录放置 `docker-compose.yml` 与 `.env` 拉取 `ghcr.io/haomesh/haomesh:latest` 即可（内容见根目录 [README.md](../README.md)）。

- **自动密钥初始化**：首次启动若未指定 `TENANT_IDENTITY_KEY` 与 `NODE_SECRET_KEY`，[`entrypoint.sh`](./entrypoint.sh) 会在 `/data/.haomesh-secrets` 自动生成随机 64 位 hex 密钥并持久化。
- **自动迁移**：启动时自动等待 PostgreSQL 就绪并运行最新数据库迁移。
- **健康检查**：`./deploy/healthcheck.sh` 探测 `/healthz`，支持通过 `ALERT_WEBHOOK_URL` 推送失败告警。
- **数据库备份**：`BACKUP_DIR=/var/backups/haomesh ./deploy/backup.sh` 导出 `pg_dump -Fc` 备份并自动清理超过 14 天的历史文件。
