package model

import (
	"errors"
	"time"
)

const (
	TargetCategoryUnlock    = "unlock"
	TargetCategoryRegion    = "region"
	TargetCategoryIPProfile = "ip_profile"
	TargetCategoryLatency   = "latency"
)

var ErrInvalidDetectionTarget = errors.New("invalid detection target")

// DetectionTargetConfig is a configurable detection endpoint in one of the
// four detection categories: unlock, region, ip_profile, or latency.
type DetectionTargetConfig struct {
	ID             string
	TenantID       string
	Category       string
	Name           string
	TagSlug        string
	MatchDomains   []string
	Endpoint       string
	ExpectMarker   string
	Enabled        bool
	SortOrder      int
	Builtin        bool
	SourceLabel    string
	SourceURL      string
	SourceSyncedAt *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func ValidTargetCategory(cat string) bool {
	switch cat {
	case TargetCategoryUnlock, TargetCategoryRegion, TargetCategoryIPProfile, TargetCategoryLatency:
		return true
	default:
		return false
	}
}

func IsSingletonTargetCategory(cat string) bool {
	return cat == TargetCategoryIPProfile
}

// BuiltinDetectionTargets returns the curated GitHub-verified default catalog
// (RegionRestrictionCheck / UnlockTests / clash-node-purity-test / Mihomo).
func BuiltinDetectionTargets(category string) []DetectionTargetConfig {
	const (
		srcRRC    = "lmc999/RegionRestrictionCheck"
		urlRRC    = "https://github.com/lmc999/RegionRestrictionCheck"
		srcUnlock = "oneclickvirt/UnlockTests"
		urlUnlock = "https://github.com/oneclickvirt/UnlockTests"
		srcMihomo = "MetaCubeX/mihomo"
		urlMihomo = "https://github.com/MetaCubeX/mihomo"
		srcIPPure = "shuke12306/clash-node-purity-test"
		urlIPPure = "https://github.com/shuke12306/clash-node-purity-test"
	)
	switch category {
	case TargetCategoryUnlock:
		return []DetectionTargetConfig{
			{ID: "builtin-unlock-openai", Category: TargetCategoryUnlock, Name: "OpenAI", TagSlug: "openai", MatchDomains: []string{"openai.com", "oaistatic.com"}, Endpoint: "https://api.openai.com/compliance/cookie_requirements", Enabled: true, SortOrder: 1, Builtin: true, SourceLabel: srcRRC, SourceURL: urlRRC},
			{ID: "builtin-unlock-chatgpt", Category: TargetCategoryUnlock, Name: "ChatGPT", TagSlug: "chatgpt", MatchDomains: []string{"chatgpt.com"}, Endpoint: "https://chatgpt.com/cdn-cgi/trace", ExpectMarker: "loc=", Enabled: true, SortOrder: 2, Builtin: true, SourceLabel: srcUnlock, SourceURL: urlUnlock},
			{ID: "builtin-unlock-claude", Category: TargetCategoryUnlock, Name: "Claude", TagSlug: "claude", MatchDomains: []string{"claude.ai", "anthropic.com"}, Endpoint: "https://claude.ai/cdn-cgi/trace", ExpectMarker: "loc=", Enabled: true, SortOrder: 3, Builtin: true, SourceLabel: srcRRC, SourceURL: urlRRC},
			{ID: "builtin-unlock-gemini", Category: TargetCategoryUnlock, Name: "Gemini", TagSlug: "gemini", MatchDomains: []string{"gemini.google.com", "aistudio.google.com"}, Endpoint: "https://gemini.google.com/app", Enabled: true, SortOrder: 4, Builtin: true, SourceLabel: srcUnlock, SourceURL: urlUnlock},
			{ID: "builtin-unlock-netflix", Category: TargetCategoryUnlock, Name: "Netflix", TagSlug: "netflix", MatchDomains: []string{"netflix.com"}, Endpoint: "https://www.netflix.com/title/81280792", Enabled: true, SortOrder: 5, Builtin: true, SourceLabel: srcRRC, SourceURL: urlRRC},
			{ID: "builtin-unlock-youtube", Category: TargetCategoryUnlock, Name: "YouTube Premium", TagSlug: "youtube", MatchDomains: []string{"youtube.com"}, Endpoint: "https://www.youtube.com/premium", Enabled: true, SortOrder: 6, Builtin: true, SourceLabel: srcRRC, SourceURL: urlRRC},
			{ID: "builtin-unlock-disney", Category: TargetCategoryUnlock, Name: "Disney+", TagSlug: "disney", MatchDomains: []string{"disneyplus.com"}, Endpoint: "https://www.disneyplus.com/", Enabled: true, SortOrder: 7, Builtin: true, SourceLabel: srcRRC, SourceURL: urlRRC},
			{ID: "builtin-unlock-spotify", Category: TargetCategoryUnlock, Name: "Spotify", TagSlug: "spotify", MatchDomains: []string{"spotify.com"}, Endpoint: "https://open.spotify.com/", Enabled: true, SortOrder: 8, Builtin: true, SourceLabel: srcUnlock, SourceURL: urlUnlock},
			{ID: "builtin-unlock-tiktok", Category: TargetCategoryUnlock, Name: "TikTok", TagSlug: "tiktok", MatchDomains: []string{"tiktok.com"}, Endpoint: "https://www.tiktok.com/", Enabled: true, SortOrder: 9, Builtin: true, SourceLabel: srcRRC, SourceURL: urlRRC},
			{ID: "builtin-unlock-grok", Category: TargetCategoryUnlock, Name: "Grok", TagSlug: "grok", MatchDomains: []string{"x.ai", "grok.com"}, Endpoint: "https://grok.com/", Enabled: true, SortOrder: 10, Builtin: true, SourceLabel: srcUnlock, SourceURL: urlUnlock},
			{ID: "builtin-unlock-perplexity", Category: TargetCategoryUnlock, Name: "Perplexity", TagSlug: "perplexity", MatchDomains: []string{"perplexity.ai"}, Endpoint: "https://www.perplexity.ai/cdn-cgi/trace", ExpectMarker: "loc=", Enabled: true, SortOrder: 11, Builtin: true, SourceLabel: srcUnlock, SourceURL: urlUnlock},
			{ID: "builtin-unlock-mistral", Category: TargetCategoryUnlock, Name: "Mistral", TagSlug: "mistral", MatchDomains: []string{"mistral.ai"}, Endpoint: "https://mistral.ai/cdn-cgi/trace", ExpectMarker: "loc=", Enabled: true, SortOrder: 12, Builtin: true, SourceLabel: srcUnlock, SourceURL: urlUnlock},
			{ID: "builtin-unlock-poe", Category: TargetCategoryUnlock, Name: "Poe", TagSlug: "poe", MatchDomains: []string{"poe.com"}, Endpoint: "https://poe.com/cdn-cgi/trace", ExpectMarker: "loc=", Enabled: true, SortOrder: 13, Builtin: true, SourceLabel: srcUnlock, SourceURL: urlUnlock},
			{ID: "builtin-unlock-copilot", Category: TargetCategoryUnlock, Name: "Copilot", TagSlug: "copilot", MatchDomains: []string{"copilot.microsoft.com", "githubcopilot.com"}, Endpoint: "https://copilot.microsoft.com/", Enabled: true, SortOrder: 14, Builtin: true, SourceLabel: srcUnlock, SourceURL: urlUnlock},
			{ID: "builtin-unlock-muse", Category: TargetCategoryUnlock, Name: "Muse.ai", TagSlug: "muse", MatchDomains: []string{"muse.ai"}, Endpoint: "https://muse.ai/", Enabled: true, SortOrder: 15, Builtin: true, SourceLabel: srcUnlock, SourceURL: urlUnlock},
		}
	case TargetCategoryRegion:
		return []DetectionTargetConfig{
			{ID: "builtin-region-hk", Category: TargetCategoryRegion, Name: "hk", Endpoint: "https://www.google.com.hk/generate_204", Enabled: true, SortOrder: 1, Builtin: true, SourceLabel: srcMihomo, SourceURL: urlMihomo},
			{ID: "builtin-region-tw", Category: TargetCategoryRegion, Name: "tw", Endpoint: "https://www.google.com.tw/generate_204", Enabled: true, SortOrder: 2, Builtin: true, SourceLabel: srcMihomo, SourceURL: urlMihomo},
			{ID: "builtin-region-jp", Category: TargetCategoryRegion, Name: "jp", Endpoint: "https://www.google.co.jp/generate_204", Enabled: true, SortOrder: 3, Builtin: true, SourceLabel: srcMihomo, SourceURL: urlMihomo},
			{ID: "builtin-region-sg", Category: TargetCategoryRegion, Name: "sg", Endpoint: "https://www.google.com.sg/generate_204", Enabled: true, SortOrder: 4, Builtin: true, SourceLabel: srcMihomo, SourceURL: urlMihomo},
			{ID: "builtin-region-kr", Category: TargetCategoryRegion, Name: "kr", Endpoint: "https://www.google.co.kr/generate_204", Enabled: true, SortOrder: 5, Builtin: true, SourceLabel: srcMihomo, SourceURL: urlMihomo},
			{ID: "builtin-region-us", Category: TargetCategoryRegion, Name: "us", Endpoint: "https://www.google.com/generate_204", Enabled: true, SortOrder: 6, Builtin: true, SourceLabel: srcMihomo, SourceURL: urlMihomo},
			{ID: "builtin-region-uk", Category: TargetCategoryRegion, Name: "uk", Endpoint: "https://www.google.co.uk/generate_204", Enabled: true, SortOrder: 7, Builtin: true, SourceLabel: srcMihomo, SourceURL: urlMihomo},
			{ID: "builtin-region-de", Category: TargetCategoryRegion, Name: "de", Endpoint: "https://www.google.de/generate_204", Enabled: true, SortOrder: 8, Builtin: true, SourceLabel: srcMihomo, SourceURL: urlMihomo},
			{ID: "builtin-region-fr", Category: TargetCategoryRegion, Name: "fr", Endpoint: "https://www.google.fr/generate_204", Enabled: true, SortOrder: 9, Builtin: true, SourceLabel: srcMihomo, SourceURL: urlMihomo},
			{ID: "builtin-region-nl", Category: TargetCategoryRegion, Name: "nl", Endpoint: "https://www.google.nl/generate_204", Enabled: true, SortOrder: 10, Builtin: true, SourceLabel: srcMihomo, SourceURL: urlMihomo},
		}
	case TargetCategoryIPProfile:
		return []DetectionTargetConfig{
			{ID: "builtin-ip-default", Category: TargetCategoryIPProfile, Name: "default", Endpoint: "https://my.ippure.com/v1/info", Enabled: true, SortOrder: 1, Builtin: true, SourceLabel: srcIPPure, SourceURL: urlIPPure},
		}
	case TargetCategoryLatency:
		return []DetectionTargetConfig{
			{ID: "builtin-latency-google", Category: TargetCategoryLatency, Name: "Google 真实连通", Endpoint: "https://www.google.com/generate_204", Enabled: true, SortOrder: 1, Builtin: true, SourceLabel: "beck-8/subs-check", SourceURL: "https://github.com/beck-8/subs-check"},
			{ID: "builtin-latency-gstatic", Category: TargetCategoryLatency, Name: "gstatic 204 基准", Endpoint: "https://www.gstatic.com/generate_204", Enabled: true, SortOrder: 2, Builtin: true, SourceLabel: srcMihomo, SourceURL: urlMihomo},
			{ID: "builtin-latency-cloudflare", Category: TargetCategoryLatency, Name: "Cloudflare 真实载荷", Endpoint: "https://www.cloudflare.com/cdn-cgi/trace", ExpectMarker: "ip=", Enabled: true, SortOrder: 3, Builtin: true, SourceLabel: "ZeroDeng01/sublinkPro", SourceURL: "https://github.com/ZeroDeng01/sublinkPro"},
		}
	default:
		return nil
	}
}

type CreateDetectionTargetInput struct {
	Category       string
	Name           string
	TagSlug        string
	MatchDomains   []string
	Endpoint       string
	ExpectMarker   string
	Enabled        *bool
	SortOrder      int
	SourceLabel    string
	SourceURL      string
	SourceSyncedAt *time.Time
}

type UpdateDetectionTargetInput struct {
	Name           *string
	TagSlug        *string
	MatchDomains   *[]string
	Endpoint       *string
	ExpectMarker   *string
	Enabled        *bool
	SortOrder      *int
	SourceLabel    *string
	SourceURL      *string
	SourceSyncedAt *time.Time
}
