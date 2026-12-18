package model

import (
	"strings"
	"time"
)

// Delivery template constants.
const (
	DeliveryFinalProxy  = "proxy"
	DeliveryFinalDirect = "direct"

	DeliveryDNSFakeIP    = "fake-ip"
	DeliveryDNSRedirHost = "redir-host"

	DeliveryPresetMinimal  = "minimal"
	DeliveryPresetStandard = "standard"
	DeliveryPresetFull     = "full"
	DeliveryPresetCustom   = "custom"

	DefaultExcludeRegex = "过期|剩余|流量|官网|测试|到期|套餐|expire|traffic|reset"

	PolicyGroupTypeSelect      = "select"
	PolicyGroupTypeURLTest     = "url-test"
	PolicyGroupTypeFallback    = "fallback"
	PolicyGroupTypeLoadBalance = "load-balance"

	PolicyNodeModeGroups = "groups"
	PolicyNodeModeTag    = "tag"
	PolicyNodeModeRegex  = "regex"
	PolicyNodeModeManual = "manual"
	PolicyNodeModeChain  = "chain"

	PolicyLBStrategyConsistentHashing = "consistent-hashing"
	PolicyLBStrategyRoundRobin        = "round-robin"
	PolicyLBStrategyStickySessions    = "sticky-sessions"
)

// Share format constants.
const (
	ShareFormatAuto    = "auto"
	ShareFormatClash   = "clash"
	ShareFormatSingBox = "singbox"
	ShareFormatSurge   = "surge"
	ShareFormatBase64  = "base64"
	ShareFormatLinks   = "links"
	ShareFormatV2ray   = "v2ray"
	// ShareFormatStash is a Clash-family YAML alias; ShareFormatSurfboard is a
	// Surge-family INI alias for clients that accept those config dialects.
	ShareFormatStash     = "stash"
	ShareFormatSurfboard = "surfboard"
	// ShareFormatLoon is a URI/Base64 subscription payload for Loon.
	ShareFormatLoon = "loon"
	// ShareFormatQuantumultX renders a native Quantumult X profile.
	ShareFormatQuantumultX = "quantumultx"
	// ShareFormatEgern renders a native Egern Profile YAML.
	ShareFormatEgern = "egern"

	DefaultShareMaxNodes = 5000
	MaxShareNodes        = 20000
)

// ValidShareFormat reports whether format is a supported export.
func ValidShareFormat(format string) bool {
	switch format {
	case ShareFormatAuto, ShareFormatClash, ShareFormatSingBox, ShareFormatSurge,
		ShareFormatBase64, ShareFormatLinks, ShareFormatV2ray, ShareFormatStash, ShareFormatSurfboard, ShareFormatLoon, ShareFormatQuantumultX, ShareFormatEgern:
		return true
	default:
		return false
	}
}

// ValidConcreteShareFormat reports whether format names an explicit export.
func ValidConcreteShareFormat(format string) bool {
	return format != ShareFormatAuto && ValidShareFormat(format)
}

// PolicyGroupSpec defines one business/scenario proxy policy group.
type PolicyGroupSpec struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Category       string   `json:"category,omitempty"`
	Type           string   `json:"type"`
	Strategy       string   `json:"strategy,omitempty"`
	NodeMode       string   `json:"nodeMode"`
	GroupRefs      []string `json:"groupRefs,omitempty"`
	MatchTags      []string `json:"matchTags,omitempty"`
	MatchAllTags   bool     `json:"matchAllTags,omitempty"`
	FilterRegex    string   `json:"filterRegex,omitempty"`
	ExcludeRegex   string   `json:"excludeRegex,omitempty"`
	NodeIDs        []string `json:"nodeIds,omitempty"`
	ChainIDs       []string `json:"chainIds,omitempty"`
	FallbackTarget string   `json:"fallbackTarget,omitempty"`
	FailClosed     bool     `json:"failClosed,omitempty"`
	PinNodeID      string   `json:"pinNodeId,omitempty"`
	PinChainID     string   `json:"pinChainId,omitempty"`
	BoundAccount   string   `json:"boundAccount,omitempty"`
	SourceLabel    string   `json:"sourceLabel,omitempty"`
	SourceURL      string   `json:"sourceUrl,omitempty"`
}

// IsFailClosed reports whether the policy group must block traffic (REJECT)
// when zero live nodes satisfy its filter/tag/pinned-exit rules rather than
// leaking to general fallback nodes.
func (p PolicyGroupSpec) IsFailClosed() bool {
	return p.FailClosed ||
		strings.TrimSpace(p.PinNodeID) != "" ||
		strings.TrimSpace(p.PinChainID) != "" ||
		strings.EqualFold(strings.TrimSpace(p.FallbackTarget), "REJECT")
}

// DeliveryTemplate is a named subscription delivery template skeleton.
type DeliveryTemplate struct {
	ID                        string
	TenantID                  string
	RouteRuleSetID            string
	Name                      string
	Preset                    string
	ProxyGroupName            string
	EnableAutoGroup           bool
	AutoGroupName             string
	URLTestURL                string
	URLTestIntervalSec        int
	URLTestToleranceMs        int
	EnableFallbackGroup       bool
	EnableRegionGroups        bool
	AntiDNSLeak               bool
	ExcludeRegex              string
	IncludeRegex              string
	IncludeSharedRoutingRules bool
	DefaultFinalAction        string
	DNSMode                   string
	DNSNameservers            []string
	PolicyGroups              []PolicyGroupSpec
	CreatedAt                 time.Time
	UpdatedAt                 time.Time
	IsDefault                 bool
	Builtin                   bool
	SourceLabel               string
	SourceURL                 string
	SourceSyncedAt            *time.Time
}

// BuiltinPolicyGroups returns curated scenario policy groups.
func BuiltinPolicyGroups() []PolicyGroupSpec {
	return []PolicyGroupSpec{
		{
			ID: "openai", Name: "ChatGPT / OpenAI", Category: "ai", Type: PolicyGroupTypeLoadBalance,
			Strategy:     PolicyLBStrategyStickySessions,
			NodeMode:     PolicyNodeModeTag,
			GroupRefs:    []string{"US", "JP", "SG", "TW"},
			MatchTags:    []string{"cap:openai"},
			MatchAllTags: true,
			FilterRegex:  "US|美国|JP|日本|SG|新加坡|TW|台湾|DE|德国|GB|UK|英国",
			ExcludeRegex: "HK|香港|CN|中国|过期|剩余",
			FailClosed:   true, FallbackTarget: "REJECT",
		},
		{
			ID: "claude", Name: "Claude", Category: "ai", Type: PolicyGroupTypeLoadBalance,
			Strategy:     PolicyLBStrategyStickySessions,
			NodeMode:     PolicyNodeModeTag,
			GroupRefs:    []string{"US", "JP", "SG", "EU"},
			MatchTags:    []string{"cap:claude"},
			MatchAllTags: true,
			FilterRegex:  "US|美国|JP|日本|SG|新加坡|DE|德国|GB|UK|英国",
			ExcludeRegex: "HK|香港|CN|中国|RU|俄罗斯|过期|剩余",
			FailClosed:   true, FallbackTarget: "REJECT",
		},
		{
			ID: "gemini", Name: "Gemini", Category: "ai", Type: PolicyGroupTypeURLTest,
			NodeMode:     PolicyNodeModeTag,
			GroupRefs:    []string{"US", "JP", "SG", "TW"},
			MatchTags:    []string{"cap:gemini"},
			MatchAllTags: true,
			FailClosed:   true, FallbackTarget: "REJECT",
		},
		{
			ID: "grok", Name: "Grok / xAI", Category: "ai", Type: PolicyGroupTypeLoadBalance,
			Strategy:     PolicyLBStrategyStickySessions,
			NodeMode:     PolicyNodeModeTag,
			GroupRefs:    []string{"US", "JP", "SG", "EU"},
			MatchTags:    []string{"cap:grok"},
			MatchAllTags: true,
			FailClosed:   true, FallbackTarget: "REJECT",
		},
		{
			ID: "ai", Name: "AI 服务", Category: "ai", Type: PolicyGroupTypeFallback,
			NodeMode:       PolicyNodeModeTag,
			GroupRefs:      []string{"US", "JP", "SG", "TW", "EU", "AUTO", "PROXY"},
			MatchTags:      []string{"cap:ai"},
			FilterRegex:    "US|美国|JP|日本|SG|新加坡|TW|台湾|DE|德国|GB|UK|英国",
			ExcludeRegex:   "HK|香港|CN|中国|过期|剩余",
			FallbackTarget: "PROXY",
		},
		{
			ID: "streaming", Name: "流媒体", Category: "streaming", Type: PolicyGroupTypeSelect,
			NodeMode:       PolicyNodeModeTag,
			GroupRefs:      []string{"HK", "TW", "JP", "SG", "US", "PROXY"},
			MatchTags:      []string{"cap:streaming"},
			FallbackTarget: "PROXY",
		},
		{
			ID: "telegram", Name: "电报消息", Category: "social", Type: PolicyGroupTypeSelect,
			NodeMode:       PolicyNodeModeGroups,
			GroupRefs:      []string{"AUTO", "SG", "HK", "JP", "US", "PROXY"},
			FallbackTarget: "PROXY",
		},
		{
			ID: "dev", Name: "GitHub 与开发", Category: "dev", Type: PolicyGroupTypeSelect,
			NodeMode:       PolicyNodeModeGroups,
			GroupRefs:      []string{"PROXY", "AUTO", "JP", "SG", "US", "DIRECT"},
			FallbackTarget: "PROXY",
		},
		{
			ID: "finance", Name: "金融与支付", Category: "custom", Type: PolicyGroupTypeSelect,
			NodeMode:   PolicyNodeModeTag,
			GroupRefs:  []string{"US", "SG", "HK", "PROXY"},
			MatchTags:  []string{"line:residential", "role:landing"},
			FailClosed: true, FallbackTarget: "REJECT",
		},
		{
			ID: "gaming", Name: "游戏低延迟", Category: "gaming", Type: PolicyGroupTypeURLTest,
			NodeMode:       PolicyNodeModeTag,
			MatchTags:      []string{"line:fast", "line:iplc"},
			FallbackTarget: "PROXY",
		},
		{
			ID: "apple", Name: "Apple 服务", Category: "custom", Type: PolicyGroupTypeSelect,
			NodeMode:       PolicyNodeModeGroups,
			GroupRefs:      []string{"DIRECT", "PROXY", "US", "HK"},
			FallbackTarget: "DIRECT",
		},
		{
			ID: "shopping", Name: "海外购物", Category: "custom", Type: PolicyGroupTypeSelect,
			NodeMode:       PolicyNodeModeGroups,
			GroupRefs:      []string{"US", "JP", "HK", "SG", "PROXY"},
			FallbackTarget: "PROXY",
		},
		{
			ID: "news", Name: "国际资讯", Category: "custom", Type: PolicyGroupTypeSelect,
			NodeMode:       PolicyNodeModeGroups,
			GroupRefs:      []string{"PROXY", "AUTO", "US", "HK", "JP"},
			FallbackTarget: "PROXY",
		},
		{
			ID: "direct", Name: "国内直连", Category: "direct", Type: PolicyGroupTypeSelect,
			NodeMode:       PolicyNodeModeGroups,
			GroupRefs:      []string{"DIRECT", "PROXY"},
			FallbackTarget: "DIRECT",
		},
		{
			ID: "reject", Name: "广告拦截", Category: "reject", Type: PolicyGroupTypeSelect,
			NodeMode:       PolicyNodeModeGroups,
			GroupRefs:      []string{"REJECT", "DIRECT"},
			FallbackTarget: "REJECT",
		},
	}
}

// DefaultDeliveryTemplate returns the built-in template for a tenant.
func DefaultDeliveryTemplate(tenantID string) DeliveryTemplate {
	return DeliveryTemplate{
		ID:                        "",
		TenantID:                  tenantID,
		Name:                      "标准全能模板",
		Preset:                    DeliveryPresetStandard,
		ProxyGroupName:            "PROXY",
		EnableAutoGroup:           true,
		AutoGroupName:             "AUTO",
		URLTestURL:                "https://www.gstatic.com/generate_204",
		URLTestIntervalSec:        300,
		URLTestToleranceMs:        50,
		EnableFallbackGroup:       false,
		EnableRegionGroups:        true,
		AntiDNSLeak:               true,
		ExcludeRegex:              "",
		IncludeRegex:              "",
		IncludeSharedRoutingRules: true,
		DefaultFinalAction:        DeliveryFinalProxy,
		DNSMode:                   DeliveryDNSFakeIP,
		DNSNameservers:            []string{"https://1.1.1.1/dns-query", "https://dns.google/dns-query"},
		PolicyGroups:              BuiltinPolicyGroups(),
		IsDefault:                 true,
		Builtin:                   true,
		SourceLabel:               "HaoMesh Standard",
		SourceURL:                 "",
	}
}

// CreateShareInput carries a share ready for insertion; the token is hashed by the caller.
type CreateShareInput struct {
	Name            string
	Expression      string
	SavedQueryID    string
	TemplateID      string
	FormatTemplates map[string]string
	SelectionMode   string
	SelectedNodeIDs []string
	ExcludeRegex    string
	IncludeRegex    string
	Deduplicate     *bool
	OnlyHealthy     bool
	MaxLatencyMs    int
	NameTemplate    string
	NodeScript      string
	ChainIDs        []string
	Format          string
	TokenHash       string
	TokenPrefix     string
	ExpiresAt       *time.Time
	MaxNodes        int
	MaxDevices      int
	AllowPaid       bool
}

// Share is a tokenized subscription export record.
type Share struct {
	ID              string
	TenantID        string
	Name            string
	Expression      string
	SavedQueryID    string
	TemplateID      string
	FormatTemplates map[string]string
	SelectionMode   string
	SelectedNodeIDs []string
	ExcludeRegex    string
	IncludeRegex    string
	Deduplicate     bool
	OnlyHealthy     bool
	MaxLatencyMs    int
	NameTemplate    string
	NodeScript      string
	ChainIDs        []string
	Format          string
	TokenHash       string
	TokenPrefix     string
	ExpiresAt       *time.Time
	RevokedAt       *time.Time
	LastAccessedAt  *time.Time
	AccessCount     int64
	MaxNodes        int
	MaxDevices      int
	AllowPaid       bool
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// UpdateShareInput carries optional PATCH fields.
type UpdateShareInput struct {
	Name            *string
	Format          *string
	ExpiresAt       *time.Time
	ClearExpiresAt  bool
	SavedQueryID    *string
	Expression      *string
	TemplateID      *string
	FormatTemplates *map[string]string
	SelectionMode   *string
	SelectedNodeIDs *[]string
	ExcludeRegex    *string
	IncludeRegex    *string
	Deduplicate     *bool
	OnlyHealthy     *bool
	MaxLatencyMs    *int
	NameTemplate    *string
	NodeScript      *string
	ChainIDs        *[]string
	MaxNodes        *int
	MaxDevices      *int
	AllowPaid       *bool
}

// UpsertDeliveryTemplateInput carries a template ready for insert/update.
type UpsertDeliveryTemplateInput struct {
	Name                      string
	RouteRuleSetID            string
	Preset                    string
	ProxyGroupName            string
	EnableAutoGroup           bool
	AutoGroupName             string
	URLTestURL                string
	URLTestIntervalSec        int
	URLTestToleranceMs        int
	EnableFallbackGroup       bool
	EnableRegionGroups        bool
	AntiDNSLeak               bool
	ExcludeRegex              string
	IncludeRegex              string
	IncludeSharedRoutingRules bool
	DefaultFinalAction        string
	DNSMode                   string
	DNSNameservers            []string
	PolicyGroups              []PolicyGroupSpec
	IsDefault                 bool
	SourceLabel               string
	SourceURL                 string
	SourceSyncedAt            *time.Time
}

// ShareAccess is one recorded subscription access.
type ShareAccess struct {
	ID         int64
	AccessedAt time.Time
	RemoteHash string
	Status     int
	NodeCount  int
	Bytes      int64
	ClientKind string
	DocETag    string
	Format     string
	NodeNames  []string
}
