# 能力矩阵（以当前代码为准）

标记：✅ 已实现并有测试覆盖；🟡 已实现但有部署前提/条件；⚠️ 已知边界（见遗留问题）。

## 资产与导入

| 能力 | 状态 | 说明 |
|---|---|---|
| 订阅 URL / 手动 / API 源 | ✅ | 定时刷新（固定间隔或 5 字段 Cron，UTC）、手动刷新 15s 冷却、失败退避与软暂停、ETag/Last-Modified 条件请求、流量/到期配额解析。 |
| 格式 | ✅ | 分享链接、base64 订阅、Clash/Mihomo YAML、sing-box JSON、V2Ray/通用链接、SIP008、HTTP 代理行等。 |
| 协议 | ✅ | SS/SS2022、SSR、VMess、VLESS、Trojan、Hysteria/Hysteria2、TUIC、AnyTLS、Snell、SSH、WireGuard、NaiveProxy、ShadowTLS、Mieru、HTTP、SOCKS5；每条 codec 覆盖链接/Clash（或 sing-box）解析与渲染。 |
| 清洗与分类 | ✅ | 名称正则替换、协议白/黑名单、来源分类、标签规则、国家推断、可见性/信任等级。 |
| 节点查询 | ✅ | `proto:`、`country:`、`tag:`、`vis:`、`trust:`、`tier:`、`src:`、`group:`（手工分组）等表达式（AND/OR/NOT/括号/范围）与游标分页。 |
| 节点字段编辑 | ✅ | `PATCH /api/v1/nodes/{id}` 可改协议/地址/端口/transport/security/mux/extra 与凭据（只写不读）；事务内重算 identity 并重封 `node_secrets`。 |
| 手工分组 | ✅ | `node_groups` + `node_group_members`，CRUD/成员 API/UI；`group:<uuid>` 查询与「查看成员」入口。 |
| 批量操作 | ✅ | 批量启停、删除（写 `node_deletion_audit`）、改可见性/信任级/国家、加入分组、设置前置代理、改归来源（sighting 迁移）、标签增删；单批 ≤1000 原子执行（标签在节点更新后应用）。 |
| 前置代理 | ✅ | `nodes.dialer_proxy_node_id` 指向同租户上游节点，渲染为 Clash `dialer-proxy` / sing-box `detour`。 |
| 快照与原始条目安全 | ✅ | 订阅正文信封加密存 `content_ref`；`raw_entry` 凭据脱敏；`content` 不再写明文（旧历史行需升级清理）。 |
| 来源启停开关 | ✅ | 来源列表行内开关切换 `enabled`；停用的来源不参与调度/刷新，且仅由其提供的节点不出现在节点管理（列表/统计/分面/分组一致），重新启用即恢复。 |
| 透明代理独立分类 | ✅ | `transparent` 来源分类与 `srccat:transparent`；来源页签 订阅/自部署/打野/透明 互斥分桶；节点管理新增透明池视角与分类筛选，不与高匿免费池混类。 |
| 数据保留 | ✅ | `DATA_RETENTION_DAYS`（默认 30）清理日志/探测/访问记录；`SNAPSHOT_RETENTION_DAYS`（默认 7）清理旧快照并保留每源最新一条；`MAINTENANCE_INTERVAL_SEC` 定时执行。 |

## 探测与分级

| 能力 | 状态 | 说明 |
|---|---|---|
| L0 入口探测 | ✅ | DNS/TCP，netguard 约束。 |
| L1/L2/L3 探测 | 🟡 | 默认 `PROBE_MIHOMO_BIN=embedded`，由 worker 自身 `kernel` 子命令内嵌 mihomo 执行，无需外部二进制；L3 仍需 `PROBE_L3_ENABLED=true`，T3/T4 走 `probe-sandbox`（compose 默认不启动，按设计跳过）。 |
| 分级状态机 | ✅ | 72h/7d 窗口、失败时长、预算/不测速/隔离位置策略，写入 `tier_transitions`。 |
| probe_results 分区 | ✅ | API 启动与周期维护按 UTC 月自动创建未来分区（默认提前 3 个月），并把 default 分区内未来月份的行原子迁入新分区。 |

## 节点检查（ip.cx 风格）

| 能力 | 状态 | 说明 |
|---|---|---|
| 出口 IP 画像 `ip_properties` | ✅ | 多源合并：ippure（fraudScore、住宅/广播/原生判定）、ip-api（proxy/mobile/hosting）、ipwho.is（ASN/ISP/domain/时区）、ipinfo（兜底）；输出 ASN、ASN 组织、ISP、IP 类型、原生/住宅判定、欺诈评分、代理/VPN/Tor/托管标记、每个 provider 结果。 |
| 地理定位 `geolocation` / `multi_geo` | ✅ | 默认 ipinfo / IP2Location / DB-IP / ipwho.is，对比国家一致性（仅输出两位国家码，空值不误判）。 |
| 出口回显 `local_network` | ✅ | Cloudflare trace 的 IP、IP 版本、HTTP/TLS、SNI、WARP、colo（如 LAX/HKG）与 loc。 |
| 连通性/解锁/Cloudflare/CDN | ✅ | 严格 204 验证、假阳性检测、AI/流媒体解锁矩阵、Cloudflare 头与 CDN PoP 解析（Cloudflare/CloudFront/Akamai/Fastly/Varnish 识别）。 |
| WebRTC/DNS 泄露 | 🟡 | 服务端无法执行浏览器 RTCPeerConnection/DNS 解析，固定返回 `unknown` 并附明确提示；需在客户端浏览器侧检测。 |
| 检查中心批量任务/计划/策略 | ✅ | API 进程内队列、单节点并发与付费订阅串行防风控、任务进度、取消、重跑、周期计划；空表首次进入时写入 5 条默认关闭的内置定时检测（延迟 6h / AI 解锁 12h / 出口画像 24h / 打野池 12h / 透明池 24h），需手动开启。 |
| 节点详情自动补全 | ✅ | 节点抽屉完整展示新字段；点击“Run inspection”运行全部检查项。 |

## 路由、代理池与网关

| 能力 | 状态 | 说明 |
|---|---|---|
| 路由规则 | ✅ | domain/suffix/IP-CIDR/port/GeoIP/GeoSite/source-CIDR、最低信任等级、多规则集、预览与测试、应用到已启用池（生成 pending 配置版本）。 |
| 代理池 | ✅ | 查询/表达式生成成员、策略、入站认证、配额/限速 PATCH、运行时 apply/stop/rollback、用量/连接日志。 |
| 链式代理 | ✅ | 2–8 跳解析、环检测、`dialer-proxy` 渲染、逐跳健康检查。 |
| 网关运行时 | 🟡 | 单实例 reconciler；默认 `GATEWAY_MIHOMO_BIN=embedded`（gateway 自派生 `kernel` 子进程，外部 mihomo 路径仍可回退）；支持热重载、受控重启、失败恢复上一 active 版本；多实例/租约不支持（见边界）。 |
| GeoIP/GeoSite | 🟡 | 需要 `GATEWAY_GEODATA_DIR` 提供 `GeoIP.dat`/`GeoSite.dat`（镜像默认 `/data/geodata`，需挂载或放入数据卷）；缺失时预检快速失败。 |
| 配额与限速 | ✅ | 每池入站用户每日流量配额、速率限制、阈值停止运行时与用量记录。 |
| 独立 gateway / 内嵌 gateway | ⚠️ | 两者不能同时连接同一数据库/池端口；默认容器使用 worker 内嵌 gateway。 |

## 分享与交付

| 能力 | 状态 | 说明 |
|---|---|---|
| 分享格式 | ✅ | Clash/Mihomo、sing-box、Surge、base64、原始链接、v2ray、Stash、Surfboard、Loon（原生 INI）、Quantumult X（原生 INI）、Egern（原生 YAML）；`auto` 按 User-Agent 识别客户端（含 Loon/QX/Egern）。 |
| Goja 节点脚本 | ✅ | Share 可选 `node_script`：Goja 对渲染文档做后处理（`function transform(content)` / 返回字符串 / 返回 `{content, nodes}`），2s 超时，64 KiB 上限；返回 nodes 时同步刷新节点计数与快照 diff。 |
| 节点命名模板 | ✅ | `shares.name_template` 支持 `{name}`/`{country}`/`{flag}`/`{id}`/`{latency}`/`{fraud}`/`{unlock}`，国家码自动转国旗 emoji，未测得指标为空。 |
| 延迟上限过滤 | ✅ | `shares.max_latency_ms`：超过阈值或未测到延迟的节点不进入订阅。 |
| 设备白名单 | ✅ | `share_device_bindings`：有绑定时仅命中 HMAC 设备指纹的请求可取订阅，否则 403 `device_not_allowed`。 |
| 模板与策略组 | ✅ | 模板式 Proxy Group、地区组、规则集引用、防 DNS 泄漏、fail-closed 不可用组。 |
| 设备限制与审计 | ✅ | token 哈希、设备数窗口限制、只存 HMAC 指纹的访问日志；可配置设备白名单（HWID 绑定）。 |
| 访问日志清理 | ✅ | 按 `DATA_RETENTION_DAYS` 清理 `share_access_logs`。 |

## 认证、安全与运维

| 能力 | 状态 | 说明 |
|---|---|---|
| 会话 / API Token / MCP | ✅ | HttpOnly 会话 + 同源 CSRF 校验；API token scope（默认 fail-closed 要求 `admin:all`）；MCP 工具按 scope 过滤（工具名已更名 `haomesh_*`）。 |
| 二次验证 | ✅ | TOTP ±30s、消费时间步持久化防重放；关闭 TOTP 必须提供当前密码 + 有效验证码；一次性登录主密钥哈希。 |
| 凭据信封加密 | ✅ | 节点凭据、池入站密码、配置版本、TOTP secret、快照正文均用 `NODE_SECRET_KEY` AES-256-GCM + AAD。 |
| SSRF 防护 | ✅ | 订阅抓取、自定义 upstream、favicon、DoH 测试、探测、检查会话、沙箱统一 netguard。 |
| 配置备份/恢复 | ✅ | 导出/恢复配置（branding/sources/hosts/tag rules/detection targets/routing/templates）；不包含节点/凭据/池/链/分享/Token；恢复带版本校验、错误收集与 failed 计数，不再静默跳过失败。 |
| 运维脚本 | ✅ | entrypoint 保留显式密钥只补缺失密钥；healthcheck 默认 8080；backup.sh 在 postgres 容器内读取容器 env 执行 pg_dump。 |
| 通知通道 | ✅ | Webhook（HMAC 签名、事件订阅）、Telegram（`TELEGRAM_BOT_TOKEN`/`TELEGRAM_CHAT_ID`）与 SMTP 成员邀请邮件（`SMTP_HOST`/`SMTP_FROM`）；事件含 `gateway.*`、`source.refresh_failed`、`share.device_blocked`、`node.bulk_deleted`。 |
| 成员管理 / 角色 | ✅ | `GET/POST /api/v1/members`、`PATCH/DELETE /{id}`；owner/admin 可邀请、改角色/状态、移除（禁止删自己与最后一个 owner，admin 不能授予/修改 owner）；Settings「Members」页。会话写接口按角色：owner/admin 全部；member/viewer 只读租户 + 自助账号端点；API token 仍按 scope。 |
| 单实例边界 | ⚠️ | 登录限流/验证码、API 进程检查队列、worker/网关调度均为单实例语义，需保持单副本部署。 |
| 多实例/HA | ❌ | 未实现租约/分布式队列；横向扩容不属于 v1 范围。 |
