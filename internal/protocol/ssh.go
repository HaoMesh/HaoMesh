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
		Protocol:    "ssh",
		Schemes:     []string{"ssh"},
		ClashTypes:  []string{"ssh"},
		Parse:       parseSSH,
		Render:      renderSSH,
		ParseClash:  parseClashSSH,
		RenderClash: renderClashSSH,
	})
}

func parseSSH(raw, _ string) (*Node, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, "", fmt.Errorf("ssh: invalid link: %w", err)
	}
	if u.Hostname() == "" {
		return nil, "", fmt.Errorf("ssh: missing host")
	}
	n := &Node{
		Protocol: "ssh",
		Server:   u.Hostname(),
		Port:     portOr(u.Port(), 22),
		Username: "",
		Password: "",
		Extra:    map[string]string{},
	}
	if u.User != nil {
		n.Username = u.User.Username()
		if password, ok := u.User.Password(); ok {
			n.Password = password
		}
	}
	if q := u.Query(); len(q) > 0 {
		if value := q.Get("private-key"); value != "" {
			n.Extra["ssh-private-key"] = value
		}
		if value := q.Get("private-key-passphrase"); value != "" {
			n.Extra["ssh-private-key-passphrase"] = value
		}
	}
	return n, u.Fragment, nil
}

func renderSSH(n *Node) (string, error) {
	userinfo := url.User(n.Username)
	if n.Password != "" {
		userinfo = url.UserPassword(n.Username, n.Password)
	}
	u := url.URL{Scheme: "ssh", User: userinfo, Host: net.JoinHostPort(n.Server, strconv.Itoa(n.Port))}
	if v := n.Extra["ssh-private-key"]; v != "" {
		q := u.Query()
		q.Set("private-key", v)
		if pass := n.Extra["ssh-private-key-passphrase"]; pass != "" {
			q.Set("private-key-passphrase", pass)
		}
		u.RawQuery = q.Encode()
	}
	return u.String() + "#node", nil
}

func parseClashSSH(n *Node, m map[string]any) error {
	n.Protocol = "ssh"
	n.Username = asString(m["username"])
	n.Password = asString(m["password"])
	if v := asString(m["private-key"]); v != "" {
		n.Extra["ssh-private-key"] = v
	}
	if v := asString(m["private-key-passphrase"]); v != "" {
		n.Extra["ssh-private-key-passphrase"] = v
	}
	if v := asString(m["host-key"]); v != "" {
		n.Extra["ssh-host-key"] = v
	}
	if v := asString(m["host-key-algorithms"]); v != "" {
		n.Extra["ssh-host-key-algorithms"] = v
	}
	addClashExtras(n, m, clashKnown(
		"name", "type", "server", "port", "username", "password",
		"private-key", "private-key-passphrase", "host-key", "host-key-algorithms",
	))
	return nil
}

func renderClashSSH(m map[string]any, n *Node) error {
	m["type"] = "ssh"
	m["username"] = n.Username
	if n.Password != "" {
		m["password"] = n.Password
	}
	if v := n.Extra["ssh-private-key"]; v != "" {
		m["private-key"] = v
	}
	if v := n.Extra["ssh-private-key-passphrase"]; v != "" {
		m["private-key-passphrase"] = v
	}
	if v := n.Extra["ssh-host-key"]; v != "" {
		m["host-key"] = strings.Split(v, ",")
	}
	if v := n.Extra["ssh-host-key-algorithms"]; v != "" {
		m["host-key-algorithms"] = strings.Split(v, ",")
	}
	return nil
}
