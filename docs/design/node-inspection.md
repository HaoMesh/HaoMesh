# 节点检查（ip.cx 风格）

本文档描述 `internal/engine/inspection` 的检查项契约、状态语义、数据来源与 UI 投影。检查只允许访问配置中的白名单 URL，不接受用户任意 URL；所有请求都经节点会话（短生命周期 Mihomo 进程）发出，从而观察节点真实出口。

## 1. 检查项与状态

- 检查 ID 固定为：`ip_properties`、`geolocation`、`multi_geo`、`local_network`、`connectivity`、`ai_unlock`、`webrtc_leak`、`dns_leak`、`cloudflare`、`cdn_hit`。
- 每项返回 `status: ok | blocked | unknown | error`、结构化 `data` 与脱敏后的 `evidence`。`blocked` 不能被当作“可用”；`unknown` 不能被当作“无泄露/无风险”。

## 2. IP 画像（`ip_properties` / `geolocation`）

默认目标顺序（可用 `INSPECTION_TARGETS_JSON` 覆盖；租户 `detection_target_configs` 中 `ip_profile` 的 target 会排在最前，内置 enrich 源自动追加）：

1. `https://my.ippure.com/v1/info`：`fraudScore`（0–100，越高越差）、`isResidential`、`isBroadcast`、`asOrganization`、geo。
2. `http://ip-api.com/json/?fields=...`（免费 HTTPS 不可用）：`proxy`、`mobile`、`hosting`、`isp`、`org`、`as`、`asname` 与 geo。
3. `https://ipwho.is/`：`connection.{asn,org,isp,domain}`、时区、大陆/大洲码、geo。
4. `https://ipinfo.io/json`：hostname、org、loc、时区兜底。

多源合并规则：

- 字段按配置顺序取第一个非空值；任一 provider 失败只记录到 `sources.<provider>`，不丢弃其他 provider 的结果；全部失败时返回 `error`（无 HTTP 响应）或对应 HTTP 状态。
- `country` 输出两位国家码（优先 `country_code/countryCode`），全称放 `countryName`；这样节点列表 `metric_country`、国家标签和 UI 旗帜不会把 “China” 当国家码。
- `asn` 规范为 `AS<数字>`；`org` 为去掉 AS 前缀的组织名，`asOrg` 保留 AS 持有组织，`isp` 独立。
- `type` 归一为 `residential | datacenter | mobile`（显式字段/ippure 住宅标志/ip-api mobile+hosting 推导）。`native` 由 ippure `isBroadcast` 取反得到（仅在该 provider 返回时存在，不臆测）。
- `proxy`/`threat`/`vpn`/`tor`/`hosting`/`relay`/`mobile` 仅在至少一个 provider 明确返回对应布尔值时输出；`threat` 缺省时由 proxy/VPN/Tor/relay 推导；不把“缺数据”显示成“安全”。
- `sources` 记录每个 provider 的 `status` 与关键字段摘要，用于前端列出“哪些库提供了数据”。

`geolocation` 复用同一多源管线，输出 `country/countryName/region/regionCode/city/postalCode/lat/lon/tz/continent/continentCode/ip/sources`。

## 3. 多库定位（`multi_geo`）

默认对比 `ipinfo.io`、`api.ip2location.io`、`api.db-ip.com`、`ipwho.is` 四家（响应中只接受合法两位国家码）。任一家返回空/限流消息时标记该 provider 为 `unknown` 而不计为分歧；`agreement` 为 true 时所有成功 provider 国家相同，`mismatch` 列出不一致国家码。

## 4. 出口回显（`local_network`）与 Cloudflare/CDN

- `local_network` 经 `www.cloudflare.com/cdn-cgi/trace` 获取 `visibleIp`、`ipVersion`、`protocol`、`tls`、`warp`、`cfNode`（Cloudflare colo，如 LAX/HKG/DEF，优先 `colo`，无则回退 `loc`）、`cfLoc`（国家码）、`http`、`sni`。
- `cloudflare` 检查响应头 `cf-ray`/`cf-cache-status`/`server` 并保存全部 trace 键值到 `detail`。
- `cdn_hit` 解析 Cloudflare、CloudFront、Akamai、Fastly、Varnish 的典型边缘/PoP/缓存响应头；默认仅探测 Cloudflare trace 目标，多 CDN 目标可经配置添加。

## 5. 连通性、解锁与泄露项

- `connectivity` 默认验证 Google/gstatic 204 与 Cloudflare trace；开启严格策略时校验真实 204、trace 载荷，检测“gstatic 通但 Google 被重定向/劫持”的假阳性延迟（`falsePositiveLatency`）；`usable` 仅在严格状态全通过时为 true。
- `ai_unlock` 按检测目标配置（默认内置 OpenAI/ChatGPT/Claude/Gemini/Perplexity/Grok/Netflix/YouTube/Disney+/Spotify/TikTok 等）逐项探测，识别 HTTP 403/429/451、CF challenge、WAF、地区限制文案，输出 `perProvider`、`granted`、`blockedSlugs`。
- `webrtc_leak` / `dns_leak`：服务端无法执行浏览器 WebRTC 候选收集或本机 DNS 解析，固定返回 `unknown` 并附 `hint` 明确提示需客户端浏览器测试；不产生“无泄露”结论。

## 6. 持久化与投影

- 检查结果写入 `node_inspections.results`（JSONB，按 check id）与 `node_inspection_runs` 历史；`node_inspections` 每个节点一行（D-047），失败不覆盖上次成功结果。
- 完成检查后更新节点指标：欺诈分（`ip_properties.data.fraudScore`）、IP 类型、unlock 计数/排名、连接平均延迟、国家（优先 `multi_geo` 的 `countries.ipinfo.io`，其次任一成功国家，再 `geolocation.country`）、退出 IP（`ip_properties.ip`/`local_network.visibleIp`/Cloudflare trace `ip`）；并依据解锁结果写 `cap:<slug>` 标签。
- 原始 IP/UA 不写入检查证据；`evidence` 经控制字符清洗并限长。`sources` 仅保存脱敏摘要。
