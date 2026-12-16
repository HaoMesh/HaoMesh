package protocol

import (
	"fmt"
	"net/url"
)

func init() {
	registerCodec(&Codec{
		Protocol:      "vless",
		Schemes:       []string{"vless"},
		ClashTypes:    []string{"vless"},
		KnownQuery:    vlessKnownQuery,
		Parse:         parseVLESS,
		Render:        renderVLESS,
		ParseClash:    parseClashVLESS,
		RenderClash:   renderClashVLESS,
		SingBoxType:   "vless",
		SingBoxTypes:  []string{"vless"},
		ParseSingBox:  parseSingBoxVLESS,
		RenderSingBox: renderSingBoxVLESS,
		V2RayTypes:    []string{"vless"},
		ParseV2Ray:    parseV2RayVLESS,
	})
}

func vlessKnownQuery(key string) bool {
	switch key {
	case "encryption", "security", "type", "flow", "pbk", "sid", "headerType":
		return true
	}
	return false
}

func parseVLESS(raw, _ string) (*Node, string, error) {
	n, u, q, err := parseQueryNode(raw, "vless", 443)
	if err != nil {
		return nil, "", err
	}
	if u.User == nil {
		return nil, "", fmt.Errorf("vless: missing uuid")
	}
	n.UUID = u.User.Username()
	if n.UUID == "" {
		return nil, "", fmt.Errorf("vless: missing uuid")
	}
	n.Flow = q.Get("flow")
	n.Security = Security{
		Type:        q.Get("security"),
		SNI:         q.Get("sni"),
		Fingerprint: q.Get("fp"),
		PublicKey:   q.Get("pbk"),
		ShortID:     q.Get("sid"),
		ALPN:        splitCSV(q.Get("alpn")),
	}
	if n.Security.Type == "" {
		n.Security.Type = "none"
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
	n.Extra["encryption"] = valueOr(q.Get("encryption"), "none")
	if v := q.Get("headerType"); v != "" {
		n.Extra["headerType"] = v
	}
	collectQueryExtras(n, q)
	return n, u.Fragment, nil
}

func renderVLESS(n *Node) (string, error) {
	q := url.Values{}
	q.Set("encryption", valueOr(n.Extra["encryption"], "none"))
	q.Set("security", valueOr(n.Security.Type, "none"))
	q.Set("type", valueOr(n.Transport.Type, "tcp"))
	if n.Flow != "" {
		q.Set("flow", n.Flow)
	}
	return renderQueryNode(n, "vless", url.User(n.UUID), q)
}
