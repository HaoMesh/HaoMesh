package share

import (
	"fmt"
	"strings"

	"haomesh/internal/model"

	"gopkg.in/yaml.v3"
)

// renderEgern produces a native Egern Profile YAML (proxies, policy_groups,
// rules). Protocols without a verified Egern field mapping are skipped.
func renderEgern(nodes []namedNode) ([]byte, string, error) {
	return renderEgernWithTemplate(nodes, nil, model.DefaultDeliveryTemplate(""), nil)
}

func renderEgernWithTemplate(nodes []namedNode, extraGroups []chainProxyGroup, tpl model.DeliveryTemplate, rules []model.RouteRule) ([]byte, string, error) {
	proxyGroup := tpl.ProxyGroupName
	if proxyGroup == "" {
		proxyGroup = "PROXY"
	}
	autoGroup := tpl.AutoGroupName
	if autoGroup == "" {
		autoGroup = "AUTO"
	}
	proxies := make([]map[string]any, 0, len(nodes))
	members := make([]string, 0, len(nodes))
	for _, n := range nodes {
		proxy, ok := egernProxy(n)
		if !ok {
			continue
		}
		proxies = append(proxies, proxy)
		if !n.HiddenFromGroups {
			members = append(members, cleanEgernName(n.Name))
		}
	}
	groups := make([]map[string]any, 0, 2+len(extraGroups))
	selectorPolicies := make([]string, 0, len(members)+1)
	if tpl.EnableAutoGroup && len(members) > 0 {
		selectorPolicies = append(selectorPolicies, autoGroup)
	}
	selectorPolicies = append(selectorPolicies, members...)
	if len(selectorPolicies) == 0 {
		selectorPolicies = []string{"DIRECT"}
	}
	groups = append(groups, map[string]any{
		"name": proxyGroup, "type": "select", "policies": selectorPolicies,
	})
	if tpl.EnableAutoGroup && len(members) > 0 {
		groups = append(groups, map[string]any{
			"name": autoGroup, "type": "auto_test", "policies": members,
			"interval": tpl.URLTestIntervalSec, "tolerance": tpl.URLTestToleranceMs,
		})
	}
	for _, group := range extraGroups {
		if !group.ExposeInPrimary {
			continue
		}
		policies := make([]string, 0, len(group.Members))
		for _, member := range group.Members {
			policies = append(policies, cleanEgernName(member))
		}
		if len(policies) == 0 {
			policies = []string{"DIRECT"}
		}
		groups = append(groups, map[string]any{"name": cleanEgernName(group.Name), "type": "select", "policies": policies})
	}
	ruleList := make([]map[string]any, 0, len(rules)+1)
	for _, rule := range rules {
		if entry := egernRule(rule, proxyGroup, members); entry != nil {
			ruleList = append(ruleList, entry)
		}
	}
	ruleList = append(ruleList, map[string]any{"default": map[string]any{"policy": proxyGroup}})
	doc := map[string]any{
		"proxies":       proxies,
		"policy_groups": groups,
		"rules":         ruleList,
	}
	content, err := yaml.Marshal(doc)
	if err != nil {
		return nil, "", fmt.Errorf("egern yaml: %w", err)
	}
	return content, "application/yaml", nil
}

func cleanEgernName(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, ",", "-"), "\n", " ")
}

func egernProxy(n namedNode) (map[string]any, bool) {
	node := n.Node
	if node == nil {
		return nil, false
	}
	proxy := map[string]any{
		"name": cleanEgernName(n.Name), "server": node.Server, "port": node.Port,
	}
	switch node.Protocol {
	case "ss":
		proxy["type"] = "ss"
		proxy["method"] = node.Method
		proxy["password"] = node.Password
	case "trojan":
		proxy["type"] = "trojan"
		proxy["password"] = node.Password
		if node.Security.SNI != "" {
			proxy["sni"] = node.Security.SNI
		}
		if node.Security.Insecure {
			proxy["skip_tls_verify"] = true
		}
	case "vless":
		proxy["type"] = "vless"
		proxy["user_id"] = node.UUID
		if node.Security.SNI != "" {
			proxy["sni"] = node.Security.SNI
		}
		if node.Flow != "" {
			proxy["flow"] = node.Flow
		}
		if node.Security.Insecure {
			proxy["skip_tls_verify"] = true
		}
	case "vmess":
		proxy["type"] = "vmess"
		proxy["user_id"] = node.UUID
		if node.Security.SNI != "" {
			proxy["sni"] = node.Security.SNI
		}
		if node.Security.Insecure {
			proxy["skip_tls_verify"] = true
		}
	case "anytls":
		proxy["type"] = "anytls"
		proxy["password"] = node.Password
		if node.Security.SNI != "" {
			proxy["sni"] = node.Security.SNI
		}
		if node.Security.Insecure {
			proxy["skip_tls_verify"] = true
		}
	case "hysteria2":
		proxy["type"] = "hysteria2"
		proxy["password"] = node.Password
		if node.Security.SNI != "" {
			proxy["sni"] = node.Security.SNI
		}
		if node.Security.Insecure {
			proxy["skip_tls_verify"] = true
		}
	default:
		return nil, false
	}
	return proxy, true
}

func egernRule(rule model.RouteRule, proxyGroup string, members []string) map[string]any {
	if rule.Enabled == false {
		return nil
	}
	action := proxyGroup
	switch rule.TargetType {
	case model.RouteTargetDirect:
		action = "DIRECT"
	case model.RouteTargetReject:
		action = "REJECT"
	case model.RouteTargetGroup:
		target := strings.TrimSpace(rule.TargetGroup)
		if target == "" {
			target = strings.TrimSpace(rule.TargetName)
		}
		if target != "" {
			action = cleanEgernName(target)
			if action != "DIRECT" && action != "REJECT" && action != proxyGroup {
				found := false
				for _, member := range members {
					if member == action {
						found = true
						break
					}
				}
				if !found {
					action = proxyGroup
				}
			}
		}
	default:
		return nil
	}
	value := strings.TrimSpace(rule.Match.Value)
	entry := map[string]any{}
	switch rule.Match.Type {
	case model.RouteMatchDomain:
		entry["domain"] = map[string]any{"match": value, "policy": action}
	case model.RouteMatchDomainSuffix:
		entry["domain_suffix"] = map[string]any{"match": value, "policy": action}
	case model.RouteMatchIPCIDR:
		entry["ip_cidr"] = map[string]any{"match": value, "policy": action}
	case model.RouteMatchGeoIP:
		entry["geoip"] = map[string]any{"match": strings.ToUpper(value), "policy": action}
	default:
		return nil
	}
	return entry
}
