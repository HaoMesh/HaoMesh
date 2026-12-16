# 检查中心（Inspection Center）

## 1. 组成

- **检查项**：见 `docs/design/node-inspection.md`；请求的检查 ID 先在 API 层经 `model.NormalizeInspectionChecks` 去重并限定为 1–10 项，未知 ID 在发起任何网络请求前拒绝。
- **单节点检查**：`node_inspections`（每节点一份当前报告，覆盖式更新）与 `node_inspection_runs`（运行历史，保留每次结果/失败状态）。
- **批量任务**：`inspection_jobs` + `inspection_job_items`。节点集合通过显式 `nodeIds` 或查询表达式 `scope` 二选一解析；最多 5000 个节点，最多 20 个活动任务。
- **周期计划**：`inspection_schedules`（最小间隔 300 秒、名称租户内大小写不敏感唯一），到期自动创建任务。
- **策略**：`inspection_policies`（租户级）控制付费订阅串行防风控/免费并发、严格连通性校验、Google 验证 URL、Cloudflare 载荷 URL 与预设方案（`balanced-anti-risk`、`subs-check-fast`、`sublinkpro-conservative`）。

## 2. 执行模型

- 队列运行在 **API 进程**（`api.StartInspectionQueue`），使用数据库行锁领取 `inspection_job_items`；同一租户同一时间最多一个活动运行；付费订阅节点严格单节点串行（`PaidConcurrency=1`、`PaidIntervalMs`），免费节点按策略并发。
- 每个节点会话启动短生命周期 Mihomo（或测试注入的 engine），检查引擎按请求并发度运行各检查，共享一个会话；会话结束清理临时目录。
- 节点已经有一份进行中的检查（`node_inspections` 状态 pending/running 且未过期，默认 `INSPECTION_STALE_SEC=900`）时任务项标记 skipped，避免重叠。
- 任务项执行结果写入 `node_inspections`、`node_inspection_runs` 并更新节点指标和标签；失败运行仅更新运行历史状态，保留上次成功报告（D-047）。
- 单节点“立即检查”按钮创建一个只包含该节点的任务（不在 API 请求内同步执行长任务），前端轮询任务状态后刷新结果。

## 3. 配置

`INSPECTION_CONCURRENCY`、`INSPECTION_TIMEOUT_SEC`、`INSPECTION_STALE_SEC`、`INSPECTION_EXEC_TIMEOUT_SEC`、`INSPECTION_TARGETS_JSON`、`INSPECTION_AI_PROVIDERS_JSON`。`INSPECTION_TARGETS_JSON` 键为 check id（另有 `multi_geo`/`connectivity`/`cdn`/`webrtc`/`dns`/`local_network`/`cloudflare` 等历史键），值为 URL 数组；URL 必须是 http/https，运行时仍受检查引擎白名单与 netguard 校验。`ip_profile` 检测目标选中后会自动追加内置富化源（见 `docs/design/node-inspection.md §2`）。

## 4. 单实例边界

队列领取、过期清理与计划触发均依赖数据库锁，但调度器与节点并发协调仍以单 API 实例为设计前提；本版本不支持多 API 副本同时跑队列（见 `docs/DECISIONS.md` 与 `deploy/README.md`）。`cmd/worker` 不执行检查任务。
