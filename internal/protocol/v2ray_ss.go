package protocol

import "fmt"

func parseV2RaySS(n *Node, m map[string]any) error {
	tag := asString(m["tag"])
	server := v2rayFirstMap(asMap(m["settings"])["servers"])
	if server == nil {
		return fmt.Errorf("v2ray shadowsocks outbound %q: missing settings.servers", tag)
	}
	n.Protocol = "ss"
	n.Method = asString(server["method"])
	n.Password = asString(server["password"])
	n.Server = asString(server["address"])
	n.Port = asInt(server["port"])
	return nil
}
