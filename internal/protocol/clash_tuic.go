package protocol

func parseClashTUIC(n *Node, m map[string]any) error {
	n.Protocol = "tuic"
	n.UUID = asString(m["uuid"])
	n.Password = asString(m["password"])
	n.Security.Type = "tls"
	n.Security.SNI = asString(m["sni"])
	n.Security.Insecure = asBool(m["skip-cert-verify"])
	n.Security.ALPN = asStringSlice(m["alpn"])
	if v := asString(m["congestion-controller"]); v != "" {
		n.Extra["congestion_control"] = v
	}
	if v := asString(m["udp-relay-mode"]); v != "" {
		n.Extra["udp_relay_mode"] = v
	}
	if v := asString(m["heartbeat-interval"]); v != "" {
		n.Extra["heartbeat"] = v
	}
	if asBool(m["disable-sni"]) {
		n.Extra["disable_sni"] = "true"
	}
	addClashExtras(n, m, clashKnown(
		"name", "type", "server", "port", "uuid", "password", "sni", "alpn",
		"congestion-controller", "udp-relay-mode", "heartbeat-interval",
		"disable-sni", "skip-cert-verify", "fingerprint", "name-cert-verify",
		"certificate", "private-key",
	))
	return nil
}

func renderClashTUIC(m map[string]any, n *Node) error {
	m["type"] = "tuic"
	setIfMap(m, "uuid", n.UUID)
	m["password"] = n.Password
	setIfMap(m, "sni", n.Security.SNI)
	if len(n.Security.ALPN) > 0 {
		m["alpn"] = n.Security.ALPN
	}
	if n.Security.Insecure {
		m["skip-cert-verify"] = true
	}
	if v := n.Extra["congestion_control"]; v != "" {
		m["congestion-controller"] = v
	}
	if v := n.Extra["udp_relay_mode"]; v != "" {
		m["udp-relay-mode"] = v
	}
	if v := n.Extra["heartbeat"]; v != "" {
		m["heartbeat-interval"] = intValue(v, 0)
	}
	if n.Extra["disable_sni"] == "true" {
		m["disable-sni"] = true
	}
	return nil
}
