package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"nodehub/internal/model"
	"nodehub/internal/tenancy"
	"strings"
	"time"
)

const (
	upstreamDomainAll              = "all"
	upstreamDomainTemplates        = "templates"
	upstreamDomainRouting          = "routing"
	upstreamDomainHosts            = "hosts"
	upstreamDomainDetectionTargets = "detection_targets"
	upstreamDomainTagRules         = "tag_rules"
)

type upstreamPresetInfo struct {
	ID             string `json:"id"`
	Domain         string `json:"domain"`
	Category       string `json:"category,omitempty"`
	Name           string `json:"name"`
	Description    string `json:"description"`
	SourceLabel    string `json:"sourceLabel"`
	SourceURL      string `json:"sourceUrl"`
	UpstreamRawURL string `json:"upstreamRawUrl,omitempty"`
	ItemCount      int    `json:"itemCount"`
}

type syncUpstreamPresetRequest struct {
	Domain        string   `json:"domain"`
	PresetID      string   `json:"presetId"`
	Category      string   `json:"category"`
	ItemName      string   `json:"itemName"`
	ItemNames     []string `json:"itemNames"`
	RuleSetID     string   `json:"ruleSetId"`
	Mode          string   `json:"mode"`       // "add" (仅添加不存在的) 或 "replace" (覆盖更新，默认)
	TemplateID    string   `json:"templateId"` // 可选：将标准策略组/字段合并到指定模板
	SourceMode    string   `json:"sourceMode,omitempty"`
	CustomURL     string   `json:"customUrl,omitempty"`
	CustomContent string   `json:"customContent,omitempty"`
}

type syncUpstreamPresetResponse struct {
	Domain   string `json:"domain"`
	PresetID string `json:"presetId,omitempty"`
	ItemName string `json:"itemName,omitempty"`
	Mode     string `json:"mode"` // "remote" or "builtin"
	Imported int    `json:"imported"`
	Updated  int    `json:"updated"`
	SyncedAt string `json:"syncedAt"`
	Message  string `json:"message"`
}

func upstreamPresetCatalog() []upstreamPresetInfo {
	return []upstreamPresetInfo{
		// Templates & Proxy Groups
		{
			ID:             "nodehub-standard",
			Domain:         upstreamDomainTemplates,
			Name:           "标准全能模板",
			Description:    "全客户端通用 · 自动测速、地区优选、防 DNS 泄漏与广告过滤",
			SourceLabel:    "HaoMesh Standard",
			SourceURL:      "",
			UpstreamRawURL: "",
			ItemCount:      1,
		},
		{
			ID:             "nodehub-minimal",
			Domain:         upstreamDomainTemplates,
			Name:           "极简日常模板",
			Description:    "全客户端通用 · 轻量策略组与国内加密 DNS",
			SourceLabel:    "HaoMesh Standard",
			SourceURL:      "",
			UpstreamRawURL: "",
			ItemCount:      1,
		},
		{
			ID:             "nodehub-full",
			Domain:         upstreamDomainTemplates,
			Name:           "精细分流模板",
			Description:    "全客户端通用 · 全量策略组、故障转移与精细分流",
			SourceLabel:    "HaoMesh Standard",
			SourceURL:      "",
			UpstreamRawURL: "",
			ItemCount:      1,
		},
		// Routing Rules
		{
			ID:             "meta-rules-dat",
			Domain:         upstreamDomainRouting,
			Name:           "MetaCubeX · 核心分流规则集",
			Description:    "局域网直连、中国大陆直连、去广告与主流 AI/开发/流媒体代理规则",
			SourceLabel:    "MetaCubeX/meta-rules-dat",
			SourceURL:      "https://github.com/MetaCubeX/meta-rules-dat",
			UpstreamRawURL: "https://api.github.com/repos/MetaCubeX/meta-rules-dat",
			ItemCount:      len(builtinMetaRulesDat()),
		},
		{
			ID:             "loyalsoldier-clash-rules",
			Domain:         upstreamDomainRouting,
			Name:           "Loyalsoldier · 精选增强分流",
			Description:    "Apple/微软国内直连 + Disney+/Spotify/X/Discord 常用海外规则",
			SourceLabel:    "Loyalsoldier/clash-rules",
			SourceURL:      "https://github.com/Loyalsoldier/clash-rules",
			UpstreamRawURL: "https://cdn.jsdelivr.net/gh/Loyalsoldier/clash-rules@release/direct.txt",
			ItemCount:      len(builtinLoyalsoldierRules()),
		},
		{
			ID:             "blackmatrix7-ios-rules",
			Domain:         upstreamDomainRouting,
			Name:           "blackmatrix7 · AI 与流媒体精选",
			Description:    "Perplexity、Grok、Copilot、TikTok 等高频 AI 与媒体域名",
			SourceLabel:    "blackmatrix7/ios_rule_script",
			SourceURL:      "https://github.com/blackmatrix7/ios_rule_script",
			UpstreamRawURL: "https://api.github.com/repos/blackmatrix7/ios_rule_script",
			ItemCount:      len(builtinBlackmatrix7Rules()),
		},
		// Host Overrides
		{
			ID:             "github520",
			Domain:         upstreamDomainHosts,
			Name:           "GitHub520 · GitHub 域名加速 Hosts",
			Description:    "直连拉取 raw.hellogithub.com/hosts.json 最新 GitHub IP 映射",
			SourceLabel:    "521xueweihan/GitHub520",
			SourceURL:      "https://github.com/521xueweihan/GitHub520",
			UpstreamRawURL: "https://raw.hellogithub.com/hosts.json",
			ItemCount:      len(fallbackGitHub520Hosts()),
		},
		{
			ID:             "doh-bootstrap",
			Domain:         upstreamDomainHosts,
			Name:           "MetaCubeX · 公共 DoH 防污染 Bootstrap Hosts",
			Description:    "固定 dns.google / cloudflare-dns.com / doh.pub / dns.alidns.com 防 DNS 劫持",
			SourceLabel:    "MetaCubeX/mihomo",
			SourceURL:      "https://github.com/MetaCubeX/mihomo",
			UpstreamRawURL: "https://api.github.com/repos/MetaCubeX/mihomo",
			ItemCount:      len(builtinDoHBootstrapHosts()),
		},
		// Detection Targets
		{
			ID:             "unlock-check",
			Domain:         upstreamDomainDetectionTargets,
			Category:       model.TargetCategoryUnlock,
			Name:           "RegionRestrictionCheck / UnlockTests · 解锁检测目标",
			Description:    "14 项 AI（OpenAI/Claude/Gemini/Grok/Copilot）与主流流媒体解锁检测点",
			SourceLabel:    "lmc999/RegionRestrictionCheck",
			SourceURL:      "https://github.com/lmc999/RegionRestrictionCheck",
			UpstreamRawURL: "https://api.github.com/repos/lmc999/RegionRestrictionCheck",
			ItemCount:      len(model.BuiltinDetectionTargets(model.TargetCategoryUnlock)),
		},
		{
			ID:             "region-check",
			Domain:         upstreamDomainDetectionTargets,
			Category:       model.TargetCategoryRegion,
			Name:           "MetaCubeX · 全球 10 大热门地区检查点",
			Description:    "港 / 台 / 日 / 新 / 韩 / 美 / 英 / 德 / 法 / 荷 204 地区测速点",
			SourceLabel:    "MetaCubeX/mihomo",
			SourceURL:      "https://github.com/MetaCubeX/mihomo",
			UpstreamRawURL: "https://api.github.com/repos/MetaCubeX/mihomo",
			ItemCount:      len(model.BuiltinDetectionTargets(model.TargetCategoryRegion)),
		},
		{
			ID:             "ip-profile",
			Domain:         upstreamDomainDetectionTargets,
			Category:       model.TargetCategoryIPProfile,
			Name:           "clash-node-purity-test · IP 纯净度画像端点",
			Description:    "基于 my.ippure.com/v1/info 识别住宅/机房 IP 与欺诈风险分",
			SourceLabel:    "shuke12306/clash-node-purity-test",
			SourceURL:      "https://github.com/shuke12306/clash-node-purity-test",
			UpstreamRawURL: "https://api.github.com/repos/shuke12306/clash-node-purity-test",
			ItemCount:      len(model.BuiltinDetectionTargets(model.TargetCategoryIPProfile)),
		},
		{
			ID:             "latency-check",
			Domain:         upstreamDomainDetectionTargets,
			Category:       model.TargetCategoryLatency,
			Name:           "subs-check / Mihomo / sublinkPro · 真实连通性与防假阳性校验点",
			Description:    "Google 204 真实连通 + gstatic 基准 + Cloudflare 载荷三重校验，杜绝“延迟正常但打不开 Google”的假阳性",
			SourceLabel:    "beck-8/subs-check",
			SourceURL:      "https://github.com/beck-8/subs-check",
			UpstreamRawURL: "https://api.github.com/repos/beck-8/subs-check",
			ItemCount:      len(model.BuiltinDetectionTargets(model.TargetCategoryLatency)),
		},
		// Auto-Tagging & Node Classification Rules
		{
			ID:             "substore-region-tags",
			Domain:         upstreamDomainTagRules,
			Name:           "Sub-Store / ACL4SSR · 节点地区自动归类标签",
			Description:    "按地区名称与国家代码自动打上 region:hk / tw / jp / sg / us / eu 标签",
			SourceLabel:    "sub-store-org/Sub-Store",
			SourceURL:      "https://github.com/sub-store-org/Sub-Store",
			UpstreamRawURL: "https://api.github.com/repos/sub-store-org/Sub-Store",
			ItemCount:      len(builtinRegionTagRules()),
		},
		{
			ID:             "sublinkpro-role-tags",
			Domain:         upstreamDomainTagRules,
			Name:           "sublinkPro / DustinWin · 中转·落地·专线·AI·流媒体自动分类",
			Description:    "自动识别 IPLC 专线、家宽住宅、低延迟、中转入口、落地出口、AI 与流媒体能力标签",
			SourceLabel:    "ZeroDeng01/sublinkPro",
			SourceURL:      "https://github.com/ZeroDeng01/sublinkPro",
			UpstreamRawURL: "https://api.github.com/repos/ZeroDeng01/sublinkPro",
			ItemCount:      len(builtinCapabilityTagRules()),
		},
	}
}

type builtinTemplateSpec struct {
	presetID string
	rawURL   string
	input    model.UpsertDeliveryTemplateInput
}

func builtinTemplateSpecs() []builtinTemplateSpec {
	allGroups := model.BuiltinPolicyGroups()
	pickGroups := func(ids ...string) []model.PolicyGroupSpec {
		wanted := make(map[string]struct{}, len(ids))
		for _, id := range ids {
			wanted[id] = struct{}{}
		}
		out := make([]model.PolicyGroupSpec, 0, len(ids))
		for _, g := range allGroups {
			if _, ok := wanted[g.ID]; ok {
				out = append(out, g)
			}
		}
		return out
	}

	return []builtinTemplateSpec{
		{
			presetID: "nodehub-standard",
			rawURL:   "",
			input: model.UpsertDeliveryTemplateInput{
				Name:                      "标准全能模板",
				Preset:                    model.DeliveryPresetStandard,
				ProxyGroupName:            "PROXY",
				EnableAutoGroup:           true,
				AutoGroupName:             "AUTO",
				URLTestURL:                "https://www.gstatic.com/generate_204",
				URLTestIntervalSec:        300,
				URLTestToleranceMs:        50,
				EnableFallbackGroup:       false,
				EnableRegionGroups:        true,
				AntiDNSLeak:               true,
				ExcludeRegex:              model.DefaultExcludeRegex,
				IncludeSharedRoutingRules: true,
				DefaultFinalAction:        model.DeliveryFinalProxy,
				DNSMode:                   model.DeliveryDNSFakeIP,
				DNSNameservers:            []string{"https://1.1.1.1/dns-query", "https://dns.google/dns-query"},
				PolicyGroups:              pickGroups("ai", "openai", "claude", "gemini", "grok", "streaming", "telegram", "dev", "direct", "reject"),
				IsDefault:                 true,
				SourceLabel:               "HaoMesh Standard",
				SourceURL:                 "",
			},
		},
		{
			presetID: "nodehub-minimal",
			rawURL:   "",
			input: model.UpsertDeliveryTemplateInput{
				Name:                      "极简日常模板",
				Preset:                    model.DeliveryPresetMinimal,
				ProxyGroupName:            "PROXY",
				EnableAutoGroup:           true,
				AutoGroupName:             "AUTO",
				URLTestURL:                "https://www.gstatic.com/generate_204",
				URLTestIntervalSec:        300,
				URLTestToleranceMs:        50,
				EnableFallbackGroup:       false,
				EnableRegionGroups:        false,
				AntiDNSLeak:               true,
				ExcludeRegex:              model.DefaultExcludeRegex,
				IncludeSharedRoutingRules: true,
				DefaultFinalAction:        model.DeliveryFinalProxy,
				DNSMode:                   model.DeliveryDNSFakeIP,
				DNSNameservers:            []string{"https://doh.pub/dns-query", "https://dns.alidns.com/dns-query"},
				PolicyGroups:              pickGroups("direct", "reject"),
				IsDefault:                 false,
				SourceLabel:               "HaoMesh Standard",
				SourceURL:                 "",
			},
		},
		{
			presetID: "nodehub-full",
			rawURL:   "",
			input: model.UpsertDeliveryTemplateInput{
				Name:                      "精细分流模板",
				Preset:                    model.DeliveryPresetFull,
				ProxyGroupName:            "PROXY",
				EnableAutoGroup:           true,
				AutoGroupName:             "AUTO",
				URLTestURL:                "https://www.gstatic.com/generate_204",
				URLTestIntervalSec:        300,
				URLTestToleranceMs:        50,
				EnableFallbackGroup:       true,
				EnableRegionGroups:        true,
				AntiDNSLeak:               true,
				ExcludeRegex:              model.DefaultExcludeRegex,
				IncludeSharedRoutingRules: true,
				DefaultFinalAction:        model.DeliveryFinalProxy,
				DNSMode:                   model.DeliveryDNSFakeIP,
				DNSNameservers:            []string{"https://dns.google/dns-query", "https://cloudflare-dns.com/dns-query"},
				PolicyGroups:              allGroups,
				IsDefault:                 false,
				SourceLabel:               "HaoMesh Standard",
				SourceURL:                 "",
			},
		},
	}
}

func intPtr(v int) *int    { return &v }
func boolPtr(v bool) *bool { return &v }

func builtinMetaRulesDat() []model.CreateRouteRuleInput {
	const (
		lbl = "MetaCubeX/meta-rules-dat"
		url = "https://github.com/MetaCubeX/meta-rules-dat"
	)
	return []model.CreateRouteRuleInput{
		{Name: "本地回环直连 (127.0.0.0/8)", Priority: intPtr(5), Match: model.RouteMatch{Type: model.RouteMatchIPCIDR, Value: "127.0.0.0/8"}, TargetType: model.RouteTargetDirect, MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "内网组网直连 (100.64.0.0/10)", Priority: intPtr(6), Match: model.RouteMatch{Type: model.RouteMatchIPCIDR, Value: "100.64.0.0/10"}, TargetType: model.RouteTargetDirect, MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "局域网直连 (10.0.0.0/8)", Priority: intPtr(10), Match: model.RouteMatch{Type: model.RouteMatchIPCIDR, Value: "10.0.0.0/8"}, TargetType: model.RouteTargetDirect, MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "局域网直连 (172.16.0.0/12)", Priority: intPtr(11), Match: model.RouteMatch{Type: model.RouteMatchIPCIDR, Value: "172.16.0.0/12"}, TargetType: model.RouteTargetDirect, MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "局域网直连 (192.168.0.0/16)", Priority: intPtr(12), Match: model.RouteMatch{Type: model.RouteMatchIPCIDR, Value: "192.168.0.0/16"}, TargetType: model.RouteTargetDirect, MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "私有域名直连 (geosite:private)", Priority: intPtr(13), Match: model.RouteMatch{Type: model.RouteMatchGeoSite, Value: "private"}, TargetType: model.RouteTargetDirect, MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "广告与追踪拦截", Priority: intPtr(20), Match: model.RouteMatch{Type: model.RouteMatchGeoSite, Value: "category-ads-all"}, TargetType: model.RouteTargetGroup, TargetGroup: "广告拦截", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Google 广告追踪拦截", Priority: intPtr(21), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "doubleclick.net"}, TargetType: model.RouteTargetGroup, TargetGroup: "广告拦截", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Google Analytics 遥测拦截", Priority: intPtr(22), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "google-analytics.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "广告拦截", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "OpenAI 代理", Priority: intPtr(30), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "openai.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "ChatGPT / OpenAI", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "ChatGPT 代理", Priority: intPtr(31), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "chatgpt.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "ChatGPT / OpenAI", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "OpenAI 静态资源 (oaistatic)", Priority: intPtr(31), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "oaistatic.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "ChatGPT / OpenAI", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "OpenAI 用户内容 (oaiusercontent)", Priority: intPtr(31), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "oaiusercontent.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "ChatGPT / OpenAI", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "OpenAI 认证 (auth0)", Priority: intPtr(31), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "auth0.openai.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "ChatGPT / OpenAI", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Claude AI 代理", Priority: intPtr(32), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "claude.ai"}, TargetType: model.RouteTargetGroup, TargetGroup: "Claude", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Anthropic API 代理", Priority: intPtr(33), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "anthropic.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "Claude", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Claude 用户内容 (claudeusercontent)", Priority: intPtr(33), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "claudeusercontent.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "Claude", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Claude 短链 (clau.de)", Priority: intPtr(33), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "clau.de"}, TargetType: model.RouteTargetGroup, TargetGroup: "Claude", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "GitHub 开发加速", Priority: intPtr(40), Match: model.RouteMatch{Type: model.RouteMatchGeoSite, Value: "github"}, TargetType: model.RouteTargetGroup, TargetGroup: "GitHub 与开发", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Google 服务", Priority: intPtr(41), Match: model.RouteMatch{Type: model.RouteMatchGeoSite, Value: "google"}, TargetType: model.RouteTargetGroup, TargetGroup: "GitHub 与开发", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Docker 镜像与开发源", Priority: intPtr(42), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "docker.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "GitHub 与开发", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Cloudflare 控制台与服务", Priority: intPtr(43), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "cloudflare.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "GitHub 与开发", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Telegram 即时通讯", Priority: intPtr(45), Match: model.RouteMatch{Type: model.RouteMatchGeoSite, Value: "telegram"}, TargetType: model.RouteTargetGroup, TargetGroup: "电报消息", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "YouTube 流媒体", Priority: intPtr(50), Match: model.RouteMatch{Type: model.RouteMatchGeoSite, Value: "youtube"}, TargetType: model.RouteTargetGroup, TargetGroup: "流媒体", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Netflix 流媒体", Priority: intPtr(51), Match: model.RouteMatch{Type: model.RouteMatchGeoSite, Value: "netflix"}, TargetType: model.RouteTargetGroup, TargetGroup: "流媒体", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Steam 游戏平台", Priority: intPtr(60), Match: model.RouteMatch{Type: model.RouteMatchGeoSite, Value: "steam"}, TargetType: model.RouteTargetGroup, TargetGroup: "游戏低延迟", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "中国大陆域名直连", Priority: intPtr(90), Match: model.RouteMatch{Type: model.RouteMatchGeoSite, Value: "cn"}, TargetType: model.RouteTargetGroup, TargetGroup: "国内直连", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "中国大陆 IP 直连", Priority: intPtr(91), Match: model.RouteMatch{Type: model.RouteMatchGeoIP, Value: "CN"}, TargetType: model.RouteTargetDirect, MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
	}
}

func builtinLoyalsoldierRules() []model.CreateRouteRuleInput {
	const (
		lbl = "Loyalsoldier/clash-rules"
		url = "https://github.com/Loyalsoldier/clash-rules"
	)
	return []model.CreateRouteRuleInput{
		{Name: "PayPal 支付防风控", Priority: intPtr(25), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "paypal.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "金融与支付", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Stripe 支付网关", Priority: intPtr(26), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "stripe.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "金融与支付", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Apple 中国区与服务", Priority: intPtr(70), Match: model.RouteMatch{Type: model.RouteMatchGeoSite, Value: "apple-cn"}, TargetType: model.RouteTargetGroup, TargetGroup: "Apple 服务", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Microsoft 服务直连", Priority: intPtr(71), Match: model.RouteMatch{Type: model.RouteMatchGeoSite, Value: "microsoft"}, TargetType: model.RouteTargetGroup, TargetGroup: "国内直连", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Disney+ 流媒体", Priority: intPtr(52), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "disneyplus.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "流媒体", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Spotify 音乐流媒体", Priority: intPtr(53), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "spotify.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "流媒体", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "X (Twitter) 社交代理", Priority: intPtr(46), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "x.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "电报消息", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Discord 语音与社区", Priority: intPtr(47), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "discord.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "电报消息", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "WhatsApp 即时通讯", Priority: intPtr(48), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "whatsapp.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "电报消息", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
	}
}

func builtinBlackmatrix7Rules() []model.CreateRouteRuleInput {
	const (
		lbl = "blackmatrix7/ios_rule_script"
		url = "https://github.com/blackmatrix7/ios_rule_script"
	)
	return []model.CreateRouteRuleInput{
		{Name: "Google Gemini AI", Priority: intPtr(29), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "gemini.google.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "Gemini", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Google AI Studio", Priority: intPtr(29), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "aistudio.google.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "Gemini", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Gemini API (generativelanguage)", Priority: intPtr(29), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "generativelanguage.googleapis.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "Gemini", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Google AI 开发者 (ai.google.dev)", Priority: intPtr(29), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "ai.google.dev"}, TargetType: model.RouteTargetGroup, TargetGroup: "Gemini", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Perplexity AI 代理", Priority: intPtr(34), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "perplexity.ai"}, TargetType: model.RouteTargetGroup, TargetGroup: "AI 服务", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Grok / xAI 代理", Priority: intPtr(35), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "grok.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "Grok / xAI", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "xAI (x.ai) 代理", Priority: intPtr(35), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "x.ai"}, TargetType: model.RouteTargetGroup, TargetGroup: "Grok / xAI", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "GitHub Copilot 代理", Priority: intPtr(36), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "githubcopilot.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "AI 服务", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Cursor AI IDE", Priority: intPtr(37), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "cursor.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "AI 服务", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Hugging Face 模型社区", Priority: intPtr(38), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "huggingface.co"}, TargetType: model.RouteTargetGroup, TargetGroup: "AI 服务", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "TikTok 国际版代理", Priority: intPtr(54), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "tiktok.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "流媒体", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Twitch 游戏直播", Priority: intPtr(55), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "twitch.tv"}, TargetType: model.RouteTargetGroup, TargetGroup: "流媒体", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		{Name: "Riot Games 低延迟", Priority: intPtr(61), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "riotgames.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "游戏低延迟", MinTrustClass: "T4", Enabled: boolPtr(true), SourceLabel: lbl, SourceURL: url},
		// 近年流行网站与常用服务（默认关闭，按需手动开启）
		{Name: "Midjourney AI 绘图 (按需开启)", Priority: intPtr(38), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "midjourney.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "AI 服务", MinTrustClass: "T4", Enabled: boolPtr(false), SourceLabel: lbl, SourceURL: url},
		{Name: "OpenAI Sora 视频 (按需开启)", Priority: intPtr(38), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "sora.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "ChatGPT / OpenAI", MinTrustClass: "T4", Enabled: boolPtr(false), SourceLabel: lbl, SourceURL: url},
		{Name: "Notion 笔记协作 (按需开启)", Priority: intPtr(44), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "notion.so"}, TargetType: model.RouteTargetGroup, TargetGroup: "GitHub 与开发", MinTrustClass: "T4", Enabled: boolPtr(false), SourceLabel: lbl, SourceURL: url},
		{Name: "Figma 设计协同 (按需开启)", Priority: intPtr(44), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "figma.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "GitHub 与开发", MinTrustClass: "T4", Enabled: boolPtr(false), SourceLabel: lbl, SourceURL: url},
		{Name: "Vercel 前端托管 (按需开启)", Priority: intPtr(44), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "vercel.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "GitHub 与开发", MinTrustClass: "T4", Enabled: boolPtr(false), SourceLabel: lbl, SourceURL: url},
		{Name: "Supabase 后端服务 (按需开启)", Priority: intPtr(44), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "supabase.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "GitHub 与开发", MinTrustClass: "T4", Enabled: boolPtr(false), SourceLabel: lbl, SourceURL: url},
		{Name: "Reddit 国际社区 (按需开启)", Priority: intPtr(49), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "reddit.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "电报消息", MinTrustClass: "T4", Enabled: boolPtr(false), SourceLabel: lbl, SourceURL: url},
		{Name: "Instagram 社交 (按需开启)", Priority: intPtr(49), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "instagram.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "电报消息", MinTrustClass: "T4", Enabled: boolPtr(false), SourceLabel: lbl, SourceURL: url},
		{Name: "Pixiv 插画社区 (按需开启)", Priority: intPtr(56), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "pixiv.net"}, TargetType: model.RouteTargetGroup, TargetGroup: "流媒体", MinTrustClass: "T4", Enabled: boolPtr(false), SourceLabel: lbl, SourceURL: url},
		{Name: "巴哈姆特动画疯 (按需开启)", Priority: intPtr(56), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "gamer.com.tw"}, TargetType: model.RouteTargetGroup, TargetGroup: "流媒体", MinTrustClass: "T4", Enabled: boolPtr(false), SourceLabel: lbl, SourceURL: url},
		{Name: "Binance 交易所 (按需开启)", Priority: intPtr(27), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "binance.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "金融与支付", MinTrustClass: "T4", Enabled: boolPtr(false), SourceLabel: lbl, SourceURL: url},
		{Name: "OKX 交易所 (按需开启)", Priority: intPtr(27), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "okx.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "金融与支付", MinTrustClass: "T4", Enabled: boolPtr(false), SourceLabel: lbl, SourceURL: url},
		{Name: "Tailscale 异地组网 (按需开启)", Priority: intPtr(44), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "tailscale.com"}, TargetType: model.RouteTargetGroup, TargetGroup: "GitHub 与开发", MinTrustClass: "T4", Enabled: boolPtr(false), SourceLabel: lbl, SourceURL: url},
		{Name: "Proton 隐私邮箱/VPN (按需开启)", Priority: intPtr(28), Match: model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: "proton.me"}, TargetType: model.RouteTargetGroup, TargetGroup: "金融与支付", MinTrustClass: "T4", Enabled: boolPtr(false), SourceLabel: lbl, SourceURL: url},
	}
}

func builtinRegionTagRules() []model.CreateTagRuleInput {
	return []model.CreateTagRuleInput{
		{
			Name:      "地区归类 · 香港 (HK)",
			Condition: "country:HK OR 香港 OR HK OR HKG OR Hong*Kong OR 🇭🇰",
			Add:       []model.TagKey{{Namespace: "region", Value: "hk"}},
			Priority:  intPtr(10),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 台湾 (TW)",
			Condition: "country:TW OR 台湾 OR 台灣 OR TW OR TPE OR Taiwan OR 🇹🇼",
			Add:       []model.TagKey{{Namespace: "region", Value: "tw"}},
			Priority:  intPtr(11),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 日本 (JP)",
			Condition: "country:JP OR 日本 OR JP OR NRT OR HND OR KIX OR Tokyo OR Osaka OR 东京 OR 大阪 OR 🇯🇵",
			Add:       []model.TagKey{{Namespace: "region", Value: "jp"}},
			Priority:  intPtr(12),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 新加坡 (SG)",
			Condition: "country:SG OR 新加坡 OR 狮城 OR SG OR SIN OR Singapore OR 🇸🇬",
			Add:       []model.TagKey{{Namespace: "region", Value: "sg"}},
			Priority:  intPtr(13),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 美国 (US)",
			Condition: "country:US OR 美国 OR US OR USA OR LAX OR SJC OR SEA OR ORD OR IAD OR America OR Los*Angeles OR San*Jose OR Seattle OR New*York OR 🇺🇸",
			Add:       []model.TagKey{{Namespace: "region", Value: "us"}},
			Priority:  intPtr(14),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 韩国 (KR)",
			Condition: "country:KR OR 韩国 OR 韓國 OR KR OR ICN OR Seoul OR 首尔 OR 🇰🇷",
			Add:       []model.TagKey{{Namespace: "region", Value: "kr"}},
			Priority:  intPtr(15),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 英国 (GB)",
			Condition: "country:GB OR country:UK OR 英国 OR 英國 OR UK OR GB OR LHR OR London OR 伦敦 OR 🇬🇧",
			Add:       []model.TagKey{{Namespace: "region", Value: "gb"}},
			Priority:  intPtr(16),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 德国 (DE)",
			Condition: "country:DE OR 德国 OR 德國 OR DE OR FRA OR Frankfurt OR 法兰克福 OR 🇩🇪",
			Add:       []model.TagKey{{Namespace: "region", Value: "de"}},
			Priority:  intPtr(17),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 法国 (FR)",
			Condition: "country:FR OR 法国 OR 法國 OR FR OR CDG OR Paris OR 巴黎 OR 🇫🇷",
			Add:       []model.TagKey{{Namespace: "region", Value: "fr"}},
			Priority:  intPtr(18),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 荷兰 (NL)",
			Condition: "country:NL OR 荷兰 OR 荷蘭 OR NL OR AMS OR Amsterdam OR 阿姆斯特丹 OR 🇳🇱",
			Add:       []model.TagKey{{Namespace: "region", Value: "nl"}},
			Priority:  intPtr(19),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 瑞士 (CH)",
			Condition: "country:CH OR 瑞士 OR CH OR ZRH OR Zurich OR 苏黎世 OR 🇨🇭",
			Add:       []model.TagKey{{Namespace: "region", Value: "ch"}},
			Priority:  intPtr(20),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 加拿大 (CA)",
			Condition: "country:CA OR 加拿大 OR CA OR YYZ OR YVR OR Toronto OR Vancouver OR 🇨🇦",
			Add:       []model.TagKey{{Namespace: "region", Value: "ca"}},
			Priority:  intPtr(21),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 澳大利亚 (AU)",
			Condition: "country:AU OR 澳大利亚 OR 澳洲 OR AU OR SYD OR MEL OR Sydney OR 悉尼 OR 🇦🇺",
			Add:       []model.TagKey{{Namespace: "region", Value: "au"}},
			Priority:  intPtr(22),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 印度 (IN)",
			Condition: "country:IN OR 印度 OR IN OR BOM OR Mumbai OR 孟买 OR 🇮🇳",
			Add:       []model.TagKey{{Namespace: "region", Value: "in"}},
			Priority:  intPtr(23),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 泰国 (TH)",
			Condition: "country:TH OR 泰国 OR 泰國 OR TH OR BKK OR Bangkok OR 曼谷 OR 🇹🇭",
			Add:       []model.TagKey{{Namespace: "region", Value: "th"}},
			Priority:  intPtr(24),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 越南 (VN)",
			Condition: "country:VN OR 越南 OR VN OR SGN OR HAN OR 🇻🇳",
			Add:       []model.TagKey{{Namespace: "region", Value: "vn"}},
			Priority:  intPtr(25),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 马来西亚 (MY)",
			Condition: "country:MY OR 马来西亚 OR 大马 OR MY OR KUL OR 🇲🇾",
			Add:       []model.TagKey{{Namespace: "region", Value: "my"}},
			Priority:  intPtr(26),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 土耳其 (TR)",
			Condition: "country:TR OR 土耳其 OR TR OR IST OR Istanbul OR 🇹🇷",
			Add:       []model.TagKey{{Namespace: "region", Value: "tr"}},
			Priority:  intPtr(27),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 俄罗斯 (RU)",
			Condition: "country:RU OR 俄罗斯 OR 俄國 OR RU OR SVO OR Moscow OR 莫斯科 OR 🇷🇺",
			Add:       []model.TagKey{{Namespace: "region", Value: "ru"}},
			Priority:  intPtr(28),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 巴西 (BR)",
			Condition: "country:BR OR 巴西 OR BR OR GRU OR 🇧🇷",
			Add:       []model.TagKey{{Namespace: "region", Value: "br"}},
			Priority:  intPtr(29),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 阿根廷 (AR)",
			Condition: "country:AR OR 阿根廷 OR AR OR EZE OR 🇦🇷",
			Add:       []model.TagKey{{Namespace: "region", Value: "ar"}},
			Priority:  intPtr(30),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 阿联酋 (AE)",
			Condition: "country:AE OR 阿联酋 OR 迪拜 OR AE OR DXB OR Dubai OR 🇦🇪",
			Add:       []model.TagKey{{Namespace: "region", Value: "ae"}},
			Priority:  intPtr(31),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "地区归类 · 欧洲汇总 (EU)",
			Condition: "country:DE OR country:GB OR country:FR OR country:NL OR country:CH OR country:IT OR country:ES OR country:SE OR country:PL OR 欧洲 OR 歐洲 OR 🇩🇪 OR 🇬🇧",
			Add:       []model.TagKey{{Namespace: "region", Value: "eu"}},
			Priority:  intPtr(32),
			Enabled:   boolPtr(true),
		},
	}
}

func builtinCapabilityTagRules() []model.CreateTagRuleInput {
	return []model.CreateTagRuleInput{
		{
			Name:      "线路识别 · 专线 / IPLC / IEPL",
			Condition: "IPLC OR IEPL OR 专线 OR 内网 OR CN2 OR GIA OR BGP",
			Add: []model.TagKey{
				{Namespace: "line", Value: "iplc"},
				{Namespace: "role", Value: "relay"},
			},
			Priority: intPtr(20),
			Enabled:  boolPtr(true),
		},
		{
			Name:      "线路识别 · 家宽 / 住宅 / 原生",
			Condition: "iptype:residential OR 家宽 OR 住宅 OR 原生 OR ISP OR Native OR Residential",
			Add: []model.TagKey{
				{Namespace: "line", Value: "residential"},
				{Namespace: "role", Value: "landing"},
			},
			Priority: intPtr(21),
			Enabled:  boolPtr(true),
		},
		{
			Name:      "线路识别 · 低延迟 (<150ms)",
			Condition: "probe:ok AND latency:<150",
			Add:       []model.TagKey{{Namespace: "line", Value: "fast"}},
			Priority:  intPtr(22),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "线路识别 · 低倍率省流",
			Condition: "0.1x OR 0.2x OR 0.5x OR 0.1倍 OR 0.5倍 OR 低倍率 OR 省流",
			Add:       []model.TagKey{{Namespace: "line", Value: "low-rate"}},
			Priority:  intPtr(23),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "角色归类 · 中转入口候选",
			Condition: "IPLC OR IEPL OR 专线 OR CN2 OR GIA OR (probe:ok AND latency:<150 AND (country:HK OR 香港 OR HK OR country:JP OR 日本 OR JP OR country:SG OR 新加坡 OR SG))",
			Add:       []model.TagKey{{Namespace: "role", Value: "relay"}},
			Priority:  intPtr(30),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "角色归类 · 落地出口候选",
			Condition: "iptype:residential OR 家宽 OR 住宅 OR 原生 OR ISP OR country:US OR 美国 OR US OR country:TW OR 台湾 OR TW OR country:JP OR 日本 OR JP OR country:DE OR 德国 OR country:GB OR 英国",
			Add:       []model.TagKey{{Namespace: "role", Value: "landing"}},
			Priority:  intPtr(31),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "能力归类 · AI 服务可用 (非香港) · 候选（待检测）",
			Condition: "(country:US OR 美国 OR US OR country:JP OR 日本 OR JP OR country:SG OR 新加坡 OR SG OR country:TW OR 台湾 OR TW OR country:DE OR 德国 OR country:GB OR 英国 OR GPT OR OpenAI OR AI) AND NOT (country:HK OR 香港 OR HK)",
			Add:       []model.TagKey{{Namespace: "hint", Value: "ai"}},
			Priority:  intPtr(40),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "能力归类 · ChatGPT / OpenAI 解锁 · 候选（待检测）",
			Condition: "(GPT OR OpenAI OR ChatGPT OR country:US OR 美国 OR country:JP OR 日本 OR country:SG OR 新加坡 OR country:TW OR 台湾 OR country:KR OR 韩国 OR country:DE OR 德国 OR country:GB OR 英国) AND NOT (country:HK OR 香港 OR country:RU OR 俄罗斯)",
			Add:       []model.TagKey{{Namespace: "hint", Value: "openai"}},
			Priority:  intPtr(41),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "能力归类 · Claude 解锁 (排除港俄) · 候选（待检测）",
			Condition: "(Claude OR Anthropic OR country:US OR 美国 OR country:JP OR 日本 OR country:SG OR 新加坡 OR country:DE OR 德国 OR country:GB OR 英国) AND NOT (country:HK OR 香港 OR country:RU OR 俄罗斯 OR country:CN OR 中国)",
			Add:       []model.TagKey{{Namespace: "hint", Value: "claude"}},
			Priority:  intPtr(42),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "能力归类 · Gemini 解锁 · 候选（待检测）",
			Condition: "(Gemini OR country:US OR 美国 OR country:JP OR 日本 OR country:SG OR 新加坡 OR country:TW OR 台湾 OR country:KR OR 韩国 OR country:GB OR 英国) AND NOT (country:HK OR 香港 OR country:RU OR 俄罗斯)",
			Add:       []model.TagKey{{Namespace: "hint", Value: "gemini"}},
			Priority:  intPtr(43),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "能力归类 · 流媒体解锁候选 · 候选（待检测）",
			Condition: "unlock_count:>=1 OR Netflix OR NF OR 流媒体 OR Disney OR 原生 OR country:TW OR 台湾 OR TW OR country:JP OR 日本 OR JP OR country:US OR 美国 OR US OR country:SG OR 新加坡 OR SG",
			Add:       []model.TagKey{{Namespace: "hint", Value: "streaming"}},
			Priority:  intPtr(44),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "能力归类 · Netflix 奈飞解锁",
			Condition: "Netflix OR NF OR 奈飞 OR 原生 OR country:US OR 美国 OR country:JP OR 日本 OR country:SG OR 新加坡 OR country:TW OR 台湾 OR country:HK OR 香港",
			Add:       []model.TagKey{{Namespace: "cap", Value: "netflix"}},
			Priority:  intPtr(45),
			Enabled:   boolPtr(true),
		},
		{
			Name:      "能力归类 · TikTok 国际版解锁",
			Condition: "(TikTok OR TK OR country:US OR 美国 OR country:JP OR 日本 OR country:SG OR 新加坡 OR country:TW OR 台湾 OR country:GB OR 英国) AND NOT (country:HK OR 香港)",
			Add:       []model.TagKey{{Namespace: "cap", Value: "tiktok"}},
			Priority:  intPtr(46),
			Enabled:   boolPtr(true),
		},
	}
}

func fallbackGitHub520Hosts() []model.CreateHostInput {
	const (
		lbl = "521xueweihan/GitHub520"
		url = "https://github.com/521xueweihan/GitHub520"
	)
	return []model.CreateHostInput{
		{Hostname: "github.com", IP: "140.82.113.4", Scope: model.HostScopeGlobal, Enabled: true, Note: "GitHub520 主站加速", SourceLabel: lbl, SourceURL: url},
		{Hostname: "api.github.com", IP: "140.82.113.6", Scope: model.HostScopeGlobal, Enabled: true, Note: "GitHub520 API 加速", SourceLabel: lbl, SourceURL: url},
		{Hostname: "gist.github.com", IP: "140.82.113.4", Scope: model.HostScopeGlobal, Enabled: true, Note: "GitHub520 Gist 加速", SourceLabel: lbl, SourceURL: url},
		{Hostname: "raw.githubusercontent.com", IP: "185.199.108.133", Scope: model.HostScopeGlobal, Enabled: true, Note: "GitHub520 Raw 文件加速", SourceLabel: lbl, SourceURL: url},
		{Hostname: "objects.githubusercontent.com", IP: "185.199.108.133", Scope: model.HostScopeGlobal, Enabled: true, Note: "GitHub520 Release 资源加速", SourceLabel: lbl, SourceURL: url},
		{Hostname: "avatars.githubusercontent.com", IP: "185.199.108.133", Scope: model.HostScopeGlobal, Enabled: true, Note: "GitHub520 头像资源加速", SourceLabel: lbl, SourceURL: url},
		{Hostname: "github.githubassets.com", IP: "185.199.108.154", Scope: model.HostScopeGlobal, Enabled: true, Note: "GitHub520 静态资源加速", SourceLabel: lbl, SourceURL: url},
		{Hostname: "codeload.github.com", IP: "140.82.113.9", Scope: model.HostScopeGlobal, Enabled: true, Note: "GitHub520 仓库压缩包下载", SourceLabel: lbl, SourceURL: url},
	}
}

func builtinDoHBootstrapHosts() []model.CreateHostInput {
	const (
		lbl = "MetaCubeX/mihomo"
		url = "https://github.com/MetaCubeX/mihomo"
	)
	return []model.CreateHostInput{
		{Hostname: "dns.google", IP: "8.8.8.8", Scope: model.HostScopeGlobal, Enabled: true, Note: "Google DoH 防污染 Bootstrap", SourceLabel: lbl, SourceURL: url},
		{Hostname: "cloudflare-dns.com", IP: "1.1.1.1", Scope: model.HostScopeGlobal, Enabled: true, Note: "Cloudflare DoH 防污染 Bootstrap", SourceLabel: lbl, SourceURL: url},
		{Hostname: "doh.pub", IP: "1.12.12.12", Scope: model.HostScopeGlobal, Enabled: true, Note: "DNSPod 腾讯 DoH Bootstrap", SourceLabel: lbl, SourceURL: url},
		{Hostname: "dns.alidns.com", IP: "223.5.5.5", Scope: model.HostScopeGlobal, Enabled: true, Note: "阿里云公共 DoH Bootstrap", SourceLabel: lbl, SourceURL: url},
		{Hostname: "dns.quad9.net", IP: "9.9.9.9", Scope: model.HostScopeGlobal, Enabled: true, Note: "Quad9 DoH 防污染 Bootstrap", SourceLabel: lbl, SourceURL: url},
	}
}

func fetchGitHub520Live(ctx context.Context) ([]model.CreateHostInput, bool) {
	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, "https://raw.hellogithub.com/hosts.json", nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("User-Agent", "HaoMesh-UpstreamSync/1.0")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return nil, false
	}
	var pairs [][]string
	if err := json.Unmarshal(body, &pairs); err != nil || len(pairs) == 0 {
		return nil, false
	}
	// Prioritize the most useful GitHub domains so the hosts table stays crisp.
	preferred := map[string]bool{
		"github.com":                    true,
		"api.github.com":                true,
		"gist.github.com":               true,
		"raw.githubusercontent.com":     true,
		"objects.githubusercontent.com": true,
		"avatars.githubusercontent.com": true,
		"github.githubassets.com":       true,
		"codeload.github.com":           true,
		"uploads.github.com":            true,
		"github.io":                     true,
		"assets-cdn.github.com":         true,
		"alive.github.com":              true,
	}
	const (
		lbl = "521xueweihan/GitHub520"
		url = "https://github.com/521xueweihan/GitHub520"
	)
	seen := make(map[string]bool)
	out := make([]model.CreateHostInput, 0, len(preferred))
	for _, pair := range pairs {
		if len(pair) < 2 {
			continue
		}
		ip := strings.TrimSpace(pair[0])
		host := strings.ToLower(strings.TrimSpace(pair[1]))
		if !preferred[host] || seen[host] {
			continue
		}
		if _, err := model.NormalizeHostname(host); err != nil {
			continue
		}
		if _, err := model.NormalizeHostIP(ip); err != nil {
			continue
		}
		seen[host] = true
		out = append(out, model.CreateHostInput{
			Hostname:    host,
			IP:          ip,
			Scope:       model.HostScopeGlobal,
			Enabled:     true,
			Note:        "GitHub520 实时同步",
			SourceLabel: lbl,
			SourceURL:   url,
		})
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

func probeUpstreamReachable(ctx context.Context, rawURL string) bool {
	if strings.TrimSpace(rawURL) == "" {
		return false
	}
	reqCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodHead, rawURL, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", "HaoMesh-UpstreamSync/1.0")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 400
}

func (s *Server) handleListUpstreamPresets(w http.ResponseWriter, r *http.Request) {
	if _, ok := tenantScopeFrom(r.Context()); !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	domain := strings.TrimSpace(r.URL.Query().Get("domain"))
	all := upstreamPresetCatalog()
	if domain == "" || domain == upstreamDomainAll {
		writeJSON(w, http.StatusOK, map[string]any{"presets": all})
		return
	}
	filtered := make([]upstreamPresetInfo, 0, len(all))
	for _, item := range all {
		if item.Domain == domain {
			filtered = append(filtered, item)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"presets": filtered})
}

func (s *Server) handleSyncUpstreamPresets(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req syncUpstreamPresetRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	domain := strings.ToLower(strings.TrimSpace(req.Domain))
	if domain == "" {
		domain = upstreamDomainAll
	}
	presetID := strings.ToLower(strings.TrimSpace(req.PresetID))
	category := strings.ToLower(strings.TrimSpace(req.Category))
	itemName := strings.TrimSpace(req.ItemName)
	ruleSetID := strings.TrimSpace(req.RuleSetID)
	syncMode := strings.ToLower(strings.TrimSpace(req.Mode))
	if syncMode == "" {
		syncMode = "replace"
	}
	templateID := strings.TrimSpace(req.TemplateID)
	wantNames := map[string]bool{}
	for _, n := range req.ItemNames {
		if t := strings.ToLower(strings.TrimSpace(n)); t != "" {
			wantNames[t] = true
		}
	}
	if itemName != "" {
		wantNames[strings.ToLower(itemName)] = true
	}

	now := time.Now().UTC()
	var (
		imported    int
		updated     int
		remoteOK    bool
		probeFailed bool
		probedByURL = map[string]bool{}
		err         error
	)
	checkRemote := func(rawURL string) {
		if probeFailed || strings.TrimSpace(rawURL) == "" {
			return
		}
		if res, done := probedByURL[rawURL]; done {
			if res {
				remoteOK = true
			}
			return
		}
		ok := probeUpstreamReachable(r.Context(), rawURL)
		probedByURL[rawURL] = ok
		if ok {
			remoteOK = true
		} else {
			// Avoid burning multiple timeouts sequentially if outbound GitHub is blocked.
			probeFailed = true
		}
	}

	syncTemplates := func() error {
		svc := s.templates
		if templateID != "" && len(wantNames) > 0 {
			list, err := svc.List(r.Context(), scope)
			if err != nil {
				return err
			}
			var target *model.DeliveryTemplate
			for i := range list {
				if list[i].ID == templateID {
					target = &list[i]
					break
				}
			}
			if target == nil {
				return model.ErrNotFound
			}
			addMode := syncMode == "add"
			builtin := model.BuiltinPolicyGroups()
			customMode := strings.ToLower(strings.TrimSpace(req.SourceMode))
			if customMode == "url" || customMode == "paste" {
				customCfg, customErr := s.loadCustomSourceConfig(r.Context(), customMode, req.CustomURL, req.CustomContent)
				if customErr != nil {
					return customErr
				}
				builtin = customCfg.PolicyGroups
			}
			merged := make([]model.PolicyGroupSpec, 0, len(target.PolicyGroups)+len(builtin))
			merged = append(merged, target.PolicyGroups...)
			index := map[string]int{}
			for i, g := range merged {
				index[strings.ToLower(g.Name)] = i
			}
			for _, g := range builtin {
				if !wantNames[strings.ToLower(g.Name)] && !wantNames[strings.ToLower("pg:"+g.Name)] {
					continue
				}
				if idx, ok := index[strings.ToLower(g.Name)]; ok {
					if !addMode {
						merged[idx] = g
						updated++
					}
					continue
				}
				merged = append(merged, g)
				index[strings.ToLower(g.Name)] = len(merged) - 1
				imported++
			}
			in := model.UpsertDeliveryTemplateInput{
				Name:                      target.Name,
				Preset:                    target.Preset,
				ProxyGroupName:            target.ProxyGroupName,
				EnableAutoGroup:           target.EnableAutoGroup,
				AutoGroupName:             target.AutoGroupName,
				URLTestURL:                target.URLTestURL,
				URLTestIntervalSec:        target.URLTestIntervalSec,
				URLTestToleranceMs:        target.URLTestToleranceMs,
				EnableFallbackGroup:       target.EnableFallbackGroup,
				EnableRegionGroups:        target.EnableRegionGroups,
				AntiDNSLeak:               target.AntiDNSLeak,
				ExcludeRegex:              target.ExcludeRegex,
				IncludeRegex:              target.IncludeRegex,
				IncludeSharedRoutingRules: target.IncludeSharedRoutingRules,
				DefaultFinalAction:        target.DefaultFinalAction,
				DNSMode:                   target.DNSMode,
				DNSNameservers:            target.DNSNameservers,
				IsDefault:                 target.IsDefault,
				SourceLabel:               target.SourceLabel,
				SourceURL:                 target.SourceURL,
				PolicyGroups:              merged,
				RouteRuleSetID:            target.RouteRuleSetID,
				SourceSyncedAt:            &now,
			}
			if wantNames["cfg:dnsmode"] {
				in.DNSMode = model.DeliveryDNSFakeIP
			}
			if wantNames["cfg:antidnsleak"] {
				in.AntiDNSLeak = true
			}
			if wantNames["cfg:enableautogroup"] {
				in.EnableAutoGroup = true
			}
			if wantNames["cfg:enableregiongroups"] {
				in.EnableRegionGroups = true
			}
			if _, err := svc.Update(r.Context(), scope, target.ID, in); err != nil {
				return err
			}
			if imported == 0 && updated == 0 {
				updated++
			}
			return nil
		}
		specs := builtinTemplateSpecs()
		existingRouteRuleSets := make(map[string]string)
		if existing, listErr := svc.List(r.Context(), scope); listErr == nil {
			for _, tpl := range existing {
				if tpl.Name != "" && tpl.RouteRuleSetID != "" {
					existingRouteRuleSets[strings.ToLower(tpl.Name)] = tpl.RouteRuleSetID
				}
			}
		}
		matched := false
		for _, spec := range specs {
			if presetID != "" && spec.presetID != presetID {
				continue
			}
			if itemName != "" && !strings.EqualFold(spec.input.Name, itemName) {
				continue
			}
			matched = true
			checkRemote(spec.rawURL)
			in := spec.input
			if existingID := existingRouteRuleSets[strings.ToLower(in.Name)]; existingID != "" {
				in.RouteRuleSetID = existingID
			}
			in.SourceSyncedAt = &now
			_, created, err := svc.UpsertByName(r.Context(), scope, in)
			if err != nil {
				return err
			}
			if created {
				imported++
			} else {
				updated++
			}
		}
		// If user clicked refresh on a customized template with matching name,
		// touch its sourceSyncedAt so the sync icon still responds cleanly.
		if !matched && itemName != "" {
			list, err := svc.List(r.Context(), scope)
			if err == nil {
				for _, t := range list {
					if strings.EqualFold(t.Name, itemName) && t.ID != "" {
						checkRemote(t.SourceURL)
						_, err := svc.Update(r.Context(), scope, t.ID, model.UpsertDeliveryTemplateInput{
							Name:                      t.Name,
							Preset:                    t.Preset,
							ProxyGroupName:            t.ProxyGroupName,
							EnableAutoGroup:           t.EnableAutoGroup,
							AutoGroupName:             t.AutoGroupName,
							URLTestURL:                t.URLTestURL,
							URLTestIntervalSec:        t.URLTestIntervalSec,
							URLTestToleranceMs:        t.URLTestToleranceMs,
							EnableFallbackGroup:       t.EnableFallbackGroup,
							EnableRegionGroups:        t.EnableRegionGroups,
							AntiDNSLeak:               t.AntiDNSLeak,
							ExcludeRegex:              t.ExcludeRegex,
							IncludeRegex:              t.IncludeRegex,
							IncludeSharedRoutingRules: t.IncludeSharedRoutingRules,
							DefaultFinalAction:        t.DefaultFinalAction,
							DNSMode:                   t.DNSMode,
							DNSNameservers:            t.DNSNameservers,
							RouteRuleSetID:            t.RouteRuleSetID,
							IsDefault:                 t.IsDefault,
							SourceLabel:               t.SourceLabel,
							SourceURL:                 t.SourceURL,
							SourceSyncedAt:            &now,
						})
						if err == nil {
							updated++
						}
						break
					}
				}
			}
		}
		return nil
	}

	syncRouting := func() error {
		svc := s.routing
		type ruleBundle struct {
			id     string
			rawURL string
			rules  []model.CreateRouteRuleInput
		}
		var bundles []ruleBundle
		customMode := strings.ToLower(strings.TrimSpace(req.SourceMode))
		if customMode == "url" || customMode == "paste" {
			customCfg, customErr := s.loadCustomSourceConfig(r.Context(), customMode, req.CustomURL, req.CustomContent)
			if customErr != nil {
				return customErr
			}
			bundles = []ruleBundle{
				{id: "custom-source", rawURL: "", rules: customCfg.Rules},
			}
		} else {
			bundles = []ruleBundle{
				{id: "meta-rules-dat", rawURL: "https://api.github.com/repos/MetaCubeX/meta-rules-dat", rules: builtinMetaRulesDat()},
				{id: "loyalsoldier-clash-rules", rawURL: "https://cdn.jsdelivr.net/gh/Loyalsoldier/clash-rules@release/direct.txt", rules: builtinLoyalsoldierRules()},
				{id: "blackmatrix7-ios-rules", rawURL: "https://api.github.com/repos/blackmatrix7/ios_rule_script", rules: builtinBlackmatrix7Rules()},
			}
		}
		addMode := syncMode == "add"
		var (
			existingByName  map[string]bool
			existingByMatch map[string]bool
		)
		if addMode {
			existing, err := svc.ListByRuleSet(r.Context(), scope, ruleSetID)
			if err != nil {
				return err
			}
			existingByName = make(map[string]bool, len(existing))
			existingByMatch = make(map[string]bool, len(existing))
			for _, r := range existing {
				existingByName[strings.ToLower(r.Name)] = true
				existingByMatch[routeRuleMatchKey(r.Match)] = true
			}
		}
		matched := false
		for _, b := range bundles {
			if presetID != "" && b.id != presetID {
				continue
			}
			var targetRules []model.CreateRouteRuleInput
			for _, rule := range b.rules {
				if len(wantNames) > 0 && !wantNames[strings.ToLower(rule.Name)] {
					continue
				}
				targetRules = append(targetRules, rule)
			}
			if len(targetRules) == 0 {
				continue
			}
			matched = true
			checkRemote(b.rawURL)
			for _, rule := range targetRules {
				rule.SourceSyncedAt = &now
				rule.RuleSetID = ruleSetID
				if addMode {
					nameKey := strings.ToLower(rule.Name)
					matchKey := routeRuleMatchKey(rule.Match)
					if existingByName[nameKey] || existingByMatch[matchKey] {
						continue
					}
					if _, err := svc.Create(r.Context(), scope, rule); err != nil {
						return err
					}
					existingByName[nameKey] = true
					existingByMatch[matchKey] = true
					imported++
					continue
				}
				_, created, err := svc.UpsertByName(r.Context(), scope, rule)
				if err != nil {
					return err
				}
				if created {
					imported++
				} else {
					updated++
				}
			}
		}
		if !matched && itemName != "" {
			rules, err := svc.ListByRuleSet(r.Context(), scope, ruleSetID)
			if err == nil {
				for _, rule := range rules {
					if strings.EqualFold(rule.Name, itemName) {
						checkRemote(rule.SourceURL)
						_, err := svc.Update(r.Context(), scope, rule.ID, model.UpdateRouteRuleInput{
							SourceSyncedAt: &now,
						})
						if err == nil {
							updated++
						}
						break
					}
				}
			}
		}
		return nil
	}

	syncHosts := func() error {
		svc := s.hosts
		var items []model.CreateHostInput
		wantGitHub520 := presetID == "" || presetID == "github520"
		wantDoH := presetID == "" || presetID == "doh-bootstrap"

		if wantGitHub520 {
			live, ok := fetchGitHub520Live(r.Context())
			if ok {
				remoteOK = true
				items = append(items, live...)
			} else {
				items = append(items, fallbackGitHub520Hosts()...)
			}
		}
		if wantDoH {
			checkRemote("https://api.github.com/repos/MetaCubeX/mihomo")
			items = append(items, builtinDoHBootstrapHosts()...)
		}
		matched := false
		for _, item := range items {
			if itemName != "" && !strings.EqualFold(item.Hostname, itemName) {
				continue
			}
			matched = true
			item.SourceSyncedAt = &now
			_, created, err := svc.UpsertGlobalByHostname(r.Context(), scope, item)
			if err != nil {
				return err
			}
			if created {
				imported++
			} else {
				updated++
			}
		}
		if !matched && itemName != "" {
			list, err := svc.List(r.Context(), scope)
			if err == nil {
				for _, h := range list {
					if strings.EqualFold(h.Hostname, itemName) {
						checkRemote(h.SourceURL)
						_, err := svc.Update(r.Context(), scope, h.ID, model.UpdateHostInput{
							SourceSyncedAt: &now,
						})
						if err == nil {
							updated++
						}
						break
					}
				}
			}
		}
		return nil
	}

	syncDetectionTargets := func() error {
		svc := s.detectionplans
		cats := []string{
			model.TargetCategoryUnlock,
			model.TargetCategoryRegion,
			model.TargetCategoryIPProfile,
			model.TargetCategoryLatency,
		}
		if category != "" {
			if !model.ValidTargetCategory(category) {
				return fmt.Errorf("%w: unsupported category %q", model.ErrInvalidDetectionTarget, category)
			}
			cats = []string{category}
		} else if presetID != "" {
			switch presetID {
			case "unlock-check":
				cats = []string{model.TargetCategoryUnlock}
			case "region-check":
				cats = []string{model.TargetCategoryRegion}
			case "ip-profile":
				cats = []string{model.TargetCategoryIPProfile}
			case "latency-check":
				cats = []string{model.TargetCategoryLatency}
			}
		}
		matched := false
		for _, cat := range cats {
			builtins := model.BuiltinDetectionTargets(cat)
			for _, b := range builtins {
				if itemName != "" && !strings.EqualFold(b.Name, itemName) {
					continue
				}
				matched = true
				checkRemote(b.SourceURL)
				enabled := b.Enabled
				_, created, err := svc.UpsertTargetByCategoryName(r.Context(), scope, model.CreateDetectionTargetInput{
					Category:       b.Category,
					Name:           b.Name,
					Endpoint:       b.Endpoint,
					ExpectMarker:   b.ExpectMarker,
					Enabled:        &enabled,
					SortOrder:      b.SortOrder,
					SourceLabel:    b.SourceLabel,
					SourceURL:      b.SourceURL,
					SourceSyncedAt: &now,
				})
				if err != nil {
					return err
				}
				if created {
					imported++
				} else {
					updated++
				}
			}
		}
		if !matched && itemName != "" {
			customs, err := svc.ListCustomTargets(r.Context(), scope)
			if err == nil {
				for _, item := range customs {
					if (category == "" || item.Category == category) && strings.EqualFold(item.Name, itemName) {
						checkRemote(item.SourceURL)
						_, err := svc.UpdateTarget(r.Context(), scope, item.ID, model.UpdateDetectionTargetInput{
							SourceSyncedAt: &now,
						})
						if err == nil {
							updated++
						}
						break
					}
				}
			}
		}
		return nil
	}

	syncTagRules := func() error {
		svc := s.ruleSvc
		type tagBundle struct {
			id     string
			rawURL string
			rules  []model.CreateTagRuleInput
		}
		bundles := []tagBundle{
			{id: "substore-region-tags", rawURL: "https://api.github.com/repos/sub-store-org/Sub-Store", rules: builtinRegionTagRules()},
			{id: "sublinkpro-role-tags", rawURL: "https://api.github.com/repos/ZeroDeng01/sublinkPro", rules: builtinCapabilityTagRules()},
		}
		for _, b := range bundles {
			if presetID != "" && b.id != presetID {
				continue
			}
			var targetRules []model.CreateTagRuleInput
			for _, tr := range b.rules {
				if itemName != "" && !strings.EqualFold(tr.Name, itemName) {
					continue
				}
				targetRules = append(targetRules, tr)
			}
			if len(targetRules) == 0 {
				continue
			}
			checkRemote(b.rawURL)
			for _, tr := range targetRules {
				_, created, err := svc.UpsertByName(r.Context(), scope, tr)
				if err != nil {
					return err
				}
				if created {
					imported++
				} else {
					updated++
				}
			}
		}
		// Immediately materialize rule-origin tags onto live nodes so policy groups
		// and filters reflect the freshly synced classification rules right away.
		_, err := s.ruleSvc.Apply(r.Context(), scope)
		return err
	}

	switch domain {
	case upstreamDomainTemplates:
		err = syncTemplates()
	case upstreamDomainRouting:
		err = syncRouting()
	case upstreamDomainHosts:
		err = syncHosts()
	case upstreamDomainDetectionTargets:
		err = syncDetectionTargets()
	case upstreamDomainTagRules:
		err = syncTagRules()
	case upstreamDomainAll:
		if err = syncTemplates(); err == nil {
			if err = syncRouting(); err == nil {
				if err = syncHosts(); err == nil {
					if err = syncDetectionTargets(); err == nil {
						err = syncTagRules()
					}
				}
			}
		}
	default:
		writeAPIError(w, r, http.StatusBadRequest, "invalid_domain", "domain must be templates, routing, hosts, detection_targets, tag_rules or all")
		return
	}
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}

	mode := "builtin"
	msg := fmt.Sprintf("已使用内置标准配置完成同步（新增 %d 项，更新 %d 项）", imported, updated)
	customMode := strings.ToLower(strings.TrimSpace(req.SourceMode))
	if customMode == "url" || customMode == "paste" {
		mode = "custom"
		if customMode == "url" {
			mode = "remote"
		}
		label := "粘贴配置"
		if customMode == "url" {
			label = shortHostLabel(req.CustomURL)
		}
		msg = fmt.Sprintf("已从自定义配置（%s）完成同步（新增 %d 项，更新 %d 项）", label, imported, updated)
	} else if remoteOK {
		mode = "remote"
		msg = fmt.Sprintf("已连线开源源校验并完成同步（新增 %d 项，更新 %d 项）", imported, updated)
	}
	writeJSON(w, http.StatusOK, syncUpstreamPresetResponse{
		Domain:   domain,
		PresetID: presetID,
		ItemName: itemName,
		Mode:     mode,
		Imported: imported,
		Updated:  updated,
		SyncedAt: now.Format(time.RFC3339),
		Message:  msg,
	})
}

type diffUpstreamItem struct {
	Key         string         `json:"key"`
	Name        string         `json:"name"`
	PresetID    string         `json:"presetId,omitempty"`
	SourceLabel string         `json:"sourceLabel,omitempty"`
	SourceURL   string         `json:"sourceUrl,omitempty"`
	Status      string         `json:"status"` // "added" | "modified" | "unchanged"
	DiffSummary string         `json:"diffSummary,omitempty"`
	Upstream    map[string]any `json:"upstream,omitempty"`
	Current     map[string]any `json:"current,omitempty"`
}

type diffUpstreamSummary struct {
	Added     int `json:"added"`
	Modified  int `json:"modified"`
	Unchanged int `json:"unchanged"`
}

type diffUpstreamPresetRequest struct {
	Domain        string `json:"domain"`
	PresetID      string `json:"presetId"`
	RuleSetID     string `json:"ruleSetId"`
	TemplateID    string `json:"templateId"`
	SourceMode    string `json:"sourceMode,omitempty"`
	CustomURL     string `json:"customUrl,omitempty"`
	CustomContent string `json:"customContent,omitempty"`
}

type diffUpstreamPresetResponse struct {
	Domain         string              `json:"domain"`
	RuleSetID      string              `json:"ruleSetId,omitempty"`
	Mode           string              `json:"mode"` // "remote" | "builtin" | "custom"
	DetectedFormat string              `json:"detectedFormat,omitempty"`
	Items          []diffUpstreamItem  `json:"items"`
	Summary        diffUpstreamSummary `json:"summary"`
	CheckedAt      string              `json:"checkedAt"`
}

// handleDiffUpstreamPresets compares curated upstream definitions with local
// tenant records and returns selectable diff items.
func (s *Server) handleDiffUpstreamPresets(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req diffUpstreamPresetRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	domain := strings.ToLower(strings.TrimSpace(req.Domain))
	if domain == "" {
		domain = upstreamDomainRouting
	}
	presetID := strings.ToLower(strings.TrimSpace(req.PresetID))
	ruleSetID := strings.TrimSpace(req.RuleSetID)
	templateID := strings.TrimSpace(req.TemplateID)
	checkedAt := time.Now().UTC().Format(time.RFC3339)

	sourceMode := strings.ToLower(strings.TrimSpace(req.SourceMode))

	switch domain {
	case upstreamDomainRouting:
		if sourceMode == "url" || sourceMode == "paste" {
			customCfg, customErr := s.loadCustomSourceConfig(r.Context(), sourceMode, req.CustomURL, req.CustomContent)
			if customErr != nil {
				writeAPIError(w, r, http.StatusBadRequest, "invalid_custom_source", customErr.Error())
				return
			}
			items, summary, customErr := s.diffCustomRouting(r.Context(), scope, ruleSetID, customCfg)
			if customErr != nil {
				writeAPIError(w, r, http.StatusBadRequest, "diff_custom_routing_failed", customErr.Error())
				return
			}
			writeJSON(w, http.StatusOK, diffUpstreamPresetResponse{
				Domain:         upstreamDomainRouting,
				RuleSetID:      ruleSetID,
				Mode:           customCfg.Mode,
				DetectedFormat: customCfg.Format,
				Items:          items,
				Summary:        summary,
				CheckedAt:      checkedAt,
			})
			return
		}
		items, summary, err := s.diffUpstreamRouting(r, scope, presetID, ruleSetID)
		if err != nil {
			s.writeStoreError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, diffUpstreamPresetResponse{
			Domain:    upstreamDomainRouting,
			RuleSetID: ruleSetID,
			Mode:      "builtin",
			Items:     items,
			Summary:   summary,
			CheckedAt: checkedAt,
		})
	case upstreamDomainTemplates:
		if sourceMode == "url" || sourceMode == "paste" {
			customCfg, customErr := s.loadCustomSourceConfig(r.Context(), sourceMode, req.CustomURL, req.CustomContent)
			if customErr != nil {
				writeAPIError(w, r, http.StatusBadRequest, "invalid_custom_source", customErr.Error())
				return
			}
			items, summary, customErr := s.diffCustomTemplates(r.Context(), scope, templateID, customCfg)
			if customErr != nil {
				writeAPIError(w, r, http.StatusBadRequest, "diff_custom_templates_failed", customErr.Error())
				return
			}
			writeJSON(w, http.StatusOK, diffUpstreamPresetResponse{
				Domain:         upstreamDomainTemplates,
				Mode:           customCfg.Mode,
				DetectedFormat: customCfg.Format,
				Items:          items,
				Summary:        summary,
				CheckedAt:      checkedAt,
			})
			return
		}
		items, summary, err := s.diffUpstreamTemplates(r, scope, presetID, templateID)
		if err != nil {
			s.writeStoreError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, diffUpstreamPresetResponse{
			Domain:    upstreamDomainTemplates,
			Mode:      "builtin",
			Items:     items,
			Summary:   summary,
			CheckedAt: checkedAt,
		})
	default:
		writeAPIError(w, r, http.StatusBadRequest, "invalid_domain", "domain must be routing or templates")
	}
}

func (s *Server) diffUpstreamRouting(r *http.Request, scope tenancy.Scope, presetID, ruleSetID string) ([]diffUpstreamItem, diffUpstreamSummary, error) {
	existing, err := s.routing.ListByRuleSet(r.Context(), scope, ruleSetID)
	if err != nil {
		return nil, diffUpstreamSummary{}, err
	}
	byName := make(map[string]model.RouteRule, len(existing))
	byMatch := make(map[string]model.RouteRule, len(existing))
	for _, rule := range existing {
		byName[strings.ToLower(rule.Name)] = rule
		byMatch[routeRuleMatchKey(rule.Match)] = rule
	}
	bundles := []struct {
		id     string
		label  string
		rawURL string
		rules  []model.CreateRouteRuleInput
	}{
		{id: "meta-rules-dat", label: "MetaCubeX/meta-rules-dat", rawURL: "https://api.github.com/repos/MetaCubeX/meta-rules-dat", rules: builtinMetaRulesDat()},
		{id: "loyalsoldier-clash-rules", label: "Loyalsoldier/clash-rules", rawURL: "https://cdn.jsdelivr.net/gh/Loyalsoldier/clash-rules@release/direct.txt", rules: builtinLoyalsoldierRules()},
		{id: "blackmatrix7-ios-rules", label: "blackmatrix7/ios_rule_script", rawURL: "https://api.github.com/repos/blackmatrix7/ios_rule_script", rules: builtinBlackmatrix7Rules()},
	}
	items := make([]diffUpstreamItem, 0)
	summary := diffUpstreamSummary{}
	for _, b := range bundles {
		if presetID != "" && b.id != presetID {
			continue
		}
		for _, rule := range b.rules {
			priority := 0
			if rule.Priority != nil {
				priority = *rule.Priority
			}
			item := diffUpstreamItem{
				Key:         strings.ToLower(rule.Name),
				Name:        rule.Name,
				PresetID:    b.id,
				SourceLabel: b.label,
				SourceURL:   b.rawURL,
				Upstream: map[string]any{
					"priority":    priority,
					"match":       rule.Match,
					"targetType":  rule.TargetType,
					"targetGroup": rule.TargetGroup,
					"enabled":     rule.Enabled,
				},
			}
			current, found := byName[strings.ToLower(rule.Name)]
			if !found {
				current, found = byMatch[routeRuleMatchKey(rule.Match)]
			}
			if !found {
				item.Status = "added"
				item.DiffSummary = "本地规则集缺失，可新增"
				summary.Added++
				items = append(items, item)
				continue
			}
			item.Current = map[string]any{
				"id":          current.ID,
				"name":        current.Name,
				"priority":    current.Priority,
				"match":       current.Match,
				"targetType":  current.TargetType,
				"targetGroup": current.TargetGroup,
				"targetName":  current.TargetName,
				"enabled":     current.Enabled,
			}
			diffs := make([]string, 0, 4)
			if !strings.EqualFold(strings.TrimSpace(current.Match.Type), strings.TrimSpace(rule.Match.Type)) ||
				!strings.EqualFold(strings.TrimSpace(current.Match.Value), strings.TrimSpace(rule.Match.Value)) {
				diffs = append(diffs, fmt.Sprintf("匹配: %s/%s → %s/%s", current.Match.Type, current.Match.Value, rule.Match.Type, rule.Match.Value))
			}
			if !strings.EqualFold(strings.TrimSpace(current.TargetType), strings.TrimSpace(rule.TargetType)) {
				diffs = append(diffs, fmt.Sprintf("目标类型: %s → %s", current.TargetType, rule.TargetType))
			}
			if !strings.EqualFold(strings.TrimSpace(current.TargetGroup), strings.TrimSpace(rule.TargetGroup)) {
				diffs = append(diffs, fmt.Sprintf("目标: %s → %s", current.TargetGroup, rule.TargetGroup))
			}
			if current.Priority != priority {
				diffs = append(diffs, fmt.Sprintf("优先级: %d → %d", current.Priority, priority))
			}
			if len(diffs) == 0 {
				item.Status = "unchanged"
				summary.Unchanged++
			} else {
				item.Status = "modified"
				item.DiffSummary = strings.Join(diffs, "；")
				summary.Modified++
			}
			items = append(items, item)
		}
	}
	return items, summary, nil
}

func (s *Server) diffUpstreamTemplates(r *http.Request, scope tenancy.Scope, presetID, templateID string) ([]diffUpstreamItem, diffUpstreamSummary, error) {
	if templateID != "" {
		list, err := s.templates.List(r.Context(), scope)
		if err != nil {
			return nil, diffUpstreamSummary{}, err
		}
		var target *model.DeliveryTemplate
		for i := range list {
			if list[i].ID == templateID {
				target = &list[i]
				break
			}
		}
		if target == nil {
			return nil, diffUpstreamSummary{}, model.ErrNotFound
		}
		items := make([]diffUpstreamItem, 0)
		summary := diffUpstreamSummary{}
		existingGroups := make(map[string]model.PolicyGroupSpec, len(target.PolicyGroups))
		for _, g := range target.PolicyGroups {
			existingGroups[strings.ToLower(g.Name)] = g
		}
		for _, g := range model.BuiltinPolicyGroups() {
			item := diffUpstreamItem{
				Key:         "pg:" + g.Name,
				Name:        g.Name,
				SourceLabel: "内置标准策略组",
				Upstream:    policyGroupToMap(g),
			}
			current, ok := existingGroups[strings.ToLower(g.Name)]
			if !ok {
				item.Status = "added"
				item.DiffSummary = "模板缺少该标准策略组，可合并"
				summary.Added++
				items = append(items, item)
				continue
			}
			item.Current = policyGroupToMap(current)
			if diff := policyGroupDiffSummary(current, g); diff != "" {
				item.Status = "modified"
				item.DiffSummary = diff
				summary.Modified++
			} else {
				item.Status = "unchanged"
				summary.Unchanged++
			}
			items = append(items, item)
		}
		items = append(items,
			buildStringConfigDiffItem("cfg:dnsMode", "DNS 模式", model.DeliveryDNSFakeIP, target.DNSMode, &summary),
			buildBoolConfigDiffItem("cfg:antiDnsLeak", "防 DNS 泄漏", true, target.AntiDNSLeak, &summary),
			buildBoolConfigDiffItem("cfg:enableAutoGroup", "自动测速组", true, target.EnableAutoGroup, &summary),
			buildBoolConfigDiffItem("cfg:enableRegionGroups", "地区分组", true, target.EnableRegionGroups, &summary),
		)
		return items, summary, nil
	}

	list, err := s.templates.List(r.Context(), scope)
	if err != nil {
		return nil, diffUpstreamSummary{}, err
	}
	byName := make(map[string]model.DeliveryTemplate, len(list))
	for _, t := range list {
		byName[strings.ToLower(t.Name)] = t
	}
	specs := builtinTemplateSpecs()
	items := make([]diffUpstreamItem, 0)
	summary := diffUpstreamSummary{}
	for _, spec := range specs {
		if presetID != "" && spec.presetID != presetID {
			continue
		}
		item := diffUpstreamItem{
			Key:         strings.ToLower(spec.input.Name),
			Name:        spec.input.Name,
			PresetID:    spec.presetID,
			SourceLabel: "内置标准模板",
			SourceURL:   spec.rawURL,
			Upstream: map[string]any{
				"name":   spec.input.Name,
				"preset": spec.input.Preset,
			},
		}
		current, ok := byName[strings.ToLower(spec.input.Name)]
		if !ok {
			item.Status = "added"
			item.DiffSummary = "本地模板缺失，可新增"
			summary.Added++
			items = append(items, item)
			continue
		}
		item.Current = map[string]any{
			"id":   current.ID,
			"name": current.Name,
		}
		item.Status = "unchanged"
		summary.Unchanged++
		items = append(items, item)
	}
	return items, summary, nil
}

func routeRuleMatchKey(m model.RouteMatch) string {
	return strings.ToLower(strings.TrimSpace(m.Type)) + "|" + strings.ToLower(strings.TrimSpace(m.Value))
}

func policyGroupToMap(g model.PolicyGroupSpec) map[string]any {
	return map[string]any{
		"id":             g.ID,
		"name":           g.Name,
		"category":       g.Category,
		"type":           g.Type,
		"strategy":       g.Strategy,
		"nodeMode":       g.NodeMode,
		"groupRefs":      g.GroupRefs,
		"matchTags":      g.MatchTags,
		"matchAllTags":   g.MatchAllTags,
		"filterRegex":    g.FilterRegex,
		"excludeRegex":   g.ExcludeRegex,
		"nodeIds":        g.NodeIDs,
		"chainIds":       g.ChainIDs,
		"fallbackTarget": g.FallbackTarget,
		"sourceLabel":    g.SourceLabel,
		"sourceUrl":      g.SourceURL,
	}
}

func policyGroupDiffSummary(current, upstream model.PolicyGroupSpec) string {
	diffs := make([]string, 0, 4)
	if !strings.EqualFold(strings.TrimSpace(current.Type), strings.TrimSpace(upstream.Type)) {
		diffs = append(diffs, fmt.Sprintf("类型: %s → %s", current.Type, upstream.Type))
	}
	if !strings.EqualFold(strings.TrimSpace(current.Strategy), strings.TrimSpace(upstream.Strategy)) {
		diffs = append(diffs, fmt.Sprintf("策略: %s → %s", current.Strategy, upstream.Strategy))
	}
	if !strings.EqualFold(strings.TrimSpace(current.FilterRegex), strings.TrimSpace(upstream.FilterRegex)) {
		diffs = append(diffs, "过滤正则已变化")
	}
	if !strings.EqualFold(strings.TrimSpace(current.ExcludeRegex), strings.TrimSpace(upstream.ExcludeRegex)) {
		diffs = append(diffs, "排除正则已变化")
	}
	return strings.Join(diffs, "；")
}

func buildStringConfigDiffItem(key, name, upstreamValue, currentValue string, summary *diffUpstreamSummary) diffUpstreamItem {
	item := diffUpstreamItem{
		Key:         key,
		Name:        name,
		SourceLabel: "内置标准配置",
		Upstream:    map[string]any{"value": upstreamValue},
		Current:     map[string]any{"value": currentValue},
	}
	if strings.EqualFold(strings.TrimSpace(currentValue), strings.TrimSpace(upstreamValue)) {
		item.Status = "unchanged"
		summary.Unchanged++
	} else {
		item.Status = "modified"
		item.DiffSummary = fmt.Sprintf("%s: %q → %q", name, currentValue, upstreamValue)
		summary.Modified++
	}
	return item
}

func buildBoolConfigDiffItem(key, name string, upstreamValue, currentValue bool, summary *diffUpstreamSummary) diffUpstreamItem {
	item := diffUpstreamItem{
		Key:         key,
		Name:        name,
		SourceLabel: "内置标准配置",
		Upstream:    map[string]any{"value": upstreamValue},
		Current:     map[string]any{"value": currentValue},
	}
	if currentValue == upstreamValue {
		item.Status = "unchanged"
		summary.Unchanged++
	} else {
		item.Status = "modified"
		item.DiffSummary = fmt.Sprintf("%s: %t → %t", name, currentValue, upstreamValue)
		summary.Modified++
	}
	return item
}
