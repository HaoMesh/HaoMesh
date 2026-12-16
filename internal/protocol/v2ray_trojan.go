package protocol

import "fmt"

func parseV2RayTrojan(n *Node, m map[string]any) error {
	tag := asString(m["tag"])
	server := v2rayFirstMap(asMap(m["settings"])["servers"])
	if server == nil {
		return fmt.Errorf("v2ray trojan outbound %q: missing settings.servers", tag)
	}
	n.Protocol = "trojan"
	n.Password = asString(server["password"])
	n.Server = asString(server["address"])
	n.Port = asInt(server["port"])
	return nil
}
