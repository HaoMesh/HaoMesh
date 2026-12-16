package protocol

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// parseQueryNode builds the common part of a query-style share link. Protocol
// modules add credentials, security, transport and extras on top.
func parseQueryNode(raw, protocol string, defaultPort int) (*Node, *url.URL, url.Values, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, nil, nil, err
	}
	if u.Hostname() == "" {
		return nil, nil, nil, fmt.Errorf("%s: missing host", protocol)
	}
	q := u.Query()
	n := &Node{
		Protocol: protocol,
		Server:   u.Hostname(),
		Port:     portOr(u.Port(), defaultPort),
		Extra:    map[string]string{},
	}
	return n, u, q, nil
}

// collectQueryExtras preserves query parameters the protocol does not
// canonicalize, so re-rendering does not silently lose provider options.
func collectQueryExtras(n *Node, q url.Values) {
	for k, vals := range q {
		if isKnownQuery(n.Protocol, k) || len(vals) == 0 {
			continue
		}
		n.Extra[k] = vals[0]
	}
}

// renderQueryNode applies the fields shared by query-style links and builds
// the final URL. Protocol modules provide the scheme, userinfo and their
// protocol-specific query defaults.
func renderQueryNode(n *Node, scheme string, user *url.Userinfo, q url.Values) (string, error) {
	setIf(q, "sni", n.Security.SNI)
	if n.Security.Fingerprint != "" {
		q.Set("fp", n.Security.Fingerprint)
	}
	if len(n.Security.ALPN) > 0 {
		q.Set("alpn", strings.Join(n.Security.ALPN, ","))
	}
	if n.Security.Insecure {
		q.Set("insecure", "1")
	}
	if n.Security.PublicKey != "" {
		q.Set("pbk", n.Security.PublicKey)
	}
	if n.Security.ShortID != "" {
		q.Set("sid", n.Security.ShortID)
	}
	setIf(q, "path", n.Transport.Path)
	setIf(q, "host", n.Transport.Host)
	setIf(q, "serviceName", n.Transport.ServiceName)
	for k, v := range n.Extra {
		q.Set(k, v)
	}
	u := &url.URL{
		Scheme:   scheme,
		User:     user,
		Host:     net.JoinHostPort(n.Server, strconv.Itoa(n.Port)),
		RawQuery: q.Encode(),
		Fragment: "node",
	}
	return u.String(), nil
}
