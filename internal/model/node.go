// Package model holds neutral data-transfer types shared by engines, delivery
// services and adapters. It must not import storage or protocol packages.
package model

import (
	"encoding/json"
	"fmt"

	"haomesh/internal/domain"
)

// ProbeNode carries the persisted canonical fields needed to render a node.
// Credentials live separately and never appear here.
type ProbeNode struct {
	ID            string
	Protocol      string
	Server        string
	Port          int
	TransportJSON string
	SecurityJSON  string
	MuxJSON       string
	ExtraJSON     string
	DisplayName   string
	Visibility    string
	TrustClass    string
	Tier          string
	TagKeys       []string
	MetricCountry string
	PrependNodeID string
	// Derived metrics used by share naming templates (nil when not measured).
	MetricLatencyMs     *int
	MetricFraudScore    *int
	MetricUnlockGranted *int
	MetricUnlockTotal   *int
}

// DomainNode builds the canonical node and decodes the persisted JSON fields.
func (p ProbeNode) DomainNode() (*domain.Node, error) {
	n := &domain.Node{
		Protocol: p.Protocol,
		Server:   p.Server,
		Port:     p.Port,
	}
	fields := []struct {
		name string
		raw  string
		dst  any
	}{
		{"transport", p.TransportJSON, &n.Transport},
		{"security", p.SecurityJSON, &n.Security},
		{"mux", p.MuxJSON, &n.Mux},
		{"extra", p.ExtraJSON, &n.Extra},
	}
	for _, f := range fields {
		if f.raw == "" {
			continue
		}
		if err := json.Unmarshal([]byte(f.raw), f.dst); err != nil {
			return nil, fmt.Errorf("probe node %s: decode %s json: %w", p.ID, f.name, err)
		}
	}
	n.Normalize()
	return n, nil
}
