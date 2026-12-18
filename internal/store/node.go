package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"haomesh/internal/model"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Node/NodeTagDetail/NodeSource are neutral DTOs (see internal/model).
type Node = model.Node
type NodeTagDetail = model.NodeTagDetail
type NodeSource = model.NodeSource

type NodeRepository struct {
	store *Store
}

func NewNodeRepository(s *Store) *NodeRepository {
	return &NodeRepository{store: s}
}

// nodeInnerColumns is the page/filter stage. Laterals deliberately live in the
// outer stage so they run for the returned page only, not for every candidate
// row before ORDER BY/LIMIT.
const nodeInnerColumns = `n.id, n.tenant_id, n.protocol, n.server, n.port, n.transport, n.security, n.mux, n.extra, n.dialer_proxy_node_id,
	n.display_name, n.alias, n.note, n.sort_name, n.visibility, n.trust_class, n.tier, n.source_category, n.score, n.enabled,
	n.last_seen_at, n.last_probe_ok, n.last_probe_at, n.last_checked_at, n.tag_keys,
	n.metric_latency_ms, n.metric_probe_level, n.metric_country, n.metric_exit_ip,
	n.metric_throughput_bps, n.metric_unlock_granted, n.metric_unlock_total, n.metric_unlock_rank`

// nodeOuterColumns must stay in sync with scanNodeRow's Scan order.
const nodeOuterColumns = `SELECT n.id::text, n.protocol, n.server, n.port, n.display_name, n.alias, n.note, n.sort_name, n.visibility,
	n.trust_class, n.tier, n.source_category, n.score::float8, n.enabled, n.last_seen_at, n.last_probe_ok, n.last_probe_at, n.last_checked_at, n.tag_keys,
	n.transport::text, n.security::text, n.mux::text, n.extra::text, COALESCE(n.dialer_proxy_node_id::text, ''),
	n.metric_latency_ms, n.metric_probe_level, COALESCE(n.metric_country, ''), split_part(COALESCE(n.metric_exit_ip, ''), '/', 1), n.metric_throughput_bps,
	n.metric_unlock_granted, n.metric_unlock_total, n.metric_unlock_rank,
	COALESCE(li.ip_type, ''), li.asn,
	ps.consecutive_failures, ps.next_probe_at, lsu.probed_at,
	COALESCE(dr.status, ''), dr.probed_at,
	COALESCE(ni.id::text, ''), ni.created_at, COALESCE(ni.status, ''),
	COALESCE(ni.granted, -1), COALESCE(ni.total, -1), COALESCE(ni.city, ''), COALESCE(ni.region, ''),
	COALESCE(td.details, '[]'::jsonb)::text, COALESCE(src.sources, '[]'::jsonb)::text`

// nodeLateralJoins enriches a page of nodes. Every subquery is correlated by
// (tenant_id, node_id) and uses a node-scoped index. None of these values feed
// the page cursor or ORDER BY. The latency/throughput/country projections are
// maintained columns (migration 000031) rather than laterals so they can drive
// an indexed keyset scan.
const nodeLateralJoins = `
	LEFT JOIN LATERAL (
	    SELECT pr.ip_type, pr.asn
	    FROM probe_results pr
	    WHERE pr.tenant_id = n.tenant_id AND pr.node_id = n.id AND pr.level = 2 AND pr.ok
	    ORDER BY pr.probed_at DESC LIMIT 1
	) li ON true
	LEFT JOIN probe_schedule ps
	  ON ps.tenant_id = n.tenant_id AND ps.node_id = n.id
	LEFT JOIN LATERAL (
	    SELECT pr.probed_at
	    FROM probe_results pr
	    WHERE pr.tenant_id = n.tenant_id AND pr.node_id = n.id AND pr.level = 1 AND pr.ok
	    ORDER BY pr.probed_at DESC LIMIT 1
	) lsu ON true
	LEFT JOIN LATERAL (
	    SELECT dr2.status, dr2.probed_at
	    FROM detection_results dr2
	    WHERE dr2.tenant_id = n.tenant_id AND dr2.node_id = n.id
	      AND dr2.probed_at > now() - interval '14 days'
	    ORDER BY dr2.probed_at DESC LIMIT 1
	) dr ON true
	LEFT JOIN LATERAL (
	    SELECT ni.id::text, ni.created_at, ni.status,
	           COALESCE((ni.results->'ai_unlock'->'data'->>'granted')::int, -1) AS granted,
	           COALESCE((ni.results->'ai_unlock'->'data'->>'total')::int, -1) AS total,
	           ni.results->'geolocation'->'data'->>'city' AS city,
	           ni.results->'geolocation'->'data'->>'region' AS region
	    FROM node_inspections ni
	    WHERE ni.tenant_id = n.tenant_id AND ni.node_id = n.id
	    ORDER BY ni.created_at DESC LIMIT 1
	) ni ON true
	LEFT JOIN LATERAL (
	    SELECT jsonb_agg(jsonb_build_object(
	               'key', t.namespace || ':' || t.value,
	               'origin', nt.origin,
	               'confidence', nt.confidence
	           ) ORDER BY t.namespace, t.value) AS details
	    FROM node_tags nt
	    JOIN tags t ON t.tenant_id = nt.tenant_id AND t.id = nt.tag_id
	    WHERE nt.tenant_id = n.tenant_id AND nt.node_id = n.id
	) td ON true
	LEFT JOIN LATERAL (
	    SELECT jsonb_agg(jsonb_build_object(
	               'id', so.id::text,
	               'name', so.name,
	               'namePrefix', so.name_prefix,
	               'nameInSource', s.name_in_source,
	               'kind', so.kind,
	               'category', so.category,
	               'expiresAt', so.expires_at,
	               'active', s.active,
	               'lastSeenAt', s.last_seen_at
	           ) ORDER BY s.active DESC, s.last_seen_at DESC, so.id) AS sources
	    FROM sightings s
	    JOIN sources so ON so.tenant_id = s.tenant_id AND so.id = s.source_id
	    WHERE s.tenant_id = n.tenant_id AND s.node_id = n.id
	) src ON true`

// Search compiles a tag query and returns one page plus a cursor for the next
// page using the default order (last_seen DESC, id DESC). It is kept for
// callers that predate D-049; new callers use SearchPage to choose a sort key.
func (r *NodeRepository) Search(ctx context.Context, scope TenantScope, q string, limit int, cursor string) ([]Node, string, error) {
	res, err := r.SearchPage(ctx, scope, NodeSearchInput{
		Query:  q,
		Limit:  limit,
		Cursor: cursor,
	})
	if err != nil {
		return nil, "", err
	}
	return res.Nodes, res.NextCursor, nil
}

func applyInspectionMetrics(n *Node, detectionAt pgtype.Timestamptz, inspectionID string, inspectionAt pgtype.Timestamptz, inspectionStatus string, granted, total pgtype.Int4) {
	if detectionAt.Valid {
		t := detectionAt.Time
		n.LastDetectionAt = &t
	}
	n.LastInspectionID = inspectionID
	n.LastInspectionStatus = inspectionStatus
	if inspectionAt.Valid {
		t := inspectionAt.Time
		n.LastInspectionAt = &t
	}
	if granted.Valid {
		n.LastInspectionGranted = int(granted.Int32)
	}
	if total.Valid {
		n.LastInspectionTotal = int(total.Int32)
	}
	if n.LastInspectionGranted < 0 || n.LastInspectionTotal <= 0 {
		return
	}
	status := "unknown"
	switch {
	case n.LastInspectionGranted >= n.LastInspectionTotal:
		status = "granted"
	case n.LastInspectionGranted > 0:
		status = "partial"
	case n.LastInspectionGranted == 0:
		status = "blocked"
	}
	n.InspectionUnlockStatus = status
	// An unknown detection observation must not hide a valid inspection result
	// (for example when the detection target is unreachable through the node).
	// Prefer the inspection when detection is absent/unknown or older.
	if n.LastUnlockStatus == "" || n.LastUnlockStatus == "unknown" ||
		(n.LastInspectionAt != nil && n.LastDetectionAt != nil && n.LastInspectionAt.After(*n.LastDetectionAt)) {
		n.LastUnlockStatus = status
	}
}

func applyNodeMetrics(n *Node, latency, level pgtype.Int4, country, exitIP string, throughput pgtype.Int8, unlock string) {
	if latency.Valid {
		v := int(latency.Int32)
		n.LastLatencyMS = &v
	}
	if level.Valid {
		v := int(level.Int32)
		n.LastProbeLevel = &v
	}
	n.LastCountry = country
	n.LastExitIP = exitIP
	if throughput.Valid {
		v := throughput.Int64
		n.LastThroughputBPS = &v
	}
	n.LastUnlockStatus = unlock
}

// SetEnabled toggles a node's runtime availability. Disabled nodes stay in
// the catalog for audit/history but are excluded from pool membership and new
// probe schedules.
func (r *NodeRepository) SetEnabled(ctx context.Context, scope TenantScope, id string, enabled bool) (*Node, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	nodeID, err := parseUUID("node id", id)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	tag, err := r.store.pool.Exec(ctx,
		`UPDATE nodes SET enabled=$3, updated_at=now()
		 WHERE tenant_id=$1 AND id=$2`, scope.TenantID, nodeID, enabled)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	// Return the updated node even when it is flag:blocked; the public read
	// path still hides it.
	return r.getByID(ctx, scope, id, true)
}

const (
	// The sort_name maintenance expression is shared by alias edits and ingest
	// upserts so the list name key always follows alias -> primary sighting
	// name -> display_name -> empty. The primary sighting rule matches
	// primaryNodeSource and migration 000028 exactly: active first, then
	// paid_subscription, then the lowest source id. There is deliberately no
	// last_seen_at tiebreak: every ingest bumps last_seen_at, so including it
	// would let two same-category sources sharing a node swap the primary slot
	// on each refresh, rewriting sort_name for every shared node and
	// amplifying writes without a meaningful naming benefit.
	nodePrimarySourceNameExpr = `(SELECT s.name_in_source
	        FROM sightings s
	        JOIN sources so ON so.tenant_id = s.tenant_id AND so.id = s.source_id
	        WHERE s.tenant_id = n.tenant_id AND s.node_id = n.id
	        ORDER BY s.active DESC,
	                 (so.category = 'paid_subscription') DESC,
	                 so.id ASC
	        LIMIT 1)`
)

func nodeSortNameExpr(aliasExpr string) string {
	// left(..., 200) mirrors the display_name limit. name_in_source has no
	// length constraint, so an unbounded sort key could otherwise exceed the
	// btree index row limit and abort the ingest transaction.
	return `left(COALESCE(NULLIF(` + aliasExpr + `, ''), NULLIF(` + nodePrimarySourceNameExpr + `, ''), NULLIF(n.display_name, ''), ''), 200)`
}

// UpdateNodeInput is the neutral DTO (see internal/model).
type UpdateNodeInput = model.UpdateNodeInput

func (r *NodeRepository) Update(ctx context.Context, scope TenantScope, id string, in UpdateNodeInput) (*Node, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if in.Enabled == nil && in.Alias == nil && in.Note == nil && !in.HasEndpointChanges() {
		return nil, errors.New("no node fields to update")
	}
	nodeID, err := parseUUID("node id", id)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	if in.HasEndpointChanges() {
		return r.updateNodeEndpoint(ctx, scope, nodeID, in)
	}
	var alias, note any
	if in.Alias != nil && *in.Alias != "" {
		alias = *in.Alias
	}
	if in.Note != nil && *in.Note != "" {
		note = *in.Note
	}
	tag, err := r.store.pool.Exec(ctx,
		`UPDATE nodes n SET
		     enabled = CASE WHEN $3::boolean THEN $4::boolean ELSE enabled END,
		     alias = CASE WHEN $5::boolean THEN $6::text ELSE alias END,
		     note = CASE WHEN $7::boolean THEN $8::text ELSE note END,
		     sort_name = CASE WHEN $5::boolean THEN `+nodeSortNameExpr(`$6::text`)+` ELSE n.sort_name END,
		     updated_at = now()
		 WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, nodeID, in.Enabled != nil, in.Enabled,
		in.Alias != nil, alias, in.Note != nil, note)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	// Return the updated node even when it is flag:blocked; the read API still
	// hides it.
	return r.getByID(ctx, scope, id, true)
}

// SetEnabledBulk toggles enabled for up to 1000 tenant-scoped nodes. The
// update is atomic: if any id is missing or belongs to another tenant, the
// transaction rolls back and ErrNotFound is returned.
func (r *NodeRepository) SetEnabledBulk(ctx context.Context, scope TenantScope, ids []string, enabled bool) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	if len(ids) == 0 || len(ids) > 1000 {
		return 0, fmt.Errorf("node ids must contain between 1 and 1000 entries; split larger selections into batches of at most 1000")
	}
	unique := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		parsed, err := uuid.Parse(strings.TrimSpace(id))
		if err != nil {
			return 0, fmt.Errorf("invalid node id: %w", err)
		}
		unique[parsed.String()] = struct{}{}
	}
	uniqueIDs := make([]string, 0, len(unique))
	for id := range unique {
		uniqueIDs = append(uniqueIDs, id)
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx,
		`UPDATE nodes SET enabled=$3, updated_at=now()
		 WHERE tenant_id=$1 AND id = ANY($2::uuid[])`, scope.TenantID, uniqueIDs, enabled)
	if err != nil {
		return 0, err
	}
	if int(tag.RowsAffected()) != len(uniqueIDs) {
		return 0, ErrNotFound
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return len(uniqueIDs), nil
}

// GetByID loads one node by its tenant-scoped UUID. Unlike Search, the id is
// treated as an identifier rather than a query expression; engines that already
// hold a node id (detection, inspection) must use this to avoid interpreting
// the UUID as a display-name/server term. The same flag:blocked exclusion as
// Search applies so a direct read cannot reveal a node the list hides.
func (r *NodeRepository) GetByID(ctx context.Context, scope TenantScope, id string) (*Node, error) {
	return r.getByID(ctx, scope, id, false)
}

// getByID optionally includes flag:blocked nodes. SetEnabled uses
// includeBlocked=true so an existing node can still be toggled and returned
// even though the read API hides it.
func (r *NodeRepository) getByID(ctx context.Context, scope TenantScope, id string, includeBlocked bool) (*Node, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	nodeID, err := parseUUID("node id", id)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	inner := `SELECT ` + nodeInnerColumns + `
	         FROM nodes n
	         WHERE n.tenant_id = $1 AND n.id = $2`
	if !includeBlocked {
		inner += ` AND NOT ('flag:blocked' = ANY(n.tag_keys))`
	}
	sql := nodeOuterColumns + `
	        FROM (` + inner + `) n` + nodeLateralJoins
	n, err := scanNodeRow(r.store.pool.QueryRow(ctx, sql, scope.TenantID, nodeID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get node by id: %w", err)
	}
	return n, nil
}

// scanNodeRow decodes nodeOuterColumns in order. Keep both in sync.
func scanNodeRow(row rowScanner) (*Node, error) {
	var n Node
	var lastProbeOK pgtype.Bool
	var lastProbeAt, lastCheckedAt pgtype.Timestamptz
	var latency, level, asn, failures pgtype.Int4
	var metricUnlockGranted, metricUnlockTotal, metricUnlockRank pgtype.Int4
	var throughput pgtype.Int8
	var detectionAt, inspectionAt, nextProbeAt, lastSuccessAt pgtype.Timestamptz
	var inspectionGranted, inspectionTotal pgtype.Int4
	var country, exitIP, unlock, inspectionID, inspectionStatus string
	var ipType, city, region string
	var transportJSON, securityJSON, muxJSON, extraJSON, dialerProxyID, tagDetailsJSON, sourcesJSON string
	var alias, note pgtype.Text
	if err := row.Scan(&n.ID, &n.Protocol, &n.Server, &n.Port, &n.DisplayName,
		&alias, &note, &n.SortName,
		&n.Visibility, &n.TrustClass, &n.Tier, &n.SourceCategory, &n.Score, &n.Enabled, &n.LastSeenAt,
		&lastProbeOK, &lastProbeAt, &lastCheckedAt, &n.Tags,
		&transportJSON, &securityJSON, &muxJSON, &extraJSON, &dialerProxyID,
		&latency, &level, &country, &exitIP, &throughput,
		&metricUnlockGranted, &metricUnlockTotal, &metricUnlockRank,
		&ipType, &asn,
		&failures, &nextProbeAt, &lastSuccessAt,
		&unlock, &detectionAt, &inspectionID, &inspectionAt, &inspectionStatus, &inspectionGranted, &inspectionTotal,
		&city, &region, &tagDetailsJSON, &sourcesJSON); err != nil {
		return nil, err
	}
	applyNodeMetrics(&n, latency, level, country, exitIP, throughput, unlock)
	applyInspectionMetrics(&n, detectionAt, inspectionID, inspectionAt, inspectionStatus, inspectionGranted, inspectionTotal)
	if metricUnlockGranted.Valid {
		v := int(metricUnlockGranted.Int32)
		n.MetricUnlockGranted = &v
	}
	if metricUnlockTotal.Valid {
		v := int(metricUnlockTotal.Int32)
		n.MetricUnlockTotal = &v
	}
	if metricUnlockRank.Valid {
		v := int(metricUnlockRank.Int32)
		n.MetricUnlockRank = &v
	}
	if alias.Valid {
		v := alias.String
		n.Alias = &v
	}
	if note.Valid {
		v := note.String
		n.Note = &v
	}
	if lastProbeOK.Valid {
		v := lastProbeOK.Bool
		n.LastProbeOK = &v
	}
	if lastProbeAt.Valid {
		v := lastProbeAt.Time
		n.LastProbeAt = &v
	}
	if lastCheckedAt.Valid {
		v := lastCheckedAt.Time
		n.LastCheckedAt = &v
	}
	n.DialerProxyNodeID = dialerProxyID
	n.IPType = ipType
	if asn.Valid {
		v := int(asn.Int32)
		n.ASN = &v
	}
	n.City = city
	n.Region = region
	if failures.Valid {
		v := int(failures.Int32)
		n.ConsecutiveFailures = &v
	}
	if nextProbeAt.Valid {
		v := nextProbeAt.Time
		n.NextProbeAt = &v
	}
	if lastSuccessAt.Valid {
		v := lastSuccessAt.Time
		n.LastSuccessAt = &v
	}
	if err := decodeNodeConfig(&n, transportJSON, securityJSON, muxJSON, extraJSON); err != nil {
		return nil, err
	}
	if err := decodeNodeTagDetails(&n, tagDetailsJSON); err != nil {
		return nil, err
	}
	if err := decodeNodeSources(&n, sourcesJSON); err != nil {
		return nil, err
	}
	return &n, nil
}

// decodeNodeConfig projects the stored JSONB onto the canonical public structs.
// Unknown JSON keys are discarded by the typed decode, which is the store-layer
// credential filter: nothing outside the domain transport/security/mux shapes
// can reach an API response. In particular nodes.extra (which may contain
// obfs-password/plugin-opts) is never read here.
func decodeNodeConfig(n *Node, transportJSON, securityJSON, muxJSON, extraJSON string) error {
	fields := []struct {
		name string
		raw  string
		dst  any
	}{
		{"transport", transportJSON, &n.Transport},
		{"security", securityJSON, &n.Security},
		{"mux", muxJSON, &n.Mux},
		{"extra", extraJSON, &n.Extra},
	}
	for _, f := range fields {
		if f.raw == "" {
			continue
		}
		if err := json.Unmarshal([]byte(f.raw), f.dst); err != nil {
			return fmt.Errorf("decode node %s json: %w", f.name, err)
		}
	}
	return nil
}

func decodeNodeTagDetails(n *Node, raw string) error {
	n.TagDetails = make([]NodeTagDetail, 0)
	if raw == "" {
		return nil
	}
	if err := json.Unmarshal([]byte(raw), &n.TagDetails); err != nil {
		return fmt.Errorf("decode node tag details: %w", err)
	}
	return nil
}

func decodeNodeSources(n *Node, raw string) error {
	n.Sources = make([]NodeSource, 0)
	if raw == "" {
		return nil
	}
	if err := json.Unmarshal([]byte(raw), &n.Sources); err != nil {
		return fmt.Errorf("decode node sources: %w", err)
	}
	n.PrimarySource = primaryNodeSource(n.Sources)
	if n.PrimarySource != nil {
		n.SourceName = n.PrimarySource.NameInSource
	}
	return nil
}

// primaryNodeSource implements the same rule as the SQL sort_name expression:
// active sources first, then paid_subscription, then the lowest source id.
// The source id tiebreak keeps the choice stable across refreshes; the display
// order of Sources (active, then most recently seen) is independent.
func primaryNodeSource(sources []NodeSource) *NodeSource {
	if len(sources) == 0 {
		return nil
	}
	candidates := sources
	active := make([]NodeSource, 0, len(sources))
	for _, s := range sources {
		if s.Active {
			active = append(active, s)
		}
	}
	if len(active) > 0 {
		candidates = active
	}
	pick := candidates[0]
	for _, s := range candidates[1:] {
		if primarySourceBefore(s, pick) {
			pick = s
		}
	}
	return &pick
}

// primarySourceBefore reports whether a outranks b for the primary source
// slot: paid_subscription first, then the lowest source id.
func primarySourceBefore(a, b NodeSource) bool {
	aPaid := a.Category == SourceCategoryPaidSubscription
	bPaid := b.Category == SourceCategoryPaidSubscription
	if aPaid != bPaid {
		return aPaid
	}
	return a.ID < b.ID
}

func decodeCursor(cursor string) (time.Time, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, "", fmt.Errorf("invalid cursor: %w", err)
	}
	parts := strings.SplitN(string(raw), "|", 2)
	if len(parts) != 2 {
		return time.Time{}, "", fmt.Errorf("invalid cursor payload")
	}
	t, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return time.Time{}, "", fmt.Errorf("invalid cursor time: %w", err)
	}
	parsed, err := uuid.Parse(parts[1])
	if err != nil || parsed.String() != parts[1] {
		return time.Time{}, "", fmt.Errorf("invalid cursor id")
	}
	return t, parsed.String(), nil
}

// IngestError is the neutral DTO (see internal/model).
type IngestError = model.IngestError

type IngestErrorRepository struct {
	store *Store
}

func NewIngestErrorRepository(s *Store) *IngestErrorRepository {
	return &IngestErrorRepository{store: s}
}

func (r *IngestErrorRepository) List(ctx context.Context, scope TenantScope, sourceID string, limit int) ([]IngestError, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if sourceID != "" {
		if _, err := uuid.Parse(sourceID); err != nil {
			return nil, fmt.Errorf("invalid source id: %w", err)
		}
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	sql := `SELECT id, source_id::text, raw_entry, error_code, error_message, occurred_at
	        FROM ingest_errors WHERE tenant_id=$1`
	args := []any{scope.TenantID}
	if sourceID != "" {
		args = append(args, sourceID)
		sql += ` AND source_id=$2`
	}
	args = append(args, limit)
	sql += fmt.Sprintf(" ORDER BY occurred_at DESC LIMIT $%d", len(args))
	rows, err := r.store.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []IngestError
	for rows.Next() {
		var e IngestError
		if err := rows.Scan(&e.ID, &e.SourceID, &e.RawEntry, &e.ErrorCode, &e.ErrorMessage, &e.OccurredAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
