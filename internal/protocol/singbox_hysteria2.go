package protocol

import "strings"

func parseSingBoxHysteria2(n *Node, m map[string]any) error {
	n.Protocol = "hysteria2"
	n.Password = asString(m["password"])
	if obfs := asMap(m["obfs"]); len(obfs) > 0 {
		if v := asString(obfs["type"]); v != "" {
			n.Extra["obfs"] = v
		}
		if v := asString(obfs["password"]); v != "" {
			n.Extra["obfs-password"] = v
		}
	}
	if v := asString(m["up_mbps"]); v != "" {
		n.Extra["up"] = v
	}
	if v := asString(m["down_mbps"]); v != "" {
		n.Extra["down"] = v
	}
	if ports := asStringSlice(m["server_ports"]); len(ports) > 0 {
		n.Extra["ports"] = strings.Join(ports, ",")
	}
	if v := asString(m["hop_interval"]); v != "" {
		n.Extra["hop-interval"] = durationSeconds(v)
	}
	return nil
}

func renderSingBoxHysteria2(m map[string]any, n *Node) error {
	if n.Password != "" {
		m["password"] = n.Password
	}
	if obfsType := n.Extra["obfs"]; obfsType != "" {
		obfs := map[string]any{"type": obfsType}
		if v := n.Extra["obfs-password"]; v != "" {
			obfs["password"] = v
		}
		m["obfs"] = obfs
	}
	if v := n.Extra["up"]; v != "" {
		m["up_mbps"] = intValue(v, 0)
	}
	if v := n.Extra["down"]; v != "" {
		m["down_mbps"] = intValue(v, 0)
	}
	if v := n.Extra["ports"]; v != "" {
		m["server_ports"] = strings.Split(v, ",")
	}
	if v := n.Extra["hop-interval"]; v != "" {
		m["hop_interval"] = durationValue(v)
	}
	return nil
}
