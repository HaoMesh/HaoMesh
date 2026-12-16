package gateway

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"nodehub/internal/domain"
	"nodehub/internal/protocol"
)

// ChainSpec is the complete input for rendering one chained-proxy Mihomo config.
//
// Nodes are ordered entry -> relay -> exit and must already be resolved to one
// node per hop by the chain service. The renderer does not query the store and
// does not re-check eligibility or loops; callers must do both before calling.
//
// The rendered config has no inbound listener or authentication entry: P4 only
// compiles and validates the proxy topology, and a listener belongs to the P5
// gateway orchestrator.
type ChainSpec struct {
	// ChainID seeds stable proxy and group names. Names are derived from the
	// id (not the display name), so renaming a chain does not churn output.
	ChainID string
	// Nodes are entry, relay..., exit. Nil entries, empty endpoints, invalid
	// ports and fewer than two hops are rejected.
	Nodes []*domain.Node
}

const (
	chainMinHops = 2
	chainMaxHops = 8
)

type mihomoChainConfig struct {
	AllowLan    bool               `yaml:"allow-lan"`
	Mode        string             `yaml:"mode"`
	LogLevel    string             `yaml:"log-level"`
	Proxies     []map[string]any   `yaml:"proxies"`
	ProxyGroups []mihomoProxyGroup `yaml:"proxy-groups"`
	Rules       []string           `yaml:"rules"`
}

// RenderChain renders an ordered proxy chain as a Mihomo config.
//
// Hop 1 (entry) has no dialer-proxy. Hop N (N > 1) sets dialer-proxy to hop
// N-1, so traffic selected by the exit group traverses exit -> ... -> entry.
// A single select group contains only the exit proxy, and MATCH targets that
// group. Proxy names are stable across renders and include the chain id prefix
// and 1-based hop position.
//
// The function is pure and never logs. Errors name the bad hop, never a
// credential value.
func RenderChain(spec ChainSpec) ([]byte, error) {
	prefix, err := chainNamePrefix(spec.ChainID)
	if err != nil {
		return nil, err
	}
	if len(spec.Nodes) < chainMinHops || len(spec.Nodes) > chainMaxHops {
		return nil, fmt.Errorf("gateway: chain must have between %d and %d hops", chainMinHops, chainMaxHops)
	}

	names := make([]string, len(spec.Nodes))
	proxies := make([]map[string]any, len(spec.Nodes))
	for i, node := range spec.Nodes {
		if node == nil {
			return nil, fmt.Errorf("gateway: chain hop %d is nil", i+1)
		}
		if strings.TrimSpace(node.Protocol) == "" {
			return nil, fmt.Errorf("gateway: chain hop %d has an empty protocol", i+1)
		}
		if strings.TrimSpace(node.Server) == "" {
			return nil, fmt.Errorf("gateway: chain hop %d has an empty server", i+1)
		}
		if node.Port < 1 || node.Port > 65535 {
			return nil, fmt.Errorf("gateway: chain hop %d port %d is out of range 1-65535", i+1, node.Port)
		}

		name := prefix + "-hop-" + strconv.Itoa(i+1)
		proxy, err := protocol.RenderClashProxy(node, name)
		if err != nil {
			return nil, fmt.Errorf("gateway: chain hop %d proxy %q: %w", i+1, name, err)
		}
		hardenProxy(proxy, node, name)
		if i > 0 {
			// Traffic enters the exit proxy and is dialed through the previous
			// hop, producing exit -> ... -> entry at runtime.
			proxy["dialer-proxy"] = names[i-1]
		}
		names[i] = name
		proxies[i] = proxy
	}

	exit := names[len(names)-1]
	group := mihomoProxyGroup{
		Name:    prefix,
		Type:    string(StrategySelect),
		Proxies: []string{exit},
	}
	doc := mihomoChainConfig{
		AllowLan:    false,
		Mode:        "rule",
		LogLevel:    "warning",
		Proxies:     proxies,
		ProxyGroups: []mihomoProxyGroup{group},
		Rules:       []string{"MATCH," + prefix},
	}
	data, err := yaml.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("gateway: marshal chain config: %w", err)
	}
	return data, nil
}

// chainNamePrefix derives the stable, YAML-safe prefix for a chain's proxy and
// group names. It uses the first eight sanitized id characters so a UUID's
// hyphens do not consume the budget.
func chainNamePrefix(chainID string) (string, error) {
	clean := sanitizeNamePart(strings.ReplaceAll(strings.TrimSpace(chainID), "-", ""))
	if clean == "" {
		return "", errors.New("gateway: chain id is required")
	}
	if len(clean) > 8 {
		clean = clean[:8]
	}
	return "chain-" + clean, nil
}

// ChainGroupName returns the stable select-group name used by RenderChain and
// the route-aware gateway renderer. Callers can use it to query the controller.
func ChainGroupName(chainID string) (string, error) {
	return chainNamePrefix(chainID)
}
