package store

import (
	"context"
	"fmt"

	"haomesh/internal/model"
)

type NodeCountry = model.NodeCountry
type NodeName = model.NodeName

// SetNodeCountriesIfEmpty fills metric_country only where it is still empty,
// so a name-derived guess never overwrites a measured country.
func (r *SourceRepository) SetNodeCountriesIfEmpty(ctx context.Context, scope TenantScope, updates []model.NodeCountry) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	updated := 0
	for _, item := range updates {
		if item.NodeID == "" || item.Country == "" {
			continue
		}
		tag, err := r.store.pool.Exec(ctx,
			`UPDATE nodes SET metric_country=$3, updated_at=now()
			 WHERE tenant_id=$1 AND id=$2
			   AND (metric_country IS NULL OR TRIM(metric_country) = '')`,
			scope.TenantID, item.NodeID, item.Country)
		if err != nil {
			return updated, fmt.Errorf("set inferred country: %w", err)
		}
		updated += int(tag.RowsAffected())
	}
	return updated, nil
}

// ListNodesMissingCountry returns nodes reached by the source whose measured
// country is still empty, with the latest active sighting name as fallback.
func (r *SourceRepository) ListNodesMissingCountry(ctx context.Context, scope TenantScope, sourceID string, limit int) ([]model.NodeName, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 20000 {
		limit = 5000
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT n.id::text, COALESCE(NULLIF(ls.name_in_source, ''), n.display_name)
		 FROM nodes n
		 JOIN LATERAL (
		   SELECT name_in_source FROM sightings s
		   WHERE s.tenant_id=n.tenant_id AND s.node_id=n.id
		     AND s.source_id=$2 AND s.active
		   ORDER BY s.last_seen_at DESC LIMIT 1
		 ) ls ON true
		 WHERE n.tenant_id=$1 AND n.archived_at IS NULL
		   AND (n.metric_country IS NULL OR TRIM(n.metric_country) = '')
		 ORDER BY n.id
		 LIMIT $3`,
		scope.TenantID, sourceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.NodeName, 0)
	for rows.Next() {
		var item model.NodeName
		if err := rows.Scan(&item.NodeID, &item.Name); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
