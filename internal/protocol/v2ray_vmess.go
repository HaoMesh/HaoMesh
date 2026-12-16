package protocol

import (
	"fmt"
	"strconv"
)

func parseV2RayVMess(n *Node, m map[string]any) error {
	tag := asString(m["tag"])
	vnext := v2rayFirstMap(asMap(m["settings"])["vnext"])
	if vnext == nil {
		return fmt.Errorf("v2ray vmess outbound %q: missing settings.vnext", tag)
	}
	user := v2rayFirstMap(vnext["users"])
	n.Protocol = "vmess"
	n.UUID = asString(user["id"])
	n.Extra["alterId"] = strconv.Itoa(asInt(user["alterId"]))
	n.Extra["cipher"] = valueOr(asString(user["security"]), "auto")
	n.Server = asString(vnext["address"])
	n.Port = asInt(vnext["port"])
	return nil
}
