# 来源健康（Source Health）

实现位于 `internal/ingest/health.go`（纯函数）与 `internal/ingest/fetch.go` / `scheduler.go`；持久状态是 `sources` 表上的刷新字段，不另建健康快照表。

## 1. 刷新状态字段

- `last_fetch_at`：最近一次尝试（成功或失败）。
- `last_success_at`：最近一次成功导入（含 304 Not Modified 视为成功）。
- `consecutive_failures`：连续失败次数，成功/304 清零。
- `last_error`：最近错误（脱敏、限长、清洗控制字符）。
- `schedule_enabled`：是否由调度器自动刷新；手动刷新不受 `schedule_enabled` 限制，但仍受 15 秒手动冷却。
- `etag` / `last_modified`：条件请求头，304 写入 `not_modified` 快照并更新 `last_success_at`，不重新导入节点。
- 配额/到期：`quota_bytes`、`used_bytes`、`expires_at` 从响应头解析，供 UI 展示与到期提示。

## 2. 失败与退避

- 失败写入 `source_snapshots`（`fetch_error`/`parse_error`）并更新来源健康字段；每个失败条目单独进入 `ingest_errors`（`raw_entry` 凭据脱敏），不因单条坏数据回滚整个来源。
- 连续失败按退避间隔拉长下次调度；手动刷新与定时刷新共用 `RefreshSourceWithTrigger`，定时刷新可绕过 15 秒手动冷却并忽略软暂停。
- 自动刷新再次成功时清零 `consecutive_failures`，恢复调度。
- 所有来源正文在 `source_snapshots.content_ref` 中加密保存，`content` 不再写明文；内容清洗（NUL/非法 UTF-8）仅发生在 DB/存储边界，解析仍使用原始正文，避免一条坏字节导致整源回滚。

## 3. UI 健康分档

`web/src/lib/node-format.ts` 与来源页面按设计约定分档（§3.4）：最近成功距今 **≤3 天**为关键（critical），**≤14 天**为警告（warning），更久或从未成功为未知/异常。`FetchSuccessRate24h` 由最近 24 小时快照状态计算，用于源健康条与概览页。

## 4. 与数据保留的关系

- `source_snapshots` 保留每来源最新一条（供状态/计数展示），其余按 `SNAPSHOT_RETENTION_DAYS`（默认 7 天）清理；`ingest_errors` 按 `DATA_RETENTION_DAYS`（默认 30 天）清理。
- 保留清理由 API 进程周期任务执行，不依赖 worker；`MAINTENANCE_INTERVAL_SEC` 控制周期。
