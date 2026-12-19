package store

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"

	"haomesh/internal/model"
)

// maxProbeNodeIDs bounds the ids accepted by ProbeNodes so one call cannot
// build an unbounded ANY(array) parameter.
const maxProbeNodeIDs = 5000

// ProbeNode is the neutral node DTO (see internal/model).
type ProbeNode = model.ProbeNode

// ProbeNodes returns the tenant's nodes for the given ids in deterministic id
// order. Ids belonging to another tenant are silently omitted (never read);
// validation errors and an empty/oversized id list are rejected.
func (r *ProbeRepository) ProbeNodes(ctx context.Context, scope TenantScope, ids []string) ([]ProbeNode, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("probe nodes: at least one node id is required")
	}
	if len(ids) > maxProbeNodeIDs {
		return nil, fmt.Errorf("probe nodes: %d node ids exceed limit %d", len(ids), maxProbeNodeIDs)
	}

	validated := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		parsed, err := parseUUID("node id", id)
		if err != nil {
			return nil, err
		}
		if _, ok := seen[parsed]; ok {
			continue
		}
		seen[parsed] = struct{}{}
		validated = append(validated, parsed)
	}

	rows, err := r.store.pool.Query(ctx,
		`SELECT id::text, protocol, server, port,
		        transport::text, security::text, mux::text, extra::text,
		        display_name, visibility, trust_class, tier,
		        COALESCE(tag_keys, '{}'::text[]), COALESCE(metric_country, ''), COALESCE(dialer_proxy_node_id::text, ''), metric_latency_ms, metric_fraud_score, metric_unlock_granted, metric_unlock_total
		 FROM nodes
		 WHERE tenant_id = $1 AND id = ANY($2::uuid[])
		 ORDER BY id`,
		scope.TenantID, validated)
	if err != nil {
		return nil, fmt.Errorf("probe nodes: %w", err)
	}
	defer rows.Close()

	return scanProbeNodes(rows)
}

// scanProbeNodes reads the canonical ProbeNode column set shared by probe and
// share node queries.
func scanProbeNodes(rows pgx.Rows) ([]ProbeNode, error) {
	out := make([]ProbeNode, 0)
	for rows.Next() {
		var n ProbeNode
		if err := rows.Scan(&n.ID, &n.Protocol, &n.Server, &n.Port,
			&n.TransportJSON, &n.SecurityJSON, &n.MuxJSON, &n.ExtraJSON,
			&n.DisplayName, &n.Visibility, &n.TrustClass, &n.Tier,
			&n.TagKeys, &n.MetricCountry, &n.PrependNodeID, &n.MetricLatencyMs, &n.MetricFraudScore, &n.MetricUnlockGranted, &n.MetricUnlockTotal); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// UpdateNodeScore persists a computed quality score for one tenant-scoped
// node. Scores are clamped to [0, 100]; NaN is treated as 0. Tier is never
// changed here. ErrNotFound is returned when the node is not in the tenant.
func (r *ProbeRepository) UpdateNodeScore(ctx context.Context, scope TenantScope, nodeID string, score float64, at time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	nodeID, err := parseUUID("node id", nodeID)
	if err != nil {
		return err
	}
	if math.IsNaN(score) {
		score = 0
	}
	score = math.Max(0, math.Min(100, score))
	updatedAt := normalizeTime(at)

	tag, err := r.store.pool.Exec(ctx,
		`UPDATE nodes
		 SET score = $3::numeric, updated_at = $4
		 WHERE tenant_id = $1 AND id = $2`,
		scope.TenantID, nodeID, score, updatedAt)
	if err != nil {
		return fmt.Errorf("update node score: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
