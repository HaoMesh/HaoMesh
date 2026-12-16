package store

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestInspectionCompleteProjectsProfileAndAutoTags(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	scope, cleanup := newDetectionTestTenant(t, s, "Inspection Tags")
	defer cleanup()

	nodeID := insertInspectionTestNode(t, s, scope)
	repo := NewInspectionRepository(s)

	run := func(results map[string]json.RawMessage) {
		t.Helper()
		inspection, err := repo.Create(ctx, scope, nodeID, []string{"ip_properties", "ai_unlock"}, time.Minute)
		if err != nil {
			t.Fatalf("create inspection: %v", err)
		}
		if running, err := repo.MarkRunning(ctx, scope, inspection.ID, inspection.RunID); err != nil || !running {
			t.Fatalf("mark running = %t, err = %v", running, err)
		}
		if _, err := repo.Complete(ctx, scope, inspection.ID, inspection.RunID, InspectionStatusCompleted, results); err != nil {
			t.Fatalf("complete inspection: %v", err)
		}
	}

	run(map[string]json.RawMessage{
		"ip_properties": json.RawMessage(`{"status":"ok","data":{"ip":"203.0.113.9","type":"residential","fraudScore":12}}`),
		"ai_unlock":     json.RawMessage(`{"status":"ok","data":{"granted":2,"total":3,"perProvider":{"OpenAI":{"status":"ok"},"Claude":{"status":"ok"},"Gemini":{"status":"blocked"}}}}`),
	})

	var fraud *int
	if err := s.pool.QueryRow(ctx,
		`SELECT metric_fraud_score FROM nodes WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, nodeID).Scan(&fraud); err != nil {
		t.Fatalf("read fraud score: %v", err)
	}
	if fraud == nil || *fraud != 12 {
		t.Fatalf("metric_fraud_score = %v, want 12", fraud)
	}

	origins := func() map[string]string {
		t.Helper()
		rows, err := s.pool.Query(ctx,
			`SELECT t.namespace||':'||t.value, nt.origin
			 FROM node_tags nt JOIN tags t ON t.tenant_id=nt.tenant_id AND t.id=nt.tag_id
			 WHERE nt.tenant_id=$1 AND nt.node_id=$2`,
			scope.TenantID, nodeID)
		if err != nil {
			t.Fatalf("list tags: %v", err)
		}
		defer rows.Close()
		out := map[string]string{}
		for rows.Next() {
			var key, origin string
			if err := rows.Scan(&key, &origin); err != nil {
				t.Fatalf("scan tag: %v", err)
			}
			out[key] = origin
		}
		return out
	}

	tags := origins()
	if tags["cap:openai"] != "auto" || tags["cap:claude"] != "auto" {
		t.Fatalf("auto unlock tags = %+v, want cap:openai and cap:claude with origin auto", tags)
	}
	if _, ok := tags["cap:gemini"]; ok {
		t.Fatalf("blocked provider must not be tagged: %+v", tags)
	}
	if tags["iptype:residential"] != "system" {
		t.Fatalf("iptype tag = %+v, want iptype:residential origin system", tags)
	}

	// A later run replaces the auto cap tags: Gemini unlocked, OpenAI gone.
	run(map[string]json.RawMessage{
		"ip_properties": json.RawMessage(`{"status":"ok","data":{"ip":"203.0.113.9","type":"datacenter"}}`),
		"ai_unlock":     json.RawMessage(`{"status":"ok","data":{"granted":1,"total":3,"perProvider":{"Gemini":{"status":"ok"},"OpenAI":{"status":"blocked"},"Claude":{"status":"blocked"}}}}`),
	})

	tags = origins()
	if tags["cap:gemini"] != "auto" {
		t.Fatalf("second run tags = %+v, want cap:gemini", tags)
	}
	if _, ok := tags["cap:openai"]; ok {
		t.Fatalf("stale auto cap tag survived: %+v", tags)
	}
	if tags["iptype:residential"] != "system" {
		t.Fatalf("probe-owned iptype must not be replaced: %+v", tags)
	}
}
