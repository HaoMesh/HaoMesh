package protocol

import (
	"encoding/json"
	"fmt"
	"strings"

	"nodehub/internal/domain"
)

// V2RayDocument is the subset of a V2Ray client config that the codec needs.
type V2RayDocument struct {
	Outbounds []map[string]any `json:"outbounds"`
}

// ParseV2RayEntries parses outbounds from a V2Ray JSON config. Infrastructure
// outbounds (freedom/blackhole/dns) and outbounds without settings are skipped;
// unsupported proxy protocols are returned as errors so ingest can record them
// instead of silently dropping the raw payload.
func ParseV2RayEntries(data []byte) []ParsedEntry {
	var doc V2RayDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return []ParsedEntry{{Err: fmt.Errorf("parse v2ray json: %w", err)}}
	}
	out := make([]ParsedEntry, 0, len(doc.Outbounds))
	for _, raw := range doc.Outbounds {
		typ := strings.ToLower(asString(raw["protocol"]))
		switch typ {
		case "freedom", "blackhole", "dns":
			continue
		}
		if len(asMap(raw["settings"])) == 0 {
			continue
		}
		node, tag, err := ParseV2RayOutbound(raw)
		out = append(out, ParsedEntry{Node: node, Name: tag, Raw: raw, Err: err})
	}
	return out
}

// ParseV2RayOutbound converts one V2Ray outbound map to a canonical node.
// Protocol modules own settings extraction (including server/port); the
// wrapper applies shared transport/security/extras and validates identity.
func ParseV2RayOutbound(m map[string]any) (*domain.Node, string, error) {
	typ := strings.ToLower(asString(m["protocol"]))
	tag := asString(m["tag"])
	codec, ok := lookupCodecByV2RayProtocol(typ)
	if !ok || codec.ParseV2Ray == nil {
		return nil, tag, fmt.Errorf("unsupported v2ray outbound protocol %q", typ)
	}
	n := &domain.Node{Extra: map[string]string{}}
	if err := codec.ParseV2Ray(n, m); err != nil {
		return nil, tag, err
	}
	n.Transport = v2rayTransport(m)
	n.Security = v2raySecurity(m)
	addV2RayExtras(n, asMap(m["settings"]), m)
	if n.Server == "" {
		return nil, tag, fmt.Errorf("v2ray %s outbound %q: missing server address", typ, tag)
	}
	if n.Port == 0 {
		if d, ok := domain.Lookup(n.Protocol); ok {
			n.Port = d.DefaultPort
		}
	}
	return n, tag, nil
}

func v2rayTransport(m map[string]any) domain.Transport {
	stream := asMap(m["streamSettings"])
	network := strings.ToLower(asString(stream["network"]))
	if network == "" {
		return domain.Transport{}
	}
	t := domain.Transport{Type: network}
	switch network {
	case "ws":
		ws := asMap(stream["wsSettings"])
		t.Path = asString(ws["path"])
		headers := asStringMap(ws["headers"])
		t.Host = firstNonEmpty(headers["Host"], headers["host"])
	case "grpc":
		t.ServiceName = asString(asMap(stream["grpcSettings"])["serviceName"])
	case "h2", "http":
		h2 := asMap(stream["h2Settings"])
		if hosts := asStringSlice(h2["host"]); len(hosts) > 0 {
			t.Host = hosts[0]
		} else {
			t.Host = asString(h2["host"])
		}
		t.Path = asString(h2["path"])
	}
	return t
}

func v2raySecurity(m map[string]any) domain.Security {
	stream := asMap(m["streamSettings"])
	typ := strings.ToLower(asString(stream["security"]))
	s := domain.Security{Type: typ}

	tls := asMap(stream["tlsSettings"])
	s.SNI = asString(tls["serverName"])
	s.ALPN = asStringSlice(tls["alpn"])
	s.Insecure = asBool(tls["allowInsecure"])
	s.Fingerprint = asString(tls["fingerprint"])

	if typ == "reality" {
		reality := asMap(stream["realitySettings"])
		if s.SNI == "" {
			s.SNI = asString(reality["serverName"])
		}
		if s.Fingerprint == "" {
			s.Fingerprint = asString(reality["fingerprint"])
		}
		s.PublicKey = asString(reality["publicKey"])
		s.ShortID = asString(reality["shortId"])
	}
	return s
}

// addV2RayExtras preserves unknown scalar settings/stream fields under the
// "v2ray:" prefix. Nested unknown values are skipped; they are recoverable
// from ParsedEntry.Raw.
func addV2RayExtras(n *domain.Node, settings, outbound map[string]any) {
	knownSettings := map[string]bool{"vnext": true, "servers": true}
	for k, v := range settings {
		if knownSettings[k] || !isScalarJSON(v) {
			continue
		}
		n.Extra["v2ray:"+k] = asString(v)
	}
	knownStream := map[string]bool{
		"network": true, "security": true, "tlsSettings": true,
		"realitySettings": true, "wsSettings": true, "grpcSettings": true,
		"h2Settings": true, "httpSettings": true, "sockopt": true,
	}
	for k, v := range asMap(outbound["streamSettings"]) {
		if knownStream[k] || !isScalarJSON(v) {
			continue
		}
		n.Extra["v2ray:"+k] = asString(v)
	}
}

func v2rayFirstMap(v any) map[string]any {
	switch t := v.(type) {
	case []any:
		if len(t) > 0 {
			return asMap(t[0])
		}
	case []map[string]any:
		if len(t) > 0 {
			return t[0]
		}
	}
	return nil
}

func isScalarJSON(v any) bool {
	switch v.(type) {
	case string, bool, int, int64, float64:
		return true
	default:
		return false
	}
}
