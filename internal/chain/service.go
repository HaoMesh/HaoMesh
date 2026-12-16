// Package chain resolves an ordered proxy chain to concrete canonical nodes
// and renders it as a Mihomo config using dialer-proxy links.
//
// A chain is 2-8 hops. Each hop carries a selector expression; the service
// resolves exactly one eligible node per hop, rejects the same node appearing
// in more than one hop as a loop, opens the encrypted node credentials, and
// derives the chain trust as the worst class among the selected nodes.
//
// Selector membership is never stored. Node credentials are opened just in
// time and are never logged, returned in metadata or embedded in errors.
package chain

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"nodehub/internal/credential"
	"nodehub/internal/domain"
	"nodehub/internal/gateway"
	"nodehub/internal/model"
	"nodehub/internal/tenancy"
)

var (
	// ErrEmptyHop means a hop selector matched no renderable node.
	ErrEmptyHop = errors.New("chain: hop matched no renderable node")
	// ErrLoop means the same node was selected for more than one hop.
	ErrLoop = errors.New("chain: duplicate node selected across hops")
	// ErrUnresolvable means a selected node could not be rendered safely, for
	// example because its credential envelope is missing or invalid.
	ErrUnresolvable = errors.New("chain: hop node is not renderable")
	// ErrNotConfigured is returned when the node-secret box is unavailable.
	ErrNotConfigured = errors.New("chain: node secret key is not configured")
)

// Resolver is the chain resolution port used by delivery services.
type Resolver interface {
	Resolve(ctx context.Context, ch *model.Chain) (*Resolution, error)
}

var _ Resolver = (*Service)(nil)

// RecordStore manages chain records.
type RecordStore interface {
	List(ctx context.Context, scope tenancy.Scope) ([]model.Chain, error)
	Create(ctx context.Context, scope tenancy.Scope, in model.CreateChainInput) (*model.Chain, error)
	Get(ctx context.Context, scope tenancy.Scope, id string) (*model.Chain, error)
	Update(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateChainInput) (*model.Chain, error)
	Delete(ctx context.Context, scope tenancy.Scope, id string) error
	LatestProbe(ctx context.Context, scope tenancy.Scope, chainID string) (*model.ChainProbeRequest, error)
	CreateProbe(ctx context.Context, scope tenancy.Scope, chainID, testURL string) (*model.ChainProbeRequest, error)
}

// NodeResolver resolves selector expressions and probe history. The store
// adapter is wired by the composition root; the chain package keeps store
// model types but not a store handle.
type NodeResolver interface {
	ResolveNode(ctx context.Context, scope tenancy.Scope, expression string) (*model.ProbeNode, error)
	ListProbeResults(ctx context.Context, scope tenancy.Scope, nodeID string, limit int) ([]model.ProbeResult, error)
}

// ResolvedHop is one hop with its selected node and non-secret metadata.
type ResolvedHop struct {
	Position   int
	Role       string
	Expression string
	Node       *domain.Node
	Meta       model.ProbeNode
}

// Resolution is a fully resolved chain: one node per hop and the derived
// chain trust.
type Resolution struct {
	Hops       []ResolvedHop
	TrustClass string
}

// PreviewHop is the non-secret description of one resolved hop.
type PreviewHop struct {
	Position   int
	Role       string
	Expression string
	NodeID     string
	NodeName   string
	Server     string
	Port       int
	TrustClass string
	Tier       string
}

// Preview is a rendered chain config plus safe hop metadata.
type Preview struct {
	Content    []byte
	NodeCount  int
	TrustClass string
	Hops       []PreviewHop
	CreatedAt  time.Time
}

// Service resolves and renders chains for one node-secret key. It is safe to
// construct per request; the store owns the connection pool.
type Service struct {
	records     RecordStore
	nodes       NodeResolver
	credentials credential.Resolver
	logger      *slog.Logger
}

// NewService builds a chain service. The node and credential ports are
// supplied by the composition root; calls fail cleanly when they are missing.
func NewService(records RecordStore, nodes NodeResolver, credentials credential.Resolver, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{records: records, nodes: nodes, credentials: credentials, logger: logger}
}

func (s *Service) List(ctx context.Context, scope tenancy.Scope) ([]model.Chain, error) {
	if s == nil || s.records == nil {
		return nil, ErrNotConfigured
	}
	return s.records.List(ctx, scope)
}

func (s *Service) Create(ctx context.Context, scope tenancy.Scope, in model.CreateChainInput) (*model.Chain, error) {
	if s == nil || s.records == nil {
		return nil, ErrNotConfigured
	}
	return s.records.Create(ctx, scope, in)
}

func (s *Service) Get(ctx context.Context, scope tenancy.Scope, id string) (*model.Chain, error) {
	if s == nil || s.records == nil {
		return nil, ErrNotConfigured
	}
	return s.records.Get(ctx, scope, id)
}

func (s *Service) Update(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateChainInput) (*model.Chain, error) {
	if s == nil || s.records == nil {
		return nil, ErrNotConfigured
	}
	return s.records.Update(ctx, scope, id, in)
}

func (s *Service) Delete(ctx context.Context, scope tenancy.Scope, id string) error {
	if s == nil || s.records == nil {
		return ErrNotConfigured
	}
	return s.records.Delete(ctx, scope, id)
}

func (s *Service) LatestProbe(ctx context.Context, scope tenancy.Scope, chainID string) (*model.ChainProbeRequest, error) {
	if s == nil || s.records == nil {
		return nil, ErrNotConfigured
	}
	return s.records.LatestProbe(ctx, scope, chainID)
}

func (s *Service) CreateProbe(ctx context.Context, scope tenancy.Scope, chainID, testURL string) (*model.ChainProbeRequest, error) {
	if s == nil || s.records == nil {
		return nil, ErrNotConfigured
	}
	return s.records.CreateProbe(ctx, scope, chainID, testURL)
}

// Preview resolves and renders one chain. It never includes credentials in
// hop metadata; the only credential material is inside the rendered YAML,
// which callers must treat as a secret.
func (s *Service) Preview(ctx context.Context, ch *model.Chain) (*Preview, error) {
	if s == nil || s.nodes == nil {
		return nil, errors.New("chain: store is not configured")
	}
	if ch == nil {
		return nil, errors.New("chain: nil chain")
	}
	if s.credentials == nil {
		return nil, ErrNotConfigured
	}

	resolved, err := s.Resolve(ctx, ch)
	if err != nil {
		return nil, err
	}
	nodes := make([]*domain.Node, 0, len(resolved.Hops))
	hops := make([]PreviewHop, 0, len(resolved.Hops))
	for _, hop := range resolved.Hops {
		nodes = append(nodes, hop.Node)
		hops = append(hops, PreviewHop{
			Position:   hop.Position,
			Role:       hop.Role,
			Expression: hop.Expression,
			NodeID:     hop.Meta.ID,
			NodeName:   hop.Meta.DisplayName,
			Server:     hop.Meta.Server,
			Port:       hop.Meta.Port,
			TrustClass: hop.Meta.TrustClass,
			Tier:       hop.Meta.Tier,
		})
	}
	content, err := gateway.RenderChain(gateway.ChainSpec{ChainID: ch.ID, Nodes: nodes})
	if err != nil {
		return nil, fmt.Errorf("chain: render config: %w", err)
	}
	return &Preview{
		Content:    content,
		NodeCount:  len(nodes),
		TrustClass: resolved.TrustClass,
		Hops:       hops,
		CreatedAt:  ch.CreatedAt,
	}, nil
}

// Resolve selects one eligible node per hop, rejects duplicate nodes and opens
// credentials. Hops are evaluated in ascending position order.
func (s *Service) Resolve(ctx context.Context, ch *model.Chain) (*Resolution, error) {
	if s == nil || s.nodes == nil {
		return nil, errors.New("chain: store is not configured")
	}
	if ch == nil {
		return nil, errors.New("chain: nil chain")
	}
	if len(ch.Hops) == 0 {
		return nil, fmt.Errorf("chain: chain has no hops")
	}

	hops := append([]model.ChainHop(nil), ch.Hops...)
	sort.SliceStable(hops, func(i, j int) bool { return hops[i].Position < hops[j].Position })

	scope := tenancy.Scope{TenantID: ch.TenantID}
	selected := make([]ResolvedHop, 0, len(hops))
	seen := make(map[string]int, len(hops))
	ids := make([]string, 0, len(hops))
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
		selected = append(selected, ResolvedHop{
			Position:   hop.Position,
			Role:       hop.Role,
			Expression: hop.SelectorExpression,
			Meta:       *meta,
		})
		ids = append(ids, meta.ID)
	}

	resolution, err := s.credentials.Resolve(ctx, scope, ids)
	if err != nil {
		return nil, fmt.Errorf("chain: load node credentials: %w", err)
	}

	classes := make([]string, 0, len(selected))
	for i := range selected {
		hop := &selected[i]
		creds, ok := resolution.Credentials[hop.Meta.ID]
		if !ok {
			if err := resolution.Errors[hop.Meta.ID]; err != nil {
				s.logger.Warn("chain: load node credentials", "node_id", hop.Meta.ID, "error", err)
				return nil, fmt.Errorf("chain hop %d: credential decode failed: %w", hop.Position, ErrUnresolvable)
			}
			s.logger.Debug("chain: hop has no credentials", "node_id", hop.Meta.ID, "position", hop.Position)
			return nil, fmt.Errorf("chain hop %d: no stored credentials: %w", hop.Position, ErrUnresolvable)
		}
		node, err := hop.Meta.DomainNode()
		if err != nil {
			s.logger.Warn("chain: build domain node", "node_id", hop.Meta.ID, "error", err)
			return nil, fmt.Errorf("chain hop %d: node is invalid: %w", hop.Position, ErrUnresolvable)
		}
		node.Method = creds.Method
		node.UUID = creds.UUID
		node.Username = creds.Username
		node.Password = creds.Password
		node.Flow = creds.Flow
		if err := node.Validate(); err != nil {
			s.logger.Warn("chain: invalid node", "node_id", hop.Meta.ID, "error", err)
			return nil, fmt.Errorf("chain hop %d: node is invalid: %w", hop.Position, ErrUnresolvable)
		}
		hop.Node = node
		classes = append(classes, hop.Meta.TrustClass)
	}

	trust := WorstTrust(classes)
	if trust == "" {
		return nil, fmt.Errorf("chain: unable to derive trust class")
	}
	return &Resolution{Hops: selected, TrustClass: trust}, nil
}
