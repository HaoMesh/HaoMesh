package protocol

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

func init() {
	registerCodec(&Codec{
		Protocol:      "vmess",
		Schemes:       []string{"vmess"},
		ClashTypes:    []string{"vmess"},
		Parse:         parseVMess,
		Render:        renderVMess,
		ParseClash:    parseClashVMess,
		RenderClash:   renderClashVMess,
		SingBoxType:   "vmess",
		SingBoxTypes:  []string{"vmess"},
		ParseSingBox:  parseSingBoxVMess,
		RenderSingBox: renderSingBoxVMess,
		V2RayTypes:    []string{"vmess"},
		ParseV2Ray:    parseV2RayVMess,
	})
}

func parseVMess(raw, _ string) (*Node, string, error) {
	body := strings.TrimPrefix(raw, "vmess://")
	if i := strings.IndexAny(body, "?#"); i >= 0 {
		body = body[:i]
	}
	decoded, err := decodeBase64(body)
	if err != nil {
		return nil, "", fmt.Errorf("vmess: invalid base64: %w", err)
	}
	var m map[string]any
	if err := json.Unmarshal(decoded, &m); err != nil {
		return nil, "", fmt.Errorf("vmess: invalid json: %w", err)
	}
	get := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := m[k]; ok && v != nil {
				return fmt.Sprint(v)
			}
		}
		return ""
	}
	n := &Node{
		Protocol: "vmess",
		Server:   get("add"),
		Port:     portOr(get("port"), 443),
		UUID:     get("id"),
		Transport: Transport{
			Type: strings.ToLower(get("net")),
			Host: get("host"),
			Path: get("path"),
		},
		Security: Security{
			Type:        strings.ToLower(get("tls")),
			SNI:         get("sni"),
			Fingerprint: get("fp"),
			ALPN:        splitCSV(get("alpn")),
		},
		Extra: map[string]string{},
	}
	if n.Server == "" || n.UUID == "" {
		return nil, "", fmt.Errorf("vmess: missing add or id")
	}
	if n.Transport.Type == "" {
		n.Transport.Type = "tcp"
	}
	if n.Security.Type == "" {
		n.Security.Type = "none"
	}
	if aid := get("aid"); aid != "" {
		n.Extra["alterId"] = aid
	}
	if scy := get("scy"); scy != "" {
		n.Extra["cipher"] = scy
	}
	if headerType := get("type"); headerType != "" {
		n.Extra["headerType"] = headerType
	}
	for k, v := range m {
		if isVMessKnown(k) {
			continue
		}
		n.Extra[k] = fmt.Sprint(v)
	}
	return n, get("ps"), nil
}

func renderVMess(n *Node) (string, error) {
	m := map[string]any{
		"v":    "2",
		"ps":   "node",
		"add":  n.Server,
		"port": strconv.Itoa(n.Port),
		"id":   n.UUID,
		"net":  valueOr(n.Transport.Type, "tcp"),
		"host": n.Transport.Host,
		"path": n.Transport.Path,
		"tls":  valueOr(n.Security.Type, "none"),
		"sni":  n.Security.SNI,
		"fp":   n.Security.Fingerprint,
		"alpn": strings.Join(n.Security.ALPN, ","),
	}
	if v := n.Extra["alterId"]; v != "" {
		m["aid"] = v
	}
	if v := n.Extra["cipher"]; v != "" {
		m["scy"] = v
	}
	if v := n.Extra["headerType"]; v != "" {
		m["type"] = v
	}
	for k, v := range n.Extra {
		if isVMessKnown(k) {
			continue
		}
		m[k] = v
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	return "vmess://" + base64.StdEncoding.EncodeToString(b), nil
}
