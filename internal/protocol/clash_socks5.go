package protocol

func parseClashSOCKS5(n *Node, m map[string]any) error {
	n.Protocol = "socks5"
	n.Username = asString(m["username"])
	n.Password = asString(m["password"])
	if asBool(m["tls"]) {
		n.Security.Type = "tls"
	}
	n.Security.Fingerprint = asString(m["fingerprint"])
	n.Security.Insecure = asBool(m["skip-cert-verify"])
	addClashExtras(n, m, clashKnown(
		"name", "type", "server", "port", "username", "password", "tls",
		"skip-cert-verify", "fingerprint", "name-cert-verify",
		"certificate", "private-key",
	))
	return nil
}

func renderClashSOCKS5(m map[string]any, n *Node) error {
	m["type"] = "socks5"
	setIfMap(m, "username", n.Username)
	setIfMap(m, "password", n.Password)
	if n.Security.Type == "tls" {
		m["tls"] = true
		if n.Security.Insecure {
			m["skip-cert-verify"] = true
		}
	}
	return nil
}
