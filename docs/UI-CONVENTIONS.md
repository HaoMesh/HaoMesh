# HaoMesh 界面文案与展示规范

适用于 `web/src` 下所有页面、对话框、筛选器、徽标与通知模板。

## 1. 禁止直接把数据 ID 当展示文案

- **可见文字不使用**：UUID（节点 / 分组 / 来源 / 分享 / 代理池 / 用户 ID）、数据库枚举原始值、机器键名（`cap:ai`、`anon:elite`、`role:landing`、`flag:cn_blocked`、`quantumultx` 等）。
- 值可以使用原始 ID（作为 `<SelectItem value>`、请求参数、表格 key、`data-*`），但**渲染给用户看的文字必须是人类可读的本地化标签**。
- 原始 ID 最多放进 `title` / 复制按钮的载荷 / 明确的「技术信息」区，不作为主文案。
- **查询表达式/筛选条件同理**：动态节点筛选的默认界面必须展示可读条件（如「已启用」「延迟 ≤ 150 ms」「AI 解锁」）与可移除标签；原始查询语法（如 `enabled:true`）不能进入主界面。若确有高级输入需求，只可放在显式折叠的开发者区域；分享动态筛选当前直接使用结构化 builder，不暴露 raw query。
- **多选筛选**：标签等可组合条件必须支持多选（复选菜单 + 已选条件 chip），不能一次只能选一个。

### 正确做法

| 场景 | 错误 | 正确 |
| --- | --- | --- |
| 标签 | `cap:ai (151)`、`anon:elite (375)` | `AI 解锁 (151)`、`匿名池 · 精英节点 (375)` |
| 国家 | `country:jp` | `日本 (JP)` |
| 节点名 | `8b1e…-uuid` | 节点展示名（alias / note / displayName），ID 只做 key |
| 来源 / 分组 | 直接显示 source id / group id | 显示来源名 / 分组名；需要 ID 时提供复制按钮 |
| 协议 | 内部枚举 | 协议显示名（SS、VLESS…） |
| 分享格式 | `quantumultx` | `Quantumult X INI`（通过 `formatLabel` / `FORMAT_OPTIONS`） |

### 统一入口（不要在页面里各写一套）

- 标签 → `web/src/lib/tag-labels.ts` 的 `formatTagLabel(tag, lang)`。新增 tag namespace 时只改这个映射表（中英都要），不要回退到 `${ns}:${val}`。
- 国家/地区 → `countryLabel()`（`node-format.ts`）/ `COUNTRY_COORDS`。
- 节点展示名 → `nodePrimaryLabel()` / `nodeTitle()`，不要回退显示节点 UUID（除非确实没有名称，此时显示「未命名节点」）。
- 日期/延迟/流量/协议 → `formatDateTime`、`formatLatency` 等既有 helper。
- 分享客户端格式 → `FORMAT_OPTIONS` / `formatLabel`。

### 下拉框特别规则

从 API 拉选项时，**选项文本用名称/本地化标签，value 用 ID**。内部系统标签（如 `src:<uuid>`、`vis:*`、`trust:*`、`proto:*`）不要混进用户可选标签列表，除非该页面明确要按这些维度筛选。如果接口只返回 tag 的 `namespace` + `value`，必须经 `formatTagLabel()` 转成展示文案；如果接口只返回 ID，应先从对应列表接口补名称，不能直接把 ID 塞进 `<SelectItem>` 的 children。

## 2. 所有用户可见文案走 `t()`

- 英文是源 key，中文词典在 `web/src/i18n/zh/`（按域拆分）。新增英文 `t("...")` 必须同步补中文条目；不要在 TSX 里写 `lang === "zh" ? ... : ...` 的内联双语。
- 映射表（如 `formatTagLabel`）的中英双语本身是允许的，但须保持两套齐全。
- 提交前跑：
  - `npx tsc -b`
  - `npx oxlint`
  - `npm test`
  - `npm run build`
- 可用 `web` 下的 i18n key 扫描（正则扫描 `t("…")` 与 `zh/*.ts`）检查新缺漏；含转义引号的 key 需人工复核。

## 3. 评审清单（UI 相关 PR）

- [ ] 页面上是否出现 UUID / 机器键名 / 未翻译枚举？
- [ ] 下拉、徽标、提示条是否使用展示名而不是 id？
- [ ] 新增文案是否补了中文词典？
- [ ] `tsc` / `oxlint` / `npm test` / `npm run build` 是否通过？
