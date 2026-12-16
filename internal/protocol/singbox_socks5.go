package protocol

func parseSingBoxSOCKS5(n *Node, m map[string]any) error {
	n.Protocol = "socks5"
	n.Username = asString(m["username"])
	n.Password = asString(m["password"])
	if v := asString(m["version"]); v != "" && v != "5" {
		n.Extra["socks_version"] = v
	}
	return nil
}

func renderSingBoxSOCKS5(m map[string]any, n *Node) error {
	m["version"] = valueOr(n.Extra["socks_version"], "5")
	setIfMap(m, "username", n.Username)
	setIfMap(m, "password", n.Password)
	return nil
}
