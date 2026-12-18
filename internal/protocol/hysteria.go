package protocol

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

func init() {
	registerCodec(&Codec{
		Protocol:    "hysteria",
		Schemes:     []string{"hysteria"},
		ClashTypes:  []string{"hysteria"},
		Parse:       parseHysteria,
		Render:      renderHysteria,
		ParseClash:  parseClashHysteria,
		RenderClash: renderClashHysteria,
	})
}

func parseHysteria(raw, _ string) (*Node, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, "", fmt.Errorf("hysteria: invalid link: %w", err)
	}
	if u.Hostname() == "" {
		return nil, "", fmt.Errorf("hysteria: missing host")
	}
	q := u.Query()
	n := &Node{
		Protocol: "hysteria",
		Server:   u.Hostname(),
		Port:     portOr(u.Port(), 443),
		Password: firstNonEmpty(q.Get("auth"), q.Get("auth-str"), q.Get("password")),
		Extra:    map[string]string{},
	}
	if u.User != nil && n.Password == "" {
		n.Password = u.User.Username()
	}
	for key, target := range map[string]string{
		"protocol": "hysteria-protocol", "upmbps": "hysteria-up", "downmbps": "hysteria-down",
		"up": "hysteria-up", "down": "hysteria-down", "obfs": "hysteria-obfs",
	} {
		if value := q.Get(key); value != "" {
			n.Extra[target] = value
		}
	}
	if peer := firstNonEmpty(q.Get("peer"), q.Get("sni")); peer != "" {
		n.Security.Type = "tls"
		n.Security.SNI = peer
	}
	if q.Get("insecure") == "1" || strings.EqualFold(q.Get("insecure"), "true") {
		n.Security.Insecure = true
	}
	if alpn := q.Get("alpn"); alpn != "" {
		n.Security.ALPN = splitALPN(alpn)
	}
	return n, u.Fragment, nil
}

func renderHysteria(n *Node) (string, error) {
	u := url.URL{Scheme: "hysteria", Host: net.JoinHostPort(n.Server, strconv.Itoa(n.Port))}
	q := u.Query()
	if n.Password != "" {
		q.Set("auth", n.Password)
	}
	if v := n.Extra["hysteria-protocol"]; v != "" {
		q.Set("protocol", v)
	}
	if v := n.Extra["hysteria-up"]; v != "" {
		q.Set("upmbps", v)
	}
	if v := n.Extra["hysteria-down"]; v != "" {
		q.Set("downmbps", v)
	}
	if v := n.Extra["hysteria-obfs"]; v != "" {
		q.Set("obfs", v)
	}
	if n.Security.SNI != "" {
		q.Set("peer", n.Security.SNI)
	}
	if n.Security.Insecure {
		q.Set("insecure", "1")
	}
	if len(n.Security.ALPN) > 0 {
		q.Set("alpn", strings.Join(n.Security.ALPN, ","))
	}
	u.RawQuery = q.Encode()
	return u.String() + "#node", nil
}

func parseClashHysteria(n *Node, m map[string]any) error {
	n.Protocol = "hysteria"
	n.Password = firstNonEmpty(asString(m["auth"]), asString(m["auth-str"]))
	if v := asString(m["protocol"]); v != "" {
		n.Extra["hysteria-protocol"] = v
	}
	if v := asString(m["up"]); v != "" {
		n.Extra["hysteria-up"] = v
	}
	if v := asString(m["down"]); v != "" {
		n.Extra["hysteria-down"] = v
	}
	if v := asString(m["obfs"]); v != "" {
		n.Extra["hysteria-obfs"] = v
	}
	n.Security.SNI = firstNonEmpty(asString(m["sni"]), asString(m["peer"]))
	n.Security.Insecure = asBool(m["skip-cert-verify"])
	if alpn := asString(m["alpn"]); alpn != "" {
		n.Security.ALPN = splitALPN(alpn)
	}
	addClashExtras(n, m, clashKnown(
		"name", "type", "server", "port", "auth", "auth-str", "protocol", "up", "down", "obfs", "sni", "peer", "skip-cert-verify", "alpn",
	))
	return nil
}

func renderClashHysteria(m map[string]any, n *Node) error {
	m["type"] = "hysteria"
	if n.Password != "" {
		m["auth"] = n.Password
	}
	if v := n.Extra["hysteria-protocol"]; v != "" {
		m["protocol"] = v
	}
	if v := n.Extra["hysteria-up"]; v != "" {
		m["up"] = v
	}
	if v := n.Extra["hysteria-down"]; v != "" {
		m["down"] = v
	}
	if v := n.Extra["hysteria-obfs"]; v != "" {
		m["obfs"] = v
	}
	if n.Security.SNI != "" {
		m["sni"] = n.Security.SNI
	}
	if n.Security.Insecure {
		m["skip-cert-verify"] = true
	}
	if len(n.Security.ALPN) > 0 {
		m["alpn"] = strings.Join(n.Security.ALPN, ",")
	}
	return nil
}

func splitALPN(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
