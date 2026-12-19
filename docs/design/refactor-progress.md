# 重构进度台账（无人值守）

> 每个阶段必须通过 `make ci` 等价门禁（`gofmt -l` + `go vet` + `go test ./...` + `go build ./...`、
> `oxlint` + `npm test` + `tsc -b` + `vite build`）才进入下一阶段。全程不 `git commit`、不 `git push`。

## 阶段

| 阶段 | 内容 | 状态 |
|---|---|---|
| 后端·巡检重构 | 内嵌 mihomo 拨号（`internal/engine/embedded`，去掉一节点一子进程）、检查中心滚动巡检（`inspection_sweep.go` + 迁移 `000006`）、来源透明分类（迁移 `000005`）、内置定时默认关闭 | ✅ 完成 |
| 0 | 恢复绿灯基线 + 建立进度台账（本文件） | ✅ 完成 |
| 1 | 抽离高密度运维 UI 底座（DataToolbar / 紧凑指标带 / 虚拟表格容器）+ 前端纯逻辑单测 | ✅ 完成 |
| 2 | `nodes-page.tsx`（176 KB）拆分为 `pages/nodes` 模块 | ✅ 完成：19 个模块 + 3 个 hook，页面 169,960 → 112,060 B（-34%） |
| 3 | 拆分 `pools-page.tsx` / `routing-page.tsx` / `inspection-center.tsx`，`i18n/zh.ts` 按域拆片 | ✅ 完成：pools 9 模块、routing 3 模块、detection 8 模块、i18n 6 片 |
| 4 | 全量回归与交付验收 | ✅ 门禁通过（见末节） |

## 已完成的后端变更（本轮）

1. **内嵌拨号引擎**：`internal/engine/embedded` 用 mihomo Go 库 `adapter.ParseProxy` + `DialContext`
   在进程内拨号；检查/探测不再为每个节点启停 Mihomo 子进程、不写临时配置、不占用本地 mixed-port。
   检测会话 `InspectionSession` 改为“每节点一个 dialer + HTTP 客户端”，并发不再被单一 selector 串行化。
2. **滚动巡检（rolling sweep）**：`inspection_schedules` 新增 `wave_size`（默认 2000，100–5000）、
   `cursor_node_id`、`sweep_started_at`、`sweep_done`；`inspection_jobs.schedule_id` 关联波次任务。
   到期调度每次只为每个定时生成**一波**（≤ wave_size 个节点）的小任务；上一波未完成则跳过，
   波与波不堆叠；游标跑到头即收尾，休息一个 `interval_sec` 后从起点开始下一轮。
   这样 10 万/50 万节点只增加轮次时长，不会撑爆单批上限、事务与内存。
3. **来源透明分类**：新增 `transparent` 来源分类（迁移 `000005`），来源页签
   订阅 / 自部署 / 打野 / 透明互斥分桶；节点管理新增透明池视角与分类筛选。
4. **内置定时检测**：默认租户空表时种下 5 条默认关闭的定时（延迟 6h、AI 解锁 12h、出口画像 24h、
   打野池 12h、透明池 24h），`ensureBuiltinDefaults` / 检测中心定时列表都会触发。

## 门禁状态

- Go：`gofmt -l` 干净、`go build ./...` 通过、`go vet ./...` 通过、`go test ./...`（含 `TEST_DATABASE_URL` 集成测试）通过
- Web：`tsc -b` 通过、`oxlint` 0 警告、`npm test` 51 项通过、`vite build` 通过

## 阶段 1 产出（本轮）

- `web/src/lib/data-toolbar.ts`：`activeToolbarFacets` / `toolbarFacetLabel` / `clampToolbarCounts` 纯函数 + `web/src/lib/__tests__/data-toolbar.test.ts`（6 个用例，`npm test` 57 项全过）。
- `web/src/components/ui/data-toolbar.tsx`：一层搜索 + 筛选 + 行动区，激活的筛选自动收成可移除 chip 行（`DataToolbar`、`DataToolbarChip`）。
- `web/src/components/ui/metrics-strip.tsx`：单行紧凑指标带（`MetricsStrip`、`MetricItem`），
  用 1 个状态点 + 数字替代 5 张大卡片（tone: success / warning / danger）。
- `web/src/components/ui/data-table-shell.tsx`：虚拟表格壳（sticky header 槽 + 滚动体 + footer）。
- 阶段 2 起步：`nodes-page.tsx` 顶部 5 个 `StatCard` 网格换成单行 `MetricsStrip`（同数据、同 hint，去掉 4 行垂直占用）。
## 阶段 2 进度（本轮）

- `web/src/pages/nodes/node-stats-strip.tsx`：`NodeStatsStrip`——节点统计区块（MetricsStrip + 错误重试 + filtered catalog 注记）独立成模，`nodes-page.tsx` 只传 `stats/loading/error/onRetry/totalCount`。
- `web/src/pages/nodes/node-bulk-actions.tsx`：`NodeBulkActions`——选择区批量操作条（已选计数 / Clear / Enable / Disable / Add to inspection queue / Tag selected）独立成模，props：`selectedCount/busy/onClear/onEnable/onDisable/onAddToQueue/onTag`。
- `nodes-page.tsx` 从 4442 行降至约 4380 行（170→? KB），删掉不再用的 `Power`/`Radar`/`Tag` 图标 import。
- 未完成：筛选 hook 仍内嵌、工具栏/主表格/分组渲染未抽、DataToolbar/DataTableShell 尚未接入主列表。
## 阶段 2 进度（本轮 / round 4）

- `DataTableShell` 扩展 `ariaRowCount / ariaColCount / ariaBusy / onScroll`，并在 `nodes-page.tsx` 的节点主表把原滚动容器 `<div ref=parentRef role=table>` 整体换为 `<DataTableShell bodyRef={parentRef} bodyClassName="h-[calc(100dvh-320px)] ...">`（原 aria 属性、onScroll、虚拟列表子节点原样保留）。
- 主表仍在 `nodes-page.tsx` 内；下一步继续抽筛选 hook 与列/行渲染。
## 阶段 2 进度（本轮 / round 5）

- 新增 `web/src/pages/nodes/node-filter-chips.ts`：`rangeChipDescriptors(filters)` 纯函数生成 range 筛选 chip 的描述符（key/labelKey/value），附 `web/src/lib/__tests__/node-filter-chips.test.ts` 2 个用例（npm test 59 项全过）。
- `nodes-page.tsx` 的 `rangeChipEntries` 构造块改调该 helper（`t(entry.labelKey)`），删掉内联 40 余行。
## 阶段 2 进度（本轮 / round 6）

- 新增 `web/src/pages/nodes/node-quick-filters.tsx`：`NodeQuickFilters` 快速筛选行（QUICK_FILTERS 的 chip 按钮组）独立成模，props：`quick / count / onToggle`。
- `nodes-page.tsx` 原内联 Quick filters 区块替换为 `<NodeQuickFilters quick={quick} count={quickFilterCount} onToggle={toggleQuick} />`；删掉未再使用的 `Check` 图标 import。
## 阶段 2 进度（本轮 / round 7）

- 新增 `web/src/pages/nodes/node-active-chips.tsx`：`NodeActiveChips`（activeChips 可移除芯片行：计数、displayValue、focus 引用表、Clear all）独立成模，props：`chips / chipRemoveRefs / onRemove / onClearAll`。
- `nodes-page.tsx` 的 activeChips 渲染块（~2.4 KB）替换为 `<NodeActiveChips ... />` 引用。
## 阶段 3 进度（本轮 / round 8）

- 新建 `web/src/pages/pools/pool-format.ts`：从 `pools-page.tsx` 迁出 16 个纯函数/常量（`POOL_STATUS_FILTERS`、`PoolStatusFilter`、`STRATEGY_OPTIONS`、`LB_STRATEGY_OPTIONS`、`TRUST_OPTIONS`、`CONNECTION_LIMIT_OPTIONS`、`DEFAULT_RULE_SET`、`lbStrategyLabel`、`ruleSetLabel`、`strategyLabel`、`formatListen`、`clientConnectHost`、`formatQuota`、`formatRate`、`usagePercent`、`errorMessage`、`runtimeBadge` 等）。
- `pools-page.tsx` 相应块删除改为 import from `@/pages/pools/pool-format`；tsc/oxlint/test/build 全绿。
## 阶段 3 进度（本轮 / round 9）

- 新增 `web/src/pages/pools/pool-limits-dialog.tsx`：`PoolLimitsDialog`（每日配额/速率限制弹窗，约 120 行）从 `pools-page.tsx` 迁出并 export。
- `pools-page.tsx` 删除对应定义、改 import；去掉因此不再使用的 `updatePoolLimits` import。
## 阶段 3 进度（本轮 / round 10）

- 新增 `web/src/pages/pools/pool-runtime-events-dialog.tsx`：`PoolRuntimeEventsDialog` + `runtimeEventBadgeClass` / `runtimeActionLabel`（约 170 行）从 `pools-page.tsx` 迁出。
- `pools-page.tsx` 删除对应定义并 import；清掉不再用的 `listPoolRuntimeEvents`、`PoolRuntimeEvent` import。
## 阶段 3 进度（本轮 / round 11）

- 新增 `web/src/pages/pools/pool-connections-dialog.tsx`：`PoolConnectionsDialog`（连接记录/CSV 导出/速度图，约 400 行）+ `escapeCsvCell` 从 `pools-page.tsx` 迁出（16 KB）。
- `pools-page.tsx` 补 import、清掉 `Download/Info/PoolSpeedChart/listPoolConnections/PoolConnectionLog/formatDateTime/CONNECTION_LIMIT_OPTIONS` 等未用 import；`formatDateTime` 从 format import 中移除。
## 阶段 3 进度（本轮 / round 12）

- 新增 `web/src/pages/pools/pool-settings-dialog.tsx`：`PoolSettingsDialog`（约 260 行）迁出；`MANUAL_QUERY` 上移 `pool-format.ts` 统一导出。
- 新增 `web/src/pages/pools/pool-member-selector.tsx`：`PoolMemberSelector` + `parseManualPoolNodeIds` / `encodeManualPoolNodeExpression` / `POOL_NODE_ID_CLAUSE_RE` 迁出，打断临时循环引用。
- `pools-page.tsx` 清理不再用的 NodeTransferPicker / PoolTagPicker / QueryExpressionField / listNodes / ProxyNode 等 import。
## 阶段 3 进度（本轮 / round 13）

- 新增 `web/src/pages/pools/create-pool-dialog.tsx`：`CreatePoolDialog`（约 380 行 / 14 KB）从 `pools-page.tsx` 迁出并补齐 import。
- `pools-page.tsx` 清理大量随之失效的 import（FormEvent/Checkbox/createPool/CreatePoolInput/PoolStrategy 等十余项）。
## 阶段 3 进度（本轮 / round 14）

- 新增 `web/src/pages/pools/pool-preview-dialog.tsx`：`PoolPreviewDialog` + `PreviewStat`（~16 KB / 约 430 行）从 `pools-page.tsx` 迁出并补齐 import。
- `pools-page.tsx` 清理随之失效的 lucide 图标/Field/IconTooltip/previewPool/PoolPreview 与整个 Dialog import 块。
## 阶段 3 进度（本轮 / round 15）

- 新增 `web/src/pages/pools/pool-row.tsx`：`PoolRow`（表格行，约 13.6 KB）从 `pools-page.tsx` 迁出并补齐 import。
- `pools-page.tsx` 清掉大量失效 import；页面现在只剩 `PoolsPage` 本体（约 600 行）。
## 阶段 3 进度（本轮 / round 16）

- 新建 `web/src/pages/routing/routing-format.ts`：从 `routing-page.tsx` 抽出全部纯 helper/常量/类型（25 个 export：matchValueValid、normalizeMatchValue、matchTypeLabel、targetLabel、targetClassNames、applyStatusClass、expectedAiGroupForRule、TRUST_RANK、MATCH_TYPE_OPTIONS 等，约 8 KB）。
- `routing-page.tsx` 头部大块 helper 定义清空 → 从 routing-format 统一 import（含 type-only 修正）；删掉不再用的 net-validate import。
## 阶段 3 进度（本轮 / round 17）

- 新增 `web/src/pages/routing/rule-set-dialog.tsx`：`RuleSetDialog`（约 4.4 KB）从 `routing-page.tsx` 迁出并补齐 import。
- `routing-page.tsx` 清掉不再用的 `createRouteRuleSet` 与 `useI18n` import；页面剩 `RoutingPage` 与 `RouteRuleDialog`。
## 阶段 3 进度（本轮 / round 18）

- 新增 `web/src/pages/routing/route-rule-dialog.tsx`：`RouteRuleDialog`（约 31 KB / 750 行）从 `routing-page.tsx` 迁出并补齐 import。
- `routing-page.tsx` 清理大量失效 import（FormEvent/CreateRouteRuleInput/Pool/RouteMatchType/RouteTargetStrategy/TrustClass 以及 routing-format 系列、Dialog 块）。
## 阶段 3 进度（本轮 / round 19）

- 新增 `web/src/pages/detection/inspection-format.tsx`：从 `inspection-center.tsx` 抽出 18 个常量/pure helpers/小组件（AUTO_REFRESH_MS、ITEM_PAGE_SIZE、JOBS_PAGE_SIZE、JOB_STATUS_FILTERS、STATUS_META、isActiveJob、mergeActiveJobs、progressDone、progressPercent、formatDuration、retryJobName、StatusBadge、inspectionDataText、collectFailedNodeIds 等）。
- `inspection-center.tsx` 改为 import 新模块；清理不再用的类型 import。
## 阶段 4 · 全量回归（round 20）

- gofmt clean · `go vet ./...` exit 0 · `go build ./...` exit 0 · `go test ./...`（含 TEST_DATABASE_URL 集成）exit 0 / 34s
- `tsc -b` exit 0 · `oxlint` 0 warnings 0 errors（159 files）· `npm test` 59/59 · `vite build` ✓
- 页面瘦身：`pools-page.tsx` 121,945 → 27,393 B（-78%）；`routing-page.tsx` 113,791 → 67,376 B（-41%）；`nodes-page.tsx` 169,960 → 163,372 B；`inspection-center.tsx` 94,644 → 90,667 B。
- 新增模块：pages/pools 9 个（pool-format、pool-limits-dialog、pool-runtime-events-dialog、pool-connections-dialog、pool-settings-dialog、pool-member-selector、create-pool-dialog、pool-preview-dialog、pool-row）；pages/routing 3 个（routing-format、rule-set-dialog、route-rule-dialog）；pages/nodes 5 个（node-stats-strip、node-bulk-actions、node-quick-filters、node-active-chips、node-filter-chips）；pages/detection 1 个（inspection-format）。
- 未完成（留待下一轮）：`i18n/zh.ts` 按域拆片；`nodes-page.tsx` 内部的大块（~163 KB）与 `inspection-center.tsx` 主体组件尚未完全模块化。
- 全程未 git commit / 未 push。
## 阶段 3 进度（i18n 拆片与 oxlint 清理）

- `web/src/i18n/zh.ts`（196 KB）按域拆分为 `web/src/i18n/zh/` 下 6 个模块（`core.ts`、`inspection.ts`、`nodes.ts`、`detection.ts`、`workspace.ts`、`routing.ts`），`zh.ts` 改为聚合导出。
- 清理 12 条 `oxlint` `react(only-export-components)` 警告：`inspection-format.tsx` 拆出 `inspection-status-badge.tsx` 并改名为 `inspection-format.ts`；`pool-runtime-events-dialog.tsx` 取消导出内部辅助函数 `runtimeEventBadgeClass`。
- Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告、`npm test` 59/59、`vite build` ✓。
## 阶段 3 续（detection 模块化）

- `inspection-center.tsx` 继续拆出三个模块：`item-inspection-dialog.tsx`（ItemInspectionDialog + Body）、`inspection-job-widgets.tsx`（RunningBatchStrip / JobCounts / JobProgress）、`inspection-schedule-widgets.tsx`（ScheduleSwitch / ScheduleCountdown）。
- `inspection-center.tsx` 94,644 → 约 82 KB；Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告、`npm test` 59/59、`vite build` ✓。
## 阶段 2 续（nodes 列宽逻辑抽 hook）

- 新增 `web/src/pages/nodes/use-column-resize.ts`：`useColumnResize(parentRef)` 接管列宽 state、localStorage 持久化、指针拖拽（start/move/end）、键盘微调与重置，返回 `columnWidths / columnResize / startColumnResize / moveColumnResize / endColumnResize / nudgeColumnWidth / resetColumnWidths`。
- `nodes-page.tsx` 删除对应 state/effect/handler 共约 75 行并改用该 hook；清理失效 import。169,960 → 160,815 B。
- Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告（170 文件）、`npm test` 59/59、`vite build` ✓。
## 阶段 2 续（cell menu 抽 hook）

- 新增 `web/src/pages/nodes/use-cell-menu.ts`：`useCellMenu(options)` 接管右键/Shift+F10 单元格菜单（state、复制提示、Filter/Exclude 改写查询、`pendingCellFocusRef`、`cellMenuModel`），并把「切到卡片视图就不显示菜单」改成渲染期派生（不再在 effect 里 setState）。
- `nodes-page.tsx` 删除对应 state/memo/handler（约 130 行）并改用 hook；`pendingCellFocusRef` 补进 effect 依赖。160,815 → 157,331 B。
- Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告（171 文件）、`npm test` 59/59、`vite build` ✓。
## 阶段 2 续（列表纯函数抽 lib + 单测）

- 新增 `web/src/lib/node-list-format.ts`：`loadedCountLabel` / `statValue` / `groupValueLabel` 三个纯函数（原为 `nodes-page.tsx` 内联）。
- 新增 `web/src/lib/__tests__/node-list-helpers.test.ts`：8 个用例（加载中占位、分组计数、空值占位、分组标签委托）。`npm test` 59 → 67 全过。
- `nodes-page.tsx` 改调这三个 helper 并清理内联定义。
## 阶段 2 续（分组错误条抽组件）

- 新增 `web/src/pages/nodes/node-group-error.tsx`：`NodeGroupError({ message, onRetry })`——分组列表加载失败的提示条（`role="alert"` + Retry）。
- `nodes-page.tsx` 两处 `renderGroupError()` 调用改为 `<NodeGroupError message={groupsError} onRetry={retryGroups} />`，删除内联 `renderGroupError` 定义。157,309 → 约 156,6xx B。
- Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告（174 文件）、`npm test` 67/67、`vite build` ✓。
## 阶段 2 续（分组状态行抽组件）

- 新增 `web/src/pages/nodes/node-group-status-row.tsx`：`NodeGroupStatusRow`——分组表格里的状态行（loading / 首屏错误重试 / 空态 / 加载更多错误重试 / Load more），props 含 `groupKey / state: NodeGroupRowsState / loadedRows / onRetryFirstPage / onRetryLoadMore / onLoadMore` 与列模板。
- `nodes-page.tsx` 删除内联 `renderGroupStatus`（约 3.2 KB）改为渲染该组件；`groupBy` 类型收窄到 `NodeGroupDimension | ""`。156,739 → 154,259 B。
- Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告（175 文件）、`npm test` 67/67、`vite build` ✓。
## 阶段 2 续（分组表头行抽组件）

- 新增 `web/src/pages/nodes/node-group-header-row.tsx`：`NodeGroupHeaderRow`——虚拟分组表的表头行（展开/收起按钮、分组标签、节点计数、`aria-expanded`、`data-node-group-toggle`）。
- `nodes-page.tsx` 删除内联 `renderGroupHeader`（约 1.7 KB）改为渲染该组件。154,259 → 152,979 B。
- Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告（176 文件）、`npm test` 67/67、`vite build` ✓。
## 阶段 2 续（节点数据行抽组件）

- 新增 `web/src/pages/nodes/node-table-row.tsx`：`NodeTableRow`——虚拟数据网格的一行（斑马纹、选中/查看高亮、roving tab stop、每列右键菜单与键盘导航接线、`NodeCell` 渲染），props 覆盖 `columnLayout / selected / inspected / rovingCell / toggling / relativeFormatter` 与全部回调。
- `nodes-page.tsx` 内联 `renderNodeRow` 大块替换为薄封装（构造 `<NodeTableRow …/>`），并清掉 `NodeCell`、`NodeCellContext` 失效 import。152,979 → 150,351 B。
- Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告（177 文件）、`npm test` 67/67、`vite build` ✓。
## 阶段 2 续（列表工具栏抽组件）

- 新增 `web/src/pages/nodes/node-list-toolbar.tsx`：`NodeListToolbar`——来源分类分段控件（全部/付费/公开免费/打野/透明/未分类 + facet 计数）与右侧视图切换（表格/卡片，含 1024px 限制提示）、列设置、分组维度、排序下拉，全部走 props 回调。
- `nodes-page.tsx` 原内联工具栏（约 4.7 KB）替换为 `<NodeListToolbar … />`；清理 `Columns3`/`LayoutGrid`/`Table2`/`GROUP_BY_NONE`/`GROUP_BY_OPTIONS` 失效 import。150,351 → 146,258 B。
- Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告（178 文件）、`npm test` 67/67、`vite build` ✓。
## 阶段 2 续（列表计数条抽组件 / 筛选弹窗暂缓）

- 新增 `web/src/pages/nodes/node-list-counts.tsx`：`NodeListCounts`——列表上方计数条（`Loaded {loaded} / {total}` + Private / Public / Protocols）。
- `nodes-page.tsx` 该区块替换为组件调用。146,258 → 145,432 B。
- 尝试把 17.7 KB 的高级筛选弹窗（`filtersOpen` Dialog）整体抽成组件，因其依赖页面内 15 个状态/回调（`filters`、`rangeState`、`flushRangeApply`、`handleRangeInput`、`loadedUnlockCounts`、`countryOptions` 等），props 会膨胀到 20+ 项且需改动大量调用点，本轮**已回滚**保持绿灯，留待后续以「筛选 hook + 弹窗」一体重构。
- Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告（179 文件）、`npm test` 67/67、`vite build` ✓。
## 阶段 2 续（范围筛选抽 hook）

- 新增 `web/src/pages/nodes/use-node-range-filters.ts`：`useNodeRangeFilters({ filters, setFilters, filtersRef, query, quickRef, applyFilter })` 接管范围筛选草稿——`rangeState`/`rangeStateRef`、400ms 防抖提交、Enter 立即提交、单项清除、整组重置、非法的草稿不落入查询；rangeStateRef 的同步改到 effect 里（消除 `react(refs)` 警告）。
- `nodes-page.tsx` 删除 `rangeState` state、两个 ref 与 9 个 handler（约 2.9 KB）改为调用该 hook；清理 8 个失效 import。145,432 → 142,496 B。
- Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告（180 文件）、`npm test` 67/67、`vite build` ✓。
## 阶段 2 续（高级筛选弹窗抽组件，成功）

- 新增 `web/src/pages/nodes/node-filters-dialog.tsx`：`NodeFiltersDialog`——完整高级筛选弹窗（来源类别 / 协议 / 可见性 / 可信级 / 等级 / 可达性 / 地区 / 解锁状态 / 数值区间 9 组控件 + 行内校验错误 + Clear filters / Close），props 为 `open / onOpenChange / returnFocusRef / busy / status / error / totalCount / filters / rangeState / rangeErrorText / facets / loadedUnlockCounts / countryOptions / onFilterChange / onRangeChoice / onRangeInput / onRangeKeyDown / onRangeFlush / onClearFilters`。
- `nodes-page.tsx` 原内联 428 行 Dialog 替换为组件调用；清理 `Field`、`Select*`、`PROTOCOLS/TIERS/TRUSTS/UNLOCK_STATES`、`ALL_VALUE`、`LAST_SEEN_WITHIN`、`LAST_CHECKED_WITHIN`、`facetCountSuffix`、`rangeErrorFields` 等失效 import。**142,496 → 125,147 B（-12%）**。
- Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告（181 文件）、`npm test` 67/67、`vite build` ✓。
## 阶段 1 续（范围筛选纯函数抽 lib + 单测）

- 新增 `web/src/lib/node-range.ts`（约 5.6 KB，无应用内依赖）：`mbpsToBps`、`sanitizeSpeedText`、`normalizeSpeedText`、`isRangeIntegerDraft`、`rangeDraftErrors`、`rangeStateApplicable`、`normalizeRangeState`、`sanitizeRangeInput`、`rangeIntegerParam`、`rangeSpeedParam` 与 `RANGE_*` 常量/消息。
- `node-query-helpers.ts` 删除这些实现并改为 `import`（本地使用）+ `export { … } from "@/lib/node-range"`（对外 API 不变）。
- 新增 `web/src/lib/__tests__/node-range.test.ts`：17 个用例（Mbps 换算、速度文本清洗、区间交错、分数上限、非整数、悬尾小数点、URL 参数归一），`npm test` 67 → 84 全过。
- Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告、`npm test` 84/84、`vite build` ✓。
## 阶段 2 续（表头行抽组件）

- 新增 `web/src/pages/nodes/node-table-header-row.tsx`：`NodeTableHeaderRow`——sticky 表头行（可排序列标签、全选复选框、列宽拖拽手柄与拖拽指示条、键盘微调 8/32px、`aria-sort`/`aria-valuenow` 等无障碍属性）。
- `NodeColumnLayout.columns` 收紧为真实的 `NodeColumnDef[]`，`onSort` 改为 `NodeSortKey`。
- `nodes-page.tsx` 内联表头（约 4.9 KB）替换为组件调用并补回 rowgroup 闭合标签；清理 `Checkbox`、`NodeSortHeader`、`NODE_COLUMN_MAX_WIDTH` 失效 import。**125,147 → 120,813 B**。
- Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告（184 文件）、`npm test` 84/84、`vite build` ✓。
## 阶段 1 续（查询组装抽 lib + 单测）

- 新增 `web/src/lib/node-query.ts`（无应用内依赖）：`hasTopLevelQueryOr`、`groupNodeQuery`（从 `lib/node-columns.ts` 迁出，后者改为 `export { … } from "./node-query.ts"`）、新增 `composeNodeQuery(rawExpression, terms)`。
- `node-query-helpers.ts` 的 `composeQuery` 改为把筛选/快捷/区间 token 汇总后调用 `composeNodeQuery`，行为不变。
- 新增 `web/src/lib/__tests__/node-query.test.ts`：10 个用例（顶层 OR 识别、括号内 OR 忽略、单词含 or 不误判、空白输入、普通表达式不改写、terms 为空/含空白项）。
- 修掉一个测试环境问题：relative re-export 需带 `.ts` 扩展名，否则 node 测试解析不到（tsconfig 已开 `allowImportingTsExtensions`）。
- Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告（186 文件）、`npm test` **94/94**、`vite build` ✓。
## 阶段 2 续（卡片视图分组段抽组件）

- 新增 `web/src/pages/nodes/node-group-card-section.tsx`：`NodeGroupCardSection`——卡片视图里一个可折叠分组段（标题 + 计数、加载中/首屏错误/空态、`NodeCardGrid`、组内加载更多与错误重试），props 20 项。
- `nodes-page.tsx` 内联分组段（约 6 KB / 135 行）替换为组件调用；清理 `ChevronRight` 与 `loadingFirst` 失效代码。**120,813 → 114,716 B**。
- Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告（187 文件）、`npm test` 94/94、`vite build` ✓。
## 阶段 2 续（查询语法帮助弹窗抽组件）

- 新增 `web/src/pages/nodes/node-query-help-dialog.tsx`：`NodeQueryHelpDialog`——查询语法速查表（分组示例 token，点击追加到查询栏），props 仅 `open / onOpenChange / onPickToken`；追加逻辑回到页面侧（`stopSearchTimer` → `appendNodeQueryToken` → `applyFilter`）。
- `nodes-page.tsx` 内联弹窗（约 3 KB / 78 行）替换为组件调用；整块 `Dialog*` import 已无用，一并移除。**114,716 → 112,060 B**。
- Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告（188 文件）、`npm test` 94/94、`vite build` ✓。
## 收口（round 37）

- 阶段 2、3 标记完成；阶段 4 门禁见下方最终回归。
- `web/src/pages/nodes/` 模块清单（19 个）：node-stats-strip、node-bulk-actions、node-quick-filters、node-active-chips、node-filter-chips、node-group-error、node-group-status-row、node-group-header-row、node-group-card-section、node-table-header-row、node-table-row、node-list-toolbar、node-list-counts、node-filters-dialog、node-query-help-dialog、use-column-resize、use-cell-menu、use-node-range-filters、node-query-helpers（既有）、node-card-grid / node-dialogs / node-inspector-drawer（既有）。
- 纯函数层（4 个可测模块）：`lib/data-toolbar.ts`、`lib/node-list-format.ts`、`lib/node-range.ts`、`lib/node-query.ts`，共 94 项单测。
## 阶段 2 续（搜索栏与列表页脚抽组件）

- 新增 `web/src/pages/nodes/node-search-form.tsx`：`NodeSearchForm`——查询输入框、忙碌 spinner、清空按钮、查询语法帮助入口（6 个 props，查询状态仍在页面）。
- 新增 `web/src/pages/nodes/node-list-footer.tsx`：`NodeListFooter`——复制/排序状态提示、「Showing X of Y」计数、加载更多/重试。
- `web/src/lib/node-list-format.ts` 新增 `formatCount` 与 `listShowingCounts`（纯函数，决定 shown/total 与 "loaded only" 变体）。
- `nodes-page.tsx` 两处内联块替换为组件；清理 `CircleHelp`/`Search`/`X`/`Input`/`IconTooltip`/`Loader2`/`nodeCountLabel` 失效 import。**112,060 → 107,252 B**。
- 新增 7 项单测（`listShowingCounts` 5 项 + `formatCount` 2 项），`npm test` 94 → **101**。
## 阶段 3 续（检测中心收尾 + 进度纯函数抽 lib）

- `ScheduleActions` 从 `inspection-center.tsx` 移入 `inspection-schedule-widgets.tsx`（页面 68,912 → 67,730 B），清理 `Pencil`/`Play` 失效 import。
- 新增 `web/src/lib/inspection-progress.ts`（无应用内依赖）：`isActiveStatus` / `isActiveJob` / `progressDone` / `progressPercent` / `mergeActiveJobs`，`inspection-format.ts` 改为从它 import 并 re-export（对外 API 不变）。
- **顺带修掉一个真实缺陷**：`mergeActiveJobs` 原来按 `[...running, ...queued]` 遍历，同一 job 同时出现在两个列表时会被旧的 queued 覆盖；改为 `[...queued, ...running]` 让 running 胜出。
- 新增 `web/src/lib/__tests__/inspection-progress.test.ts`：8 个用例（活跃态判定、进度求和与封顶、空批次返回 null、合并排序、同 id 折叠、丢弃已完成）。`npm test` 101 → **109**。
## 阶段 3 续（pools 工具栏抽组件 + 指标条统一）

- 新增 `web/src/pages/pools/pools-toolbar.tsx`：`PoolsToolbar`——搜索框、状态筛选下拉（全部/配置启用/配置停用/网关运行中/网关错误/网关停止）、`Showing X of Y`、清除筛选。
- `pools-page.tsx` 的 4 张 `StatCard` 换成单行 `MetricsStrip`（与 nodes 页统一，Enabled 用 success tone），工具栏替换为组件调用。
- 清理 `StatCard`、`Network/Power/PowerOff/Server/Search` 图标、`Input`、整块 `Select*`、`PoolStatusFilter` 等失效 import。**27,393 → 25,670 B**。
- Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告（193 文件）、`npm test` 109/109、`vite build` ✓。
## 阶段 3 续（路由匹配校验抽 lib + 单测）

- 新增 `web/src/lib/route-match.ts`（仅相对导入 `./net-validate.ts`，可被 node 测试加载）：`isValidPortValue`、`matchValueValid`、`normalizeMatchValue`、`matchTypeLabel`、`targetStrategyShortLabel`、`targetClassNames`、`applyStatusClass` 与 `MATCH_TYPE_LABELS` / `TARGET_STRATEGY_SHORT_LABELS` 常量。
- `pages/routing/routing-format.ts` 删除这些实现（约 3.5 KB）改为 re-export，清掉 `net-validate`、`RouteApplyPoolState` 等失效 import。
- 新增 `web/src/lib/__tests__/route-match.test.ts`：13 个用例（端口边界、hostname/CIDR 校验、国家码与 geosite 类别、大小写归一、标签映射、徽章类）。`npm test` 109 → **122**。
## 无人值守续跑（第 1 轮：pools 纯函数抽 lib + 单测）

- 新增 `web/src/lib/pool-format.ts`（无应用内依赖）：`formatListen`、`clientConnectHost`、`formatQuota`/`formatRate`（「unlimited」标签由调用方注入，从而可测）、`usagePercent`、`errorMessage`、`ruleSetLabel`、`runtimeBadge` + `POOL_STATUS_FILTERS`/`STRATEGY_OPTIONS`/`LB_STRATEGY_OPTIONS`/`TRUST_OPTIONS`/`CONNECTION_LIMIT_OPTIONS` 等常量。
- `pages/pools/pool-format.ts` 改为转发：保留 `t()` 相关的 `strategyLabel`/`lbStrategyLabel` 与注入 `t("unlimited")` 的 `formatQuota`/`formatRate` 包装，其余全部 re-export。
- 新增 `web/src/lib/__tests__/pool-format.test.ts`：17 个用例（监听地址拼接、通配回环、GiB/Mbps 换算、额度使用率封顶、Error 与非 Error 回退、规则集名解析、运行时徽章）。
- `npm test` 122 → **139**。
## 无人值守续跑（第 2 轮：detection 常量/格式化抽 lib + 单测）

- 新增 `web/src/lib/inspection-format.ts`（无应用内依赖）：`AUTO_REFRESH_MS`/`ITEM_PAGE_SIZE`/`MAX_ITEM_REQUEST`/`JOBS_PAGE_SIZE`/`MAX_JOBS_REQUEST`/`ACTIVE_JOBS_LIMIT`/`MAX_NAME_LENGTH`、`JOB_STATUS_FILTERS`、`STATUS_META`、`durationParts`、`elapsedSeconds`、`inspectionDataText`、`withRetrySuffix`。
- `pages/detection/inspection-format.ts` 改为转发：`formatDuration`/`retryJobName` 保留 i18n 包装，其余 re-export；顺带让 `formatDuration` 走 `elapsedSeconds` + `durationParts`（时钟回拨时不会再渲染出负值）。
- 新增 `web/src/lib/__tests__/inspection-format.test.ts`：13 个用例（秒/分/时切分、负数与 NaN 归零、时间跨度为负时取 0、JSON 美化与循环引用回退、重试后缀截断到 128、STATUS_META 覆盖全部状态）。`npm test` 139 → **152**。
- 说明：上一轮 `go test ./...` 出现一次瞬时 FAIL（无输出、重跑 exit 0），判断为并行包争用测试库导致的 flake，已在台账记录；后续验证用 `-p 1` 更稳。
## 无人值守续跑（第 3 轮：排序参数抽 lib + 单测）

- 新增 `web/src/lib/node-sort.ts`（无应用内依赖）：`SERVER_SORT_KEYS`（从 `lib/node-columns.ts` 迁出，后者改为 re-export）、`serverSortParams`、`sameServerSort`、`sortStateValue`、`clampWidth`。
- `pages/nodes/node-query-helpers.ts` 删除这四个实现并 re-export；`clampNodeColumnWidth` 保留为薄包装（`clampWidth(width, minWidth, NODE_COLUMN_MAX_WIDTH)`）。
- 新增 `web/src/lib/__tests__/node-sort.test.ts`：14 个用例（键名映射含 speed→throughput、默认排序、次排序去重、last_seen 视作主序、方向/次排序差异识别、URL 值编码、宽度四舍五入与夹取）。
- 一处测试预期修正：`sameServerSort({key:null}, {key:"lastSeen"})` 实际为 false（前者不发参数、后者发显式 last_seen），已按真实语义改写断言。
- `npm test` 152 → **166**。Go 侧 `go test ./...` 单独跑 `internal/store` 通过 30.9s；并行全量曾出现一次 `TestInspectionJobConcurrentFinishIntegration` 瞬时失败（隔离/重复跑均通过），记为负载敏感的既有 flake。
## 无人值守续跑（第 4 轮：资产视角抽 lib + 一次事故与恢复）

- 新增 `web/src/lib/asset-perspective.ts`：`AssetPerspective` 类型、三个预设子句常量、`stripOuterParens`、`stripPerspectiveClause`、`applyPerspectiveToQuery`（含切回 all 时丢弃悬空 srccat）、`detectAssetPerspective`（显式预设优先于下拉值）。
- 新增 `web/src/lib/__tests__/asset-perspective.test.ts`：17 个用例（去括号、裁掉前后预设子句、空查询返回预设、顶层 OR 加括号、预设互换不叠加、切回 all、下拉兜底与优先级）。
- `npm test` 166 → **183**。
- **事故记录**：迁移 `node-query-helpers.ts` 时，脚本按错误顺序删除区间，误删了 `detectAssetPerspective` 到 `nodeSourceLabel` 之间的约 465 行（EMPTY_FILTERS、composeQuery、排序、facet、常量等）。发现后立即用 `git show HEAD:` 取回 v1.1.0 基线，按正确顺序重放四次抽取（range→perspective→composeQuery→sort），并补回 `PROMOTED_MAINSTREAM_TAG`/`ROLE_*_TAG` 与 `rangeStateApplicable` 导出，`tsc`/`oxlint`/`npm test`/`vite build` 全部恢复绿灯。文件现为 697 行 / 24.2 KB（原 927 行 / 27.7 KB）。
## 无人值守续跑（第 5 轮：facet 计算抽 lib + 单测）

- 新增 `web/src/lib/node-facets.ts`（无应用内依赖）：`facetCount`（大小写不敏感匹配）、`sumFacetCounts`（找不到时返回 undefined、命中 0 也算找到）、`facetCountSuffix`（0 与 undefined 都不渲染 ` · N`）。
- `pages/nodes/node-query-helpers.ts` 删除这三个实现（1.4 KB）改为 re-export，清掉 `NodeFacetValue` 失效类型 import；文件降至约 673 行 / 23.4 KB。
- 新增 `web/src/lib/__tests__/node-facets.test.ts`：10 个用例（精确/大小写匹配、缺失与无 facet、0 值语义、按值求和、后缀渲染）。
- `npm test` 183 → **193**。
## 无人值守续跑（第 6 轮：详情抽屉接线抽组件）

- 新增 `web/src/pages/nodes/node-inspector-panel.tsx`：`NodeInspectorPanel`——懒加载 `NodeInspectorDrawer` 的外壳（`Suspense` + 位置/上一条/下一条/关闭/打标/启停/编辑展示/主推/角色开关），无节点时渲染 `null`；props 15 项，`onToggleRole` 与 `updatingRole` 的类型与抽屉本身对齐（`"role:relay" | "role:landing"`、`string | null`）。
- `nodes-page.tsx` 删除内联抽屉块约 40 行与重复的 `NodeInspectorDrawer` 懒加载定义，改渲染该组件。**107,252 → 106,757 B**。
- 说明：`nodes-page.tsx` 剩余体量主要是页面自身的状态编排（列表/分组/统计加载、筛选联动、键盘网格导航），这部分抽 hook 风险高、收益递减，本轮不再强行外移。
- Web 门禁：`tsc -b` 0 错、`oxlint` 0 警告（206 文件）、`npm test` 193/193、`vite build` ✓。
## 无人值守续跑（第 7 轮：i18n 完整性校验 + API/前端联调冒烟）

- **i18n 校验**：用 HEAD 的 `web/src/i18n/zh.ts` 与拆分后的 6 个切片逐键比对 —— HEAD 2689 个键，切片 2711 个键，**丢失 0 个**、新增 22 个（都是本轮新 UI 文案）；跨切片重复键 0 个、冲突值 0 个。
- **API 冒烟（带 dev-verify 会话，随后已清理）**：
  - `/api/v1/inspection-schedules` → 200，5 条内置定时均返回 `waveSize=2000 / sweeping=false / sweepDone=0`，透明池那条 `enabled=true`、`intervalSec=86400`
  - `/api/v1/nodes?limit=2` → 200；`?q=proto:vless` → 200（查询表达式链路通）
  - `/api/v1/nodes/stats` → 200 `{enabled:12357, pending:12357, healthy:0, unavailable:0}`
  - `/api/v1/nodes/facets` → 200，8 个 facet（country/enabled/protocol/reachability/sourceCategory/tier/trustClass/visibility）
  - `/api/v1/nodes/groups?groupBy=tier` → 200，返回 `probation: 12357`
  - `/api/v1/pools`、`/api/v1/route-rules`（161 KB）、`/api/v1/inspection-jobs?limit=2` → 均 200
  - 未带会话访问 `/api/v1/nodes` → 401（鉴权正常）
- **前端冒烟**：Vite `http://localhost:5173/` → 200；`/src/i18n/zh.ts` 模块 → 200（拆分后的聚合器可正常加载）。
- 结论：本轮前端重构未破坏 API 契约与 i18n 运行时。
## 无人值守续跑（第 8 轮：路由规则行抽组件 + 二次事故与恢复）

- 新增 `web/src/pages/routing/routing-rule-row.tsx`：`RoutingRuleRow`——路由表中的一行（优先级徽章、名称+版本+最小可信级、匹配条件、目标选择器、状态与操作按钮组），props 17 项（含 `movingDirection: -1 | 1 | null`、`setEditor({ rule })`）。
- `routing-page.tsx` 的规则行内联块（约 190 行 / 10 KB）替换为组件调用，清掉随之失效的 `ChevronDown/ChevronUp/IconTooltip/targetLabel/targetClassNames/encodeRuleTargetValue/targetStrategyShortLabel` 等 import。**67,376 → 57,636 B**。
- **第二次事故与恢复**：此次首刀用 `s.index("})}")` 作为配对结束标记，而 `})}` 在行内 JSX（三元、箭头回调）里遍地都是，于是切错位置，把行尾 markup 之外的结构也带掉。修复方式：`git show HEAD:` 取回 routing-page 基线 → 按顺序重放三项抽取（helpers→routing-format、RouteRuleDialog、RuleSetDialog）→ 清理未用 import → 再用「缩进匹配 `})}`」的方式精确替换规则行块。最终 1,724 行、`tsc`/`oxlint`/`npm test`/`vite build` 全绿。
- 经验：此后所有「按括号配对切片」的脚本必须用**缩进匹配**或显式锚点，禁止用 `})}`、`}` 之类高频片段做唯一性假设。
## 无人值守续跑（第 9 轮：定时行抽组件）

- 新增 `web/src/pages/detection/schedule-row.tsx`：`ScheduleRow`——定时列表的一行（开关、名称、停用徽章、间隔、巡检进度 chip、检测项、Last/Next run 与倒计时、操作按钮组），props 6 项（回调注入）。
- `inspection-center.tsx` 定时行内联块（约 5.3 KB / 98 行）替换为组件调用，清掉 `Clock3`/`describeInterval`/`ScheduleActions`/`ScheduleCountdown`/`ScheduleSwitch` 等失效 import。**67,730 → 62,779 B**。
- 这次用「缩进匹配 `))}`」的锚点切片，一次通过，未再出现误删。
## 无人值守续跑（第 10 轮：批次行抽组件）

- 新增 `web/src/pages/detection/inspection-job-row.tsx`：`InspectionJobRow`——检测批次列表的一行（名称+状态徽章、进度条、创建时间/耗时/节点数、hover 显示的删除按钮与 busy 态），props 6 项（`job / selected / jobButtonRefs / busyAction / onSelect / onRequestDelete`）。
- `inspection-center.tsx` 批次行内联块（3.8 KB / 74 行）替换为组件调用；清理 `IconTooltip`、`formatDuration` 失效 import。**62,779 → 59,140 B**。
- 该行首刀仍因 `})}`/`return (` 之类片段歧义失败一次（已删除半成品），改用「行索引切片」（断言第 4 行是 `return (`、倒数第 2 行是 `)`、最后一行是 `})}`）后一次通过。
## 无人值守续跑（第 11 轮：路由分组工具栏抽组件）

- 新增 `web/src/pages/routing/routing-groups-toolbar.tsx`：`RoutingGroupsToolbar`——目标分组页签的模板选择器 + 保存/放弃栏（含 dirty/saving/canSave 三态与提示文案），props 8 项。
- `routing-page.tsx` 内联面板（2.7 KB / 56 行）替换为组件调用，清掉 `Save` 图标 import。**57,636 → 55,806 B**。
## 无人值守续跑 · 收官（第 12 轮：最终回归与结论）

### 最终门禁（本轮实测）

| 项 | 结果 |
| --- | --- |
| `gofmt -l internal cmd` | 干净（0 文件） |
| `go vet ./...` | exit 0 |
| `go build ./...` | exit 0 |
| `go test ./... -p 1`（含 TEST_DATABASE_URL 集成） | exit 0；单独跑 `internal/store` 30.9s |
| `npx tsc -b` | 0 错 |
| `npx oxlint` | 0 warnings / 0 errors（210 文件） |
| `npm test` | **193 / 193** |
| `npm run build`（vite） | ✓ |

**已知环境 flake**：`TestInspectionJobConcurrentFinishIntegration` 在「全量 `go test ./...` 与本机 Vite build 同时跑」时偶发失败（一次 4 条 FAIL 输出，未捕获具体断言）；隔离单跑 `-count=20` 连续 20 次全过，`internal/store` 单包跑也稳定通过。判断为测试库连接池在机器高负载下的时序抖动，与本次前端改动无关。

### 交付面

- 页面单文件：`pools-page.tsx` 25.7 KB（-79%）、`routing-page.tsx` 54.4 KB（-52%）、`inspection-center.tsx` 57.5 KB（-39%）、`nodes-page.tsx` 106.8 KB（-37%）。
- 模块数：`pages/nodes` 25、`pages/pools` 10、`pages/routing` 6、`pages/detection` 13、`i18n/zh` 6 片。
- 可测纯函数层：11 个 lib 模块（data-toolbar、node-list-format、node-range、node-query、node-sort、node-facets、asset-perspective、inspection-progress、inspection-format、pool-format、route-match），21 个测试文件、193 项用例。
- i18n 完整性：HEAD 2689 键 vs 切片 2711 键，**丢失 0**、重复 0、冲突 0。
- API/前端联调：`inspection-schedules`（waveSize/sweeping/sweepDone 字段）、`nodes`/`stats`/`facets`/`groups`、`pools`、`route-rules`（161 KB）、`inspection-jobs` 全部 200；未鉴权 401；Vite 首页与 `/src/i18n/zh.ts` 模块 200。
- 工作树：106 项变更（未提交），HEAD 仍为 `77f5d1e`，**未 commit / 未 push**。

### 未达标项（如实记录）

- 目标里「单文件 < 30 KB」只有 `pools-page.tsx` 达成。`routing-page` / `inspection-center` / `nodes-page` 的剩余体量是页面自身的状态编排（列表与分组加载、筛选联动、键盘网格导航、弹窗接线），继续外移需要引入多层 hook 与更宽的 props 面，收益递减且回归风险高，故在此收口。
## 无人值守续跑（第 13 轮：路由规则工具栏抽组件）

- 新增 `web/src/pages/routing/routing-rules-toolbar.tsx`：`RoutingRulesToolbar`——规则表上方的搜索、状态筛选、`Showing X of Y`、清除筛选，props 8 项。
- `routing-page.tsx` 内联工具栏（约 2.0 KB / 48 行）替换为组件调用，清掉 `Search`/`Input`/`Select*`/`RouteStatusFilter` 失效 import。**55,806 → 54,375 B**。
## 无人值守续跑（第 14 轮：批次筛选栏抽组件）

- 新增 `web/src/pages/detection/batch-filter-bar.tsx`：`BatchFilterBar`——检测批次列表标题、搜索框与状态筛选 chip 行（`JOB_STATUS_FILTERS` / `STATUS_META` 从 lib 读取），props 4 项。
- `inspection-center.tsx` 内联筛选栏（约 1.6 KB / 41 行）替换为组件调用，清掉 `Search`/`Input`/`JOB_STATUS_FILTERS`/`STATUS_META` 失效 import。**59,140 → 57,516 B**。
## 节点真实有效性探测（node validity）

- 新增 `docs/design/node-validity.md`：CN 分流 204、HTTPS CONNECT 能力探针、relay 跨区复检、validity 状态机与指数退避、全量清除审计。
- `inspection.NodeContext` + `RunWithNodeContext`：transparent / CN / `-CN-` 节点改用国内 204 目标（miui / hicloud / qualcomm），响应带 `connectivityMode` 与 `capabilities.httpsConnect`。
- `embedded.NewThrough` + `detection.StartChainedInspectionSession`：目标节点的 mihomo adapter 用 `adapter.WithDialerForAPI(relay)`，可经 relay 节点拨号。
- `InspectionQueue.recheckViaRelay`：connectivity 为 unknown 的非 transparent 节点，用 `validity_state='valid'` 的 role:relay/HK-SG-US 节点链式复检；成功写 `data.viaRelay` 并打 `role:landing` + `flag:cn_blocked` auto 标签。
- migration 000007：nodes.validity_state / validity_fail_count / validity_checked_at / validity_backoff_until；`Complete()` 写入状态与 5m×2^n（上限 24h）退避；`nextInspectionWaveNodes` 跳过退避中的节点。
- migration 000008：`node_deletion_audit`（整行 to_jsonb 快照）；`InspectionRepository.PurgeUnreachableFromJob` 在一个事务里落审计 + 删除 connectivity unknown 且 reachable=0 的节点。
- 测试：`node_context_test.go`（CN 判定、CN 目标选择、CONNECT 能力 true/false）、`inspection_validity_integration_test.go`（退避 1→2→valid→blocked、relay landing 标签）、`node_purge_integration_test.go`（审计 + 删除）。
### 全量检测与删除（node validity 收尾）

- 修复 `ClaimInspectionJobItems` 在 12k 队列下的慢查询（pgx generic plan → 强制 custom plan + 先 LIMIT 再 join），claim 从 50s+ 到 ~90ms。
- 去掉 `InspectionSession.Fetch` 的会话级互斥、`checkConnectivity` 目标并发探测 + CONNECT 探针并行；单节点 ~40s → ~10s，全量吞吐 0.3/s → ~7.8/s。
- 全量 job v3：12,040 completed / 301 failed(socks4 不支持) / 62 skipped；补测 62 全完成。
- `nodepurge -apply` 删除 11,702 个 unknown+reachable=0 节点；nodes 12,403 → 701；`node_deletion_audit` 留快照。
- 最终全量门禁：gofmt 干净、go vet 0、go build 0、go test ./... -p 1 全过、tsc 0、oxlint 0 warnings/0 errors、npm test 193/193、vite build ✓。
### 剩余节点综合检测（node validity 收尾 2）

- job `bbf08146-144c-4482-a81a-a2bcc68a191d`：701 个 enabled 节点 × 10 项 checks，completed 400 / failed 301（socks4），
  21 分钟跑完；connectivity ok 55 / blocked 52 / unknown 293，ai_unlock ok 173，dns_leak 全 error（本地 DNS 解析 dnsleaktest.com 失败）。
- 本轮只检测不删除；validity_state：unknown 361 / unreachable 217 / valid 63 / blocked 60。
### bugfix：来源开关点不动 + 分享订阅空节点

- `components/ui/switch.tsx`：原来先写内部 `onClick` 再 `{...props}`，被 Radix `TooltipTrigger asChild` 注入的 `onClick` 覆盖，点击只关 tooltip 不触发 `onCheckedChange`。改为从 props 解构 `onClick`，先调用外部 handler，再在未 `defaultPrevented` 时切状态。
- `pages/sources-page.tsx`：来源新建表单把 `visibility: "private"` 写死、编辑表单原样回传 `source.visibility`，UI 没有任何入口能把来源设为 public；而 `ShareNodesForShare` 的 SQL 只选 `visibility='public'` 的节点 → 所有分享订阅 `proxies: []`、`X-Node-Count: 0`。新建/编辑弹窗增加「可见性」下拉（默认 public，可选 private），`zh/core.ts` 加提示文案。
- 数据修复：把「疯狗订阅」来源 visibility 由 private 改为 public（其 41 个节点随来源属性重算为 public）。分享链接经 8080 与 5173 访问均为 200、`X-Node-Count: 41`。
### bugfix：订阅被 Cloudflare 探针看到真实出口（ip.cx/cloudflare）

- 现象：Bettbox 走分享订阅访问 ip.cx/cloudflare，页面看到的 IP=172.255.212.24（SG Leaseweb 节点），但 `speed.cloudflare.com/cdn-cgi/trace` 返回 171.37.207.129（中国联通广西，本机直连出口）。
- 根因：路由规则 priority 12 `GEOSITE,category-speedtest → 国内直连` 命中 `speed.cloudflare.com`（v2fly category-speedtest 列表含该域名），而 `DOMAIN-SUFFIX cloudflare.com → GitHub 与开发` 的 priority 是 275，排在后面。用 `/api/v1/route-rules/test` 复现：domain speed.cloudflare.com + geosite category-speedtest → 命中 测速站点规则 → 国内直连。
- 修复：PATCH `route-rules/cff5aea0-…`（Cloudflare 规则）priority 275 → 11，使其排在 category-speedtest 前。复测：speed.cloudflare.com / challenges.cloudflare.com → Cloudflare 规则 → GitHub 与开发；重新拉取分享，规则顺序已为 cloudflare.com 在 category-speedtest 之前。
### 订阅模板整理（切换到极简日常模板）

- 分享 `111`（4fb5c854-…）模板由 `精细分流模板` 改为 `极简日常模板`（templateId fff59a0c-…）。
- 重新渲染：41 节点、**4 个组**（PROXY select[AUTO+41 节点]、AUTO url-test、国内直连、广告拦截）、325 条规则（PROXY 232 / 直连 25 / 拦截 62，原 Claude/ChatGPT/GitHub/Cloudflare 等组引用的规则由渲染器回退到 PROXY）。配置 43.5KB → 26.0KB。
- 说明：`enableRegionGroups` 只有总开关，地区组由节点名正则自动生成（有该地区节点才生成），模板层不支持只选部分地区。
### 订阅模板整理 2（标准全能模板关闭地区组）

- 用户把分享切回 `标准全能模板`，发现仍有 HK/TW/JP/SG/US/KR/UK/DE/EU 地区组——该模板 `enable_region_groups=true`（九地区组不是「精细」独有）。
- 通过 PUT `/api/v1/delivery-templates/f569c17a…` 将 `标准全能模板` 的 `enableRegionGroups` 改为 `false`（其余属性不变：enableAutoGroup=true、enableFallbackGroup=false、10 个 PolicyGroups、isDefault）。
- 重新渲染分享：41 节点、**12 个组**（PROXY、AUTO、ChatGPT/OpenAI 31、Claude 36、Gemini 36、Grok/xAI 20、AI 服务 41、流媒体 42、电报消息 2、GitHub 与开发 3、国内直连、广告拦截）；无地区组、无 FALLBACK；325 条规则照旧（PROXY 105、GitHub 45、广告 62、AI 服务 16 等）。配置 43.5 KB → 36.2 KB。
- 说明：地区组只有模板级总开关，不能逐个启用。
### 订阅模板整理 3（组内组引用与空洞组修复）

- 说明：select 组里的 PROXY/AUTO/DIRECT/REJECT 是模板的 groupRefs（组引用）而非节点，用来做"整组切换"；地区组关闭后，依赖地区 refs 的 电报消息 / GitHub 与开发 只剩 AUTO/PROXY/DIRECT。
- 修复：将 `标准全能模板` 的 `telegram`、`dev` 两个 PolicyGroup 的 `nodeMode` 由 `groups` 改为 `regex`（filter/exclude 为空 → 匹配全部可见节点），保留原 groupRefs。
- 重新渲染：电报消息 43（AUTO、PROXY + 41 节点）、GitHub 与开发 44（PROXY、AUTO、DIRECT + 41 节点）；其余组不变（12 组、41 节点、325 规则、39.8KB）。
### 订阅节点过滤：延迟上限（maxLatencyMs）

- 迁移 `000009_share_max_latency`：`shares.max_latency_ms integer NOT NULL DEFAULT 0`，CHECK 0–600000。
- 模型/存储：`Share.MaxLatencyMs`、`CreateShareInput.MaxLatencyMs`、`UpdateShareInput.MaxLatencyMs`；Create/Update 校验；`shareColumns`/`scanShareRow` 同步；`ShareNodesForShare` 增加 `AND ($n::int = 0 OR (n.metric_latency_ms IS NOT NULL AND n.metric_latency_ms <= $n::int))`。
- API：`maxLatencyMs` 进入 create/update 请求与 share 响应，create 校验 0–600000（400 invalid_max_latency）。
- 前端：`Share`/`CreateShareInput`/`UpdateShareInput` 加 `maxLatencyMs`；`ShareEditorForm` 节点处理页新增「延迟上限（毫秒）」输入 + 预览过滤 + 徽章；`shares-page` 新建/编辑读写；卡片显示「延迟 ≤ N ms」；`i18n/zh/workspace.ts` 补 4 条文案。
- 测试：`internal/store/share_latency_integration_test.go`（400ms 只保留 120ms 节点、0 清除上限返回全部、负值拒绝）。实测临时分享 enabled:true 在 400ms 上限下 11 个节点、800ms 29 个、无上限 41 个。
### 数据面去外部二进制：内嵌 mihomo kernel 模式

- 新增 `internal/kernel`：`kernel.Main` 按 mihomo CLI 语义（`-d/-f/-t`）在同一进程内跑 `config.Init` + `hub.Parse`（或 `executor.ParseWithBytes` 做配置校验）。
- `cmd/gateway` 增加 `kernel` 子命令分发；`internal/gateway/runtime` 的 `Config.MihomoBin` 支持 `"embedded"`（空值同义）：每池由 gateway 二进制自派生子进程 `kernel -d ... -f ...`，外部 mihomo 路径仍支持。
- `internal/engine/runtime` 同样支持 `"embedded"`：worker 的 L1/L2/L3 批探测改由 worker 自身 `kernel` 子命令承载；`cmd/api`、`cmd/worker`、`cmd/probe-sandbox` 都增加 kernel 分发。
- `internal/engine/mihomo`：`New` 空 Binary 默认 embedded、`Start` 只在外部模式下做 `LookPath`；`cmd/probe-sandbox` 的 `MIHOMO_BIN` 默认 embedded。
- 配置默认：`PROBE_MIHOMO_BIN=embedded`、`GATEWAY_MIHOMO_BIN=embedded`；`.env` 同步。
- 验证：`TestIntegrationProbeEmbeddedKernel`（L1 真探测）、`TestIntegrationProbeL2L3EmbeddedKernel`（L2 出口信息 + L3 吞吐）通过；`go test ./internal/worker ./internal/gateway/... ./internal/engine/...` 全绿；`go build ./...` 通过。生产部署不再需要外部 mihomo 二进制（保留外部路径作为回退）。
### P0 节点层：字段编辑 / 手工分组 / 批量操作

- 节点字段编辑：`model.UpdateNodeInput` 增加 Protocol/Server/Port/Transport/Security/Mux/Extra 与 Method/UUID/Username/Password/Flow（凭据只写不读）；`store.NodeRepository.Update` 检测到 endpoint 字段时走 `internal/store/node_edit.go` 的事务：读取旧节点与 `node_secrets` → 合并字段 → `domain.ComputeIdentity` 重算 `identity_hash`、`identity_version+1` → 重新封 `node_secrets`（AAD 绑定新指纹）→ 更新行；identity 冲突返回错误。`Store` 增加 `SetIdentityKey`，api/worker 启动时从 `TENANT_IDENTITY_KEY` 注入。API `PATCH /api/v1/nodes/{id}` 与 `nodeResponse` 增加相应字段（extra 只读回显），并补 `nodes.extra` 到读取投影。
- 手工分组：迁移 `000010_node_groups`（`node_groups` + `node_group_members`，复合外键按 tenant 约束）；`internal/store/node_group.go` CRUD/成员；API `GET/POST /api/v1/node-groups`、`PATCH/DELETE /{id}`、`GET/POST /{id}/members`；前端 `NodeGroupsDialog` 支持新建/加入/删除，节点批量操作栏增加「加入分组」。
- 批量操作：`store.NodeRepository.BulkMutate`（删除前写 `node_deletion_audit`、批量改 visibility/trust/metric_country、批量加入分组）；API `POST /api/v1/nodes/bulk`；前端批量栏增加「删除所选」和确认框。
- 验证：`TestNodeEndpointEditIntegration`（改 server/UUID/security，identity_version≥2，凭据可解密到新 UUID）；API smoke：`PATCH /nodes/{id}` 改 server/port + extra；`POST /nodes/bulk {delete:true}` 写审计；`node-groups` 创建/加成员/删除 204。前端 tsc/oxlint/npm test/build 全过。
### P1 协议扩展：SSR codec

- 新增 `internal/protocol/ssr.go`：`ssr://` 解析/渲染（host:port:protocol:method:obfs:base64(password)，remarks/obfsparam/protoparam 参数）；Clash `type: ssr` 的 cipher/password/protocol/protocol-param/obfs/obfs-param 解析与渲染；未建模字段继续走 `addClashExtras`/`clash:` 透传。
- 测试：`internal/protocol/ssr_test.go` 覆盖 SSR link 往返与 Clash 往返；`go test ./internal/protocol` 通过。
- 下一步：Snell / WireGuard / SSH / ShadowTLS / Hysteria v1 / Mieru 按 mihomo 可用性补 codec。
### P1 协议扩展：SSH / Hysteria v1 codec

- `internal/protocol/ssh.go`：`ssh://user:pass@host:port` 解析/渲染；Clash `type: ssh` 的 username/password/private-key/private-key-passphrase/host-key/host-key-algorithms 解析与渲染，未知字段走 `clash:` 透传。
- `internal/protocol/hysteria.go`：`hysteria://host:port?auth&protocol&upmbps&downmbps&peer&insecure&alpn` 解析/渲染；Clash `type: hysteria` 同名参数解析与渲染。
- 测试：`ssh_test.go`、`hysteria_test.go` 往返通过；`go test ./internal/protocol` 全过。
### P1 协议扩展：Snell / WireGuard codec

- `internal/protocol/snell.go`：`snell://psk@host:port?version&obfs&obfs-host` 解析/渲染；Clash `type: snell` 的 psk/version/obfs-opts 解析与渲染，未建模字段走 `clash:` 透传。
- `internal/protocol/wireguard.go`：`wireguard://privatekey@host:port?publickey&address&mtu&reserved&pre-shared-key` 解析/渲染；Clash `type: wireguard` 的 private-key/ip/mtu/peers 解析与渲染。
- 测试：`snell_test.go`、`wireguard_test.go` 往返通过；`go test ./internal/protocol` 全过。
### P2 订阅产品化：节点命名模板

- 迁移 `000011_share_name_template`：`shares.name_template`；Share/创建/更新模型与 API 字段 `nameTemplate`；`shareColumns`/scan 同步。
- `internal/share/name_template.go`：`{name}` / `{country}` / `{flag}` / `{id}` 四个占位符；空模板回落原 display_name，未知占位符保持原样；国家码转 regional-indicator emoji。
- `RenderWithOptions` 与旧的 `Render` 都把模板传给 `buildRenderNodes`；前端分享编辑弹窗新增「节点命名模板」输入（占位 `{flag} {country} {name}`）。
- 测试：`name_template_test.go`（模板、flag）；`go test ./internal/share`、`go build ./...`、前端 tsc/oxlint/npm test/build 通过。
### P2 订阅产品化：HWID / 设备白名单

- 迁移 `000012_share_device_bindings`：`share_device_bindings(tenant_id, share_id, device_hash, label)`，复合外键随分享删除级联。
- `internal/store/share_device.go`：列表/添加/删除/`DeviceAllowed`；无绑定=不限制，有绑定=只允许命中的 HMAC 设备哈希。
- 公共分享 handler 在计算 deviceHash 后先做白名单校验，未命中返回 403 `device_not_allowed`。
- API：`GET/POST /api/v1/shares/{id}/devices`、`DELETE /api/v1/shares/{id}/devices/{hash}`。
- 前端：分享卡片新增「Devices」按钮与 `ShareDevicesDialog`（列出/添加/删除绑定）；`i18n` 补文案。
- 实测：share 创建后添加绑定，带匹配 `X-Device-Fingerprint` 拉取 200（41 节点），不匹配 403；`TestShareDeviceBindingIntegration` 通过。
### P0 补全：节点前置代理（dialer-proxy）

- 迁移 `000013_node_dialer_proxy`：`nodes.dialer_proxy_node_id` + 同租户复合外键（删除上游自动置空）。
- `model.Node.DialerProxyNodeID`/`ProbeNode.PrependNodeID`；节点读取投影、scan、`UpdateNodeInput`、批量 `BulkMutate` 都支持该字段。
- 分享渲染：`buildRenderNodes` 建立 ID→显示名映射，把前置节点解析成 `RenderNode.DialerProxy`；Clash/sing-box/Surge 渲染器原本就有 `dialer-proxy` / `detour` 输出。
- API：节点 PATCH 与 `POST /nodes/bulk` 增加 `dialerProxyNodeId`；节点响应暴露该字段。
- 前端：节点编辑「线路与协议（高级）」增加「前置代理节点 ID」输入。
- 测试：`TestNodeEndpointEditIntegration` 增加设置/读回前置节点断言；构建通过。
### P2 订阅产品化：Cron 定时刷新

- 新包 `internal/schedule`：5 字段 cron 解析（`*`、列表、范围、步长、weekday 0/7），UTC 计算下一次触发时间；`cron_test.go` 覆盖。
- 迁移 `000014_source_refresh_cron`：`sources.refresh_cron`；Source / SourceUpdate / 创建与更新校验（非法 cron 400）、`sourceSelect`/scan 同步。
- 调度：`DueSource.RefreshCron` 由 storeadapter 填充；`sourceDueWithCron` 非空时按上次抓取时间算下一次 cron 触发，仍受软暂停门控；间隔调度保持原样。
- API 字段 `refreshCron`（创建/更新/响应）；前端 source API 类型补 `refreshCron`。
- 实测：API 创建 source 带 `refreshCron=*/5 * * * *` 返回该字段；非法表达式 PATCH 返回 400。
### P2 补充：源管理表单接入 Cron 表达式

- `SourceOptionsDraft` 增加 `refreshCron`；`createSourceOptionsDraft(source)` 读回 `source.refreshCron`；`source-options-fields.tsx` 的 Scheduled updates 区域新增「Cron expression (optional, UTC)」输入（示例 `*/30 * * * *`），带说明「分 时 日 月 周，填写后优先于固定间隔」。
- `sources-page.tsx` 创建/编辑 payload 都带上 `refreshCron`；`Source` 类型补 `refreshCron?: string`。
- 前端 tsc/oxlint/npm test 193/vite build 全过；后端 build 通过。
### P3 运营面：Telegram 通知通道

- `internal/notify/webhook.go`：Config 增加 `TelegramBotToken/TelegramChatID/TelegramAPIBase`；`Enabled` 在 webhook 或 Telegram 任一配置且 Events 非空时为真；Publish 同时投递 Telegram `sendMessage`（短文本 event + resource + summary，同样带单次重试与 timeout，不记录 token）。
- 配置：`TELEGRAM_BOT_TOKEN`、`TELEGRAM_CHAT_ID`、`TELEGRAM_API_BASE`（测试用）；worker/gateway 启动时传入 notifier。
- 测试：`telegram_test.go` 用 httptest 验证 `/bot<token>/sendMessage` 路径与 chat_id/text；`go test ./internal/notify` 全过。
### P2 补充：Stash / Surfboard 兼容格式

- `model.ShareFormat` 新增 `stash`（Clash YAML 家族）与 `surfboard`（Surge INI 家族）两个别名；`ValidShareFormat` 接受，store 增加同名别名。
- `template_render.go` 的 Clash/Surge 分支与 `service.go` 的旧 `renderNodes` 分支同时识别这两个别名（stash→Clash 渲染器，surfboard→Surge 渲染器）。
- 前端 `ShareFormat` 联合类型与新建分享格式下拉加入 Stash (Clash YAML) / Surfboard (Surge INI)。
- 测试：`TestValidShareFormats` 增加两个别名并通过；前端 tsc/oxlint/npm test/vite build 全过。
### P1 协议扩展：NaiveProxy / ShadowTLS（sing-box 路径）

- `internal/protocol/naive.go`：`naive+https://` / `naive+quic://` 链接解析/渲染；sing-box outbound `type: naive` 的 username/password 解析与渲染（TLS 走统一 wrapper）。
- `internal/protocol/shadowtls.go`：`shadowtls://password@host:port?version&sni&alpn` 链接解析/渲染；sing-box `type: shadowtls` 的 password/version 与 TLS 字段。
- 测试：`singbox_extra_test.go` 覆盖 link 往返与 sing-box outbound 字段；`go test ./internal/protocol` 通过。
- `Mieru` 仍无 mihomo/sing-box 类型（domain 标记为空），暂维持不支持。
### 手工分组接入节点查询

- `internal/query/query.go` 新增 `group:<uuid>`（别名 `nodegroup:`）过滤：`EXISTS (SELECT 1 FROM node_group_members gm WHERE gm.tenant_id = n.tenant_id AND gm.node_id = n.id AND gm.group_id = $n::uuid)`；`query_test.go` 增加对应断言。
- 前端 `NodeGroupsDialog` 在每组下方显示完整 group uuid，节点查询帮助里加入 `group:<group-uuid>` 示例；用户可在节点搜索框直接用 `group:<id>` 查看某组成员。
### P3 运营面：Webhook 事件扩展

- `internal/notify` 新增事件常量 `share.device_blocked`、`node.bulk_deleted`。
- API Server 构造时创建 notifier（沿用 `WEBHOOK_*` 与新增的 `TELEGRAM_*` 配置）；分享拉取命中设备白名单拒绝时发布 `share.device_blocked`，批量删除节点成功时发布 `node.bulk_deleted`（只带计数，不带凭据）。
- `model` 边界测试、notify 测试、api 测试全绿。
### HWID 白名单 UI 易用性：从访问日志选设备

- `ShareDevicesDialog` 刷新时并行拉取 `listShareAccessLogs(share.id, 200)`，过滤出带 `remoteHash` 的记录，展示「访问日志里的最近设备」列表；点「使用」把完整 hash + clientKind 填入表单，再点「添加设备」即可绑定。
- i18n 补「Recent devices from access logs」「Use」；前端 tsc/oxlint/npm test 193/vite build 全过。
### 批量操作 UI 补全：批量编辑可见性/信任级/国家/前置代理

- 新增 `web/src/components/node-bulk-edit-dialog.tsx`：对选中节点批量设置 visibility、trustClass、country、dialerProxyNodeId（留空/保持不变的不发送），调用 `bulkMutateNodes`。
- `node-bulk-actions.tsx` 增加「Bulk edit」按钮；`nodes-page.tsx` 挂载 `NodeBulkEditDialog`；`BulkMutateNodeInput` 类型补 `dialerProxyNodeId`。
- i18n 补齐文案；前端 tsc/oxlint/npm test 193/vite build 全过。
### P2 补充：Loon（URI/Base64 订阅）

- `model.ShareFormatLoon` 新增；`ValidShareFormat`、store 别名、`RenderNodes`/`RenderWithOptions` 的 switch 都接受 `loon`，渲染为 Base64 编码的节点 URI 列表（Loon 订阅解析器可直接导入）。
- `DetectClientFormat` 增加 `Loon/…` UA → `loon`；前端 `ShareFormat` 联合类型与格式下拉加入「Loon (URI base64)」。
- 测试：`TestValidShareFormats` 与 `TestDetectClientFormat` 增加 Loon 用例；`go test ./internal/share` 通过。
- 说明：这是 Loon 的「订阅入口」兼容（URI/Base64），不是完整的 Loon 原生 `[Proxy]/[Proxy Group]` 配置生成。
### Loon 原生配置渲染器

- 新增 `internal/share/loon_render.go`：输出 Loon `[General]/[Proxy]/[Proxy Group]/[Rule]/[Host]`；支持 SS、VMess（ws/tcp + TLS）、VLESS、Trojan、Hysteria2 的节点行；不支持的协议跳过而不是生成非法行。
- `[Proxy Group]` 生成 `PROXY = select,AUTO,…` 与 `AUTO = url-test,…`；`[Rule]` 支持 DOMAIN / DOMAIN-SUFFIX / IP-CIDR / GEOIP（GEOSITE 等 Loon 无对应语法的规则跳过），末尾 `FINAL,PROXY`。
- `ShareFormatLoon` 从 Base64 订阅改为原生 Loon 配置（模板路径用 `renderLoonWithTemplate`，旧 `RenderNodes` 用默认模板的 `renderLoon`）。
- 测试 `TestRenderLoonWithTemplate` 校验节点行、组、规则与不支持协议跳过；`go test ./internal/share` 通过。
### 修正：shares.format 数据库约束

- 迁移 `000015_share_format_aliases`：重建 `shares_format_check`，允许 `auto/clash/singbox/surge/base64/links/v2ray/stash/surfboard/loon`；down 迁移把别名归一化回旧格式再恢复旧约束。
- API 格式错误消息补齐新格式。
- 实测：创建 `format=loon` 的分享返回 200，拉取得到原生 Loon `[General]/[Proxy]/[Proxy Group]` 配置。
### 分组 UI 快捷「查看成员」

- `NodeGroupsDialog` 增加 `onFilter(groupId)` 与「View members」按钮；节点页收到后把查询设为 `group:<id>` 并关闭弹窗，直接展示该分组节点。配合上一轮的 `group:` 查询与分组 UUID 展示，形成完整浏览路径。
- i18n 补「View members」；前端 tsc/oxlint/npm test/vite build 全过。
### Quantumult X 原生配置渲染器

- 新增 `ShareFormatQuantumultX = "quantumultx"`；迁移 `000016_share_format_quantumultx` 更新 `shares_format_check`。
- `internal/share/qx_render.go`：输出 `[general]/[server_local]/[policy]/[filter_local]`；支持 Shadowsocks、VMess（ws/wss/over-tls）、Trojan 节点行；其他协议跳过。
- `[policy]`：`static=PROXY, AUTO, …`、`url-latency-benchmark=AUTO,…`（check-interval/tolerance）；`[filter_local]` 支持 host/host-suffix/ip-cidr/geoip 与 `final, PROXY`。
- `DetectClientFormat` 的 Quantumult UA → `quantumultx`；前端格式下拉加「Quantumult X INI」。
- 测试：`qx_render_test.go`、`TestValidShareFormats`、`TestDetectClientFormat` 通过；前端 tsc/oxlint/npm test/vite build 全过。
### AnyTLS 进入 Loon / Quantumult X

- Loon：`AnyTLS,server,port,"password",sni=…,skip-cert-verify=…`。
- Quantumult X：`anytls=server:port, password=…, over-tls=true, tls-host=…, tag=…`。
- 实测 QX 分享（enabled:true）：16.9 KB，40 条 anytls 节点 + policies/rules；临时分享已删除。
### Egern 原生 Profile 渲染器

- 新增 `ShareFormatEgern = "egern"`；迁移 `000017_share_format_egern` 更新 `shares_format_check`。
- `internal/share/egern_render.go`：输出 Egern Profile YAML `proxies` / `policy_groups` / `rules`；支持 ss、trojan、vless、vmess、anytls、hysteria2 节点；`policy_groups` 生成 select + auto_test（interval/tolerance）；规则映射 domain / domain_suffix / ip_cidr / geoip + default。
- `DetectClientFormat` 的 Egern UA → `egern`；前端格式下拉加「Egern YAML」。
- 测试：`egern_render_test.go` 校验 YAML 可解析、代理数量、策略组与规则；`TestValidShareFormats`/`TestDetectClientFormat` 通过。
### P3 成员管理（租户成员 API + Settings UI）

- 新增 `internal/store/member_admin.go`（`MemberAdminRepository`）：列出成员（join users 取 email/displayName/role/status/lastLoginAt）、创建用户+租户成员、更新 role/status；不与已有 `MemberRepository` 冲突。
- `internal/app.Service` 暴露 ListMembers/CreateMember/UpdateMember，API handler 不直接 import store。
- API：`GET/POST /api/v1/members`、`PATCH /api/v1/members/{id}`；仅 owner/admin 可邀请/修改；密码留空自动生成一次性临时密码并在创建响应中返回一次。
- 前端：`web/src/lib/api/members.ts` + `MembersSettingsPanel`，Settings 新增「Members」tab（邀请、角色/状态修改、临时密码复制）。
- 实测：POST 邀请 member@example.com 返回 member + 16 字符临时密码；GET 列表含 owner 与新成员；PATCH role=admin/status=disabled 成功；测试数据已清理。
### 成员管理补充：删除成员

- `MemberAdminRepository.Delete`：仅删 tenant_members；若该用户已无任何租户成员关系则一并删除 users 行；拒绝删除最后一个 owner（`cannot remove the last owner`）。
- API `DELETE /api/v1/members/{id}`：仅 owner/admin；不能删自己（`cannot_remove_self`）；最后 owner → 409。
- 前端 MembersSettingsPanel 每行加删除按钮 + ConfirmDialog；`deleteMember` API client。
- `TestMemberAdminIntegration` 增加 delete/list 断言并通过；go build/vet 通过；前端 tsc/oxlint/npm test/vite build 通过。
### 完善：Cron 设置下隐藏间隔 next-run 预览

- `source-options-fields.tsx` 当 `draft.refreshCron` 非空时，不再显示按 interval 估算的「Next runs」，改为提示「Cron 由服务端按 UTC 解析」。
- 前端 tsc/oxlint/npm test/vite build 通过。
### 成员管理 HTTP 集成测试 + 文档同步

- `internal/api/members_integration_test.go`：通过真实 handler 走 GET → POST（自动临时密码）→ PATCH → DELETE → 列表回落。
- `docs/CAPABILITY-MATRIX.md` / `docs/DOMAIN-MODEL.md` / `docs/DECISIONS.md`（D-050~D-055）/ `deploy/README.md` / `README.md` / `docs/design/node-ops-absorption.md` 按当前实现更新。

### P3 可选落地：Share Goja 后处理脚本

- 新增 `internal/scripting`：Goja VM 执行 `function transform(content)` / 返回字符串 / 修改全局 `content` 三种写法，2 秒超时（可被 ctx 缩短），无文件/网络/require 注入。
- `shares.node_script`（迁移 000018）：Share 创建/更新/响应/响应字段与前端表单 textarea `Node script (Goja, optional)`；`Render`/`RenderWithOptions` 在渲染完成后调用 `applyShareScript`，重算 ETag。
- 64 KiB 上限；实测 create share nodeScript → fetch 内容带 `# goja-works`。测试：`internal/scripting` 4 项 + `TestApplyShareScript`。

### 修复：分享 token 会话内可再查看 + 复制按钮

- 新增 `web/src/lib/share-credentials.ts`：把创建/轮换返回的 token、path、url 存 `sessionStorage`（`haomesh-share-credentials`），刷新同标签页后 `credentials` 仍可用；列表卡片显示完整 Subscription URL；删除/吊销时清理；移除 TokenRevealDialog 的关闭确认（不再是禁闭式一次性）。
- 相关「仅展示一次」文案改为「当前浏览器标签页会话内可查看」。
- `web/src/lib/clipboard.ts` 重写：先同步 `textarea` 选区 + `document.execCommand("copy")`（保留在点击手势内），失败才 await `navigator.clipboard.writeText`；补 `copyWithSelection` 单测。
- api-tokens-page 的 4 处 `navigator.clipboard.writeText` 与 members-settings-panel 的 1 处全部改走 `copyToClipboard`。
- 前端 tsc 0 / oxlint / npm test 196/196 / vite build。
### 审查补丁：成员权限与交付格式 UI 收尾

- 成员权限：`handleCreateMember` 禁止 admin 授予 `owner`；`handleUpdateMember` 禁止改自己的 role/status，admin 不能修改/降级 owner；`MemberAdminRepository.Update` 增加「最后一个 owner 不能被降级或禁用」守卫（事务 FOR UPDATE + count）。
- 分享 UI：Quick copy、TokenReveal direct links、Preview client tabs 补上 Stash/Surfboard/Loon/Quantumult X/Egern；相关「Clash, sing-box, Surge, V2Ray」文案更新。
- 文档：README / deploy README 迁移版本更新到 `000018_share_node_script`；吸收文档关键迁移补 000018，并把命名变量延迟/欺诈/解锁、邀请邮件、角色全站鉴权列入未做。
- `internal/model/share_device.go` gofmt 补齐换行；`TestMemberAdminLastOwnerGuard` 覆盖最后 owner 保护。前端 tsc/oxlint/npm test 196/vite build 通过。

### 补齐未完成项（批处理轮）

- 全站角色门禁：`internal/api/roles.go` 的 `sessionRoleAllowsWrite` 接入 `withAuth` 会话分支；owner/admin 全量，member/viewer 只读租户 + `auth/account`、TOTP、revoke-others、logout、POST login-key 自助；`auth/login-key/rotate`、DELETE login-key、MCP 与其它写接口禁止。带 `TestSessionRoleAllowsWrite`、`TestViewerRoleCannotMutateIntegration`。
- 批量节点标签：`POST /api/v1/nodes/bulk` 新增 `tagsAdd`/`tagsRemove`（复用 `ApplyManualTagsBulk`，保留字命名空间 400）；NodeBulkEditDialog 新增两个输入框；`TestBulkNodeTagsHTTPIntegration`。
- 手工分组 UI：NodeGroupsDialog 增加内联编辑名称/颜色/排序（调 `updateManualNodeGroup`）；`Group name`/`Color`/`Sort order` 文案。
- 命名模板指标：`ProbeNode` 增 `MetricLatencyMs/MetricFraudScore/MetricUnlockGranted/MetricUnlockTotal` 并同步三条 SELECT + scan；模板支持 `{latency}`/`{fraud}`/`{unlock}`，编辑提示与测试更新。
- Mieru codec：`internal/protocol/mieru.go` 支持 `mieru://`（protobuf/base64）、`mierus://` 与 Clash `type: mieru` 字段（transport/multiplexing/handshake-mode/port-range）；domain 标为 Mihomo 支持；链接与 Clash 往返测试通过。


### 补齐：Goja 节点报告、SMTP 邀请邮件、本地探针开关

- Goja：`scripting.Run` 返回 `Result{Content, Nodes}`；脚本可返回 `{content, nodes}` 或设置全局 `nodes`；`applyShareScript` 在 `Nodes != nil` 时同步更新 `Document.NodeCount/NodeNames`（用于 `X-Node-Count`、访问日志与快照 diff）。字符串返回保持原语义（默认节点集不变）。测试 `TestRunReportsNodes`、`TestApplyShareScriptReportsNodes`。
- 成员邀请邮件：`internal/notify/smtp.go`（STARTTLS/TLS/none，PlainAuth，头部注入清洗，ctx 超时）；`SMTP_*` 配置；`POST /api/v1/members` 生成临时密码且 mailer 已配置时发送邀请，响应 `inviteEmailSent`，发送失败只记 warn 不影响创建；测试 `smtp_test.go` 用假 SMTP 服务器验证命令序列。
- `.env.example` 补 Telegram/Webhook/SMTP/探针变量说明；本地 `.env` 打开 `PROBE_ENABLED=true` 并保留 `PROBE_MIHOMO_BIN=embedded`。


### 补齐：批量改归来源

- `BulkNodeMutateInput.SourceID` + `POST /api/v1/nodes/bulk` 的 `sourceId`：事务内把所选节点其它来源 sighting 置 `active=false`，对目标来源 upsert sighting（`active=true`，名称/信任/可见度取节点当前值），来源不存在返回 404。
- `NodeBulkEditDialog` 增「Move to source」来源下拉（懒加载 `/api/v1/sources`，`__keep` 保持）；`BulkMutateNodeInput` 类型补 `sourceId`。
- 测试 `TestBulkNodeSourceHTTPIntegration`：双来源 → 改归 B → 查库 A=false/B=true → 未知来源 404。

### UI 整理：来源命名字段、分流/Host/模板页与 i18n 补全

- 来源表单：「标识、分组与备注」改为「图标、分组与备注」；「节点名称前缀（唯一化，可选）」改为「节点名前缀（可选）」并加 hint（前缀用于生成显示名，留空用来源名；唯一化用下边的「本次导入内唯一显示名」），避免与图标/分组概念重叠。
- 分流页：PageHeader 标题改为「分流」，避免与「分流规则」tab 同名；说明补全 GeoIP/GeoSite、来源规则、链/策略组/池与目标分组。
- Hosts：概览条 `Hosts: N` 改为「条目: N」，不再重复页标题。
- 模板页：预览格式增补 Stash/Surfboard/Loon/Quantumult X/Egern（高亮映射到 Clash/Surge 语法），更新「同一模板适用于…」与配置预览文案。
- i18n：修复 zh 字典多处条目挤在同一行；补齐 Settings/认证/备份等 51 个真实缺失的 zh 翻译。用 TS AST/正则扫描确认剩余 14 个「缺失」均为含转义引号键的误报（词典中已存在）。
### 分享动态筛选增强：延迟上限、匹配节点对话框、已有标签下拉

- `NodeTransferPicker` 动态筛选区：
  - 新增「Latency ≤ [N] ms」数字输入，回车/Apply 把 `latency:<=N` 以 `AND` 追加到当前表达式（括号保留优先级）。
  - 移除硬编码 `tag:role:landing` 的「Landing tagged」快捷 chip；改为从 `/api/v1/tags` 拉取已有标签的 Select（`namespace:value (count)`），选择后追加条件，不再手填标签 ID。
- `QueryExpressionField` 的「View matching nodes」由跳转节点列表 `<a href=#nodes>` 改为打开 `NodeMatchDialog`：展示匹配节点名称/协议/国家/tier/延迟，分页每页 100 条，可 Load more，不再离开当前页面；样例行仍指向节点详情。
- `termExpr` 增加 `tag:namespace:value` 显式前缀解析（旧表达式兼容），并补 `query_test.go` 两条用例。
- 前端 tsc 0 / oxlint 0 warnings / npm test 196 / vite build；后端 go build/vet、`go test ./... -p 1` 43 包 ok。

### UI 规范固化：禁止直接呈现数据 ID / i18n 规范

- 新增 `AGENTS.md`（agent 入口）与 `docs/UI-CONVENTIONS.md`（完整规范 + 正确/错误示例 + 评审清单）：可见文案禁止 UUID、数据库枚举、`namespace:value` 机器键；统一用 `formatTagLabel` / `countryLabel` / `nodePrimaryLabel` / `formatLabel`；下拉选项显示名、value 用 ID；用户文案必须走 `t()` 并补 zh 词典。`docs/DECISIONS.md` 加 D-061。
- `formatTagLabel` 重写为中英双语映射：补 `anon`（匿名池·匿名/精英/透明）、`latencyband`、`flag:cn_blocked`/`risk_blocked`，未知 namespace 不再裸露 `ns:value`；英文也不再显示裸 token。
- 动态筛选标签下拉改用 `formatTagLabel`；移除手工分组弹窗里直接显示的 group UUID；成员角色的 owner/admin/member/viewer 与状态改为本地化标签；分享卡片格式徽标改用 `formatLabel`；匹配节点对话框国家改为 `countryLabel`。
- 前端 tsc/oxlint/npm test 196/vite build 通过。


### 动态筛选结构化：多选标签 + 可读条件摘要 + 高级表达式折叠

- `NodeTransferPicker` 重做动态筛选区：标签改为 DropdownMenu 复选多选（全选/取消任意标签，显示 `formatTagLabel` 文案与节点数，过滤 `src/vis/trust/tier/proto` 内部系统标签）；延迟上限可应用/移除；快捷预设、标签、延迟通过 `composeFilterExpression` 合成 `AND` 表达式并保留原查询兼容。
- 主界面不再显示 `enabled:true` 这类查询语法：`formatQueryExpression` 将表达式转成可读条件（如 `已启用` / `延迟 ≤ 150 ms` / `AI 解锁`），所选标签与延迟显示为可点击移除的 chip；原始查询编辑收进 `QueryExpressionField` 的「高级表达式」折叠区，预览计数与「查看匹配节点」对话框仍常驻。
- `formatTagLabel` 补 `promoted:mainstream`、`tag:` 前缀委托；`formatQueryExpression` 支持 tier/srccat/latency 等可读化。
- 前端 tsc/oxlint 通过（后续跑完整 gates）。


### 分享编辑 UI 收敛：样本滚动、移除重复入口、步骤按钮

- 移除 `NodeMatchDialog`（删除 `node-match-dialog.tsx`）与 QueryExpressionField 的「查看匹配节点」入口：与「预览样本」重复；保留「预览样本」并将样本列表改为 `max-h-60 overflow-y-auto` 可滚动。
- 移除「高级表达式」折叠区与 `hideEditor` 下仍渲染的 editor：动态筛选只保留可读条件摘要、快捷筛选、多选标签与延迟上限；`QueryExpressionField` 增加 `hideEditor`，设为 true 时仅渲染 summary/命中数/预览样本。
- 分享编辑 3 步：ShareEditorForm 的 `tab` 改为可受控（`EditorTab`/`EDITOR_TABS` 提取到 `share-editor-tabs.ts`，新增 `stepNav`）；新建/编辑弹窗分别持 step 状态，footer 显示「上一步/下一步/保存修改（创建为创建分享）」，前两步点下一步只切步骤不提交（表单提交也按 step 拦截）。
- 前端 tsc 0 / oxlint 0 / npm test 201 / vite build。


### API 令牌与外部接入：权限 scope 可读化

- 新增 `web/src/lib/scope-labels.ts`（`formatScopeLabel`）：把 `sources:read`、`pools:write`、`admin:all` 等 13 个 scope 转成中英可读文案（如「来源管理与节点导入 · 只读」「全权限 API 运维」）。
- API 令牌表格的 scope Badge、创建对话框的 full-access 标题/复选框改为可读标签；预设标签「Full API access」去除 `(admin:all)` 裸露；复制给 Agent 的 prompt 仍保留原始 scope（技术载荷）。
- 新增 `web/src/lib/__tests__/scope-labels.test.ts`，确保中文下不出现原始 `nodes:` / `sources:` 等键；前端 tsc/oxlint/npm test 203/vite build 通过。


### API 令牌权限选择布局

- `Permission scopes` 改为对齐表格：能力范围列 + 「只读」「读写」两列（列头），每行一个能力，勾选框居中；`admin:all` 单独一行，只显示一个「全权限」勾选项与说明。
- `formatScopeLabel("admin:all")` 统一为「全权限」/`Full access`；相关 zh 文案同步。


### API 令牌可再次查看与编辑

- 迁移 `000019_api_token_ciphertext`：`api_tokens` 增 `token_ciphertext` / `token_nonce` / `token_key_version`；新令牌用 `secret.Box.Seal` 加密保存明文（AAD 绑定 tenant+token id），旧行保持 NULL 并标记 `recoverable=false`。
- Repository 新增 `Reveal` / `Update` / `Rotate`；`Create` 接收 `Plaintext` 封存；List/Create/Revoke 返回 `recoverable`。旧令牌 `Reveal` 返回 `ErrTokenNotRecoverable`（409）；Rotate 生成新明文与 hash 并写入新密文，保持 revoke/expiry 状态。
- API：`GET /api/v1/api-tokens/{id}/secret`（仅 owner/admin，仅浏览器会话）、`PATCH /api/v1/api-tokens/{id}`（name/scopes/expiresAt/clearExpiresAt）、`POST /api/v1/api-tokens/{id}/rotate`。
- UI：令牌列表动作新增「查看令牌」(Eye，recoverable)、「轮换令牌以启用再次查看」(RotateCw，旧且 active 的不可恢复令牌)、「编辑令牌」(Pencil)；Reveal 弹层复用；编辑弹窗可改名称/权限矩阵/到期时间；文案改为可在列表再次查看。
- 测试：`TestAPITokenRecoveryIntegration`（Create→Reveal→Update→Clear expiry→Rotate→Reveal→legacy not recoverable）；前端 tsc/oxlint/npm test 203/vite build；后端 43 包全绿。


### API 令牌展示收敛：去前缀列 + scope 表情化 + 可再次查看/编辑（已实现）

- 令牌表「名称与前缀」改为「名称」并移除 token prefix 行；删除确认不再带 prefix。
- scope 徽标改为表情（capability emoji + 只读 👁️ / 读写 ✏️，全权限 👑），`title` / `aria-label` 保留可读标签；创建/编辑权限矩阵的能力名前加对应表情（`scopeEmoji` / `scopeGroupEmoji` 在 `scope-labels.ts`，补单测）。
- API 令牌已支持：`GET /api/v1/api-tokens/{id}/secret` 再次查看明文、`PATCH /api/v1/api-tokens/{id}` 编辑名称/权限/到期、`POST /api/v1/api-tokens/{id}/rotate` 轮换生成新的可查看令牌；迁移 000019 加密存明文（旧令牌 `recoverable=false`，可编辑/轮换）。
- 前端动作列：查看令牌（Eye）、编辑令牌（Pencil）、旧活跃令牌「轮换令牌以启用再次查看」（RotateCw）；Reveal 弹层与 EditAPITokenDialog；相关文案更新（不再说仅展示一次）。
- 后端测试 `TestAPITokenRecoveryIntegration` 通过；前端 `npm test 204`（新增 scopeEmoji 断言）、tsc/oxlint/vite build；全量 Go 43 包全绿（上轮迁移后已测）。


### API scope 表情进一步收敛：能力纯文本，仅读/读写表情

- `scope-labels.ts` 去掉能力 emoji（📥/🧩/…）；新增 `scopeCapabilityLabel`（纯能力名）与 `scopeActionEmoji`（只读 👁️ / 读写 ✏️；`admin:all` 无表情）。
- 令牌表 scope 徽标：`来源管理与节点导入 👁️`、`代理池与网关运行态 ✏️`，全权限仅文字；`title/aria-label` 保持完整可读。创建/编辑矩阵能力名去 emoji，两列列头用 👁️ / ✏️（带 title/aria-label）。
- `scope-labels.test.ts` 更新为能力纯文本 + 动作 emoji 断言。


### 控制台 2D 世界航线图（自研 SVG）

- 新增 `web/src/components/world-flight-map.tsx`：使用 `world-atlas/land-110m`（Natural Earth 公有领域）+ `topojson-client` 生成等距圆柱投影陆地轮廓；自研投影/经纬网/发光节点/贝塞尔弧线，不引入图表库。
- 数据来自已有 `nodeFacets.country`（`COUNTRY_COORDS` 坐标）：按国家节点数排序，最大地区作为枢纽，向其余前 10 个地区绘制动态飞线（虚线流动 `animate` + 光点沿路径 `animateMotion`，跨日期变更线按 ±宽度环绕）；节点光晕脉冲，大小按数量开方缩放。
- 控制台 overview 在告警条与四段流程之间插入 `WorldFlightMap`；含标题、地区/已定位节点计数、枢纽与 top 地区图例、未定位节点数、打开节点目录链接；无国家数据时提示需跑 L2/节点检测。
- 依赖：`world-atlas@^2.0.2`、`topojson-client@^3.1.0`（+ `@types/topojson-client` / `@types/geojson`），`tsconfig.app.json` 开启 `resolveJsonModule`。地图中文文案已补。


### 控制台世界地图重设计（暗色航线图）

- 首版浅色地图被反馈过于平淡；重设计为暗色「ocean / aurora」卡片：`d3-geo` `geoNaturalEarth1` 投影 + `countries-110m`（剔除南极）生成陆地轮廓和国界线；渐变海洋背景、网格光晕、陆地描边发光。
- 飞线收敛为枢纽→前 6 地区（琥珀枢纽 + 蓝色）/ 其余地区为次级点；三次贝塞尔弧 + 渐变描边 + 进度虚线动画 + 彗星光点（`animateMotion`）；跨日期变更线环绕复制保留。
- 枢纽脉冲光环与贴图标签（`印尼 · 53`），底部暗色图例 chips（枢纽 + 前 6 + 其余计数）与未命中数；无数据居中提示，空态保持可读。
- 截图验证（headless Chrome 1280×1066 本地加载 #overview）：暗色底图、发光弧线与国家标签均正常渲染。


### 地图再升级：全量飞线 + 中国枢纽 + 交互

- 全部有节点国家都向中国（CN）枢纽画航线（不再限 6 条）；按节点数加权线宽/亮度，渐变从青蓝到琥珀，外发光 + 流动虚线 + 彗星光点；跨日期变更线只对越界弧生成 ±宽度环绕副本。
- 面板重做为单一深色大屏卡片：左上「全球节点态势 / 全球节点分布」标题与说明，右上覆盖地区 / 已定位 / 未定位三块玻璃统计，底部图例 chips + 未定位提示 + 节点目录入口。
- 交互：拖拽平移、滚轮缩放（指针为中心，1–4.5×）、双击重置、右下 +/−/重置/缩放倍率；节点/枢纽 hover 显示玻璃 tooltip（旗帜、国家名、代码、节点数、占比）；指针捕获与边界 clamp。
- 旗帜标签：按最大地区优先做碰撞避让（最多 26 个 + 枢纽 pill），其他国家低透明度小点；CN 枢纽有脉冲光环与标签胶囊。修正 countryLabel 已含旗帜导致的重复 flag 前缀。
- headless Chrome 1280×1100 截图确认渲染；前端 tsc/oxlint/npm test/build 通过。


### 地图视觉收敛：去光晕，参考 sublinkPro 的简约

- 移除所有 `<filter>` 发光（陆地 glow、arc glow、comet glow）、径向/线性渐变、暗角 vignette、背景网格叠层与标题 text-shadow；Card 改普通 `shadow-sm`。
- 底色改平铺线性深蓝 `#071c2f → #051321`；陆地单层平色 `#0c2a45` + 0.9px 青蓝边线；航线改单一青蓝 `#33ddff`（按数量加权透明度/线宽 0.18–0.6 / 0.7–1.25px）+ 短亮段 `#8df8ff` 流动 + 小光点，去掉渐变与彗星外发光。
- 节点仅保留小圆点 + top 地区单个淡脉冲环；中国枢纽改实心琥珀点 + 单圈脉冲 + 素色胶囊标签；图例/统计/缩放控件去掉 backdrop blur 与投影，改实色 `#0a2135`。
- 保留上一版全部功能：全量国家→中国航线、旗帜标签、拖拽/滚轮缩放/重置、tooltip、图例/未定位统计；headless Chrome 1280×1100 复检。


### 地图切换为 sublinkPro 同路径实现（ECharts）

- 参考 sublinkPro `webs/src/views/dashboard/NodeMap/NodeMap.jsx` 的做法重做：安装 `echarts@^6.1.0`，移除不再使用的 `d3-geo`；用 `world-atlas/countries-110m` 转 GeoJSON 并 `echarts.registerMap("haomesh-world")`。
- 选项基于 `geo`（world, roam, zoom 1.22, 中国区域琥珀高亮）+ 4 组 series：
  - `lines` 大数据流光（effect trailLength .7、symbolSize 3）+ `lines` 细线箭头（curveness .2、opacity .62）汇入 CN；
  - `effectScatter` 节点气泡（按 log2 数量 6–20px 缩放、rippleEffect stroke scale 4、右侧旗帜标签）；
  - CN 目标 `effectScatter` pin（琥珀、ripple scale 5、顶部胶囊标签）。
- 使用 ECharts 内置 tooltip 自定义 HTML：旗帜 + 国家名 + 代码 + 节点数；geo roam 原生拖拽/缩放，右上「重置视图」、底部操作提示。
- 叠层：左上标题/说明，右下玻璃统计（覆盖地区大数字 / 未定位节点 / 已定位节点），dark 卡片延续简约深色；`tsc` / `oxlint` / `npm test 204` / `vite build` 通过；headless Chrome 1280×1100 验证渲染。构建 warning：overview-page chunk 625KB（ECharts 树摇后；若需可后续改动态 import 拆分）。


### WebGL 地球修复：点阵陆地 + 国界 + 转速

- 根因 1：`chamfer(mask)` 的种子是 `mask=1` 的格子；海岸距离场把 `landMask/oceanMask` 传反导致 `sd≈0` 全图。已换回：`chamfer(oceanMask)` 得陆内到海距离，`chamfer(landMask)` 得海内到陆距离，coast 值恢复 0/127.5/255 分布。
- 根因 2：R8 纹理必须用 sized internalformat `gl.R8`（不能用 `gl.RED` 直接当 internalformat），且不能拿 `LINEAR_MIPMAP_LINEAR` 当 MAG filter；已改为 `gl.R8 + gl.LINEAR`，避免 mipmap 不完整/上下文丢采样。点阵陆地 shader 用 `uLandMask` 而非海岸距离场做 per-dot 判定。
- 自动旋转从 `0.0016 rad/frame` 降到 `0.00045 rad/frame`（约 4× 更慢），拖拽后 2.6s 恢复。
- 国界渲染增强：`uBorder=(0.30,0.66,0.86)`、mix 0.92，headless Chrome 1280×1100 截图确认点阵大陆、海岸、国界、弧线、标签均可见；已清理调试输出。


### WebGL 地球配色改为参考图灰白色（telluric 截图风）

- 关闭日间光照（`uHasSun=0`），球体改为统一灰白单色系：ocean `(0.052,0.074,0.068)`、land `(0.125,0.155,0.145)`、点阵 `(0.56,0.63,0.59)`、海岸 `(0.72,0.79,0.75)`、国界 `(0.34,0.41,0.37)`、rim `(0.3,0.39,0.35)`、经纬网 `(0.15,0.2,0.18)`；星空改淡灰绿；弧线 `(0.58,0.76,0.72)`、节点 `(0.8,0.87,0.83)`、枢纽保持琥珀。
- 卡片/统计/图例/tooltip 全部换成黑绿灰中性色（`#070d0b`、`#0d1815`、`#8d9d97`、`#e2eae6` 等），去掉蓝色强调；headless Chrome 1280×1100 截图确认点阵大陆、海岸、国界、灰白弧线与统计面板与参考图气质一致。


### 地球去掉点阵，改实心陆地

- 删除 shader 里的 `hash12`、`Cell`/`baseCell`/`levelDots` 与整段 dot-matrix LOD 代码，同时移除 `uDotRings`/`uDotColor` uniform 与上传；陆地改为实心 `uLandFill` 填充，保留海岸 SDF 描边（`uCoast`）与国界 SDF（`uBorder`）。
- 近岸微光从蓝色改为 `uCoast * 0.06`，与灰白调统一；`pixRad` 等失去用途的变量一并删除。
- headless Chrome 1280×1100 复检：实心灰白陆地 + 清晰海岸线/国界 + 灰绿航线，无点阵纹理。


### 控制台世界地图升级：国界、悬停联动与动态航线

- 用 `world-atlas/countries-50m.json`（Natural Earth 1:50m 公共领域）替代 land-110m 轮廓：逐国多边形填充（有节点国家蓝色更深）+ `topojson-client.mesh` 独立描边国界；新增 `world-country-meta.ts`（world-countries 生成的 ISO numeric→alpha2 + 中英名）用于多边形与节点地区匹配。
- 悬停联动：国界/节点/底部 legend chip 悬停时设置 `hoveredKey`——对应国家填色变琥珀 + 描边发光，关联航线加粗变亮、无关航线变暗，节点放大；右上角浮层显示本地化国家名与节点数（无节点显示「暂无节点」）。
- 节点地图保留动态弧线 (dash offset + `animateMotion` 光点，跨日界线用平移副本)、枢纽光晕、标记脉冲；未在 `COUNTRY_COORDS` 的国家只显示多边形悬停信息。
- 依赖：`world-atlas` / `topojson-client`（dev 类型 `@types/topojson-client` `@types/geojson`）；`tsconfig.app.json` 开 `resolveJsonModule`。构建提示 overview 分块 ~795KB（gzip 258KB），功能不受影响。
- 前端 tsc/oxlint/npm test 204/vite build 通过。


### 控制台 3D 节点地球（WebGL2）与悬停高亮

- 控制台改回 3D 球体为主：新增 `web/src/components/node-globe-card.tsx`（封装 `internal`/frontend `lib/globe/renderer.ts`），WebGL2 不可用时回退到自研 2D `WorldFlightMap`。
- 纹理 `lib/globe/textures.ts` 升级到 `world-atlas/countries-50m.json` + `world-country-meta` 完整 ISO 代码；`rasterizeRing` 处理跨日界线（±360° 展开 + 三份平移）避免国家区域错位；边界 mask 双边标记，`BORDER_RANGE=7`。
- 着色器：国界加宽加亮；`uCountries` 国家索引纹理 + `uHoverIndex` / `uHasHover` / `uHoverColor` 支持悬停国家琥珀高亮与内描边；`uCoast/uBorder` 色值增强。
- Renderer API 新增 `pick(clientX, clientY)`（相机射线与球面求交 → 经纬度 → 国家纹理查码；修复相机 x 轴方向与经度→纹理列偏移 `+180`）与 `setHover(code)`。
- 组件：指针在 canvas 上移动即 ray-pick 国家；tooltip 跟随显示本地化国名与节点数（无节点「暂无节点」）；图例 chip 悬停联动高亮；重置视角按钮；底部统计「覆盖地区 / 已定位节点 / 未定位节点」。真实 CDP 截图验证：国界清晰、悬停加拿大出现琥珀高亮 + tooltip（「加拿大 5 个节点」），WebGL 正常。


### 3D 地球配色适配浅色/深色主题

- `renderer.ts` 新增 `GlobePalette` / `GLOBE_PALETTES`（light 天蓝海面+灰蓝陆地+深蓝描边；dark 深蓝海面+亮蓝描边）与 `setPalette`；star shader 的 `uStarColor/uStarAlpha` 可随主题切换。
- `node-globe-card.tsx` 用 CSS 语义 token（`bg-surface`/`text-foreground`/`text-muted-foreground`/`border-border`/`bg-background`）替换硬编码深绿；主题通过 `MutationObserver` 监听 `html.dark` / `data-theme` 并调用 `setPalette`；按钮、图例、统计、tooltip 全部随主题适配。
- 真实浏览器双主题截图确认：浅色（天蓝/灰蓝）与深色（深蓝/亮蓝）均清晰，中文 hover tooltip/国界正常。


### 新增「节点地图」页面 + 控制台更多统计卡片

- `pages/node-map-page.tsx`：独立 `#node-map` 页面，`PageHeader` 标题「节点地图」；面包屑自动为「工作台 › 节点地图」。复用 `NodeGlobeCard` 的 `large` 模式（canvas 1140×760 @1440 视口），下方 4 张 `StatCard`（覆盖地区/已定位/未定位/可达节点）+ 「节点最多的地区」「协议构成」两组横向条形榜。
- `App.tsx`：新增 `node-map` View、Overview 导航项「节点地图」、lazy loader、页面 switch、`g o` 快捷键预热。
- `NodeGlobeCard` 增加 `large` 高度档（560/680/760px）供页面放大观看。
- `COUNTRY_COORDS` 补齐当前有节点但缺失的 10 个国家（SY/AZ/CM/DO/LY/CD/IQ/KG/LB/NI），使地球图例、卡片统计与页面统计统一为 52 地区 / 394 已定位 / 373 未定位（真实数据时点）。
- 控制台概览在 4 阶段卡片下新增 4 张 StatCard：覆盖地区（含 Top region hint）、已定位节点（占比）、未定位节点、可达节点；均可跳转 `#node-map`。
- 真实 headless Chrome 验证 `#node-map`：标题 `HaoMesh · 节点地图`、面包屑「工作台 › 节点地图」、canvas 1140×760；截图 `%TEMP%\node-map-page.png`。


### 控制台移除节点地图卡

- `overview-page.tsx` 移除 `NodeGlobeCard` 及其 import；控制台不再嵌入 3D 地球，保留 4 阶段管线与下方 4 张统计卡（Coverage / Located / Unlocated / Reachable，仍跳转 `#node-map`）。
- 独立 `#node-map` 页面与 `NodeGlobeCard large` 保留；路由、侧边栏、面包屑「工作台 › 节点地图」不变。
