package store

import "context"

// OperationalCounts is a cross-tenant, operator-level snapshot exposed on the
// Prometheus endpoint. It intentionally contains no tenant identifiers.
type OperationalCounts struct {
	Nodes            int64
	EnabledNodes     int64
	Sources          int64
	EnabledSources   int64
	Pools            int64
	EnabledPools     int64
	Shares           int64
	ActiveShares     int64
	DetectionPlans   int64
	DetectionResults int64
	ProbeResults24h  int64
}

func (s *Store) OperationalCounts(ctx context.Context) (OperationalCounts, error) {
	var out OperationalCounts
	err := s.pool.QueryRow(ctx, `SELECT
	  (SELECT count(*) FROM nodes),
	  (SELECT count(*) FROM nodes WHERE enabled AND archived_at IS NULL),
	  (SELECT count(*) FROM sources),
	  (SELECT count(*) FROM sources WHERE enabled),
	  (SELECT count(*) FROM pools),
	  (SELECT count(*) FROM pools WHERE enabled),
	  (SELECT count(*) FROM shares),
	  (SELECT count(*) FROM shares WHERE revoked_at IS NULL AND (expires_at IS NULL OR expires_at > now())),
	  (SELECT count(*) FROM detection_plans),
	  (SELECT count(*) FROM detection_results),
	  (SELECT count(*) FROM probe_results WHERE probed_at > now() - interval '24 hours')`).
		Scan(&out.Nodes, &out.EnabledNodes, &out.Sources, &out.EnabledSources,
			&out.Pools, &out.EnabledPools, &out.Shares, &out.ActiveShares,
			&out.DetectionPlans, &out.DetectionResults, &out.ProbeResults24h)
	return out, err
}
