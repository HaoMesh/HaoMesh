package store

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"haomesh/internal/model"
)

func TestTagUsageAndCountsIntegration(t *testing.T) {
	s := openTestStore(t)
	scope, cleanup := newPoolTestTenant(t, s, "Tag Usage")
	defer cleanup()
	ctx := context.Background()

	insert := func(server, displayName, country string, archived bool) string {
		t.Helper()
		id := uuid.NewString()
		if _, err := s.pool.Exec(ctx,
			`INSERT INTO nodes (id, tenant_id, identity_hash, protocol, server, port, display_name, metric_country, archived_at)
			 VALUES ($1,$2,$3,'vless',$4,443,$5,$6,$7)`,
			id, scope.TenantID, "usage-"+id, server, displayName, country, archivedAt(archived)); err != nil {
			t.Fatalf("insert node: %v", err)
		}
		return id
	}
	jp1 := insert("jp1.example.com", "Netflix JP 01", "JP", false)
	jp2 := insert("jp2.example.com", "IPLC JP 02", "jp", false)
	us1 := insert("us1.example.com", "Netflix US 01", "US", false)
	insert("jp3.example.com", "Archived JP", "JP", true)

	tags := NewTagRepository(s)
	if err := tags.ApplyManualTagsBulk(ctx, scope, []string{jp1, jp2},
		[]model.TagKey{{Namespace: "cap", Value: "netflix"}}, nil); err != nil {
		t.Fatalf("apply manual tags: %v", err)
	}
	_ = us1

	usage, err := tags.ListUsage(ctx, scope)
	if err != nil {
		t.Fatalf("list usage: %v", err)
	}
	found := map[string]int{}
	for _, item := range usage {
		found[item.Namespace+":"+item.Value] = item.NodeCount
	}
	if found["cap:netflix"] != 2 {
		t.Fatalf("cap:netflix count = %d, want 2; usage=%+v", found["cap:netflix"], usage)
	}

	countries, err := tags.CountryCounts(ctx, scope)
	if err != nil {
		t.Fatalf("country counts: %v", err)
	}
	if countries["JP"] != 2 || countries["US"] != 1 {
		t.Fatalf("country counts = %+v, want JP=2 US=1 (archived excluded)", countries)
	}

	rules := NewTagRuleRepository(s)
	netflix, err := rules.CountMatchingNodes(ctx, scope, "netflix")
	if err != nil {
		t.Fatalf("count netflix: %v", err)
	}
	if netflix != 2 {
		t.Fatalf("netflix matches = %d, want 2", netflix)
	}
	jp, err := rules.CountMatchingNodes(ctx, scope, "country:JP")
	if err != nil {
		t.Fatalf("count country: %v", err)
	}
	if jp != 2 {
		t.Fatalf("country:JP matches = %d, want 2", jp)
	}
}

// archivedAt returns nil for false so INSERTs leave the column NULL.
func archivedAt(set bool) any {
	if !set {
		return nil
	}
	return time.Now().UTC()
}
