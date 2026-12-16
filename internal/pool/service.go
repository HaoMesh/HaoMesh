// Package pool renders a P4 proxy pool as an authenticated Mihomo gateway
// configuration.
//
// A pool is a dynamic selector over canonical nodes: the store resolves the
// expression, trust ceiling and size cap on every render, and this package
// opens the encrypted node credentials just in time. Pool inbound credentials
// are deterministic and never stored:
//
//	username = "pool-" + first 8 hex characters of the pool UUID
//	password = base64url(HMAC-SHA256(poolCredentialKey,
//	           "nodehub/pool-credential/v1\x00tenant=<tenant>\x00pool=<pool>"))
//
// where poolCredentialKey is itself HMAC-SHA256(NODE_SECRET_KEY,
// "nodehub/pool-credential-key/v1"). The password is 43 base64url characters,
// well above Mihomo's minimum, and is safe for the "user:pass" YAML scalar.
// Neither value is ever logged.
//
// The renderer only produces bytes. Starting listeners, engine validation,
// config_version persistence and atomic activation belong to P5.
//
// The gateway compiler requires at least one node, so a pool whose selector
// currently matches no renderable nodes returns ErrEmptyPool. Callers should
// surface that as a clear "pool is empty" response instead of rendering an
// invalid gateway config.
package pool

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"haomesh/internal/chain"
	"haomesh/internal/credential"
	"haomesh/internal/domain"
	"haomesh/internal/gateway"
	"haomesh/internal/host"
	"haomesh/internal/model"
	"haomesh/internal/tenancy"
)

// ErrEmptyPool is returned when no eligible, credential-bearing node remains
// after filtering and decryption. The gateway renderer deliberately rejects an
// empty proxy group.
var ErrEmptyPool = errors.New("pool: no eligible nodes")

// ErrRouteTargetEmpty is returned when a route rule targets a pool that is
// disabled or currently has no renderable nodes.
var ErrRouteTargetEmpty = errors.New("pool: route target has no renderable nodes")

// ErrNotConfigured is returned when the node-secret box is unavailable.
var ErrNotConfigured = errors.New("pool: node secret key is not configured")

const (
	// These labels are part of the stored ciphertext domain (they derive the
	// pool password key and bind the AAD), so they keep their original values
	// across the product rename. Changing them makes stored pool passwords
	// undecryptable.
	credentialLabel    = "nodehub/pool-credential/v1"
	credentialKeyLabel = "nodehub/pool-credential-key/v1"
	credentialUserPref = "pool-"
)

// NodeSource resolves pool expressions to tenant nodes.
type NodeSource interface {
	PoolNodes(ctx context.Context, scope tenancy.Scope, expression string, max int, minTrust string) ([]model.ProbeNode, error)
}

// RecordStore manages pool records and CRUD.
type RecordStore interface {
	List(ctx context.Context, scope tenancy.Scope) ([]model.Pool, error)
	Create(ctx context.Context, scope tenancy.Scope, in model.CreatePoolInput) (*model.Pool, error)
	Get(ctx context.Context, scope tenancy.Scope, id string) (*model.Pool, error)
	UpdateSettings(ctx context.Context, scope tenancy.Scope, id string, in model.UpdatePoolSettingsInput) (*model.Pool, error)
	UpdateLimits(ctx context.Context, scope tenancy.Scope, id string, dailyQuotaBytes, rateLimitBPS int64) (*model.Pool, error)
	Delete(ctx context.Context, scope tenancy.Scope, id string) error
}

// Preview is a rendered gateway document plus the non-persisted inbound
// credentials and listen metadata. Content is YAML; the caller decides whether
// to return it as JSON or bytes.
type Preview struct {
	Content    []byte
	Username   string
	Password   string
	NodeCount  int
	Strategy   string
	ListenAddr string
	ListenPort int
}

// Service renders pools for one node-secret key. It is safe to construct per
// request; the store owns the connection pool.
type Service struct {
	records         RecordStore
	nodes           NodeSource
	chains          chain.Resolver
	hosts           host.Resolver
	nodeCredentials credential.Resolver
	key             []byte
	logger          *slog.Logger
}

// NewService builds a pool service. secretKey derives the inbound pool
// credentials; credentials resolves node secrets through the supplied port.
// Both are wired by the composition root.
func NewService(secretKey []byte, records RecordStore, nodes NodeSource, chains chain.Resolver, hosts host.Resolver, credentials credential.Resolver, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		records:         records,
		nodes:           nodes,
		chains:          chains,
		hosts:           hosts,
		nodeCredentials: credentials,
		key:             append([]byte(nil), secretKey...),
		logger:          logger,
	}
}

func (s *Service) List(ctx context.Context, scope tenancy.Scope) ([]model.Pool, error) {
	if s == nil || s.records == nil {
		return nil, ErrNotConfigured
	}
	return s.records.List(ctx, scope)
}

func (s *Service) Create(ctx context.Context, scope tenancy.Scope, in model.CreatePoolInput) (*model.Pool, error) {
	if s == nil || s.records == nil {
		return nil, ErrNotConfigured
	}
	return s.records.Create(ctx, scope, in)
}

func (s *Service) Get(ctx context.Context, scope tenancy.Scope, id string) (*model.Pool, error) {
	if s == nil || s.records == nil {
		return nil, ErrNotConfigured
	}
	return s.records.Get(ctx, scope, id)
}

func (s *Service) UpdateSettings(ctx context.Context, scope tenancy.Scope, id string, in model.UpdatePoolSettingsInput) (*model.Pool, error) {
	if s == nil || s.records == nil {
		return nil, ErrNotConfigured
	}
	return s.records.UpdateSettings(ctx, scope, id, in)
}

func (s *Service) UpdateLimits(ctx context.Context, scope tenancy.Scope, id string, dailyQuotaBytes, rateLimitBPS int64) (*model.Pool, error) {
	if s == nil || s.records == nil {
		return nil, ErrNotConfigured
	}
	return s.records.UpdateLimits(ctx, scope, id, dailyQuotaBytes, rateLimitBPS)
}

func (s *Service) Delete(ctx context.Context, scope tenancy.Scope, id string) error {
	if s == nil || s.records == nil {
		return ErrNotConfigured
	}
	return s.records.Delete(ctx, scope, id)
}

// Render resolves the pool, decrypts node credentials, and renders a complete
// authenticated Mihomo gateway config. Nodes whose envelope is missing,
// unreadable or invalid are skipped (logged by id only) rather than leaking a
// broken entry. If nothing remains, ErrEmptyPool is returned.
func (s *Service) Render(ctx context.Context, p *model.Pool) (*Preview, error) {
	if s == nil || s.nodes == nil {
		return nil, fmt.Errorf("pool: node source is not configured")
	}
	if p == nil {
		return nil, fmt.Errorf("pool: nil pool")
	}
	if len(s.key) == 0 || s.nodeCredentials == nil {
		return nil, ErrNotConfigured
	}

	scope := tenancy.Scope{TenantID: p.TenantID}
	nodes, err := s.renderPoolNodes(ctx, scope, p)
	if err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return nil, ErrEmptyPool
	}

	hosts, err := s.hosts.Effective(ctx, scope, model.HostScopePool, p.ID)
	if err != nil {
		return nil, fmt.Errorf("pool: load hosts: %w", err)
	}

	username, password := s.credentials(p.TenantID, p.ID)
	if strings.TrimSpace(p.Username) != "" {
		username = strings.TrimSpace(p.Username)
	}
	if strings.TrimSpace(p.Password) != "" {
		password = strings.TrimSpace(p.Password)
	}
	content, err := gateway.RenderMihomo(gateway.Spec{
		PoolName:      p.Name,
		ListenAddr:    p.ListenAddr,
		ListenPort:    p.ListenPort,
		Username:      username,
		Password:      password,
		Nodes:         nodes,
		Strategy:      gateway.Strategy(p.Strategy),
		LBStrategy:    p.LBStrategy,
		Hosts:         hosts,
		MinTrustClass: p.MinTrustClass,
	})
	if err != nil {
		return nil, fmt.Errorf("pool: render gateway config: %w", err)
	}
	return &Preview{
		Content:    content,
		Username:   username,
		Password:   password,
		NodeCount:  len(nodes),
		Strategy:   p.Strategy,
		ListenAddr: p.ListenAddr,
		ListenPort: p.ListenPort,
	}, nil
}

func (s *Service) renderPoolNodes(ctx context.Context, scope tenancy.Scope, p *model.Pool) ([]*domain.Node, error) {
	probeNodes, err := s.nodes.PoolNodes(ctx, scope, p.Expression, p.MaxNodes, p.MinTrustClass)
	if err != nil {
		return nil, err
	}
	return s.buildDomainNodes(ctx, scope, probeNodes)
}

// RenderGateway compiles a route-aware multi-pool gateway config for the target
// pool. Other enabled pools become proxy groups so route rules can target them;
// the target pool's listener credentials and hosts are used. Pools with no
// renderable nodes are omitted unless a route rule targets them, in which case
// ErrRouteTargetEmpty is returned.
func (s *Service) RenderGateway(ctx context.Context, target *model.Pool, pools []model.Pool, chains []model.Chain, rules []model.RouteRule) (*Preview, error) {
	return s.RenderGatewayWithPolicyGroups(ctx, target, pools, chains, rules, model.BuiltinPolicyGroups())
}

func sanitizeGatewayGroupName(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, ",", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.Join(strings.Fields(s), " ")
	return s
}

// RenderGatewayWithPolicyGroups compiles a route-aware gateway config and
// resolves tag/nodes/group route targets into concrete Mihomo proxy groups.
func (s *Service) RenderGatewayWithPolicyGroups(ctx context.Context, target *model.Pool, pools []model.Pool, chains []model.Chain, rules []model.RouteRule, policyGroups []model.PolicyGroupSpec) (*Preview, error) {
	if s == nil || s.nodes == nil {
		return nil, fmt.Errorf("pool: node source is not configured")
	}
	if target == nil {
		return nil, fmt.Errorf("pool: nil target pool")
	}
	if len(s.key) == 0 || s.nodeCredentials == nil {
		return nil, ErrNotConfigured
	}

	scope := tenancy.Scope{TenantID: target.TenantID}
	groups := make([]gateway.GroupSpec, 0, len(pools))
	chainGroups := make([]gateway.ChainGroupSpec, 0, len(chains))
	chainPresent := make(map[string]bool, len(chains))
	present := make(map[string]bool, len(pools))
	totalNodes := 0
	usedGroupNames := map[string]bool{"DIRECT": true, "REJECT": true}
	for _, p := range pools {
		if !p.Enabled && p.ID != target.ID {
			continue
		}
		nodes, err := s.renderPoolNodes(ctx, scope, &p)
		if err != nil {
			return nil, err
		}
		if len(nodes) == 0 {
			continue
		}
		groups = append(groups, gateway.GroupSpec{
			Name:          p.Name,
			Nodes:         nodes,
			Strategy:      gateway.Strategy(p.Strategy),
			LBStrategy:    p.LBStrategy,
			MinTrustClass: p.MinTrustClass,
		})
		usedGroupNames[p.Name] = true
		present[p.ID] = true
		totalNodes += len(nodes)
	}
	for i := range chains {
		ch := &chains[i]
		if !ch.Enabled {
			continue
		}
		resolved, err := s.chains.Resolve(ctx, ch)
		if err != nil {
			return nil, fmt.Errorf("pool: resolve chain %q: %w", ch.Name, err)
		}
		nodes := make([]*domain.Node, 0, len(resolved.Hops))
		for _, hop := range resolved.Hops {
			nodes = append(nodes, hop.Node)
		}
		chainGroups = append(chainGroups, gateway.ChainGroupSpec{
			ID:            ch.ID,
			Name:          ch.Name,
			Nodes:         nodes,
			MinTrustClass: resolved.TrustClass,
		})
		usedGroupNames[ch.Name] = true
		chainPresent[ch.ID] = true
		totalNodes += len(nodes)
	}
	if !present[target.ID] {
		return nil, ErrEmptyPool
	}
	for _, rule := range rules {
		switch rule.TargetType {
		case model.RouteTargetPool:
			if !present[rule.TargetID] {
				return nil, fmt.Errorf("%w: %s", ErrRouteTargetEmpty, rule.Name)
			}
		case model.RouteTargetChain:
			if !chainPresent[rule.TargetID] {
				return nil, fmt.Errorf("%w: %s", ErrRouteTargetEmpty, rule.Name)
			}
		}
	}

	uniqueGroupName := func(base string) string {
		name := strings.TrimSpace(base)
		if name == "" {
			name = "GROUP"
		}
		candidate := name
		for i := 2; usedGroupNames[candidate]; i++ {
			candidate = fmt.Sprintf("%s #%d", name, i)
		}
		usedGroupNames[candidate] = true
		return candidate
	}

	type cachedRouteTarget struct {
		targetType  string
		targetGroup string
	}
	normalizePoolFailClosedTag := func(tag string) string {
		tag = strings.ToLower(strings.TrimSpace(tag))
		if tag != "" && !strings.Contains(tag, ":") {
			tag = "cap:" + tag
		}
		return tag
	}
	tagGroupCache := make(map[string]cachedRouteTarget)
	nodesGroupCache := make(map[string]string)
	policyGroupCache := make(map[string]cachedRouteTarget)
	failClosedTags := map[string]bool{
		"cap:openai": true, "cap:claude": true, "cap:gemini": true, "cap:grok": true,
		"cap:anthropic": true, "cap:chatgpt": true, "cap:finance": true,
	}
	for _, pg := range policyGroups {
		if pg.IsFailClosed() {
			for _, t := range pg.MatchTags {
				if nt := normalizePoolFailClosedTag(t); nt != "" {
					failClosedTags[nt] = true
				}
			}
		}
	}

	routeSpecs := make([]gateway.RouteSpec, 0, len(rules))
	for _, rule := range rules {
		targetType := rule.TargetType
		targetGroup := ""
		switch rule.TargetType {
		case model.RouteTargetPool:
			targetGroup = rule.TargetName
			if targetGroup == "" {
				for _, p := range pools {
					if p.ID == rule.TargetID {
						targetGroup = p.Name
						break
					}
				}
			}
		case model.RouteTargetProxy:
			targetGroup = target.Name
		case model.RouteTargetChain:
			targetGroup = rule.TargetName
			if targetGroup == "" {
				for _, ch := range chains {
					if ch.ID == rule.TargetID {
						targetGroup = ch.Name
						break
					}
				}
			}
		case model.RouteTargetTag:
			tag := strings.TrimSpace(rule.TargetTag)
			if tag != "" && !strings.Contains(tag, ":") {
				tag = "cap:" + tag
			}
			strategyKey := strings.ToLower(strings.TrimSpace(rule.TargetStrategy))
			cacheKey := strings.ToLower(tag) + "|" + rule.MinTrustClass + "|" + strategyKey
			if cached, ok := tagGroupCache[cacheKey]; ok {
				targetType = cached.targetType
				targetGroup = cached.targetGroup
				break
			}
			if tag != "" {
				probeNodes, err := s.nodes.PoolNodes(ctx, scope, tag, model.DefaultPoolMaxNodes, rule.MinTrustClass)
				if err == nil && len(probeNodes) > 0 {
					domainNodes, err := s.buildDomainNodes(ctx, scope, probeNodes)
					if err == nil && len(domainNodes) > 0 {
						strategy := gateway.StrategySelect
						var lbStrategy string
						switch strategyKey {
						case "sticky-sessions", "consistent-hashing", "round-robin":
							if len(domainNodes) >= 2 {
								strategy = gateway.StrategyLoadBalance
								lbStrategy = strategyKey
							}
						case "fallback":
							if len(domainNodes) >= 2 {
								strategy = gateway.StrategyFallback
							}
						case "select":
							strategy = gateway.StrategySelect
						default:
							if len(domainNodes) >= 2 {
								strategy = gateway.StrategyURLTest
							}
						}
						name := uniqueGroupName(sanitizeGatewayGroupName("TAG · " + rule.TargetTag))
						groups = append(groups, gateway.GroupSpec{
							Name:          name,
							Nodes:         domainNodes,
							Strategy:      strategy,
							LBStrategy:    lbStrategy,
							MinTrustClass: rule.MinTrustClass,
						})
						tagGroupCache[cacheKey] = cachedRouteTarget{targetType: targetType, targetGroup: name}
						targetGroup = name
						break
					}
				}
			}
			if failClosedTags[normalizePoolFailClosedTag(tag)] {
				targetType = model.RouteTargetReject
				targetGroup = ""
				tagGroupCache[cacheKey] = cachedRouteTarget{targetType: targetType, targetGroup: targetGroup}
				break
			}
			tagGroupCache[cacheKey] = cachedRouteTarget{targetType: targetType, targetGroup: target.Name}
			targetGroup = target.Name
		case model.RouteTargetNodes:
			strategyKey := strings.ToLower(strings.TrimSpace(rule.TargetStrategy))
			cacheKey := strings.Join(rule.TargetNodeIDs, ",") + "|" + rule.MinTrustClass + "|" + strategyKey
			if name, ok := nodesGroupCache[cacheKey]; ok {
				targetGroup = name
				break
			}
			if len(rule.TargetNodeIDs) > 0 {
				expr := "id:" + strings.Join(rule.TargetNodeIDs, ",")
				probeNodes, err := s.nodes.PoolNodes(ctx, scope, expr, len(rule.TargetNodeIDs), rule.MinTrustClass)
				if err == nil && len(probeNodes) > 0 {
					domainNodes, err := s.buildDomainNodes(ctx, scope, probeNodes)
					if err == nil && len(domainNodes) > 0 {
						strategy := gateway.StrategySelect
						var lbStrategy string
						switch strategyKey {
						case "sticky-sessions", "consistent-hashing", "round-robin":
							if len(domainNodes) >= 2 {
								strategy = gateway.StrategyLoadBalance
								lbStrategy = strategyKey
							}
						case "fallback":
							if len(domainNodes) >= 2 {
								strategy = gateway.StrategyFallback
							}
						case "select":
							strategy = gateway.StrategySelect
						default:
							if len(domainNodes) >= 2 {
								strategy = gateway.StrategyURLTest
							}
						}
						name := uniqueGroupName(sanitizeGatewayGroupName("RULE · " + rule.Name))
						groups = append(groups, gateway.GroupSpec{
							Name:          name,
							Nodes:         domainNodes,
							Strategy:      strategy,
							LBStrategy:    lbStrategy,
							MinTrustClass: rule.MinTrustClass,
						})
						nodesGroupCache[cacheKey] = name
						targetGroup = name
						break
					}
				}
			}
			nodesGroupCache[cacheKey] = target.Name
			targetGroup = target.Name
		case model.RouteTargetGroup:
			gName := strings.TrimSpace(rule.TargetGroup)
			if gName == "" {
				gName = strings.TrimSpace(rule.TargetName)
			}
			lower := strings.ToLower(gName)
			if gName == "DIRECT" || strings.Contains(gName, "直连") || strings.Contains(lower, "direct") {
				targetType = model.RouteTargetDirect
				targetGroup = ""
				break
			}
			if gName == "REJECT" || strings.Contains(gName, "广告") || strings.Contains(gName, "拦截") || strings.Contains(lower, "reject") || strings.Contains(lower, "adblock") {
				targetType = model.RouteTargetReject
				targetGroup = ""
				break
			}
			cacheKey := lower + "|" + rule.MinTrustClass
			if cached, ok := policyGroupCache[cacheKey]; ok {
				targetType = cached.targetType
				targetGroup = cached.targetGroup
				break
			}
			var matched *model.PolicyGroupSpec
			for i := range policyGroups {
				if strings.EqualFold(policyGroups[i].Name, gName) {
					matched = &policyGroups[i]
					break
				}
			}
			if matched != nil {
				pg := *matched
				if pinnedID := strings.TrimSpace(pg.PinNodeID); pinnedID != "" {
					expr := "id:" + pinnedID
					probeNodes, err := s.nodes.PoolNodes(ctx, scope, expr, 1, rule.MinTrustClass)
					if err == nil && len(probeNodes) > 0 {
						domainNodes, err := s.buildDomainNodes(ctx, scope, probeNodes)
						if err == nil && len(domainNodes) > 0 {
							name := uniqueGroupName(sanitizeGatewayGroupName(pg.Name))
							groups = append(groups, gateway.GroupSpec{
								Name:          name,
								Nodes:         domainNodes,
								Strategy:      gateway.StrategySelect,
								MinTrustClass: rule.MinTrustClass,
							})
							targetGroup = name
							policyGroupCache[cacheKey] = cachedRouteTarget{targetType: targetType, targetGroup: targetGroup}
							break
						}
					}
					targetType = model.RouteTargetReject
					targetGroup = ""
					policyGroupCache[cacheKey] = cachedRouteTarget{targetType: targetType, targetGroup: targetGroup}
					break
				}
				if pinnedChainID := strings.TrimSpace(pg.PinChainID); pinnedChainID != "" {
					if chainPresent[pinnedChainID] {
						targetType = model.RouteTargetChain
						for _, ch := range chains {
							if ch.ID == pinnedChainID {
								targetGroup = ch.Name
								break
							}
						}
						policyGroupCache[cacheKey] = cachedRouteTarget{targetType: targetType, targetGroup: targetGroup}
						break
					}
					targetType = model.RouteTargetReject
					targetGroup = ""
					policyGroupCache[cacheKey] = cachedRouteTarget{targetType: targetType, targetGroup: targetGroup}
					break
				}
				if pg.NodeMode == model.PolicyNodeModeGroups && len(pg.GroupRefs) > 0 {
					first := strings.TrimSpace(pg.GroupRefs[0])
					switch first {
					case "DIRECT":
						targetType = model.RouteTargetDirect
						targetGroup = ""
					case "REJECT":
						targetType = model.RouteTargetReject
						targetGroup = ""
					default:
						targetGroup = target.Name
					}
					policyGroupCache[cacheKey] = cachedRouteTarget{targetType: targetType, targetGroup: targetGroup}
					break
				}
				if pg.NodeMode == model.PolicyNodeModeTag && len(pg.MatchTags) > 0 {
					sep := " OR "
					if pg.MatchAllTags {
						sep = " AND "
					}
					expr := strings.Join(pg.MatchTags, sep)
					probeNodes, err := s.nodes.PoolNodes(ctx, scope, expr, model.DefaultPoolMaxNodes, rule.MinTrustClass)
					if err == nil && len(probeNodes) > 0 {
						domainNodes, err := s.buildDomainNodes(ctx, scope, probeNodes)
						if err == nil && len(domainNodes) > 0 {
							strategy := gateway.Strategy(pg.Type)
							switch strategy {
							case gateway.StrategySelect, gateway.StrategyURLTest, gateway.StrategyFallback, gateway.StrategyLoadBalance:
							default:
								strategy = gateway.StrategySelect
							}
							name := uniqueGroupName(sanitizeGatewayGroupName(pg.Name))
							groups = append(groups, gateway.GroupSpec{
								Name:          name,
								Nodes:         domainNodes,
								Strategy:      strategy,
								LBStrategy:    pg.Strategy,
								MinTrustClass: rule.MinTrustClass,
							})
							targetGroup = name
							policyGroupCache[cacheKey] = cachedRouteTarget{targetType: targetType, targetGroup: targetGroup}
							break
						}
					}
				}
				if pg.NodeMode == model.PolicyNodeModeManual && len(pg.NodeIDs) > 0 {
					expr := "id:" + strings.Join(pg.NodeIDs, ",")
					probeNodes, err := s.nodes.PoolNodes(ctx, scope, expr, len(pg.NodeIDs), rule.MinTrustClass)
					if err == nil && len(probeNodes) > 0 {
						domainNodes, err := s.buildDomainNodes(ctx, scope, probeNodes)
						if err == nil && len(domainNodes) > 0 {
							strategy := gateway.Strategy(pg.Type)
							switch strategy {
							case gateway.StrategySelect, gateway.StrategyURLTest, gateway.StrategyFallback, gateway.StrategyLoadBalance:
							default:
								strategy = gateway.StrategySelect
							}
							name := uniqueGroupName(sanitizeGatewayGroupName(pg.Name))
							groups = append(groups, gateway.GroupSpec{
								Name:          name,
								Nodes:         domainNodes,
								Strategy:      strategy,
								LBStrategy:    pg.Strategy,
								MinTrustClass: rule.MinTrustClass,
							})
							targetGroup = name
							policyGroupCache[cacheKey] = cachedRouteTarget{targetType: targetType, targetGroup: targetGroup}
							break
						}
					}
				}
				if pg.NodeMode == model.PolicyNodeModeChain && len(pg.ChainIDs) > 0 {
					for _, cid := range pg.ChainIDs {
						if chainPresent[cid] {
							targetType = model.RouteTargetChain
							for _, ch := range chains {
								if ch.ID == cid {
									targetGroup = ch.Name
									break
								}
							}
							policyGroupCache[cacheKey] = cachedRouteTarget{targetType: targetType, targetGroup: targetGroup}
							break
						}
					}
				}
			}
			if targetType == model.RouteTargetGroup && targetGroup == "" {
				if matched != nil && matched.IsFailClosed() {
					targetType = model.RouteTargetReject
					targetGroup = ""
				} else {
					targetGroup = target.Name
				}
				policyGroupCache[cacheKey] = cachedRouteTarget{targetType: targetType, targetGroup: targetGroup}
			}
		}
		routeSpecs = append(routeSpecs, gateway.RouteSpec{
			MatchType:     rule.Match.Type,
			Value:         rule.Match.Value,
			TargetType:    targetType,
			TargetGroup:   targetGroup,
			MinTrustClass: rule.MinTrustClass,
		})
	}

	hosts, err := s.hosts.Effective(ctx, scope, model.HostScopePool, target.ID)
	if err != nil {
		return nil, fmt.Errorf("pool: load hosts: %w", err)
	}
	username, password := s.credentials(target.TenantID, target.ID)
	if strings.TrimSpace(target.Username) != "" {
		username = strings.TrimSpace(target.Username)
	}
	if strings.TrimSpace(target.Password) != "" {
		password = strings.TrimSpace(target.Password)
	}
	content, err := gateway.RenderGateway(gateway.GatewaySpec{
		DefaultGroup: target.Name,
		ListenAddr:   target.ListenAddr,
		ListenPort:   target.ListenPort,
		Username:     username,
		Password:     password,
		Groups:       groups,
		Chains:       chainGroups,
		Routes:       routeSpecs,
		Hosts:        hosts,
	})
	if err != nil {
		return nil, fmt.Errorf("pool: render route-aware gateway: %w", err)
	}
	return &Preview{
		Content:    content,
		Username:   username,
		Password:   password,
		NodeCount:  totalNodes,
		Strategy:   target.Strategy,
		ListenAddr: target.ListenAddr,
		ListenPort: target.ListenPort,
	}, nil
}

func (s *Service) buildDomainNodes(ctx context.Context, scope tenancy.Scope, probeNodes []model.ProbeNode) ([]*domain.Node, error) {
	if len(probeNodes) == 0 {
		return nil, nil
	}
	if s.nodeCredentials == nil {
		return nil, ErrNotConfigured
	}
	ids := make([]string, 0, len(probeNodes))
	for _, pn := range probeNodes {
		ids = append(ids, pn.ID)
	}
	resolution, err := s.nodeCredentials.Resolve(ctx, scope, ids)
	if err != nil {
		return nil, fmt.Errorf("pool: load node credentials: %w", err)
	}

	out := make([]*domain.Node, 0, len(probeNodes))
	for _, pn := range probeNodes {
		creds, ok := resolution.Credentials[pn.ID]
		if !ok {
			if err := resolution.Errors[pn.ID]; err != nil {
				s.logger.Warn("pool: load node credentials", "node_id", pn.ID, "error", err)
			} else {
				s.logger.Debug("pool: skipping node without credentials", "node_id", pn.ID)
			}
			continue
		}
		n, err := pn.DomainNode()
		if err != nil {
			s.logger.Warn("pool: build domain node", "node_id", pn.ID, "error", err)
			continue
		}
		n.Method = creds.Method
		n.UUID = creds.UUID
		n.Username = creds.Username
		n.Password = creds.Password
		n.Flow = creds.Flow
		if err := n.Validate(); err != nil {
			s.logger.Warn("pool: invalid node", "node_id", pn.ID, "error", err)
			continue
		}
		out = append(out, n)
	}
	return out, nil
}

// credentials derives the deterministic inbound username/password. It never
// consults the store, so it can be unit tested without a database.
func (s *Service) credentials(tenantID, poolID string) (username, password string) {
	short := strings.ReplaceAll(poolID, "-", "")
	if len(short) > 8 {
		short = short[:8]
	}
	username = credentialUserPref + short
	mac := hmac.New(sha256.New, s.credentialKey())
	_, _ = fmt.Fprintf(mac, "%s\x00tenant=%s\x00pool=%s", credentialLabel, tenantID, poolID)
	password = base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return username, password
}

// EffectiveCredentials returns the inbound username/password used by the
// rendered gateway config: custom values win, otherwise the deterministic
// pool-derived credentials. Callers must treat the password as a secret and
// must not log it. The API exposes this only through the audited reveal path.
func (s *Service) EffectiveCredentials(p *model.Pool) (string, string, error) {
	if s == nil || p == nil {
		return "", "", fmt.Errorf("pool: nil pool")
	}
	if len(s.key) == 0 {
		return "", "", ErrNotConfigured
	}
	if p.HasCustomPassword && strings.TrimSpace(p.Password) == "" {
		return "", "", ErrNotConfigured
	}
	username, password := s.credentials(p.TenantID, p.ID)
	if strings.TrimSpace(p.Username) != "" {
		username = strings.TrimSpace(p.Username)
	}
	if strings.TrimSpace(p.Password) != "" {
		password = strings.TrimSpace(p.Password)
	}
	return username, password, nil
}

// credentialKey derives a purpose-specific HMAC key from NODE_SECRET_KEY so
// pool authentication cannot be confused with the AES envelope key. It returns
// nil for an empty key; Render refuses to run in that case.
func (s *Service) credentialKey() []byte {
	if s == nil || len(s.key) == 0 {
		return nil
	}
	mac := hmac.New(sha256.New, s.key)
	_, _ = mac.Write([]byte(credentialKeyLabel))
	return mac.Sum(nil)
}
