package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"haomesh/internal/model"
)

const (
	// RouteTargetPool sends matching traffic to a proxy pool in the same
	// tenant. RouteTargetProxy routes to the active subscription's default proxy
	// group (or gateway default pool) without binding to a specific pool UUID.
	RouteTargetPool   = model.RouteTargetPool
	RouteTargetChain  = model.RouteTargetChain
	RouteTargetProxy  = model.RouteTargetProxy
	RouteTargetGroup  = model.RouteTargetGroup
	RouteTargetNodes  = model.RouteTargetNodes
	RouteTargetTag    = model.RouteTargetTag
	RouteTargetDirect = model.RouteTargetDirect
	RouteTargetReject = model.RouteTargetReject

	// RouteMatchDomain matches one exact DNS name. RouteMatchDomainSuffix
	// matches the bare suffix and any subdomain. RouteMatchIPCIDR matches an
	// address inside a CIDR. RouteMatchPort matches a destination port.
	RouteMatchDomain       = model.RouteMatchDomain
	RouteMatchDomainSuffix = model.RouteMatchDomainSuffix
	RouteMatchIPCIDR       = model.RouteMatchIPCIDR
	RouteMatchPort         = model.RouteMatchPort
	RouteMatchGeoIP        = model.RouteMatchGeoIP
	RouteMatchGeoSite      = model.RouteMatchGeoSite
	RouteMatchSourceIP     = model.RouteMatchSourceIP

	DefaultRoutePriority = 100
	MinRoutePriority     = -1000
	MaxRoutePriority     = 1000

	maxRouteRuleNameLen = 128
)

var (
	// ErrRouteRuleNameExists means another rule in the same tenant already
	// uses the requested name. The unique constraint is the authority.
	ErrRouteRuleNameExists = model.ErrRouteRuleNameExists

	// ErrUnsupportedRouteTarget is returned for a target type this slice does
	// not implement. chain is deferred until P5-3 persists chain min trust.
	ErrUnsupportedRouteTarget = model.ErrUnsupportedRouteTarget

	// ErrRouteTrustMismatch means the target pool may select nodes weaker than
	// the rule requires. The pool's floor must be at least as strict as the
	// rule's min_trust_class (pool rank <= rule rank).
	ErrRouteTrustMismatch = model.ErrRouteTrustMismatch

	// ErrInvalidRouteRule wraps request validation failures so the API can
	// answer 400 while keeping internal database errors as 500.
	ErrInvalidRouteRule = model.ErrInvalidRouteRule
)

// RouteMatch is the neutral matcher DTO (see internal/model).
type RouteMatch = model.RouteMatch

// RouteRule is a tenant-scoped routing rule. Match holds exactly one matcher.
// TargetName and TargetTrustClass are derived from the target pool for reads
// (empty for direct/reject and chain) and are not stored on the rule row.
// RouteRule is the neutral routing DTO (see internal/model).
type RouteRule = model.RouteRule

// CreateRouteRuleInput/UpdateRouteRuleInput/RouteRulePriority are neutral DTOs (see internal/model).
type CreateRouteRuleInput = model.CreateRouteRuleInput
type UpdateRouteRuleInput = model.UpdateRouteRuleInput
type RouteRulePriority = model.RouteRulePriority

// RouteRuleSet is a tenant-scoped collection of routing rules. The default
// rule set is the fallback evaluation scope for callers that do not pin a
// rule set explicitly.
type RouteRuleSet = model.RouteRuleSet

// CreateRouteRuleSetInput/UpdateRouteRuleSetInput are neutral DTOs (see internal/model).
type CreateRouteRuleSetInput = model.CreateRouteRuleSetInput
type UpdateRouteRuleSetInput = model.UpdateRouteRuleSetInput

type RouteRuleRepository struct {
	store *Store
}

func NewRouteRuleRepository(s *Store) *RouteRuleRepository {
	return &RouteRuleRepository{store: s}
}

// Create validates and inserts one rule. A pool target must exist in the same
// tenant and the rule's min_trust_class must be at least as strict as the
// pool's floor. A chain target must exist and the caller supplies the current
// resolved chain trust (the API resolves it before calling). An empty
// RuleSetID resolves to the tenant's default rule set; a non-empty RuleSetID
// must belong to the same tenant.
func (r *RouteRuleRepository) Create(ctx context.Context, scope TenantScope, in CreateRouteRuleInput) (*RouteRule, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rule, err := normalizeCreateRouteRuleInput(scope.TenantID, in)
	if err != nil {
		return nil, err
	}

	if rule.RuleSetID == "" {
		set, err := r.EnsureDefaultRuleSet(ctx, scope)
		if err != nil {
			return nil, err
		}
		rule.RuleSetID = set.ID
	} else {
		id, err := r.ensureRuleSetExists(ctx, r.store.pool, scope, rule.RuleSetID)
		if err != nil {
			return nil, err
		}
		rule.RuleSetID = id
	}

	var targetID any
	switch rule.TargetType {
	case RouteTargetPool:
		id, err := uuid.Parse(rule.TargetID)
		if err != nil {
			return nil, fmt.Errorf("%w: targetId must be a UUID for a pool target", ErrInvalidRouteRule)
		}
		name, poolTrust, err := r.poolTarget(ctx, scope, id.String())
		if err != nil {
			return nil, err
		}
		poolRank, _ := TrustRank(poolTrust)
		ruleRank, _ := TrustRank(rule.MinTrustClass)
		if poolRank > ruleRank {
			return nil, fmt.Errorf("%w: pool %q floor %s is weaker than rule %s", ErrRouteTrustMismatch, name, poolTrust, rule.MinTrustClass)
		}
		rule.TargetID = id.String()
		rule.TargetName = name
		rule.TargetTrustClass = poolTrust
		targetID = id
	case RouteTargetChain:
		id, err := uuid.Parse(rule.TargetID)
		if err != nil {
			return nil, fmt.Errorf("%w: targetId must be a UUID for a chain target", ErrInvalidRouteRule)
		}
		name, err := r.chainTarget(ctx, scope, id.String())
		if err != nil {
			return nil, err
		}
		chainTrust := strings.TrimSpace(in.TargetTrustClass)
		if !ValidPoolTrustClass(chainTrust) {
			return nil, fmt.Errorf("%w: chain target requires a valid resolved trust class", ErrInvalidRouteRule)
		}
		chainRank, _ := TrustRank(chainTrust)
		ruleRank, _ := TrustRank(rule.MinTrustClass)
		if chainRank > ruleRank {
			return nil, fmt.Errorf("%w: chain %q trust %s is weaker than rule %s", ErrRouteTrustMismatch, name, chainTrust, rule.MinTrustClass)
		}
		rule.TargetID = id.String()
		rule.TargetName = name
		rule.TargetTrustClass = chainTrust
		targetID = id
	case RouteTargetGroup:
		rule.TargetName = rule.TargetGroup
	case RouteTargetNodes:
		ids, err := resolveTargetNodes(ctx, r.store.pool, scope.TenantID, rule.TargetNodeIDs)
		if err != nil {
			return nil, err
		}
		rule.TargetNodeIDs = ids
		rule.TargetName = fmt.Sprintf("%d nodes", len(ids))
	case RouteTargetTag:
		rule.TargetName = rule.TargetTag
	}

	targetNodeIDs := rule.TargetNodeIDs
	if targetNodeIDs == nil {
		targetNodeIDs = []string{}
	}
	rule.TargetNodeIDs = targetNodeIDs

	matchJSON, err := json.Marshal(rule.Match)
	if err != nil {
		return nil, fmt.Errorf("marshal route match: %w", err)
	}
	err = r.store.pool.QueryRow(ctx,
		`INSERT INTO route_rules
		 (id, tenant_id, rule_set_id, name, priority, "match", target_type, target_id, target_group,
		  target_node_ids, target_tag, target_strategy, min_trust_class, enabled, version, source_label, source_url, source_synced_at)
		 VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8,$9,$10::uuid[],$11,$12,$13,$14,$15,$16,$17,$18)
		 RETURNING created_at, updated_at`,
		rule.ID, rule.TenantID, rule.RuleSetID, rule.Name, rule.Priority, string(matchJSON),
		rule.TargetType, targetID, rule.TargetGroup, targetNodeIDs, rule.TargetTag,
		rule.TargetStrategy,
		rule.MinTrustClass, rule.Enabled, rule.Version,
		rule.SourceLabel, rule.SourceURL, rule.SourceSyncedAt).
		Scan(&rule.CreatedAt, &rule.UpdatedAt)
	if err != nil {
		if isRouteRuleNameUniqueViolation(err) {
			return nil, ErrRouteRuleNameExists
		}
		return nil, fmt.Errorf("create route rule: %w", err)
	}
	return rule, nil
}

// Update applies a partial change to one rule in the tenant. The current row
// is locked, merged with the patch and validated as a whole before writing, so
// a target type/id swap cannot leave a partly valid rule behind. The version
// increments on every successful update.
func (r *RouteRuleRepository) Update(ctx context.Context, scope TenantScope, id string, in UpdateRouteRuleInput) (*RouteRule, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	ruleID, err := parseUUID("route rule id", id)
	if err != nil {
		return nil, err
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	current, err := scanRouteRuleBase(tx.QueryRow(ctx,
		`SELECT id::text, tenant_id::text, rule_set_id::text, name, priority, "match"::text, target_type,
		        COALESCE(target_id::text, ''), target_group, COALESCE(target_node_ids::text[], ARRAY[]::text[]), target_tag,
		        COALESCE(target_strategy, ''), min_trust_class, enabled, version,
		        source_label, source_url, source_synced_at, created_at, updated_at
		 FROM route_rules
		 WHERE tenant_id=$1 AND id=$2
		 FOR UPDATE`, scope.TenantID, ruleID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load route rule: %w", err)
	}

	next := *current
	if in.Name != nil {
		next.Name = *in.Name
	}
	if in.Priority != nil {
		next.Priority = *in.Priority
	}
	if in.Match != nil {
		next.Match = *in.Match
	}
	if in.RuleSetID != nil {
		ruleSetID, err := r.ensureRuleSetExists(ctx, tx, scope, *in.RuleSetID)
		if err != nil {
			return nil, err
		}
		next.RuleSetID = ruleSetID
	}
	if in.TargetType != nil {
		next.TargetType = *in.TargetType
	}
	if in.TargetID != nil {
		next.TargetID = *in.TargetID
	}
	if in.TargetGroup != nil {
		next.TargetGroup = *in.TargetGroup
	}
	if in.TargetNodeIDs != nil {
		next.TargetNodeIDs = *in.TargetNodeIDs
	}
	if in.TargetTag != nil {
		next.TargetTag = *in.TargetTag
	}
	// Clear target fields that no longer apply to the (possibly new) target type.
	if next.TargetType != RouteTargetGroup && in.TargetGroup == nil {
		next.TargetGroup = ""
	}
	if next.TargetType != RouteTargetPool && next.TargetType != RouteTargetChain && in.TargetID == nil {
		next.TargetID = ""
	}
	if next.TargetType != RouteTargetNodes && in.TargetNodeIDs == nil {
		next.TargetNodeIDs = nil
	}
	if next.TargetType != RouteTargetTag && in.TargetTag == nil {
		next.TargetTag = ""
	}
	if in.TargetStrategy != nil {
		next.TargetStrategy = *in.TargetStrategy
	}
	if next.TargetType != RouteTargetTag && next.TargetType != RouteTargetNodes && in.TargetStrategy == nil {
		next.TargetStrategy = ""
	}
	if in.MinTrustClass != nil {
		next.MinTrustClass = *in.MinTrustClass
	}
	if in.Enabled != nil {
		next.Enabled = *in.Enabled
	}
	if in.SourceLabel != nil {
		next.SourceLabel = *in.SourceLabel
	}
	if in.SourceURL != nil {
		next.SourceURL = *in.SourceURL
	}
	if in.SourceSyncedAt != nil {
		next.SourceSyncedAt = in.SourceSyncedAt
	}
	if err := normalizeRouteRuleFields(&next); err != nil {
		return nil, err
	}

	// Resolve the merged target inside the same transaction. Pool trust is
	// read from the bound pool; chain trust is supplied by the API because it
	// is derived from hops and not stored on the route rule.
	var targetID any
	switch next.TargetType {
	case RouteTargetPool:
		id, err := uuid.Parse(next.TargetID)
		if err != nil {
			return nil, fmt.Errorf("%w: targetId must be a UUID for a pool target", ErrInvalidRouteRule)
		}
		var name, trust string
		err = tx.QueryRow(ctx,
			`SELECT name, min_trust_class FROM pools WHERE tenant_id=$1 AND id=$2`,
			scope.TenantID, id).Scan(&name, &trust)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("%w: pool target not found", ErrNotFound)
		}
		if err != nil {
			return nil, fmt.Errorf("load route target pool: %w", err)
		}
		poolRank, _ := TrustRank(trust)
		ruleRank, _ := TrustRank(next.MinTrustClass)
		if poolRank > ruleRank {
			return nil, fmt.Errorf("%w: pool %q floor %s is weaker than rule %s", ErrRouteTrustMismatch, name, trust, next.MinTrustClass)
		}
		next.TargetID = id.String()
		next.TargetName = name
		next.TargetTrustClass = trust
		targetID = id
	case RouteTargetChain:
		id, err := uuid.Parse(next.TargetID)
		if err != nil {
			return nil, fmt.Errorf("%w: targetId must be a UUID for a chain target", ErrInvalidRouteRule)
		}
		var name string
		err = tx.QueryRow(ctx,
			`SELECT name FROM chains WHERE tenant_id=$1 AND id=$2`,
			scope.TenantID, id).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("%w: chain target not found", ErrNotFound)
		}
		if err != nil {
			return nil, fmt.Errorf("load route target chain: %w", err)
		}
		chainTrust := strings.TrimSpace(in.TargetTrustClass)
		if !ValidPoolTrustClass(chainTrust) {
			return nil, fmt.Errorf("%w: chain target requires a valid resolved trust class", ErrInvalidRouteRule)
		}
		chainRank, _ := TrustRank(chainTrust)
		ruleRank, _ := TrustRank(next.MinTrustClass)
		if chainRank > ruleRank {
			return nil, fmt.Errorf("%w: chain %q trust %s is weaker than rule %s", ErrRouteTrustMismatch, name, chainTrust, next.MinTrustClass)
		}
		next.TargetID = id.String()
		next.TargetName = name
		next.TargetTrustClass = chainTrust
		targetID = id
	case RouteTargetGroup:
		next.TargetName = next.TargetGroup
	case RouteTargetNodes:
		ids, err := resolveTargetNodes(ctx, tx, scope.TenantID, next.TargetNodeIDs)
		if err != nil {
			return nil, err
		}
		next.TargetNodeIDs = ids
		next.TargetName = fmt.Sprintf("%d nodes", len(ids))
	case RouteTargetTag:
		next.TargetName = next.TargetTag
	}

	targetNodeIDs := next.TargetNodeIDs
	if targetNodeIDs == nil {
		targetNodeIDs = []string{}
	}
	next.TargetNodeIDs = targetNodeIDs

	matchJSON, err := json.Marshal(next.Match)
	if err != nil {
		return nil, fmt.Errorf("marshal route match: %w", err)
	}
	err = tx.QueryRow(ctx,
		`UPDATE route_rules
		 SET rule_set_id=$3, name=$4, priority=$5, "match"=$6::jsonb, target_type=$7, target_id=$8, target_group=$9,
		     target_node_ids=$10::uuid[], target_tag=$11, target_strategy=$12, min_trust_class=$13, enabled=$14,
		     source_label=$15, source_url=$16, source_synced_at=$17,
		     version=version+1, updated_at=now()
		 WHERE tenant_id=$1 AND id=$2
		 RETURNING version, created_at, updated_at`,
		scope.TenantID, ruleID, next.RuleSetID, next.Name, next.Priority, string(matchJSON),
		next.TargetType, targetID, next.TargetGroup, targetNodeIDs, next.TargetTag, next.TargetStrategy,
		next.MinTrustClass, next.Enabled,
		next.SourceLabel, next.SourceURL, next.SourceSyncedAt).
		Scan(&next.Version, &next.CreatedAt, &next.UpdatedAt)
	if err != nil {
		if isRouteRuleNameUniqueViolation(err) {
			return nil, ErrRouteRuleNameExists
		}
		return nil, fmt.Errorf("update route rule: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &next, nil
}

// Reorder updates the priorities of the supplied rules in one transaction.
// The update is partial: rules absent from items keep their priority. Every id
// must belong to the tenant; if any does not, nothing is changed. Duplicate
// ids are rejected. Duplicate priorities are allowed.
func (r *RouteRuleRepository) Reorder(ctx context.Context, scope TenantScope, items []RouteRulePriority) ([]RouteRule, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("%w: at least one route rule priority is required", ErrInvalidRouteRule)
	}
	ids := make([]string, 0, len(items))
	priorities := make([]int32, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		id, err := parseUUID("route rule id", item.ID)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidRouteRule, err)
		}
		if _, ok := seen[id]; ok {
			return nil, fmt.Errorf("%w: duplicate route rule id %q", ErrInvalidRouteRule, item.ID)
		}
		if err := validateRouteRulePriority(item.Priority); err != nil {
			return nil, err
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
		priorities = append(priorities, int32(item.Priority))
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Verify the whole set belongs to the tenant before touching any row.
	var found int
	var ruleSetID string
	if err := tx.QueryRow(ctx,
		`SELECT count(*), COALESCE(min(rule_set_id::text), '') FROM route_rules WHERE tenant_id=$1 AND id = ANY($2::uuid[])`,
		scope.TenantID, ids).Scan(&found, &ruleSetID); err != nil {
		return nil, fmt.Errorf("verify route rule order: %w", err)
	}
	if found != len(items) {
		return nil, ErrNotFound
	}
	tag, err := tx.Exec(ctx,
		`UPDATE route_rules rr
		 SET priority = v.priority, updated_at = now()
		 FROM unnest($2::uuid[], $3::int[]) AS v(id, priority)
		 WHERE rr.tenant_id=$1 AND rr.id = v.id`,
		scope.TenantID, ids, priorities)
	if err != nil {
		return nil, fmt.Errorf("reorder route rules: %w", err)
	}
	if int(tag.RowsAffected()) != len(items) {
		return nil, ErrNotFound
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return r.ListByRuleSet(ctx, scope, ruleSetID)
}

// List returns every rule in the tenant's default rule set in evaluation
// order (priority asc, id asc). Target pool metadata is joined in for pool
// targets.
func (r *RouteRuleRepository) List(ctx context.Context, scope TenantScope) ([]RouteRule, error) {
	return r.ListByRuleSet(ctx, scope, "")
}

// ListEnabled returns enabled rules only from the tenant's default rule set,
// in evaluation order. The tester and the future renderer use this.
func (r *RouteRuleRepository) ListEnabled(ctx context.Context, scope TenantScope) ([]RouteRule, error) {
	return r.ListEnabledByRuleSet(ctx, scope, "")
}

// ListByRuleSet returns every rule in one rule set in evaluation order. An
// empty ruleSetID resolves to the tenant's default rule set.
func (r *RouteRuleRepository) ListByRuleSet(ctx context.Context, scope TenantScope, ruleSetID string) ([]RouteRule, error) {
	return r.list(ctx, scope, ruleSetID, false)
}

// ListEnabledByRuleSet returns enabled rules only from one rule set in
// evaluation order. An empty ruleSetID resolves to the tenant's default rule
// set.
func (r *RouteRuleRepository) ListEnabledByRuleSet(ctx context.Context, scope TenantScope, ruleSetID string) ([]RouteRule, error) {
	return r.list(ctx, scope, ruleSetID, true)
}

func (r *RouteRuleRepository) list(ctx context.Context, scope TenantScope, ruleSetID string, enabledOnly bool) ([]RouteRule, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	resolvedID, err := r.resolveRuleSetID(ctx, scope, ruleSetID)
	if err != nil {
		return nil, err
	}
	where := `rr.tenant_id=$1 AND rr.rule_set_id=$2`
	if enabledOnly {
		where += ` AND rr.enabled`
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT `+routeRuleColumns+`
		 FROM route_rules rr
		 LEFT JOIN pools p
		   ON p.tenant_id = rr.tenant_id AND p.id = rr.target_id AND rr.target_type = 'pool'
		 LEFT JOIN chains c
		   ON c.tenant_id = rr.tenant_id AND c.id = rr.target_id AND rr.target_type = 'chain'
		 WHERE `+where+`
		 ORDER BY rr.priority ASC, rr.id ASC`, scope.TenantID, resolvedID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]RouteRule, 0)
	for rows.Next() {
		rule, err := scanRouteRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *rule)
	}
	return out, rows.Err()
}

func (r *RouteRuleRepository) Get(ctx context.Context, scope TenantScope, id string) (*RouteRule, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	ruleID, err := parseUUID("route rule id", id)
	if err != nil {
		return nil, err
	}
	row := r.store.pool.QueryRow(ctx,
		`SELECT `+routeRuleColumns+`
		 FROM route_rules rr
		 LEFT JOIN pools p
		   ON p.tenant_id = rr.tenant_id AND p.id = rr.target_id AND rr.target_type = 'pool'
		 LEFT JOIN chains c
		   ON c.tenant_id = rr.tenant_id AND c.id = rr.target_id AND rr.target_type = 'chain'
		 WHERE rr.tenant_id=$1 AND rr.id=$2`, scope.TenantID, ruleID)
	rule, err := scanRouteRule(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return rule, nil
}

func (r *RouteRuleRepository) Delete(ctx context.Context, scope TenantScope, id string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	ruleID, err := parseUUID("route rule id", id)
	if err != nil {
		return err
	}
	tag, err := r.store.pool.Exec(ctx,
		`DELETE FROM route_rules WHERE tenant_id=$1 AND id=$2`, scope.TenantID, ruleID)
	if err != nil {
		return fmt.Errorf("delete route rule: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

const (
	defaultRouteRuleSetName        = "默认全能分流"
	defaultRouteRuleSetDescription = "项目默认分流规则集，涵盖主流 AI、流媒体、开发、社交与国内外分流。"
)

// EnsureDefaultRuleSet returns the tenant's default rule set, creating one
// with the curated starter description when the tenant has none. The insert
// uses ON CONFLICT DO NOTHING so concurrent callers converge on the same row.
func (r *RouteRuleRepository) EnsureDefaultRuleSet(ctx context.Context, scope TenantScope) (*RouteRuleSet, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	set, err := r.defaultRuleSet(ctx, scope)
	if err == nil {
		return set, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if _, err := r.store.pool.Exec(ctx,
		`INSERT INTO route_rule_sets (id, tenant_id, name, description, is_default)
		 VALUES ($1, $2, $3, $4, true)
		 ON CONFLICT DO NOTHING`,
		uuid.NewString(), scope.TenantID, defaultRouteRuleSetName, defaultRouteRuleSetDescription); err != nil {
		return nil, fmt.Errorf("create default route rule set: %w", err)
	}
	return r.defaultRuleSet(ctx, scope)
}

func (r *RouteRuleRepository) defaultRuleSet(ctx context.Context, scope TenantScope) (*RouteRuleSet, error) {
	row := r.store.pool.QueryRow(ctx,
		`SELECT `+routeRuleSetColumns+`
		 FROM route_rule_sets rs
		 WHERE rs.tenant_id=$1 AND rs.is_default
		 LIMIT 1`, scope.TenantID)
	set, err := scanRouteRuleSet(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return set, nil
}

// ListRuleSets returns every rule set in the tenant, default first, each with
// its rule count. The tenant always has at least the default rule set.
func (r *RouteRuleRepository) ListRuleSets(ctx context.Context, scope TenantScope) ([]RouteRuleSet, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if _, err := r.EnsureDefaultRuleSet(ctx, scope); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT `+routeRuleSetColumns+`
		 FROM route_rule_sets rs
		 WHERE rs.tenant_id=$1
		 ORDER BY rs.is_default DESC, rs.created_at ASC, rs.id ASC`, scope.TenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]RouteRuleSet, 0)
	for rows.Next() {
		set, err := scanRouteRuleSet(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *set)
	}
	return out, rows.Err()
}

// GetRuleSet returns one rule set with its rule count, or ErrNotFound.
func (r *RouteRuleRepository) GetRuleSet(ctx context.Context, scope TenantScope, id string) (*RouteRuleSet, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	setID, err := parseUUID("route rule set id", id)
	if err != nil {
		return nil, err
	}
	set, err := scanRouteRuleSet(r.store.pool.QueryRow(ctx,
		`SELECT `+routeRuleSetColumns+`
		 FROM route_rule_sets rs
		 WHERE rs.tenant_id=$1 AND rs.id=$2`, scope.TenantID, setID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return set, nil
}

// CreateRuleSet inserts one rule set. Setting IsDefault clears the previous
// default inside the same transaction. CopyFromID clones every rule from the
// source rule set into the new one.
func (r *RouteRuleRepository) CreateRuleSet(ctx context.Context, scope TenantScope, in CreateRouteRuleSetInput) (*RouteRuleSet, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	name, err := validateRouteRuleSetName(in.Name)
	if err != nil {
		return nil, err
	}
	description := strings.TrimSpace(in.Description)

	var copyFromID string
	if in.CopyFromID != "" {
		id, err := parseUUID("source route rule set id", in.CopyFromID)
		if err != nil {
			return nil, err
		}
		copyFromID = id
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if in.IsDefault {
		if _, err := tx.Exec(ctx,
			`UPDATE route_rule_sets SET is_default=false, updated_at=now()
			 WHERE tenant_id=$1 AND is_default`, scope.TenantID); err != nil {
			return nil, fmt.Errorf("clear default route rule set: %w", err)
		}
	}

	setID := uuid.NewString()
	if _, err := tx.Exec(ctx,
		`INSERT INTO route_rule_sets (id, tenant_id, name, description, is_default)
		 VALUES ($1, $2, $3, $4, $5)`,
		setID, scope.TenantID, name, description, in.IsDefault); err != nil {
		if isRouteRuleSetNameUniqueViolation(err) {
			return nil, ErrRouteRuleNameExists
		}
		return nil, fmt.Errorf("create route rule set: %w", err)
	}

	if copyFromID != "" {
		var exists bool
		err := tx.QueryRow(ctx,
			`SELECT true FROM route_rule_sets WHERE tenant_id=$1 AND id=$2`,
			scope.TenantID, copyFromID).Scan(&exists)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("load source route rule set: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO route_rules
			 (id, tenant_id, rule_set_id, name, priority, "match", target_type, target_id, target_group,
			  target_node_ids, target_tag, target_strategy, min_trust_class, enabled, version, source_label, source_url, source_synced_at)
			 SELECT gen_random_uuid(), tenant_id, $3, name, priority, "match", target_type, target_id, target_group,
			        target_node_ids, target_tag, target_strategy, min_trust_class, enabled, version, source_label, source_url, source_synced_at
			 FROM route_rules
			 WHERE tenant_id=$1 AND rule_set_id=$2`,
			scope.TenantID, copyFromID, setID); err != nil {
			return nil, fmt.Errorf("copy route rules: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return r.GetRuleSet(ctx, scope, setID)
}

// UpdateRuleSet applies a partial change to one rule set. The default rule set
// cannot be demoted; promoting another rule set clears the previous default in
// the same transaction. Duplicate names are ErrRouteRuleNameExists.
func (r *RouteRuleRepository) UpdateRuleSet(ctx context.Context, scope TenantScope, id string, in UpdateRouteRuleSetInput) (*RouteRuleSet, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	setID, err := parseUUID("route rule set id", id)
	if err != nil {
		return nil, err
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var currentIsDefault bool
	err = tx.QueryRow(ctx,
		`SELECT is_default FROM route_rule_sets WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
		scope.TenantID, setID).Scan(&currentIsDefault)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load route rule set: %w", err)
	}

	var nameArg, descArg, isDefaultArg any
	if in.Name != nil {
		name, err := validateRouteRuleSetName(*in.Name)
		if err != nil {
			return nil, err
		}
		nameArg = name
	}
	if in.Description != nil {
		descArg = strings.TrimSpace(*in.Description)
	}
	if in.IsDefault != nil {
		if currentIsDefault && !*in.IsDefault {
			return nil, fmt.Errorf("%w: cannot unset the default route rule set", ErrInvalidRouteRule)
		}
		if !currentIsDefault && *in.IsDefault {
			if _, err := tx.Exec(ctx,
				`UPDATE route_rule_sets SET is_default=false, updated_at=now()
				 WHERE tenant_id=$1 AND is_default AND id<>$2`, scope.TenantID, setID); err != nil {
				return nil, fmt.Errorf("clear default route rule set: %w", err)
			}
		}
		isDefaultArg = *in.IsDefault
	}

	if _, err := tx.Exec(ctx,
		`UPDATE route_rule_sets
		 SET name = COALESCE($3::text, name),
		     description = COALESCE($4::text, description),
		     is_default = COALESCE($5::bool, is_default),
		     updated_at = now()
		 WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, setID, nameArg, descArg, isDefaultArg); err != nil {
		if isRouteRuleSetNameUniqueViolation(err) {
			return nil, ErrRouteRuleNameExists
		}
		return nil, fmt.Errorf("update route rule set: %w", err)
	}

	set, err := scanRouteRuleSet(tx.QueryRow(ctx,
		`SELECT `+routeRuleSetColumns+`
		 FROM route_rule_sets rs
		 WHERE rs.tenant_id=$1 AND rs.id=$2`, scope.TenantID, setID))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return set, nil
}

// DeleteRuleSet removes a non-default rule set and its rules via ON DELETE
// CASCADE. The default rule set cannot be deleted.
func (r *RouteRuleRepository) DeleteRuleSet(ctx context.Context, scope TenantScope, id string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	setID, err := parseUUID("route rule set id", id)
	if err != nil {
		return err
	}
	var isDefault bool
	err = r.store.pool.QueryRow(ctx,
		`SELECT is_default FROM route_rule_sets WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, setID).Scan(&isDefault)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("load route rule set: %w", err)
	}
	if isDefault {
		return fmt.Errorf("%w: cannot delete the default route rule set", ErrInvalidRouteRule)
	}
	tag, err := r.store.pool.Exec(ctx,
		`DELETE FROM route_rule_sets WHERE tenant_id=$1 AND id=$2`, scope.TenantID, setID)
	if err != nil {
		return fmt.Errorf("delete route rule set: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// resolveRuleSetID maps an empty rule set id to the tenant's default rule set
// and otherwise validates the id format. It does not verify that the rule set
// exists; use ensureRuleSetExists for writes.
func (r *RouteRuleRepository) resolveRuleSetID(ctx context.Context, scope TenantScope, ruleSetID string) (string, error) {
	if ruleSetID == "" {
		set, err := r.EnsureDefaultRuleSet(ctx, scope)
		if err != nil {
			return "", err
		}
		return set.ID, nil
	}
	return parseUUID("route rule set id", ruleSetID)
}

// ensureRuleSetExists validates the id format and verifies the rule set exists
// in the tenant. A missing or cross-tenant rule set is ErrNotFound.
func (r *RouteRuleRepository) ensureRuleSetExists(ctx context.Context, q routeRuleQuerier, scope TenantScope, ruleSetID string) (string, error) {
	id, err := parseUUID("route rule set id", ruleSetID)
	if err != nil {
		return "", err
	}
	var exists bool
	err = q.QueryRow(ctx,
		`SELECT true FROM route_rule_sets WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, id).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("load route rule set: %w", err)
	}
	return id, nil
}

type routeRuleQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func resolveTargetNodes(ctx context.Context, q routeRuleQuerier, tenantID string, raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("%w: targetNodeIds is required for a nodes target", ErrInvalidRouteRule)
	}
	seen := make(map[string]struct{}, len(raw))
	ids := make([]string, 0, len(raw))
	for _, rawID := range raw {
		parsed, err := uuid.Parse(strings.TrimSpace(rawID))
		if err != nil {
			return nil, fmt.Errorf("%w: targetNodeIds must be valid UUIDs", ErrInvalidRouteRule)
		}
		id := parsed.String()
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	var found int
	if err := q.QueryRow(ctx,
		`SELECT count(*) FROM nodes WHERE tenant_id=$1 AND id = ANY($2::uuid[])`,
		tenantID, ids).Scan(&found); err != nil {
		return nil, fmt.Errorf("verify route target nodes: %w", err)
	}
	if found != len(ids) {
		return nil, ErrNotFound
	}
	return ids, nil
}

func validateRouteRuleSetName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if n == "" {
		return "", fmt.Errorf("%w: name is required", ErrInvalidRouteRule)
	}
	if len(n) > maxRouteRuleNameLen {
		return "", fmt.Errorf("%w: name must be at most %d bytes", ErrInvalidRouteRule, maxRouteRuleNameLen)
	}
	for _, r := range n {
		if unicode.IsControl(r) || r == 0x2028 || r == 0x2029 {
			return "", fmt.Errorf("%w: name must not contain control characters", ErrInvalidRouteRule)
		}
	}
	return n, nil
}

func isRouteRuleSetNameUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return false
	}
	return strings.Contains(pgErr.ConstraintName, "name")
}

// poolTarget returns a pool's name and min trust floor, scoped to the tenant.
// A missing or cross-tenant pool is ErrNotFound.
func (r *RouteRuleRepository) poolTarget(ctx context.Context, scope TenantScope, id string) (string, string, error) {
	var name, trust string
	err := r.store.pool.QueryRow(ctx,
		`SELECT name, min_trust_class FROM pools WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, id).Scan(&name, &trust)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", fmt.Errorf("%w: pool target not found", ErrNotFound)
	}
	if err != nil {
		return "", "", fmt.Errorf("load route target pool: %w", err)
	}
	return name, trust, nil
}

func (r *RouteRuleRepository) chainTarget(ctx context.Context, scope TenantScope, id string) (string, error) {
	var name string
	err := r.store.pool.QueryRow(ctx,
		`SELECT name FROM chains WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, id).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("%w: chain target not found", ErrNotFound)
	}
	if err != nil {
		return "", fmt.Errorf("load route target chain: %w", err)
	}
	return name, nil
}

const routeRuleColumns = `rr.id::text, rr.tenant_id::text, rr.rule_set_id::text, rr.name, rr.priority, rr."match"::text,
	rr.target_type, COALESCE(rr.target_id::text, ''), rr.target_group,
	COALESCE(rr.target_node_ids::text[], ARRAY[]::text[]), rr.target_tag,
	COALESCE(rr.target_strategy, ''),
	rr.min_trust_class, rr.enabled, rr.version, rr.source_label, rr.source_url, rr.source_synced_at,
	rr.created_at, rr.updated_at,
	COALESCE(p.name, c.name, NULLIF(rr.target_group, ''), ''), COALESCE(p.min_trust_class, '')`

const routeRuleSetColumns = `rs.id::text, rs.tenant_id::text, rs.name, rs.description, rs.is_default,
	(SELECT count(*)::int FROM route_rules rr WHERE rr.tenant_id = rs.tenant_id AND rr.rule_set_id = rs.id),
	rs.created_at, rs.updated_at`

type routeRuleScanner interface {
	Scan(dest ...any) error
}

func scanRouteRule(row routeRuleScanner) (*RouteRule, error) {
	var rule RouteRule
	var matchJSON string
	if err := row.Scan(&rule.ID, &rule.TenantID, &rule.RuleSetID, &rule.Name, &rule.Priority, &matchJSON,
		&rule.TargetType, &rule.TargetID, &rule.TargetGroup, &rule.TargetNodeIDs, &rule.TargetTag,
		&rule.TargetStrategy,
		&rule.MinTrustClass, &rule.Enabled, &rule.Version, &rule.SourceLabel, &rule.SourceURL, &rule.SourceSyncedAt,
		&rule.CreatedAt, &rule.UpdatedAt,
		&rule.TargetName, &rule.TargetTrustClass); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(matchJSON), &rule.Match); err != nil {
		return nil, fmt.Errorf("decode route match: %w", err)
	}
	if rule.TargetNodeIDs == nil {
		rule.TargetNodeIDs = []string{}
	}
	switch rule.TargetType {
	case RouteTargetTag:
		rule.TargetName = rule.TargetTag
	case RouteTargetNodes:
		if rule.TargetName == "" {
			rule.TargetName = fmt.Sprintf("%d nodes", len(rule.TargetNodeIDs))
		}
	}
	return &rule, nil
}

// scanRouteRuleBase decodes a route_rules row without the derived pool/chain
// join columns. Update uses it to lock and merge the stored rule first.
func scanRouteRuleBase(row routeRuleScanner) (*RouteRule, error) {
	var rule RouteRule
	var matchJSON string
	if err := row.Scan(&rule.ID, &rule.TenantID, &rule.RuleSetID, &rule.Name, &rule.Priority, &matchJSON,
		&rule.TargetType, &rule.TargetID, &rule.TargetGroup, &rule.TargetNodeIDs, &rule.TargetTag,
		&rule.TargetStrategy,
		&rule.MinTrustClass, &rule.Enabled, &rule.Version, &rule.SourceLabel, &rule.SourceURL, &rule.SourceSyncedAt,
		&rule.CreatedAt, &rule.UpdatedAt); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(matchJSON), &rule.Match); err != nil {
		return nil, fmt.Errorf("decode route match: %w", err)
	}
	if rule.TargetNodeIDs == nil {
		rule.TargetNodeIDs = []string{}
	}
	return &rule, nil
}

func scanRouteRuleSet(row routeRuleScanner) (*RouteRuleSet, error) {
	var set RouteRuleSet
	if err := row.Scan(&set.ID, &set.TenantID, &set.Name, &set.Description, &set.IsDefault, &set.RuleCount,
		&set.CreatedAt, &set.UpdatedAt); err != nil {
		return nil, err
	}
	return &set, nil
}

// UpsertByName creates or updates a route rule matching lower(name) inside the
// resolved rule set for idempotent built-in GitHub rule synchronization. An
// empty RuleSetID resolves to the tenant's default rule set.
func (r *RouteRuleRepository) UpsertByName(ctx context.Context, scope TenantScope, in CreateRouteRuleInput) (*RouteRule, bool, error) {
	if err := scope.Validate(); err != nil {
		return nil, false, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, false, fmt.Errorf("%w: name is required", ErrInvalidRouteRule)
	}
	ruleSetID := in.RuleSetID
	if ruleSetID == "" {
		set, err := r.EnsureDefaultRuleSet(ctx, scope)
		if err != nil {
			return nil, false, err
		}
		ruleSetID = set.ID
		in.RuleSetID = ruleSetID
	} else {
		id, err := r.ensureRuleSetExists(ctx, r.store.pool, scope, ruleSetID)
		if err != nil {
			return nil, false, err
		}
		ruleSetID = id
		in.RuleSetID = id
	}
	var existingID string
	err := r.store.pool.QueryRow(ctx, `
		SELECT id::text FROM route_rules
		WHERE tenant_id = $1 AND rule_set_id = $2 AND lower(name) = lower($3)
		LIMIT 1
	`, scope.TenantID, ruleSetID, name).Scan(&existingID)
	if errors.Is(err, pgx.ErrNoRows) {
		created, err := r.Create(ctx, scope, in)
		if err != nil {
			return nil, false, err
		}
		return created, true, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("find route rule by name: %w", err)
	}
	m := in.Match
	tt := in.TargetType
	tid := in.TargetID
	tg := in.TargetGroup
	tni := in.TargetNodeIDs
	ttag := in.TargetTag
	mtc := in.MinTrustClass
	sl := in.SourceLabel
	su := in.SourceURL
	upd := UpdateRouteRuleInput{
		Name:             &name,
		Priority:         in.Priority,
		Match:            &m,
		TargetType:       &tt,
		TargetID:         &tid,
		TargetGroup:      &tg,
		TargetNodeIDs:    &tni,
		TargetTag:        &ttag,
		TargetTrustClass: in.TargetTrustClass,
		MinTrustClass:    &mtc,
		Enabled:          in.Enabled,
		SourceLabel:      &sl,
		SourceURL:        &su,
		SourceSyncedAt:   in.SourceSyncedAt,
	}
	if ts := strings.TrimSpace(in.TargetStrategy); ts != "" {
		upd.TargetStrategy = &ts
	}
	updated, err := r.Update(ctx, scope, existingID, upd)
	if err != nil {
		return nil, false, err
	}
	return updated, false, nil
}

func isRouteRuleNameUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return false
	}
	return strings.Contains(pgErr.ConstraintName, "name")
}

func normalizeCreateRouteRuleInput(tenantID string, in CreateRouteRuleInput) (*RouteRule, error) {
	priority := DefaultRoutePriority
	if in.Priority != nil {
		priority = *in.Priority
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	rule := &RouteRule{
		ID:             uuid.NewString(),
		TenantID:       tenantID,
		RuleSetID:      in.RuleSetID,
		Name:           in.Name,
		Priority:       priority,
		Match:          in.Match,
		TargetType:     in.TargetType,
		TargetID:       in.TargetID,
		TargetGroup:    in.TargetGroup,
		TargetNodeIDs:  in.TargetNodeIDs,
		TargetTag:      in.TargetTag,
		TargetStrategy: in.TargetStrategy,
		MinTrustClass:  in.MinTrustClass,
		Enabled:        enabled,
		Version:        1,
		SourceLabel:    in.SourceLabel,
		SourceURL:      in.SourceURL,
		SourceSyncedAt: in.SourceSyncedAt,
	}
	if err := normalizeRouteRuleFields(rule); err != nil {
		return nil, err
	}
	return rule, nil
}

// normalizeRouteRuleFields trims and validates the name, priority, matcher,
// target shape and trust class of rule in place. Create and Update share it so
// both paths enforce identical rules; target existence and trust-floor checks
// stay in the caller because they need a repository lookup.
func normalizeRouteRuleFields(rule *RouteRule) error {
	name := strings.TrimSpace(rule.Name)
	if name == "" {
		return fmt.Errorf("%w: name is required", ErrInvalidRouteRule)
	}
	if len(name) > maxRouteRuleNameLen {
		return fmt.Errorf("%w: name must be at most %d bytes", ErrInvalidRouteRule, maxRouteRuleNameLen)
	}
	for _, r := range name {
		if unicode.IsControl(r) || r == 0x2028 || r == 0x2029 {
			return fmt.Errorf("%w: name must not contain control characters", ErrInvalidRouteRule)
		}
	}
	if err := validateRouteRulePriority(rule.Priority); err != nil {
		return err
	}

	match, err := NormalizeRouteMatch(rule.Match)
	if err != nil {
		return err
	}

	targetType := strings.TrimSpace(rule.TargetType)
	switch targetType {
	case RouteTargetPool:
	case RouteTargetChain:
	case RouteTargetGroup:
	case RouteTargetNodes:
	case RouteTargetTag:
	case RouteTargetProxy, RouteTargetDirect, RouteTargetReject:
	default:
		return fmt.Errorf("%w: targetType must be pool, chain, group, nodes, tag, proxy, direct or reject", ErrInvalidRouteRule)
	}

	targetID := strings.TrimSpace(rule.TargetID)
	targetGroup := strings.TrimSpace(rule.TargetGroup)
	switch targetType {
	case RouteTargetPool:
		if targetID == "" {
			return fmt.Errorf("%w: targetId is required for a pool target", ErrInvalidRouteRule)
		}
		if _, err := uuid.Parse(targetID); err != nil {
			return fmt.Errorf("%w: targetId must be a UUID for a pool target", ErrInvalidRouteRule)
		}
		targetGroup = ""
	case RouteTargetChain:
		if targetID == "" {
			return fmt.Errorf("%w: targetId is required for a chain target", ErrInvalidRouteRule)
		}
		if _, err := uuid.Parse(targetID); err != nil {
			return fmt.Errorf("%w: targetId must be a UUID for a chain target", ErrInvalidRouteRule)
		}
		targetGroup = ""
	case RouteTargetGroup:
		if targetID != "" {
			return fmt.Errorf("%w: targetId must be empty for a group target", ErrInvalidRouteRule)
		}
		if targetGroup == "" {
			return fmt.Errorf("%w: targetGroup is required for a group target", ErrInvalidRouteRule)
		}
		if len(targetGroup) > maxRouteRuleNameLen {
			return fmt.Errorf("%w: targetGroup must be at most %d bytes", ErrInvalidRouteRule, maxRouteRuleNameLen)
		}
		for _, r := range targetGroup {
			if unicode.IsControl(r) || r == 0x2028 || r == 0x2029 {
				return fmt.Errorf("%w: targetGroup must not contain control characters", ErrInvalidRouteRule)
			}
		}
	case RouteTargetNodes:
		if targetID != "" {
			return fmt.Errorf("%w: targetId must be empty for a nodes target", ErrInvalidRouteRule)
		}
		targetGroup = ""
		if len(rule.TargetNodeIDs) == 0 {
			return fmt.Errorf("%w: targetNodeIds is required for a nodes target", ErrInvalidRouteRule)
		}
		seen := make(map[string]struct{}, len(rule.TargetNodeIDs))
		ids := make([]string, 0, len(rule.TargetNodeIDs))
		for _, rawID := range rule.TargetNodeIDs {
			parsed, err := uuid.Parse(strings.TrimSpace(rawID))
			if err != nil {
				return fmt.Errorf("%w: targetNodeIds must be valid UUIDs", ErrInvalidRouteRule)
			}
			id := parsed.String()
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
		rule.TargetNodeIDs = ids
	case RouteTargetTag:
		if targetID != "" {
			return fmt.Errorf("%w: targetId must be empty for a tag target", ErrInvalidRouteRule)
		}
		targetGroup = ""
		tag := strings.TrimSpace(rule.TargetTag)
		if tag == "" {
			return fmt.Errorf("%w: targetTag is required for a tag target", ErrInvalidRouteRule)
		}
		if len(tag) > maxRouteRuleNameLen {
			return fmt.Errorf("%w: targetTag must be at most %d bytes", ErrInvalidRouteRule, maxRouteRuleNameLen)
		}
		for _, r := range tag {
			if unicode.IsControl(r) || r == 0x2028 || r == 0x2029 {
				return fmt.Errorf("%w: targetTag must not contain control characters", ErrInvalidRouteRule)
			}
		}
		rule.TargetTag = tag
	default:
		if targetID != "" {
			return fmt.Errorf("%w: targetId must be empty for a %s target", ErrInvalidRouteRule, targetType)
		}
		targetGroup = ""
	}

	if targetType != RouteTargetNodes {
		rule.TargetNodeIDs = nil
	}
	if targetType != RouteTargetTag {
		rule.TargetTag = ""
	}

	strategy := strings.TrimSpace(rule.TargetStrategy)
	if targetType != RouteTargetTag && targetType != RouteTargetNodes {
		strategy = ""
	} else if !model.ValidRouteTargetStrategy(strategy) {
		return fmt.Errorf("%w: targetStrategy must be url-test, sticky-sessions, consistent-hashing, round-robin, fallback or select", ErrInvalidRouteRule)
	}
	rule.TargetStrategy = strategy

	trust := strings.TrimSpace(rule.MinTrustClass)
	if !ValidPoolTrustClass(trust) {
		return fmt.Errorf("%w: minTrustClass must be T0..T4", ErrInvalidRouteRule)
	}

	rule.Name = name
	rule.Match = match
	rule.TargetType = targetType
	rule.TargetID = targetID
	rule.TargetGroup = targetGroup
	rule.MinTrustClass = trust
	rule.SourceLabel = strings.TrimSpace(rule.SourceLabel)
	rule.SourceURL = strings.TrimSpace(rule.SourceURL)
	return nil
}

func validateRouteRulePriority(priority int) error {
	if priority < MinRoutePriority || priority > MaxRoutePriority {
		return fmt.Errorf("%w: priority must be between %d and %d", ErrInvalidRouteRule, MinRoutePriority, MaxRoutePriority)
	}
	return nil
}

// NormalizeRouteMatch validates one matcher and returns its canonical form.
// Unknown types and out-of-range values are rejected; domain values are
// lowercased while CIDRs and ports are canonicalized.
func NormalizeRouteMatch(m RouteMatch) (RouteMatch, error) {
	switch m.Type {
	case RouteMatchDomain, RouteMatchDomainSuffix:
		name, err := NormalizeHostname(m.Value)
		if err != nil {
			return RouteMatch{}, fmt.Errorf("%w: %s: %v", ErrInvalidRouteRule, m.Type, err)
		}
		return RouteMatch{Type: m.Type, Value: name}, nil
	case RouteMatchIPCIDR:
		if m.Value == "" || m.Value != strings.TrimSpace(m.Value) {
			return RouteMatch{}, fmt.Errorf("%w: ip_cidr value is required and must not have surrounding whitespace", ErrInvalidRouteRule)
		}
		_, network, err := net.ParseCIDR(m.Value)
		if err != nil {
			return RouteMatch{}, fmt.Errorf("%w: ip_cidr %q is not a valid CIDR", ErrInvalidRouteRule, m.Value)
		}
		return RouteMatch{Type: RouteMatchIPCIDR, Value: network.String()}, nil
	case RouteMatchSourceIP:
		if m.Value == "" || m.Value != strings.TrimSpace(m.Value) {
			return RouteMatch{}, fmt.Errorf("%w: source value is required and must not have surrounding whitespace", ErrInvalidRouteRule)
		}
		_, network, err := net.ParseCIDR(m.Value)
		if err != nil {
			return RouteMatch{}, fmt.Errorf("%w: source %q is not a valid CIDR", ErrInvalidRouteRule, m.Value)
		}
		return RouteMatch{Type: RouteMatchSourceIP, Value: network.String()}, nil
	case RouteMatchPort:
		if m.Value == "" || m.Value != strings.TrimSpace(m.Value) {
			return RouteMatch{}, fmt.Errorf("%w: port value is required and must not have surrounding whitespace", ErrInvalidRouteRule)
		}
		port, err := strconv.Atoi(m.Value)
		if err != nil || port < 1 || port > 65535 {
			return RouteMatch{}, fmt.Errorf("%w: port must be an integer between 1 and 65535", ErrInvalidRouteRule)
		}
		return RouteMatch{Type: RouteMatchPort, Value: strconv.Itoa(port)}, nil
	case RouteMatchGeoIP:
		country := strings.ToUpper(strings.TrimSpace(m.Value))
		if len(country) != 2 {
			return RouteMatch{}, fmt.Errorf("%w: geoip value must be a two-letter country code", ErrInvalidRouteRule)
		}
		for i := 0; i < len(country); i++ {
			if country[i] < 'A' || country[i] > 'Z' {
				return RouteMatch{}, fmt.Errorf("%w: geoip value must be a two-letter country code", ErrInvalidRouteRule)
			}
		}
		return RouteMatch{Type: RouteMatchGeoIP, Value: country}, nil
	case RouteMatchGeoSite:
		category := strings.ToLower(strings.TrimSpace(m.Value))
		if category == "" || len(category) > 128 {
			return RouteMatch{}, fmt.Errorf("%w: geosite value is required and must be at most 128 bytes", ErrInvalidRouteRule)
		}
		for _, r := range category {
			allowed := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.'
			if !allowed {
				return RouteMatch{}, fmt.Errorf("%w: geosite value may contain only letters, digits, '.', '-' or '_'", ErrInvalidRouteRule)
			}
		}
		return RouteMatch{Type: RouteMatchGeoSite, Value: category}, nil
	case "":
		return RouteMatch{}, fmt.Errorf("%w: match.type is required", ErrInvalidRouteRule)
	default:
		return RouteMatch{}, fmt.Errorf("%w: unknown match type %q (want domain, domain_suffix, ip_cidr, port, geoip, geosite or source)", ErrInvalidRouteRule, m.Type)
	}
}

// TrustRank maps a trust class to a rank where T0 is the strictest (0) and T4
// the loosest (4). The second return is false for an unknown class.
func TrustRank(class string) (int, bool) {
	switch class {
	case "T0":
		return 0, true
	case "T1":
		return 1, true
	case "T2":
		return 2, true
	case "T3":
		return 3, true
	case "T4":
		return 4, true
	default:
		return 0, false
	}
}

// CreateBatch inserts many rules in one transaction.
//
// Seeding a fresh tenant writes the whole built-in catalogue at once. Doing
// that through Create would cost one rule-set lookup and one round trip per
// rule, which is hundreds of statements on a slow disk. This shares the
// rule-set resolution and the normalisation, then sends the rows with a single
// COPY-style batch.
//
// Inputs that fail validation are skipped rather than aborting the batch: the
// catalogue is built-in data, so one bad entry must not leave a tenant with no
// rules at all. The number actually written is returned.
func (r *RouteRuleRepository) CreateBatch(ctx context.Context, scope TenantScope, inputs []CreateRouteRuleInput) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	if len(inputs) == 0 {
		return 0, nil
	}
	set, err := r.EnsureDefaultRuleSet(ctx, scope)
	if err != nil {
		return 0, err
	}

	type row struct {
		rule      *RouteRule
		matchJSON []byte
	}
	rows := make([]row, 0, len(inputs))
	for _, in := range inputs {
		in.RuleSetID = set.ID
		rule, err := normalizeCreateRouteRuleInput(scope.TenantID, in)
		if err != nil {
			continue
		}
		rule.RuleSetID = set.ID
		switch rule.TargetType {
		case RouteTargetGroup:
			rule.TargetName = rule.TargetGroup
		case RouteTargetTag:
			rule.TargetName = rule.TargetTag
		}
		if rule.TargetNodeIDs == nil {
			rule.TargetNodeIDs = []string{}
		}
		matchJSON, err := json.Marshal(rule.Match)
		if err != nil {
			continue
		}
		rows = append(rows, row{rule: rule, matchJSON: matchJSON})
	}
	if len(rows) == 0 {
		return 0, nil
	}

	batch := &pgx.Batch{}
	for _, item := range rows {
		rule := item.rule
		batch.Queue(
			`INSERT INTO route_rules
			 (id, tenant_id, rule_set_id, name, priority, "match", target_type, target_id, target_group,
			  target_node_ids, target_tag, target_strategy, min_trust_class, enabled, version, source_label, source_url, source_synced_at)
			 VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8,$9,$10::uuid[],$11,$12,$13,$14,$15,$16,$17,$18)
			 ON CONFLICT DO NOTHING`,
			rule.ID, rule.TenantID, rule.RuleSetID, rule.Name, rule.Priority, string(item.matchJSON),
			rule.TargetType, nil, rule.TargetGroup, rule.TargetNodeIDs, rule.TargetTag,
			rule.TargetStrategy, rule.MinTrustClass, rule.Enabled, rule.Version,
			rule.SourceLabel, rule.SourceURL, rule.SourceSyncedAt)
	}

	results := r.store.pool.SendBatch(ctx, batch)
	defer results.Close()
	written := 0
	for range rows {
		tag, err := results.Exec()
		if err != nil {
			if isRouteRuleNameUniqueViolation(err) {
				continue
			}
			return written, fmt.Errorf("create route rule batch: %w", err)
		}
		// ON CONFLICT DO NOTHING reports success with zero rows affected, so
		// counting Exec successes would claim rows the table never received.
		written += int(tag.RowsAffected())
	}
	return written, nil
}
