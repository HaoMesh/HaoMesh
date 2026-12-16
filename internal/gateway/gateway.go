package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"nodehub/internal/domain"
	"nodehub/internal/protocol"
)

// GroupSpec is one pool group in a multi-pool gateway config. The listener
// authenticates as the target pool; other groups exist so route rules can
// select them.
type GroupSpec struct {
	Name          string
	Nodes         []*domain.Node
	Strategy      Strategy
	LBStrategy    string
	Tolerance     int
	MinTrustClass string
}

// ChainGroupSpec is one resolved chain (entry -> exit) rendered as a select
// group whose sole member is the exit proxy. Nodes must include decrypted
// credentials; the renderer links each hop to the previous one via
// dialer-proxy.
type ChainGroupSpec struct {
	ID            string
	Name          string
	Nodes         []*domain.Node
	MinTrustClass string
}

// RouteSpec is one compiled route rule. TargetType is pool/direct/reject;
// TargetGroup is the group name for a pool target and empty otherwise.
type RouteSpec struct {
	MatchType     string
	Value         string
	TargetType    string
	TargetGroup   string
	MinTrustClass string
}

// GatewaySpec renders a multi-pool authenticated gateway. It is the P5-3
// route-aware counterpart to RenderMihomo's single-pool document.
type GatewaySpec struct {
	DefaultGroup string
	ListenAddr   string
	ListenPort   int
	Username     string
	Password     string
	Groups       []GroupSpec
	Chains       []ChainGroupSpec
	Routes       []RouteSpec
	Hosts        map[string]string
}

// RenderGateway renders one authenticated Mihomo gateway with one group per
// pool and route rules targeting those groups. The target pool remains the
// default MATCH destination. The function is pure and never logs credentials.
func RenderGateway(spec GatewaySpec) ([]byte, error) {
	if err := validateGatewaySpec(spec); err != nil {
		return nil, err
	}
	hosts, err := prepareHosts(spec.Hosts)
	if err != nil {
		return nil, err
	}

	groupOrder := make([]string, 0, len(spec.Groups))
	groupMembers := make(map[string][]string, len(spec.Groups))
	groupMinTrust := make(map[string]string, len(spec.Groups))
	proxies := make(map[string]map[string]any)
	groupIndex := make(map[string]GroupSpec, len(spec.Groups))
	for _, group := range spec.Groups {
		if _, exists := groupIndex[group.Name]; exists {
			return nil, fmt.Errorf("gateway: duplicate group name %q", group.Name)
		}
		groupIndex[group.Name] = group
		groupOrder = append(groupOrder, group.Name)
		groupMinTrust[group.Name] = group.MinTrustClass
		prepared, err := prepareNodes(group.Nodes)
		if err != nil {
			return nil, fmt.Errorf("gateway: group %q: %w", group.Name, err)
		}
		for _, node := range prepared {
			if existing, exists := proxies[node.name]; exists {
				existingJSON, _ := json.Marshal(existing)
				nextJSON, _ := json.Marshal(node.proxy)
				if string(existingJSON) != string(nextJSON) {
					return nil, fmt.Errorf("gateway: proxy name %q maps to different nodes across groups", node.name)
				}
				groupMembers[group.Name] = append(groupMembers[group.Name], node.name)
				continue
			}
			proxies[node.name] = node.proxy
			groupMembers[group.Name] = append(groupMembers[group.Name], node.name)
		}
		if len(groupMembers[group.Name]) == 0 {
			return nil, fmt.Errorf("gateway: group %q has no renderable nodes", group.Name)
		}
	}
	for _, chain := range spec.Chains {
		if _, exists := groupIndex[chain.Name]; exists {
			return nil, fmt.Errorf("gateway: duplicate group name %q", chain.Name)
		}
		if len(chain.Nodes) < chainMinHops || len(chain.Nodes) > chainMaxHops {
			return nil, fmt.Errorf("gateway: chain %q must have between %d and %d hops", chain.Name, chainMinHops, chainMaxHops)
		}
		prefix, err := chainNamePrefix(chain.ID)
		if err != nil {
			return nil, err
		}
		names := make([]string, len(chain.Nodes))
		for i, node := range chain.Nodes {
			if node == nil {
				return nil, fmt.Errorf("gateway: chain %q hop %d is nil", chain.Name, i+1)
			}
			name := fmt.Sprintf("%s-hop-%d", prefix, i+1)
			proxy, err := protocol.RenderClashProxy(node, name)
			if err != nil {
				return nil, fmt.Errorf("gateway: chain %q hop %d: %w", chain.Name, i+1, err)
			}
			hardenProxy(proxy, node, name)
			if i > 0 {
				proxy["dialer-proxy"] = names[i-1]
			}
			if existing, ok := proxies[name]; ok {
				existingJSON, _ := json.Marshal(existing)
				nextJSON, _ := json.Marshal(proxy)
				if string(existingJSON) != string(nextJSON) {
					return nil, fmt.Errorf("gateway: proxy name %q maps to different nodes", name)
				}
			}
			proxies[name] = proxy
			names[i] = name
		}
		groupIndex[chain.Name] = GroupSpec{
			Name: chain.Name, Strategy: StrategySelect, MinTrustClass: chain.MinTrustClass,
		}
		groupOrder = append(groupOrder, chain.Name)
		groupMinTrust[chain.Name] = chain.MinTrustClass
		groupMembers[chain.Name] = []string{names[len(names)-1]}
	}
	if _, ok := groupIndex[spec.DefaultGroup]; !ok {
		return nil, fmt.Errorf("gateway: default group %q is not defined", spec.DefaultGroup)
	}
	for _, name := range groupOrder {
		if _, clash := proxies[name]; clash {
			return nil, fmt.Errorf("gateway: group name %q collides with a proxy name", name)
		}
	}
	proxyNames := make([]string, 0, len(proxies))
	for name := range proxies {
		proxyNames = append(proxyNames, name)
	}
	sort.Strings(proxyNames)
	proxyList := make([]map[string]any, 0, len(proxyNames))
	for _, name := range proxyNames {
		proxyList = append(proxyList, proxies[name])
	}

	groupDocs := make([]mihomoProxyGroup, 0, len(groupOrder))
	for _, name := range groupOrder {
		group := groupIndex[name]
		doc := mihomoProxyGroup{
			Name:    group.Name,
			Type:    string(group.Strategy),
			Proxies: groupMembers[group.Name],
		}
		switch group.Strategy {
		case StrategyURLTest, StrategyFallback, StrategyLoadBalance:
			doc.URL = DefaultHealthCheckURL
			doc.Interval = DefaultHealthCheckIntervalSeconds
		}
		switch group.Strategy {
		case StrategyURLTest:
			if group.Tolerance > 0 {
				doc.Tolerance = group.Tolerance
			}
		case StrategyLoadBalance:
			if group.LBStrategy != "" {
				doc.Strategy = group.LBStrategy
			}
		}
		groupDocs = append(groupDocs, doc)
	}

	rules, err := compileRouteSpecs(spec.Routes, spec.DefaultGroup, groupMinTrust)
	if err != nil {
		return nil, err
	}
	if err := validateRules(rules); err != nil {
		return nil, err
	}
	rules = append(rules, "MATCH,"+spec.DefaultGroup)

	doc := mihomoConfig{
		MixedPort:      spec.ListenPort,
		BindAddress:    spec.ListenAddr,
		AllowLan:       false,
		Mode:           "rule",
		LogLevel:       "warning",
		Authentication: []string{spec.Username + ":" + spec.Password},
		Hosts:          hosts,
		Proxies:        proxyList,
		ProxyGroups:    groupDocs,
		Rules:          rules,
	}
	data, err := yaml.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("gateway: marshal gateway config: %w", err)
	}
	return data, nil
}

func validateGatewaySpec(spec GatewaySpec) error {
	if err := validatePoolName(spec.DefaultGroup); err != nil {
		return err
	}
	if err := validateListen(spec.ListenAddr, spec.ListenPort); err != nil {
		return err
	}
	if err := validateCredential("username", spec.Username); err != nil {
		return err
	}
	if err := validateCredential("password", spec.Password); err != nil {
		return err
	}
	if len(spec.Groups)+len(spec.Chains) == 0 {
		return errors.New("gateway: at least one group or chain is required")
	}
	for _, group := range spec.Groups {
		if err := validatePoolName(group.Name); err != nil {
			return fmt.Errorf("gateway: group %q: %w", group.Name, err)
		}
		switch group.Strategy {
		case StrategySelect, StrategyURLTest, StrategyFallback, StrategyLoadBalance:
		default:
			return fmt.Errorf("gateway: group %q has invalid strategy %q", group.Name, group.Strategy)
		}
		if group.LBStrategy != "" && !validLBStrategy(group.LBStrategy) {
			return fmt.Errorf("gateway: group %q has invalid load-balance strategy %q", group.Name, group.LBStrategy)
		}
		if !validTrustClass(group.MinTrustClass) {
			return fmt.Errorf("gateway: group %q has invalid min trust class %q", group.Name, group.MinTrustClass)
		}
	}
	chainNames := make(map[string]struct{}, len(spec.Chains))
	for _, chain := range spec.Chains {
		if err := validatePoolName(chain.Name); err != nil {
			return fmt.Errorf("gateway: chain group %q: %w", chain.Name, err)
		}
		if _, exists := chainNames[chain.Name]; exists {
			return fmt.Errorf("gateway: duplicate chain group name %q", chain.Name)
		}
		chainNames[chain.Name] = struct{}{}
		if !validTrustClass(chain.MinTrustClass) {
			return fmt.Errorf("gateway: chain group %q has invalid min trust class %q", chain.Name, chain.MinTrustClass)
		}
	}
	return nil
}

func compileRouteSpecs(routes []RouteSpec, defaultGroup string, groupTrust map[string]string) ([]string, error) {
	out := make([]string, 0, len(routes))
	for i, route := range routes {
		target, err := routeTarget(route, defaultGroup, groupTrust)
		if err != nil {
			return nil, fmt.Errorf("gateway: route %d: %w", i, err)
		}
		ruleType, err := routeRuleType(route.MatchType)
		if err != nil {
			return nil, fmt.Errorf("gateway: route %d: %w", i, err)
		}
		value := strings.TrimSpace(route.Value)
		if value == "" {
			return nil, fmt.Errorf("gateway: route %d has an empty value", i)
		}
		rule := ruleType + "," + value + "," + target
		if ruleType == "IP-CIDR" {
			rule += ",no-resolve"
		}
		out = append(out, rule)
	}
	return out, nil
}

func routeRuleType(matchType string) (string, error) {
	switch matchType {
	case "domain":
		return "DOMAIN", nil
	case "domain_suffix":
		return "DOMAIN-SUFFIX", nil
	case "ip_cidr":
		return "IP-CIDR", nil
	case "port":
		return "DST-PORT", nil
	case "geoip":
		return "GEOIP", nil
	case "geosite":
		return "GEOSITE", nil
	case "source":
		return "SRC-IP-CIDR", nil
	default:
		return "", fmt.Errorf("unknown match type %q", matchType)
	}
}

func routeTarget(route RouteSpec, defaultGroup string, groupTrust map[string]string) (string, error) {
	switch route.TargetType {
	case "direct":
		if route.TargetGroup != "" {
			return "", errors.New("direct target must not have a group")
		}
		return "DIRECT", nil
	case "reject":
		if route.TargetGroup != "" {
			return "", errors.New("reject target must not have a group")
		}
		return "REJECT", nil
	case "proxy", "group", "tag", "nodes":
		if route.TargetGroup == "DIRECT" {
			return "DIRECT", nil
		}
		if route.TargetGroup == "REJECT" {
			return "REJECT", nil
		}
		if route.TargetGroup != "" {
			if _, defined := groupTrust[route.TargetGroup]; defined {
				return route.TargetGroup, nil
			}
			if route.TargetType == "proxy" {
				return route.TargetGroup, nil
			}
		}
		if defaultGroup != "" {
			return defaultGroup, nil
		}
		return "PROXY", nil
	case "pool", "chain":
		if route.TargetGroup == "" {
			return "", errors.New("pool/chain target requires a group")
		}
		trust, ok := groupTrust[route.TargetGroup]
		if !ok {
			return "", fmt.Errorf("target group %q is not defined", route.TargetGroup)
		}
		groupRank, ok := trustRank(trust)
		if !ok {
			return "", fmt.Errorf("target group %q has invalid trust %q", route.TargetGroup, trust)
		}
		ruleRank, ok := trustRank(route.MinTrustClass)
		if !ok {
			return "", fmt.Errorf("route has invalid min trust class %q", route.MinTrustClass)
		}
		if groupRank > ruleRank {
			return "", fmt.Errorf("target group %q trust %s is weaker than route requirement %s", route.TargetGroup, trust, route.MinTrustClass)
		}
		return route.TargetGroup, nil
	default:
		return "", fmt.Errorf("unknown target type %q", route.TargetType)
	}
}

func trustRank(class string) (int, bool) {
	switch class {
	case "T0":
		return 0, true
	case "T1":
		return 1, true
	case "T2":
		return 2, true
	case "T3":
		return 3, true
	case "T4":
		return 4, true
	default:
		return 0, false
	}
}
