package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Validity states maintained on the nodes row from the connectivity report.
// They are independent of tier/score (which stay probe-owned).
const (
	ValidityUnknown     = "unknown"
	ValidityValid       = "valid"
	ValidityBlocked     = "blocked"
	ValidityUnreachable = "unreachable"
)

// connectivityVerdict extracts the connectivity outcome from one inspection's
// results map. ok=false means the report has no connectivity check.
func connectivityVerdict(results map[string]json.RawMessage) (string, bool) {
	raw, ok := results["connectivity"]
	if !ok || len(raw) == 0 {
		return "", false
	}
	var payload struct {
		Status string `json:"status"`
		Data   struct {
			Reachable *int  `json:"reachable"`
			Usable    *bool `json:"usable"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", false
	}
	switch payload.Status {
	case "ok":
		return ValidityValid, true
	case "blocked":
		return ValidityBlocked, true
	case "unknown":
		if payload.Data.Reachable != nil && *payload.Data.Reachable == 0 {
			return ValidityUnreachable, true
		}
		// Partially reachable (some targets ok) is uncertain, not a verdict.
		return ValidityUnknown, true
	default:
		return "", false
	}
}

// applyInspectionValidityTx records the connectivity verdict on the node and
// drives the exponential backoff: one unreachable result bumps the fail count
// (5 min × 2^(n-1), capped 24h) so rolling sweeps stop spending waves on dead
// nodes; a valid result clears the count and the backoff.
func applyInspectionValidityTx(ctx context.Context, tx pgx.Tx, tenantID, nodeID string, results map[string]json.RawMessage) error {
	verdict, ok := connectivityVerdict(results)
	if !ok {
		return nil
	}
	if verdict == ValidityUnknown {
		// Partial/uncertain results neither confirm nor condemn the node.
		return nil
	}
	if _, err := tx.Exec(ctx,
		`UPDATE nodes SET
		   validity_state = $3,
		   validity_checked_at = now(),
		   validity_fail_count = CASE
		     WHEN $3 = 'valid' THEN 0
		     WHEN $3 = 'unreachable' THEN validity_fail_count + 1
		     ELSE validity_fail_count
		   END,
		   validity_backoff_until = CASE
		     WHEN $3 = 'valid' THEN NULL
		     WHEN $3 = 'unreachable' THEN now() + make_interval(secs =>
		       LEAST(86400, 300 * POWER(2, LEAST(validity_fail_count, 7))))
		     ELSE validity_backoff_until
		   END
		 WHERE tenant_id=$1 AND id=$2`,
		tenantID, nodeID, verdict); err != nil {
		return fmt.Errorf("apply inspection validity: %w", err)
	}
	return nil
}

// applyRelayLandingTagsTx records that a node only became usable through a
// relay recheck: tag role:landing plus flag:cn_blocked (auto origin) so chains
// can pick it as a landing exit.
func applyRelayLandingTagsTx(ctx context.Context, tx pgx.Tx, tenantID, nodeID string, results map[string]json.RawMessage) error {
	raw, ok := results["connectivity"]
	if !ok || len(raw) == 0 {
		return nil
	}
	var payload struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	if payload.Data == nil {
		return nil
	}
	if _, via := payload.Data["viaRelay"].(string); !via {
		return nil
	}
	ids, err := ensureTagsTx(ctx, tx, tenantID, []TagKey{
		{Namespace: "role", Value: "landing"},
		{Namespace: "flag", Value: "cn_blocked"},
	}, false)
	if err != nil {
		return err
	}
	for _, tag := range []string{"role:landing", "flag:cn_blocked"} {
		tagID, ok := ids[tag]
		if !ok {
			continue
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO node_tags (tenant_id, node_id, tag_id, origin)
			 VALUES ($1,$2,$3,'auto')
			 ON CONFLICT (tenant_id, node_id, tag_id) DO NOTHING`,
			tenantID, nodeID, tagID); err != nil {
			return fmt.Errorf("insert relay landing tag: %w", err)
		}
	}
	return nil
}
