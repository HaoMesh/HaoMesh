# internal/tier

节点等级（tier）与评分引擎。纯函数包：不访问数据库、网络或文件，只依赖标准库；输入 `WindowStats`，输出 `Decision` 或 `score`。持久化、调度和等级变更事件由调用方负责。

## API

| 符号 | 说明 |
|---|---|
| `Tier` | `core` / `good` / `probation` / `flaky` / `dead` / `archived` |
| `DefaultConfig()` | DOMAIN-MODEL 7.5/7.6 的初始阈值；未在文档中固定的值见下方假设 |
| `Config.ProbeInterval(t)` | 返回等级的基准探测间隔；`Archived` 返回 0 |
| `Evaluate(cfg, now, stats)` | 返回下一等级、是否变更、原因码和下次探测延迟 |
| `Score(cfg, stats)` | 返回 0–100 分；只读，不改变等级 |
| `WindowStats` | 72h/7d 计数与可用率、连续失败、失败持续时长、延迟、抖动、吞吐、年龄 |

`Decision.Reason` 使用稳定的 snake_case 字符串，可直接写入 `tier_transition.reason`，例如 `promotion_good_availability_met`、`downgrade_flaky_availability`、`dead_recovered`。

## 评估顺序

1. `archived` 永不自动升级；只由外部重新导入或人工恢复。
2. `dead`：最后一次探测成功则回到 `probation`；成功优先于归档。否则 `dead` 持续 30 天进入 `archived`。
3. 活跃等级：连续失败 ≥ 10 且失败持续 ≥ 24h，且最后一次探测失败 → `dead`。该规则优先于升级和 Flaky 降级。
4. 降级（立即执行）：72h 可用率在 `[30%, 80%)` → `flaky`；`core` 在 `[80%, 95%)` → `good`。
5. 升级（慢速）：`probation` ≥ 80% → `good`；`good` 7d ≥ 95% 且延迟达标 → `core`；`flaky` ≥ 80% → `probation`（恢复信号）。
6. 其余情况保持当前等级。

```mermaid
stateDiagram-v2
    [*] --> Probation: L0 intake passed
    Probation --> Good: 72h >= 80%
    Probation --> Flaky: 72h 30-80%
    Probation --> Dead: >=10 failures / >=24h
    Good --> Core: 7d >= 95% + latency
    Good --> Flaky: 72h 30-80%
    Good --> Dead: >=10 failures / >=24h
    Core --> Good: 72h 80-95%
    Core --> Flaky: 72h 30-80%
    Core --> Dead: >=10 failures / >=24h
    Flaky --> Probation: 72h and 7d >= 95% (dual-window recovery)
    Flaky --> Dead: >=10 failures / >=24h
    Dead --> Probation: health check passed
    Dead --> Archived: dead >= 30d
    Archived --> [*]: manual restore only
```

## 初始参数

| 参数 | 默认值 |
|---|---|
| 探测间隔 | Core 轻检查 5m、测速 24h；Good 15m；Probation 30m；Flaky 6h；Dead 1–7d 退避；Archived 不探测 |
| 可用性窗口 | 72h / 7d |
| `probation → good` | 72h ≥ 80% |
| `good → core` | 7d ≥ 95%，P95 ≤ 400ms |
| Flaky 带 | 72h `[30%, 80%)` |
| 死亡 | 连续失败 ≥ 10，失败持续 ≥ 24h |
| 归档 | Dead ≥ 30d |
| 最小样本 | 72h ≥ 12；7d ≥ 48 |
| 最小停留 | Probation 1h；Good 6h；Flaky 6h；Dead 无停留 |
| 探测抖动 | ±10% |
| 评分权重 | 可用性 40、延迟 25、抖动 15、吞吐 10、年龄 10 |

## 假设与取舍

- **窗口计数是硬门槛。** `Evaluate` 要求 `ProbeCount72h` / `ProbeCount7d` 非零；`SampleCount` 只作诊断，不替代窗口计数，避免“只有可用率、没有样本”被误判为健康。
- **失败持续时长由调用方提供。** `WindowStats.FailureStreak` 表示距上次成功的时长。仅凭连续失败次数无法证明 ≥24h，因此该字段缺失（0）时不会判死。
- **升级需要窗口覆盖。** `probation → good` 和 `flaky → probation` 要求 `NodeAge ≥ 72h`，`good → core` 要求 `NodeAge ≥ 7d`，防止短时间高分样本被直接升级。
- **最小停留只管升级。** 降级和死亡立即生效（安全优先）；否则刚升级的 Core 在真实劣化时会被 dwell 拖住。DOMAIN-MODEL 的“每个等级有最小停留时间（Dead 除外）”在此解释为“升级的停留门槛”；`CoreDwell` 预留给未来的更高等级，当前不用于阻止降级。
- **Flaky 恢复分两步。** Flaky 需要 72h 与 7d 可用率同时 ≥95%（且 7d 样本 ≥12），先回到 Probation，再满足 Probation 的 72h/7d 可用率和停留后才能到 Good；这是防振荡的核心。抖动统计使用 72h/7d 聚合窗口，单次探测不会直接造成等级跳变。
- **低于 30% 但未达死亡条件时保持原等级。** DOMAIN-MODEL 只定义 Flaky 为 30–80%；不额外发明“低于 30% 即 Flaky”的规则。调用方应同时提供真实失败信号，否则节点会在下一次探测后按死亡规则处理。若希望在运营上把低于 30% 也视为 Flaky，把 `FlakyMinAvailability` 设为 0 即可，无需改代码；默认仍保持文档的 30% 下界。
- **Core 延迟使用 P95，缺失即不升级。** `P95Latency == 0` 表示“未测量”，会阻止 `good → core`；最高等级遵循“测量即真相”。`P50Latency` 仅用于诊断和展示。评分则按文档对缺失数据使用中性值。
- **评分窗口优先 7d，回退 72h。** 缺失延迟/抖动/吞吐/年龄使用中性值 0.5；权重按总和归一化，因此修改权重比例不会突破 0–100。延迟按 P95 线性映射，P95 ≤ 100ms 满分、≥ 1000ms 零分；吞吐 1–50 Mbps 线性映射。这些区间是初始假设，全部可配置。**零值是“未测量”哨兵**：`P95Latency`、`Jitter`、`ThroughputBps`、`NodeAge` 为 0 时按缺失处理，因此真正 0ms 的抖动也会得到中性分而非满分；能区分二者的调用方应只在有测量值时填字段。
- **Core 的 `NextProbeIn` 是 5m 轻检查。** `CoreSpeedtestInterval` 供独立测速调度使用，不混入普通探测节奏。
- **抖动是确定性的。** 使用 `now` 与统计量混合生成 ±10% 偏移，便于测试复现；没有节点 ID 时同一时刻的节点共享偏移，逐节点扩散由调度器负责。Dead 的抖动结果会被夹回 1–7 天。
- **等级变更后的年龄由调用方重置。** `Evaluate` 不修改 `TierAge` / `DeadAge`；写入 `tier_transition` 时应同时更新节点的 `tier_since`，Dead 进入/退出时更新 `dead_since`。

## 测试

```bash
gofmt -l internal/tier
go test ./internal/tier
```

测试覆盖每条转换、边界可用率、样本/窗口/dwell 门槛、死亡持续判断、Dead 恢复与归档、Archived 不升级、振荡序列、评分满分/零分/缺失数据/权重归一化以及探测间隔与抖动范围。测试使用固定时间和构造数据，不依赖数据库或网络。
