package protocol

func parseClashAnyTLS(n *Node, m map[string]any) error {
	n.Protocol = "anytls"
	n.Password = asString(m["password"])
	n.Security.Type = "tls"
	n.Security.SNI = asString(m["sni"])
	n.Security.Insecure = asBool(m["skip-cert-verify"])
	n.Security.ALPN = asStringSlice(m["alpn"])
	n.Security.Fingerprint = asString(m["client-fingerprint"])
	for _, k := range []string{"idle-session-check-interval", "idle-session-timeout", "min-idle-session", "client-metadata"} {
		if v := asString(m[k]); v != "" {
			n.Extra[k] = v
		}
	}
	addClashExtras(n, m, clashKnown(
		"name", "type", "server", "port", "password", "sni", "alpn",
		"skip-cert-verify", "client-fingerprint", "idle-session-check-interval",
		"idle-session-timeout", "min-idle-session", "client-metadata",
		"fingerprint", "name-cert-verify", "certificate", "private-key",
	))
	return nil
}

func renderClashAnyTLS(m map[string]any, n *Node) error {
	m["type"] = "anytls"
	m["password"] = n.Password
	setIfMap(m, "sni", n.Security.SNI)
	if len(n.Security.ALPN) > 0 {
		m["alpn"] = n.Security.ALPN
	}
	setIfMap(m, "client-fingerprint", n.Security.Fingerprint)
	if n.Security.Insecure {
		m["skip-cert-verify"] = true
	}
	for _, k := range []string{"idle-session-check-interval", "idle-session-timeout", "min-idle-session", "client-metadata"} {
		if v := n.Extra[k]; v != "" {
			m[k] = scalarValue(v)
		}
	}
	return nil
}
