package store

import (
	"context"
	"fmt"
)

// RelayCandidateIDs returns enabled nodes wearing role:relay that sit in a
// Hong Kong / Singapore / US region (metric_country or a region:* tag).
// These are the vantage proxies used to recheck a node that direct
// connectivity could not reach.
func (r *InspectionRepository) RelayCandidateIDs(ctx context.Context, scope TenantScope, limit int) ([]string, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 3
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT n.id::text
		   FROM nodes n
		  WHERE n.tenant_id=$1 AND n.enabled
		    AND n.validity_state = 'valid'
		    AND 'role:relay' = ANY(n.tag_keys)
		    AND (UPPER(COALESCE(n.metric_country,'')) IN ('HK','SG','US')
		         OR n.tag_keys && ARRAY['region:hk','region:sg','region:us']::text[])
		  ORDER BY n.score DESC, n.id ASC
		  LIMIT $2`, scope.TenantID, limit)
	if err != nil {
		return nil, fmt.Errorf("relay candidates: %w", err)
	}
	defer rows.Close()
	out := make([]string, 0, limit)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan relay candidate: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("relay candidates: %w", err)
	}
	return out, nil
}

// RelayFallbackIDs returns enabled non-transparent nodes in HK/SG/US that can
// serve as a relay when no explicit role:relay tag exists. They are only
// dialled as a vantage, never promoted or tagged by themselves.
func (r *InspectionRepository) RelayFallbackIDs(ctx context.Context, scope TenantScope, limit int) ([]string, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 3
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT n.id::text
		   FROM nodes n
		  WHERE n.tenant_id=$1 AND n.enabled
		    AND n.validity_state = 'valid'
		    AND n.source_category <> 'transparent'
		    AND UPPER(COALESCE(n.metric_country,'')) IN ('HK','SG','US')
		    AND n.trust_class <> 'T4'
		  ORDER BY CASE n.trust_class WHEN 'T1' THEN 1 WHEN 'T2' THEN 2 WHEN 'T3' THEN 3 ELSE 9 END,
		           n.score DESC, n.id ASC
		  LIMIT $2`, scope.TenantID, limit)
	if err != nil {
		return nil, fmt.Errorf("relay fallback candidates: %w", err)
	}
	defer rows.Close()
	out := make([]string, 0, limit)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan relay fallback candidate: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("relay fallback candidates: %w", err)
	}
	return out, nil
}
