package protocol

import "strconv"

func parseSingBoxVMess(n *Node, m map[string]any) error {
	n.Protocol = "vmess"
	n.UUID = asString(m["uuid"])
	n.Extra["alterId"] = strconv.Itoa(asInt(m["alter_id"]))
	n.Extra["cipher"] = valueOr(asString(m["security"]), "auto")
	if v := asString(m["packet_encoding"]); v != "" {
		n.Extra["packet_encoding"] = v
	}
	if asBool(m["global_padding"]) {
		n.Extra["global-padding"] = "true"
	}
	if asBool(m["authenticated_length"]) {
		n.Extra["authenticated-length"] = "true"
	}
	return nil
}

func renderSingBoxVMess(m map[string]any, n *Node) error {
	m["uuid"] = n.UUID
	m["security"] = valueOr(n.Extra["cipher"], "auto")
	m["alter_id"] = intValue(n.Extra["alterId"], 0)
	if v := n.Extra["packet_encoding"]; v != "" {
		m["packet_encoding"] = v
	}
	if n.Extra["global-padding"] == "true" {
		m["global_padding"] = true
	}
	if n.Extra["authenticated-length"] == "true" {
		m["authenticated_length"] = true
	}
	return nil
}
