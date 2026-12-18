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
		Protocol:      "naive",
		Schemes:       []string{"naive+https", "naive+quic"},
		Parse:         parseNaive,
		Render:        renderNaive,
		SingBoxType:   "naive",
		SingBoxTypes:  []string{"naive"},
		ParseSingBox:  parseSingBoxNaive,
		RenderSingBox: renderSingBoxNaive,
	})
}

func parseNaive(raw, _ string) (*Node, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, "", fmt.Errorf("naive: invalid link: %w", err)
	}
	if u.Hostname() == "" {
		return nil, "", fmt.Errorf("naive: missing host")
	}
	n := &Node{
		Protocol: "naive",
		Server:   u.Hostname(),
		Port:     portOr(u.Port(), 443),
		Extra:    map[string]string{"naive-scheme": strings.ToLower(u.Scheme)},
		Security: Security{Type: "tls"},
	}
	if u.User != nil {
		n.Username = u.User.Username()
		if password, ok := u.User.Password(); ok {
			n.Password = password
		}
	}
	q := u.Query()
	if sni := firstNonEmpty(q.Get("sni"), q.Get("peer")); sni != "" {
		n.Security.SNI = sni
	}
	if q.Get("insecure") == "1" || strings.EqualFold(q.Get("insecure"), "true") {
		n.Security.Insecure = true
	}
	return n, u.Fragment, nil
}

func renderNaive(n *Node) (string, error) {
	scheme := strings.ToLower(n.Extra["naive-scheme"])
	if scheme != "naive+quic" {
		scheme = "naive+https"
	}
	u := url.URL{Scheme: scheme, User: url.UserPassword(n.Username, n.Password), Host: net.JoinHostPort(n.Server, strconv.Itoa(n.Port))}
	q := u.Query()
	if n.Security.SNI != "" {
		q.Set("sni", n.Security.SNI)
	}
	if n.Security.Insecure {
		q.Set("insecure", "1")
	}
	u.RawQuery = q.Encode()
	return u.String() + "#node", nil
}

func parseSingBoxNaive(n *Node, m map[string]any) error {
	n.Protocol = "naive"
	n.Username = asString(m["username"])
	n.Password = asString(m["password"])
	return nil
}

func renderSingBoxNaive(m map[string]any, n *Node) error {
	if n.Username != "" {
		m["username"] = n.Username
	}
	if n.Password != "" {
		m["password"] = n.Password
	}
	return nil
}
