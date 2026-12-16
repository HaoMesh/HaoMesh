package protocol

import (
	"encoding/json"
	"fmt"
)

func parseClashSS(n *Node, m map[string]any) error {
	n.Protocol = "ss"
	n.Method = asString(m["cipher"])
	n.Password = asString(m["password"])
	if plugin := asString(m["plugin"]); plugin != "" {
		n.Extra["plugin"] = plugin
	}
	if opts, ok := m["plugin-opts"]; ok {
		b, err := json.Marshal(opts)
		if err != nil {
			return fmt.Errorf("ss plugin-opts: %w", err)
		}
		n.Extra["plugin-opts"] = string(b)
	}
	addClashExtras(n, m, clashKnown(
		"name", "type", "server", "port", "cipher", "password", "plugin", "plugin-opts",
	))
	return nil
}

func renderClashSS(m map[string]any, n *Node) error {
	m["type"] = "ss"
	m["cipher"] = n.Method
	m["password"] = n.Password
	if v := n.Extra["plugin"]; v != "" {
		m["plugin"] = v
	}
	if v := n.Extra["plugin-opts"]; v != "" {
		var opts any
		if err := json.Unmarshal([]byte(v), &opts); err == nil {
			m["plugin-opts"] = opts
		}
	}
	return nil
}
