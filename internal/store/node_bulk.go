package store

import (
	"context"
	"fmt"
	"strings"
)

// BulkNodeMutateInput is the multi-field bulk operation used by the node
// ledger. Exactly one action group is applied to every id atomically.
type BulkNodeMutateInput struct {
	NodeIDs           []string
	Delete            bool
	GroupID           string
	Visibility        *string
	TrustClass        *string
	Country           *string
	DialerProxyNodeID *string
	// SourceID moves the selected nodes to one source: their sightings for that
	// source are (re)activated and every other source's sightings for the same
	// nodes are deactivated, so the ledger shows the new attribution.
	SourceID string
}

const maxBulkNodeMutation = 1000

func (r *NodeRepository) BulkMutate(ctx context.Context, scope TenantScope, in BulkNodeMutateInput) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	if len(in.NodeIDs) == 0 || len(in.NodeIDs) > maxBulkNodeMutation {
		return 0, fmt.Errorf("node ids must contain between 1 and %d entries", maxBulkNodeMutation)
	}
	ids := make([]string, 0, len(in.NodeIDs))
	seen := make(map[string]bool, len(in.NodeIDs))
	for _, raw := range in.NodeIDs {
		id, err := parseUUID("node id", raw)
		if err != nil {
			return 0, err
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var existing int
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM nodes WHERE tenant_id=$1 AND id = ANY($2::uuid[])`,
		scope.TenantID, ids).Scan(&existing); err != nil {
		return 0, err
	}
	if existing != len(ids) {
		return 0, ErrNotFound
	}

	if in.Delete {
		if _, err := tx.Exec(ctx,
			`INSERT INTO node_deletion_audit (tenant_id, node_id, reason, snapshot)
			 SELECT $1, n.id, 'manual_bulk_delete', to_jsonb(n)
			 FROM nodes n WHERE n.tenant_id=$1 AND n.id = ANY($2::uuid[])`,
			scope.TenantID, ids); err != nil {
			return 0, fmt.Errorf("audit bulk delete: %w", err)
		}
		tag, err := tx.Exec(ctx, `DELETE FROM nodes WHERE tenant_id=$1 AND id = ANY($2::uuid[])`, scope.TenantID, ids)
		if err != nil {
			return 0, fmt.Errorf("bulk delete nodes: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return 0, err
		}
		return int(tag.RowsAffected()), nil
	}

	visibility := ""
	if in.Visibility != nil {
		visibility = strings.TrimSpace(*in.Visibility)
		if visibility != "private" && visibility != "public" {
			return 0, fmt.Errorf("visibility must be private or public")
		}
	}
	trustClass := ""
	if in.TrustClass != nil {
		trustClass = strings.ToUpper(strings.TrimSpace(*in.TrustClass))
		switch trustClass {
		case "T0", "T1", "T2", "T3", "T4":
		default:
			return 0, fmt.Errorf("trust class must be T0-T4")
		}
	}
	var dialerProxy any
	if in.DialerProxyNodeID != nil {
		value := strings.TrimSpace(*in.DialerProxyNodeID)
		if value != "" {
			prependID, err := parseUUID("dialer proxy node id", value)
			if err != nil {
				return 0, err
			}
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM nodes WHERE tenant_id=$1 AND id=$2)`, scope.TenantID, prependID).Scan(&exists); err != nil {
				return 0, err
			}
			if !exists {
				return 0, ErrNotFound
			}
			dialerProxy = prependID
		}
	}
	groupID := ""
	if strings.TrimSpace(in.GroupID) != "" {
		groupID, err = parseUUID("node group id", in.GroupID)
		if err != nil {
			return 0, ErrNotFound
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM node_groups WHERE tenant_id=$1 AND id=$2)`, scope.TenantID, groupID).Scan(&exists); err != nil {
			return 0, err
		}
		if !exists {
			return 0, ErrNotFound
		}
	}

	var country any
	if in.Country != nil {
		country = strings.TrimSpace(*in.Country)
	}
	sourceID := ""
	if strings.TrimSpace(in.SourceID) != "" {
		sourceID, err = parseUUID("source id", in.SourceID)
		if err != nil {
			return 0, ErrNotFound
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sources WHERE tenant_id=$1 AND id=$2)`, scope.TenantID, sourceID).Scan(&exists); err != nil {
			return 0, err
		}
		if !exists {
			return 0, ErrNotFound
		}
	}
	tag, err := tx.Exec(ctx,
		`UPDATE nodes SET
		   visibility = CASE WHEN $3::text <> '' THEN $3 ELSE visibility END,
		   trust_class = CASE WHEN $4::text <> '' THEN $4 ELSE trust_class END,
		   metric_country = CASE WHEN $5::boolean THEN NULLIF($6::text,'') ELSE metric_country END,
		   dialer_proxy_node_id = CASE WHEN $7::boolean THEN $8::uuid ELSE dialer_proxy_node_id END,
		   updated_at = now()
		 WHERE tenant_id=$1 AND id = ANY($2::uuid[])`,
		scope.TenantID, ids, visibility, trustClass, in.Country != nil, country, in.DialerProxyNodeID != nil, dialerProxy)
	if err != nil {
		return 0, fmt.Errorf("bulk update nodes: %w", err)
	}
	if sourceID != "" {
		if _, err := tx.Exec(ctx,
			`UPDATE sightings SET active=false
			 WHERE tenant_id=$1 AND node_id = ANY($2::uuid[]) AND source_id <> $3`,
			scope.TenantID, ids, sourceID); err != nil {
			return 0, fmt.Errorf("bulk move sightings: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO sightings (tenant_id, source_id, node_id, name_in_source, trust_class, visibility, active, last_seen_at)
			 SELECT $1, $3, n.id, n.display_name, n.trust_class, n.visibility, true, now()
			 FROM nodes n WHERE n.tenant_id=$1 AND n.id = ANY($2::uuid[])
			 ON CONFLICT (tenant_id, source_id, node_id) DO UPDATE
			 SET active=true, last_seen_at=now()`,
			scope.TenantID, ids, sourceID); err != nil {
			return 0, fmt.Errorf("bulk assign source: %w", err)
		}
	}
	if groupID != "" {
		if _, err := tx.Exec(ctx,
			`INSERT INTO node_group_members (tenant_id, group_id, node_id)
			 SELECT $1, $2, n.id FROM nodes n WHERE n.tenant_id=$1 AND n.id = ANY($3::uuid[])
			 ON CONFLICT (group_id, node_id) DO NOTHING`,
			scope.TenantID, groupID, ids); err != nil {
			return 0, fmt.Errorf("bulk group nodes: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	if tag.RowsAffected() != int64(len(ids)) {
		return 0, ErrNotFound
	}
	return int(tag.RowsAffected()), nil
}
