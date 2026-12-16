package protocol

import (
	"fmt"
	"net/url"
)

func init() {
	registerCodec(&Codec{
		Protocol:      "trojan",
		Schemes:       []string{"trojan"},
		ClashTypes:    []string{"trojan"},
		KnownQuery:    trojanKnownQuery,
		Parse:         parseTrojan,
		Render:        renderTrojan,
		ParseClash:    parseClashTrojan,
		RenderClash:   renderClashTrojan,
		SingBoxType:   "trojan",
		SingBoxTypes:  []string{"trojan"},
		ParseSingBox:  parseSingBoxTrojan,
		RenderSingBox: renderSingBoxTrojan,
		V2RayTypes:    []string{"trojan"},
		ParseV2Ray:    parseV2RayTrojan,
	})
}

func trojanKnownQuery(key string) bool {
	switch key {
	case "security", "type", "pbk", "sid":
		return true
	}
	return false
}

func parseTrojan(raw, _ string) (*Node, string, error) {
	n, u, q, err := parseQueryNode(raw, "trojan", 443)
	if err != nil {
		return nil, "", err
	}
	if u.User == nil {
		return nil, "", fmt.Errorf("trojan: missing password")
	}
	n.Password = u.User.Username()
	if n.Password == "" {
		return nil, "", fmt.Errorf("trojan: missing password")
	}
	n.Security = Security{
		Type:        q.Get("security"),
		SNI:         q.Get("sni"),
		Fingerprint: q.Get("fp"),
		PublicKey:   q.Get("pbk"),
		ShortID:     q.Get("sid"),
		ALPN:        splitCSV(q.Get("alpn")),
	}
	if n.Security.Type == "" {
		n.Security.Type = "tls"
	}
	n.Transport = Transport{
		Type:        q.Get("type"),
		Path:        q.Get("path"),
		Host:        q.Get("host"),
		ServiceName: q.Get("serviceName"),
	}
	if n.Transport.Type == "" {
		n.Transport.Type = "tcp"
	}
	collectQueryExtras(n, q)
	return n, u.Fragment, nil
}

func renderTrojan(n *Node) (string, error) {
	q := url.Values{}
	q.Set("security", valueOr(n.Security.Type, "tls"))
	q.Set("type", valueOr(n.Transport.Type, "tcp"))
	return renderQueryNode(n, "trojan", url.User(n.Password), q)
}
