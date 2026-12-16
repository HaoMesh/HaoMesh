package protocol

func parseSingBoxTUIC(n *Node, m map[string]any) error {
	n.Protocol = "tuic"
	n.UUID = asString(m["uuid"])
	n.Password = asString(m["password"])
	if v := asString(m["congestion_control"]); v != "" {
		n.Extra["congestion_control"] = v
	}
	if v := asString(m["udp_relay_mode"]); v != "" {
		n.Extra["udp_relay_mode"] = v
	}
	if v := asString(m["heartbeat"]); v != "" {
		n.Extra["heartbeat"] = durationSeconds(v)
	}
	if asBool(m["zero_rtt_handshake"]) {
		n.Extra["zero_rtt_handshake"] = "true"
	}
	if asBool(m["udp_over_stream"]) {
		n.Extra["udp_over_stream"] = "true"
	}
	return nil
}

func renderSingBoxTUIC(m map[string]any, n *Node) error {
	if n.UUID != "" {
		m["uuid"] = n.UUID
	}
	if n.Password != "" {
		m["password"] = n.Password
	}
	if v := n.Extra["congestion_control"]; v != "" {
		m["congestion_control"] = v
	}
	if v := n.Extra["udp_relay_mode"]; v != "" {
		m["udp_relay_mode"] = v
	}
	if v := n.Extra["heartbeat"]; v != "" {
		m["heartbeat"] = durationValue(v)
	}
	if n.Extra["zero_rtt_handshake"] == "true" {
		m["zero_rtt_handshake"] = true
	}
	if n.Extra["udp_over_stream"] == "true" {
		m["udp_over_stream"] = true
	}
	return nil
}
