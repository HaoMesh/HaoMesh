# HaoMesh 领域模型

HaoMesh 是单管理员/单租户部署形态的代理控制面。数据库 schema 带 `tenant_id` 并强制租户作用域，但当前 API 只暴露默认租户与唯一管理员；多租户管理接口不在 v1 范围内。

## 1. 规范节点（`internal/domain`）

- **Node**：`protocol`、`server`、`port`、`transport`、`security`、`mux`、`extra`，以及名称、来源等元数据。
- **协议支持**：SS、SS2022、SSR、VMess、VLESS、Trojan、Hysteria/Hysteria2、TUIC、AnyTLS、Snell、SSH、WireGuard、NaiveProxy、ShadowTLS、HTTP、SOCKS5；编解码覆盖分享链接、Clash/Mihomo YAML、sing-box JSON、V2Ray/订阅格式（见 `internal/protocol` 与 `internal/domain/protocol.go` 的 `SupportLevel`）。未建模的 Clash/sing-box 字段以 `clash:` / `singbox:` 前缀保留在 `Node.Extra`，渲染时原样带回。
- **身份**：`domain.ComputeIdentity(tenantID, node, identityKey)` 使用 HMAC 对非敏感特征计算稳定身份哈希；凭据变化通过 `CredentialFingerprint` 单独追踪，避免改名/改凭据导致身份漂移。
- **凭据**：节点的用户名、密码与 UUID 只序列化为 `nodeCredentials`，经 `secret.Box`（AES-256-GCM，AAD 绑定租户与凭据指纹）信封加密后写入 `node_secrets`；明文绝不写入节点表、快照或原始条目。

## 2. 资产与来源

- **Source**：订阅 URL / 手动导入源 / API 源；含刷新间隔、ETag/Last-Modified、配额与流量解析、协议白/黑名单、正则改名、分类、可见性与信任等级。
- **SourceSnapshot**：每次抓取/导入的追踪记录。`content_hash` 为原始正文 SHA-256，`size_bytes` 为原始字节数；正文清洗（NUL/非法 UTF-8）后使用 `NODE_SECRET_KEY` 信封加密存入 `content_ref`（格式 `sealed:v1:<base64(json{v,n,c})>`），旧 `content` 列保持 NULL。旧版本留下的历史明文行需要升级后轮换/清理（见运维说明）。
- **Node / Sighting / IngestError**：节点规范记录、来源-节点可见性（sighting，含脱敏后的 `raw_entry`）、失败条目（`raw_entry` 同样只保存脱敏内容，供拒绝列表演示与排查）。
- **NodeGroup / NodeGroupMember**：运维手工分组（`node_groups` + `node_group_members`），只影响浏览与批量操作，不参与分流；`group:<uuid>` 查询可筛出组成员。
- **DialerProxy**：`nodes.dialer_proxy_node_id` 指向同租户上游节点（复合外键，上游删除自动置空），渲染为 Clash `dialer-proxy` / sing-box `detour`。
- **Source.refresh_cron**：可选 5 字段 Cron（UTC），非空时优先于 `refresh_interval_sec`，由 `internal/schedule` 解析。
- **Tag / NodeTag**：标签来源优先级 `manual > rule > auto > system`（按 `origin` 分类），`tag_keys` 为物化检索键。

## 3. 质量与探测

- **探测层级**：L0（DNS/TCP 入口）、L1（经 Mihomo/隔离沙箱的真实连接与延迟）、L2（经代理出口信息/测速）、L3（更深层解锁/质量）。
- **ProbeResult**：写入按 `probed_at` UTC 月分区的 `probe_results`；按需由 `internal/store/maintenance.go` 自动预建未来月份分区。分区过期不自动 DROP，行由保留策略清理。
- **Tier**：`core / good / probation / flaky / dead / archived`，由 `internal/tier` 纯函数依据探测窗口、失败时长、预算策略与停留时间推导；变化记录 `tier_transitions`（受保留策略约束）。
- **Inspection**：节点为中心的 `ip_properties / geolocation / multi_geo / local_network / connectivity / ai_unlock / webrtc_leak / dns_leak / cloudflare / cdn_hit` 检查结果（详见 `docs/design/node-inspection.md`）。`node_inspections` 每个节点保留最新一份，但报告数据可长期保留；`node_inspection_runs` 保存每次运行历史；`inspection_jobs` / `inspection_job_items` / `inspection_schedules` / `inspection_policies` 属于检查中心批量队列（详见 `docs/design/inspection-center.md`）。

## 4. 分流与交付

- **Pool**：查询表达式 + 信任等级下限 + 节点上限 + 策略（select/url-test/fallback/load-balance 映射）+ 监听地址/端口/入站用户名密码（加密）+ 可选每日配额与限速。
- **Chain**：2–8 跳有序节点链，逐跳 selector 表达式解析为具体节点，生成 `dialer-proxy` 配置。
- **Host**：hostname → IP/自定义解析器（DoH）的作用域（global / pool / share）覆盖。
- **RouteRule / RouteRuleSet**：匹配条件（domain/suffix/IP-CIDR/port/GeoIP/GeoSite/source-CIDR）+ 最低信任等级 + 目标（pool/chain/group/DIRECT/REJECT）。
- **DeliveryTemplate / Share**：模板定义 Proxy Group、地区组、DNS 保护、规则集引用等；Share 是基于查询或表达式的 token 化订阅（格式 clash/singbox/surge/base64/links/v2ray/stash/surfboard/loon/quantumultx/egern/auto），只保存 token 哈希，访问日志只保存 HMAC 设备指纹。Share 另有 `name_template`（`{name}/{country}/{flag}/{id}`）、`max_latency_ms`（延迟上限）与 `share_device_bindings`（HWID 白名单，命中才允许拉取）。

## 5. 网关运行时

- **ConfigVersion**：不可变渲染配置（加密内容 + checksum + 模板/引擎元数据）。
- **RuntimeBinding**：每个资源（当前 pool）的期望/观测状态（`pending/active/error/stopped`）、当前 `config_version_id`、重试/错误信息。
- **RuntimeEvent**：apply/rollback/stop 等不可变事件；`gateway_usage_daily` 记录按日流量/连接配额；`gateway_connection_logs` 记录控制器观测到的连接快照（受保留策略清理）。

## 6. 系统与认证

- **Tenant/User/TenantMember**：租户、账号与成员关系。成员角色 `owner/admin/member/viewer`、状态 `active/invited/disabled`；`GET/POST /api/v1/members`、`PATCH/DELETE /{id}` 由 owner/admin 操作，禁止移除自己与最后一个 owner。
- **AuthSession / APIToken**：会话 token 哈希与过期；API Token 只存 `nh_` 前缀 token 的 SHA-256，带细粒度 scope（12 项 + `admin:all`）。
- **SystemSettings**：全局单例；站点名/图标、会话 TTL、TOTP 状态与加密 secret、登录主密钥哈希、`totp_last_step` 防重放。
- **Vantage**：平台/租户观测点；MVP 仅 seed 一个平台观测点（D-022）。
