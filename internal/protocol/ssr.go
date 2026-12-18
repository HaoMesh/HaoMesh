package protocol

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

func init() {
	registerCodec(&Codec{
		Protocol:    "ssr",
		Schemes:     []string{"ssr"},
		ClashTypes:  []string{"ssr"},
		Parse:       parseSSR,
		Render:      renderSSR,
		ParseClash:  parseClashSSR,
		RenderClash: renderClashSSR,
	})
}

func parseSSR(raw, _ string) (*Node, string, error) {
	body := strings.TrimPrefix(raw, "ssr://")
	if i := strings.IndexByte(body, '#'); i >= 0 {
		body = body[:i]
	}
	decoded, err := decodeBase64(body)
	if err != nil {
		return nil, "", fmt.Errorf("ssr: invalid base64 payload: %w", err)
	}
	main, query, _ := strings.Cut(string(decoded), "/?")
	parts := strings.Split(main, ":")
	if len(parts) < 6 {
		return nil, "", fmt.Errorf("ssr: payload must be host:port:protocol:method:obfs:password")
	}
	host, portText, proto, method, obfs := parts[0], parts[1], parts[2], parts[3], parts[4]
	password, err := decodeBase64(parts[5])
	if err != nil {
		return nil, "", fmt.Errorf("ssr: invalid password: %w", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port <= 0 || port > 65535 {
		return nil, "", fmt.Errorf("ssr: invalid port %q", portText)
	}
	n := &Node{
		Protocol: "ssr",
		Server:   host,
		Port:     port,
		Method:   method,
		Password: string(password),
		Extra:    map[string]string{"ssr-protocol": proto, "ssr-obfs": obfs},
	}
	name := ""
	if query != "" {
		values, _ := url.ParseQuery(query)
		if protoParam := decodeBase64String(values.Get("protoparam")); protoParam != "" {
			n.Extra["ssr-protocol-param"] = protoParam
		}
		if obfsParam := decodeBase64String(values.Get("obfsparam")); obfsParam != "" {
			n.Extra["ssr-obfs-param"] = obfsParam
		}
		name = decodeBase64String(values.Get("remarks"))
	}
	return n, name, nil
}

func renderSSR(n *Node) (string, error) {
	password := base64.RawURLEncoding.EncodeToString([]byte(n.Password))
	main := fmt.Sprintf("%s:%d:%s:%s:%s:%s", n.Server, n.Port,
		valueOr(n.Extra["ssr-protocol"], "origin"), valueOr(n.Method, "none"),
		valueOr(n.Extra["ssr-obfs"], "plain"), password)
	values := url.Values{}
	if v := n.Extra["ssr-protocol-param"]; v != "" {
		values.Set("protoparam", base64.RawURLEncoding.EncodeToString([]byte(v)))
	}
	if v := n.Extra["ssr-obfs-param"]; v != "" {
		values.Set("obfsparam", base64.RawURLEncoding.EncodeToString([]byte(v)))
	}
	link := "ssr://" + base64.RawURLEncoding.EncodeToString([]byte(main+"/?"+values.Encode()))
	return link + "#node", nil
}

func parseClashSSR(n *Node, m map[string]any) error {
	n.Protocol = "ssr"
	n.Method = asString(m["cipher"])
	n.Password = asString(m["password"])
	if v := asString(m["protocol"]); v != "" {
		n.Extra["ssr-protocol"] = v
	}
	if v := asString(m["protocol-param"]); v != "" {
		n.Extra["ssr-protocol-param"] = v
	}
	if v := asString(m["obfs"]); v != "" {
		n.Extra["ssr-obfs"] = v
	}
	if v := asString(m["obfs-param"]); v != "" {
		n.Extra["ssr-obfs-param"] = v
	}
	addClashExtras(n, m, clashKnown(
		"name", "type", "server", "port", "cipher", "password",
		"protocol", "protocol-param", "obfs", "obfs-param",
	))
	return nil
}

func renderClashSSR(m map[string]any, n *Node) error {
	m["type"] = "ssr"
	m["cipher"] = n.Method
	m["password"] = n.Password
	m["protocol"] = valueOr(n.Extra["ssr-protocol"], "origin")
	if v := n.Extra["ssr-protocol-param"]; v != "" {
		m["protocol-param"] = v
	}
	m["obfs"] = valueOr(n.Extra["ssr-obfs"], "plain")
	if v := n.Extra["ssr-obfs-param"]; v != "" {
		m["obfs-param"] = v
	}
	return nil
}

func decodeBase64String(value string) string {
	if value == "" {
		return ""
	}
	decoded, err := decodeBase64(value)
	if err != nil {
		return ""
	}
	return string(decoded)
}
