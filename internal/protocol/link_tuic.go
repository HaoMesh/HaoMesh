package protocol

import (
	"fmt"
	"net/url"
)

func init() {
	registerCodec(&Codec{
		Protocol:      "tuic",
		Schemes:       []string{"tuic"},
		ClashTypes:    []string{"tuic"},
		KnownQuery:    tuicKnownQuery,
		Parse:         parseTUIC,
		Render:        renderTUIC,
		ParseClash:    parseClashTUIC,
		RenderClash:   renderClashTUIC,
		SingBoxType:   "tuic",
		SingBoxTypes:  []string{"tuic"},
		ParseSingBox:  parseSingBoxTUIC,
		RenderSingBox: renderSingBoxTUIC,
	})
}

func tuicKnownQuery(key string) bool {
	switch key {
	case "congestion_control", "udp_relay_mode", "disable_sni", "heartbeat":
		return true
	}
	return false
}

func parseTUIC(raw, _ string) (*Node, string, error) {
	n, u, q, err := parseQueryNode(raw, "tuic", 443)
	if err != nil {
		return nil, "", err
	}
	if u.User == nil {
		return nil, "", fmt.Errorf("tuic: missing uuid or password")
	}
	n.UUID = u.User.Username()
	n.Password, _ = u.User.Password()
	if n.UUID == "" || n.Password == "" {
		return nil, "", fmt.Errorf("tuic: missing uuid or password")
	}
	n.Security = Security{
		Type:     "tls",
		SNI:      q.Get("sni"),
		ALPN:     splitCSV(q.Get("alpn")),
		Insecure: isTrue(q.Get("insecure")),
	}
	for _, k := range []string{"congestion_control", "udp_relay_mode", "disable_sni", "heartbeat"} {
		if v := q.Get(k); v != "" {
			n.Extra[k] = v
		}
	}
	collectQueryExtras(n, q)
	return n, u.Fragment, nil
}

func renderTUIC(n *Node) (string, error) {
	return renderQueryNode(n, "tuic", url.UserPassword(n.UUID, n.Password), url.Values{})
}
