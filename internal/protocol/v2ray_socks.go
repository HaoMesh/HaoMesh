package protocol

import "fmt"

func parseV2RaySOCKS(n *Node, m map[string]any) error {
	tag := asString(m["tag"])
	server := v2rayFirstMap(asMap(m["settings"])["servers"])
	if server == nil {
		return fmt.Errorf("v2ray socks outbound %q: missing settings.servers", tag)
	}
	user := v2rayFirstMap(server["users"])
	n.Protocol = "socks5"
	n.Username = asString(user["user"])
	n.Password = asString(user["pass"])
	n.Server = asString(server["address"])
	n.Port = asInt(server["port"])
	return nil
}
