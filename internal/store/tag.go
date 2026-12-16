package store

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nodehub/internal/model"
)

// TagKey is the neutral tag key DTO (see internal/model).
type TagKey = model.TagKey

type NodeTagSet struct {
	NodeID string
	Tags   []TagKey
}

type TagRepository struct {
	store *Store
}

func NewTagRepository(s *Store) *TagRepository {
	return &TagRepository{store: s}
}

// ListUsage returns the tenant's tag catalog with the number of non-archived
// nodes carrying each tag. System tags are included so the UI can explain the
// full namespace; callers that only offer manual selection filter them out.
func (r *TagRepository) ListUsage(ctx context.Context, scope TenantScope) ([]model.TagUsage, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT t.namespace, t.value, t.system,
		        count(n.id) FILTER (WHERE n.archived_at IS NULL)::int
		 FROM tags t
		 LEFT JOIN node_tags nt
		   ON nt.tenant_id = t.tenant_id AND nt.tag_id = t.id
		 LEFT JOIN nodes n
		   ON n.tenant_id = nt.tenant_id AND n.id = nt.node_id
		 WHERE t.tenant_id = $1
		 GROUP BY t.namespace, t.value, t.system
		 ORDER BY t.namespace, count(n.id) FILTER (WHERE n.archived_at IS NULL) DESC, t.value`,
		scope.TenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.TagUsage, 0)
	for rows.Next() {
		var usage model.TagUsage
		if err := rows.Scan(&usage.Namespace, &usage.Value, &usage.System, &usage.NodeCount); err != nil {
			return nil, err
		}
		out = append(out, usage)
	}
	return out, rows.Err()
}

// CountryCounts returns the non-archived node count per canonical country
// code. It powers data-driven region tag suggestions.
func (r *TagRepository) CountryCounts(ctx context.Context, scope TenantScope) (map[string]int, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT UPPER(TRIM(metric_country)), count(*)::int
		 FROM nodes
		 WHERE tenant_id=$1 AND archived_at IS NULL AND TRIM(metric_country) <> ''
		 GROUP BY 1`,
		scope.TenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	counts := make(map[string]int)
	for rows.Next() {
		var country string
		var count int
		if err := rows.Scan(&country, &count); err != nil {
			return nil, err
		}
		counts[country] = count
	}
	return counts, rows.Err()
}

// ApplySystemTags materializes proto/vis/trust/src tags for ingested nodes and
// recomputes the node tag_keys cache. Manual tags are never overwritten. src is
// replaced with the source of the current ingest so a node that moved between
// sources does not keep a stale src tag.
func (r *TagRepository) ApplySystemTags(ctx context.Context, scope TenantScope, sets []NodeTagSet) error {
	return r.applyTagSets(ctx, scope, sets, []string{"vis", "trust", "src"})
}

// ApplyProbeTags materializes country/asn/iptype/speed tags and replaces only
// those namespaces. Proto/vis/trust/src and manual tags are untouched.
func (r *TagRepository) ApplyProbeTags(ctx context.Context, scope TenantScope, sets []NodeTagSet) error {
	return r.applyTagSets(ctx, scope, sets, []string{"country", "asn", "iptype", "speed"})
}

func (r *TagRepository) applyTagSets(ctx context.Context, scope TenantScope, sets []NodeTagSet, clearNamespaces []string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if len(sets) == 0 {
		return nil
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	unique := map[string]TagKey{}
	for _, set := range sets {
		for _, tag := range set.Tags {
			unique[tag.String()] = tag
		}
	}
	var ids map[string]string
	if len(unique) > 0 {
		ids, err = ensureTagsTx(ctx, tx, scope.TenantID, mapValues(unique), true)
		if err != nil {
			return err
		}
	} else {
		ids = map[string]string{}
	}

	nodeIDs := make([]string, 0, len(sets))
	for _, set := range sets {
		nodeIDs = append(nodeIDs, set.NodeID)
	}

	// Replace only the derived namespaces owned by this materialization.
	if _, err := tx.Exec(ctx,
		`DELETE FROM node_tags nt
		 USING tags t
		 WHERE nt.tenant_id=$1 AND t.tenant_id=$1 AND nt.tag_id=t.id
		   AND nt.node_id = ANY($2::uuid[])
		   AND t.namespace = ANY($3::text[])
		   AND nt.origin='system'`,
		scope.TenantID, nodeIDs, clearNamespaces); err != nil {
		return fmt.Errorf("clear derived tags: %w", err)
	}

	const tagInsertBatchSize = 2000
	batch := &pgx.Batch{}
	queued := 0
	flush := func() error {
		if queued == 0 {
			return nil
		}
		if _, err := runTxBatch(ctx, tx, batch, func(br pgx.BatchResults, n int) error {
			for i := 0; i < n; i++ {
				if _, err := br.Exec(); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return fmt.Errorf("insert system tags: %w", err)
		}
		batch = &pgx.Batch{}
		queued = 0
		return nil
	}
	for _, set := range sets {
		for _, tag := range set.Tags {
			tagID, ok := ids[tag.String()]
			if !ok {
				continue
			}
			batch.Queue(
				`INSERT INTO node_tags (tenant_id, node_id, tag_id, origin)
				 VALUES ($1,$2,$3,'system')
				 ON CONFLICT (tenant_id, node_id, tag_id) DO NOTHING`,
				scope.TenantID, set.NodeID, tagID)
			queued++
			if queued >= tagInsertBatchSize {
				if err := flush(); err != nil {
					return err
				}
			}
		}
	}
	if err := flush(); err != nil {
		return err
	}

	if err := recalcTagKeysTx(ctx, tx, scope.TenantID, nodeIDs); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ApplySystemTagsForNodes reads effective visibility/trust from the database,
// then materializes proto/vis/trust/src tags. Reading from the database avoids
// downgrading a previously private node when a public source imports it again.
func (r *TagRepository) ApplySystemTagsForNodes(ctx context.Context, scope TenantScope, sourceID string, nodeIDs []string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if len(nodeIDs) == 0 {
		return nil
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT id::text, protocol, visibility, trust_class
		 FROM nodes WHERE tenant_id=$1 AND id = ANY($2::uuid[])`,
		scope.TenantID, nodeIDs)
	if err != nil {
		return err
	}
	defer rows.Close()

	sets := make([]NodeTagSet, 0, len(nodeIDs))
	for rows.Next() {
		var id, protocol, visibility, trustClass string
		if err := rows.Scan(&id, &protocol, &visibility, &trustClass); err != nil {
			return err
		}
		tags := []TagKey{
			{Namespace: "proto", Value: protocol},
			{Namespace: "vis", Value: visibility},
			{Namespace: "trust", Value: trustClass},
		}
		if sourceID != "" {
			tags = append(tags, TagKey{Namespace: "src", Value: sourceID})
		}
		sets = append(sets, NodeTagSet{NodeID: id, Tags: tags})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return r.ApplySystemTags(ctx, scope, sets)
}

// ApplyProbeTagsForNodes reads the latest successful L2/L3 evidence and
// materializes country/asn/iptype/speed tags. It is intentionally separate from
// ApplySystemTagsForNodes so a 100k ingest does not run two lateral probe
// scans per node.
func (r *TagRepository) ApplyProbeTagsForNodes(ctx context.Context, scope TenantScope, nodeIDs []string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if len(nodeIDs) == 0 {
		return nil
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT n.id::text,
		        COALESCE(l2.country, ''), COALESCE(l2.asn, 0), COALESCE(l2.ip_type, ''),
		        COALESCE(l3.throughput_bps, 0)
		 FROM nodes n
		 LEFT JOIN LATERAL (
		   SELECT country, asn, ip_type
		   FROM probe_results
		   WHERE tenant_id=n.tenant_id AND node_id=n.id AND level=2 AND ok
		   ORDER BY probed_at DESC LIMIT 1
		 ) l2 ON true
		 LEFT JOIN LATERAL (
		   SELECT throughput_bps
		   FROM probe_results
		   WHERE tenant_id=n.tenant_id AND node_id=n.id AND level=3 AND ok
		   ORDER BY probed_at DESC LIMIT 1
		 ) l3 ON true
		 WHERE n.tenant_id=$1 AND n.id = ANY($2::uuid[])`,
		scope.TenantID, nodeIDs)
	if err != nil {
		return err
	}
	defer rows.Close()

	sets := make([]NodeTagSet, 0, len(nodeIDs))
	for rows.Next() {
		var id, country, ipType string
		var asn, throughput int64
		if err := rows.Scan(&id, &country, &asn, &ipType, &throughput); err != nil {
			return err
		}
		tags := make([]TagKey, 0, 4)
		if country != "" {
			tags = append(tags, TagKey{Namespace: "country", Value: strings.ToLower(country)})
		}
		if asn > 0 {
			tags = append(tags, TagKey{Namespace: "asn", Value: strconv.FormatInt(asn, 10)})
		}
		if ipType != "" {
			tags = append(tags, TagKey{Namespace: "iptype", Value: strings.ToLower(ipType)})
		}
		if throughput > 0 {
			bucket := "slow"
			if throughput >= 20_000_000 {
				bucket = "fast"
			} else if throughput >= 5_000_000 {
				bucket = "medium"
			}
			tags = append(tags, TagKey{Namespace: "speed", Value: bucket})
		}
		sets = append(sets, NodeTagSet{NodeID: id, Tags: tags})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return r.ApplyProbeTags(ctx, scope, sets)
}

// ApplyManualTags adds and removes manual tags on one node.
func (r *TagRepository) ApplyManualTags(ctx context.Context, scope TenantScope, nodeID string, add, remove []TagKey) error {
	return r.ApplyManualTagsBulk(ctx, scope, []string{nodeID}, add, remove)
}

// ApplyManualTagsBulk applies the same manual tag changes to many nodes in one
// transaction. Reserved namespaces are rejected; system tags are never removed.
func (r *TagRepository) ApplyManualTagsBulk(ctx context.Context, scope TenantScope, nodeIDs []string, add, remove []TagKey) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if len(nodeIDs) == 0 {
		return fmt.Errorf("at least one node id is required")
	}
	if err := validateManualTagKeys(add, remove); err != nil {
		return err
	}
	unique := make(map[string]struct{}, len(nodeIDs))
	for _, id := range nodeIDs {
		if _, err := uuid.Parse(id); err != nil {
			return fmt.Errorf("invalid node id: %w", err)
		}
		unique[id] = struct{}{}
	}
	uniqueIDs := make([]string, 0, len(unique))
	for id := range unique {
		uniqueIDs = append(uniqueIDs, id)
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var count int
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM nodes WHERE tenant_id=$1 AND id = ANY($2::uuid[])`,
		scope.TenantID, uniqueIDs).Scan(&count); err != nil {
		return err
	}
	if count != len(uniqueIDs) {
		return ErrNotFound
	}

	for _, tag := range remove {
		if _, err := tx.Exec(ctx,
			`DELETE FROM node_tags nt
			 USING tags t
			 WHERE nt.tenant_id=$1 AND t.tenant_id=$1 AND nt.tag_id=t.id
			   AND nt.node_id = ANY($2::uuid[]) AND t.namespace=$3 AND t.value=$4
			   AND nt.origin IN ('manual','rule','auto')`,
			scope.TenantID, uniqueIDs, tag.Namespace, tag.Value); err != nil {
			return fmt.Errorf("remove tag: %w", err)
		}
	}

	ids, err := ensureTagsTx(ctx, tx, scope.TenantID, add, false)
	if err != nil {
		return err
	}
	batch := &pgx.Batch{}
	for _, nodeID := range uniqueIDs {
		for _, tag := range add {
			tagID, ok := ids[tag.String()]
			if !ok {
				continue
			}
			batch.Queue(
				`INSERT INTO node_tags (tenant_id, node_id, tag_id, origin)
				 VALUES ($1,$2,$3,'manual')
				 ON CONFLICT (tenant_id, node_id, tag_id) DO UPDATE
				 SET origin='manual', updated_at=now()`,
				scope.TenantID, nodeID, tagID)
		}
	}
	if _, err := runTxBatch(ctx, tx, batch, func(br pgx.BatchResults, n int) error {
		for i := 0; i < n; i++ {
			if _, err := br.Exec(); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return fmt.Errorf("add tags: %w", err)
	}
	if err := recalcTagKeysTx(ctx, tx, scope.TenantID, uniqueIDs); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func validateManualTagKeys(add, remove []TagKey) error {
	for _, tag := range append(append([]TagKey{}, add...), remove...) {
		if strings.TrimSpace(tag.Namespace) == "" || strings.TrimSpace(tag.Value) == "" {
			return fmt.Errorf("tag namespace and value are required")
		}
		if model.IsReservedTagNamespace(tag.Namespace) {
			return model.ReservedTagNamespaceError(tag.Namespace, "set manually")
		}
	}
	return nil
}

func ensureTagsTx(ctx context.Context, tx pgx.Tx, tenantID string, tags []TagKey, system bool) (map[string]string, error) {
	ids := make(map[string]string, len(tags))
	if len(tags) == 0 {
		return ids, nil
	}
	batch := &pgx.Batch{}
	for _, tag := range tags {
		batch.Queue(
			`INSERT INTO tags (id, tenant_id, namespace, value, system)
			 VALUES ($1,$2,$3,$4,$5)
			 ON CONFLICT (tenant_id, namespace, value) DO UPDATE
			 SET system = tags.system OR EXCLUDED.system
			 RETURNING id`,
			uuid.NewString(), tenantID, tag.Namespace, tag.Value, system)
	}
	br := tx.SendBatch(ctx, batch)
	defer br.Close()
	for _, tag := range tags {
		var id string
		if err := br.QueryRow().Scan(&id); err != nil {
			return nil, fmt.Errorf("ensure tag %s: %w", tag, err)
		}
		ids[tag.String()] = id
	}
	return ids, nil
}

func recalcTagKeysTx(ctx context.Context, tx pgx.Tx, tenantID string, nodeIDs []string) error {
	if len(nodeIDs) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx,
		`UPDATE nodes n SET tag_keys = COALESCE((
		   SELECT array_agg(t.namespace || ':' || t.value ORDER BY t.namespace, t.value)
		   FROM node_tags nt
		   JOIN tags t ON t.tenant_id = nt.tenant_id AND t.id = nt.tag_id
		   WHERE nt.tenant_id = n.tenant_id AND nt.node_id = n.id
		 ), '{}'), updated_at=now()
		 WHERE n.tenant_id=$1 AND n.id = ANY($2::uuid[])`,
		tenantID, nodeIDs)
	return err
}

func runTxBatch(ctx context.Context, tx pgx.Tx, batch *pgx.Batch, consume func(pgx.BatchResults, int) error) (struct{}, error) {
	br := tx.SendBatch(ctx, batch)
	if err := consume(br, batch.Len()); err != nil {
		_ = br.Close()
		return struct{}{}, err
	}
	return struct{}{}, br.Close()
}

func mapValues[T any](m map[string]T) []T {
	out := make([]T, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}
