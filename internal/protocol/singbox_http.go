package protocol

func parseSingBoxHTTP(n *Node, m map[string]any) error {
	n.Protocol = "http"
	if asBool(asMap(m["tls"])["enabled"]) {
		n.Protocol = "https"
	}
	n.Username = asString(m["username"])
	n.Password = asString(m["password"])
	return nil
}

func renderSingBoxHTTP(m map[string]any, n *Node) error {
	setIfMap(m, "username", n.Username)
	setIfMap(m, "password", n.Password)
	return nil
}
