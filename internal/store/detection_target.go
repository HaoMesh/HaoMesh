package store

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"haomesh/internal/model"
)

func isTargetUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// Detection target types/constants are neutral DTOs (see internal/model).
type DetectionTargetConfig = model.DetectionTargetConfig

const (
	TargetCategoryUnlock    = model.TargetCategoryUnlock
	TargetCategoryRegion    = model.TargetCategoryRegion
	TargetCategoryIPProfile = model.TargetCategoryIPProfile
	TargetCategoryLatency   = model.TargetCategoryLatency
)

var ErrInvalidDetectionTarget = model.ErrInvalidDetectionTarget

func ValidTargetCategory(cat string) bool       { return model.ValidTargetCategory(cat) }
func IsSingletonTargetCategory(cat string) bool { return model.IsSingletonTargetCategory(cat) }
func BuiltinDetectionTargets(category string) []DetectionTargetConfig {
	return model.BuiltinDetectionTargets(category)
}

type detectionTargetCacheEntry struct {
	grouped      map[string][]DetectionTargetConfig
	usingBuiltin map[string]bool
	expires      time.Time
}

type DetectionTargetRepository struct {
	store *Store
}

func NewDetectionTargetRepository(s *Store) *DetectionTargetRepository {
	return &DetectionTargetRepository{store: s}
}

func validateTargetURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	parsed, err := url.Parse(u)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("%w: endpoint must be a valid http or https URL", ErrInvalidDetectionTarget)
	}
	return u, nil
}

func normalizeTargetTagSlug(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" {
		return ""
	}
	var b strings.Builder
	lastDash := false
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 64 {
		out = strings.Trim(out[:64], "-")
	}
	return out
}

func normalizeTargetDomains(raw []string) []string {
	out := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, item := range raw {
		d := strings.ToLower(strings.TrimSpace(item))
		d = strings.TrimPrefix(d, "*.")
		d = strings.TrimPrefix(d, ".")
		d = strings.TrimSuffix(d, ".")
		if d == "" {
			continue
		}
		if _, ok := seen[d]; ok {
			continue
		}
		seen[d] = struct{}{}
		out = append(out, d)
	}
	return out
}

// ListCustom returns only tenant-saved custom rows across all categories.
func (r *DetectionTargetRepository) ListCustom(ctx context.Context, scope TenantScope) ([]DetectionTargetConfig, error) {
	if r == nil || r.store == nil || r.store.pool == nil {
		return nil, fmt.Errorf("store is not configured")
	}
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	tenantID := scope.TenantID
	rows, err := r.store.pool.Query(ctx, `
		SELECT id, tenant_id, category, name, endpoint, expect_marker, enabled, sort_order,
		       source_label, source_url, source_synced_at, created_at, updated_at,
		       COALESCE(tag_slug, ''), COALESCE(match_domains, ARRAY[]::text[])
		FROM detection_target_configs
		WHERE tenant_id = $1
		ORDER BY category ASC, sort_order ASC, name ASC
	`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list detection targets: %w", err)
	}
	defer rows.Close()
	out := make([]DetectionTargetConfig, 0)
	for rows.Next() {
		var item DetectionTargetConfig
		if err := rows.Scan(
			&item.ID, &item.TenantID, &item.Category, &item.Name, &item.Endpoint,
			&item.ExpectMarker, &item.Enabled, &item.SortOrder,
			&item.SourceLabel, &item.SourceURL, &item.SourceSyncedAt, &item.CreatedAt, &item.UpdatedAt,
			&item.TagSlug, &item.MatchDomains,
		); err != nil {
			return nil, fmt.Errorf("scan detection target: %w", err)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// EffectiveByCategory returns the effective targets for a category. Single-row
// categories use a custom row when present; multi-row categories (unlock /
// region / latency) merge custom rows onto the built-in catalog so that
// user-added targets and built-in defaults coexist.
func (r *DetectionTargetRepository) EffectiveByCategory(ctx context.Context, scope TenantScope) (map[string][]DetectionTargetConfig, map[string]bool, error) {
	if r.store != nil {
		r.store.targetsMu.RLock()
		entry, ok := r.store.targetsCache[scope.TenantID]
		r.store.targetsMu.RUnlock()
		if ok && time.Now().Before(entry.expires) {
			return entry.grouped, entry.usingBuiltin, nil
		}
	}
	custom, err := r.ListCustom(ctx, scope)
	if err != nil {
		return nil, nil, err
	}
	grouped := map[string][]DetectionTargetConfig{
		TargetCategoryUnlock:    {},
		TargetCategoryRegion:    {},
		TargetCategoryIPProfile: {},
		TargetCategoryLatency:   {},
	}
	for _, item := range custom {
		grouped[item.Category] = append(grouped[item.Category], item)
	}
	usingBuiltin := make(map[string]bool, 4)
	for cat, customList := range grouped {
		if IsSingletonTargetCategory(cat) {
			if len(customList) > 0 {
				grouped[cat] = customList
				usingBuiltin[cat] = false
			} else {
				grouped[cat] = BuiltinDetectionTargets(cat)
				usingBuiltin[cat] = true
			}
			continue
		}
		if len(customList) == 0 {
			grouped[cat] = BuiltinDetectionTargets(cat)
			usingBuiltin[cat] = true
			continue
		}
		customByName := make(map[string]DetectionTargetConfig, len(customList))
		for _, item := range customList {
			customByName[strings.ToLower(strings.TrimSpace(item.Name))] = item
		}
		merged := make([]DetectionTargetConfig, 0, len(customList)+len(BuiltinDetectionTargets(cat)))
		usedCustom := make(map[string]struct{}, len(customList))
		for _, builtin := range BuiltinDetectionTargets(cat) {
			key := strings.ToLower(strings.TrimSpace(builtin.Name))
			if override, ok := customByName[key]; ok {
				if override.TagSlug == "" {
					override.TagSlug = builtin.TagSlug
				}
				if len(override.MatchDomains) == 0 {
					override.MatchDomains = builtin.MatchDomains
				}
				merged = append(merged, override)
				usedCustom[key] = struct{}{}
				continue
			}
			merged = append(merged, builtin)
		}
		for _, item := range customList {
			key := strings.ToLower(strings.TrimSpace(item.Name))
			if _, ok := usedCustom[key]; ok {
				continue
			}
			merged = append(merged, item)
		}
		grouped[cat] = merged
		usingBuiltin[cat] = false
	}
	if r.store != nil {
		r.store.targetsMu.Lock()
		if r.store.targetsCache == nil {
			r.store.targetsCache = make(map[string]detectionTargetCacheEntry)
		}
		r.store.targetsCache[scope.TenantID] = detectionTargetCacheEntry{grouped: grouped, usingBuiltin: usingBuiltin, expires: time.Now().Add(30 * time.Second)}
		r.store.targetsMu.Unlock()
	}
	return grouped, usingBuiltin, nil
}

func (s *Store) invalidateTargetCache(tenantID string) {
	if s == nil {
		return
	}
	s.targetsMu.Lock()
	delete(s.targetsCache, tenantID)
	s.targetsMu.Unlock()
}

// CreateDetectionTargetInput is the neutral DTO (see internal/model).
type CreateDetectionTargetInput = model.CreateDetectionTargetInput

func (r *DetectionTargetRepository) Create(ctx context.Context, scope TenantScope, in CreateDetectionTargetInput) (DetectionTargetConfig, error) {
	if r == nil || r.store == nil || r.store.pool == nil {
		return DetectionTargetConfig{}, fmt.Errorf("store is not configured")
	}
	if err := scope.Validate(); err != nil {
		return DetectionTargetConfig{}, err
	}
	defer r.store.invalidateTargetCache(scope.TenantID)
	tenantID := scope.TenantID
	cat := strings.TrimSpace(in.Category)
	if !ValidTargetCategory(cat) {
		return DetectionTargetConfig{}, fmt.Errorf("%w: unsupported category %q", ErrInvalidDetectionTarget, cat)
	}
	name := strings.TrimSpace(in.Name)
	if IsSingletonTargetCategory(cat) {
		name = "default"
	}
	if name == "" {
		return DetectionTargetConfig{}, fmt.Errorf("%w: name is required", ErrInvalidDetectionTarget)
	}
	endpoint, err := validateTargetURL(in.Endpoint)
	if err != nil {
		return DetectionTargetConfig{}, err
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	marker := strings.TrimSpace(in.ExpectMarker)
	sourceLabel := strings.TrimSpace(in.SourceLabel)
	sourceURL := strings.TrimSpace(in.SourceURL)
	tagSlug := normalizeTargetTagSlug(in.TagSlug)
	matchDomains := normalizeTargetDomains(in.MatchDomains)

	var item DetectionTargetConfig
	if IsSingletonTargetCategory(cat) {
		err = r.store.pool.QueryRow(ctx, `
			INSERT INTO detection_target_configs (
				tenant_id, category, name, endpoint, expect_marker, enabled, sort_order,
				source_label, source_url, source_synced_at, tag_slug, match_domains
			)
			VALUES ($1, $2, 'default', $3, $4, $5, 1, $6, $7, $8, $9, $10)
			ON CONFLICT (tenant_id, category, name) DO UPDATE SET
				endpoint = EXCLUDED.endpoint,
				expect_marker = EXCLUDED.expect_marker,
				enabled = EXCLUDED.enabled,
				tag_slug = CASE WHEN EXCLUDED.tag_slug <> '' THEN EXCLUDED.tag_slug ELSE detection_target_configs.tag_slug END,
				match_domains = CASE WHEN cardinality(EXCLUDED.match_domains) > 0 THEN EXCLUDED.match_domains ELSE detection_target_configs.match_domains END,
				source_label = CASE WHEN EXCLUDED.source_label <> '' THEN EXCLUDED.source_label ELSE detection_target_configs.source_label END,
				source_url = CASE WHEN EXCLUDED.source_url <> '' THEN EXCLUDED.source_url ELSE detection_target_configs.source_url END,
				source_synced_at = COALESCE(EXCLUDED.source_synced_at, detection_target_configs.source_synced_at),
				updated_at = now()
			RETURNING id, tenant_id, category, name, endpoint, expect_marker, enabled, sort_order,
			          source_label, source_url, source_synced_at, created_at, updated_at,
			          COALESCE(tag_slug, ''), COALESCE(match_domains, ARRAY[]::text[])
		`, tenantID, cat, endpoint, marker, enabled, sourceLabel, sourceURL, in.SourceSyncedAt, tagSlug, matchDomains).Scan(
			&item.ID, &item.TenantID, &item.Category, &item.Name, &item.Endpoint,
			&item.ExpectMarker, &item.Enabled, &item.SortOrder,
			&item.SourceLabel, &item.SourceURL, &item.SourceSyncedAt, &item.CreatedAt, &item.UpdatedAt,
			&item.TagSlug, &item.MatchDomains,
		)
	} else {
		err = r.store.pool.QueryRow(ctx, `
			INSERT INTO detection_target_configs (
				tenant_id, category, name, endpoint, expect_marker, enabled, sort_order,
				source_label, source_url, source_synced_at, tag_slug, match_domains
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
			RETURNING id, tenant_id, category, name, endpoint, expect_marker, enabled, sort_order,
			          source_label, source_url, source_synced_at, created_at, updated_at,
			          COALESCE(tag_slug, ''), COALESCE(match_domains, ARRAY[]::text[])
		`, tenantID, cat, name, endpoint, marker, enabled, in.SortOrder, sourceLabel, sourceURL, in.SourceSyncedAt, tagSlug, matchDomains).Scan(
			&item.ID, &item.TenantID, &item.Category, &item.Name, &item.Endpoint,
			&item.ExpectMarker, &item.Enabled, &item.SortOrder,
			&item.SourceLabel, &item.SourceURL, &item.SourceSyncedAt, &item.CreatedAt, &item.UpdatedAt,
			&item.TagSlug, &item.MatchDomains,
		)
	}
	if err != nil {
		if isTargetUniqueViolation(err) {
			return DetectionTargetConfig{}, fmt.Errorf("%w: target %q already exists in %s", ErrInvalidDetectionTarget, name, cat)
		}
		return DetectionTargetConfig{}, fmt.Errorf("create detection target: %w", err)
	}
	return item, nil
}

// UpdateDetectionTargetInput is the neutral DTO (see internal/model).
type UpdateDetectionTargetInput = model.UpdateDetectionTargetInput

func (r *DetectionTargetRepository) Update(ctx context.Context, scope TenantScope, id string, in UpdateDetectionTargetInput) (DetectionTargetConfig, error) {
	if r == nil || r.store == nil || r.store.pool == nil {
		return DetectionTargetConfig{}, fmt.Errorf("store is not configured")
	}
	if err := scope.Validate(); err != nil {
		return DetectionTargetConfig{}, err
	}
	defer r.store.invalidateTargetCache(scope.TenantID)
	tenantID := scope.TenantID
	if _, err := uuid.Parse(id); err != nil {
		return DetectionTargetConfig{}, ErrNotFound
	}
	var cur DetectionTargetConfig
	err := r.store.pool.QueryRow(ctx, `
		SELECT id, tenant_id, category, name, endpoint, expect_marker, enabled, sort_order,
		       source_label, source_url, source_synced_at, created_at, updated_at,
		       COALESCE(tag_slug, ''), COALESCE(match_domains, ARRAY[]::text[])
		FROM detection_target_configs
		WHERE tenant_id = $1 AND id = $2
	`, tenantID, id).Scan(
		&cur.ID, &cur.TenantID, &cur.Category, &cur.Name, &cur.Endpoint,
		&cur.ExpectMarker, &cur.Enabled, &cur.SortOrder,
		&cur.SourceLabel, &cur.SourceURL, &cur.SourceSyncedAt, &cur.CreatedAt, &cur.UpdatedAt,
		&cur.TagSlug, &cur.MatchDomains,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return DetectionTargetConfig{}, ErrNotFound
	}
	if err != nil {
		return DetectionTargetConfig{}, fmt.Errorf("load detection target: %w", err)
	}
	if in.Name != nil && !IsSingletonTargetCategory(cur.Category) {
		trimmed := strings.TrimSpace(*in.Name)
		if trimmed == "" {
			return DetectionTargetConfig{}, fmt.Errorf("%w: name cannot be empty", ErrInvalidDetectionTarget)
		}
		cur.Name = trimmed
	}
	if in.Endpoint != nil {
		validated, err := validateTargetURL(*in.Endpoint)
		if err != nil {
			return DetectionTargetConfig{}, err
		}
		cur.Endpoint = validated
	}
	if in.ExpectMarker != nil {
		cur.ExpectMarker = strings.TrimSpace(*in.ExpectMarker)
	}
	if in.Enabled != nil {
		cur.Enabled = *in.Enabled
	}
	if in.SortOrder != nil {
		cur.SortOrder = *in.SortOrder
	}
	if in.SourceLabel != nil {
		cur.SourceLabel = strings.TrimSpace(*in.SourceLabel)
	}
	if in.SourceURL != nil {
		cur.SourceURL = strings.TrimSpace(*in.SourceURL)
	}
	if in.SourceSyncedAt != nil {
		cur.SourceSyncedAt = in.SourceSyncedAt
	}
	if in.TagSlug != nil {
		cur.TagSlug = normalizeTargetTagSlug(*in.TagSlug)
	}
	if in.MatchDomains != nil {
		cur.MatchDomains = normalizeTargetDomains(*in.MatchDomains)
	}
	if cur.MatchDomains == nil {
		cur.MatchDomains = []string{}
	}

	err = r.store.pool.QueryRow(ctx, `
		UPDATE detection_target_configs
		SET name = $3, endpoint = $4, expect_marker = $5, enabled = $6, sort_order = $7,
		    source_label = $8, source_url = $9, source_synced_at = $10, updated_at = now(),
		    tag_slug = $11, match_domains = $12
		WHERE tenant_id = $1 AND id = $2
		RETURNING updated_at
	`, tenantID, id, cur.Name, cur.Endpoint, cur.ExpectMarker, cur.Enabled, cur.SortOrder,
		cur.SourceLabel, cur.SourceURL, cur.SourceSyncedAt, cur.TagSlug, cur.MatchDomains).Scan(&cur.UpdatedAt)
	if err != nil {
		if isTargetUniqueViolation(err) {
			return DetectionTargetConfig{}, fmt.Errorf("%w: target %q already exists in %s", ErrInvalidDetectionTarget, cur.Name, cur.Category)
		}
		return DetectionTargetConfig{}, fmt.Errorf("update detection target: %w", err)
	}
	return cur, nil
}

// UpsertByCategoryName creates or updates a target matching (tenant, category, name)
// for idempotent syncing from GitHub catalogs.
func (r *DetectionTargetRepository) UpsertByCategoryName(ctx context.Context, scope TenantScope, in CreateDetectionTargetInput) (DetectionTargetConfig, bool, error) {
	if r == nil || r.store == nil || r.store.pool == nil {
		return DetectionTargetConfig{}, false, fmt.Errorf("store is not configured")
	}
	if err := scope.Validate(); err != nil {
		return DetectionTargetConfig{}, false, err
	}
	defer r.store.invalidateTargetCache(scope.TenantID)
	cat := strings.TrimSpace(in.Category)
	if !ValidTargetCategory(cat) {
		return DetectionTargetConfig{}, false, fmt.Errorf("%w: unsupported category %q", ErrInvalidDetectionTarget, cat)
	}
	name := strings.TrimSpace(in.Name)
	if IsSingletonTargetCategory(cat) {
		name = "default"
	}
	var existingID string
	err := r.store.pool.QueryRow(ctx, `
		SELECT id::text FROM detection_target_configs
		WHERE tenant_id = $1 AND category = $2 AND lower(name) = lower($3)
		LIMIT 1
	`, scope.TenantID, cat, name).Scan(&existingID)
	if errors.Is(err, pgx.ErrNoRows) {
		created, err := r.Create(ctx, scope, in)
		if err != nil {
			return DetectionTargetConfig{}, false, err
		}
		return created, true, nil
	}
	if err != nil {
		return DetectionTargetConfig{}, false, fmt.Errorf("find detection target by name: %w", err)
	}
	ep := in.Endpoint
	mk := in.ExpectMarker
	so := in.SortOrder
	sl := in.SourceLabel
	su := in.SourceURL
	var tagPtr *string
	if strings.TrimSpace(in.TagSlug) != "" {
		ts := normalizeTargetTagSlug(in.TagSlug)
		tagPtr = &ts
	}
	var domainsPtr *[]string
	if len(in.MatchDomains) > 0 {
		md := normalizeTargetDomains(in.MatchDomains)
		domainsPtr = &md
	}
	updated, err := r.Update(ctx, scope, existingID, UpdateDetectionTargetInput{
		Endpoint:       &ep,
		ExpectMarker:   &mk,
		Enabled:        in.Enabled,
		SortOrder:      &so,
		SourceLabel:    &sl,
		SourceURL:      &su,
		SourceSyncedAt: in.SourceSyncedAt,
		TagSlug:        tagPtr,
		MatchDomains:   domainsPtr,
	})
	if err != nil {
		return DetectionTargetConfig{}, false, err
	}
	return updated, false, nil
}

func (r *DetectionTargetRepository) Delete(ctx context.Context, scope TenantScope, id string) error {
	if r == nil || r.store == nil || r.store.pool == nil {
		return fmt.Errorf("store is not configured")
	}
	if err := scope.Validate(); err != nil {
		return err
	}
	defer r.store.invalidateTargetCache(scope.TenantID)
	tenantID := scope.TenantID
	if _, err := uuid.Parse(id); err != nil {
		return ErrNotFound
	}
	tag, err := r.store.pool.Exec(ctx, `
		DELETE FROM detection_target_configs WHERE tenant_id = $1 AND id = $2
	`, tenantID, id)
	if err != nil {
		return fmt.Errorf("delete detection target: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *DetectionTargetRepository) ResetCategory(ctx context.Context, scope TenantScope, category string) error {
	if r == nil || r.store == nil || r.store.pool == nil {
		return fmt.Errorf("store is not configured")
	}
	if err := scope.Validate(); err != nil {
		return err
	}
	defer r.store.invalidateTargetCache(scope.TenantID)
	tenantID := scope.TenantID
	if !ValidTargetCategory(category) {
		return fmt.Errorf("%w: unsupported category %q", ErrInvalidDetectionTarget, category)
	}
	_, err := r.store.pool.Exec(ctx, `
		DELETE FROM detection_target_configs WHERE tenant_id = $1 AND category = $2
	`, tenantID, category)
	if err != nil {
		return fmt.Errorf("reset detection targets: %w", err)
	}
	return nil
}
