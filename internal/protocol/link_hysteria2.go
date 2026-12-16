package protocol

import (
	"fmt"
	"net/url"
)

func init() {
	registerCodec(&Codec{
		Protocol:      "hysteria2",
		Schemes:       []string{"hysteria2", "hy2"},
		ClashTypes:    []string{"hysteria2"},
		KnownQuery:    hysteria2KnownQuery,
		Parse:         parseHysteria2,
		Render:        renderHysteria2,
		ParseClash:    parseClashHysteria2,
		RenderClash:   renderClashHysteria2,
		SingBoxType:   "hysteria2",
		SingBoxTypes:  []string{"hysteria2"},
		ParseSingBox:  parseSingBoxHysteria2,
		RenderSingBox: renderSingBoxHysteria2,
	})
}

func hysteria2KnownQuery(key string) bool {
	switch key {
	case "obfs", "obfs-password", "pinSHA256", "up", "down", "ports":
		return true
	}
	return false
}

func parseHysteria2(raw, _ string) (*Node, string, error) {
	n, u, q, err := parseQueryNode(raw, "hysteria2", 443)
	if err != nil {
		return nil, "", err
	}
	if u.User == nil {
		return nil, "", fmt.Errorf("hysteria2: missing password")
	}
	n.Password = u.User.Username()
	if n.Password == "" {
		return nil, "", fmt.Errorf("hysteria2: missing password")
	}
	n.Security = Security{
		Type:     "tls",
		SNI:      q.Get("sni"),
		ALPN:     splitCSV(q.Get("alpn")),
		Insecure: isTrue(q.Get("insecure")),
	}
	for _, k := range []string{"obfs", "obfs-password", "pinSHA256", "up", "down", "ports"} {
		if v := q.Get(k); v != "" {
			n.Extra[k] = v
		}
	}
	collectQueryExtras(n, q)
	return n, u.Fragment, nil
}

func renderHysteria2(n *Node) (string, error) {
	return renderQueryNode(n, "hysteria2", url.User(n.Password), url.Values{})
}
