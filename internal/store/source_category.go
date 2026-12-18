package store

import (
	"context"
	"fmt"
	"haomesh/internal/model"
	"strings"

	"github.com/jackc/pgx/v5"
)

const (
	SourceCategoryPaidSubscription = model.SourceCategoryPaidSubscription
	SourceCategoryPublicFree       = model.SourceCategoryPublicFree
	SourceCategoryWild             = model.SourceCategoryWild
	SourceCategoryTransparent      = model.SourceCategoryTransparent
	SourceCategoryUnclassified     = model.SourceCategoryUnclassified
)

// sourceCategoryPriority orders multi-source nodes from most to least
// restrictive: paid > unclassified > public_free > wild > transparent. The same
// slice feeds array_position() in the derivation SQL so ordering lives in one
// place. Transparent proxies rank lowest so a node another (high-anonymity)
// source also lists is never filed under the transparent category.
var sourceCategoryPriority = []string{
	SourceCategoryPaidSubscription,
	SourceCategoryUnclassified,
	SourceCategoryPublicFree,
	SourceCategoryWild,
	SourceCategoryTransparent,
}

// ValidSourceCategory reports whether value is one of the five categories.
func ValidSourceCategory(value string) bool { return model.ValidSourceCategory(value) }

func normalizeSourceCategory(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if !ValidSourceCategory(value) {
		return "", fmt.Errorf("category must be paid_subscription, public_free, wild, transparent or unclassified")
	}
	return value, nil
}

// withHashJoinPlanTx temporarily disables nested-loop joins for a single bulk
// set-based recompute inside an ingest/update transaction. Without this,
// fresh/un-analyzed tables (stale reltuples) cause PostgreSQL to pick an O(N^2)
// nested-loop sequential scan over uncommitted sightings rows.
func withHashJoinPlanTx(ctx context.Context, tx pgx.Tx, fn func() error) error {
	if _, err := tx.Exec(ctx, `SET LOCAL enable_nestloop = off`); err != nil {
		return err
	}
	defer func() { _, _ = tx.Exec(ctx, `RESET enable_nestloop`) }()
	return fn()
}

// recomputeSourceNodeCategoriesTx refreshes the derived category of every node
// that has ever been sighted by sourceID in one set-based pass, skipping nodes
// whose category did not change. Nodes whose sightings are all inactive fall
// back to unclassified.
func recomputeSourceNodeCategoriesTx(ctx context.Context, tx pgx.Tx, tenantID, sourceID string) error {
	return withHashJoinPlanTx(ctx, tx, func() error {
		_, err := tx.Exec(ctx,
			`WITH touched AS (
			   SELECT DISTINCT sg.node_id
			   FROM sightings sg
			   WHERE sg.tenant_id = $1 AND sg.source_id = $2
			 ),
			 best AS (
			   SELECT DISTINCT ON (sg.node_id)
			          sg.node_id,
			          sc.category
			   FROM touched t
			   JOIN sightings sg
			     ON sg.tenant_id = $1 AND sg.node_id = t.node_id AND sg.active
			   JOIN sources sc
			     ON sc.tenant_id = sg.tenant_id AND sc.id = sg.source_id
			   ORDER BY sg.node_id, array_position($3::text[], sc.category) ASC NULLS LAST
			 )
			 UPDATE nodes n
			 SET source_category = COALESCE(b.category, 'unclassified'),
			     updated_at = now()
			 FROM touched t
			 LEFT JOIN best b ON b.node_id = t.node_id
			 WHERE n.tenant_id = $1
			   AND n.id = t.node_id
			   AND n.source_category IS DISTINCT FROM COALESCE(b.category, 'unclassified')`,
			tenantID, sourceID, sourceCategoryPriority)
		if err != nil {
			return fmt.Errorf("recompute node source categories: %w", err)
		}
		return nil
	})
}

// recomputeSourceNodeAttributesTx refreshes the derived category, visibility,
// trust and list-name key of nodes reached by the source's sightings. Visibility
// follows the ingest merge rule (any active private source makes the node
// private); trust follows the least-trusted active source. Unlike the old
// ingest-only merge, values may move both up and down so the node keeps
// matching the sources that currently feed it. Nodes without active sightings
// keep their category/visibility/trust, but their sort_name is refreshed too,
// because the primary-sighting rule falls back to inactive rows.
func recomputeSourceNodeAttributesTx(ctx context.Context, tx pgx.Tx, tenantID, sourceID string) error {
	// T0..T4 sort lexicographically, so max() is the least-trusted class.
	if err := withHashJoinPlanTx(ctx, tx, func() error {
		_, err := tx.Exec(ctx,
			`WITH touched AS (
			   SELECT DISTINCT sg.node_id
			   FROM sightings sg
			   WHERE sg.tenant_id = $1 AND sg.source_id = $2 AND sg.active
			 ),
			 agg AS (
			   SELECT sg.node_id,
			          COALESCE(
			            (array_agg(sc.category ORDER BY array_position($3::text[], sc.category) ASC NULLS LAST))[1],
			            'unclassified'
			          ) AS next_category,
			          CASE WHEN bool_or(sc.visibility = 'private') THEN 'private' ELSE 'public' END AS next_visibility,
			          max(sc.trust_class) AS next_trust
			   FROM touched t
			   JOIN sightings sg
			     ON sg.tenant_id = $1 AND sg.node_id = t.node_id AND sg.active
			   JOIN sources sc
			     ON sc.tenant_id = sg.tenant_id AND sc.id = sg.source_id
			   GROUP BY sg.node_id
			 )
			 UPDATE nodes n
			 SET source_category = agg.next_category,
			     visibility = agg.next_visibility,
			     trust_class = COALESCE(agg.next_trust, n.trust_class),
			     updated_at = now()
			 FROM agg
			 WHERE n.tenant_id = $1
			   AND n.id = agg.node_id
			   AND (
			     n.source_category IS DISTINCT FROM agg.next_category
			     OR n.visibility IS DISTINCT FROM agg.next_visibility
			     OR n.trust_class IS DISTINCT FROM COALESCE(agg.next_trust, n.trust_class)
			   )`,
			tenantID, sourceID, sourceCategoryPriority)
		return err
	}); err != nil {
		return fmt.Errorf("recompute node attributes for source: %w", err)
	}

	if _, err := recomputeSourceSortNamesTx(ctx, tx, tenantID, sourceID); err != nil {
		return fmt.Errorf("recompute node sort names for source: %w", err)
	}
	return nil
}

// recomputeSourceSortNamesTx maintains nodes.sort_name in one set-based pass for
// every node ever sighted by sourceID, skipping rows whose key is unchanged.
func recomputeSourceSortNamesTx(ctx context.Context, tx pgx.Tx, tenantID, sourceID string) (int64, error) {
	var rowsAffected int64
	if err := withHashJoinPlanTx(ctx, tx, func() error {
		tag, err := tx.Exec(ctx,
			`WITH touched AS (
			   SELECT DISTINCT s.node_id
			   FROM sightings s
			   WHERE s.tenant_id = $1 AND s.source_id = $2
			 ),
			 primary_name AS (
			   SELECT DISTINCT ON (s.node_id)
			          s.node_id,
			          s.name_in_source
			   FROM touched t
			   JOIN sightings s
			     ON s.tenant_id = $1 AND s.node_id = t.node_id
			   JOIN sources so
			     ON so.tenant_id = s.tenant_id AND so.id = s.source_id
			   ORDER BY s.node_id,
			            s.active DESC,
			            (so.category = 'paid_subscription') DESC,
			            so.id ASC
			 )
			 UPDATE nodes n
			 SET sort_name = left(COALESCE(NULLIF(n.alias, ''), NULLIF(p.name_in_source, ''), NULLIF(n.display_name, ''), ''), 200)
			 FROM touched t
			 LEFT JOIN primary_name p ON p.node_id = t.node_id
			 WHERE n.tenant_id = $1
			   AND n.id = t.node_id
			   AND n.sort_name IS DISTINCT FROM left(COALESCE(NULLIF(n.alias, ''), NULLIF(p.name_in_source, ''), NULLIF(n.display_name, ''), ''), 200)`,
			tenantID, sourceID)
		if err != nil {
			return err
		}
		rowsAffected = tag.RowsAffected()
		return nil
	}); err != nil {
		return 0, err
	}
	return rowsAffected, nil
}
