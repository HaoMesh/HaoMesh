package protocol

import (
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"nodehub/internal/domain"
)

// ClashDocument is the subset of a Mihomo/Clash config that the codec needs.
type ClashDocument struct {
	MixedPort     int              `yaml:"mixed-port,omitempty"`
	AllowLan      bool             `yaml:"allow-lan,omitempty"`
	Mode          string           `yaml:"mode,omitempty"`
	LogLevel      string           `yaml:"log-level,omitempty"`
	GeodataMode   bool             `yaml:"geodata-mode,omitempty"`
	GeoAutoUpdate bool             `yaml:"geo-auto-update,omitempty"`
	Proxies       []map[string]any `yaml:"proxies"`
	Rules         []string         `yaml:"rules,omitempty"`
}

// ParseClashConfig parses every proxy in a Clash/Mihomo config.
func ParseClashConfig(data []byte) ([]*domain.Node, []string, error) {
	var doc ClashDocument
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, nil, fmt.Errorf("parse clash yaml: %w", err)
	}
	nodes := make([]*domain.Node, 0, len(doc.Proxies))
	names := make([]string, 0, len(doc.Proxies))
	for i, raw := range doc.Proxies {
		node, name, err := ParseClashProxy(raw)
		if err != nil {
			return nil, nil, fmt.Errorf("proxy %d: %w", i, err)
		}
		nodes = append(nodes, node)
		names = append(names, name)
	}
	return nodes, names, nil
}

// ParseClashProxy converts one Clash proxy map to a canonical node. The proxy
// type is resolved through the codec registry; each protocol module owns its
// field extraction.
func ParseClashProxy(m map[string]any) (*domain.Node, string, error) {
	name := asString(m["name"])
	typ := strings.ToLower(asString(m["type"]))
	codec, ok := lookupCodecByClashType(typ)
	if !ok || codec.ParseClash == nil {
		return nil, "", fmt.Errorf("unsupported clash proxy type %q", typ)
	}
	n := &domain.Node{
		Server: asString(m["server"]),
		Port:   asInt(m["port"]),
		Extra:  map[string]string{},
	}
	if err := codec.ParseClash(n, m); err != nil {
		return nil, "", err
	}
	if n.Server == "" {
		return nil, "", fmt.Errorf("clash proxy %q: missing server", name)
	}
	if n.Port == 0 {
		if d, ok := domain.Lookup(n.Protocol); ok {
			n.Port = d.DefaultPort
		}
	}
	return n, name, nil
}

// RenderClashConfig renders nodes as a minimal Mihomo config that can be
// validated with `mihomo -t -f`.
func RenderClashConfig(nodes []*domain.Node) ([]byte, error) {
	proxies := make([]map[string]any, 0, len(nodes))
	for i, n := range nodes {
		m, err := RenderClashProxy(n, fmt.Sprintf("node-%d", i+1))
		if err != nil {
			return nil, err
		}
		proxies = append(proxies, m)
	}
	doc := map[string]any{
		"mixed-port":      7890,
		"allow-lan":       false,
		"mode":            "rule",
		"log-level":       "warning",
		"geodata-mode":    false,
		"geo-auto-update": false,
		"proxies":         proxies,
		"rules":           []string{"MATCH,DIRECT"},
	}
	return yaml.Marshal(doc)
}

// RenderClashProxy renders one node as a Clash proxy map. Protocol modules
// write their fields; the wrapper adds identity and preserves unknown parsed
// Clash scalars.
func RenderClashProxy(n *domain.Node, name string) (map[string]any, error) {
	codec, ok := lookupCodecByProtocol(n.Protocol)
	if !ok || codec.RenderClash == nil {
		return nil, fmt.Errorf("unsupported protocol %q for clash render", n.Protocol)
	}
	m := map[string]any{
		"name":   name,
		"server": n.Server,
		"port":   n.Port,
	}
	if err := codec.RenderClash(m, n); err != nil {
		return nil, err
	}
	// Preserve parsed unknown scalar fields.
	for k, v := range n.Extra {
		if strings.HasPrefix(k, "clash:") {
			m[strings.TrimPrefix(k, "clash:")] = scalarValue(v)
		}
	}
	return m, nil
}

func renderClashSecurity(m map[string]any, n *domain.Node) {
	if n.Security.Type == "reality" {
		m["tls"] = true
		if n.Security.SNI != "" {
			m["servername"] = n.Security.SNI
		}
		m["reality-opts"] = map[string]any{
			"public-key": n.Security.PublicKey,
			"short-id":   n.Security.ShortID,
		}
	} else if n.Security.Type == "tls" {
		m["tls"] = true
		if n.Security.SNI != "" {
			m["servername"] = n.Security.SNI
		}
	} else {
		m["tls"] = false
	}
	if len(n.Security.ALPN) > 0 {
		m["alpn"] = n.Security.ALPN
	}
	if n.Security.Insecure {
		m["skip-cert-verify"] = true
	}
	if n.Security.Fingerprint != "" {
		m["client-fingerprint"] = n.Security.Fingerprint
	}
}

func renderClashTransport(m map[string]any, n *domain.Node) {
	if n.Transport.Type == "" || n.Transport.Type == "tcp" {
		return
	}
	switch n.Transport.Type {
	case "ws":
		opts := map[string]any{}
		if n.Transport.Path != "" {
			opts["path"] = n.Transport.Path
		}
		if n.Transport.Host != "" {
			opts["headers"] = map[string]string{"Host": n.Transport.Host}
		}
		if len(opts) > 0 {
			m["ws-opts"] = opts
		}
	case "grpc":
		if n.Transport.ServiceName != "" {
			m["grpc-opts"] = map[string]any{"grpc-service-name": n.Transport.ServiceName}
		}
	case "h2":
		opts := map[string]any{}
		if n.Transport.Host != "" {
			opts["host"] = []string{n.Transport.Host}
		}
		if n.Transport.Path != "" {
			opts["path"] = n.Transport.Path
		}
		if len(opts) > 0 {
			m["h2-opts"] = opts
		}
	case "http":
		opts := map[string]any{}
		if n.Transport.Path != "" {
			opts["path"] = []string{n.Transport.Path}
		}
		if n.Transport.Host != "" {
			opts["headers"] = map[string][]string{"Host": {n.Transport.Host}}
		}
		if len(opts) > 0 {
			m["http-opts"] = opts
		}
	}
}

func clashTransport(m map[string]any) domain.Transport {
	network := strings.ToLower(asString(m["network"]))
	if network == "" {
		network = "tcp"
	}
	t := domain.Transport{Type: network}
	switch network {
	case "ws":
		opts := asMap(m["ws-opts"])
		t.Path = asString(opts["path"])
		headers := asStringMap(opts["headers"])
		t.Host = firstNonEmpty(headers["Host"], headers["host"])
	case "grpc":
		opts := asMap(m["grpc-opts"])
		t.ServiceName = asString(opts["grpc-service-name"])
	case "h2":
		opts := asMap(m["h2-opts"])
		hosts := asStringSlice(opts["host"])
		if len(hosts) > 0 {
			t.Host = hosts[0]
		}
		t.Path = asString(opts["path"])
	case "http":
		opts := asMap(m["http-opts"])
		paths := asStringSlice(opts["path"])
		if len(paths) > 0 {
			t.Path = paths[0]
		}
		headers := asStringMap(opts["headers"])
		t.Host = firstNonEmpty(headers["Host"], headers["host"])
	}
	return t
}

func clashSecurity(m map[string]any) domain.Security {
	s := domain.Security{}
	if reality := asMap(m["reality-opts"]); len(reality) > 0 {
		s.Type = "reality"
		s.PublicKey = asString(reality["public-key"])
		s.ShortID = asString(reality["short-id"])
	} else if asBool(m["tls"]) {
		s.Type = "tls"
	} else {
		s.Type = "none"
	}
	s.SNI = firstNonEmpty(asString(m["servername"]), asString(m["sni"]))
	s.Insecure = asBool(m["skip-cert-verify"])
	s.Fingerprint = asString(m["client-fingerprint"])
	return s
}

func addClashExtras(n *domain.Node, m map[string]any, known map[string]bool) {
	for k, v := range m {
		if known[k] {
			continue
		}
		switch v.(type) {
		case string, bool, int, int64, float64:
			n.Extra["clash:"+k] = asString(v)
		}
	}
}

func clashKnown(keys ...string) map[string]bool {
	out := make(map[string]bool, len(keys))
	for _, k := range keys {
		out[k] = true
	}
	return out
}

func asString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprint(t)
	}
}

func asInt(v any) int {
	switch t := v.(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	case string:
		i, _ := strconv.Atoi(t)
		return i
	default:
		return 0
	}
}

func asBool(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		t = strings.ToLower(strings.TrimSpace(t))
		return t == "true" || t == "1" || t == "yes"
	case int:
		return t != 0
	default:
		return false
	}
}

func asStringSlice(v any) []string {
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			out = append(out, asString(item))
		}
		return out
	default:
		return nil
	}
}

func asMap(v any) map[string]any {
	switch t := v.(type) {
	case map[string]any:
		return t
	case map[any]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[asString(k)] = val
		}
		return out
	default:
		return nil
	}
}

func asStringMap(v any) map[string]string {
	m := asMap(v)
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, val := range m {
		out[k] = asString(val)
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func setIfMap(m map[string]any, key, value string) {
	if value != "" {
		m[key] = value
	}
}

func scalarValue(s string) any {
	switch strings.ToLower(s) {
	case "true":
		return true
	case "false":
		return false
	}
	if i, err := strconv.Atoi(s); err == nil {
		return i
	}
	return s
}

func intValue(s string, def int) int {
	if s == "" {
		return def
	}
	i, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return i
}
