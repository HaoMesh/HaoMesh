package protocol

func parseClashHysteria2(n *Node, m map[string]any) error {
	n.Protocol = "hysteria2"
	n.Password = asString(m["password"])
	n.Security.Type = "tls"
	n.Security.SNI = asString(m["sni"])
	n.Security.Insecure = asBool(m["skip-cert-verify"])
	n.Security.ALPN = asStringSlice(m["alpn"])
	for _, k := range []string{"obfs", "obfs-password", "up", "down", "ports", "hop-interval"} {
		if v := asString(m[k]); v != "" {
			n.Extra[k] = v
		}
	}
	addClashExtras(n, m, clashKnown(
		"name", "type", "server", "port", "password", "sni", "skip-cert-verify",
		"alpn", "obfs", "obfs-password", "up", "down", "ports", "hop-interval",
		"fingerprint", "name-cert-verify", "certificate", "private-key",
	))
	return nil
}

func renderClashHysteria2(m map[string]any, n *Node) error {
	m["type"] = "hysteria2"
	m["password"] = n.Password
	setIfMap(m, "sni", n.Security.SNI)
	if n.Security.Insecure {
		m["skip-cert-verify"] = true
	}
	if len(n.Security.ALPN) > 0 {
		m["alpn"] = n.Security.ALPN
	}
	for _, k := range []string{"obfs", "obfs-password", "up", "down", "ports", "hop-interval"} {
		if v := n.Extra[k]; v != "" {
			m[k] = v
		}
	}
	return nil
}
