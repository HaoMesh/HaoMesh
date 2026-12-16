package protocol

func parseClashTrojan(n *Node, m map[string]any) error {
	n.Protocol = "trojan"
	n.Password = asString(m["password"])
	n.Security = clashSecurity(m)
	n.Security.Type = valueOr(n.Security.Type, "tls")
	n.Security.ALPN = asStringSlice(m["alpn"])
	n.Security.Fingerprint = asString(m["client-fingerprint"])
	n.Security.Insecure = asBool(m["skip-cert-verify"])
	n.Transport = clashTransport(m)
	addClashExtras(n, m, clashKnown(
		"name", "type", "server", "port", "password", "sni", "network", "tls",
		"alpn", "skip-cert-verify", "client-fingerprint", "reality-opts",
		"ws-opts", "grpc-opts", "h2-opts", "fingerprint", "name-cert-verify",
		"certificate", "private-key",
	))
	return nil
}

func renderClashTrojan(m map[string]any, n *Node) error {
	m["type"] = "trojan"
	m["password"] = n.Password
	setIfMap(m, "sni", n.Security.SNI)
	m["network"] = valueOr(n.Transport.Type, "tcp")
	renderClashSecurity(m, n)
	if n.Security.SNI != "" {
		m["sni"] = n.Security.SNI
		delete(m, "servername")
	}
	renderClashTransport(m, n)
	return nil
}
