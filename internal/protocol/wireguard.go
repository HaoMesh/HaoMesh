package protocol

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

func init() {
	registerCodec(&Codec{
		Protocol:    "wireguard",
		Schemes:     []string{"wireguard"},
		ClashTypes:  []string{"wireguard"},
		Parse:       parseWireGuard,
		Render:      renderWireGuard,
		ParseClash:  parseClashWireGuard,
		RenderClash: renderClashWireGuard,
	})
}

func parseWireGuard(raw, _ string) (*Node, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, "", fmt.Errorf("wireguard: invalid link: %w", err)
	}
	if u.Hostname() == "" {
		return nil, "", fmt.Errorf("wireguard: missing host")
	}
	var privateKey string
	if u.User != nil {
		privateKey = u.User.Username()
	}
	q := u.Query()
	n := &Node{
		Protocol: "wireguard",
		Server:   u.Hostname(),
		Port:     portOr(u.Port(), 51820),
		Extra:    map[string]string{"wireguard-private-key": privateKey},
	}
	for source, target := range map[string]string{
		"publickey": "wireguard-public-key", "public-key": "wireguard-public-key",
		"address": "wireguard-address", "ip": "wireguard-address",
		"mtu": "wireguard-mtu", "reserved": "wireguard-reserved",
		"pre-shared-key": "wireguard-preshared-key", "presharedkey": "wireguard-preshared-key",
	} {
		if value := q.Get(source); value != "" {
			n.Extra[target] = value
		}
	}
	return n, u.Fragment, nil
}

func renderWireGuard(n *Node) (string, error) {
	u := url.URL{Scheme: "wireguard", User: url.User(n.Extra["wireguard-private-key"]), Host: net.JoinHostPort(n.Server, strconv.Itoa(n.Port))}
	q := u.Query()
	if v := n.Extra["wireguard-public-key"]; v != "" {
		q.Set("publickey", v)
	}
	if v := n.Extra["wireguard-address"]; v != "" {
		q.Set("address", v)
	}
	if v := n.Extra["wireguard-mtu"]; v != "" {
		q.Set("mtu", v)
	}
	if v := n.Extra["wireguard-reserved"]; v != "" {
		q.Set("reserved", v)
	}
	u.RawQuery = q.Encode()
	return u.String() + "#node", nil
}

func parseClashWireGuard(n *Node, m map[string]any) error {
	n.Protocol = "wireguard"
	if v := asString(m["private-key"]); v != "" {
		n.Extra["wireguard-private-key"] = v
	}
	if v := asString(m["ip"]); v != "" {
		n.Extra["wireguard-address"] = v
	}
	if v := asString(m["mtu"]); v != "" {
		n.Extra["wireguard-mtu"] = v
	}
	if peers, ok := m["peers"].([]any); ok && len(peers) > 0 {
		if peer, ok := peers[0].(map[string]any); ok {
			if v := asString(peer["public-key"]); v != "" {
				n.Extra["wireguard-public-key"] = v
			}
			if v := asString(peer["pre-shared-key"]); v != "" {
				n.Extra["wireguard-preshared-key"] = v
			}
		}
	}
	addClashExtras(n, m, clashKnown("name", "type", "server", "port", "private-key", "ip", "mtu", "peers"))
	return nil
}

func renderClashWireGuard(m map[string]any, n *Node) error {
	m["type"] = "wireguard"
	if v := n.Extra["wireguard-private-key"]; v != "" {
		m["private-key"] = v
	}
	if v := n.Extra["wireguard-address"]; v != "" {
		m["ip"] = v
	}
	if v := n.Extra["wireguard-mtu"]; v != "" {
		m["mtu"] = intValue(v, 0)
	}
	peer := map[string]any{"server": n.Server, "port": n.Port}
	if v := n.Extra["wireguard-public-key"]; v != "" {
		peer["public-key"] = v
	}
	if v := n.Extra["wireguard-preshared-key"]; v != "" {
		peer["pre-shared-key"] = v
	}
	if v := n.Extra["wireguard-reserved"]; v != "" {
		parts := strings.Split(v, ",")
		reserved := make([]uint8, 0, len(parts))
		for _, part := range parts {
			if parsed, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && parsed >= 0 && parsed <= 255 {
				reserved = append(reserved, uint8(parsed))
			}
		}
		if len(reserved) > 0 {
			peer["reserved"] = reserved
		}
	}
	m["peers"] = []any{peer}
	return nil
}
