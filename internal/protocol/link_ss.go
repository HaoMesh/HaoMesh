package protocol

import (
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

func init() {
	registerCodec(&Codec{
		Protocol:      "ss",
		Schemes:       []string{"ss"},
		ClashTypes:    []string{"ss"},
		Parse:         parseSS,
		Render:        renderSS,
		ParseClash:    parseClashSS,
		RenderClash:   renderClashSS,
		SingBoxType:   "shadowsocks",
		SingBoxTypes:  []string{"shadowsocks"},
		ParseSingBox:  parseSingBoxSS,
		RenderSingBox: renderSingBoxSS,
		V2RayTypes:    []string{"shadowsocks"},
		ParseV2Ray:    parseV2RaySS,
	})
}

func parseSS(raw, _ string) (*Node, string, error) {
	u, err := url.Parse(raw)
	if err == nil && u.Hostname() != "" && u.User != nil {
		user := u.User.Username()
		pass, hasPass := u.User.Password()
		method := ""
		if hasPass {
			method = user
		} else {
			decoded, decErr := decodeBase64(user)
			if decErr != nil {
				return nil, "", fmt.Errorf("ss: invalid userinfo: %w", decErr)
			}
			m, p, ok := strings.Cut(string(decoded), ":")
			if !ok {
				return nil, "", fmt.Errorf("ss: userinfo is not method:password")
			}
			method, pass = m, p
		}
		n := &Node{
			Protocol: "ss",
			Server:   u.Hostname(),
			Port:     portOr(u.Port(), 8388),
			Method:   method,
			Password: pass,
			Extra:    map[string]string{},
		}
		if plugin := u.Query().Get("plugin"); plugin != "" {
			n.Extra["plugin"] = plugin
		}
		return n, u.Fragment, nil
	}

	// Legacy: ss://BASE64(method:password@host:port)
	body := strings.TrimPrefix(raw, "ss://")
	if i := strings.IndexAny(body, "?#"); i >= 0 {
		body = body[:i]
	}
	decoded, decErr := decodeBase64(body)
	if decErr != nil {
		return nil, "", fmt.Errorf("ss: invalid payload: %w", decErr)
	}
	at := strings.LastIndex(string(decoded), "@")
	if at < 0 {
		return nil, "", fmt.Errorf("ss: missing @")
	}
	cred, hostport := string(decoded[:at]), string(decoded[at+1:])
	method, pass, ok := strings.Cut(cred, ":")
	if !ok {
		return nil, "", fmt.Errorf("ss: credentials are not method:password")
	}
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		return nil, "", fmt.Errorf("ss: invalid endpoint: %w", err)
	}
	return &Node{
		Protocol: "ss",
		Server:   host,
		Port:     portOr(port, 8388),
		Method:   method,
		Password: pass,
		Extra:    map[string]string{},
	}, "", nil
}

func renderSS(n *Node) (string, error) {
	cred := base64.RawURLEncoding.EncodeToString([]byte(n.Method + ":" + n.Password))
	link := "ss://" + cred + "@" + net.JoinHostPort(n.Server, strconv.Itoa(n.Port))
	if plugin := n.Extra["plugin"]; plugin != "" {
		link += "?plugin=" + url.QueryEscape(plugin)
	}
	return link + "#node", nil
}
