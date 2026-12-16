# 数据库基线 squash 记录（2026-12-12）

- 原始仓库在 2026-12-12 将迁移 `000001`–`000053` 合并为单一基线 `migrations/000001_init.{up,down}.sql`（PostgreSQL 19 dump 形态），原始报告文件未随 v1.0.0 发布保留，本文件根据迁移头注释与 schema 内容补记。
- 基线包含：租户/认证、节点与凭据、来源与快照、探测与探测结果（`probe_results` 按 `probed_at` UTC 月分区，含 `2026_12`、`2027_01` 与 default 分区）、分享与访问日志、代理池/链/Hosts/路由规则/模板、检查与检查中心、网关配置版本/绑定/事件/用量/连接日志等。
- 之后追加迁移使用递增编号（当前为 `000002_data_safety_totp`：`system_settings.totp_last_step`）。运行时维护不再在 `store.Open` 执行 schema DDL；`probe_results` 未来月份分区由 API 数据维护任务自动创建并迁移 default 分区数据。
- 旧版本历史仍可通过 tag `v1.0.0` 之前的 tag（`p1-g1`…`p5-g5`）与分支查看；`main` 为独立根提交，不与旧历史存在共同祖先，不能直接 merge/cherry-pick 旧分支。
