package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"nodehub/internal/model"
	"nodehub/internal/netguard"
	"nodehub/internal/tenancy"
)

const (
	customSourceMaxBytes  = 4 * 1024 * 1024
	customSourceTimeout   = 12 * time.Second
	customSourceMaxGroups = 200
	customSourceMaxRules  = 500
)

type customSourceConfig struct {
	Format       string
	Mode         string
	SourceLabel  string
	SourceURL    string
	PolicyGroups []model.PolicyGroupSpec
	Rules        []model.CreateRouteRuleInput
}

func (s *Server) loadCustomSourceConfig(ctx context.Context, sourceMode, customURL, customContent string) (*customSourceConfig, error) {
	sourceMode = strings.ToLower(strings.TrimSpace(sourceMode))
	var raw string
	var sourceLabel, sourceURL string
	mode := "custom"

	switch sourceMode {
	case "url":
		u := strings.TrimSpace(customURL)
		if u == "" {
			return nil, errors.New("自定义 URL 不能为空")
		}
		body, err := fetchCustomSourceURL(ctx, u)
		if err != nil {
			return nil, err
		}
		raw = body
		sourceURL = u
		sourceLabel = shortHostLabel(u)
		mode = "remote"
	case "paste":
		content := strings.TrimSpace(customContent)
		if content == "" {
			return nil, errors.New("自定义粘贴配置不能为空")
		}
		if len(content) > customSourceMaxBytes {
			return nil, fmt.Errorf("粘贴配置超过 %d 字节限制", customSourceMaxBytes)
		}
		raw = content
		sourceLabel = "自定义粘贴配置"
	default:
		return nil, fmt.Errorf("不支持的来源模式: %s", sourceMode)
	}

	parsed, err := parseCustomExternalConfig(raw, sourceLabel, sourceURL)
	if err != nil {
		return nil, err
	}
	parsed.Mode = mode
	return parsed, nil
}

func fetchCustomSourceURL(ctx context.Context, rawURL string) (string, error) {
	normalized := normalizeGitHubBlobURL(rawURL)
	u, err := url.Parse(normalized)
	if err != nil {
		return "", fmt.Errorf("URL 格式无效: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("仅支持 http/https 协议的自定义 URL")
	}
	if u.Host == "" {
		return "", errors.New("自定义 URL 缺少主机名")
	}

	guard := netguard.New(netguard.Config{})
	transport := &http.Transport{DialContext: guard.DialContext}
	client := &http.Client{
		Transport: transport,
		Timeout:   customSourceTimeout,
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, normalized, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "NodeHub-CustomDiff/1.0")
	req.Header.Set("Accept", "*/*")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("拉取自定义配置失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("拉取自定义配置失败: HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, customSourceMaxBytes+1))
	if err != nil {
		return "", fmt.Errorf("读取自定义配置失败: %w", err)
	}
	if len(body) > customSourceMaxBytes {
		return "", fmt.Errorf("自定义配置超过 %d 字节限制", customSourceMaxBytes)
	}
	return string(body), nil
}

func normalizeGitHubBlobURL(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Host, "github.com") {
		return raw
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 5 || parts[2] != "blob" {
		return raw
	}
	return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/%s",
		parts[0], parts[1], parts[3], strings.Join(parts[4:], "/"))
}

func shortHostLabel(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return rawURL
	}
	return u.Host
}

func parseCustomExternalConfig(raw, sourceLabel, sourceURL string) (*customSourceConfig, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("自定义配置内容为空")
	}

	if strings.HasPrefix(trimmed, "{") {
		if cfg, err := parseSingBoxJSON(trimmed, sourceLabel, sourceURL); err == nil && cfg != nil && (len(cfg.PolicyGroups) > 0 || len(cfg.Rules) > 0) {
			return cfg, nil
		}
	}

	if looksLikeClash(trimmed) {
		if cfg, err := parseClashYAML(trimmed, sourceLabel, sourceURL); err == nil && cfg != nil && (len(cfg.PolicyGroups) > 0 || len(cfg.Rules) > 0) {
			return cfg, nil
		}
	}

	if looksLikeSurge(trimmed) {
		if cfg, err := parseSurgeINI(trimmed, sourceLabel, sourceURL); err == nil && cfg != nil && (len(cfg.PolicyGroups) > 0 || len(cfg.Rules) > 0) {
			return cfg, nil
		}
	}

	if cfg, err := parseRuleProviderPayload(trimmed, sourceLabel, sourceURL); err == nil && cfg != nil && len(cfg.Rules) > 0 {
		return cfg, nil
	}

	if cfg, err := parseClashYAML(trimmed, sourceLabel, sourceURL); err == nil && cfg != nil && (len(cfg.PolicyGroups) > 0 || len(cfg.Rules) > 0) {
		return cfg, nil
	}

	return nil, errors.New("未能识别自定义配置格式（支持 Clash/Mihomo YAML、sing-box JSON、Surge INI 或 rule-provider payload）")
}

func looksLikeClash(raw string) bool {
	for _, line := range strings.Split(raw, "\n") {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "proxy-groups:") ||
			strings.HasPrefix(l, "proxies:") ||
			strings.HasPrefix(l, "rules:") ||
			strings.HasPrefix(l, "rule-providers:") {
			return true
		}
	}
	return false
}

func looksLikeSurge(raw string) bool {
	for _, line := range strings.Split(raw, "\n") {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "[") && strings.HasSuffix(l, "]") {
			lower := strings.ToLower(l)
			if strings.Contains(lower, "proxy") || strings.Contains(lower, "rule") || strings.Contains(lower, "general") {
				return true
			}
		}
	}
	return false
}

type clashConfigDoc struct {
	ProxyGroups []clashProxyGroupItem `yaml:"proxy-groups"`
	Rules       []string              `yaml:"rules"`
}

type clashProxyGroupItem struct {
	Name          string   `yaml:"name"`
	Type          string   `yaml:"type"`
	Strategy      string   `yaml:"strategy"`
	Filter        string   `yaml:"filter"`
	ExcludeFilter string   `yaml:"exclude-filter"`
	Proxies       []string `yaml:"proxies"`
	Use           []string `yaml:"use"`
}

func parseClashYAML(raw, sourceLabel, sourceURL string) (*customSourceConfig, error) {
	var cfg clashConfigDoc
	if err := yaml.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, err
	}
	if len(cfg.ProxyGroups) == 0 && len(cfg.Rules) == 0 {
		return nil, errors.New("未识别到 Clash 内容")
	}

	out := &customSourceConfig{
		Format:      "Clash YAML",
		SourceLabel: sourceLabel,
		SourceURL:   sourceURL,
	}

	groupNames := make(map[string]struct{}, len(cfg.ProxyGroups))
	for _, g := range cfg.ProxyGroups {
		if name := strings.TrimSpace(g.Name); name != "" {
			groupNames[strings.ToUpper(name)] = struct{}{}
		}
	}

	seenGroups := make(map[string]struct{}, len(cfg.ProxyGroups))
	for _, g := range cfg.ProxyGroups {
		if len(out.PolicyGroups) >= customSourceMaxGroups {
			break
		}
		spec := clashGroupToSpec(g, groupNames, sourceLabel, sourceURL)
		if spec.Name == "" {
			continue
		}
		key := strings.ToLower(spec.Name)
		if _, dup := seenGroups[key]; dup {
			continue
		}
		seenGroups[key] = struct{}{}
		out.PolicyGroups = append(out.PolicyGroups, spec)
	}

	seenRules := make(map[string]struct{}, len(cfg.Rules))
	for idx, r := range cfg.Rules {
		if len(out.Rules) >= customSourceMaxRules {
			break
		}
		rule, ok := clashRuleToRouteRule(r, idx, sourceLabel, sourceURL)
		if !ok {
			continue
		}
		key := routeRuleMatchKey(rule.Match)
		if _, dup := seenRules[key]; dup {
			continue
		}
		seenRules[key] = struct{}{}
		out.Rules = append(out.Rules, rule)
	}

	if len(out.PolicyGroups) == 0 && len(out.Rules) == 0 {
		return nil, errors.New("Clash 配置中未解析到有效策略组或规则")
	}
	return out, nil
}

func clashGroupToSpec(g clashProxyGroupItem, groupNames map[string]struct{}, sourceLabel, sourceURL string) model.PolicyGroupSpec {
	name := strings.TrimSpace(g.Name)
	if name == "" {
		return model.PolicyGroupSpec{}
	}
	typ := normalizeClashGroupType(g.Type)
	spec := model.PolicyGroupSpec{
		ID:          stableCustomID("custom-clash", name),
		Name:        name,
		Type:        typ,
		SourceLabel: sourceLabel,
		SourceURL:   sourceURL,
	}
	if g.Strategy != "" {
		spec.Strategy = normalizeClashStrategy(g.Strategy)
	}

	refs := g.Proxies
	if len(refs) == 0 && len(g.Use) > 0 {
		refs = g.Use
	}

	if g.Filter != "" {
		spec.NodeMode = "regex"
		spec.FilterRegex = g.Filter
		spec.ExcludeRegex = g.ExcludeFilter
		return spec
	}

	if len(refs) > 0 {
		allGroups := true
		cleanRefs := make([]string, 0, len(refs))
		for _, ref := range refs {
			trimmedRef := strings.TrimSpace(ref)
			if trimmedRef == "" {
				continue
			}
			cleanRefs = append(cleanRefs, trimmedRef)
			up := strings.ToUpper(trimmedRef)
			if up == "DIRECT" || up == "REJECT" || up == "REJECT-DROP" {
				continue
			}
			if _, ok := groupNames[up]; !ok {
				allGroups = false
			}
		}
		if allGroups && len(cleanRefs) > 0 {
			spec.NodeMode = "groups"
			spec.GroupRefs = cleanRefs
			return spec
		}
	}

	spec.NodeMode = "regex"
	return spec
}

func clashRuleToRouteRule(raw string, index int, sourceLabel, sourceURL string) (model.CreateRouteRuleInput, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "#") {
		return model.CreateRouteRuleInput{}, false
	}
	parts := splitCSV(raw)
	if len(parts) < 3 {
		return model.CreateRouteRuleInput{}, false
	}

	ruleType := strings.ToUpper(strings.TrimSpace(parts[0]))
	var match model.RouteMatch
	var target string

	switch ruleType {
	case "DOMAIN":
		match = model.RouteMatch{Type: model.RouteMatchDomain, Value: parts[1]}
		target = parts[2]
	case "DOMAIN-SUFFIX":
		match = model.RouteMatch{Type: model.RouteMatchDomainSuffix, Value: parts[1]}
		target = parts[2]
	case "GEOSITE":
		match = model.RouteMatch{Type: model.RouteMatchGeoSite, Value: parts[1]}
		target = parts[2]
	case "GEOIP":
		match = model.RouteMatch{Type: model.RouteMatchGeoIP, Value: parts[1]}
		target = parts[2]
	case "IP-CIDR", "IP-CIDR6":
		match = model.RouteMatch{Type: model.RouteMatchIPCIDR, Value: parts[1]}
		target = parts[2]
	case "DST-PORT":
		match = model.RouteMatch{Type: model.RouteMatchPort, Value: parts[1]}
		target = parts[2]
	case "SRC-IP-CIDR":
		match = model.RouteMatch{Type: model.RouteMatchSourceIP, Value: parts[1]}
		target = parts[2]
	default:
		return model.CreateRouteRuleInput{}, false
	}

	if strings.TrimSpace(match.Value) == "" {
		return model.CreateRouteRuleInput{}, false
	}
	rule := makeCustomRouteRule(match.Type, match.Value, target, 100+index, sourceLabel, sourceURL)
	return rule, true
}

type singboxConfigDoc struct {
	Outbounds []singboxOutboundItem `json:"outbounds"`
	Route     struct {
		Rules []singboxRouteRuleItem `json:"rules"`
	} `json:"route"`
}

type singboxOutboundItem struct {
	Type      string   `json:"type"`
	Tag       string   `json:"tag"`
	Outbounds []string `json:"outbounds"`
	Strategy  string   `json:"strategy,omitempty"`
}

type singboxRouteRuleItem struct {
	Domain       []string `json:"domain,omitempty"`
	DomainSuffix []string `json:"domain_suffix,omitempty"`
	IPCIDR       []string `json:"ip_cidr,omitempty"`
	GeoSite      []string `json:"geosite,omitempty"`
	GeoIP        []string `json:"geoip,omitempty"`
	Port         []int    `json:"port,omitempty"`
	SourceIPCIDR []string `json:"source_ip_cidr,omitempty"`
	Outbound     string   `json:"outbound,omitempty"`
}

func parseSingBoxJSON(raw, sourceLabel, sourceURL string) (*customSourceConfig, error) {
	var cfg singboxConfigDoc
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, err
	}
	if len(cfg.Outbounds) == 0 && len(cfg.Route.Rules) == 0 {
		return nil, errors.New("未识别到 sing-box 内容")
	}

	out := &customSourceConfig{
		Format:      "sing-box JSON",
		SourceLabel: sourceLabel,
		SourceURL:   sourceURL,
	}

	seenGroups := make(map[string]struct{})
	for _, o := range cfg.Outbounds {
		if len(out.PolicyGroups) >= customSourceMaxGroups {
			break
		}
		spec, ok := singboxOutboundToSpec(o, sourceLabel, sourceURL)
		if !ok {
			continue
		}
		key := strings.ToLower(spec.Name)
		if _, dup := seenGroups[key]; dup {
			continue
		}
		seenGroups[key] = struct{}{}
		out.PolicyGroups = append(out.PolicyGroups, spec)
	}

	seenRules := make(map[string]struct{})
	prio := 100
	for _, r := range cfg.Route.Rules {
		if len(out.Rules) >= customSourceMaxRules {
			break
		}
		for _, rule := range singboxRulesToModel(r, &prio, sourceLabel, sourceURL) {
			if len(out.Rules) >= customSourceMaxRules {
				break
			}
			key := routeRuleMatchKey(rule.Match)
			if _, dup := seenRules[key]; dup {
				continue
			}
			seenRules[key] = struct{}{}
			out.Rules = append(out.Rules, rule)
		}
	}

	if len(out.PolicyGroups) == 0 && len(out.Rules) == 0 {
		return nil, errors.New("sing-box 配置中未解析到有效策略组或规则")
	}
	return out, nil
}

func singboxOutboundToSpec(o singboxOutboundItem, sourceLabel, sourceURL string) (model.PolicyGroupSpec, bool) {
	var typ string
	switch strings.ToLower(strings.TrimSpace(o.Type)) {
	case "selector":
		typ = "select"
	case "urltest":
		typ = "url-test"
	case "fallback":
		typ = "fallback"
	case "load-balance":
		typ = "load-balance"
	default:
		return model.PolicyGroupSpec{}, false
	}
	tag := strings.TrimSpace(o.Tag)
	if tag == "" {
		return model.PolicyGroupSpec{}, false
	}
	spec := model.PolicyGroupSpec{
		ID:          stableCustomID("custom-singbox", tag),
		Name:        tag,
		Type:        typ,
		NodeMode:    "groups",
		GroupRefs:   append([]string{}, o.Outbounds...),
		SourceLabel: sourceLabel,
		SourceURL:   sourceURL,
	}
	if typ == "load-balance" && o.Strategy != "" {
		spec.Strategy = normalizeClashStrategy(o.Strategy)
	}
	return spec, true
}

func singboxRulesToModel(r singboxRouteRuleItem, prio *int, sourceLabel, sourceURL string) []model.CreateRouteRuleInput {
	target := strings.TrimSpace(r.Outbound)
	out := make([]model.CreateRouteRuleInput, 0, 8)
	addRule := func(mt, val string) {
		if strings.TrimSpace(val) == "" {
			return
		}
		out = append(out, makeCustomRouteRule(mt, val, target, *prio, sourceLabel, sourceURL))
		*prio++
	}
	for _, v := range r.Domain {
		addRule(model.RouteMatchDomain, v)
	}
	for _, v := range r.DomainSuffix {
		addRule(model.RouteMatchDomainSuffix, v)
	}
	for _, v := range r.GeoSite {
		addRule(model.RouteMatchGeoSite, v)
	}
	for _, v := range r.GeoIP {
		addRule(model.RouteMatchGeoIP, v)
	}
	for _, v := range r.IPCIDR {
		addRule(model.RouteMatchIPCIDR, v)
	}
	for _, v := range r.SourceIPCIDR {
		addRule(model.RouteMatchSourceIP, v)
	}
	for _, v := range r.Port {
		addRule(model.RouteMatchPort, strconv.Itoa(v))
	}
	return out
}

func parseSurgeINI(raw, sourceLabel, sourceURL string) (*customSourceConfig, error) {
	out := &customSourceConfig{
		Format:      "Surge INI",
		SourceLabel: sourceLabel,
		SourceURL:   sourceURL,
	}
	section := ""
	seenGroups := make(map[string]struct{})
	seenRules := make(map[string]struct{})
	ruleIdx := 0

	for _, line := range strings.Split(raw, "\n") {
		l := strings.TrimSpace(line)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, ";") || strings.HasPrefix(l, "//") {
			continue
		}
		if strings.HasPrefix(l, "[") && strings.HasSuffix(l, "]") {
			section = strings.ToLower(strings.TrimSpace(l[1 : len(l)-1]))
			continue
		}
		switch section {
		case "proxy group", "proxy groups":
			if len(out.PolicyGroups) >= customSourceMaxGroups {
				continue
			}
			spec, ok := parseSurgeProxyGroupLine(l, sourceLabel, sourceURL)
			if !ok {
				continue
			}
			key := strings.ToLower(spec.Name)
			if _, dup := seenGroups[key]; dup {
				continue
			}
			seenGroups[key] = struct{}{}
			out.PolicyGroups = append(out.PolicyGroups, spec)
		case "rule":
			if len(out.Rules) >= customSourceMaxRules {
				continue
			}
			rule, ok := clashRuleToRouteRule(l, ruleIdx, sourceLabel, sourceURL)
			if !ok {
				continue
			}
			ruleIdx++
			key := routeRuleMatchKey(rule.Match)
			if _, dup := seenRules[key]; dup {
				continue
			}
			seenRules[key] = struct{}{}
			out.Rules = append(out.Rules, rule)
		}
	}

	if len(out.PolicyGroups) == 0 && len(out.Rules) == 0 {
		return nil, errors.New("Surge 配置中未解析到有效策略组或规则")
	}
	return out, nil
}

func parseSurgeProxyGroupLine(line, sourceLabel, sourceURL string) (model.PolicyGroupSpec, bool) {
	parts := splitCSV(line)
	if len(parts) < 2 {
		return model.PolicyGroupSpec{}, false
	}
	head := parts[0]
	eq := strings.Index(head, "=")
	if eq < 0 {
		return model.PolicyGroupSpec{}, false
	}
	name := strings.TrimSpace(head[:eq])
	if name == "" {
		return model.PolicyGroupSpec{}, false
	}
	members := append([]string{strings.TrimSpace(head[eq+1:])}, parts[1:]...)
	if len(members) < 1 {
		return model.PolicyGroupSpec{}, false
	}
	typ := normalizeSurgeGroupType(members[0])
	if typ == "" {
		return model.PolicyGroupSpec{}, false
	}
	refs := make([]string, 0, len(members)-1)
	for _, m := range members[1:] {
		m = strings.TrimSpace(m)
		if m == "" || strings.Contains(m, "=") {
			continue
		}
		refs = append(refs, m)
	}
	return model.PolicyGroupSpec{
		ID:          stableCustomID("custom-surge", name),
		Name:        name,
		Type:        typ,
		NodeMode:    "groups",
		GroupRefs:   refs,
		SourceLabel: sourceLabel,
		SourceURL:   sourceURL,
	}, true
}

func normalizeSurgeGroupType(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "select":
		return "select"
	case "url-test", "url-test-policy":
		return "url-test"
	case "fallback":
		return "fallback"
	case "load-balance", "load-balance-policy":
		return "load-balance"
	default:
		return ""
	}
}

func parseRuleProviderPayload(raw, sourceLabel, sourceURL string) (*customSourceConfig, error) {
	out := &customSourceConfig{
		Format:      "Rule Provider",
		SourceLabel: sourceLabel,
		SourceURL:   sourceURL,
	}
	seen := make(map[string]struct{})
	idx := 0

	for _, line := range strings.Split(raw, "\n") {
		if len(out.Rules) >= customSourceMaxRules {
			break
		}
		l := strings.TrimSpace(line)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, ";") || strings.HasPrefix(l, "//") || l == "payload:" {
			continue
		}
		if strings.HasPrefix(l, "- ") || strings.HasPrefix(l, "-\t") || strings.HasPrefix(l, "-") {
			l = strings.TrimSpace(strings.TrimPrefix(l, "-"))
		} else {
			continue
		}
		l = strings.Trim(l, `"'`)
		if l == "" {
			continue
		}
		rule, ok := ruleProviderLineToRule(l, idx, sourceLabel, sourceURL)
		if !ok {
			continue
		}
		idx++
		key := routeRuleMatchKey(rule.Match)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out.Rules = append(out.Rules, rule)
	}

	if len(out.Rules) == 0 {
		return nil, errors.New("rule-provider payload 中未解析到规则")
	}
	return out, nil
}

func ruleProviderLineToRule(line string, idx int, sourceLabel, sourceURL string) (model.CreateRouteRuleInput, bool) {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "+.") {
		val := strings.TrimPrefix(trimmed, "+.")
		return makeCustomRouteRule(model.RouteMatchDomainSuffix, val, "PROXY", 100+idx, sourceLabel, sourceURL), true
	}
	if strings.HasPrefix(trimmed, ".") {
		val := strings.TrimPrefix(trimmed, ".")
		return makeCustomRouteRule(model.RouteMatchDomainSuffix, val, "PROXY", 100+idx, sourceLabel, sourceURL), true
	}
	if strings.Contains(trimmed, ",") {
		if len(strings.Split(trimmed, ",")) == 2 {
			trimmed += ",PROXY"
		}
		return clashRuleToRouteRule(trimmed, idx, sourceLabel, sourceURL)
	}
	return model.CreateRouteRuleInput{}, false
}

func normalizeClashGroupType(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "select":
		return "select"
	case "url-test", "urltest":
		return "url-test"
	case "fallback":
		return "fallback"
	case "load-balance", "loadbalance":
		return "load-balance"
	default:
		return "select"
	}
}

func normalizeClashStrategy(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "consistent-hashing", "consistent_hashing":
		return "consistent-hashing"
	case "round-robin", "round_robin":
		return "round-robin"
	case "sticky-sessions", "sticky_sessions":
		return "sticky-sessions"
	default:
		return strings.TrimSpace(s)
	}
}

func applyRouteTarget(rule *model.CreateRouteRuleInput, target string) {
	t := strings.TrimSpace(target)
	up := strings.ToUpper(t)
	switch up {
	case "DIRECT":
		rule.TargetType = model.RouteTargetDirect
	case "REJECT", "REJECT-DROP":
		rule.TargetType = model.RouteTargetReject
	case "", "PROXY":
		rule.TargetType = model.RouteTargetProxy
	default:
		rule.TargetType = model.RouteTargetGroup
		rule.TargetGroup = t
	}
}

func makeCustomRouteRule(matchType, value, target string, prio int, sourceLabel, sourceURL string) model.CreateRouteRuleInput {
	enabled := true
	name := matchType + ":" + value
	if strings.TrimSpace(target) != "" {
		name += " -> " + strings.TrimSpace(target)
	}
	match := model.RouteMatch{Type: matchType, Value: strings.TrimSpace(value)}
	rule := model.CreateRouteRuleInput{
		Name:        name,
		Priority:    &prio,
		Match:       match,
		Enabled:     &enabled,
		SourceLabel: sourceLabel,
		SourceURL:   sourceURL,
	}
	applyRouteTarget(&rule, target)
	return rule
}

func splitCSV(s string) []string {
	var parts []string
	var cur strings.Builder
	inQuote := false
	for _, r := range s {
		switch r {
		case '"':
			inQuote = !inQuote
		case ',':
			if inQuote {
				cur.WriteRune(r)
			} else {
				parts = append(parts, strings.TrimSpace(cur.String()))
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	parts = append(parts, strings.TrimSpace(cur.String()))
	return parts
}

func stableCustomID(prefix, name string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(strings.TrimSpace(name))))
	return fmt.Sprintf("%s-%08x", prefix, h.Sum32())
}

func (s *Server) diffCustomRouting(ctx context.Context, scope tenancy.Scope, ruleSetID string, cfg *customSourceConfig) ([]diffUpstreamItem, diffUpstreamSummary, error) {
	if cfg == nil {
		return nil, diffUpstreamSummary{}, errors.New("自定义来源为空")
	}
	if len(cfg.Rules) == 0 {
		return nil, diffUpstreamSummary{}, errors.New("自定义配置中未解析到有效分流规则")
	}

	existing, err := s.routing.ListByRuleSet(ctx, scope, ruleSetID)
	if err != nil {
		return nil, diffUpstreamSummary{}, err
	}
	byName := make(map[string]model.RouteRule, len(existing))
	byMatch := make(map[string]model.RouteRule, len(existing))
	for _, r := range existing {
		byName[strings.ToLower(r.Name)] = r
		byMatch[routeRuleMatchKey(r.Match)] = r
	}

	items := make([]diffUpstreamItem, 0, len(cfg.Rules))
	summary := diffUpstreamSummary{}
	for _, rule := range cfg.Rules {
		priority := 0
		if rule.Priority != nil {
			priority = *rule.Priority
		}
		item := diffUpstreamItem{
			Key:         strings.ToLower(rule.Name),
			Name:        rule.Name,
			PresetID:    "custom",
			SourceLabel: cfg.SourceLabel,
			SourceURL:   cfg.SourceURL,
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
		var diffs []string
		if !strings.EqualFold(strings.TrimSpace(current.TargetType), strings.TrimSpace(rule.TargetType)) {
			diffs = append(diffs, fmt.Sprintf("目标类型: %s → %s", current.TargetType, rule.TargetType))
		}
		if !strings.EqualFold(strings.TrimSpace(current.TargetGroup), strings.TrimSpace(rule.TargetGroup)) {
			diffs = append(diffs, fmt.Sprintf("目标: %s → %s", current.TargetGroup, rule.TargetGroup))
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
	return items, summary, nil
}

func (s *Server) diffCustomTemplates(ctx context.Context, scope tenancy.Scope, templateID string, cfg *customSourceConfig) ([]diffUpstreamItem, diffUpstreamSummary, error) {
	if cfg == nil {
		return nil, diffUpstreamSummary{}, errors.New("自定义来源为空")
	}
	if len(cfg.PolicyGroups) == 0 {
		return nil, diffUpstreamSummary{}, errors.New("自定义配置中未解析到有效策略组")
	}
	list, err := s.templates.List(ctx, scope)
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
	if target == nil && len(list) > 0 {
		target = &list[0]
	}
	if target == nil {
		return nil, diffUpstreamSummary{}, model.ErrNotFound
	}

	existingGroups := make(map[string]model.PolicyGroupSpec, len(target.PolicyGroups))
	for _, g := range target.PolicyGroups {
		existingGroups[strings.ToLower(g.Name)] = g
	}

	items := make([]diffUpstreamItem, 0, len(cfg.PolicyGroups))
	summary := diffUpstreamSummary{}
	for _, g := range cfg.PolicyGroups {
		item := diffUpstreamItem{
			Key:         "pg:" + g.Name,
			Name:        g.Name,
			PresetID:    "custom",
			SourceLabel: cfg.SourceLabel,
			SourceURL:   cfg.SourceURL,
			Upstream:    policyGroupToMap(g),
		}
		current, ok := existingGroups[strings.ToLower(g.Name)]
		if !ok {
			item.Status = "added"
			item.DiffSummary = "模板缺少该策略组，可合并"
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
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].Status != items[j].Status && (items[i].Status == "added" || (items[i].Status == "modified" && items[j].Status == "unchanged"))
	})
	return items, summary, nil
}
