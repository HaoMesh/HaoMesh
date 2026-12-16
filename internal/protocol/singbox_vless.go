package protocol

func parseSingBoxVLESS(n *Node, m map[string]any) error {
	n.Protocol = "vless"
	n.UUID = asString(m["uuid"])
	n.Flow = asString(m["flow"])
	n.Extra["encryption"] = "none"
	if v := asString(m["packet_encoding"]); v != "" {
		n.Extra["packet_encoding"] = v
	}
	return nil
}

func renderSingBoxVLESS(m map[string]any, n *Node) error {
	m["uuid"] = n.UUID
	if n.Flow != "" {
		m["flow"] = n.Flow
	}
	if v := n.Extra["packet_encoding"]; v != "" {
		m["packet_encoding"] = v
	}
	return nil
}
