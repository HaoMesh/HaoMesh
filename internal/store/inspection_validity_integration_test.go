package store

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func readNodeValidity(t *testing.T, s *Store, nodeID string) (state string, failCount int, backoff *time.Time) {
	t.Helper()
	err := s.pool.QueryRow(context.Background(),
		`SELECT validity_state, validity_fail_count, validity_backoff_until FROM nodes WHERE id=$1`, nodeID).
		Scan(&state, &failCount, &backoff)
	if err != nil {
		t.Fatalf("read node validity: %v", err)
	}
	return state, failCount, backoff
}

func completeConnectivityRun(t *testing.T, repo *InspectionRepository, scope TenantScope, nodeID, payload string) {
	t.Helper()
	ctx := context.Background()
	insp, err := repo.Create(ctx, scope, nodeID, []string{"connectivity"}, time.Minute)
	if err != nil {
		t.Fatalf("create inspection: %v", err)
	}
	if _, err := repo.MarkRunning(ctx, scope, insp.ID, insp.RunID); err != nil {
		t.Fatalf("mark running: %v", err)
	}
	results := map[string]json.RawMessage{"connectivity": json.RawMessage(payload)}
	if _, err := repo.Complete(ctx, scope, insp.ID, insp.RunID, InspectionStatusCompleted, results); err != nil {
		t.Fatalf("complete inspection: %v", err)
	}
}

func TestInspectionValidityBackoffIntegration(t *testing.T) {
	s := openTestStore(t)
	scope, cleanup := newDetectionTestTenant(t, s, "Inspection Validity")
	defer cleanup()
	nodeID := insertInspectionTestNode(t, s, scope)
	repo := NewInspectionRepository(s)

	// Unknown (0 reachable) → unreachable, fail count 1, backoff ~5 minutes.
	completeConnectivityRun(t, repo, scope, nodeID, `{"status":"unknown","data":{"reachable":0,"total":3,"usable":false},"evidence":"unknown: 0/3 reachable"}`)
	state, count, backoff := readNodeValidity(t, s, nodeID)
	if state != ValidityUnreachable || count != 1 || backoff == nil {
		t.Fatalf("after first unreachable: state=%s count=%d backoff=%v", state, count, backoff)
	}
	firstBackoff := time.Until(*backoff)
	if firstBackoff <= 0 || firstBackoff > 6*time.Minute {
		t.Fatalf("first backoff out of range: %v", firstBackoff)
	}

	// A second unreachable doubles the backoff (≈10 min) and bumps the count.
	completeConnectivityRun(t, repo, scope, nodeID, `{"status":"unknown","data":{"reachable":0,"total":3,"usable":false},"evidence":"unknown: 0/3 reachable"}`)
	state, count, backoff = readNodeValidity(t, s, nodeID)
	if state != ValidityUnreachable || count != 2 || backoff == nil {
		t.Fatalf("after second unreachable: state=%s count=%d", state, count)
	}
	if d := time.Until(*backoff); d < 8*time.Minute {
		t.Fatalf("second backoff = %v, want about 10m", d)
	}

	// Valid clears the fail counter and the backoff.
	completeConnectivityRun(t, repo, scope, nodeID, `{"status":"ok","data":{"reachable":3,"total":3,"usable":true},"evidence":"ok: 3/3 reachable"}`)
	state, count, backoff = readNodeValidity(t, s, nodeID)
	if state != ValidityValid || count != 0 || backoff != nil {
		t.Fatalf("after valid: state=%s count=%d backoff=%v", state, count, backoff)
	}

	// Blocked does not accuse the node.
	completeConnectivityRun(t, repo, scope, nodeID, `{"status":"blocked","data":{"reachable":1,"total":3,"usable":false},"evidence":"blocked: false_positive_latency"}`)
	state, _, _ = readNodeValidity(t, s, nodeID)
	if state != ValidityBlocked {
		t.Fatalf("after blocked: state=%s", state)
	}
}

func TestApplyRelayLandingTagsIntegration(t *testing.T) {
	s := openTestStore(t)
	scope, cleanup := newDetectionTestTenant(t, s, "Inspection Relay Tags")
	defer cleanup()
	nodeID := insertInspectionTestNode(t, s, scope)
	repo := NewInspectionRepository(s)

	completeConnectivityRun(t, repo, scope, nodeID,
		`{"status":"ok","data":{"reachable":3,"total":3,"usable":true,"viaRelay":"00000000-0000-0000-0000-0000000000b1"},"evidence":"via relay x: ok: 3/3 reachable"}`)

	var n int
	if err := s.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM node_tags nt JOIN tags t ON t.tenant_id=nt.tenant_id AND t.id=nt.tag_id
		 WHERE nt.node_id=$1 AND t.namespace='role' AND t.value='landing' AND nt.origin='auto'`, nodeID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("role:landing auto tag = %d, err=%v", n, err)
	}
	if err := s.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM node_tags nt JOIN tags t ON t.tenant_id=nt.tenant_id AND t.id=nt.tag_id
		 WHERE nt.node_id=$1 AND t.namespace='flag' AND t.value='cn_blocked'`, nodeID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("flag:cn_blocked tag = %d, err=%v", n, err)
	}
}
