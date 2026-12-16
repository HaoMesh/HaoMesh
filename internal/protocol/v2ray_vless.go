package protocol

import "fmt"

func parseV2RayVLESS(n *Node, m map[string]any) error {
	tag := asString(m["tag"])
	vnext := v2rayFirstMap(asMap(m["settings"])["vnext"])
	if vnext == nil {
		return fmt.Errorf("v2ray vless outbound %q: missing settings.vnext", tag)
	}
	user := v2rayFirstMap(vnext["users"])
	n.Protocol = "vless"
	n.UUID = asString(user["id"])
	n.Flow = asString(user["flow"])
	n.Extra["encryption"] = valueOr(asString(user["encryption"]), "none")
	n.Server = asString(vnext["address"])
	n.Port = asInt(vnext["port"])
	return nil
}
