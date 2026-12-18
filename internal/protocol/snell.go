package protocol

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
)

func init() {
	registerCodec(&Codec{
		Protocol:    "snell",
		Schemes:     []string{"snell"},
		ClashTypes:  []string{"snell"},
		Parse:       parseSnell,
		Render:      renderSnell,
		ParseClash:  parseClashSnell,
		RenderClash: renderClashSnell,
	})
}

func parseSnell(raw, _ string) (*Node, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, "", fmt.Errorf("snell: invalid link: %w", err)
	}
	if u.Hostname() == "" {
		return nil, "", fmt.Errorf("snell: missing host")
	}
	n := &Node{
		Protocol: "snell",
		Server:   u.Hostname(),
		Port:     portOr(u.Port(), 443),
		Password: "",
		Extra:    map[string]string{},
	}
	if u.User != nil {
		if password, ok := u.User.Password(); ok {
			n.Password = password
		} else {
			n.Password = u.User.Username()
		}
	}
	q := u.Query()
	if v := q.Get("version"); v != "" {
		n.Extra["snell-version"] = v
	}
	if v := q.Get("psk"); v != "" && n.Password == "" {
		n.Password = v
	}
	if v := q.Get("obfs"); v != "" {
		n.Extra["snell-obfs"] = v
	}
	if v := q.Get("obfs-host"); v != "" {
		n.Extra["snell-obfs-host"] = v
	}
	return n, u.Fragment, nil
}

func renderSnell(n *Node) (string, error) {
	u := url.URL{Scheme: "snell", User: url.User(n.Password), Host: net.JoinHostPort(n.Server, strconv.Itoa(n.Port))}
	q := u.Query()
	if v := n.Extra["snell-version"]; v != "" {
		q.Set("version", v)
	}
	if v := n.Extra["snell-obfs"]; v != "" {
		q.Set("obfs", v)
	}
	if v := n.Extra["snell-obfs-host"]; v != "" {
		q.Set("obfs-host", v)
	}
	u.RawQuery = q.Encode()
	return u.String() + "#node", nil
}

func parseClashSnell(n *Node, m map[string]any) error {
	n.Protocol = "snell"
	n.Password = asString(m["psk"])
	if v := asString(m["version"]); v != "" {
		n.Extra["snell-version"] = v
	}
	if opts, ok := m["obfs-opts"]; ok {
		if b, err := json.Marshal(opts); err == nil {
			n.Extra["snell-obfs-opts"] = string(b)
		}
	}
	addClashExtras(n, m, clashKnown("name", "type", "server", "port", "psk", "version", "obfs-opts"))
	return nil
}

func renderClashSnell(m map[string]any, n *Node) error {
	m["type"] = "snell"
	m["psk"] = n.Password
	if v := n.Extra["snell-version"]; v != "" {
		m["version"] = intValue(v, 0)
	}
	if v := n.Extra["snell-obfs-opts"]; v != "" {
		var opts any
		if err := json.Unmarshal([]byte(v), &opts); err == nil {
			m["obfs-opts"] = opts
		}
	} else if mode := n.Extra["snell-obfs"]; mode != "" {
		opts := map[string]any{"mode": mode}
		if host := n.Extra["snell-obfs-host"]; host != "" {
			opts["host"] = host
		}
		m["obfs-opts"] = opts
	}
	return nil
}
