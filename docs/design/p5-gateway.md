# P5 网关运行时（当前实现）

> 合并自早期 P5 设计说明；历史门禁/压测报告已按 D-044 清理。以代码为准（`internal/gateway`、`internal/gateway/runtime`、`cmd/gateway`、`cmd/worker`、`internal/api/routing`）。

## 1. 架构

- `internal/gateway` 是纯配置编译器：`RenderMihomo(spec)` / `RenderChain` 把规范节点、策略组、路由规则、Hosts、DNS 等渲染为 Mihomo YAML；不启动进程、不写库。稳定性规则：节点名由非敏感身份字段派生、排序确定、渲染后固定 name/server/port/type，拒绝重复节点/非法入口凭据。
- `internal/gateway/runtime` 负责单池子进程生命周期：私有临时工作目录（0700）、0600 配置、`mihomo -t` 预检、受控启动、controller `/version` 与 `/configs` 健康检查、每 30 秒健康状态、退出/健康失败重启、失败恢复上一 active 版本、配额/限速停止、连接快照与用量统计、热重载（reload）与配置版本清理。
- **API 进程**：`POST /api/v1/pools/{id}/runtime/apply` 生成渲染配置并用 `NODE_SECRET_KEY` 加密写入 `config_versions`（draft），在同一事务把 `runtime_bindings` 置为 `pending` + action=apply；`stop`/`rollback` 写入期望动作；`GET /api/v1/pools/{id}/runtime` 与事件/用量/连接日志端点读取观测状态。路由规则集应用到已启用池同样走配置版本 + pending binding。
- **执行进程**：默认由 `cmd/worker` 内嵌 `gateway/runtime.Manager`（`GATEWAY_ENABLED=true`）；也可单独运行 `cmd/gateway`。Manager 轮询 `runtime_bindings`（`GATEWAY_POLL_INTERVAL_SEC`，默认 2s），解密目标版本、预检并启动/热重载/停止每池一个 Mihomo 实例，把状态写回 `runtime_bindings` 与 `gateway_runtime_events`。

## 2. 关键行为

- **热重载**：目标版本变更时优先通过 controller 热重载（保持端口/进程）；需要改监听端口或失败时执行受控重启（短暂中断），失败恢复上一 active 版本并记录 error 事件。
- **路由规则**：`route_rules` 支持 domain/suffix/CIDR/port/GeoIP/GeoSite/source-CIDR 与自身最低信任等级；应用到池时按池成员重新渲染，GeoIP/GeoSite 需要 geodata。
- **Geodata 预检**：渲染配置含 GEOIP/GEOSITE 规则时要求 `GATEWAY_GEODATA_DIR` 下存在 `GeoIP.dat` / `GeoSite.dat`（或小写别名），通过符号链接/复制放入临时工作目录；缺失直接失败，避免 Mihomo 运行时联网下载。镜像默认 `GATEWAY_GEODATA_DIR=/data/geodata`。
- **配额与限速**：每池入站用户每日流量配额与速率限制由 controller 连接/用量快照驱动；超配额会把 binding 标记为 stopped（保留最后版本）并通知；配额与限速可在运行时 PATCH。
- **连接与指标**：`gateway_connection_logs` 保存控制器观测到的连接快照（受保留策略清理）；`gateway_usage_daily` 按 UTC 日期累计上下行字节与连接数。
- **凭据边界**：配置版本与池入站密码加密存储；子进程环境不继承 `DATABASE_URL`/`NODE_SECRET_KEY`；渲染/解密内容仅落 0600 临时文件且随进程清理。

## 3. 已知边界

- **单实例**：同一数据库只能有一个 executor（`cmd/worker` 内嵌 Manager 或独立 `cmd/gateway` 二选一）。没有租约/选主；同时运行两个会竞争同一池端口并互相覆盖状态。部署保持单副本。
- **多实例/HA**、多 gateway 调度不在 v1 范围；`cmd/gateway` 未打包进默认镜像入口（镜像构建了 worker/api/migrate/probe-sandbox，worker 内嵌 Manager 为默认部署）。
- **sing-box 引擎**：schema 保留 `sing-box` 类型，当前渲染与 reconcile 只实现 Mihomo。
- **监听暴露**：Mihomo 自身 `allow-lan: false`，池端口由 `listen_addr/listen_port` 决定；容器只映射 `GATEWAY_LISTEN_PORTS`（默认 10800–10820），运营需保证池端口落在映射范围内。
