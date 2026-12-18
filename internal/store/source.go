package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"haomesh/internal/model"
	"haomesh/internal/schedule"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Source/SourceUpdate/FetchState are neutral DTOs (see internal/model).
type Source = model.Source
type SourceUpdate = model.SourceUpdate
type FetchState = model.FetchState

type SourceRepository struct {
	store *Store
}

func NewSourceRepository(s *Store) *SourceRepository {
	return &SourceRepository{store: s}
}

func (r *SourceRepository) Create(ctx context.Context, scope TenantScope, s Source) (*Source, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	if s.Kind == "" {
		s.Kind = "manual"
	}
	if s.Visibility == "" {
		s.Visibility = "private"
	}
	if s.TrustClass == "" {
		s.TrustClass = "T4"
	}
	if s.Category == "" {
		s.Category = SourceCategoryUnclassified
	}
	category, err := normalizeSourceCategory(s.Category)
	if err != nil {
		return nil, err
	}
	s.Category = category
	if s.ProbeTrafficBudgetBytes != nil {
		if *s.ProbeTrafficBudgetBytes < 0 {
			return nil, errors.New("probeTrafficBudgetBytes must be non-negative")
		}
		if *s.ProbeTrafficBudgetBytes == 0 {
			s.ProbeTrafficBudgetBytes = nil
		}
	}
	s.RefreshCron = strings.TrimSpace(s.RefreshCron)
	if s.RefreshCron != "" && !schedule.Valid(s.RefreshCron) {
		return nil, fmt.Errorf("invalid refreshCron expression")
	}
	if s.RefreshIntervalSec == 0 {
		s.RefreshIntervalSec = 3600
	}
	if s.Headers == nil {
		s.Headers = map[string]string{}
	}
	if !s.ParseUsageSet {
		s.ParseUsage = true
	}
	headersJSON, err := json.Marshal(s.Headers)
	if err != nil {
		return nil, fmt.Errorf("encode source headers: %w", err)
	}
	if s.NameReplacements == nil {
		s.NameReplacements = []model.NameReplacement{}
	}
	replacementsJSON, err := json.Marshal(s.NameReplacements)
	if err != nil {
		return nil, fmt.Errorf("encode name replacements: %w", err)
	}
	s.TenantID = scope.TenantID
	err = r.store.pool.QueryRow(ctx,
		`INSERT INTO sources
		 (id, tenant_id, name, name_prefix, kind, url, visibility, trust_class, category, refresh_interval_sec, user_agent, enabled,
		  etag, last_modified, no_speedtest, quota_bytes, used_bytes, expires_at, probe_traffic_budget_bytes,
		  note, headers, schedule_enabled, name_filter, protocol_allow, protocol_deny,
		  logo, group_name, parse_usage, insecure_tls, recheck_after_refresh, auto_country,
		  name_replacements, unique_names, proxy_node_id, name_exclude, refresh_cron)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,
		         $20,$21::jsonb,$22,$23,$24,$25,
		         $26,$27,$28,$29,$30,$31,$32::jsonb,$33,$34::uuid,$35,$36)
		 RETURNING created_at, updated_at`,
		s.ID, s.TenantID, s.Name, s.NamePrefix, s.Kind, nullableString(s.URL), s.Visibility, s.TrustClass, s.Category,
		s.RefreshIntervalSec, s.UserAgent, s.Enabled, nullableString(s.ETag), nullableString(s.LastModified),
		s.NoSpeedtest, s.QuotaBytes, s.UsedBytes, s.ExpiresAt, s.ProbeTrafficBudgetBytes,
		s.Note, string(headersJSON), s.ScheduleEnabled, s.NameFilter,
		stringSliceArg(s.ProtocolAllow), stringSliceArg(s.ProtocolDeny),
		s.Logo, s.GroupName, s.ParseUsage, s.InsecureTLS, s.RecheckAfterRefresh, s.AutoCountry,
		string(replacementsJSON), s.UniqueNames, nullableString(s.ProxyNodeID), s.NameExclude, s.RefreshCron).
		Scan(&s.CreatedAt, &s.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *SourceRepository) Get(ctx context.Context, scope TenantScope, id string) (*Source, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, fmt.Errorf("invalid source id: %w", err)
	}
	return r.scanOne(ctx, `WHERE s.tenant_id=$1 AND s.id=$2`, scope.TenantID, id)
}

func (r *SourceRepository) List(ctx context.Context, scope TenantScope) ([]Source, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		sourceSelect+`
		 WHERE s.tenant_id=$1 ORDER BY s.created_at DESC`, scope.TenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Source
	for rows.Next() {
		s, err := scanSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

func (r *SourceRepository) UpdateFetchState(ctx context.Context, scope TenantScope, id string, st FetchState) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if _, err := uuid.Parse(id); err != nil {
		return fmt.Errorf("invalid source id: %w", err)
	}
	_, err := r.store.pool.Exec(ctx,
		`UPDATE sources SET
		   last_fetch_at = $1,
		   last_success_at = CASE WHEN $2::boolean THEN $1 ELSE last_success_at END,
		   last_error = $3,
		   consecutive_failures = $4,
		   etag = COALESCE(NULLIF($5,''), etag),
		   last_modified = COALESCE(NULLIF($6,''), last_modified),
		   quota_bytes = COALESCE($7, quota_bytes),
		   used_bytes = COALESCE($8, used_bytes),
		   expires_at = COALESCE($9, expires_at),
		   updated_at = now()
		 WHERE tenant_id=$10 AND id=$11`,
		st.FetchedAt, st.Success, st.LastError, st.ConsecutiveFailures, st.ETag, st.LastModified,
		st.QuotaBytes, st.UsedBytes, st.ExpiresAt, scope.TenantID, id)
	return err
}

// SourceUpdate carries optional editable fields. A nil pointer leaves the
// current value unchanged; URL and UserAgent can be cleared with a pointer to
// an empty string.
func (r *SourceRepository) Update(ctx context.Context, scope TenantScope, id string, in SourceUpdate) (*Source, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, fmt.Errorf("invalid source id: %w", err)
	}
	if in.Category != nil {
		category, err := normalizeSourceCategory(*in.Category)
		if err != nil {
			return nil, err
		}
		in.Category = &category
	}
	if in.RefreshCron != nil {
		trimmed := strings.TrimSpace(*in.RefreshCron)
		if trimmed != "" && !schedule.Valid(trimmed) {
			return nil, fmt.Errorf("invalid refreshCron expression")
		}
		in.RefreshCron = &trimmed
	}
	var setBudget bool
	var budgetVal int64
	if in.ProbeTrafficBudgetBytes != nil {
		if *in.ProbeTrafficBudgetBytes < 0 {
			return nil, errors.New("probeTrafficBudgetBytes must be non-negative")
		}
		setBudget = true
		budgetVal = *in.ProbeTrafficBudgetBytes
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx,
		`UPDATE sources SET
		   name = COALESCE($3, name),
		   name_prefix = CASE WHEN $18::boolean THEN $19 ELSE name_prefix END,
		   url = CASE WHEN $4::boolean THEN NULLIF($5, '') ELSE url END,
		   visibility = COALESCE($6, visibility),
		   trust_class = COALESCE($7, trust_class),
		   category = COALESCE($8, category),
		   refresh_interval_sec = COALESCE($9, refresh_interval_sec),
		   user_agent = CASE WHEN $10::boolean THEN $11 ELSE user_agent END,
		   enabled = COALESCE($12, enabled),
		   no_speedtest = COALESCE($13, no_speedtest),
		   note = CASE WHEN $20::boolean THEN $21 ELSE note END,
		   headers = CASE WHEN $22::boolean THEN $23::jsonb ELSE headers END,
		   schedule_enabled = COALESCE($24, schedule_enabled),
		   name_filter = CASE WHEN $25::boolean THEN $26 ELSE name_filter END,
		   name_exclude = CASE WHEN $45::boolean THEN $46 ELSE name_exclude END,
		   protocol_allow = CASE WHEN $27::boolean THEN $28 ELSE protocol_allow END,
		   protocol_deny = CASE WHEN $29::boolean THEN $30 ELSE protocol_deny END,
		   logo = CASE WHEN $31::boolean THEN $32 ELSE logo END,
		   group_name = CASE WHEN $33::boolean THEN $34 ELSE group_name END,
		   parse_usage = COALESCE($35, parse_usage),
		   insecure_tls = COALESCE($36, insecure_tls),
		   recheck_after_refresh = COALESCE($37, recheck_after_refresh),
		   auto_country = COALESCE($38, auto_country),
		   name_replacements = CASE WHEN $39::boolean THEN $40::jsonb ELSE name_replacements END,
		   unique_names = COALESCE($41, unique_names),
		   proxy_node_id = CASE WHEN $42::boolean THEN NULLIF($43, '')::uuid ELSE proxy_node_id END,
		   kind = COALESCE($44, kind),
		   refresh_cron = CASE WHEN $47::boolean THEN $48 ELSE refresh_cron END,
		   probe_traffic_budget_bytes = CASE
		     WHEN $16::boolean THEN NULLIF($17::bigint, 0)
		     ELSE probe_traffic_budget_bytes
		   END,
		   archived_at = CASE
		     WHEN NOT $14::boolean THEN archived_at
		     WHEN $15::boolean THEN COALESCE(archived_at, now())
		     ELSE NULL
		   END,
		   updated_at = now()
		 WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, id, optionalString(in.Name), in.URL != nil, optionalString(in.URL),
		optionalString(in.Visibility), optionalString(in.TrustClass), optionalString(in.Category),
		in.RefreshIntervalSec, in.UserAgent != nil, optionalString(in.UserAgent), in.Enabled, in.NoSpeedtest,
		in.Archived != nil, in.Archived != nil && *in.Archived,
		setBudget, budgetVal, in.NamePrefix != nil, optionalString(in.NamePrefix),
		in.Note != nil, optionalString(in.Note), in.Headers != nil, headersArg(in.Headers),
		in.ScheduleEnabled, in.NameFilter != nil, optionalString(in.NameFilter),
		in.ProtocolAllow != nil, stringSliceArg(derefStrings(in.ProtocolAllow)),
		in.ProtocolDeny != nil, stringSliceArg(derefStrings(in.ProtocolDeny)),
		in.Logo != nil, optionalString(in.Logo), in.GroupName != nil, optionalString(in.GroupName),
		in.ParseUsage, in.InsecureTLS, in.RecheckAfterRefresh, in.AutoCountry,
		in.NameReplacements != nil, replacementsArg(in.NameReplacements), in.UniqueNames,
		in.ProxyNodeID != nil, optionalString(in.ProxyNodeID), optionalString(in.Kind),
		in.NameExclude != nil, optionalString(in.NameExclude), in.RefreshCron != nil, optionalString(in.RefreshCron))
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	// Category, visibility and trust are inherited by nodes at ingest time.
	// Recompute the affected nodes in the same transaction so an edited source
	// never leaves its nodes on the previous attributes. Archiving does not
	// deactivate sightings, but recomputing keeps the cache defensively in sync.
	if in.Category != nil || in.Visibility != nil || in.TrustClass != nil || in.Archived != nil {
		if err := recomputeSourceNodeAttributesTx(ctx, tx, scope.TenantID, id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return r.Get(ctx, scope, id)
}

// Delete removes one source in a transaction (cascading snapshots, sightings,
// ingest errors, and probe usage rows) and prunes any orphaned nodes whose last
// sighting belonged to this source.
func (r *SourceRepository) Delete(ctx context.Context, scope TenantScope, id string) (int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return 0, fmt.Errorf("invalid source id: %w", err)
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx,
		`DELETE FROM sources WHERE tenant_id = $1 AND id = $2`,
		scope.TenantID, id)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() == 0 {
		return 0, ErrNotFound
	}
	// Clean up orphaned nodes left with zero sightings after cascade.
	orphanTag, err := tx.Exec(ctx,
		`DELETE FROM nodes n
		 WHERE n.tenant_id = $1
		   AND NOT EXISTS (
		     SELECT 1 FROM sightings s
		     WHERE s.tenant_id = n.tenant_id AND s.node_id = n.id
		   )`,
		scope.TenantID)
	if err != nil {
		return 0, err
	}
	// Clear any dangling proxy_node_id pointers on remaining sources.
	if _, err := tx.Exec(ctx,
		`UPDATE sources s
		 SET proxy_node_id = NULL, updated_at = now()
		 WHERE s.tenant_id = $1
		   AND s.proxy_node_id IS NOT NULL
		   AND NOT EXISTS (
		     SELECT 1 FROM nodes n
		     WHERE n.tenant_id = s.tenant_id AND n.id = s.proxy_node_id
		   )`,
		scope.TenantID); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return orphanTag.RowsAffected(), nil
}

func (r *SourceRepository) scanOne(ctx context.Context, where string, args ...any) (*Source, error) {
	row := r.store.pool.QueryRow(ctx, sourceSelect+` `+where, args...)
	s, err := scanSource(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return s, err
}

// sourceSelect adds per-source health metrics used by the Sources page. The
// latest content snapshot keeps the last successful/parse_error entry counts;
// not_modified rows are attempts only and do not affect content metrics.
const sourceSelect = `SELECT s.id::text, s.tenant_id::text, s.name, COALESCE(s.name_prefix,''), s.kind, COALESCE(s.url,''), s.visibility, s.trust_class, s.category,
	       s.refresh_interval_sec, COALESCE(s.refresh_cron,''), s.user_agent, s.enabled, s.archived_at, COALESCE(s.etag,''), COALESCE(s.last_modified,''),
	       s.note, s.headers::text, s.schedule_enabled, s.name_filter, s.name_exclude, s.protocol_allow, s.protocol_deny,
	       s.logo, s.group_name, s.parse_usage, s.insecure_tls, s.recheck_after_refresh, s.auto_country,
	       s.name_replacements::text, s.unique_names, s.proxy_node_id::text,
	       s.last_fetch_at, s.last_success_at, COALESCE(s.last_error,''), s.consecutive_failures,
	       s.quota_bytes, s.used_bytes, s.expires_at, s.no_speedtest, s.probe_traffic_budget_bytes, s.created_at, s.updated_at,
	       COALESCE(ls.entry_count,0), COALESCE(ls.error_count,0), COALESCE(sa.active_sightings,0),
	       COALESCE(a.ok,0)::numeric / NULLIF(a.attempts,0)
	FROM sources s
	LEFT JOIN LATERAL (
	  SELECT entry_count, error_count FROM source_snapshots
	  WHERE tenant_id=s.tenant_id AND source_id=s.id AND status IN ('success','parse_error')
	  ORDER BY fetched_at DESC LIMIT 1
	) ls ON true
	LEFT JOIN LATERAL (
	  SELECT count(*) AS active_sightings FROM sightings sg
	  WHERE sg.tenant_id=s.tenant_id AND sg.source_id=s.id AND sg.active
	) sa ON true
	LEFT JOIN LATERAL (
	  SELECT count(*) AS attempts,
	         count(*) FILTER (WHERE status IN ('success','parse_error','not_modified')) AS ok
	  FROM source_snapshots
	  WHERE tenant_id=s.tenant_id AND source_id=s.id AND fetched_at > now() - interval '24 hours'
	) a ON true`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSource(row rowScanner) (*Source, error) {
	var s Source
	var lastFetch, lastSuccess, expires, archived pgtype.Timestamptz
	var quota, used, budget pgtype.Int8
	var successRate pgtype.Numeric
	var headersJSON, replacementsJSON string
	var proxyNodeID pgtype.UUID
	err := row.Scan(&s.ID, &s.TenantID, &s.Name, &s.NamePrefix, &s.Kind, &s.URL, &s.Visibility, &s.TrustClass, &s.Category,
		&s.RefreshIntervalSec, &s.RefreshCron, &s.UserAgent, &s.Enabled, &archived, &s.ETag, &s.LastModified,
		&s.Note, &headersJSON, &s.ScheduleEnabled, &s.NameFilter, &s.NameExclude, &s.ProtocolAllow, &s.ProtocolDeny,
		&s.Logo, &s.GroupName, &s.ParseUsage, &s.InsecureTLS, &s.RecheckAfterRefresh, &s.AutoCountry,
		&replacementsJSON, &s.UniqueNames, &proxyNodeID,
		&lastFetch, &lastSuccess, &s.LastError, &s.ConsecutiveFailures,
		&quota, &used, &expires, &s.NoSpeedtest, &budget, &s.CreatedAt, &s.UpdatedAt,
		&s.LatestEntryCount, &s.LatestErrorCount, &s.ActiveSightings, &successRate)
	if err != nil {
		return nil, err
	}
	s.LastFetchAt = timePtr(lastFetch)
	s.LastSuccessAt = timePtr(lastSuccess)
	s.ExpiresAt = timePtr(expires)
	s.ArchivedAt = timePtr(archived)
	s.QuotaBytes = int64Ptr(quota)
	s.UsedBytes = int64Ptr(used)
	s.ProbeTrafficBudgetBytes = int64Ptr(budget)
	if headersJSON != "" {
		_ = json.Unmarshal([]byte(headersJSON), &s.Headers)
	}
	if s.Headers == nil {
		s.Headers = map[string]string{}
	}
	s.ParseUsageSet = true
	s.ProxyNodeID = ""
	if proxyNodeID.Valid {
		s.ProxyNodeID = uuid.UUID(proxyNodeID.Bytes).String()
	}
	if replacementsJSON != "" {
		_ = json.Unmarshal([]byte(replacementsJSON), &s.NameReplacements)
	}
	if s.NameReplacements == nil {
		s.NameReplacements = []model.NameReplacement{}
	}
	if successRate.Valid && successRate.Int != nil {
		rate, _ := successRate.Float64Value()
		s.FetchSuccessRate24h = rate.Float64
	}
	return &s, nil
}

func timePtr(v pgtype.Timestamptz) *time.Time {
	if !v.Valid {
		return nil
	}
	t := v.Time
	return &t
}

func int64Ptr(v pgtype.Int8) *int64 {
	if !v.Valid {
		return nil
	}
	i := v.Int64
	return &i
}

func stringSliceArg(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func derefStrings(values *[]string) []string {
	if values == nil {
		return nil
	}
	return *values
}

func headersArg(headers *map[string]string) string {
	if headers == nil {
		return "{}"
	}
	data, err := json.Marshal(*headers)
	if err != nil {
		return "{}"
	}
	return string(data)
}

func replacementsArg(values *[]model.NameReplacement) string {
	if values == nil {
		return "[]"
	}
	data, err := json.Marshal(*values)
	if err != nil {
		return "[]"
	}
	return string(data)
}

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func optionalString(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}
