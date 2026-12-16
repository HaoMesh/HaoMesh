package protocol

func parseSingBoxTrojan(n *Node, m map[string]any) error {
	n.Protocol = "trojan"
	n.Password = asString(m["password"])
	return nil
}

func renderSingBoxTrojan(m map[string]any, n *Node) error {
	m["password"] = n.Password
	return nil
}
