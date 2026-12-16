package protocol

func parseClashVLESS(n *Node, m map[string]any) error {
	n.Protocol = "vless"
	n.UUID = asString(m["uuid"])
	n.Flow = asString(m["flow"])
	n.Extra["encryption"] = valueOr(asString(m["encryption"]), "none")
	n.Transport = clashTransport(m)
	n.Security = clashSecurity(m)
	n.Security.ALPN = asStringSlice(m["alpn"])
	n.Security.Fingerprint = asString(m["client-fingerprint"])
	n.Security.Insecure = asBool(m["skip-cert-verify"])
	addClashExtras(n, m, clashKnown(
		"name", "type", "server", "port", "uuid", "flow", "encryption", "network",
		"tls", "alpn", "servername", "skip-cert-verify", "client-fingerprint",
		"reality-opts", "ws-opts", "grpc-opts", "h2-opts", "http-opts",
		"fingerprint", "name-cert-verify", "certificate", "private-key",
	))
	return nil
}

func renderClashVLESS(m map[string]any, n *Node) error {
	m["type"] = "vless"
	m["uuid"] = n.UUID
	m["encryption"] = valueOr(n.Extra["encryption"], "none")
	if n.Flow != "" {
		m["flow"] = n.Flow
	}
	m["network"] = valueOr(n.Transport.Type, "tcp")
	renderClashSecurity(m, n)
	renderClashTransport(m, n)
	return nil
}
