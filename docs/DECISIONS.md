# 决策记录索引

> 说明：main 分支在 v1.0.0 发布时 squash 为单提交，原始 `docs/decisions/*` 与多数设计文档未随发布保留。本文件根据代码注释、迁移与门禁 tag 的历史提交信息重建已知决策索引，供接手与后续追溯使用；未在此列出的 D-编号表示原文已不可考。新增决策请直接追加到本文件或在 `docs/design/` 中记录并引用本索引。

| 编号 | 主题 | 现行约定（代码为准） |
|---|---|---|
| D-022 | 平台观测点 | MVP 只使用一个平台级 `vantages` 记录（`migrations/000001_init.up.sql` 平台扫描点 seed，固定 UUID，因此可重复迁移）；租户观测点保留 schema。 |
| D-031 | 控制台视觉方向 | 面板式运营控制台：浅灰蓝工作区、白色表面、单一蓝色强调、1px 分隔线、克制的圆角与阴影，明暗双主题。见 `web/README.md` 与 `web/src/index.css`。 |
| D-032 | 双语界面 | 英文为源语言，中文通过按需加载的 `web/src/i18n/zh.ts` 字典映射；UI 文案同时支持中英文切换，存储键随 HaoMesh 更名更新为 `haomesh-lang`。 |
| D-037 | 批量操作上限与原子性 | 批量节点操作（如启停）整批原子执行，单批最多 1000 个节点 ID；见 `internal/api/resources.go` `validateNodeMetadata` 附近与 `bulk_limits` 测试。 |
| D-044 | 清理历史产物 | 早期 P0–P5 压测/门禁报告与 spike 产物从仓库移除；历史只保留在 tag/旧分支 commit 中。`docs/design/p5-gateway.md` 是当前网关说明。 |
| D-047 | 检查结果保留与节点指标投影 | 每个节点最多保留一份 `node_inspections` 当前报告（生命周期内更新覆盖，不做 14 天滚动删除），另保留 `node_inspection_runs` 历史；失败运行不覆盖上次成功的 `results`。节点列表指标由最新探测与最新检查报告投影（退出 IP、国家、延迟、欺诈分、解锁指标）。执行超时与 stale 窗口在 `internal/config` 中规范化。 |
| D-048 | 节点元数据契约 | 节点 `alias`（≤128，无控制字符）与 `note`（≤128）可编辑；PATCH 至少包含一个字段。前端节点列宽/列顺序持久化。见 `internal/api/resources.go` `validateNodeMetadata`。 |
| D-050 | 数据面内核内嵌 | 网关与探测默认使用内嵌 mihomo：`GATEWAY_MIHOMO_BIN=embedded` 由 gateway 自派生 `kernel -d/-f` 子进程，`PROBE_MIHOMO_BIN=embedded` 由 worker/api/probe-sandbox 的 `kernel` 子命令承载（`internal/kernel`）。外部 mihomo 路径仍可作为回退；每池仍一进程（mihomo hub 为进程级单例）。 |
| D-051 | 节点可编辑与前置代理 | `PATCH /api/v1/nodes/{id}` 允许改协议/地址/端口/transport/security/mux/extra 与凭据；编辑在单事务内重算 `identity_hash`、`identity_version+1` 并重封 `node_secrets`，identity 冲突即回滚。`nodes.dialer_proxy_node_id` 为同租户复合外键，渲染为 `dialer-proxy`/`detour`。 |
| D-052 | 手工分组与批量操作 | `node_groups`/`node_group_members` 只用于浏览与批量操作，不参与分流；批量操作（启停/删除/可见性/信任级/国家/分组/前置代理）单批 ≤1000 原子执行，删除写 `node_deletion_audit`。 |
| D-053 | 订阅产品化 | Share 新增 `name_template`、`max_latency_ms`、`share_device_bindings`（HWID 白名单，命中才允许拉取）；输出格式扩到 stash/surfboard/loon/quantumultx/egern，`shares_format_check` 随迁移同步。 |
| D-054 | 成员管理 | 成员角色 `owner/admin/member/viewer`；`GET/POST /api/v1/members`、`PATCH/DELETE /{id}` 仅 owner/admin，禁止删自己与最后一个 owner；删除后无租户归属的 user 行一并清理。 |
| D-061 | UI 禁止直接呈现数据 ID | 页面/下拉/徽标的可见文案必须使用本地化的人类可读标签（`formatTagLabel`/`countryLabel`/`nodePrimaryLabel`/`formatLabel` 等）；原始 UUID、数据库枚举、tag 键（`cap:ai`、`anon:elite`、`role:landing`、`flag:cn_blocked` 等）只能作为 `value`、请求参数、React key 或复制载荷，不得作为标签文本。规范与评审清单见 `docs/UI-CONVENTIONS.md`，agent 入口 `AGENTS.md`。 |
| D-060 | 批量改归来源 | `POST /api/v1/nodes/bulk` 的 `sourceId` 把所选节点的 sighting 归到目标来源：其它来源的 sighting `active=false`，目标来源 upsert 并 `active=true`；不存在的来源 404。 |
| D-059 | 邀请邮件与 Goja 节点报告 | SMTP 配置后邀请成员自动发送临时密码邮件（失败不阻断创建，响应含 `inviteEmailSent`）；Goja 脚本返回 `{content, nodes}` 时同步 `NodeCount/NodeNames`，否则按内容重写不改节点集。 |
| D-057 | Mieru 与命名指标 | Mieru codec 使用 mihomo `type: mieru`，链接支持官方 `mieru://`（protobuf/base64）与 `mierus://`；命名模板新增 `{latency}`/`{fraud}`/`{unlock}`，取自 `metric_latency_ms`/`metric_fraud_score`/`metric_unlock_granted|total`，未测得为空。 |
| D-058 | 会话角色写门禁 | owner/admin 可写全部租户资源；member/viewer 仅可读并访问自助账号端点（account/TOTP/revoke-others/logout/POST login-key）；成员管理另有 owner 守卫；API token 路径继续按 scope。 |
| D-056 | Share Goja 脚本 | `shares.node_script` 可选：对渲染后的文档执行 Goja（`function transform(content)`、返回字符串或改 `content`），超时 2s，输入 64 KiB 上限，不注入 require/fs/net。 |
| D-055 | 通知通道 | Webhook 与 Telegram 双通道共用事件订阅；事件 `gateway.error/quota_exceeded/active`、`source.refresh_failed`、`share.device_blocked`、`node.bulk_deleted`；摘要不含凭据与 token。 |
| D-049 | 节点列表排序与游标 | 默认排序保持 `last_seen DESC`；新增显式排序键与分组；分页游标为新的带排序键格式，旧 `base64("<RFC3339Nano>|<uuid>")` 游标只在兼容路径接受。见 `internal/store/node_list.go`。 |

## 历史门禁状态（来自 tag 提交说明）

- `p1-g1`：P1 完成，G1 条件通过（远程 CI 待跑）。
- `p2-g2`：G2 PASS（100k 导入/查询 p95/UI 虚拟化）。
- `p3-g3`：G3 **CONDITIONAL PASS**（2026-12-03）：1k soak 只跑到约 11h40m（未完成 24h）、出现一次 60s 队列延迟样本、缺少真实公网 T3/T4 成功样本。
- `p4-g4`：P4 PASS（分享、代理池、链式代理、Hosts、标签规则）。
- `p5-g5`：P5 PASS（网关运行时、路由、热重载、配额与负载冒烟）；当时列出的“每连接日志/指标、GeoIP/GeoSite/链目标、配额 PATCH”后续提交已补齐，G3 24h soak 仍是未闭环项。
- `v1.0.0`：正式更名 HaoMesh 并作为发布基线。
- `v1.1.0`：检测中心拆分为管理/日志/目标三个视图；检测项目默认不选并改为下拉多选；移除防风控并发策略与范围筛选卡片；修复登录验证码限流串用密码配额、`tag:` 前缀导致标签过滤为空、加密域标签随更名失效（一次性 rekey）；节点详情重构为对话框；内置 356 条分流分类规则与开箱默认配置。

## 后续决策补充（本次接手变更）

- **正式更名 HaoMesh**：Go module 改为 `haomesh`；Cookie/本地存储键/MCP 工具前缀/Prometheus 指标/签名头/User-Agent 全部由 NodeHub 切换为 HaoMesh。旧会话、语言/主题偏好和依赖旧指标的监控面板需要重新配置（不保留旧别名，避免两套命名并存）。
- **数据安全基线**：`source_snapshots.content` 不再写明文（只保存在 `content_ref` 的 AES-GCM 信封中），`sightings.raw_entry` 与 `ingest_errors.raw_entry` 对凭据字段做脱敏；`DATA_RETENTION_DAYS`/`SNAPSHOT_RETENTION_DAYS` 定时清理；`probe_results` 由 API 进程按 UTC 月自动预建分区（`PROBE_PARTITION_MONTHS_AHEAD`）。
- **TOTP 防重放**：`system_settings.totp_last_step` 记录已消费的时间步，`VerifyTOTPCode` 在事务内 `FOR UPDATE` 校验并递增；关闭 TOTP 时必须提供有效验证码（见 migration `000002_data_safety_totp`）。
- **失联检测计划入口移除**：删除未暴露创建入口的 `GET /api/v1/detection-plans`、`POST /api/v1/detection-plans/{id}/run`、`GET /api/v1/nodes/{id}/detection-results`、worker 计划调度器与前端 API 函数；保留 `detection_target_configs`（检查目标目录）与检查中心作为唯一检查工作流。历史 `detection_plans` / `detection_results` 表仅作为旧 schema 保留，不再写入。
- **部署边界**：仍为单实例语义（登录限流/验证码、检查队列、网关 reconciler、订阅调度均为进程内状态）；不支持横向扩容。详见 `docs/design/p5-gateway.md` 与 `deploy/README.md`。
- **来源开关与节点管理可见性**：`sources.enabled` 在[来源]列表每行可开关（`PATCH /api/v1/sources/{id}` 的 `enabled`）。关闭后该来源不再被调度/刷新，且仅由它提供的节点（含已失效的历史 sighting）不出现在[节点管理]——列表、统计、分面、分组统一使用 `internal/store/node_list.go` 的可见性谓词；仍被其他启用来源关联的节点、无所属来源的节点保持可见，重新开启即恢复。
- **透明代理独立成类**：来源分类新增 `transparent`（迁移 `000005_source_category_transparent`，节点派生分类、`srccat:transparent` 查询、API/MCP 校验同步支持），多来源节点的分类优先级把 `transparent` 排在最后，与高匿免费节点不混类。[来源]页签改为互斥的 订阅 / 自部署 / 打野（`public_free`+`wild`）/ 透明 / 全部；[节点管理]资产视角与来源分类筛选新增透明池（`srccat:transparent`），不复用免费池视角。
- **内置定时检测策略**：默认租户的定时表为空时，bootstrap（`ensureBuiltinDefaults`，检测中心定时列表也会触发）写入 5 条内置定时检测，全部默认关闭（`enabled=false`、`next_run_at=NULL`，不会自动跑）：节点延迟巡检（`connectivity`，每 6 小时，`enabled:true`）、AI 解锁复检（`ai_unlock`，每 12 小时，`enabled:true`）、出口画像巡检（`ip_properties`+`geolocation`+`multi_geo`+`local_network`，每 24 小时，`enabled:true`）、打野池深度巡检（`connectivity`+`cloudflare`+`cdn_hit`，每 12 小时，`enabled:true AND (srccat:public_free OR srccat:wild)`）、透明池延迟巡检（`connectivity`，每 24 小时，`enabled:true AND srccat:transparent`）。租户已有任意定时即不再写入；定义与校验见 `internal/api/builtin_schedules.go`、`builtin_schedules_test.go`。
