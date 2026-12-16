# internal/gateway

配置编译器的第一层：把一个已认证的 Mihomo 网关/代理池渲染成可直接交给引擎的 YAML。当前 `RenderMihomo`/`RenderChain` 仍是**纯函数**，只负责配置渲染与校验，不启动监听、不管理进程、不写数据库、不做引擎校验；P5-1 的进程监督和期望状态在 `internal/gateway/runtime` 与 `cmd/gateway`。

## 当前能力

`RenderMihomo(spec Spec) ([]byte, error)` 生成一个完整的 Mihomo 配置：

- `mixed-port` + `bind-address`：每池一个混合 HTTP/SOCKS 入站端口。
- `authentication: ["<username>:<password>"]`：入站认证。
- `allow-lan: false`、`mode: rule`、`log-level: warning`。
- `proxies`：每个 `domain.Node` 通过 `protocol.RenderClashProxy` 渲染。
- `proxy-groups`：一个 `select` / `url-test` / `fallback` / `load-balance` 组。
- `rules`：调用方规则按顺序排在前面，最后自动追加 `MATCH,<pool>`。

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

示例（凭据用占位符表示）：

```go
data, err := gateway.RenderMihomo(gateway.Spec{
    PoolName:   "pool-jp",
    ListenAddr: "127.0.0.1",
    ListenPort: 17890,
    Username:   "<user>",
    Password:   "<pass>",
    Nodes:      nodes, // []*domain.Node，已由 P4 按查询和信任等级筛选
    Strategy:   gateway.StrategyURLTest,
    Rules: []string{
        "DOMAIN-SUFFIX,internal.example,DIRECT",
        "IP-CIDR,10.0.0.0/8,REJECT",
    },
    MinTrustClass: "T1",
})
```

渲染结果大致为：

```yaml
mixed-port: 17890
bind-address: 127.0.0.1
allow-lan: false
mode: rule
log-level: warning
authentication:
  - "<user>:<pass>"
proxies:
  - name: ss-ss.example.com-8388-a1b2c3d4
    type: ss
    # ...
proxy-groups:
  - name: pool-jp
    type: url-test
    url: https://www.gstatic.com/generate_204
    interval: 300
    proxies: [...]
rules:
  - DOMAIN-SUFFIX,internal.example,DIRECT
  - IP-CIDR,10.0.0.0/8,REJECT
  - MATCH,pool-jp
```

## 稳定性与安全

- **稳定顺序**：节点按内容派生名称排序，P4 返回顺序变化不会改变 YAML。
- **稳定唯一名称**：名称为 `协议-主机-端口-短摘要`，摘要来自非敏感身份字段（协议、主机、端口、传输、安全、Mux、method/flow），不包含用户名、密码或 UUID；同一节点刷新前后名称稳定。完全重复的节点会被拒绝；仅凭据不同、其余身份相同的节点会得到确定性的 `-2`、`-3` 后缀。
- **防止来源字段覆盖身份**：渲染后会重新固定 `name` / `server` / `port` / `type`，避免不可信节点里的 `clash:*` 额外字段改写代理身份。
- **不记录凭据**：本包没有日志；错误信息只描述字段，不回显用户名、密码或节点凭据。调用方不得把 `Spec` 或渲染结果写入日志；落盘时必须使用私有权限（建议 `0600`）并在不再需要时删除。
- **不信任调用方元数据**：`MinTrustClass` 只做格式校验。当前 `domain.Node` 不带信任字段，本渲染器不重新过滤节点；信任/可见性过滤必须发生在 P4 查询层。P5 路由规则强制最低信任等级是后续工作。

## 与 P4 Pool 的衔接

P4 的 `pool` 负责成员资格，不复制节点配置：查询（保存查询或表达式）+ `min_trust_class` + `size_cap` 动态得到 `[]*domain.Node`。未来的网关编排层按以下方式填充 `Spec`：

| Pool 字段 | Spec 字段 | 说明 |
|---|---|---|
| `name` | `PoolName` | 代理组名和 `MATCH` 目标 |
| `listener_port` | `ListenPort` | 每池一个端口；未配置时由编排层分配 |
| `expression` / `saved_query_id` | `Nodes` | 查询结果经租户作用域和 `flag:blocked` 过滤后传入 |
| `min_trust_class` | `MinTrustClass` | 作为元数据传入；过滤本身在 P4 查询中完成 |
| `strategy` | `Strategy` | 由编排层映射到最接近的引擎组类型；映射规则在 P5 编排任务中确定 |

`Pool.strategy`（`round_robin` / `random` / `lowest_latency` / `score_weighted` / `sticky`）和 Mihomo 组类型不是一一对应。例如 `lowest_latency` 可映射到 `url-test`，轮询/加权策略可映射到 `load-balance` 或由 P5 的租借层实现；本包只接受引擎组类型，不替 P4 决定策略语义。等级变化后的自动剔除/补充由编排层重新执行查询并重新渲染，渲染器本身不感知节点等级。

## P5-1 已实现：独立 gateway 进程

- `cmd/api` 通过 `POST /api/v1/pools/{id}/runtime/apply` 编译、加密并记录 `config_versions`（draft），同时把 `runtime_bindings` 置为 `pending/apply`；不启动引擎。
- `cmd/gateway` 轮询 `runtime_bindings`，解密目标版本，合并 loopback `external-controller` + bearer secret，执行 `mihomo -t`，启动/停止每池一个 Mihomo 子进程，并写回 `active/error/stopped` 与 `runtime_id`。
- `stop`/`rollback` 通过期望状态驱动；gateway 重启会从 active binding 恢复。配置内容只在内存和 0600/0700 临时目录中出现；子进程环境不继承 `DATABASE_URL`/`NODE_SECRET_KEY`。
- 当前为同端口**受控重启**（失败尝试恢复上一版本），不是热重载；每池一个监听器，单 gateway 实例。热重载、优雅排水、路由规则和配额/限速仍待后续 P5 切片。

P5-1 历史验证报告已按 D-044 清理；当前状态见 `docs/design/p5-gateway.md`。

## 监听生命周期与原子应用（P5-1 实现说明）

P5-1 的目标流程：

1. **编译**：P4 返回池成员后填充 `Spec`，调用 `RenderMihomo`。
2. **预检**：gateway 解密版本内容，写入 0600 临时配置，执行 `mihomo -t -d <dir> -f <config>`；校验失败不激活。
3. **落版本**：API 写入 `config_versions`（draft，加密内容/checksum）；gateway 成功后置 active，旧版本保留。
4. **应用**：gateway 停止旧进程（若存在），启动新进程并等待 controller `/version` 与 `/configs`；失败时尝试恢复上一 active 版本。
5. **健康检查**：`/version` + controller `/configs` + pool group，gateway 每 30 秒记录 `last_health_at`；进程退出/健康失败会重启。
6. **回滚**：API 选择最新 superseded/rolled_back 版本，gateway 重新预检/启动；实测约 2 秒。
7. **原子性边界**：同端口受控重启存在短暂中断；热重载/front listener 由后续切片实现。

`allow-lan: false` 表示 Mihomo 自身不向 LAN 开放；网关如何把端口暴露给受信客户端属于部署决策，当前渲染器不改变这一安全默认。`authentication` 是入站的纵深防御，不替代每凭据配额、速率限制和访问日志。

## 尚未实现

- 热重载/优雅排水、多 gateway 实例/租约。
- 路由规则的 `min_trust_class` 强制、GeoIP/GeoSite 规则展开、域名 tester。
- 每凭据配额、速率限制、访问日志和连接指标。
- sing-box 渲染。
- Host/DNS 之外的更多 DNS 策略。
