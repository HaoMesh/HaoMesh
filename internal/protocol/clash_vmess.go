package protocol

import "strconv"

func parseClashVMess(n *Node, m map[string]any) error {
	n.Protocol = "vmess"
	n.UUID = asString(m["uuid"])
	n.Extra["alterId"] = strconv.Itoa(asInt(m["alterId"]))
	n.Extra["cipher"] = valueOr(asString(m["cipher"]), "auto")
	n.Transport = clashTransport(m)
	n.Security = clashSecurity(m)
	n.Security.ALPN = asStringSlice(m["alpn"])
	n.Security.Fingerprint = asString(m["client-fingerprint"])
	n.Security.Insecure = asBool(m["skip-cert-verify"])
	addClashExtras(n, m, clashKnown(
		"name", "type", "server", "port", "uuid", "alterId", "cipher", "network",
		"tls", "alpn", "servername", "skip-cert-verify", "client-fingerprint",
		"reality-opts", "ws-opts", "grpc-opts", "h2-opts", "http-opts",
		"fingerprint", "name-cert-verify", "certificate", "private-key",
	))
	return nil
}

func renderClashVMess(m map[string]any, n *Node) error {
	m["type"] = "vmess"
	m["uuid"] = n.UUID
	m["alterId"] = intValue(n.Extra["alterId"], 0)
	m["cipher"] = valueOr(n.Extra["cipher"], "auto")
	m["network"] = valueOr(n.Transport.Type, "tcp")
	renderClashSecurity(m, n)
	renderClashTransport(m, n)
	return nil
}
