# 节点真实有效性探测（node validity）

## 背景

透明池（`source_category=transparent`）与 CN 节点走不了 `www.google.com/generate_204` /
`www.gstatic.com/generate_204` 这些海外 204 目标：HTTP 代理根本不能 CONNECT
（收到 `HTTP/1.1 400 Bad Request`），能连到入口但连不上目标。拿海外目标硬测
只会得到 `unknown: 0/3 reachable`，分不清「节点已死」和「节点只面向国内」。
另外这是无头绪的 `transport_error`，不再能看出失败在哪一层。

## 方案

### 1. CN 分流（只对 CN-facing 节点）

`inspection.NodeContext.CNConnectivity()` 判定：`source_category == transparent`，
或 `metric_country == CN`，或 display_name 含 `-CN-`。

CN-facing 节点 `checkConnectivity` 改用 `Config.CNConnectivityTargets`（默认）：

- `http://connect.rom.miui.com/generate_204`
- `http://connectivitycheck.platform.hicloud.com/generate_204`
- `http://www.qualcomm.cn/generate_204`

响应 `data.connectivityMode` 标 `cn` / `default`。

同时跑一次 HTTPS CONNECT 能力探针（`Config.ConnectivityHTTPSProbe`，默认
`https://www.baidu.com/`，只对 cn 模式），写入 `data.capabilities`：

```json
"capabilities": {"httpsConnect": false, "httpsStatus": 400, "httpsLatencyMs": 12, "httpsError": "..."}
```

这样「只有明文 HTTP 的透明代理」与「可做 HTTPS 隧道的完整代理」可以分辨。

### 2. 直连失败 → 跨区中转复检（relay recheck）

`InspectionQueue.executeItem` 的 `connectivity` 结果 `status` 为 `unknown` 或
`blocked`（非 ok）时，走 `recheckViaRelay`：

- 候选中转：`role:relay` 且 HK/SG/US（`metric_country` 或 `region:*` 标签）的启用节点；
  没有 `role:relay` 时退化到非 transparent、非 T4 的 HK/SG/US 节点（`RelayFallbackIDs`）。
- 用 `Runner.StartChainedInspectionSession(scope, relayNodeID, nodeID)`，给目标节点
  的 mihomo adapter 挂 `adapter.WithDialerForAPI(relayDialer)`（`embedded.NewThrough`）：
  目标节点所有 TCP 经中转节点出去。
- 复检 `connectivity` 为 ok → 把响应的 `data.viaRelay / directStatus / directEvidence`
  填上，Evidence 前缀 `via relay <id>: ...`；`Complete()` 会给节点打 auto 标签
  `role:landing` + `flag:cn_blocked`（供多跳链使用）。

### 3. 节点有效性状态与指数退避（migration 000007）

nodes 新增：

| 列 | 含义 |
| --- | --- |
| `validity_state` | unknown / valid / blocked / unreachable |
| `validity_fail_count` | 连续 unreachable 次数（valid 归零） |
| `validity_checked_at` | 最近一次判定时间 |
| `validity_backoff_until` | 退避到期时间 |

`Complete()`（状态 completed 时）调用 `applyInspectionValidityTx`：

- connectivity `ok` → `valid`, fail_count=0, backoff=NULL
- `blocked` → `blocked`，不计 fail
- `unknown` 且 `reachable=0` → `unreachable`, fail_count+1,
  backoff = now + LEAST(86400, 300 × 2^LEAST(fail_count,7)) 秒
  （5m→10m→20m→…→24h）
- 其他 → 不动

`nextInspectionWaveNodes`（滚动巡检）跳过 `validity_backoff_until > now()` 的节点，
让波次配额不耗在死节点上（手动 job 的 nodeIds 不受影响）。

### 4. 全量清除（migration 000008）

`node_deletion_audit` 表保存被删节点的整行 `to_jsonb(n)` 快照 + `job_id` + `reason`。
`InspectionRepository.PurgeUnreachableFromJob(scope, jobID)` 在同一事务里：
把该 job 里 `connectivity unknown && reachable=0` 的节点写入审计并 `DELETE FROM nodes`。
（依赖 FK 全部 ON DELETE CASCADE。）

## 改动文件

- `internal/engine/inspection/node_context.go`（新）：NodeContext.CNConnectivity
- `internal/engine/inspection/engine.go`：Config.CNConnectivityTargets / ConnectivityHTTPSProbe，RunWithNodeContext / RunWithSession / runChecksOn
- `internal/engine/inspection/checks.go`：checkConnectivity 的 cn 模式 + capabilities
- `internal/engine/embedded/dialer.go`：NewThrough（WithDialerForAPI）、ListenPacket
- `internal/engine/detection/inspection_session.go`：StartChainedInspectionSession
- `internal/api/inspection_queue.go`：nodeContextFor、recheck 调用
- `internal/api/inspection_recheck.go`（新）：relayCandidates / recheckViaRelay
- `internal/store/inspection_recheck.go`（新）：RelayCandidateIDs / RelayFallbackIDs
- `internal/store/inspection_validity.go`（新）：connectivityVerdict / applyInspectionValidityTx / applyRelayLandingTagsTx
- `internal/store/inspection_sweep.go`：backoff 过滤
- `internal/store/node_purge.go`（新）：PurgeUnreachableFromJob
- `migrations/000007_node_validity.{up,down}.sql`、`migrations/000008_node_deletion_audit.{up,down}.sql`

## 性能修正（全量 12k 节点实测发现）

1. **claim 查询变慢（分钟级）**：`ClaimInspectionJobItems` 的 CTE 在 pgx 扩展协议下走
   generic plan，12k 排队行时选了嵌套循环，实测 12k 批次的 claim 要 50s+ 且把队列卡死。
   两处修正：`SET LOCAL plan_cache_mode = force_custom_plan`；把 nodes/sightings 的
   关联下沉到 `picked`（先 LIMIT 再 join），claim 从 50s+ 降到 ~90ms。
2. **单节点内并发被会话锁串行化**：`InspectionSession.Fetch` 原来 `mu.Lock()` 串行每个请求，
   导致 connectivity 的 3 个目标 + CONNECT 探针 = 4×10s 串行。去掉该锁，改由引擎的
   per-node 并发上限约束；单节点耗时从 ~40s 降到 ~10s。
3. **checkConnectivity 改为并发探测**：每个 target 一个 goroutine，CONNECT 能力探针与
   目标探测并行，聚合仍按 target 顺序，响应结构不变。
4. **relay 复检限流**：跳过 `transparent` / `public_free` / `wild`（免费池不值得为每个死节点
   做链式拨号）；每次复检只试 1 个 relay，且包一层 20s 超时；relay 候选列表（含空结果）
   缓存 60s，避免每个 item 都查库。

实测吞吐：全量 12,403 节点，32 并发下约 7–8 节点/秒（早期串行版本约 0.3/s）。
## 全量检测结果（2026-12-18）

- 全量 job `6bb4f164-15ce-47b1-a7d9-78ba5197dc7a`（scope=enabled:true，checks=[connectivity]，concurrency=32）：12,403 个节点，
  completed 12,040、failed 301（全部 socks4，`no usable nodes in scope`，引擎无法渲染 socks4）、skipped 62。
- 补测 job `a346f82a-66de-49c5-95b6-653d4c114c32`（上一步 skipped 的 62 个 http/socks5）：全部 completed，61 unreachable / 1 非不可达。
- **删除**：通过 `nodepurge -apply` 删除 connectivity `unknown` 且 `reachable=0` 的节点共 **11,702**
  （v3 job 11,641 + 补测 61），全部进 `node_deletion_audit` 快照：

  | 来源 | 协议 | 数量 |
  | --- | --- | ---: |
  | transparent | http | 9,247 |
  | public_free | http | 1,604 |
  | public_free | socks5 | 848 |
  | unclassified | hysteria2 | 3 |

- **剩余 701**：`valid` 64、`blocked` 110（可达但被拦）、`unknown` 527（其中 301 是未测的 socks4，226 是部分目标可达）。
- 透明池从 9,442 降到 195：说明「透明池大多不是可用代理」——CN 目标下 9,247 个仍 0/3 可达。
## 剩余节点综合检测（2026-12-18，job bbf08146）

范围：删除后剩余的 701 个 enabled 节点；checks = 全量 10 项（ip_properties / geolocation / multi_geo /
local_network / connectivity / ai_unlock / webrtc_leak / dns_leak / cloudflare / cdn_hit），并发 32。
13:41 → 14:02（约 21 分钟），状态 partial：**completed 400 / failed 301**（failed 全是 socks4 的
`no usable nodes in scope`，引擎无法渲染 socks4）。

| check | ok | blocked | unknown | error |
| --- | ---: | ---: | ---: | ---: |
| ip_properties | 250 | 0 | 6 | 144 |
| geolocation | 250 | 0 | 6 | 144 |
| multi_geo | 202 | 0 | 11 | 187 |
| local_network | 133 | 0 | 0 | 267 |
| connectivity | 55 | 52 | 293 | 0 |
| ai_unlock | 173 | 3 | 224 | 0 |
| webrtc_leak | 0 | 0 | 124 | 276 |
| dns_leak | 0 | 0 | 0 | 400 |
| cloudflare | 133 | 0 | 0 | 267 |
| cdn_hit | 133 | 0 | 0 | 267 |

- connectivity 可达 55：anytls 38、transparent http 8、socks5 6、hysteria2 3；blocked 52；unknown 293。
  ok 节点平均延迟 1151ms（min 171 / max 6076）；按协议 anytls 685ms、hysteria2 472ms、socks5 1718ms、http 3196ms。
- ai_unlock：ok 173（其中 227 个 0/15 granted，即无解锁）；blocked 3。
- dns_leak 全部 error 是本地 DNS 解析失败（`netguard: resolve failed: dnsleaktest.com`），不是节点判定；
  webrtc_leak 大量 error 为 browserleaks.com 超时/证书问题，unknown 124 是「server-side 不能执行浏览器 WebRTC」。
- validity_state 现为 unknown 361 / unreachable 217 / valid 63 / blocked 60（本轮不改删，只做检测）。