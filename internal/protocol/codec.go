package protocol

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Parse detects the scheme and returns a canonical node plus the display name.
// Protocol-specific work lives in the registered LinkCodec; this function only
// validates the link envelope and dispatches. It must never panic on malformed
// input.
func Parse(raw string) (*Node, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, "", fmt.Errorf("empty link")
	}
	scheme, _, ok := strings.Cut(raw, "://")
	if !ok {
		return nil, "", fmt.Errorf("missing scheme")
	}
	codec, ok := lookupCodecByScheme(scheme)
	if !ok {
		return nil, "", fmt.Errorf("unsupported scheme %q", scheme)
	}
	return codec.Parse(raw, strings.ToLower(scheme))
}

// Render turns a canonical node back into a share link. The display name is
// intentionally fixed; it does not participate in identity.
func Render(n *Node) (string, error) {
	codec, ok := lookupCodecByProtocol(n.Protocol)
	if !ok {
		return "", fmt.Errorf("unsupported protocol %q", n.Protocol)
	}
	return codec.Render(n)
}

func isVMessKnown(k string) bool {
	switch k {
	case "v", "ps", "add", "port", "id", "aid", "scy", "net", "type", "host", "path", "tls", "sni", "alpn", "fp":
		return true
	default:
		return false
	}
}

func decodeBase64(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "-", "+")
	s = strings.ReplaceAll(s, "_", "/")
	if m := len(s) % 4; m != 0 {
		s += strings.Repeat("=", 4-m)
	}
	return base64.StdEncoding.DecodeString(s)
}

func portOr(s string, def int) int {
	if s == "" {
		return def
	}
	p, err := strconv.Atoi(s)
	if err != nil || p < 1 || p > 65535 {
		return def
	}
	return p
}

func splitCSV(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.Split(s, ",")
}

func isTrue(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return s == "1" || s == "true" || s == "yes"
}

func valueOr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func setIf(q url.Values, key, value string) {
	if value != "" {
		q.Set(key, value)
	}
}
