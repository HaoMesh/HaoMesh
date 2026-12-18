package share

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"haomesh/internal/model"
)

// renderLoon renders the subscription as a native Loon configuration. Node
// lines follow Loon's [Proxy] syntax; groups and rules use Loon's
// select/url-test and rule grammar. Unsupported protocols are skipped rather
// than emitting an invalid node line.
func renderLoon(nodes []namedNode) ([]byte, string, error) {
	return renderLoonWithTemplate(nodes, nil, nil, nil, model.DefaultDeliveryTemplate(""), nil)
}

func renderLoonWithTemplate(nodes []namedNode, extraGroups []chainProxyGroup, hosts, resolvers map[string]string, tpl model.DeliveryTemplate, rules []model.RouteRule) ([]byte, string, error) {
	proxyGroup := tpl.ProxyGroupName
	if proxyGroup == "" {
		proxyGroup = "PROXY"
	}
	autoGroup := tpl.AutoGroupName
	if autoGroup == "" {
		autoGroup = "AUTO"
	}
	clean := func(value string) string {
		return strings.ReplaceAll(strings.ReplaceAll(value, "=", "-"), ",", "-")
	}
	var b strings.Builder
	b.WriteString("# HaoMesh Global Delivery Template · Loon\n")
	b.WriteString("[General]\n")
	b.WriteString("internet-test-url = " + tpl.URLTestURL + "\n")
	b.WriteString("proxy-test-url = " + tpl.URLTestURL + "\n")
	if tpl.AntiDNSLeak {
		b.WriteString("dns-server = 223.5.5.5, 119.29.29.29\n")
	}
	b.WriteString("\n[Proxy]\n")
	b.WriteString("DIRECT = direct\n")
	b.WriteString("REJECT = reject\n")
	members := make([]string, 0, len(nodes))
	for _, n := range nodes {
		line, ok := renderLoonProxyLine(n)
		if !ok {
			continue
		}
		b.WriteString(line + "\n")
		if !n.HiddenFromGroups {
			members = append(members, clean(n.Name))
		}
	}
	b.WriteString("\n[Proxy Group]\n")
	if tpl.EnableAutoGroup && len(members) > 0 {
		b.WriteString(proxyGroup + " = select," + autoGroup)
		for _, member := range members {
			b.WriteString("," + member)
		}
		b.WriteString("\n")
		b.WriteString(autoGroup + " = url-test")
		for _, member := range members {
			b.WriteString("," + member)
		}
		b.WriteString(",url=" + tpl.URLTestURL + ",interval=" + strconv.Itoa(tpl.URLTestIntervalSec))
		if tpl.URLTestToleranceMs > 0 {
			b.WriteString(",tolerance=" + strconv.Itoa(tpl.URLTestToleranceMs))
		}
		b.WriteString("\n")
	} else {
		b.WriteString(proxyGroup + " = select")
		for _, member := range members {
			b.WriteString("," + member)
		}
		b.WriteString("\n")
	}
	for _, group := range extraGroups {
		if !group.ExposeInPrimary {
			continue
		}
		b.WriteString(clean(group.Name) + " = select")
		if len(group.Members) > 0 {
			for _, member := range group.Members {
				b.WriteString("," + clean(member))
			}
		} else {
			b.WriteString(",DIRECT")
		}
		b.WriteString("\n")
	}
	_ = resolvers

	b.WriteString("\n[Rule]\n")
	for _, rule := range rules {
		if line := compileLoonRuleLine(rule, proxyGroup, members); line != "" {
			b.WriteString(line + "\n")
		}
	}
	b.WriteString("FINAL," + proxyGroup + "\n")
	if len(hosts) > 0 {
		b.WriteString("\n[Host]\n")
		keys := make([]string, 0, len(hosts))
		for host := range hosts {
			keys = append(keys, host)
		}
		sort.Strings(keys)
		for _, host := range keys {
			b.WriteString(host + " = " + hosts[host] + "\n")
		}
	}
	return []byte(b.String()), "text/plain; charset=utf-8", nil
}

func renderLoonProxyLine(n namedNode) (string, bool) {
	node := n.Node
	if node == nil {
		return "", false
	}
	name := strings.ReplaceAll(strings.ReplaceAll(n.Name, "=", "-"), ",", "-")
	tls := node.Security.Type == "tls" || node.Security.Type == "reality"
	quote := func(value string) string { return `"` + strings.ReplaceAll(value, `"`, `\"`) + `"` }
	switch node.Protocol {
	case "ss":
		return fmt.Sprintf("%s = Shadowsocks,%s,%d,%s,%s,udp=true", name, node.Server, node.Port, node.Method, quote(node.Password)), true
	case "vmess":
		parts := []string{fmt.Sprintf("%s = vmess,%s,%d,%s,%s", name, node.Server, node.Port, loonValueOr(node.Method, "auto"), quote(node.UUID))}
		parts = append(parts, "alterId="+loonValueOr(node.Extra["alterId"], "0"))
		if node.Transport.Type == "ws" {
			parts = append(parts, "transport=ws")
			if node.Transport.Path != "" {
				parts = append(parts, "path="+node.Transport.Path)
			}
			if node.Transport.Host != "" {
				parts = append(parts, "host="+node.Transport.Host)
			}
		} else {
			parts = append(parts, "transport=tcp")
		}
		if tls {
			parts = append(parts, "over-tls=true")
			if node.Security.SNI != "" {
				parts = append(parts, "tls-name="+node.Security.SNI)
			}
			if node.Security.Insecure {
				parts = append(parts, "skip-cert-verify=true")
			}
		}
		return strings.Join(parts, ","), true
	case "vless":
		parts := []string{fmt.Sprintf("%s = vless,%s,%d,%s", name, node.Server, node.Port, quote(node.UUID))}
		if node.Transport.Type == "ws" {
			parts = append(parts, "transport=ws")
			if node.Transport.Path != "" {
				parts = append(parts, "path="+node.Transport.Path)
			}
			if node.Transport.Host != "" {
				parts = append(parts, "host="+node.Transport.Host)
			}
		}
		if tls {
			parts = append(parts, "over-tls=true")
			if node.Security.SNI != "" {
				parts = append(parts, "tls-name="+node.Security.SNI)
			}
			if node.Security.Insecure {
				parts = append(parts, "skip-cert-verify=true")
			}
		}
		if node.Flow != "" {
			parts = append(parts, "flow="+node.Flow)
		}
		return strings.Join(parts, ","), true
	case "trojan":
		parts := []string{fmt.Sprintf("%s = trojan,%s,%d,%s", name, node.Server, node.Port, quote(node.Password))}
		if node.Security.SNI != "" {
			parts = append(parts, "sni="+node.Security.SNI)
		}
		if node.Security.Insecure {
			parts = append(parts, "skip-cert-verify=true")
		}
		return strings.Join(parts, ","), true
	case "anytls":
		parts := []string{fmt.Sprintf("%s = AnyTLS,%s,%d,%s", name, node.Server, node.Port, quote(node.Password))}
		if node.Security.SNI != "" {
			parts = append(parts, "sni="+node.Security.SNI)
		}
		if node.Security.Insecure {
			parts = append(parts, "skip-cert-verify=true")
		}
		return strings.Join(parts, ","), true
	case "hysteria2":
		parts := []string{fmt.Sprintf("%s = hysteria2,%s,%d,%s", name, node.Server, node.Port, quote(node.Password))}
		if node.Security.SNI != "" {
			parts = append(parts, "sni="+node.Security.SNI)
		}
		if node.Security.Insecure {
			parts = append(parts, "skip-cert-verify=true")
		}
		return strings.Join(parts, ","), true
	default:
		return "", false
	}
}

func compileLoonRuleLine(rule model.RouteRule, proxyGroup string, members []string) string {
	if rule.Enabled == false {
		return ""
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
			action = strings.ReplaceAll(strings.ReplaceAll(target, "=", "-"), ",", "-")
		}
	default:
		return ""
	}
	// Loon has no group aliases for region groups here; unknown actions fall
	// back to the main selector.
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
	value := strings.TrimSpace(rule.Match.Value)
	switch rule.Match.Type {
	case model.RouteMatchDomain:
		return "DOMAIN," + value + "," + action
	case model.RouteMatchDomainSuffix:
		return "DOMAIN-SUFFIX," + value + "," + action
	case model.RouteMatchIPCIDR:
		return "IP-CIDR," + value + "," + action + ",no-resolve"
	case model.RouteMatchGeoIP:
		return "GEOIP," + strings.ToUpper(value) + "," + action
	default:
		return ""
	}
}

func loonValueOr(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
