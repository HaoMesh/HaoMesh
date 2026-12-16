package chain

import (
	"context"
	"fmt"
	"sort"
	"time"

	"haomesh/internal/model"
	"haomesh/internal/tenancy"
)

// HopHealth is the control-plane health view of one resolved chain hop. It
// uses the latest recorded probe result and the node tier; it does not perform
// an active end-to-end chain probe.
type HopHealth struct {
	Position    int
	Role        string
	Expression  string
	NodeID      string
	NodeName    string
	Server      string
	Port        int
	TrustClass  string
	Tier        string
	Status      string
	ProbeOK     *bool
	LastProbeAt *time.Time
	LatencyMS   *int
	ErrorCode   string
}

// ChainHealth is the aggregate health of a chain. Status is the worst hop
// status: unhealthy > unknown > degraded > healthy.
type ChainHealth struct {
	ChainID    string
	Name       string
	Status     string
	TrustClass string
	Hops       []HopHealth
}

// Health resolves the chain without decrypting node credentials and combines
// each selected node's latest probe result with its tier. This is a
// control-plane view, not an active chain traversal.
func (s *Service) Health(ctx context.Context, ch *model.Chain) (*ChainHealth, error) {
	if s == nil || s.nodes == nil {
		return nil, fmt.Errorf("chain: store is not configured")
	}
	if ch == nil {
		return nil, fmt.Errorf("chain: nil chain")
	}
	scope := tenancy.Scope{TenantID: ch.TenantID}
	hops := append([]model.ChainHop(nil), ch.Hops...)
	sort.SliceStable(hops, func(i, j int) bool { return hops[i].Position < hops[j].Position })

	out := &ChainHealth{ChainID: ch.ID, Name: ch.Name, Hops: make([]HopHealth, 0, len(hops))}
	classes := make([]string, 0, len(hops))
	seen := make(map[string]int, len(hops))
	statuses := make([]string, 0, len(hops))
	for _, hop := range hops {
		meta, err := s.nodes.ResolveNode(ctx, scope, hop.SelectorExpression)
		if err != nil {
			return nil, err
		}
		if meta == nil {
			return nil, fmt.Errorf("chain hop %d: %w", hop.Position, ErrEmptyHop)
		}
		if first, duplicate := seen[meta.ID]; duplicate {
			return nil, fmt.Errorf("chain hop %d selects the same node as hop %d: %w", hop.Position, first, ErrLoop)
		}
		seen[meta.ID] = hop.Position
		classes = append(classes, meta.TrustClass)

		h := HopHealth{
			Position: hop.Position, Role: hop.Role, Expression: hop.SelectorExpression,
			NodeID: meta.ID, NodeName: meta.DisplayName, Server: meta.Server, Port: meta.Port,
			TrustClass: meta.TrustClass, Tier: meta.Tier,
		}
		results, err := s.nodes.ListProbeResults(ctx, scope, meta.ID, 1)
		if err != nil {
			return nil, err
		}
		h.Status = hopStatus(meta.Tier, results)
		if len(results) > 0 {
			r := results[0]
			ok := r.OK
			at := r.ProbedAt
			h.ProbeOK = &ok
			h.LastProbeAt = &at
			h.LatencyMS = r.LatencyMS
			h.ErrorCode = r.ErrorCode
		}
		statuses = append(statuses, h.Status)
		out.Hops = append(out.Hops, h)
	}
	out.TrustClass = WorstTrust(classes)
	out.Status = aggregateHopStatus(statuses)
	return out, nil
}

func hopStatus(tier string, results []model.ProbeResult) string {
	if tier == "dead" || tier == "archived" {
		return "unhealthy"
	}
	if len(results) == 0 {
		return "unknown"
	}
	if !results[0].OK {
		return "unhealthy"
	}
	switch tier {
	case "core", "good":
		return "healthy"
	case "probation", "flaky":
		return "degraded"
	default:
		return "unknown"
	}
}

func aggregateHopStatus(statuses []string) string {
	rank := map[string]int{"healthy": 0, "degraded": 1, "unknown": 2, "unhealthy": 3}
	worst := "healthy"
	for _, status := range statuses {
		if rank[status] > rank[worst] {
			worst = status
		}
	}
	return worst
}
