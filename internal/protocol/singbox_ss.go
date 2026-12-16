package protocol

func parseSingBoxSS(n *Node, m map[string]any) error {
	n.Protocol = "ss"
	n.Method = asString(m["method"])
	n.Password = asString(m["password"])
	if v := asString(m["plugin"]); v != "" {
		n.Extra["plugin"] = v
	}
	if v := asString(m["plugin_opts"]); v != "" {
		n.Extra["plugin-opts"] = v
	}
	return nil
}

func renderSingBoxSS(m map[string]any, n *Node) error {
	m["method"] = n.Method
	m["password"] = n.Password
	if v := n.Extra["plugin"]; v != "" {
		m["plugin"] = v
	}
	if v := n.Extra["plugin-opts"]; v != "" {
		m["plugin_opts"] = pluginOptsString(v)
	}
	return nil
}
