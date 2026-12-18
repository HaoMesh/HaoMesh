package share

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"haomesh/internal/domain"
	"haomesh/internal/model"
	"haomesh/internal/protocol"
	"haomesh/internal/tenancy"
)

type regionBucket struct {
	Name    string
	Pattern *regexp.Regexp
}

var defaultRegionBuckets = []regionBucket{
	{Name: "HK", Pattern: regexp.MustCompile(`(?i)(🇭🇰|\bhk\b|hong\s*kong|香港)`)},
	{Name: "TW", Pattern: regexp.MustCompile(`(?i)(🇹🇼|\btw\b|taiwan|台湾|台灣)`)},
	{Name: "JP", Pattern: regexp.MustCompile(`(?i)(🇯🇵|\bjp\b|japan|tokyo|osaka|日本|东京|大阪)`)},
	{Name: "SG", Pattern: regexp.MustCompile(`(?i)(🇸🇬|\bsg\b|singapore|新加坡|狮城)`)},
	{Name: "US", Pattern: regexp.MustCompile(`(?i)(🇺🇸|\bus\b|united\s*states|america|los\s*angeles|san\s*jose|seattle|new\s*york|美国|洛杉矶|圣何塞)`)},
	{Name: "KR", Pattern: regexp.MustCompile(`(?i)(🇰🇷|\bkr\b|korea|seoul|首尔|韩国|韓國)`)},
	{Name: "AU", Pattern: regexp.MustCompile(`(?i)(🇦🇺|\bau\b|australia|sydney|melbourne|悉尼|墨尔本|澳大利亚|澳洲)`)},
	{Name: "UK", Pattern: regexp.MustCompile(`(?i)(🇬🇧|\buk\b|\bgb\b|united\s*kingdom|britain|london|伦敦|英国|英國)`)},
	{Name: "DE", Pattern: regexp.MustCompile(`(?i)(🇩🇪|\bde\b|germany|frankfurt|法兰克福|德国|德國)`)},
	{Name: "EU", Pattern: regexp.MustCompile(`(?i)(🇫🇷|🇳🇱|🇨🇭|🇮🇹|🇪🇸|🇸🇪|\bfr\b|\bnl\b|\bch\b|\bit\b|\bes\b|\bse\b|france|netherlands|switzerland|paris|amsterdam|zurich|europe|欧洲|法国|荷兰|瑞士|意大利|西班牙|瑞典)`)},
}

type matchedRegionGroup struct {
	Name    string
	Members []string
}

func buildRegionGroups(names []string) []matchedRegionGroup {
	if len(names) == 0 {
		return nil
	}
	var groups []matchedRegionGroup
	for _, bucket := range defaultRegionBuckets {
		var matched []string
		for _, name := range names {
			if bucket.Pattern.MatchString(name) {
				matched = append(matched, name)
			}
		}
		if len(matched) > 0 {
			groups = append(groups, matchedRegionGroup{
				Name:    bucket.Name,
				Members: matched,
			})
		}
	}
	return groups
}

func filterNodesByRegex(nodes []RenderNode, excludeExpr, includeExpr string) []RenderNode {
	if strings.TrimSpace(excludeExpr) == "" && strings.TrimSpace(includeExpr) == "" {
		return nodes
	}
	var excludeRe, includeRe *regexp.Regexp
	if expr := strings.TrimSpace(excludeExpr); expr != "" {
		excludeRe, _ = regexp.Compile("(?i)" + expr)
	}
	if expr := strings.TrimSpace(includeExpr); expr != "" {
		includeRe, _ = regexp.Compile("(?i)" + expr)
	}
	filtered := make([]RenderNode, 0, len(nodes))
	for _, n := range nodes {
		label := n.DisplayName
		if label == "" && n.Node != nil {
			label = n.Node.Server
		}
		if excludeRe != nil && excludeRe.MatchString(label) {
			continue
		}
		if includeRe != nil && !includeRe.MatchString(label) {
			continue
		}
		filtered = append(filtered, n)
	}
	return filtered
}

func dedupeRenderNodes(nodes []RenderNode) []RenderNode {
	if len(nodes) <= 1 {
		return nodes
	}
	seen := make(map[string]struct{}, len(nodes))
	out := make([]RenderNode, 0, len(nodes))
	for _, n := range nodes {
		if n.Node == nil {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(n.Node.Protocol)) + "|" +
			strings.ToLower(strings.TrimSpace(n.Node.Server)) + "|" +
			strconv.Itoa(n.Node.Port)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, n)
	}
	return out
}

type chainProxyGroup struct {
	ChainID         string
	Name            string
	Type            string // "url-test" or "select"
	Members         []string
	ExposeInPrimary bool
}

func (s *Service) resolveShareChainNodes(ctx context.Context, scope tenancy.Scope, chainIDs []string, existingNames map[string]struct{}) ([]namedNode, []chainProxyGroup) {
	if len(chainIDs) == 0 || s.credentials == nil {
		return nil, nil
	}
	used := make(map[string]struct{}, len(existingNames)+len(chainIDs)*6)
	for k := range existingNames {
		used[k] = struct{}{}
	}
	uniqueName := func(base string) string {
		clean := strings.TrimSpace(base)
		if clean == "" {
			clean = "chain"
		}
		candidate := clean
		for i := 2; ; i++ {
			if _, exists := used[candidate]; !exists {
				used[candidate] = struct{}{}
				return candidate
			}
			candidate = fmt.Sprintf("%s-%d", clean, i)
		}
	}

	var outNodes []namedNode
	var outGroups []chainProxyGroup

	for _, id := range chainIDs {
		ch, err := s.shares.GetChain(ctx, scope, id)
		if err != nil || !ch.Enabled || len(ch.Hops) < 2 {
			continue
		}
		hops := append([]model.ChainHop(nil), ch.Hops...)
		sort.SliceStable(hops, func(i, j int) bool { return hops[i].Position < hops[j].Position })

		// 2-hop Relay Group -> Landing Exit(s): supports 1..N relay entry nodes
		// (compiled into an auto url-test relay group when N>1) and 1..M landing
		// exit nodes dialing through that relay entry/group.
		if len(hops) == 2 {
			entryProbe, err1 := s.shares.ShareNodes(ctx, scope, hops[0].SelectorExpression, 100, true)
			exitProbe, err2 := s.shares.ShareNodes(ctx, scope, hops[1].SelectorExpression, 100, true)
			if err1 == nil && err2 == nil && len(entryProbe) > 0 && len(exitProbe) > 0 {
				entryRender, errE1 := s.buildRenderNodes(ctx, scope, entryProbe, "")
				exitRender, errE2 := s.buildRenderNodes(ctx, scope, exitProbe, "")
				if errE1 == nil && errE2 == nil && len(entryRender) > 0 && len(exitRender) > 0 {
					entryIDSet := make(map[string]struct{}, len(entryRender))
					entryNames := make([]string, 0, len(entryRender))
					for idx, en := range entryRender {
						if en.Node == nil {
							continue
						}
						entryIDSet[en.ID] = struct{}{}
						hopLabel := strings.TrimSpace(en.DisplayName)
						if hopLabel == "" {
							hopLabel = en.Node.Server
						}
						label := uniqueName(fmt.Sprintf("🔗 %s·入口%d (%s)", ch.Name, idx+1, hopLabel))
						outNodes = append(outNodes, namedNode{
							RenderNode: RenderNode{
								ID:               en.ID,
								DisplayName:      label,
								Node:             en.Node,
								HiddenFromGroups: true,
							},
							Name: label,
						})
						entryNames = append(entryNames, label)
					}
					if len(entryNames) == 0 {
						continue
					}
					dialerTarget := entryNames[0]
					if len(entryNames) > 1 {
						entryGroupName := uniqueName("🔗 " + ch.Name + "·中转入口")
						outGroups = append(outGroups, chainProxyGroup{
							ChainID:         ch.ID,
							Name:            entryGroupName,
							Type:            "url-test",
							Members:         entryNames,
							ExposeInPrimary: false,
						})
						dialerTarget = entryGroupName
					}

					// Filter out accidental overlap with entry nodes to avoid loops.
					validExits := make([]RenderNode, 0, len(exitRender))
					for _, ex := range exitRender {
						if ex.Node == nil {
							continue
						}
						if _, same := entryIDSet[ex.ID]; same && len(entryIDSet) == 1 {
							continue
						}
						validExits = append(validExits, ex)
					}
					if len(validExits) == 0 {
						continue
					}
					if len(validExits) == 1 {
						ex := validExits[0]
						label := uniqueName("🔗 " + ch.Name)
						outNodes = append(outNodes, namedNode{
							RenderNode: RenderNode{
								ID:               ex.ID,
								DisplayName:      label,
								Node:             ex.Node,
								DialerProxy:      dialerTarget,
								HiddenFromGroups: false,
								Tags:             ex.Tags,
								Country:          ex.Country,
								ChainID:          ch.ID,
							},
							Name: label,
						})
					} else {
						exitNames := make([]string, 0, len(validExits))
						for _, ex := range validExits {
							exLabel := strings.TrimSpace(ex.DisplayName)
							if exLabel == "" {
								exLabel = ex.Node.Server
							}
							label := uniqueName(fmt.Sprintf("🔗 %s · %s", ch.Name, exLabel))
							outNodes = append(outNodes, namedNode{
								RenderNode: RenderNode{
									ID:               ex.ID,
									DisplayName:      label,
									Node:             ex.Node,
									DialerProxy:      dialerTarget,
									HiddenFromGroups: false,
									Tags:             ex.Tags,
									Country:          ex.Country,
									ChainID:          ch.ID,
								},
								Name: label,
							})
							exitNames = append(exitNames, label)
						}
						exitGroupName := uniqueName("🔗 " + ch.Name)
						outGroups = append(outGroups, chainProxyGroup{
							ChainID:         ch.ID,
							Name:            exitGroupName,
							Type:            "select",
							Members:         exitNames,
							ExposeInPrimary: true,
						})
					}
					continue
				}
			}
		}

		// Classic 3-8 hop resolution (1 node per hop).
		res, err := s.chains.Resolve(ctx, ch)
		if err != nil || len(res.Hops) < 2 {
			continue
		}
		prevName := ""
		for idx, hop := range res.Hops {
			isExit := idx == len(res.Hops)-1
			var label string
			if isExit {
				label = uniqueName("🔗 " + ch.Name)
			} else {
				hopLabel := strings.TrimSpace(hop.Meta.DisplayName)
				if hopLabel == "" {
					hopLabel = hop.Meta.Server
				}
				label = uniqueName(fmt.Sprintf("🔗 %s · Hop%d (%s)", ch.Name, idx+1, hopLabel))
			}
			outNodes = append(outNodes, namedNode{
				RenderNode: RenderNode{
					ID:               hop.Meta.ID,
					DisplayName:      label,
					Node:             hop.Node,
					DialerProxy:      prevName,
					HiddenFromGroups: !isExit,
					ChainID:          ch.ID,
				},
				Name: label,
			})
			prevName = label
		}
	}
	return outNodes, outGroups
}

const surgeContentType = "text/plain; charset=utf-8"

// RenderOptions customizes one subscription render call without mutating the
// stored share row. FormatOverride takes precedence over UserAgent auto-detection.
type RenderOptions struct {
	FormatOverride   string
	UserAgent        string
	TemplateOverride *model.DeliveryTemplate
}

// DetectClientFormat maps an HTTP User-Agent header to the most compatible
// concrete subscription format (Surge, sing-box, Clash/Mihomo, or V2Ray).
func DetectClientFormat(userAgent string) string {
	ua := strings.ToLower(strings.TrimSpace(userAgent))
	switch {
	case strings.Contains(ua, "surge"):
		return model.ShareFormatSurge
	case strings.Contains(ua, "sing-box"),
		strings.Contains(ua, "singbox"),
		strings.Contains(ua, "sfa/"),
		strings.Contains(ua, "sfi/"),
		strings.Contains(ua, "sfm/"),
		strings.Contains(ua, "hiddify"),
		strings.Contains(ua, "karing"),
		strings.Contains(ua, "nekobox"):
		return model.ShareFormatSingBox
	case strings.Contains(ua, "clash"),
		strings.Contains(ua, "mihomo"),
		strings.Contains(ua, "stash"),
		strings.Contains(ua, "flclash"),
		strings.Contains(ua, "verge"):
		return model.ShareFormatClash
	case strings.Contains(ua, "loon"):
		return model.ShareFormatLoon
	case strings.Contains(ua, "egern"):
		return model.ShareFormatEgern
	case strings.Contains(ua, "quantumult"):
		return model.ShareFormatQuantumultX
	case strings.Contains(ua, "shadowrocket"),
		strings.Contains(ua, "v2ray"):
		return model.ShareFormatV2ray
	default:
		return model.ShareFormatClash
	}
}

// ResolveEffectiveFormat picks the concrete client format for a share fetch.
func ResolveEffectiveFormat(shareFormat, overrideFormat, userAgent string) (string, error) {
	if trimmed := strings.ToLower(strings.TrimSpace(overrideFormat)); trimmed != "" {
		if !model.ValidConcreteShareFormat(trimmed) {
			return "", fmt.Errorf("share: unsupported format %q", overrideFormat)
		}
		return trimmed, nil
	}
	if shareFormat == model.ShareFormatAuto {
		return DetectClientFormat(userAgent), nil
	}
	if !model.ValidConcreteShareFormat(shareFormat) {
		return "", fmt.Errorf("share: unsupported format %q", shareFormat)
	}
	return shareFormat, nil
}

// RenderWithOptions renders a share using the tenant's global delivery template
// and shared routing rules, supporting Surge, Clash, sing-box, and URI formats.
func (s *Service) RenderWithOptions(ctx context.Context, sh *model.Share, opts RenderOptions) (*Document, error) {
	if s == nil || s.shares == nil {
		return nil, fmt.Errorf("share: store is not configured")
	}
	if sh == nil {
		return nil, fmt.Errorf("share: nil share")
	}
	if s.credentials == nil {
		return nil, fmt.Errorf("share: credential resolver is not configured")
	}
	format, err := ResolveEffectiveFormat(sh.Format, opts.FormatOverride, opts.UserAgent)
	if err != nil {
		return nil, err
	}

	scope := tenancy.Scope{TenantID: sh.TenantID}
	probeNodes, err := s.shares.ShareNodesForShare(ctx, scope, sh)
	if err != nil {
		return nil, err
	}
	nodes, err := s.buildRenderNodes(ctx, scope, probeNodes, sh.NameTemplate)
	if err != nil {
		return nil, err
	}
	hosts, err := s.hosts.Effective(ctx, scope, model.HostScopeShare, sh.ID)
	if err != nil {
		return nil, fmt.Errorf("share: load hosts: %w", err)
	}
	var resolvers map[string]string
	if rSrc, ok := s.hosts.(hostResolverSource); ok {
		if rMap, rErr := rSrc.EffectiveResolvers(ctx, scope, model.HostScopeShare, sh.ID); rErr == nil {
			resolvers = rMap
		}
	}

	var tpl model.DeliveryTemplate
	if opts.TemplateOverride != nil {
		tpl = *opts.TemplateOverride
	} else {
		chosenTemplateID := strings.TrimSpace(sh.FormatTemplates[format])
		if chosenTemplateID == "" {
			chosenTemplateID = strings.TrimSpace(sh.TemplateID)
		}
		if chosenTemplateID != "" {
			tpl, err = s.templates.GetByID(ctx, scope, chosenTemplateID)
		} else {
			tpl, err = s.templates.Get(ctx, scope)
		}
		if err != nil {
			tpl, err = s.templates.Get(ctx, scope)
			if err != nil {
				tpl = model.DefaultDeliveryTemplate(sh.TenantID)
			}
		}
	}

	// Share-level regex filters override template defaults when specified.
	excludeExpr := tpl.ExcludeRegex
	if strings.TrimSpace(sh.ExcludeRegex) != "" {
		excludeExpr = sh.ExcludeRegex
	}
	includeExpr := tpl.IncludeRegex
	if strings.TrimSpace(sh.IncludeRegex) != "" {
		includeExpr = sh.IncludeRegex
	}
	nodes = filterNodesByRegex(nodes, excludeExpr, includeExpr)
	if sh.Deduplicate {
		nodes = dedupeRenderNodes(nodes)
	}

	rules := loadEnabledRulesForTemplate(ctx, scope, s.rules, tpl)

	doc, err := s.renderNodesWithTemplateAndResolvers(ctx, scope, format, nodes, sh.ChainIDs, sh.MaxNodes, hosts, resolvers, &tpl, rules)
	if err != nil {
		return nil, err
	}
	return s.applyShareScript(ctx, sh, doc)
}

type hostResolverSource interface {
	EffectiveResolvers(ctx context.Context, scope tenancy.Scope, kind, scopeID string) (map[string]string, error)
}

// routeRuleSetSource is an optional capability exposed by RouteRuleSource
// implementations that can scope rules to a specific rule set.
type routeRuleSetSource interface {
	ListByRuleSet(ctx context.Context, scope tenancy.Scope, ruleSetID string) ([]model.RouteRule, error)
}

// loadEnabledRulesForTemplate loads and orders the enabled route rules that
// should apply to the given template. When the template binds a rule set and
// the source supports rule set lookups, only that rule set is used; otherwise
// the tenant's shared rules are used as a fallback.
func loadEnabledRulesForTemplate(ctx context.Context, scope tenancy.Scope, src RouteRuleSource, tpl model.DeliveryTemplate) []model.RouteRule {
	if !tpl.IncludeSharedRoutingRules || src == nil {
		return nil
	}
	var (
		loaded []model.RouteRule
		err    error
	)
	if id := strings.TrimSpace(tpl.RouteRuleSetID); id != "" {
		if rsSrc, ok := src.(routeRuleSetSource); ok {
			loaded, err = rsSrc.ListByRuleSet(ctx, scope, id)
		} else {
			loaded, err = src.List(ctx, scope)
		}
	} else {
		loaded, err = src.List(ctx, scope)
	}
	if err != nil {
		return nil
	}
	rules := make([]model.RouteRule, 0, len(loaded))
	for _, r := range loaded {
		if r.Enabled {
			rules = append(rules, r)
		}
	}
	sort.SliceStable(rules, func(i, j int) bool {
		if rules[i].Priority != rules[j].Priority {
			return rules[i].Priority < rules[j].Priority
		}
		return rules[i].ID < rules[j].ID
	})
	return rules
}

// RenderTemplatePreview renders a live preview of a delivery template with
// sample nodes and the tenant's active shared routing rules.
func (s *Service) RenderTemplatePreview(ctx context.Context, scope tenancy.Scope, format string, tpl model.DeliveryTemplate, sampleLimit int) (*Document, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if !model.ValidConcreteShareFormat(format) {
		return nil, fmt.Errorf("share: unsupported format %q", format)
	}
	if sampleLimit <= 0 || sampleLimit > 50 {
		sampleLimit = 12
	}
	probeNodes, err := s.shares.ShareNodes(ctx, scope, "", sampleLimit, true)
	if err != nil {
		return nil, err
	}
	nodes, err := s.buildRenderNodes(ctx, scope, probeNodes, "")
	if err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		nodes = samplePreviewNodes()
	}
	hosts, err := s.hosts.Effective(ctx, scope, model.HostScopeGlobal, "")
	if err != nil {
		hosts = nil
	}
	var resolvers map[string]string
	if rSrc, ok := s.hosts.(hostResolverSource); ok {
		if rMap, rErr := rSrc.EffectiveResolvers(ctx, scope, model.HostScopeGlobal, ""); rErr == nil {
			resolvers = rMap
		}
	}
	rules := loadEnabledRulesForTemplate(ctx, scope, s.rules, tpl)
	nodes = filterNodesByRegex(nodes, tpl.ExcludeRegex, tpl.IncludeRegex)
	return s.renderNodesWithTemplateAndResolvers(ctx, scope, format, nodes, nil, sampleLimit, hosts, resolvers, &tpl, rules)
}

func samplePreviewNodes() []RenderNode {
	return []RenderNode{
		{
			ID:          "sample-hk",
			DisplayName: "HK-Sample-01",
			Country:     "HK",
			Tags:        []string{"region:hk", "line:fast", "role:relay", "cap:streaming"},
			Node: &domain.Node{
				Protocol: "ss",
				Server:   "hk.example.invalid",
				Port:     8388,
				Method:   "aes-256-gcm",
				Password: "preview-only-password",
			},
		},
		{
			ID:          "sample-jp",
			DisplayName: "JP-Sample-01",
			Country:     "JP",
			Tags:        []string{"region:jp", "line:fast", "cap:ai", "cap:openai", "cap:gemini", "cap:streaming"},
			Node: &domain.Node{
				Protocol: "trojan",
				Server:   "jp.example.invalid",
				Port:     443,
				Password: "preview-only-password",
				Security: domain.Security{Type: "tls", SNI: "jp.example.invalid"},
			},
		},
		{
			ID:          "sample-us",
			DisplayName: "US-Sample-01",
			Country:     "US",
			Tags:        []string{"region:us", "role:landing", "cap:ai", "cap:openai", "cap:claude", "cap:grok", "cap:streaming"},
			Node: &domain.Node{
				Protocol: "trojan",
				Server:   "us.example.invalid",
				Port:     443,
				Password: "preview-only-password",
				Security: domain.Security{Type: "tls", SNI: "us.example.invalid"},
			},
		},
	}
}

func (s *Service) renderNodesWithTemplate(
	ctx context.Context,
	scope tenancy.Scope,
	format string,
	nodes []RenderNode,
	chainIDs []string,
	maxNodes int,
	hosts map[string]string,
	tpl *model.DeliveryTemplate,
	rules []model.RouteRule,
) (*Document, error) {
	return s.renderNodesWithTemplateAndResolvers(ctx, scope, format, nodes, chainIDs, maxNodes, hosts, nil, tpl, rules)
}

func (s *Service) renderNodesWithTemplateAndResolvers(
	ctx context.Context,
	scope tenancy.Scope,
	format string,
	nodes []RenderNode,
	chainIDs []string,
	maxNodes int,
	hosts map[string]string,
	resolvers map[string]string,
	tpl *model.DeliveryTemplate,
	rules []model.RouteRule,
) (*Document, error) {
	if !model.ValidConcreteShareFormat(format) {
		return nil, fmt.Errorf("share: unsupported format %q", format)
	}
	if maxNodes == 0 {
		maxNodes = model.DefaultShareMaxNodes
	}
	if maxNodes < 1 || maxNodes > model.MaxShareNodes {
		return nil, fmt.Errorf("share: max nodes must be between 1 and %d", model.MaxShareNodes)
	}

	ordered := make([]RenderNode, 0, len(nodes))
	for _, n := range nodes {
		if n.Node == nil {
			continue
		}
		ordered = append(ordered, n)
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		left, right := ordered[i], ordered[j]
		if left.DisplayName != right.DisplayName {
			return left.DisplayName < right.DisplayName
		}
		return left.ID < right.ID
	})
	if len(ordered) > maxNodes {
		ordered = ordered[:maxNodes]
	}
	named := assignNames(ordered)
	// Collect both share-level chain IDs and any chain IDs referenced by template policy groups.
	effectiveChainIDs := make([]string, 0, len(chainIDs))
	seenChainID := make(map[string]struct{}, len(chainIDs))
	for _, cid := range chainIDs {
		trimmed := strings.TrimSpace(cid)
		if trimmed == "" {
			continue
		}
		if _, dup := seenChainID[trimmed]; !dup {
			seenChainID[trimmed] = struct{}{}
			effectiveChainIDs = append(effectiveChainIDs, trimmed)
		}
	}
	if tpl != nil {
		for _, pg := range tpl.PolicyGroups {
			if pg.NodeMode != model.PolicyNodeModeChain {
				continue
			}
			for _, cid := range pg.ChainIDs {
				trimmed := strings.TrimSpace(cid)
				if trimmed == "" {
					continue
				}
				if _, dup := seenChainID[trimmed]; !dup {
					seenChainID[trimmed] = struct{}{}
					effectiveChainIDs = append(effectiveChainIDs, trimmed)
				}
			}
		}
	}
	var extraGroups []chainProxyGroup
	if len(effectiveChainIDs) > 0 {
		existing := make(map[string]struct{}, len(named))
		for _, n := range named {
			existing[n.Name] = struct{}{}
		}
		var chained []namedNode
		chained, extraGroups = s.resolveShareChainNodes(ctx, scope, effectiveChainIDs, existing)
		named = append(named, chained...)
	}

	var (
		content     []byte
		contentType string
		err         error
	)
	switch format {
	case model.ShareFormatClash, model.ShareFormatStash:
		if tpl != nil {
			content, contentType, err = renderClashWithTemplate(named, extraGroups, hosts, resolvers, *tpl, rules)
		} else {
			content, contentType, err = renderClash(named, hosts)
		}
	case model.ShareFormatSingBox:
		if tpl != nil {
			content, contentType, err = renderSingBoxWithTemplate(named, extraGroups, resolvers, *tpl, rules)
		} else {
			content, contentType, err = renderSingBox(named)
		}
	case model.ShareFormatSurge, model.ShareFormatSurfboard:
		eff := model.DefaultDeliveryTemplate("")
		if tpl != nil {
			eff = *tpl
		}
		content, contentType, err = renderSurgeWithTemplate(named, extraGroups, hosts, resolvers, eff, rules)
	case model.ShareFormatBase64:
		content, contentType, err = renderBase64(named)
	case model.ShareFormatLinks:
		content, contentType, err = renderLinks(named)
	case model.ShareFormatV2ray:
		content, contentType, err = renderV2ray(named)
	case model.ShareFormatLoon:
		if tpl != nil {
			content, contentType, err = renderLoonWithTemplate(named, extraGroups, hosts, resolvers, *tpl, rules)
		} else {
			content, contentType, err = renderLoon(named)
		}
	case model.ShareFormatQuantumultX:
		if tpl != nil {
			content, contentType, err = renderQuantumultXWithTemplate(named, extraGroups, hosts, *tpl, rules)
		} else {
			content, contentType, err = renderQuantumultX(named)
		}
	case model.ShareFormatEgern:
		if tpl != nil {
			content, contentType, err = renderEgernWithTemplate(named, extraGroups, *tpl, rules)
		} else {
			content, contentType, err = renderEgern(named)
		}
	}
	if err != nil {
		return nil, err
	}
	if len(content) > MaxDocumentBytes {
		return nil, ErrDocumentTooLarge
	}
	return &Document{
		Content:     content,
		ContentType: contentType,
		ETag:        computeETag(content),
		Format:      format,
		NodeCount:   len(named),
		NodeNames:   collectNamedNodeNames(named),
	}, nil
}

type compiledPolicyGroup struct {
	Name     string
	Type     string // select | url-test | fallback | load-balance
	Strategy string // consistent-hashing | round-robin | sticky-sessions
	Members  []string
}

func resolveSpecialGroupToken(token, proxyGroup, autoGroup string, available map[string]bool) (string, bool) {
	t := strings.TrimSpace(token)
	if t == "" {
		return "", false
	}
	switch strings.ToUpper(t) {
	case "DIRECT":
		return "DIRECT", true
	case "REJECT":
		return "REJECT", true
	case "PROXY":
		return proxyGroup, true
	case "AUTO":
		if available[autoGroup] {
			return autoGroup, true
		}
		return "", false
	}
	if available[t] {
		return t, true
	}
	return "", false
}

func compilePolicyGroups(
	nodes []namedNode,
	extraGroups []chainProxyGroup,
	regionGroups []matchedRegionGroup,
	tpl model.DeliveryTemplate,
	proxyGroup string,
	autoGroup string,
	nameMapper func(string) string,
) []compiledPolicyGroup {
	if len(tpl.PolicyGroups) == 0 {
		return nil
	}
	if nameMapper == nil {
		nameMapper = func(s string) string { return s }
	}
	available := map[string]bool{
		proxyGroup: true,
		"DIRECT":   true,
		"REJECT":   true,
	}
	visibleNodes := make([]namedNode, 0, len(nodes))
	for _, n := range nodes {
		if !n.HiddenFromGroups {
			visibleNodes = append(visibleNodes, n)
		}
	}
	if tpl.EnableAutoGroup && len(visibleNodes) > 0 {
		available[autoGroup] = true
	}
	if tpl.EnableFallbackGroup && len(visibleNodes) > 0 {
		available["FALLBACK"] = true
	}
	for _, rg := range regionGroups {
		available[rg.Name] = true
	}
	for _, cg := range extraGroups {
		if cg.ExposeInPrimary {
			available[nameMapper(cg.Name)] = true
		}
	}
	// Pre-register custom policy group names so groups can reference peer groups cleanly.
	reservedBase := map[string]bool{
		strings.ToLower(proxyGroup): true,
		strings.ToLower(autoGroup):  true,
		"fallback":                  true,
		"direct":                    true,
		"reject":                    true,
	}
	for _, rg := range regionGroups {
		reservedBase[strings.ToLower(rg.Name)] = true
	}
	for _, cg := range extraGroups {
		reservedBase[strings.ToLower(nameMapper(cg.Name))] = true
	}

	out := make([]compiledPolicyGroup, 0, len(tpl.PolicyGroups))
	seenGroup := make(map[string]bool, len(tpl.PolicyGroups))
	for _, pg := range tpl.PolicyGroups {
		name := strings.TrimSpace(nameMapper(pg.Name))
		if name == "" {
			continue
		}
		lower := strings.ToLower(name)
		if reservedBase[lower] || seenGroup[lower] {
			continue
		}
		seenGroup[lower] = true
		available[name] = true
	}

	seenEmit := make(map[string]bool, len(tpl.PolicyGroups))
	for _, pg := range tpl.PolicyGroups {
		name := strings.TrimSpace(nameMapper(pg.Name))
		if name == "" {
			continue
		}
		lower := strings.ToLower(name)
		if reservedBase[lower] || seenEmit[lower] {
			continue
		}
		seenEmit[lower] = true

		gType := pg.Type
		if gType == "" {
			gType = model.PolicyGroupTypeSelect
		}
		members := make([]string, 0, 16)
		seenMember := map[string]bool{name: true}
		addMember := func(m string) {
			if m == "" || seenMember[m] {
				return
			}
			seenMember[m] = true
			members = append(members, m)
		}

		// For select groups in tag/regex modes, prepend pinned groupRefs shortcuts (e.g. US, JP, SG)
		// so users can pick either a region auto-group or an individual matched node.
		addGroupRefs := func() {
			for _, ref := range pg.GroupRefs {
				if resolved, ok := resolveSpecialGroupToken(ref, proxyGroup, autoGroup, available); ok {
					addMember(resolved)
				}
			}
		}

		// Account-to-Exit strict pin: if PinNodeID or PinChainID is set, lock
		// traffic exclusively to that single node or multi-hop chain and fail
		// closed (REJECT) whenever it is absent/offline.
		if pinnedID := strings.TrimSpace(pg.PinNodeID); pinnedID != "" {
			gType = model.PolicyGroupTypeSelect
			pg.Strategy = ""
			for _, n := range visibleNodes {
				if n.ID == pinnedID {
					addMember(nameMapper(n.Name))
					break
				}
			}
		} else if pinnedChainID := strings.TrimSpace(pg.PinChainID); pinnedChainID != "" {
			gType = model.PolicyGroupTypeSelect
			pg.Strategy = ""
			for _, cg := range extraGroups {
				if cg.ExposeInPrimary && cg.ChainID == pinnedChainID {
					addMember(nameMapper(cg.Name))
				}
			}
			for _, n := range visibleNodes {
				if n.ChainID != "" && n.ChainID == pinnedChainID {
					addMember(nameMapper(n.Name))
				}
			}
		} else {
			switch pg.NodeMode {
			case model.PolicyNodeModeGroups, "":
				addGroupRefs()
			case model.PolicyNodeModeTag:
				if gType == model.PolicyGroupTypeSelect {
					addGroupRefs()
				}
				wantTags := make([]string, 0, len(pg.MatchTags))
				for _, t := range pg.MatchTags {
					if trimmed := strings.ToLower(strings.TrimSpace(t)); trimmed != "" {
						wantTags = append(wantTags, trimmed)
					}
				}
				if len(wantTags) > 0 {
					for _, n := range visibleNodes {
						tagSet := make(map[string]bool, len(n.Tags)+1)
						for _, t := range n.Tags {
							tagSet[strings.ToLower(strings.TrimSpace(t))] = true
						}
						if n.Country != "" {
							tagSet["region:"+strings.ToLower(n.Country)] = true
						}
						matched := false
						if pg.MatchAllTags {
							matched = true
							for _, wt := range wantTags {
								if !tagSet[wt] {
									matched = false
									break
								}
							}
						} else {
							for _, wt := range wantTags {
								if tagSet[wt] {
									matched = true
									break
								}
							}
						}
						if matched {
							addMember(nameMapper(n.Name))
						}
					}
				}
			case model.PolicyNodeModeRegex:
				if gType == model.PolicyGroupTypeSelect {
					addGroupRefs()
				}
				var incRe, excRe *regexp.Regexp
				if s := strings.TrimSpace(pg.FilterRegex); s != "" {
					incRe, _ = regexp.Compile("(?i)" + s)
				}
				if s := strings.TrimSpace(pg.ExcludeRegex); s != "" {
					excRe, _ = regexp.Compile("(?i)" + s)
				}
				for _, n := range visibleNodes {
					haystack := n.Name
					if n.Country != "" {
						haystack += " " + n.Country
					}
					if excRe != nil && excRe.MatchString(haystack) {
						continue
					}
					if incRe != nil && !incRe.MatchString(haystack) {
						continue
					}
					addMember(nameMapper(n.Name))
				}
			case model.PolicyNodeModeManual:
				idSet := make(map[string]bool, len(pg.NodeIDs))
				for _, id := range pg.NodeIDs {
					idSet[strings.TrimSpace(id)] = true
				}
				for _, n := range visibleNodes {
					if idSet[n.ID] {
						addMember(nameMapper(n.Name))
					}
				}
			case model.PolicyNodeModeChain:
				cidSet := make(map[string]bool, len(pg.ChainIDs))
				for _, cid := range pg.ChainIDs {
					cidSet[strings.TrimSpace(cid)] = true
				}
				for _, cg := range extraGroups {
					if cg.ExposeInPrimary && cidSet[cg.ChainID] {
						addMember(nameMapper(cg.Name))
					}
				}
				for _, n := range visibleNodes {
					if n.ChainID != "" && cidSet[n.ChainID] {
						addMember(nameMapper(n.Name))
					}
				}
			}
		}

		// Fail-closed safety: if a fail-closed group resolves 0 live nodes, pin
		// it to REJECT as a selector so traffic cannot silently escape to DIRECT
		// or general PROXY nodes.
		if len(members) == 0 && pg.IsFailClosed() {
			gType = model.PolicyGroupTypeSelect
			members = []string{"REJECT"}
		}

		// Empty-fallback safety guard: prevent Mihomo from silently degrading to
		// COMPATIBLE (DIRECT) when a filter/tag/chain resolves 0 live nodes.
		if len(members) == 0 {
			fb := strings.TrimSpace(pg.FallbackTarget)
			if fb == "" {
				fb = "PROXY"
			}
			if resolved, ok := resolveSpecialGroupToken(fb, proxyGroup, autoGroup, available); ok && resolved != name {
				addMember(resolved)
			} else {
				addMember(proxyGroup)
			}
		}

		out = append(out, compiledPolicyGroup{
			Name:     name,
			Type:     gType,
			Strategy: pg.Strategy,
			Members:  members,
		})
	}
	return out
}

// collectFailClosedTags gathers high-risk capability tags that must block
// (REJECT) rather than leak to default PROXY nodes when zero nodes match.
func collectFailClosedTags(tpl model.DeliveryTemplate) map[string]bool {
	out := map[string]bool{
		"cap:openai":    true,
		"cap:claude":    true,
		"cap:gemini":    true,
		"cap:grok":      true,
		"cap:anthropic": true,
		"cap:chatgpt":   true,
		"cap:finance":   true,
		"cap:paypal":    true,
		"cap:stripe":    true,
	}
	add := func(tag string) {
		tag = strings.ToLower(strings.TrimSpace(tag))
		if tag == "" {
			return
		}
		out[tag] = true
		if !strings.Contains(tag, ":") {
			out["cap:"+tag] = true
		}
	}
	for _, pg := range tpl.PolicyGroups {
		if !pg.IsFailClosed() {
			continue
		}
		for _, tag := range pg.MatchTags {
			add(tag)
		}
	}
	return out
}

// collectFailClosedEmptyGroups identifies fail-closed policy group names that
// compiled down to a lone REJECT member so matching rules emit REJECT directly.
func collectFailClosedEmptyGroups(compiled []compiledPolicyGroup, tpl model.DeliveryTemplate, nameMapper func(string) string) map[string]bool {
	out := map[string]bool{}
	if len(compiled) == 0 {
		return out
	}
	if nameMapper == nil {
		nameMapper = func(s string) string { return s }
	}
	byName := make(map[string]compiledPolicyGroup, len(compiled))
	for _, cg := range compiled {
		byName[cg.Name] = cg
	}
	for _, pg := range tpl.PolicyGroups {
		if !pg.IsFailClosed() {
			continue
		}
		mapped := strings.TrimSpace(nameMapper(pg.Name))
		if mapped == "" {
			continue
		}
		cg, ok := byName[mapped]
		if !ok {
			continue
		}
		if len(cg.Members) == 1 && cg.Members[0] == "REJECT" {
			out[pg.Name] = true
			out[mapped] = true
		}
	}
	return out
}

// compileRuleTargetGroups synthesizes per-rule policy groups for route rules
// that target explicit node sets (RouteTargetNodes) or tag-based node sets
// (RouteTargetTag). The returned map keys are route rule IDs and values are
// the synthesized group names; callers use these when resolving rule targets
// and fall back to the default proxy group when a rule is absent.
func compileRuleTargetGroups(nodes []namedNode, rules []model.RouteRule, usedNames map[string]bool, failClosedTags map[string]bool) ([]compiledPolicyGroup, map[string]string) {
	if usedNames == nil {
		usedNames = map[string]bool{}
	}
	ruleGroupMap := make(map[string]string)
	tagGroupNames := make(map[string]string)
	groups := make([]compiledPolicyGroup, 0)

	matchesTag := func(tags []string, target string) bool {
		target = strings.TrimSpace(target)
		if target == "" {
			return false
		}
		for _, raw := range tags {
			t := strings.TrimSpace(raw)
			if t == "" {
				continue
			}
			if strings.EqualFold(t, target) {
				return true
			}
			if !strings.Contains(target, ":") {
				if idx := strings.LastIndex(t, ":"); idx >= 0 && strings.EqualFold(strings.TrimSpace(t[idx+1:]), target) {
					return true
				}
			}
		}
		return false
	}

	uniqueName := func(base string) string {
		if base == "" {
			base = "RULE"
		}
		if !usedNames[base] {
			return base
		}
		for i := 2; ; i++ {
			candidate := fmt.Sprintf("%s-%d", base, i)
			if !usedNames[candidate] {
				return candidate
			}
		}
	}

	for _, r := range rules {
		if r.TargetType != model.RouteTargetNodes && r.TargetType != model.RouteTargetTag {
			continue
		}

		var members []string
		switch r.TargetType {
		case model.RouteTargetNodes:
			idSet := make(map[string]bool, len(r.TargetNodeIDs))
			for _, raw := range r.TargetNodeIDs {
				if v := strings.TrimSpace(raw); v != "" {
					idSet[v] = true
				}
			}
			if len(idSet) == 0 {
				continue
			}
			for _, n := range nodes {
				if n.HiddenFromGroups {
					continue
				}
				if idSet[n.ID] {
					members = append(members, n.Name)
				}
			}
		case model.RouteTargetTag:
			targetTag := strings.TrimSpace(r.TargetTag)
			if targetTag == "" {
				continue
			}
			for _, n := range nodes {
				if n.HiddenFromGroups {
					continue
				}
				if matchesTag(n.Tags, targetTag) {
					members = append(members, n.Name)
				}
			}
		}
		if len(members) == 0 {
			if r.TargetType == model.RouteTargetTag && len(failClosedTags) > 0 {
				tag := strings.ToLower(strings.TrimSpace(r.TargetTag))
				if tag != "" && !strings.Contains(tag, ":") {
					tag = "cap:" + tag
				}
				if tag != "" && failClosedTags[tag] {
					ruleGroupMap[r.ID] = "REJECT"
					continue
				}
			}
			// No matching node: fall back to the default proxy group by
			// leaving this rule out of ruleGroupMap.
			continue
		}

		strategy := strings.ToLower(strings.TrimSpace(r.TargetStrategy))
		var lbStrategy string
		var groupType string
		switch strategy {
		case "sticky-sessions", "consistent-hashing", "round-robin":
			if len(members) >= 2 {
				groupType = model.PolicyGroupTypeLoadBalance
				lbStrategy = strategy
			} else {
				groupType = model.PolicyGroupTypeSelect
			}
		case "fallback":
			if len(members) >= 2 {
				groupType = model.PolicyGroupTypeFallback
			} else {
				groupType = model.PolicyGroupTypeSelect
			}
		case "select":
			groupType = model.PolicyGroupTypeSelect
		default: // "url-test" or ""
			if len(members) >= 2 {
				groupType = model.PolicyGroupTypeURLTest
			} else {
				groupType = model.PolicyGroupTypeSelect
			}
		}

		var groupName string
		if r.TargetType == model.RouteTargetTag {
			key := strings.ToLower(strings.TrimSpace(r.TargetTag)) + "|" + strategy
			if existing, ok := tagGroupNames[key]; ok {
				ruleGroupMap[r.ID] = existing
				continue
			}
			groupName = uniqueName("TAG · " + strings.TrimSpace(r.TargetTag))
			tagGroupNames[key] = groupName
		} else {
			base := strings.TrimSpace(r.Name)
			if base == "" {
				base = "Nodes"
			}
			groupName = uniqueName("RULE · " + base)
		}
		usedNames[groupName] = true

		groups = append(groups, compiledPolicyGroup{
			Name:     groupName,
			Type:     groupType,
			Strategy: lbStrategy,
			Members:  members,
		})
		ruleGroupMap[r.ID] = groupName
	}

	return groups, ruleGroupMap
}

func clashActionForRule(r model.RouteRule, proxyGroup string, definedGroups map[string]bool, ruleGroupMap map[string]string, failClosedEmptyGroups map[string]bool) string {
	switch r.TargetType {
	case model.RouteTargetDirect:
		return "DIRECT"
	case model.RouteTargetReject:
		return "REJECT"
	case model.RouteTargetNodes, model.RouteTargetTag:
		if ruleGroupMap[r.ID] == "REJECT" {
			return "REJECT"
		}
		if g := ruleGroupMap[r.ID]; g != "" && definedGroups[g] {
			return g
		}
		return proxyGroup
	case model.RouteTargetGroup:
		g := strings.TrimSpace(r.TargetGroup)
		if g == "" {
			g = strings.TrimSpace(r.TargetName)
		}
		if g != "" && failClosedEmptyGroups[g] {
			return "REJECT"
		}
		if g != "" && (definedGroups[g] || g == "DIRECT" || g == "REJECT") {
			return g
		}
		lower := strings.ToLower(g)
		if strings.Contains(lower, "广告") || strings.Contains(lower, "拦截") || strings.Contains(lower, "reject") || strings.Contains(lower, "adblock") {
			return "REJECT"
		}
		if strings.Contains(lower, "直连") || strings.Contains(lower, "direct") {
			return "DIRECT"
		}
		return proxyGroup
	default:
		return proxyGroup
	}
}

func compileClashRuleLine(r model.RouteRule, proxyGroup string, definedGroups map[string]bool, ruleGroupMap map[string]string, failClosedEmptyGroups map[string]bool) string {
	action := clashActionForRule(r, proxyGroup, definedGroups, ruleGroupMap, failClosedEmptyGroups)
	val := strings.TrimSpace(r.Match.Value)
	switch r.Match.Type {
	case model.RouteMatchDomain:
		return fmt.Sprintf("DOMAIN,%s,%s", val, action)
	case model.RouteMatchDomainSuffix:
		return fmt.Sprintf("DOMAIN-SUFFIX,%s,%s", val, action)
	case model.RouteMatchIPCIDR:
		return fmt.Sprintf("IP-CIDR,%s,%s,no-resolve", val, action)
	case model.RouteMatchPort:
		return fmt.Sprintf("DST-PORT,%s,%s", val, action)
	case model.RouteMatchGeoIP:
		return fmt.Sprintf("GEOIP,%s,%s", strings.ToUpper(val), action)
	case model.RouteMatchGeoSite:
		return fmt.Sprintf("GEOSITE,%s,%s", val, action)
	case model.RouteMatchSourceIP:
		return fmt.Sprintf("SRC-IP-CIDR,%s,%s", val, action)
	default:
		return ""
	}
}

func renderClashWithTemplate(nodes []namedNode, extraGroups []chainProxyGroup, hosts, resolvers map[string]string, tpl model.DeliveryTemplate, rules []model.RouteRule) ([]byte, string, error) {
	proxies := make([]map[string]any, 0, len(nodes))
	names := make([]string, 0, len(nodes))
	for _, n := range nodes {
		proxy, err := protocol.RenderClashProxy(n.Node, n.Name)
		if err != nil {
			return nil, "", fmt.Errorf("share: render clash proxy: %w", err)
		}
		if n.DialerProxy != "" {
			proxy["dialer-proxy"] = n.DialerProxy
		}
		proxies = append(proxies, proxy)
		if !n.HiddenFromGroups {
			names = append(names, n.Name)
		}
	}

	proxyGroup := tpl.ProxyGroupName
	if proxyGroup == "" {
		proxyGroup = "PROXY"
	}
	autoGroup := tpl.AutoGroupName
	if autoGroup == "" {
		autoGroup = "AUTO"
	}

	nodeMembers := names
	if len(nodeMembers) == 0 {
		nodeMembers = []string{"DIRECT"}
	}

	var regionGroups []matchedRegionGroup
	if tpl.EnableRegionGroups && len(names) > 0 {
		regionGroups = buildRegionGroups(names)
	}

	selectorMembers := make([]string, 0, len(nodeMembers)+len(regionGroups)+3)
	groups := make([]map[string]any, 0, 3+len(regionGroups))

	if tpl.EnableAutoGroup && len(names) > 0 {
		selectorMembers = append(selectorMembers, autoGroup)
	}
	if tpl.EnableFallbackGroup && len(names) > 0 {
		selectorMembers = append(selectorMembers, "FALLBACK")
	}
	for _, cg := range extraGroups {
		if cg.ExposeInPrimary {
			selectorMembers = append(selectorMembers, cg.Name)
		}
	}
	for _, rg := range regionGroups {
		selectorMembers = append(selectorMembers, rg.Name)
	}
	selectorMembers = append(selectorMembers, nodeMembers...)

	groups = append(groups, map[string]any{
		"name":    proxyGroup,
		"type":    "select",
		"proxies": selectorMembers,
	})
	for _, cg := range extraGroups {
		if cg.Type == "url-test" {
			groups = append(groups, map[string]any{
				"name":      cg.Name,
				"type":      "url-test",
				"proxies":   cg.Members,
				"url":       tpl.URLTestURL,
				"interval":  tpl.URLTestIntervalSec,
				"tolerance": tpl.URLTestToleranceMs,
			})
		} else {
			groups = append(groups, map[string]any{
				"name":    cg.Name,
				"type":    "select",
				"proxies": cg.Members,
			})
		}
	}
	if tpl.EnableAutoGroup && len(names) > 0 {
		groups = append(groups, map[string]any{
			"name":      autoGroup,
			"type":      "url-test",
			"proxies":   names,
			"url":       tpl.URLTestURL,
			"interval":  tpl.URLTestIntervalSec,
			"tolerance": tpl.URLTestToleranceMs,
		})
	}
	if tpl.EnableFallbackGroup && len(names) > 0 {
		groups = append(groups, map[string]any{
			"name":     "FALLBACK",
			"type":     "fallback",
			"proxies":  names,
			"url":      tpl.URLTestURL,
			"interval": tpl.URLTestIntervalSec,
		})
	}
	for _, rg := range regionGroups {
		groups = append(groups, map[string]any{
			"name":      rg.Name,
			"type":      "url-test",
			"proxies":   rg.Members,
			"url":       tpl.URLTestURL,
			"interval":  tpl.URLTestIntervalSec,
			"tolerance": tpl.URLTestToleranceMs,
		})
	}
	policyGroups := compilePolicyGroups(nodes, extraGroups, regionGroups, tpl, proxyGroup, autoGroup, nil)
	definedGroups := map[string]bool{
		proxyGroup: true,
		autoGroup:  tpl.EnableAutoGroup && len(names) > 0,
		"FALLBACK": tpl.EnableFallbackGroup && len(names) > 0,
	}
	for _, rg := range regionGroups {
		definedGroups[rg.Name] = true
	}
	for _, cg := range extraGroups {
		definedGroups[cg.Name] = true
	}
	for _, pg := range policyGroups {
		definedGroups[pg.Name] = true
		entry := map[string]any{
			"name":    pg.Name,
			"type":    pg.Type,
			"proxies": pg.Members,
		}
		switch pg.Type {
		case model.PolicyGroupTypeURLTest:
			entry["url"] = tpl.URLTestURL
			entry["interval"] = tpl.URLTestIntervalSec
			entry["tolerance"] = tpl.URLTestToleranceMs
		case model.PolicyGroupTypeFallback:
			entry["url"] = tpl.URLTestURL
			entry["interval"] = tpl.URLTestIntervalSec
		case model.PolicyGroupTypeLoadBalance:
			entry["url"] = tpl.URLTestURL
			entry["interval"] = tpl.URLTestIntervalSec
			strategy := pg.Strategy
			if strategy == "" {
				strategy = model.PolicyLBStrategyConsistentHashing
			}
			entry["strategy"] = strategy
		}
		groups = append(groups, entry)
	}

	usedNames := make(map[string]bool, len(definedGroups)+2)
	for name := range definedGroups {
		usedNames[name] = true
	}
	usedNames["DIRECT"] = true
	usedNames["REJECT"] = true
	failClosedTags := collectFailClosedTags(tpl)
	failClosedEmptyGroups := collectFailClosedEmptyGroups(policyGroups, tpl, nil)
	ruleTargetGroups, ruleGroupMap := compileRuleTargetGroups(nodes, rules, usedNames, failClosedTags)
	for _, pg := range ruleTargetGroups {
		definedGroups[pg.Name] = true
		entry := map[string]any{
			"name":    pg.Name,
			"type":    pg.Type,
			"proxies": pg.Members,
		}
		switch pg.Type {
		case model.PolicyGroupTypeURLTest:
			entry["url"] = tpl.URLTestURL
			entry["interval"] = tpl.URLTestIntervalSec
			entry["tolerance"] = tpl.URLTestToleranceMs
		case model.PolicyGroupTypeFallback:
			entry["url"] = tpl.URLTestURL
			entry["interval"] = tpl.URLTestIntervalSec
		case model.PolicyGroupTypeLoadBalance:
			entry["url"] = tpl.URLTestURL
			entry["interval"] = tpl.URLTestIntervalSec
			strategy := pg.Strategy
			if strategy == "" {
				strategy = "consistent-hashing"
			}
			entry["strategy"] = strategy
		}
		groups = append(groups, entry)
	}

	clashRules := make([]string, 0, len(rules)+1)
	for _, r := range rules {
		if line := compileClashRuleLine(r, proxyGroup, definedGroups, ruleGroupMap, failClosedEmptyGroups); line != "" {
			clashRules = append(clashRules, line)
		}
	}
	finalTarget := proxyGroup
	if tpl.DefaultFinalAction == model.DeliveryFinalDirect {
		finalTarget = "DIRECT"
	}
	clashRules = append(clashRules, "MATCH,"+finalTarget)

	dnsBlock := map[string]any{
		"enable":        true,
		"enhanced-mode": tpl.DNSMode,
		"nameserver":    tpl.DNSNameservers,
	}
	if tpl.AntiDNSLeak {
		dnsBlock["respect-rules"] = true
		dnsBlock["default-nameserver"] = []string{"223.5.5.5", "119.29.29.29"}
		dnsBlock["proxy-server-nameserver"] = []string{"https://doh.pub/dns-query", "https://dns.alidns.com/dns-query"}
		dnsBlock["nameserver-policy"] = map[string]any{
			"geosite:cn,private": []string{"https://dns.alidns.com/dns-query", "https://doh.pub/dns-query"},
		}
		dnsBlock["fake-ip-filter"] = []string{
			"*.lan",
			"*.local",
			"localhost.ptlogin2.qq.com",
			"+.stun.*.*",
			"time.*.gov",
			"time.*.apple.com",
			"ntp.*",
		}
		dnsBlock["fallback"] = tpl.DNSNameservers
		dnsBlock["fallback-filter"] = map[string]any{
			"geoip":      true,
			"geoip-code": "CN",
		}
	}
	if len(resolvers) > 0 {
		policyMap, _ := dnsBlock["nameserver-policy"].(map[string]any)
		if policyMap == nil {
			policyMap = make(map[string]any, len(resolvers))
		}
		fakeIPFilter, _ := dnsBlock["fake-ip-filter"].([]string)
		seenFakeIP := make(map[string]struct{}, len(fakeIPFilter))
		for _, item := range fakeIPFilter {
			seenFakeIP[item] = struct{}{}
		}
		rKeys := make([]string, 0, len(resolvers))
		for k := range resolvers {
			rKeys = append(rKeys, k)
		}
		sort.Strings(rKeys)
		for _, host := range rKeys {
			if srv := strings.TrimSpace(resolvers[host]); srv != "" {
				policyMap[host] = []string{srv}
				if _, exists := seenFakeIP[host]; !exists && tpl.DNSMode == "fake-ip" {
					fakeIPFilter = append(fakeIPFilter, host)
					seenFakeIP[host] = struct{}{}
				}
			}
		}
		dnsBlock["nameserver-policy"] = policyMap
		if len(fakeIPFilter) > 0 {
			dnsBlock["fake-ip-filter"] = fakeIPFilter
		}
	}

	doc := map[string]any{
		"mixed-port":                7890,
		"allow-lan":                 false,
		"mode":                      "rule",
		"unified-delay":             true,
		"tcp-concurrent":            true,
		"global-client-fingerprint": "chrome",
		"log-level":                 "warning",
		"sniffer": map[string]any{
			"enable":               true,
			"override-destination": true,
			"sniff": map[string]any{
				"HTTP": map[string]any{"ports": []int{80, 8080, 8880}, "override-destination": true},
				"TLS":  map[string]any{"ports": []int{443, 8443}},
				"QUIC": map[string]any{"ports": []int{443, 8443}},
			},
		},
		"dns":          dnsBlock,
		"proxies":      proxies,
		"proxy-groups": groups,
		"rules":        clashRules,
	}
	if len(hosts) > 0 {
		normalized := make(map[string]string, len(hosts))
		for name, ip := range hosts {
			normalized[name] = ip
		}
		doc["hosts"] = normalized
	}
	content, err := yaml.Marshal(doc)
	if err != nil {
		return nil, "", fmt.Errorf("share: marshal clash yaml: %w", err)
	}
	return content, clashContentType, nil
}

func renderSingBoxWithTemplate(nodes []namedNode, extraGroups []chainProxyGroup, resolvers map[string]string, tpl model.DeliveryTemplate, rules []model.RouteRule) ([]byte, string, error) {
	outbounds := make([]map[string]any, 0, len(nodes)+4)
	tags := make([]string, 0, len(nodes))
	for _, n := range nodes {
		out, err := protocol.RenderSingBoxOutbound(n.Node, n.Name)
		if err != nil {
			return nil, "", fmt.Errorf("share: render sing-box outbound: %w", err)
		}
		if n.DialerProxy != "" {
			out["detour"] = n.DialerProxy
		}
		outbounds = append(outbounds, out)
		if !n.HiddenFromGroups {
			tags = append(tags, n.Name)
		}
	}

	proxyGroup := tpl.ProxyGroupName
	if proxyGroup == "" {
		proxyGroup = "PROXY"
	}
	autoGroup := tpl.AutoGroupName
	if autoGroup == "" {
		autoGroup = "AUTO"
	}

	var regionGroups []matchedRegionGroup
	if tpl.EnableRegionGroups && len(tags) > 0 {
		regionGroups = buildRegionGroups(tags)
	}

	selectorTargets := make([]string, 0, len(tags)+len(regionGroups)+2)
	if tpl.EnableAutoGroup && len(tags) > 0 {
		selectorTargets = append(selectorTargets, autoGroup)
	}
	for _, cg := range extraGroups {
		if cg.ExposeInPrimary {
			selectorTargets = append(selectorTargets, cg.Name)
		}
	}
	for _, rg := range regionGroups {
		selectorTargets = append(selectorTargets, rg.Name)
	}
	if len(tags) > 0 {
		selectorTargets = append(selectorTargets, tags...)
	} else {
		selectorTargets = append(selectorTargets, "direct")
	}

	selector := map[string]any{
		"type":      "selector",
		"tag":       proxyGroup,
		"outbounds": selectorTargets,
		"default":   selectorTargets[0],
	}
	outbounds = append(outbounds, selector)
	for _, cg := range extraGroups {
		if cg.Type == "url-test" {
			outbounds = append(outbounds, map[string]any{
				"type":      "urltest",
				"tag":       cg.Name,
				"outbounds": cg.Members,
				"url":       tpl.URLTestURL,
				"interval":  fmt.Sprintf("%ds", tpl.URLTestIntervalSec),
				"tolerance": tpl.URLTestToleranceMs,
			})
		} else {
			outbounds = append(outbounds, map[string]any{
				"type":      "selector",
				"tag":       cg.Name,
				"outbounds": cg.Members,
				"default":   cg.Members[0],
			})
		}
	}

	if tpl.EnableAutoGroup && len(tags) > 0 {
		outbounds = append(outbounds, map[string]any{
			"type":      "urltest",
			"tag":       autoGroup,
			"outbounds": tags,
			"url":       tpl.URLTestURL,
			"interval":  fmt.Sprintf("%ds", tpl.URLTestIntervalSec),
			"tolerance": tpl.URLTestToleranceMs,
		})
	}
	for _, rg := range regionGroups {
		outbounds = append(outbounds, map[string]any{
			"type":      "urltest",
			"tag":       rg.Name,
			"outbounds": rg.Members,
			"url":       tpl.URLTestURL,
			"interval":  fmt.Sprintf("%ds", tpl.URLTestIntervalSec),
			"tolerance": tpl.URLTestToleranceMs,
		})
	}
	policyGroups := compilePolicyGroups(nodes, extraGroups, regionGroups, tpl, proxyGroup, autoGroup, nil)
	definedSingBoxGroups := map[string]bool{
		proxyGroup: true,
		autoGroup:  tpl.EnableAutoGroup && len(tags) > 0,
	}
	for _, rg := range regionGroups {
		definedSingBoxGroups[rg.Name] = true
	}
	for _, cg := range extraGroups {
		definedSingBoxGroups[cg.Name] = true
	}
	mapSingBoxTarget := func(m string) string {
		switch m {
		case "DIRECT":
			return "direct"
		case "REJECT":
			return "block"
		default:
			return m
		}
	}
	for _, pg := range policyGroups {
		definedSingBoxGroups[pg.Name] = true
		sbMembers := make([]string, 0, len(pg.Members))
		for _, m := range pg.Members {
			sbMembers = append(sbMembers, mapSingBoxTarget(m))
		}
		if pg.Type == model.PolicyGroupTypeSelect {
			outbounds = append(outbounds, map[string]any{
				"type":      "selector",
				"tag":       pg.Name,
				"outbounds": sbMembers,
				"default":   sbMembers[0],
			})
		} else {
			outbounds = append(outbounds, map[string]any{
				"type":      "urltest",
				"tag":       pg.Name,
				"outbounds": sbMembers,
				"url":       tpl.URLTestURL,
				"interval":  fmt.Sprintf("%ds", tpl.URLTestIntervalSec),
				"tolerance": tpl.URLTestToleranceMs,
			})
		}
	}
	outbounds = append(outbounds,
		map[string]any{"type": "direct", "tag": "direct"},
		map[string]any{"type": "block", "tag": "block"},
	)

	usedNames := make(map[string]bool, len(definedSingBoxGroups)+4)
	for name := range definedSingBoxGroups {
		usedNames[name] = true
	}
	usedNames["direct"] = true
	usedNames["block"] = true
	usedNames["DIRECT"] = true
	usedNames["REJECT"] = true
	failClosedTags := collectFailClosedTags(tpl)
	failClosedEmptyGroups := collectFailClosedEmptyGroups(policyGroups, tpl, nil)
	ruleTargetGroups, ruleGroupMap := compileRuleTargetGroups(nodes, rules, usedNames, failClosedTags)
	for _, pg := range ruleTargetGroups {
		definedSingBoxGroups[pg.Name] = true
		sbMembers := make([]string, 0, len(pg.Members))
		for _, m := range pg.Members {
			sbMembers = append(sbMembers, mapSingBoxTarget(m))
		}
		if pg.Type == model.PolicyGroupTypeSelect {
			outbounds = append(outbounds, map[string]any{
				"type":      "selector",
				"tag":       pg.Name,
				"outbounds": sbMembers,
				"default":   sbMembers[0],
			})
		} else {
			outbounds = append(outbounds, map[string]any{
				"type":      "urltest",
				"tag":       pg.Name,
				"outbounds": sbMembers,
				"url":       tpl.URLTestURL,
				"interval":  fmt.Sprintf("%ds", tpl.URLTestIntervalSec),
				"tolerance": tpl.URLTestToleranceMs,
			})
		}
	}

	sbRules := make([]map[string]any, 0, len(rules))
	for _, r := range rules {
		outbound := proxyGroup
		switch r.TargetType {
		case model.RouteTargetDirect:
			outbound = "direct"
		case model.RouteTargetReject:
			outbound = "block"
		case model.RouteTargetNodes, model.RouteTargetTag:
			if ruleGroupMap[r.ID] == "REJECT" {
				outbound = "block"
			} else if g := ruleGroupMap[r.ID]; g != "" && definedSingBoxGroups[g] {
				outbound = g
			}
		case model.RouteTargetGroup:
			g := strings.TrimSpace(r.TargetGroup)
			if g == "" {
				g = strings.TrimSpace(r.TargetName)
			}
			lower := strings.ToLower(g)
			if g == "DIRECT" {
				outbound = "direct"
			} else if g == "REJECT" || (g != "" && failClosedEmptyGroups[g]) {
				outbound = "block"
			} else if g != "" && definedSingBoxGroups[g] {
				outbound = g
			} else if strings.Contains(lower, "广告") || strings.Contains(lower, "拦截") || strings.Contains(lower, "reject") {
				outbound = "block"
			} else if strings.Contains(lower, "直连") || strings.Contains(lower, "direct") {
				outbound = "direct"
			}
		}
		val := strings.TrimSpace(r.Match.Value)
		ruleObj := map[string]any{"outbound": outbound}
		switch r.Match.Type {
		case model.RouteMatchDomain:
			ruleObj["domain"] = []string{val}
		case model.RouteMatchDomainSuffix:
			ruleObj["domain_suffix"] = []string{val}
		case model.RouteMatchIPCIDR:
			ruleObj["ip_cidr"] = []string{val}
		case model.RouteMatchPort:
			if port, err := strconv.Atoi(val); err == nil {
				ruleObj["port"] = []int{port}
			} else {
				continue
			}
		case model.RouteMatchGeoIP:
			ruleObj["geoip"] = []string{strings.ToLower(val)}
		case model.RouteMatchGeoSite:
			ruleObj["geosite"] = []string{strings.ToLower(val)}
		case model.RouteMatchSourceIP:
			ruleObj["source_ip_cidr"] = []string{val}
		default:
			continue
		}
		sbRules = append(sbRules, ruleObj)
	}

	finalOutbound := proxyGroup
	if tpl.DefaultFinalAction == model.DeliveryFinalDirect {
		finalOutbound = "direct"
	}

	dnsServers := make([]map[string]any, 0, len(tpl.DNSNameservers)+1)
	for idx, ns := range tpl.DNSNameservers {
		entry := map[string]any{
			"tag":     fmt.Sprintf("dns-%d", idx+1),
			"address": ns,
		}
		if tpl.AntiDNSLeak {
			entry["detour"] = proxyGroup
			entry["address_resolver"] = "dns-local"
		}
		dnsServers = append(dnsServers, entry)
	}
	dnsObj := map[string]any{"servers": dnsServers}
	if tpl.AntiDNSLeak && len(dnsServers) > 0 {
		dnsServers = append(dnsServers, map[string]any{
			"tag":     "dns-local",
			"address": "223.5.5.5",
			"detour":  "direct",
		})
		dnsObj["servers"] = dnsServers
		dnsObj["final"] = "dns-1"
		dnsObj["strategy"] = "prefer_ipv4"
		dnsObj["independent_cache"] = true
	}
	if len(resolvers) > 0 {
		rKeys := make([]string, 0, len(resolvers))
		for k := range resolvers {
			rKeys = append(rKeys, k)
		}
		sort.Strings(rKeys)
		dnsRules := make([]map[string]any, 0, len(rKeys))
		for idx, host := range rKeys {
			srv := strings.TrimSpace(resolvers[host])
			if srv == "" {
				continue
			}
			tag := fmt.Sprintf("custom-doh-%d", idx+1)
			dnsServers = append(dnsServers, map[string]any{
				"tag":     tag,
				"address": srv,
			})
			domainSuffix := strings.TrimPrefix(strings.TrimPrefix(host, "+."), "*.")
			dnsRules = append(dnsRules, map[string]any{
				"domain_suffix": []string{domainSuffix},
				"server":        tag,
			})
		}
		dnsObj["servers"] = dnsServers
		if len(dnsRules) > 0 {
			dnsObj["rules"] = dnsRules
		}
	}

	routeObj := map[string]any{
		"final": finalOutbound,
	}
	if len(sbRules) > 0 {
		routeObj["rules"] = sbRules
	}

	doc := map[string]any{
		"log":       map[string]any{"level": "warn"},
		"dns":       dnsObj,
		"outbounds": outbounds,
		"route":     routeObj,
	}
	content, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, "", fmt.Errorf("share: marshal sing-box json: %w", err)
	}
	return content, singboxContentType, nil
}

func renderSurgeProxyLine(n namedNode) (string, bool) {
	node := n.Node
	if node == nil {
		return "", false
	}
	name := strings.ReplaceAll(n.Name, "=", "-")
	name = strings.ReplaceAll(name, ",", "-")
	tlsEnabled := node.Security.Type == "tls" || node.Security.Type == "reality"

	parts := []string{}
	switch node.Protocol {
	case "ss":
		parts = append(parts,
			fmt.Sprintf("%s = ss", name),
			node.Server,
			strconv.Itoa(node.Port),
			"encrypt-method="+node.Method,
			"password="+node.Password,
		)
	case "vmess":
		parts = append(parts,
			fmt.Sprintf("%s = vmess", name),
			node.Server,
			strconv.Itoa(node.Port),
			"username="+node.UUID,
			"vmess-aead=true",
		)
		if tlsEnabled {
			parts = append(parts, "tls=true")
		}
		if node.Security.SNI != "" {
			parts = append(parts, "sni="+node.Security.SNI)
		}
		if node.Transport.Type == "ws" {
			parts = append(parts, "ws=true")
			if node.Transport.Path != "" {
				parts = append(parts, "ws-path="+node.Transport.Path)
			}
			if node.Transport.Host != "" {
				parts = append(parts, "ws-headers=Host:"+node.Transport.Host)
			}
		}
	case "trojan":
		parts = append(parts,
			fmt.Sprintf("%s = trojan", name),
			node.Server,
			strconv.Itoa(node.Port),
			"password="+node.Password,
		)
		if node.Security.SNI != "" {
			parts = append(parts, "sni="+node.Security.SNI)
		}
	case "hysteria2":
		parts = append(parts,
			fmt.Sprintf("%s = hysteria2", name),
			node.Server,
			strconv.Itoa(node.Port),
			"password="+node.Password,
		)
		if node.Security.SNI != "" {
			parts = append(parts, "sni="+node.Security.SNI)
		}
	case "tuic":
		parts = append(parts,
			fmt.Sprintf("%s = tuic-v5", name),
			node.Server,
			strconv.Itoa(node.Port),
			"uuid="+node.UUID,
			"password="+node.Password,
		)
		if node.Security.SNI != "" {
			parts = append(parts, "sni="+node.Security.SNI)
		}
	case "socks5":
		proto := "socks5"
		if tlsEnabled {
			proto = "socks5-tls"
		}
		parts = append(parts, fmt.Sprintf("%s = %s", name, proto), node.Server, strconv.Itoa(node.Port))
		if node.Username != "" {
			parts = append(parts, node.Username, node.Password)
		}
	case "http":
		proto := "http"
		if tlsEnabled {
			proto = "https"
		}
		parts = append(parts, fmt.Sprintf("%s = %s", name, proto), node.Server, strconv.Itoa(node.Port))
		if node.Username != "" {
			parts = append(parts, node.Username, node.Password)
		}
	default:
		// Protocols unsupported by Surge (e.g., vless/anytls) are emitted as comments so
		// operators can immediately see why they were skipped.
		return fmt.Sprintf("# skipped (%s unsupported by Surge): %s (%s:%d)", node.Protocol, name, node.Server, node.Port), false
	}
	if node.Security.Insecure {
		parts = append(parts, "skip-cert-verify=true")
	}
	if n.DialerProxy != "" {
		cleanDialer := strings.ReplaceAll(strings.ReplaceAll(n.DialerProxy, "=", "-"), ",", "-")
		parts = append(parts, "underlying-proxy="+cleanDialer)
	}
	return strings.Join(parts, ", "), true
}

func compileSurgeRuleLine(r model.RouteRule, proxyGroup string, definedGroups map[string]bool, ruleGroupMap map[string]string, failClosedEmptyGroups map[string]bool) string {
	action := clashActionForRule(r, proxyGroup, definedGroups, ruleGroupMap, failClosedEmptyGroups)
	val := strings.TrimSpace(r.Match.Value)
	switch r.Match.Type {
	case model.RouteMatchDomain:
		return fmt.Sprintf("DOMAIN,%s,%s", val, action)
	case model.RouteMatchDomainSuffix:
		return fmt.Sprintf("DOMAIN-SUFFIX,%s,%s", val, action)
	case model.RouteMatchIPCIDR:
		return fmt.Sprintf("IP-CIDR,%s,%s,no-resolve", val, action)
	case model.RouteMatchPort:
		return fmt.Sprintf("DEST-PORT,%s,%s", val, action)
	case model.RouteMatchGeoIP:
		return fmt.Sprintf("GEOIP,%s,%s", strings.ToUpper(val), action)
	case model.RouteMatchSourceIP:
		return fmt.Sprintf("SRC-IP,%s,%s", val, action)
	case model.RouteMatchGeoSite:
		return fmt.Sprintf("# geosite:%s -> %s (configure Surge RULE-SET if needed)", val, action)
	default:
		return ""
	}
}

func renderSurgeWithTemplate(nodes []namedNode, extraGroups []chainProxyGroup, hosts, resolvers map[string]string, tpl model.DeliveryTemplate, rules []model.RouteRule) ([]byte, string, error) {
	proxyGroup := tpl.ProxyGroupName
	if proxyGroup == "" {
		proxyGroup = "PROXY"
	}
	autoGroup := tpl.AutoGroupName
	if autoGroup == "" {
		autoGroup = "AUTO"
	}

	var b strings.Builder
	b.WriteString("# HaoMesh Global Delivery Template · Surge\n")
	b.WriteString("[General]\n")
	b.WriteString("loglevel = notify\n")
	b.WriteString("skip-proxy = 127.0.0.1, 192.168.0.0/16, 10.0.0.0/8, 172.16.0.0/12, localhost, *.local\n")
	if tpl.AntiDNSLeak {
		b.WriteString("dns-server = system, 223.5.5.5, 119.29.29.29\n")
		if len(tpl.DNSNameservers) > 0 {
			b.WriteString("encrypted-dns-server = " + strings.Join(tpl.DNSNameservers, ", ") + "\n")
		}
		b.WriteString("hijack-dns = 8.8.8.8:53, 8.8.4.4:53\n")
		b.WriteString("always-real-ip = *.msftconnecttest.com, *.msftncsi.com, *.stun.playstation.net, *.xboxlive.com\n")
	} else if len(tpl.DNSNameservers) > 0 {
		b.WriteString("dns-server = " + strings.Join(tpl.DNSNameservers, ", ") + "\n")
	}
	b.WriteString("internet-test-url = " + tpl.URLTestURL + "\n")
	b.WriteString("proxy-test-url = " + tpl.URLTestURL + "\n\n")

	b.WriteString("[Proxy]\n")
	b.WriteString("DIRECT = direct\n")
	b.WriteString("REJECT = reject\n")
	includedNames := make([]string, 0, len(nodes))
	for _, n := range nodes {
		line, included := renderSurgeProxyLine(n)
		if line != "" {
			b.WriteString(line + "\n")
		}
		if included && !n.HiddenFromGroups {
			clean := strings.ReplaceAll(strings.ReplaceAll(n.Name, "=", "-"), ",", "-")
			includedNames = append(includedNames, clean)
		}
	}
	var regionGroups []matchedRegionGroup
	if tpl.EnableRegionGroups && len(includedNames) > 0 {
		regionGroups = buildRegionGroups(includedNames)
	}
	b.WriteString("\n[Proxy Group]\n")
	selectorMembers := make([]string, 0, len(includedNames)+len(regionGroups)+2)
	if tpl.EnableAutoGroup && len(includedNames) > 0 {
		selectorMembers = append(selectorMembers, autoGroup)
	}
	if tpl.EnableFallbackGroup && len(includedNames) > 0 {
		selectorMembers = append(selectorMembers, "FALLBACK")
	}
	cleanSurgeName := func(raw string) string {
		return strings.ReplaceAll(strings.ReplaceAll(raw, "=", "-"), ",", "-")
	}
	for _, cg := range extraGroups {
		if cg.ExposeInPrimary {
			selectorMembers = append(selectorMembers, cleanSurgeName(cg.Name))
		}
	}
	for _, rg := range regionGroups {
		selectorMembers = append(selectorMembers, rg.Name)
	}
	if len(includedNames) > 0 {
		selectorMembers = append(selectorMembers, includedNames...)
	} else {
		selectorMembers = append(selectorMembers, "DIRECT")
	}
	b.WriteString(fmt.Sprintf("%s = select, %s\n", proxyGroup, strings.Join(selectorMembers, ", ")))
	for _, cg := range extraGroups {
		cleanMembers := make([]string, 0, len(cg.Members))
		for _, m := range cg.Members {
			cleanMembers = append(cleanMembers, cleanSurgeName(m))
		}
		if cg.Type == "url-test" {
			b.WriteString(fmt.Sprintf("%s = url-test, %s, url=%s, interval=%d, tolerance=%d\n",
				cleanSurgeName(cg.Name), strings.Join(cleanMembers, ", "), tpl.URLTestURL, tpl.URLTestIntervalSec, tpl.URLTestToleranceMs))
		} else {
			b.WriteString(fmt.Sprintf("%s = select, %s\n",
				cleanSurgeName(cg.Name), strings.Join(cleanMembers, ", ")))
		}
	}
	if tpl.EnableAutoGroup && len(includedNames) > 0 {
		b.WriteString(fmt.Sprintf("%s = url-test, %s, url=%s, interval=%d, tolerance=%d\n",
			autoGroup, strings.Join(includedNames, ", "), tpl.URLTestURL, tpl.URLTestIntervalSec, tpl.URLTestToleranceMs))
	}
	if tpl.EnableFallbackGroup && len(includedNames) > 0 {
		b.WriteString(fmt.Sprintf("FALLBACK = fallback, %s, url=%s, interval=%d\n",
			strings.Join(includedNames, ", "), tpl.URLTestURL, tpl.URLTestIntervalSec))
	}
	for _, rg := range regionGroups {
		b.WriteString(fmt.Sprintf("%s = url-test, %s, url=%s, interval=%d, tolerance=%d\n",
			rg.Name, strings.Join(rg.Members, ", "), tpl.URLTestURL, tpl.URLTestIntervalSec, tpl.URLTestToleranceMs))
	}
	surgeIncludedNodes := make([]namedNode, 0, len(nodes))
	includedSet := make(map[string]bool, len(includedNames))
	for _, name := range includedNames {
		includedSet[name] = true
	}
	for _, n := range nodes {
		if !n.HiddenFromGroups && includedSet[cleanSurgeName(n.Name)] {
			surgeIncludedNodes = append(surgeIncludedNodes, n)
		}
	}
	policyGroups := compilePolicyGroups(surgeIncludedNodes, extraGroups, regionGroups, tpl, proxyGroup, autoGroup, cleanSurgeName)
	definedSurgeGroups := map[string]bool{
		proxyGroup: true,
		autoGroup:  tpl.EnableAutoGroup && len(includedNames) > 0,
		"FALLBACK": tpl.EnableFallbackGroup && len(includedNames) > 0,
	}
	for _, rg := range regionGroups {
		definedSurgeGroups[rg.Name] = true
	}
	for _, cg := range extraGroups {
		definedSurgeGroups[cleanSurgeName(cg.Name)] = true
	}
	for _, pg := range policyGroups {
		definedSurgeGroups[pg.Name] = true
		switch pg.Type {
		case model.PolicyGroupTypeURLTest:
			b.WriteString(fmt.Sprintf("%s = url-test, %s, url=%s, interval=%d, tolerance=%d\n",
				pg.Name, strings.Join(pg.Members, ", "), tpl.URLTestURL, tpl.URLTestIntervalSec, tpl.URLTestToleranceMs))
		case model.PolicyGroupTypeFallback:
			b.WriteString(fmt.Sprintf("%s = fallback, %s, url=%s, interval=%d\n",
				pg.Name, strings.Join(pg.Members, ", "), tpl.URLTestURL, tpl.URLTestIntervalSec))
		case model.PolicyGroupTypeLoadBalance:
			suffix := ""
			if pg.Strategy == model.PolicyLBStrategyStickySessions || pg.Strategy == model.PolicyLBStrategyConsistentHashing || pg.Strategy == "" {
				suffix = ", persistent=true"
			}
			b.WriteString(fmt.Sprintf("%s = load-balance, %s, url=%s, interval=%d%s\n",
				pg.Name, strings.Join(pg.Members, ", "), tpl.URLTestURL, tpl.URLTestIntervalSec, suffix))
		default:
			b.WriteString(fmt.Sprintf("%s = select, %s\n",
				pg.Name, strings.Join(pg.Members, ", ")))
		}
	}

	surgeRuleNodes := make([]namedNode, 0, len(surgeIncludedNodes))
	for _, n := range surgeIncludedNodes {
		cn := n
		cn.Name = cleanSurgeName(n.Name)
		surgeRuleNodes = append(surgeRuleNodes, cn)
	}
	usedNames := make(map[string]bool, len(definedSurgeGroups)+2)
	for name := range definedSurgeGroups {
		usedNames[name] = true
	}
	usedNames["DIRECT"] = true
	usedNames["REJECT"] = true
	failClosedTags := collectFailClosedTags(tpl)
	failClosedEmptyGroups := collectFailClosedEmptyGroups(policyGroups, tpl, cleanSurgeName)
	ruleTargetGroups, ruleGroupMap := compileRuleTargetGroups(surgeRuleNodes, rules, usedNames, failClosedTags)
	for rID, groupName := range ruleGroupMap {
		ruleGroupMap[rID] = cleanSurgeName(groupName)
	}
	for _, pg := range ruleTargetGroups {
		cleanName := cleanSurgeName(pg.Name)
		definedSurgeGroups[cleanName] = true
		switch pg.Type {
		case model.PolicyGroupTypeURLTest:
			b.WriteString(fmt.Sprintf("%s = url-test, %s, url=%s, interval=%d, tolerance=%d\n",
				cleanName, strings.Join(pg.Members, ", "), tpl.URLTestURL, tpl.URLTestIntervalSec, tpl.URLTestToleranceMs))
		case model.PolicyGroupTypeFallback:
			b.WriteString(fmt.Sprintf("%s = fallback, %s, url=%s, interval=%d\n",
				cleanName, strings.Join(pg.Members, ", "), tpl.URLTestURL, tpl.URLTestIntervalSec))
		case model.PolicyGroupTypeLoadBalance:
			persistent := ""
			if pg.Strategy == "" || pg.Strategy == "sticky-sessions" || pg.Strategy == "consistent-hashing" {
				persistent = ", persistent=true"
			}
			b.WriteString(fmt.Sprintf("%s = load-balance, %s, url=%s, interval=%d%s\n",
				cleanName, strings.Join(pg.Members, ", "), tpl.URLTestURL, tpl.URLTestIntervalSec, persistent))
		default:
			b.WriteString(fmt.Sprintf("%s = select, %s\n",
				cleanName, strings.Join(pg.Members, ", ")))
		}
	}

	if len(hosts) > 0 || len(resolvers) > 0 {
		b.WriteString("\n[Host]\n")
		hostKeys := make([]string, 0, len(hosts))
		for k := range hosts {
			hostKeys = append(hostKeys, k)
		}
		sort.Strings(hostKeys)
		for _, k := range hostKeys {
			b.WriteString(fmt.Sprintf("%s = %s\n", k, hosts[k]))
		}
		rKeys := make([]string, 0, len(resolvers))
		for k := range resolvers {
			if _, hasStatic := hosts[k]; !hasStatic {
				rKeys = append(rKeys, k)
			}
		}
		sort.Strings(rKeys)
		for _, k := range rKeys {
			if strings.HasPrefix(k, "+.") {
				domain := strings.TrimPrefix(k, "+.")
				b.WriteString(fmt.Sprintf("%s = server:%s\n", domain, resolvers[k]))
				b.WriteString(fmt.Sprintf("*.%s = server:%s\n", domain, resolvers[k]))
				continue
			}
			b.WriteString(fmt.Sprintf("%s = server:%s\n", k, resolvers[k]))
		}
	}

	b.WriteString("\n[Rule]\n")
	for _, r := range rules {
		if line := compileSurgeRuleLine(r, proxyGroup, definedSurgeGroups, ruleGroupMap, failClosedEmptyGroups); line != "" {
			b.WriteString(line + "\n")
		}
	}
	finalTarget := proxyGroup
	if tpl.DefaultFinalAction == model.DeliveryFinalDirect {
		finalTarget = "DIRECT"
	}
	b.WriteString("FINAL," + finalTarget + ",dns-failed\n")

	return []byte(b.String()), surgeContentType, nil
}
