package protocol

import "strings"

func parseSingBoxAnyTLS(n *Node, m map[string]any) error {
	n.Protocol = "anytls"
	n.Password = asString(m["password"])
	for _, k := range []string{"idle_session_check_interval", "idle_session_timeout"} {
		if v := asString(m[k]); v != "" {
			n.Extra[strings.ReplaceAll(k, "_", "-")] = durationSeconds(v)
		}
	}
	if v := asString(m["min_idle_session"]); v != "" {
		n.Extra["min-idle-session"] = v
	}
	if v := asString(m["client_metadata"]); v != "" {
		n.Extra["client-metadata"] = v
	}
	return nil
}

func renderSingBoxAnyTLS(m map[string]any, n *Node) error {
	if n.Password != "" {
		m["password"] = n.Password
	}
	if v := n.Extra["idle-session-check-interval"]; v != "" {
		m["idle_session_check_interval"] = durationValue(v)
	}
	if v := n.Extra["idle-session-timeout"]; v != "" {
		m["idle_session_timeout"] = durationValue(v)
	}
	if v := n.Extra["min-idle-session"]; v != "" {
		m["min_idle_session"] = intValue(v, 0)
	}
	if v := n.Extra["client-metadata"]; v != "" {
		m["client_metadata"] = v
	}
	return nil
}
