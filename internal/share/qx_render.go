package share

import (
	"fmt"
	"strconv"
	"strings"

	"haomesh/internal/model"
)

// renderQuantumultX renders a Quantumult X profile with [server_local],
// [policy] and [filter_local] sections. Protocols without a known QX syntax
// are skipped instead of producing an invalid line.
func renderQuantumultX(nodes []namedNode) ([]byte, string, error) {
	return renderQuantumultXWithTemplate(nodes, nil, nil, model.DefaultDeliveryTemplate(""), nil)
}

func renderQuantumultXWithTemplate(nodes []namedNode, extraGroups []chainProxyGroup, hosts map[string]string, tpl model.DeliveryTemplate, rules []model.RouteRule) ([]byte, string, error) {
	proxyGroup := tpl.ProxyGroupName
	if proxyGroup == "" {
		proxyGroup = "PROXY"
	}
	autoGroup := tpl.AutoGroupName
	if autoGroup == "" {
		autoGroup = "AUTO"
	}
	clean := func(value string) string {
		return strings.ReplaceAll(strings.ReplaceAll(value, ",", "-"), "\n", " ")
	}
	var b strings.Builder
	b.WriteString("# HaoMesh Global Delivery Template · Quantumult X\n")
	b.WriteString("[general]\n")
	b.WriteString("server_check_url=" + tpl.URLTestURL + "\n\n")
	b.WriteString("[server_local]\n")
	members := make([]string, 0, len(nodes))
	for _, n := range nodes {
		line, ok := renderQuantumultXProxyLine(n)
		if !ok {
			continue
		}
		b.WriteString(line + "\n")
		if !n.HiddenFromGroups {
			members = append(members, clean(n.Name))
		}
	}
	b.WriteString("\n[policy]\n")
	selector := []string{proxyGroup}
	if tpl.EnableAutoGroup && len(members) > 0 {
		selector = append(selector, autoGroup)
	}
	selector = append(selector, members...)
	b.WriteString("static=" + strings.Join(selector, ", ") + "\n")
	if tpl.EnableAutoGroup && len(members) > 0 {
		line := "url-latency-benchmark=" + autoGroup + ", " + strings.Join(members, ", ")
		line += ", check-interval=" + strconv.Itoa(tpl.URLTestIntervalSec) + ", tolerance=" + strconv.Itoa(tpl.URLTestToleranceMs)
		b.WriteString(line + "\n")
	}
	for _, group := range extraGroups {
		if !group.ExposeInPrimary {
			continue
		}
		b.WriteString("static=" + clean(group.Name) + ", " + strings.Join(group.Members, ", ") + "\n")
	}
	b.WriteString("\n[filter_local]\n")
	for _, rule := range rules {
		if line := compileQuantumultXRuleLine(rule, proxyGroup, members); line != "" {
			b.WriteString(line + "\n")
		}
	}
	b.WriteString("final, " + proxyGroup + "\n")
	if len(hosts) > 0 {
		// QX uses [server_remote]/host mapping via host lines; the common
		// subset is emitted as host, address, proxy-style mappings is not
		// portable, so host overrides are intentionally omitted here.
	}
	return []byte(b.String()), "text/plain; charset=utf-8", nil
}

func renderQuantumultXProxyLine(n namedNode) (string, bool) {
	node := n.Node
	if node == nil {
		return "", false
	}
	name := strings.ReplaceAll(strings.ReplaceAll(n.Name, ",", "-"), "=", "-")
	tls := node.Security.Type == "tls" || node.Security.Type == "reality"
	switch node.Protocol {
	case "ss":
		return fmt.Sprintf("shadowsocks=%s:%d, method=%s, password=%s, udp-relay=true, tag=%s",
			node.Server, node.Port, node.Method, node.Password, name), true
	case "vmess":
		parts := []string{
			fmt.Sprintf("vmess=%s:%d", node.Server, node.Port),
			"method=" + loonValueOr(node.Method, "chacha20-poly1305"),
			"password=" + node.UUID,
		}
		if node.Transport.Type == "ws" {
			obfs := "ws"
			if tls {
				obfs = "wss"
			}
			parts = append(parts, "obfs="+obfs)
			if node.Transport.Host != "" {
				parts = append(parts, "obfs-host="+node.Transport.Host)
			}
			if node.Transport.Path != "" {
				parts = append(parts, "obfs-uri="+node.Transport.Path)
			}
		} else if tls {
			parts = append(parts, "obfs=over-tls")
			if node.Security.SNI != "" {
				parts = append(parts, "tls-host="+node.Security.SNI)
			}
		}
		if node.Security.Insecure {
			parts = append(parts, "tls-verification=false")
		}
		parts = append(parts, "tag="+name)
		return strings.Join(parts, ", "), true
	case "anytls":
		parts := []string{
			fmt.Sprintf("anytls=%s:%d", node.Server, node.Port),
			"password=" + node.Password,
			"over-tls=true",
		}
		if node.Security.SNI != "" {
			parts = append(parts, "tls-host="+node.Security.SNI)
		}
		if node.Security.Insecure {
			parts = append(parts, "tls-verification=false")
		}
		parts = append(parts, "tag="+name)
		return strings.Join(parts, ", "), true
	case "trojan":
		parts := []string{
			fmt.Sprintf("trojan=%s:%d", node.Server, node.Port),
			"password=" + node.Password,
			"over-tls=true",
		}
		if node.Security.SNI != "" {
			parts = append(parts, "tls-host="+node.Security.SNI)
		}
		if node.Security.Insecure {
			parts = append(parts, "tls-verification=false")
		}
		parts = append(parts, "tag="+name)
		return strings.Join(parts, ", "), true
	default:
		return "", false
	}
}

func compileQuantumultXRuleLine(rule model.RouteRule, proxyGroup string, members []string) string {
	if rule.Enabled == false {
		return ""
	}
	action := proxyGroup
	switch rule.TargetType {
	case model.RouteTargetDirect:
		action = "direct"
	case model.RouteTargetReject:
		action = "reject"
	case model.RouteTargetGroup:
		target := strings.TrimSpace(rule.TargetGroup)
		if target == "" {
			target = strings.TrimSpace(rule.TargetName)
		}
		if target != "" {
			target = strings.ReplaceAll(strings.ReplaceAll(target, ",", "-"), "=", "-")
			if target != "DIRECT" && target != "REJECT" && target != proxyGroup {
				found := false
				for _, member := range members {
					if member == target {
						found = true
						break
					}
				}
				if !found {
					target = proxyGroup
				}
			} else if target == "DIRECT" {
				target = "direct"
			} else if target == "REJECT" {
				target = "reject"
			}
			action = target
		}
	default:
		return ""
	}
	value := strings.TrimSpace(rule.Match.Value)
	switch rule.Match.Type {
	case model.RouteMatchDomain:
		return "host, " + value + ", " + action
	case model.RouteMatchDomainSuffix:
		return "host-suffix, " + value + ", " + action
	case model.RouteMatchIPCIDR:
		return "ip-cidr, " + value + ", " + action + ", no-resolve"
	case model.RouteMatchGeoIP:
		return "geoip, " + strings.ToUpper(value) + ", " + action
	default:
		return ""
	}
}
