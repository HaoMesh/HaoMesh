package protocol

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
)

func init() {
	registerCodec(&Codec{
		Protocol:   "http",
		Schemes:    []string{"http"},
		ClashTypes: []string{"http"},
		Parse: func(raw, _ string) (*Node, string, error) {
			return parseSimple(raw, "http", 80)
		},
		Render:        func(n *Node) (string, error) { return renderSimple(n), nil },
		ParseClash:    parseClashHTTP,
		RenderClash:   renderClashHTTP,
		SingBoxType:   "http",
		SingBoxTypes:  []string{"http"},
		ParseSingBox:  parseSingBoxHTTP,
		RenderSingBox: renderSingBoxHTTP,
		V2RayTypes:    []string{"http"},
		ParseV2Ray:    parseV2RayHTTP,
	})
	registerCodec(&Codec{
		Protocol: "https",
		Schemes:  []string{"https"},
		Parse: func(raw, _ string) (*Node, string, error) {
			return parseSimple(raw, "https", 443)
		},
		Render:        func(n *Node) (string, error) { return renderSimple(n), nil },
		ParseClash:    parseClashHTTP,
		RenderClash:   renderClashHTTP,
		SingBoxType:   "http",
		ParseSingBox:  parseSingBoxHTTP,
		RenderSingBox: renderSingBoxHTTP,
	})
}

func parseSimple(raw, protocol string, defaultPort int) (*Node, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, "", err
	}
	if u.Hostname() == "" {
		return nil, "", fmt.Errorf("%s: missing host", protocol)
	}
	n := &Node{
		Protocol: protocol,
		Server:   u.Hostname(),
		Port:     portOr(u.Port(), defaultPort),
		Extra:    map[string]string{},
	}
	if u.User != nil {
		n.Username = u.User.Username()
		n.Password, _ = u.User.Password()
	}
	if protocol == "http" || protocol == "https" {
		q := u.Query()
		if sni := firstNonEmpty(q.Get("sni"), q.Get("servername"), q.Get("peer")); sni != "" {
			n.Security.SNI = sni
		}
		if isTrue(q.Get("insecure")) || isTrue(q.Get("allowInsecure")) || isTrue(q.Get("allow_insecure")) {
			n.Security.Insecure = true
		}
		if protocol == "https" {
			n.Security.Type = "tls"
		}
	}
	return n, u.Fragment, nil
}

func renderSimple(n *Node) string {
	u := &url.URL{
		Scheme:   n.Protocol,
		Host:     net.JoinHostPort(n.Server, strconv.Itoa(n.Port)),
		Fragment: "node",
	}
	if n.Username != "" {
		u.User = url.UserPassword(n.Username, n.Password)
	}
	if n.Protocol == "http" || n.Protocol == "https" {
		q := url.Values{}
		if n.Security.SNI != "" {
			q.Set("sni", n.Security.SNI)
		}
		if n.Security.Insecure {
			q.Set("insecure", "1")
		}
		u.RawQuery = q.Encode()
	}
	return u.String()
}
