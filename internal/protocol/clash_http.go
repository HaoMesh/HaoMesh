package protocol

func parseClashHTTP(n *Node, m map[string]any) error {
	n.Protocol = "http"
	if asBool(m["tls"]) {
		n.Protocol = "https"
		n.Security.Type = "tls"
	}
	n.Username = asString(m["username"])
	n.Password = asString(m["password"])
	n.Security.SNI = asString(m["sni"])
	n.Security.Fingerprint = asString(m["fingerprint"])
	n.Security.Insecure = asBool(m["skip-cert-verify"])
	n.Security.ALPN = asStringSlice(m["alpn"])
	addClashExtras(n, m, clashKnown(
		"name", "type", "server", "port", "username", "password", "tls", "sni",
		"skip-cert-verify", "fingerprint", "alpn", "name-cert-verify",
		"certificate", "private-key", "headers",
	))
	return nil
}

func renderClashHTTP(m map[string]any, n *Node) error {
	m["type"] = "http"
	if n.Protocol == "https" || n.Security.Type == "tls" {
		m["tls"] = true
		setIfMap(m, "sni", n.Security.SNI)
		if n.Security.Insecure {
			m["skip-cert-verify"] = true
		}
		if len(n.Security.ALPN) > 0 {
			m["alpn"] = n.Security.ALPN
		}
	}
	setIfMap(m, "username", n.Username)
	setIfMap(m, "password", n.Password)
	return nil
}
