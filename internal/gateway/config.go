// Package gateway compiles NodeHub output resources into data-plane engine
// configuration.
//
// The current slice is a pure Mihomo renderer: it turns one pool Spec into a
// complete YAML config with an authenticated mixed HTTP/SOCKS inbound, but it
// does not start listeners, supervise processes, validate with the engine or
// persist config versions. Those lifecycle concerns are described in README.md
// and belong to the P5 gateway orchestrator.
//
// RenderMihomo is side-effect free and never logs. All errors describe the bad
// field, never the credential value, so callers may safely log the error.
package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"nodehub/internal/domain"
	"nodehub/internal/protocol"
)

// Strategy is a Mihomo proxy-group strategy accepted by the gateway renderer.
// It is the engine-level subset, not the P4 pool strategy vocabulary. The
// future gateway orchestrator maps pool strategies onto these values.
type Strategy string

const (
	StrategySelect      Strategy = "select"
	StrategyURLTest     Strategy = "url-test"
	StrategyFallback    Strategy = "fallback"
	StrategyLoadBalance Strategy = "load-balance"
)

const (
	// DefaultHealthCheckURL is used by url-test, fallback and load-balance
	// groups. It is a small, cache-friendly endpoint suitable for latency
	// checks.
	DefaultHealthCheckURL = "https://www.gstatic.com/generate_204"
	// DefaultHealthCheckIntervalSeconds is the group health-check interval.
	DefaultHealthCheckIntervalSeconds = 300
)

// Spec is the complete input for rendering one authenticated Mihomo gateway.
//
// Nodes are expected to be the already-scoped members of a P4 pool: the
// renderer does not query the store and does not re-check trust or visibility.
// MinTrustClass is carried as metadata for the P5 route-rule layer; it is
// validated but intentionally not written into the Mihomo YAML, which has no
// equivalent field.
type Spec struct {
	// PoolName becomes the proxy-group name and the MATCH target.
	PoolName string
	// ListenAddr is rendered as Mihomo bind-address. It must be an IP address
	// (for example 127.0.0.1 or 0.0.0.0) or "*".
	ListenAddr string
	// ListenPort is rendered as mixed-port for the HTTP/SOCKS inbound.
	ListenPort int
	// Username and Password are rendered as a single authentication entry.
	// They must be non-empty, control-character free and colon free.
	Username string
	Password string
	// Nodes are rendered in a stable, content-derived order. Nil entries,
	// empty endpoints and exact duplicates are rejected.
	Nodes []*domain.Node
	// Strategy selects the Mihomo proxy-group type.
	Strategy Strategy
	// LBStrategy is optional and only applies when Strategy == StrategyLoadBalance.
	// Allowed values: "" (Mihomo default), "consistent-hashing", "round-robin",
	// "sticky-sessions".
	LBStrategy string
	// Tolerance is optional and only rendered when Strategy == StrategyURLTest
	// and Tolerance > 0.
	Tolerance int
	// Rules are optional Mihomo rules (for example
	// "DOMAIN-SUFFIX,example.com,DIRECT"). They are emitted in order before
	// the final MATCH rule.
	Rules []string
	// Hosts is an optional hostname -> IP override map emitted as the
	// top-level Mihomo "hosts" mapping. Hostnames must be lowercase DNS names
	// without wildcards; values must be IPv4/IPv6 literals. A nil or empty map
	// omits the key entirely, preserving the default document.
	Hosts map[string]string
	// MinTrustClass is optional metadata ("T0".."T4") recording the minimum
	// trust the pool was allowed to select. It is not rendered.
	MinTrustClass string
}

// RenderMihomo renders one authenticated Mihomo gateway config.
//
// The returned document contains:
//
//   - mixed-port and bind-address for the HTTP/SOCKS inbound
//   - authentication with a single username:password entry
//   - allow-lan: false
//   - mode: rule
//   - one proxy per node, rendered with protocol.RenderClashProxy
//   - one proxy group using spec.Strategy
//   - optional caller rules followed by MATCH,<pool>
//
// The function is pure: it does not mutate the nodes, read the environment or
// write files. It returns YAML only and never logs credentials.
func RenderMihomo(spec Spec) ([]byte, error) {
	if err := validateSpec(spec); err != nil {
		return nil, err
	}
	nodes, err := prepareNodes(spec.Nodes)
	if err != nil {
		return nil, err
	}
	if err := validateRules(spec.Rules); err != nil {
		return nil, err
	}
	hosts, err := prepareHosts(spec.Hosts)
	if err != nil {
		return nil, err
	}

	names := make([]string, len(nodes))
	proxies := make([]map[string]any, len(nodes))
	for i, node := range nodes {
		names[i] = node.name
		proxies[i] = node.proxy
		if node.name == spec.PoolName {
			return nil, fmt.Errorf("gateway: pool name %q collides with a generated proxy name", spec.PoolName)
		}
	}

	group := mihomoProxyGroup{
		Name:    spec.PoolName,
		Type:    string(spec.Strategy),
		Proxies: names,
	}
	switch spec.Strategy {
	case StrategyURLTest, StrategyFallback, StrategyLoadBalance:
		group.URL = DefaultHealthCheckURL
		group.Interval = DefaultHealthCheckIntervalSeconds
	}
	switch spec.Strategy {
	case StrategyURLTest:
		if spec.Tolerance > 0 {
			group.Tolerance = spec.Tolerance
		}
	case StrategyLoadBalance:
		if spec.LBStrategy != "" {
			group.Strategy = spec.LBStrategy
		}
	}

	rules := make([]string, 0, len(spec.Rules)+1)
	rules = append(rules, spec.Rules...)
	rules = append(rules, "MATCH,"+spec.PoolName)

	doc := mihomoConfig{
		MixedPort:      spec.ListenPort,
		BindAddress:    spec.ListenAddr,
		AllowLan:       false,
		Mode:           "rule",
		LogLevel:       "warning",
		Authentication: []string{spec.Username + ":" + spec.Password},
		Hosts:          hosts,
		Proxies:        proxies,
		ProxyGroups:    []mihomoProxyGroup{group},
		Rules:          rules,
	}
	data, err := yaml.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("gateway: marshal mihomo config: %w", err)
	}
	return data, nil
}

type mihomoConfig struct {
	MixedPort      int                `yaml:"mixed-port"`
	BindAddress    string             `yaml:"bind-address"`
	AllowLan       bool               `yaml:"allow-lan"`
	Mode           string             `yaml:"mode"`
	LogLevel       string             `yaml:"log-level"`
	Authentication []string           `yaml:"authentication"`
	Hosts          *yaml.Node         `yaml:"hosts,omitempty"`
	Proxies        []map[string]any   `yaml:"proxies"`
	ProxyGroups    []mihomoProxyGroup `yaml:"proxy-groups"`
	Rules          []string           `yaml:"rules"`
}

type mihomoProxyGroup struct {
	Name      string   `yaml:"name"`
	Type      string   `yaml:"type"`
	URL       string   `yaml:"url,omitempty"`
	Interval  int      `yaml:"interval,omitempty"`
	Strategy  string   `yaml:"strategy,omitempty"`
	Tolerance int      `yaml:"tolerance,omitempty"`
	Proxies   []string `yaml:"proxies"`
}

type preparedNode struct {
	name  string
	proxy map[string]any
}

func validateSpec(spec Spec) error {
	if err := validatePoolName(spec.PoolName); err != nil {
		return err
	}
	switch spec.Strategy {
	case StrategySelect, StrategyURLTest, StrategyFallback, StrategyLoadBalance:
	case "":
		return errors.New("gateway: strategy is required")
	default:
		return fmt.Errorf("gateway: invalid strategy %q (want select, url-test, fallback or load-balance)", spec.Strategy)
	}
	if spec.LBStrategy != "" && !validLBStrategy(spec.LBStrategy) {
		return fmt.Errorf("gateway: invalid load-balance strategy %q (want consistent-hashing, round-robin or sticky-sessions)", spec.LBStrategy)
	}
	if err := validateListen(spec.ListenAddr, spec.ListenPort); err != nil {
		return err
	}
	if err := validateCredential("username", spec.Username); err != nil {
		return err
	}
	if err := validateCredential("password", spec.Password); err != nil {
		return err
	}
	if spec.MinTrustClass != "" && !validTrustClass(spec.MinTrustClass) {
		return fmt.Errorf("gateway: invalid min trust class %q (want T0..T4)", spec.MinTrustClass)
	}
	return nil
}

func validLBStrategy(s string) bool {
	switch s {
	case "", "consistent-hashing", "round-robin", "sticky-sessions":
		return true
	default:
		return false
	}
}

func validatePoolName(name string) error {
	if name == "" {
		return errors.New("gateway: pool name is required")
	}
	if strings.TrimSpace(name) != name {
		return errors.New("gateway: pool name must not have leading or trailing whitespace")
	}
	if strings.ContainsAny(name, ",\r\n") {
		return errors.New("gateway: pool name must not contain ',', CR or LF")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return errors.New("gateway: pool name must not contain control characters")
		}
	}
	return nil
}

func validateListen(addr string, port int) error {
	if addr == "" {
		return errors.New("gateway: listen address is required")
	}
	if strings.TrimSpace(addr) != addr {
		return errors.New("gateway: listen address must not have leading or trailing whitespace")
	}
	if addr != "*" && net.ParseIP(addr) == nil {
		return fmt.Errorf("gateway: listen address %q must be an IP address or \"*\"", addr)
	}
	if port < 1 || port > 65535 {
		return fmt.Errorf("gateway: listen port %d is out of range 1-65535", port)
	}
	return nil
}

// validateCredential checks values that are folded into a single
// "username:password" YAML scalar. It deliberately never echoes the value.
func validateCredential(field, value string) error {
	if value == "" {
		return fmt.Errorf("gateway: authentication %s is required", field)
	}
	if strings.TrimSpace(value) != value {
		return fmt.Errorf("gateway: authentication %s must not have leading or trailing whitespace", field)
	}
	for _, r := range value {
		if unicode.IsControl(r) || r == 0x2028 || r == 0x2029 {
			return fmt.Errorf("gateway: authentication %s must not contain control characters", field)
		}
		if r == ':' {
			return fmt.Errorf("gateway: authentication %s must not contain ':'", field)
		}
	}
	return nil
}

func validateRules(rules []string) error {
	for i, rule := range rules {
		if rule == "" || strings.TrimSpace(rule) != rule {
			return fmt.Errorf("gateway: rule %d is empty or has surrounding whitespace", i)
		}
		if strings.ContainsAny(rule, "\r\n") {
			return fmt.Errorf("gateway: rule %d must be a single line", i)
		}
		parts := strings.Split(rule, ",")
		if len(parts) < 2 {
			return fmt.Errorf("gateway: rule %d must contain a type and a payload", i)
		}
		if strings.EqualFold(parts[0], "MATCH") {
			return fmt.Errorf("gateway: rule %d must not be MATCH; MATCH is appended automatically", i)
		}
		for _, part := range parts {
			if strings.TrimSpace(part) == "" {
				return fmt.Errorf("gateway: rule %d has an empty field", i)
			}
		}
	}
	return nil
}

// prepareHosts validates and renders the top-level hosts mapping. Keys are
// sorted before building a yaml.Node so the output is byte-stable regardless
// of Go map iteration order. An empty map returns nil, which omitempty drops.
func prepareHosts(hosts map[string]string) (*yaml.Node, error) {
	if len(hosts) == 0 {
		return nil, nil
	}
	names := make([]string, 0, len(hosts))
	for name := range hosts {
		if err := validateHostKey(name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	sort.Strings(names)

	node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, name := range names {
		parsed := net.ParseIP(hosts[name])
		if parsed == nil {
			return nil, fmt.Errorf("gateway: host %q has invalid IP %q", name, hosts[name])
		}
		node.Content = append(node.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: parsed.String()},
		)
	}
	return node, nil
}

func validateHostKey(name string) error {
	if name == "" {
		return errors.New("gateway: host hostname is required")
	}
	if name != strings.ToLower(name) {
		return fmt.Errorf("gateway: host %q must be lowercase", name)
	}
	if strings.TrimSpace(name) != name {
		return fmt.Errorf("gateway: host %q must not have surrounding whitespace", name)
	}
	if len(name) > 253 {
		return fmt.Errorf("gateway: host %q exceeds 253 bytes", name)
	}
	if strings.HasSuffix(name, ".") || strings.Contains(name, "*") {
		return fmt.Errorf("gateway: host %q must not use a trailing dot or wildcard", name)
	}
	for _, label := range strings.Split(name, ".") {
		if label == "" || len(label) > 63 {
			return fmt.Errorf("gateway: host %q has an invalid label", name)
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			allowed := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-'
			if !allowed {
				return fmt.Errorf("gateway: host %q has an invalid character", name)
			}
			if c == '-' && (i == 0 || i == len(label)-1) {
				return fmt.Errorf("gateway: host %q has a label starting or ending with '-'", name)
			}
		}
	}
	return nil
}

func validTrustClass(s string) bool {
	switch s {
	case "T0", "T1", "T2", "T3", "T4":
		return true
	default:
		return false
	}
}

type stagedNode struct {
	node      *domain.Node
	canonical string
	base      string
}

func prepareNodes(nodes []*domain.Node) ([]preparedNode, error) {
	if len(nodes) == 0 {
		return nil, errors.New("gateway: at least one node is required")
	}
	staged := make([]stagedNode, 0, len(nodes))
	seen := make(map[string]int, len(nodes))
	for i, node := range nodes {
		if node == nil {
			return nil, fmt.Errorf("gateway: node %d is nil", i)
		}
		if strings.TrimSpace(node.Protocol) == "" {
			return nil, fmt.Errorf("gateway: node %d has an empty protocol", i)
		}
		if strings.TrimSpace(node.Server) == "" {
			return nil, fmt.Errorf("gateway: node %d has an empty server", i)
		}
		if node.Port < 1 || node.Port > 65535 {
			return nil, fmt.Errorf("gateway: node %d port %d is out of range 1-65535", i, node.Port)
		}
		canonical, err := json.Marshal(node)
		if err != nil {
			return nil, fmt.Errorf("gateway: node %d: canonicalize: %w", i, err)
		}
		if first, duplicate := seen[string(canonical)]; duplicate {
			return nil, fmt.Errorf("gateway: duplicate proxy name %q (nodes %d and %d are identical)", baseProxyName(node), first, i)
		}
		seen[string(canonical)] = i
		staged = append(staged, stagedNode{
			node:      node,
			canonical: string(canonical),
			base:      baseProxyName(node),
		})
	}

	// Sort before suffix assignment so collision suffixes are deterministic
	// and independent of the order in which P4 returns pool members.
	sort.SliceStable(staged, func(i, j int) bool {
		return staged[i].canonical < staged[j].canonical
	})
	counts := make(map[string]int, len(staged))
	prepared := make([]preparedNode, 0, len(staged))
	for _, item := range staged {
		counts[item.base]++
		name := item.base
		if counts[item.base] > 1 {
			name = fmt.Sprintf("%s-%d", item.base, counts[item.base])
		}
		proxy, err := protocol.RenderClashProxy(item.node, name)
		if err != nil {
			return nil, fmt.Errorf("gateway: proxy %q: %w", name, err)
		}
		hardenProxy(proxy, item.node, name)
		prepared = append(prepared, preparedNode{name: name, proxy: proxy})
	}

	sort.SliceStable(prepared, func(i, j int) bool {
		return prepared[i].name < prepared[j].name
	})
	for i := 1; i < len(prepared); i++ {
		if prepared[i].name == prepared[i-1].name {
			return nil, fmt.Errorf("gateway: duplicate proxy name %q", prepared[i].name)
		}
	}
	return prepared, nil
}

// nameIdentity is the non-secret subset used to derive a proxy name. Node
// credentials are deliberately excluded so a name cannot become an offline
// fingerprint of a password or UUID. Nodes that share this identity are
// disambiguated with deterministic numeric suffixes.
type nameIdentity struct {
	Protocol  string           `json:"protocol"`
	Server    string           `json:"server"`
	Port      int              `json:"port"`
	Method    string           `json:"method,omitempty"`
	Flow      string           `json:"flow,omitempty"`
	Transport domain.Transport `json:"transport"`
	Security  domain.Security  `json:"security"`
	Mux       domain.Mux       `json:"mux"`
}

func baseProxyName(node *domain.Node) string {
	identity, _ := json.Marshal(nameIdentity{
		Protocol:  node.Protocol,
		Server:    node.Server,
		Port:      node.Port,
		Method:    node.Method,
		Flow:      node.Flow,
		Transport: node.Transport,
		Security:  node.Security,
		Mux:       node.Mux,
	})
	sum := sha256.Sum256(identity)
	digest := hex.EncodeToString(sum[:])[:8]

	proto := sanitizeNamePart(node.Protocol)
	if proto == "" {
		proto = "node"
	}
	host := sanitizeNamePart(node.Server)
	if host == "" {
		host = "unknown"
	}
	return fmt.Sprintf("%s-%s-%d-%s", proto, host, node.Port, digest)
}

// sanitizeNamePart keeps proxy names readable and safe for YAML/proxy-group
// references by restricting them to ASCII letters, digits, '.', '_' and '-'.
func sanitizeNamePart(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	b.Grow(len(s))
	lastDash := false
	for _, r := range s {
		allowed := (r >= 'a' && r <= 'z') ||
			(r >= '0' && r <= '9') ||
			r == '.' || r == '_' || r == '-'
		if allowed {
			b.WriteRune(r)
			lastDash = r == '-'
			continue
		}
		if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-.")
}

// hardenProxy pins the fields that determine the proxy's identity and must not
// be overridden by preserved "clash:*" extras from an untrusted source.
func hardenProxy(m map[string]any, node *domain.Node, name string) {
	m["name"] = name
	m["server"] = node.Server
	m["port"] = node.Port
	if d, ok := domain.Lookup(strings.ToLower(node.Protocol)); ok && d.MihomoType != "" {
		m["type"] = d.MihomoType
	}
}
