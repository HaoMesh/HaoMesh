# 吸收 sublinkPro 的节点层能力（HaoMesh 路线）

## 结论

不合并代码库，**吸收能力**：sublinkPro 的节点台账/编辑/分组/订阅产品化能力，做成 HaoMesh
的原生模块。原因：两边节点模型不同（HaoMesh 是规范化对象 + 信封加密凭据，sublinkPro 是
link 字符串），但 HaoMesh 的 `internal/protocol` 已经是两者之间的转换层——导入 link →
canonical node，导出 canonical → link/Clash/sing-box。所以不需要"中间同步服务"。

## 已有能力核对（避免重复建设）

| 能力 | HaoMesh 现状 |
| --- | --- |
| 订阅定时/间隔 | `sources.refresh_interval_sec` + `schedule_enabled` + 内置调度 |
| UA / 自定义头 | `sources.user_agent`、`sources.headers` |
| 代理下载 | `sources.proxy_node_id` |
| 流量/到期解析 | `parse_usage`、`quota_bytes`、`expires_at` |
| 更新后自动检测 | `sources.recheck_after_refresh` |
| 源级过滤/改名/去重/唯一名/国家回填 | `name_filter`/`name_exclude`/`protocol_allow|deny`/`name_replacements`/`unique_names`/`auto_country` + backfill API |
| 分享设备限制 | `shares.max_devices` + `shareDeviceHash`（24h 设备哈希上限，非 HWID） |
| 访问统计 / 二维码 | `share_access_logs`、`share-qr-panel.tsx` |
| 多用户 | `tenant_members` 有 owner/admin/member/viewer + invited/disabled；成员管理 API + Settings「Members」页已做（无邀请邮件；其余 API 尚未按角色鉴权） |
| 巡检规模 | 单任务 `MaxInspectionJobNodes = 50000`；滚动巡检 wave 5000 |
| 协议编解码 | SS/SS2022、VMess、VLESS、Trojan、Hysteria2、TUIC、AnyTLS、HTTP、SOCKS5（9 个） |

## 真正的缺口（按价值排序）

1. **节点字段编辑**：现在只能改 enabled/alias/note。需要能改 protocol/server/port +
   transport/security/mux/extra 字段与凭据，并且能够回写 link。
2. **手工分组**：只有命名空间标签 + 规则表达式，没有"人工组织层"（分组、组内排序、
   机场排序）。
3. **批量操作**：只有批量启停与标签规则；缺批量删除、改分组、改前置代理、改来源、
   改国家、改可见性/信任级。
4. **协议广度**：缺 SSR、Snell、WireGuard、SSH、Naive、ShadowTLS、Mieru、Hysteria v1、
   MASQUE、Sudoku、OpenVPN。
5. **订阅产品化细节**：命名变量（国旗/延迟/欺诈分/解锁标记）、HWID 白名单、
   Sub-Store 兼容格式（Loon/Egern/QuanX/Surfboard）、Cron 表达式。

## 数据模型映射

- canonical 为准：`nodes(protocol, server, port, transport, security, mux, extra)` +
  `node_secrets`（AES-256-GCM 信封）。
- 原始链接：`sightings.raw_entry`（已脱敏）保留来源原文；导出 link 由 `protocol.Codec.Render`
  生成，无需再存一份 link 字符串。
- 节点编辑流程：校验字段 → 重算 `identity_hash`/`identity_version` → 重封 `node_secrets`
  → 更新行；复用 `internal/credential` 与 `cmd/migrate -direction rekey` 的既有边界。
- 手工分组：新增
  - `node_groups(id, tenant_id, name, color, sort_order, created_at)`
  - `node_group_members(tenant_id, group_id, node_id, position)`
  与标签并存：标签用于规则/池/策略组选择，分组只用于人工浏览与批量操作。
- 批量操作：扩展现有 `PATCH /api/v1/nodes/bulk`（现在只有 enabled）为
  `enabled | delete | groupId | prependProxyNodeId | country | visibility | trustClass | tags±`。
- 协议扩展（按 mihomo 内核可用性排序）：SSR → Snell → WireGuard → SSH → ShadowTLS →
  Hysteria v1 → Mieru →（MASQUE/Sudoku/OpenVPN 低优先，内核支持有限）。

## 分期

- **P0**（节点层基础）：节点字段编辑（含凭据重封/identity 重算）、`node_groups` 迁移 +
  API + UI、批量删除/分组/前置/国家/可见性。
- **P1**（协议与保真）：新增 codec；Clash 未建模字段（XHTTP、REALITY 细节、插件参数等）
  存入 `nodes.extra` 并在 RenderClash 原样带回（sublink 的 ClashExtra 思路）。
- **P2**（订阅产品化）：命名变量引擎、HWID 白名单、Sub-Store 兼容格式、Cron 表达式。
- **P3**（运营面）：TG Bot、Webhooks 扩展（已有 `internal/notify/webhook.go`）、Goja 脚本、
  成员管理 UI 与角色权限细化。

## 不吸收

- **SQLite 单文件部署**：HaoMesh 已按 Postgres（分区表、游标分页、租户约束）建模，
  换库成本高、收益低；部署侧更适合提供"带 Postgres 的单机包"。
- **直接 merge 代码库**：两套 DDD 边界（credential/envelope、netguard、租户）
  冲突大；按模块移植成本更低、可回归。

## 落地进度（本次无人值守推进）

| 阶段 | 内容 | 状态 |
| --- | --- | --- |
| 数据面 | `internal/kernel` + gateway/engine runtime `embedded`，`PROBE_MIHOMO_BIN`/`GATEWAY_MIHOMO_BIN` 默认内嵌 | 完成 |
| P0 节点层 | 节点字段编辑（identity 重算 + 凭据重封）、`node_groups`、批量编辑/删除、前置代理 `dialer_proxy_node_id` | 完成 |
| P1 协议 | SSR、SSH、Hysteria v1、Snell、WireGuard、NaiveProxy、ShadowTLS、Mieru（链接 + mihomo 往返） | 完成 |
| P2 订阅产品化 | `name_template`（含 `{latency}/{fraud}/{unlock}`）、`max_latency_ms`、`share_device_bindings`、Cron 刷新、Stash/Surfboard/Loon/Quantumult X/Egern 原生格式 | 完成 |
| P3 运营面 | Telegram 通道、Webhook 事件扩展、成员管理（列表/邀请/改角色状态/删除） | 完成 |
| P3 补充 | Share Goja 后处理脚本（`node_script`，迁移 000018） | 完成 |
| P3 补充 | 会话角色写门禁：owner/admin 全量；member/viewer 只读租户 + 自助账号端点 | 完成 |
| P3 补充 | 邀请邮件（SMTP）、Goja `{content, nodes}` 报告与 NodeCount 重算、批量改归来源、标签增删 | 完成 |
| 未做 | Sub-Store sidecar 兼容（标准订阅输入/输出已可互通，独立 sidecar 未做） | 待定 |

关键迁移：`000010_node_groups`、`000011_share_name_template`、`000012_share_device_bindings`、`000013_node_dialer_proxy`、`000014_source_refresh_cron`、`000015_share_format_aliases`、`000016_share_format_quantumultx`、`000017_share_format_egern`、`000018_share_node_script`。
