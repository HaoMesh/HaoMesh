package protocol

import (
	"fmt"
	"net/url"
)

func init() {
	registerCodec(&Codec{
		Protocol:      "anytls",
		Schemes:       []string{"anytls"},
		ClashTypes:    []string{"anytls"},
		Parse:         parseAnyTLS,
		Render:        renderAnyTLS,
		ParseClash:    parseClashAnyTLS,
		RenderClash:   renderClashAnyTLS,
		SingBoxType:   "anytls",
		SingBoxTypes:  []string{"anytls"},
		ParseSingBox:  parseSingBoxAnyTLS,
		RenderSingBox: renderSingBoxAnyTLS,
	})
}

func parseAnyTLS(raw, _ string) (*Node, string, error) {
	n, u, q, err := parseQueryNode(raw, "anytls", 443)
	if err != nil {
		return nil, "", err
	}
	if u.User == nil {
		return nil, "", fmt.Errorf("anytls: missing password")
	}
	n.Password = u.User.Username()
	if n.Password == "" {
		return nil, "", fmt.Errorf("anytls: missing password")
	}
	n.Security = Security{
		Type:        "tls",
		SNI:         q.Get("sni"),
		Fingerprint: q.Get("fp"),
		ALPN:        splitCSV(q.Get("alpn")),
		Insecure:    isTrue(q.Get("insecure")),
	}
	collectQueryExtras(n, q)
	return n, u.Fragment, nil
}

func renderAnyTLS(n *Node) (string, error) {
	return renderQueryNode(n, "anytls", url.User(n.Password), url.Values{})
}
