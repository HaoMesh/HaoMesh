# internal/gateway

配置编译层：把一个已认证的 Mihomo 代理池渲染成可直接交给引擎的 YAML。当前 `RenderMihomo` / `RenderChain` 仍是**纯函数**，只负责配置渲染与校验，不启动监听、不管理进程、不写数据库；进程监督与期望状态在 `internal/gateway/runtime`、`cmd/gateway` 与内嵌它的 `cmd/worker`。

## 当前能力

`RenderMihomo(spec Spec) ([]byte, error)` 生成完整 Mihomo 配置：

- `mixed-port` + `bind-address`：每池一个混合 HTTP/SOCKS 入站端口。
- `authentication: ["<username>:<password>"]`：入站认证。
- `allow-lan: false`、`mode: rule`、`log-level: warning`。
- `proxies`：每个节点通过 `protocol.RenderClashProxy` 渲染。
- `proxy-groups`：`select` / `url-test` / `fallback` / `load-balance` 组。
- `rules`：调用方规则按顺序排在前面，最后自动追加 `MATCH,<pool>`；支持 DOMAIN/SUFFIX/IP-CIDR/PORT/GEOSITE/GEOIP/SOURCE 等（由路由编译层生成）。

`Spec` 字段：

| 字段 | 说明 |
|---|---|
| `PoolName` | 代理组名，也是 `MATCH` 目标 |
| `ListenAddr` | 渲染为 `bind-address`；必须是 IP 或 `*` |
| `ListenPort` | 渲染为 `mixed-port` |
| `Username` / `Password` | 入站认证；空、含 `:`、含控制字符或首尾空白会被拒绝 |
| `Nodes` | 池成员节点；空、nil、空 server/port、重复节点会被拒绝 |
| `Strategy` | `select` / `url-test` / `fallback` / `load-balance` |
| `Rules` | 可选 Mihomo 规则，单行、逗号分隔，禁止 `MATCH` |
| `MinTrustClass` | 可选 `T0`–`T4` 元数据，仅校验，不写入 YAML |

## 稳定性与安全

- **稳定顺序**：节点按内容派生名称排序，成员返回顺序变化不会改变 YAML。
- **稳定唯一名称**：`协议-主机-端口-短摘要`，摘要来自非敏感身份字段；完全重复的节点会被拒绝，仅凭据不同的节点得到确定性后缀。
- **防止来源字段覆盖身份**：渲染后重新固定 `name` / `server` / `port` / `type`，避免不可信节点 extra 字段改写代理身份。
- **不记录凭据**：本包不写日志；错误信息只描述字段，不回显用户名、密码或节点凭据。渲染结果含凭据，落盘时必须 0600 且用后删除。
- **不信任调用方元数据**：`MinTrustClass` 只做格式校验；信任/可见性过滤发生在查询层，路由规则的最低信任等级由路由编译与运行时强制。

## 与运行时/网关的衔接

- API 侧 `POST /api/v1/pools/{id}/runtime/apply` 编译、加密并记录 `config_versions`（draft），同时把 `runtime_bindings` 置为 `pending/apply`；不启动引擎。
- worker（`GATEWAY_ENABLED=true`）内嵌 `gateway/runtime.Manager` 或独立 `cmd/gateway` 轮询 `runtime_bindings`，解密目标版本，合并 loopback `external-controller` + bearer secret，执行 `mihomo -t` 预检，启动/热重载/受控重启/停止每池一个 Mihomo 子进程，并写回 `active/error/stopped`、`runtime_id`、事件与用量。
- 热重载、失败恢复上一 active 版本、配额/限速停止、每连接日志与用量指标已实现；GeoIP/GeoSite 需要 `GATEWAY_GEODATA_DIR` 下存在 `GeoIP.dat` / `GeoSite.dat`。
- 单 gateway 实例语义：不能同时运行 worker 内嵌 gateway 与 `cmd/gateway`，也不支持多实例租约。详见 `docs/design/p5-gateway.md`。

## 尚未实现

- 多 gateway 实例 / 租约 / HA。
- sing-box 引擎配置渲染与 reconciliation（schema 保留类型）。
