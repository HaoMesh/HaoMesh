package protocol

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"haomesh/internal/domain"
)

type SingBoxDocument struct {
	Log       map[string]any   `json:"log,omitempty"`
	Outbounds []map[string]any `json:"outbounds"`
	Route     map[string]any   `json:"route,omitempty"`
}

// ParseSingBoxConfig parses outbounds from a sing-box config. Infrastructure
// outbounds (direct/block/dns/selector/urltest) are skipped; unknown types are
// returned as errors so ingest can record them.
func ParseSingBoxConfig(data []byte) ([]*domain.Node, []string, error) {
	var doc SingBoxDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, nil, fmt.Errorf("parse sing-box json: %w", err)
	}
	nodes := make([]*domain.Node, 0, len(doc.Outbounds))
	tags := make([]string, 0, len(doc.Outbounds))
	for i, raw := range doc.Outbounds {
		typ := strings.ToLower(asString(raw["type"]))
		switch typ {
		case "direct", "block", "dns", "selector", "urltest":
			continue
		}
		node, tag, err := ParseSingBoxOutbound(raw)
		if err != nil {
			return nil, nil, fmt.Errorf("outbound %d: %w", i, err)
		}
		nodes = append(nodes, node)
		tags = append(tags, tag)
	}
	return nodes, tags, nil
}

// ParseSingBoxOutbound converts one sing-box outbound map to a canonical node.
// Protocol modules extract their own fields; this wrapper applies the shared
// TLS/transport/multiplex representation and validates identity fields.
func ParseSingBoxOutbound(m map[string]any) (*domain.Node, string, error) {
	typ := strings.ToLower(asString(m["type"]))
	tag := asString(m["tag"])
	codec, ok := lookupCodecBySingBoxType(typ)
	if !ok || codec.ParseSingBox == nil {
		return nil, "", fmt.Errorf("unsupported sing-box outbound type %q", typ)
	}
	n := &domain.Node{
		Server: asString(m["server"]),
		Port:   asInt(m["server_port"]),
		Extra:  map[string]string{},
	}
	if err := codec.ParseSingBox(n, m); err != nil {
		return nil, "", err
	}
	n.Security = singBoxSecurity(m)
	if (n.Protocol == "http" || n.Protocol == "socks5" || n.Protocol == "ss") && n.Security.Type == "none" {
		n.Security = domain.Security{}
	}
	n.Transport = singBoxTransport(m)
	if mux := asMap(m["multiplex"]); len(mux) > 0 {
		n.Mux = domain.Mux{
			Enabled:    asBool(mux["enabled"]),
			Protocol:   asString(mux["protocol"]),
			MaxStreams: asInt(mux["max_streams"]),
		}
	}
	addSingBoxExtras(n, m, singBoxKnown(
		"type", "tag", "server", "server_port", "username", "password", "version",
		"method", "plugin", "plugin_opts", "uuid", "security", "alter_id",
		"flow", "packet_encoding", "global_padding", "authenticated_length",
		"obfs", "up_mbps", "down_mbps", "server_ports", "hop_interval",
		"congestion_control", "udp_relay_mode", "heartbeat",
		"zero_rtt_handshake", "udp_over_stream",
		"idle_session_check_interval", "idle_session_timeout", "min_idle_session",
		"client_metadata", "tls", "transport", "multiplex",
	))
	if n.Server == "" {
		return nil, "", fmt.Errorf("sing-box outbound %q: missing server", tag)
	}
	if n.Port == 0 {
		if d, ok := domain.Lookup(n.Protocol); ok {
			n.Port = d.DefaultPort
		}
	}
	return n, tag, nil
}

// RenderSingBoxConfig renders nodes as a minimal sing-box config that can be
// validated with `sing-box check`.
func RenderSingBoxConfig(nodes []*domain.Node) ([]byte, error) {
	outbounds := []map[string]any{{"type": "direct", "tag": "direct"}}
	for i, n := range nodes {
		out, err := RenderSingBoxOutbound(n, fmt.Sprintf("node-%d", i+1))
		if err != nil {
			return nil, err
		}
		outbounds = append(outbounds, out)
	}
	doc := map[string]any{
		"log":       map[string]any{"level": "warn"},
		"outbounds": outbounds,
		"route": map[string]any{
			"rules": []any{},
			"final": "direct",
		},
	}
	return json.MarshalIndent(doc, "", "  ")
}

// RenderSingBoxOutbound renders one node as a sing-box outbound map. Protocol
// modules write their fields; this wrapper adds identity, TLS/transport/
// multiplex and preserves unknown parsed fields.
func RenderSingBoxOutbound(n *domain.Node, tag string) (map[string]any, error) {
	codec, ok := lookupCodecByProtocol(n.Protocol)
	if !ok || codec.RenderSingBox == nil || codec.SingBoxType == "" {
		return nil, fmt.Errorf("unsupported protocol %q for sing-box render", n.Protocol)
	}
	m := map[string]any{
		"type":        codec.SingBoxType,
		"tag":         tag,
		"server":      n.Server,
		"server_port": n.Port,
	}
	if err := codec.RenderSingBox(m, n); err != nil {
		return nil, err
	}
	if tls := renderSingBoxTLS(n); len(tls) > 0 {
		m["tls"] = tls
	}
	if tr := renderSingBoxTransport(n); len(tr) > 0 {
		m["transport"] = tr
	}
	if n.Mux.Enabled {
		m["multiplex"] = map[string]any{
			"enabled":     true,
			"protocol":    valueOr(n.Mux.Protocol, "smux"),
			"max_streams": n.Mux.MaxStreams,
		}
	}
	for k, v := range n.Extra {
		if strings.HasPrefix(k, "singbox:") {
			m[strings.TrimPrefix(k, "singbox:")] = scalarValue(v)
		}
	}
	return m, nil
}

func singBoxSecurity(m map[string]any) domain.Security {
	tls := asMap(m["tls"])
	s := domain.Security{}
	if reality := asMap(tls["reality"]); asBool(reality["enabled"]) {
		s.Type = "reality"
		s.PublicKey = asString(reality["public_key"])
		s.ShortID = asString(reality["short_id"])
	} else if asBool(tls["enabled"]) {
		s.Type = "tls"
	} else {
		s.Type = "none"
	}
	s.SNI = asString(tls["server_name"])
	s.Insecure = asBool(tls["insecure"])
	s.ALPN = asStringSlice(tls["alpn"])
	if utls := asMap(tls["utls"]); asBool(utls["enabled"]) {
		s.Fingerprint = asString(utls["fingerprint"])
	}
	return s
}

func singBoxTransport(m map[string]any) domain.Transport {
	tr := asMap(m["transport"])
	typ := strings.ToLower(asString(tr["type"]))
	if typ == "" {
		return domain.Transport{}
	}
	t := domain.Transport{Type: typ}
	switch typ {
	case "ws":
		t.Path = asString(tr["path"])
		headers := asStringMap(tr["headers"])
		t.Host = firstNonEmpty(headers["Host"], headers["host"])
	case "grpc":
		t.ServiceName = asString(tr["service_name"])
	case "http", "httpupgrade":
		hosts := asStringSlice(tr["host"])
		if len(hosts) > 0 {
			t.Host = hosts[0]
		}
		t.Path = asString(tr["path"])
	}
	return t
}

func renderSingBoxTLS(n *domain.Node) map[string]any {
	if n.Security.Type == "" || n.Security.Type == "none" {
		return nil
	}
	tls := map[string]any{"enabled": true}
	if n.Security.SNI != "" {
		tls["server_name"] = n.Security.SNI
	}
	if n.Security.Insecure {
		tls["insecure"] = true
	}
	if len(n.Security.ALPN) > 0 {
		tls["alpn"] = n.Security.ALPN
	}
	if n.Security.Fingerprint != "" {
		tls["utls"] = map[string]any{"enabled": true, "fingerprint": n.Security.Fingerprint}
	}
	if n.Security.Type == "reality" {
		tls["reality"] = map[string]any{
			"enabled":    true,
			"public_key": n.Security.PublicKey,
			"short_id":   n.Security.ShortID,
		}
	}
	return tls
}

func renderSingBoxTransport(n *domain.Node) map[string]any {
	if n.Transport.Type == "" || n.Transport.Type == "tcp" {
		return nil
	}
	switch n.Transport.Type {
	case "ws":
		tr := map[string]any{"type": "ws"}
		if n.Transport.Path != "" {
			tr["path"] = n.Transport.Path
		}
		if n.Transport.Host != "" {
			tr["headers"] = map[string]string{"Host": n.Transport.Host}
		}
		return tr
	case "grpc":
		tr := map[string]any{"type": "grpc"}
		if n.Transport.ServiceName != "" {
			tr["service_name"] = n.Transport.ServiceName
		}
		return tr
	case "http", "h2":
		tr := map[string]any{"type": "http"}
		if n.Transport.Host != "" {
			tr["host"] = []string{n.Transport.Host}
		}
		if n.Transport.Path != "" {
			tr["path"] = n.Transport.Path
		}
		return tr
	case "httpupgrade":
		tr := map[string]any{"type": "httpupgrade"}
		if n.Transport.Host != "" {
			tr["host"] = n.Transport.Host
		}
		if n.Transport.Path != "" {
			tr["path"] = n.Transport.Path
		}
		return tr
	default:
		return nil
	}
}

func addSingBoxExtras(n *domain.Node, m map[string]any, known map[string]bool) {
	for k, v := range m {
		if known[k] {
			continue
		}
		switch v.(type) {
		case string, bool, int, int64, float64:
			n.Extra["singbox:"+k] = asString(v)
		}
	}
}

func singBoxKnown(keys ...string) map[string]bool {
	out := make(map[string]bool, len(keys))
	for _, k := range keys {
		out[k] = true
	}
	return out
}

func pluginOptsString(v string) string {
	var opts map[string]any
	if err := json.Unmarshal([]byte(v), &opts); err != nil {
		return v
	}
	parts := make([]string, 0, len(opts))
	for k, val := range opts {
		parts = append(parts, k+"="+asString(val))
	}
	return strings.Join(parts, ";")
}

func durationValue(v string) string {
	if v == "" {
		return v
	}
	if strings.ContainsAny(v, "smh") {
		return v
	}
	return v + "s"
}

func durationSeconds(v string) string {
	if v == "" {
		return v
	}
	if strings.HasSuffix(v, "s") {
		if _, err := strconv.Atoi(strings.TrimSuffix(v, "s")); err == nil {
			return strings.TrimSuffix(v, "s")
		}
	}
	return v
}
