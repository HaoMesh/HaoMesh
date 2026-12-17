package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"haomesh/internal/model"
)

const (
	DeliveryFinalProxy  = model.DeliveryFinalProxy
	DeliveryFinalDirect = model.DeliveryFinalDirect

	DeliveryDNSFakeIP    = model.DeliveryDNSFakeIP
	DeliveryDNSRedirHost = model.DeliveryDNSRedirHost

	DeliveryPresetMinimal  = model.DeliveryPresetMinimal
	DeliveryPresetStandard = model.DeliveryPresetStandard
	DeliveryPresetFull     = model.DeliveryPresetFull
	DeliveryPresetCustom   = model.DeliveryPresetCustom

	DefaultExcludeRegex = model.DefaultExcludeRegex

	PolicyGroupTypeSelect      = model.PolicyGroupTypeSelect
	PolicyGroupTypeURLTest     = model.PolicyGroupTypeURLTest
	PolicyGroupTypeFallback    = model.PolicyGroupTypeFallback
	PolicyGroupTypeLoadBalance = model.PolicyGroupTypeLoadBalance

	PolicyNodeModeGroups = model.PolicyNodeModeGroups
	PolicyNodeModeTag    = model.PolicyNodeModeTag
	PolicyNodeModeRegex  = model.PolicyNodeModeRegex
	PolicyNodeModeManual = model.PolicyNodeModeManual
	PolicyNodeModeChain  = model.PolicyNodeModeChain

	PolicyLBStrategyConsistentHashing = model.PolicyLBStrategyConsistentHashing
	PolicyLBStrategyRoundRobin        = model.PolicyLBStrategyRoundRobin
	PolicyLBStrategyStickySessions    = model.PolicyLBStrategyStickySessions
)

// PolicyGroupSpec is the neutral delivery DTO (see internal/model).
type PolicyGroupSpec = model.PolicyGroupSpec

var (
	ErrInvalidDeliveryTemplate  = model.ErrInvalidDeliveryTemplate
	ErrDeliveryTemplateConflict = model.ErrDeliveryTemplateConflict
)

// DeliveryTemplate is the neutral delivery DTO (see internal/model).
type DeliveryTemplate = model.DeliveryTemplate

func DefaultDeliveryTemplate(tenantID string) DeliveryTemplate {
	return model.DefaultDeliveryTemplate(tenantID)
}

// UpsertDeliveryTemplateInput is the neutral upsert DTO (see internal/model).
type UpsertDeliveryTemplateInput = model.UpsertDeliveryTemplateInput

type DeliveryTemplateRepository struct {
	store *Store
}

func NewDeliveryTemplateRepository(s *Store) *DeliveryTemplateRepository {
	return &DeliveryTemplateRepository{store: s}
}

const deliveryTemplateColumns = `
	id::text, tenant_id::text, name, preset, proxy_group_name, enable_auto_group, auto_group_name,
	url_test_url, url_test_interval_sec, url_test_tolerance_ms,
	enable_fallback_group, enable_region_groups, anti_dns_leak,
	exclude_regex, include_regex, include_shared_routing_rules,
	default_final_action, dns_mode, dns_nameservers, policy_groups::text, is_default,
	source_label, source_url, source_synced_at, created_at, updated_at,
	COALESCE(route_rule_set_id::text, '')
`

func scanDeliveryTemplate(row interface{ Scan(...any) error }) (DeliveryTemplate, error) {
	var out DeliveryTemplate
	var policyGroupsJSON string
	err := row.Scan(
		&out.ID, &out.TenantID, &out.Name, &out.Preset, &out.ProxyGroupName, &out.EnableAutoGroup, &out.AutoGroupName,
		&out.URLTestURL, &out.URLTestIntervalSec, &out.URLTestToleranceMs,
		&out.EnableFallbackGroup, &out.EnableRegionGroups, &out.AntiDNSLeak,
		&out.ExcludeRegex, &out.IncludeRegex, &out.IncludeSharedRoutingRules,
		&out.DefaultFinalAction, &out.DNSMode, &out.DNSNameservers, &policyGroupsJSON, &out.IsDefault,
		&out.SourceLabel, &out.SourceURL, &out.SourceSyncedAt, &out.CreatedAt, &out.UpdatedAt, &out.RouteRuleSetID,
	)
	if err != nil {
		return DeliveryTemplate{}, err
	}
	if len(out.DNSNameservers) == 0 {
		out.DNSNameservers = []string{"https://1.1.1.1/dns-query"}
	}
	if strings.TrimSpace(policyGroupsJSON) != "" {
		if err := json.Unmarshal([]byte(policyGroupsJSON), &out.PolicyGroups); err != nil {
			return DeliveryTemplate{}, fmt.Errorf("decode policy_groups: %w", err)
		}
	}
	if out.PolicyGroups == nil {
		out.PolicyGroups = []PolicyGroupSpec{}
	}
	return out, nil
}

// List returns all saved templates for the tenant, ordered default-first.
// When none have been saved yet, a synthetic default template is returned so
// UI selectors always have a ready-to-use option.
func (r *DeliveryTemplateRepository) List(ctx context.Context, scope TenantScope) ([]DeliveryTemplate, error) {
	if r == nil || r.store == nil || r.store.pool == nil {
		return nil, fmt.Errorf("store is not configured")
	}
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx, `
		SELECT `+deliveryTemplateColumns+`
		FROM delivery_templates
		WHERE tenant_id = $1
		ORDER BY is_default DESC, created_at ASC, name ASC
	`, scope.TenantID)
	if err != nil {
		return nil, fmt.Errorf("list delivery templates: %w", err)
	}
	defer rows.Close()

	var list []DeliveryTemplate
	for rows.Next() {
		item, err := scanDeliveryTemplate(rows)
		if err != nil {
			return nil, fmt.Errorf("scan delivery template: %w", err)
		}
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return []DeliveryTemplate{DefaultDeliveryTemplate(scope.TenantID)}, nil
	}
	return list, nil
}

// CountStored reports how many templates are actually persisted for the tenant.
//
// List cannot be used for this: it substitutes DefaultDeliveryTemplate when the
// table is empty, so a caller cannot tell "no rows" from "one saved row".
func (r *DeliveryTemplateRepository) CountStored(ctx context.Context, scope TenantScope) (int, error) {
	if r == nil || r.store == nil || r.store.pool == nil {
		return 0, fmt.Errorf("store is not configured")
	}
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	var n int
	err := r.store.pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM delivery_templates WHERE tenant_id = $1`, scope.TenantID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count delivery templates: %w", err)
	}
	return n, nil
}

// Get returns the tenant's default template (or the first saved template),
// falling back to DefaultDeliveryTemplate when none are stored.
func (r *DeliveryTemplateRepository) Get(ctx context.Context, scope TenantScope) (DeliveryTemplate, error) {
	if r == nil || r.store == nil || r.store.pool == nil {
		return DeliveryTemplate{}, fmt.Errorf("store is not configured")
	}
	if err := scope.Validate(); err != nil {
		return DeliveryTemplate{}, err
	}
	row := r.store.pool.QueryRow(ctx, `
		SELECT `+deliveryTemplateColumns+`
		FROM delivery_templates
		WHERE tenant_id = $1
		ORDER BY is_default DESC, created_at ASC
		LIMIT 1
	`, scope.TenantID)
	out, err := scanDeliveryTemplate(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return DefaultDeliveryTemplate(scope.TenantID), nil
	}
	if err != nil {
		return DeliveryTemplate{}, fmt.Errorf("get delivery template: %w", err)
	}
	return out, nil
}

// GetByID returns one tenant-owned delivery template by UUID.
func (r *DeliveryTemplateRepository) GetByID(ctx context.Context, scope TenantScope, id string) (DeliveryTemplate, error) {
	if r == nil || r.store == nil || r.store.pool == nil {
		return DeliveryTemplate{}, fmt.Errorf("store is not configured")
	}
	if err := scope.Validate(); err != nil {
		return DeliveryTemplate{}, err
	}
	tid, err := parseUUID("delivery template id", id)
	if err != nil {
		return DeliveryTemplate{}, fmt.Errorf("%w: %v", ErrInvalidDeliveryTemplate, err)
	}
	row := r.store.pool.QueryRow(ctx, `
		SELECT `+deliveryTemplateColumns+`
		FROM delivery_templates
		WHERE tenant_id = $1 AND id = $2
	`, scope.TenantID, tid)
	out, err := scanDeliveryTemplate(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return DeliveryTemplate{}, ErrNotFound
	}
	if err != nil {
		return DeliveryTemplate{}, fmt.Errorf("get delivery template by id: %w", err)
	}
	return out, nil
}

func normalizeDeliveryTemplateInput(in UpsertDeliveryTemplateInput) (UpsertDeliveryTemplateInput, error) {
	out := in
	out.Name = strings.TrimSpace(out.Name)
	if out.Name == "" {
		out.Name = "Default Template"
	}
	if len(out.Name) > 128 {
		return out, fmt.Errorf("%w: name must be at most 128 characters", ErrInvalidDeliveryTemplate)
	}
	out.Preset = strings.ToLower(strings.TrimSpace(out.Preset))
	if out.Preset == "" {
		out.Preset = DeliveryPresetCustom
	}
	switch out.Preset {
	case DeliveryPresetMinimal, DeliveryPresetStandard, DeliveryPresetFull, DeliveryPresetCustom:
	default:
		return out, fmt.Errorf("%w: preset must be minimal, standard, full or custom", ErrInvalidDeliveryTemplate)
	}
	out.ExcludeRegex = strings.TrimSpace(out.ExcludeRegex)
	if len(out.ExcludeRegex) > 512 {
		return out, fmt.Errorf("%w: excludeRegex must be at most 512 characters", ErrInvalidDeliveryTemplate)
	}
	if out.ExcludeRegex != "" {
		if _, err := regexp.Compile("(?i)" + out.ExcludeRegex); err != nil {
			return out, fmt.Errorf("%w: invalid excludeRegex: %v", ErrInvalidDeliveryTemplate, err)
		}
	}
	out.IncludeRegex = strings.TrimSpace(out.IncludeRegex)
	if len(out.IncludeRegex) > 512 {
		return out, fmt.Errorf("%w: includeRegex must be at most 512 characters", ErrInvalidDeliveryTemplate)
	}
	if out.IncludeRegex != "" {
		if _, err := regexp.Compile("(?i)" + out.IncludeRegex); err != nil {
			return out, fmt.Errorf("%w: invalid includeRegex: %v", ErrInvalidDeliveryTemplate, err)
		}
	}
	out.ProxyGroupName = strings.TrimSpace(out.ProxyGroupName)
	if out.ProxyGroupName == "" {
		return out, fmt.Errorf("%w: proxyGroupName is required", ErrInvalidDeliveryTemplate)
	}
	out.AutoGroupName = strings.TrimSpace(out.AutoGroupName)
	if out.AutoGroupName == "" {
		out.AutoGroupName = "AUTO"
	}
	if strings.EqualFold(out.ProxyGroupName, out.AutoGroupName) && out.EnableAutoGroup {
		return out, fmt.Errorf("%w: proxyGroupName and autoGroupName must be distinct", ErrInvalidDeliveryTemplate)
	}
	out.URLTestURL = strings.TrimSpace(out.URLTestURL)
	if out.URLTestURL == "" {
		out.URLTestURL = "https://www.gstatic.com/generate_204"
	}
	parsed, err := url.Parse(out.URLTestURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return out, fmt.Errorf("%w: urlTestUrl must be an http or https URL", ErrInvalidDeliveryTemplate)
	}
	if out.URLTestIntervalSec == 0 {
		out.URLTestIntervalSec = 300
	}
	if out.URLTestIntervalSec < 30 || out.URLTestIntervalSec > 86400 {
		return out, fmt.Errorf("%w: urlTestIntervalSec must be between 30 and 86400", ErrInvalidDeliveryTemplate)
	}
	if out.URLTestToleranceMs < 0 || out.URLTestToleranceMs > 5000 {
		return out, fmt.Errorf("%w: urlTestToleranceMs must be between 0 and 5000", ErrInvalidDeliveryTemplate)
	}
	out.DefaultFinalAction = strings.ToLower(strings.TrimSpace(out.DefaultFinalAction))
	if out.DefaultFinalAction == "" {
		out.DefaultFinalAction = DeliveryFinalProxy
	}
	if out.DefaultFinalAction != DeliveryFinalProxy && out.DefaultFinalAction != DeliveryFinalDirect {
		return out, fmt.Errorf("%w: defaultFinalAction must be proxy or direct", ErrInvalidDeliveryTemplate)
	}
	out.DNSMode = strings.ToLower(strings.TrimSpace(out.DNSMode))
	if out.DNSMode == "" {
		out.DNSMode = DeliveryDNSFakeIP
	}
	if out.DNSMode != DeliveryDNSFakeIP && out.DNSMode != DeliveryDNSRedirHost {
		return out, fmt.Errorf("%w: dnsMode must be fake-ip or redir-host", ErrInvalidDeliveryTemplate)
	}
	cleanNS := make([]string, 0, len(out.DNSNameservers))
	seen := make(map[string]bool, len(out.DNSNameservers))
	for _, raw := range out.DNSNameservers {
		ns := strings.TrimSpace(raw)
		if ns == "" || seen[ns] {
			continue
		}
		seen[ns] = true
		cleanNS = append(cleanNS, ns)
	}
	if len(cleanNS) == 0 {
		cleanNS = []string{"https://1.1.1.1/dns-query", "https://dns.google/dns-query"}
	}
	if len(cleanNS) > 10 {
		return out, fmt.Errorf("%w: at most 10 dnsNameservers are allowed", ErrInvalidDeliveryTemplate)
	}
	out.DNSNameservers = cleanNS
	out.SourceLabel = strings.TrimSpace(out.SourceLabel)
	if len(out.SourceLabel) > 128 {
		return out, fmt.Errorf("%w: sourceLabel must be at most 128 characters", ErrInvalidDeliveryTemplate)
	}
	out.RouteRuleSetID = strings.TrimSpace(out.RouteRuleSetID)
	if out.RouteRuleSetID != "" {
		if _, err := parseUUID("routeRuleSetId", out.RouteRuleSetID); err != nil {
			return out, fmt.Errorf("%w: %v", ErrInvalidDeliveryTemplate, err)
		}
	}
	out.SourceURL = strings.TrimSpace(out.SourceURL)
	if len(out.SourceURL) > 512 {
		return out, fmt.Errorf("%w: sourceUrl must be at most 512 characters", ErrInvalidDeliveryTemplate)
	}
	if out.SourceURL != "" {
		su, err := url.Parse(out.SourceURL)
		if err != nil || (su.Scheme != "http" && su.Scheme != "https") || su.Host == "" {
			return out, fmt.Errorf("%w: sourceUrl must be an http or https URL", ErrInvalidDeliveryTemplate)
		}
	}
	if out.PolicyGroups != nil {
		cleanGroups, err := normalizePolicyGroups(out.PolicyGroups)
		if err != nil {
			return out, err
		}
		out.PolicyGroups = cleanGroups
	}
	return out, nil
}

func normalizePolicyGroups(groups []PolicyGroupSpec) ([]PolicyGroupSpec, error) {
	if len(groups) > 32 {
		return nil, fmt.Errorf("%w: at most 32 policy groups are allowed", ErrInvalidDeliveryTemplate)
	}
	out := make([]PolicyGroupSpec, 0, len(groups))
	seenNames := make(map[string]bool, len(groups))
	seenIDs := make(map[string]bool, len(groups))
	dedupeStrings := func(in []string, max int) []string {
		res := make([]string, 0, len(in))
		seen := make(map[string]bool, len(in))
		for _, raw := range in {
			v := strings.TrimSpace(raw)
			if v == "" || seen[v] {
				continue
			}
			seen[v] = true
			res = append(res, v)
			if max > 0 && len(res) >= max {
				break
			}
		}
		return res
	}
	for idx, g := range groups {
		name := strings.TrimSpace(g.Name)
		if name == "" {
			return nil, fmt.Errorf("%w: policy group #%d name is required", ErrInvalidDeliveryTemplate, idx+1)
		}
		if len(name) > 96 {
			return nil, fmt.Errorf("%w: policy group %q name must be at most 96 bytes", ErrInvalidDeliveryTemplate, name)
		}
		key := strings.ToLower(name)
		if seenNames[key] {
			return nil, fmt.Errorf("%w: duplicate policy group name %q", ErrInvalidDeliveryTemplate, name)
		}
		seenNames[key] = true

		id := strings.TrimSpace(g.ID)
		if id == "" || seenIDs[id] {
			id = fmt.Sprintf("pg-%d", idx+1)
		}
		seenIDs[id] = true

		gType := strings.ToLower(strings.TrimSpace(g.Type))
		if gType == "" {
			gType = PolicyGroupTypeSelect
		}
		switch gType {
		case PolicyGroupTypeSelect, PolicyGroupTypeURLTest, PolicyGroupTypeFallback, PolicyGroupTypeLoadBalance:
		default:
			return nil, fmt.Errorf("%w: policy group %q type must be select, url-test, fallback or load-balance", ErrInvalidDeliveryTemplate, name)
		}

		strategy := strings.ToLower(strings.TrimSpace(g.Strategy))
		if gType == PolicyGroupTypeLoadBalance {
			if strategy == "" {
				strategy = PolicyLBStrategyConsistentHashing
			}
			switch strategy {
			case PolicyLBStrategyConsistentHashing, PolicyLBStrategyRoundRobin, PolicyLBStrategyStickySessions:
			default:
				return nil, fmt.Errorf("%w: policy group %q strategy must be consistent-hashing, round-robin or sticky-sessions", ErrInvalidDeliveryTemplate, name)
			}
		} else {
			strategy = ""
		}

		mode := strings.ToLower(strings.TrimSpace(g.NodeMode))
		if mode == "" {
			mode = PolicyNodeModeGroups
		}
		switch mode {
		case PolicyNodeModeGroups, PolicyNodeModeTag, PolicyNodeModeRegex, PolicyNodeModeManual, PolicyNodeModeChain:
		default:
			return nil, fmt.Errorf("%w: policy group %q nodeMode must be groups, tag, regex, manual or chain", ErrInvalidDeliveryTemplate, name)
		}

		filterRe := strings.TrimSpace(g.FilterRegex)
		if len(filterRe) > 512 {
			return nil, fmt.Errorf("%w: policy group %q filterRegex must be at most 512 characters", ErrInvalidDeliveryTemplate, name)
		}
		if filterRe != "" {
			if _, err := regexp.Compile("(?i)" + filterRe); err != nil {
				return nil, fmt.Errorf("%w: policy group %q invalid filterRegex: %v", ErrInvalidDeliveryTemplate, name, err)
			}
		}
		excludeRe := strings.TrimSpace(g.ExcludeRegex)
		if len(excludeRe) > 512 {
			return nil, fmt.Errorf("%w: policy group %q excludeRegex must be at most 512 characters", ErrInvalidDeliveryTemplate, name)
		}
		if excludeRe != "" {
			if _, err := regexp.Compile("(?i)" + excludeRe); err != nil {
				return nil, fmt.Errorf("%w: policy group %q invalid excludeRegex: %v", ErrInvalidDeliveryTemplate, name, err)
			}
		}

		fallback := strings.TrimSpace(g.FallbackTarget)
		if fallback == "" {
			fallback = "PROXY"
		}
		cat := strings.ToLower(strings.TrimSpace(g.Category))
		if cat == "" {
			cat = "custom"
		}
		srcURL := strings.TrimSpace(g.SourceURL)
		if srcURL != "" {
			su, err := url.Parse(srcURL)
			if err != nil || (su.Scheme != "http" && su.Scheme != "https") || su.Host == "" {
				return nil, fmt.Errorf("%w: policy group %q sourceUrl must be http or https", ErrInvalidDeliveryTemplate, name)
			}
		}

		out = append(out, PolicyGroupSpec{
			ID:             id,
			Name:           name,
			Category:       cat,
			Type:           gType,
			Strategy:       strategy,
			NodeMode:       mode,
			GroupRefs:      dedupeStrings(g.GroupRefs, 32),
			MatchTags:      dedupeStrings(g.MatchTags, 24),
			MatchAllTags:   g.MatchAllTags,
			FilterRegex:    filterRe,
			ExcludeRegex:   excludeRe,
			NodeIDs:        dedupeStrings(g.NodeIDs, 200),
			ChainIDs:       dedupeStrings(g.ChainIDs, 32),
			FallbackTarget: fallback,
			FailClosed:     g.FailClosed || strings.EqualFold(fallback, "REJECT"),
			SourceLabel:    strings.TrimSpace(g.SourceLabel),
			SourceURL:      srcURL,
		})
	}
	return out, nil
}

func isTemplateUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// Create inserts a new named template. If the tenant has no templates yet or
// in.IsDefault is true, the new template becomes the tenant's default.
func (r *DeliveryTemplateRepository) Create(ctx context.Context, scope TenantScope, in UpsertDeliveryTemplateInput) (DeliveryTemplate, error) {
	if r == nil || r.store == nil || r.store.pool == nil {
		return DeliveryTemplate{}, fmt.Errorf("store is not configured")
	}
	if err := scope.Validate(); err != nil {
		return DeliveryTemplate{}, err
	}
	norm, err := normalizeDeliveryTemplateInput(in)
	if err != nil {
		return DeliveryTemplate{}, err
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return DeliveryTemplate{}, fmt.Errorf("begin create template: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if norm.RouteRuleSetID != "" {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT true FROM route_rule_sets WHERE tenant_id = $1 AND id = $2`, scope.TenantID, norm.RouteRuleSetID).Scan(&exists); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return DeliveryTemplate{}, fmt.Errorf("%w: routeRuleSetId not found", ErrInvalidDeliveryTemplate)
			}
			return DeliveryTemplate{}, fmt.Errorf("validate route rule set: %w", err)
		}
	}
	var routeRuleSetArg any
	if norm.RouteRuleSetID != "" {
		routeRuleSetArg = norm.RouteRuleSetID
	}

	var count int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*)::int FROM delivery_templates WHERE tenant_id = $1`, scope.TenantID).Scan(&count); err != nil {
		return DeliveryTemplate{}, fmt.Errorf("count delivery templates: %w", err)
	}
	makeDefault := norm.IsDefault || count == 0
	if makeDefault {
		if _, err := tx.Exec(ctx, `UPDATE delivery_templates SET is_default = false WHERE tenant_id = $1 AND is_default`, scope.TenantID); err != nil {
			return DeliveryTemplate{}, fmt.Errorf("clear default template: %w", err)
		}
	}

	policyGroups := norm.PolicyGroups
	if policyGroups == nil {
		policyGroups = []PolicyGroupSpec{}
	}
	policyGroupsJSON, err := json.Marshal(policyGroups)
	if err != nil {
		return DeliveryTemplate{}, fmt.Errorf("marshal policy groups: %w", err)
	}

	id := uuid.NewString()
	row := tx.QueryRow(ctx, `
		INSERT INTO delivery_templates (
			id, tenant_id, name, preset, proxy_group_name, enable_auto_group, auto_group_name,
			url_test_url, url_test_interval_sec, url_test_tolerance_ms,
			enable_fallback_group, enable_region_groups, anti_dns_leak,
			exclude_regex, include_regex, include_shared_routing_rules,
			default_final_action, dns_mode, dns_nameservers, policy_groups, route_rule_set_id, is_default,
			source_label, source_url, source_synced_at, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7,
			$8, $9, $10,
			$11, $12, $13,
			$14, $15, $16,
			$17, $18, $19, $20::jsonb, $21, $22,
			$23, $24, $25, now(), now()
		)
		RETURNING `+deliveryTemplateColumns,
		id, scope.TenantID, norm.Name, norm.Preset, norm.ProxyGroupName, norm.EnableAutoGroup, norm.AutoGroupName,
		norm.URLTestURL, norm.URLTestIntervalSec, norm.URLTestToleranceMs,
		norm.EnableFallbackGroup, norm.EnableRegionGroups, norm.AntiDNSLeak,
		norm.ExcludeRegex, norm.IncludeRegex, norm.IncludeSharedRoutingRules,
		norm.DefaultFinalAction, norm.DNSMode, norm.DNSNameservers, string(policyGroupsJSON), routeRuleSetArg, makeDefault,
		norm.SourceLabel, norm.SourceURL, norm.SourceSyncedAt,
	)
	out, err := scanDeliveryTemplate(row)
	if err != nil {
		if isTemplateUniqueViolation(err) {
			return DeliveryTemplate{}, ErrDeliveryTemplateConflict
		}
		return DeliveryTemplate{}, fmt.Errorf("create delivery template: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return DeliveryTemplate{}, fmt.Errorf("commit delivery template: %w", err)
	}
	return out, nil
}

// Update modifies an existing template by ID.
func (r *DeliveryTemplateRepository) Update(ctx context.Context, scope TenantScope, id string, in UpsertDeliveryTemplateInput) (DeliveryTemplate, error) {
	if r == nil || r.store == nil || r.store.pool == nil {
		return DeliveryTemplate{}, fmt.Errorf("store is not configured")
	}
	if err := scope.Validate(); err != nil {
		return DeliveryTemplate{}, err
	}
	tid, err := parseUUID("delivery template id", id)
	if err != nil {
		return DeliveryTemplate{}, fmt.Errorf("%w: %v", ErrInvalidDeliveryTemplate, err)
	}
	norm, err := normalizeDeliveryTemplateInput(in)
	if err != nil {
		return DeliveryTemplate{}, err
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return DeliveryTemplate{}, fmt.Errorf("begin update template: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var currentDefault bool
	var curSourceLabel, curSourceURL, curPolicyGroupsJSON string
	var curSourceSyncedAt *time.Time
	err = tx.QueryRow(ctx, `
		SELECT is_default, source_label, source_url, source_synced_at, policy_groups::text
		FROM delivery_templates
		WHERE tenant_id = $1 AND id = $2 FOR UPDATE
	`, scope.TenantID, tid).Scan(&currentDefault, &curSourceLabel, &curSourceURL, &curSourceSyncedAt, &curPolicyGroupsJSON)
	if errors.Is(err, pgx.ErrNoRows) {
		return DeliveryTemplate{}, ErrNotFound
	}
	if err != nil {
		return DeliveryTemplate{}, fmt.Errorf("lock delivery template: %w", err)
	}

	if norm.RouteRuleSetID != "" {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT true FROM route_rule_sets WHERE tenant_id = $1 AND id = $2`, scope.TenantID, norm.RouteRuleSetID).Scan(&exists); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return DeliveryTemplate{}, fmt.Errorf("%w: routeRuleSetId not found", ErrInvalidDeliveryTemplate)
			}
			return DeliveryTemplate{}, fmt.Errorf("validate route rule set: %w", err)
		}
	}
	var routeRuleSetArg any
	if norm.RouteRuleSetID != "" {
		routeRuleSetArg = norm.RouteRuleSetID
	}

	nextDefault := currentDefault || norm.IsDefault
	if norm.IsDefault && !currentDefault {
		if _, err := tx.Exec(ctx, `UPDATE delivery_templates SET is_default = false WHERE tenant_id = $1 AND is_default`, scope.TenantID); err != nil {
			return DeliveryTemplate{}, fmt.Errorf("clear previous default template: %w", err)
		}
	}
	nextSourceLabel := norm.SourceLabel
	if nextSourceLabel == "" {
		nextSourceLabel = curSourceLabel
	}
	nextSourceURL := norm.SourceURL
	if nextSourceURL == "" {
		nextSourceURL = curSourceURL
	}
	nextSourceSyncedAt := norm.SourceSyncedAt
	if nextSourceSyncedAt == nil {
		nextSourceSyncedAt = curSourceSyncedAt
	}
	nextPolicyGroupsJSON := curPolicyGroupsJSON
	if strings.TrimSpace(nextPolicyGroupsJSON) == "" {
		nextPolicyGroupsJSON = "[]"
	}
	if norm.PolicyGroups != nil {
		raw, err := json.Marshal(norm.PolicyGroups)
		if err != nil {
			return DeliveryTemplate{}, fmt.Errorf("marshal policy groups: %w", err)
		}
		nextPolicyGroupsJSON = string(raw)
	}

	row := tx.QueryRow(ctx, `
		UPDATE delivery_templates SET
			name = $3,
			preset = $4,
			proxy_group_name = $5,
			enable_auto_group = $6,
			auto_group_name = $7,
			url_test_url = $8,
			url_test_interval_sec = $9,
			url_test_tolerance_ms = $10,
			enable_fallback_group = $11,
			enable_region_groups = $12,
			anti_dns_leak = $13,
			exclude_regex = $14,
			include_regex = $15,
			include_shared_routing_rules = $16,
			default_final_action = $17,
			dns_mode = $18,
			dns_nameservers = $19,
			policy_groups = $20::jsonb,
			route_rule_set_id = $21,
			is_default = $22,
			source_label = $23,
			source_url = $24,
			source_synced_at = $25,
			updated_at = now()
		WHERE tenant_id = $1 AND id = $2
		RETURNING `+deliveryTemplateColumns,
		scope.TenantID, tid, norm.Name, norm.Preset, norm.ProxyGroupName, norm.EnableAutoGroup, norm.AutoGroupName,
		norm.URLTestURL, norm.URLTestIntervalSec, norm.URLTestToleranceMs,
		norm.EnableFallbackGroup, norm.EnableRegionGroups, norm.AntiDNSLeak,
		norm.ExcludeRegex, norm.IncludeRegex, norm.IncludeSharedRoutingRules,
		norm.DefaultFinalAction, norm.DNSMode, norm.DNSNameservers, nextPolicyGroupsJSON, routeRuleSetArg, nextDefault,
		nextSourceLabel, nextSourceURL, nextSourceSyncedAt,
	)
	out, err := scanDeliveryTemplate(row)
	if err != nil {
		if isTemplateUniqueViolation(err) {
			return DeliveryTemplate{}, ErrDeliveryTemplateConflict
		}
		return DeliveryTemplate{}, fmt.Errorf("update delivery template: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return DeliveryTemplate{}, fmt.Errorf("commit update template: %w", err)
	}
	return out, nil
}

// Delete removes a tenant-owned template. If it was the default, the earliest
// remaining template (if any) is promoted to default.
func (r *DeliveryTemplateRepository) Delete(ctx context.Context, scope TenantScope, id string) error {
	if r == nil || r.store == nil || r.store.pool == nil {
		return fmt.Errorf("store is not configured")
	}
	if err := scope.Validate(); err != nil {
		return err
	}
	tid, err := parseUUID("delivery template id", id)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidDeliveryTemplate, err)
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin delete template: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var wasDefault bool
	err = tx.QueryRow(ctx, `DELETE FROM delivery_templates WHERE tenant_id = $1 AND id = $2 RETURNING is_default`, scope.TenantID, tid).Scan(&wasDefault)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("delete delivery template: %w", err)
	}
	if wasDefault {
		_, _ = tx.Exec(ctx, `
			UPDATE delivery_templates SET is_default = true
			WHERE id = (
				SELECT id FROM delivery_templates
				WHERE tenant_id = $1
				ORDER BY created_at ASC
				LIMIT 1
			)
		`, scope.TenantID)
	}
	return tx.Commit(ctx)
}

// Upsert updates the tenant's default template or creates one if none exists.
// Preserved for backward compatibility with PUT /api/v1/delivery-template.
func (r *DeliveryTemplateRepository) Upsert(ctx context.Context, scope TenantScope, in UpsertDeliveryTemplateInput) (DeliveryTemplate, error) {
	if r == nil || r.store == nil || r.store.pool == nil {
		return DeliveryTemplate{}, fmt.Errorf("store is not configured")
	}
	if err := scope.Validate(); err != nil {
		return DeliveryTemplate{}, err
	}
	existing, err := r.Get(ctx, scope)
	if err != nil {
		return DeliveryTemplate{}, err
	}
	in.IsDefault = true
	if existing.ID == "" {
		return r.Create(ctx, scope, in)
	}
	return r.Update(ctx, scope, existing.ID, in)
}

// UpsertByName creates or updates a tenant template matching lower(name).
// Returns (template, created, error) for idempotent upstream preset sync.
func (r *DeliveryTemplateRepository) UpsertByName(ctx context.Context, scope TenantScope, in UpsertDeliveryTemplateInput) (DeliveryTemplate, bool, error) {
	if r == nil || r.store == nil || r.store.pool == nil {
		return DeliveryTemplate{}, false, fmt.Errorf("store is not configured")
	}
	if err := scope.Validate(); err != nil {
		return DeliveryTemplate{}, false, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return DeliveryTemplate{}, false, fmt.Errorf("%w: name is required", ErrInvalidDeliveryTemplate)
	}
	var existingID string
	err := r.store.pool.QueryRow(ctx, `
		SELECT id::text FROM delivery_templates
		WHERE tenant_id = $1 AND lower(name) = lower($2)
		LIMIT 1
	`, scope.TenantID, name).Scan(&existingID)
	if errors.Is(err, pgx.ErrNoRows) {
		created, err := r.Create(ctx, scope, in)
		if err != nil {
			return DeliveryTemplate{}, false, err
		}
		return created, true, nil
	}
	if err != nil {
		return DeliveryTemplate{}, false, fmt.Errorf("find delivery template by name: %w", err)
	}
	updated, err := r.Update(ctx, scope, existingID, in)
	if err != nil {
		return DeliveryTemplate{}, false, err
	}
	return updated, false, nil
}
