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
		Protocol:      "shadowtls",
		Schemes:       []string{"shadowtls"},
		Parse:         parseShadowTLS,
		Render:        renderShadowTLS,
		SingBoxType:   "shadowtls",
		SingBoxTypes:  []string{"shadowtls"},
		ParseSingBox:  parseSingBoxShadowTLS,
		RenderSingBox: renderSingBoxShadowTLS,
	})
}

func parseShadowTLS(raw, _ string) (*Node, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, "", fmt.Errorf("shadowtls: invalid link: %w", err)
	}
	if u.Hostname() == "" {
		return nil, "", fmt.Errorf("shadowtls: missing host")
	}
	n := &Node{
		Protocol: "shadowtls",
		Server:   u.Hostname(),
		Port:     portOr(u.Port(), 443),
		Extra:    map[string]string{"shadowtls-version": "3"},
		Security: Security{Type: "tls"},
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
		n.Extra["shadowtls-version"] = v
	}
	if sni := firstNonEmpty(q.Get("sni"), q.Get("peer")); sni != "" {
		n.Security.SNI = sni
	}
	if q.Get("insecure") == "1" || strings.EqualFold(q.Get("insecure"), "true") {
		n.Security.Insecure = true
	}
	if alpn := q.Get("alpn"); alpn != "" {
		n.Security.ALPN = splitALPN(alpn)
	}
	return n, u.Fragment, nil
}

func renderShadowTLS(n *Node) (string, error) {
	u := url.URL{Scheme: "shadowtls", User: url.User(n.Password), Host: net.JoinHostPort(n.Server, strconv.Itoa(n.Port))}
	q := u.Query()
	if v := n.Extra["shadowtls-version"]; v != "" {
		q.Set("version", v)
	}
	if n.Security.SNI != "" {
		q.Set("sni", n.Security.SNI)
	}
	if n.Security.Insecure {
		q.Set("insecure", "1")
	}
	if len(n.Security.ALPN) > 0 {
		q.Set("alpn", strings.Join(n.Security.ALPN, ","))
	}
	u.RawQuery = q.Encode()
	return u.String() + "#node", nil
}

func parseSingBoxShadowTLS(n *Node, m map[string]any) error {
	n.Protocol = "shadowtls"
	n.Password = asString(m["password"])
	if v := asString(m["version"]); v != "" {
		n.Extra["shadowtls-version"] = v
	}
	return nil
}

func renderSingBoxShadowTLS(m map[string]any, n *Node) error {
	if n.Password != "" {
		m["password"] = n.Password
	}
	m["version"] = intValue(n.Extra["shadowtls-version"], 3)
	return nil
}
