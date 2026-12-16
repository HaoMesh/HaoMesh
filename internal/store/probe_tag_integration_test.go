package store

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestProbeTagsIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	tenantID := uuid.NewString()
	tenants := NewTenantRepository(s)
	if err := tenants.EnsureDefault(ctx, Tenant{ID: tenantID, Name: "Probe Tag Test", Slug: "probe-tag-" + tenantID[:8]}); err != nil {
		t.Fatal(err)
	}
	scope := TenantScope{TenantID: tenantID}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	source, err := NewSourceRepository(s).Create(ctx, scope, Source{
		Name: "tag-source", Kind: "manual", Visibility: "private", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	nodeID := uuid.NewString()
	insertProbeNode(t, ctx, s, tenantID, nodeID, "vless", true)

	repo := NewProbeRepository(s)
	now := time.Now().UTC()
	asn := 64500
	throughput := int64(30_000_000)
	if err := repo.RecordProbeResult(ctx, scope, ProbeResult{
		NodeID: nodeID, Level: 2, OK: true, Country: "US", ASN: &asn,
		IPType: "datacenter", ExitIP: "203.0.113.10", ProbedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.RecordProbeResult(ctx, scope, ProbeResult{
		NodeID: nodeID, Level: 3, OK: true, ThroughputBPS: &throughput, ProbedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	tags := NewTagRepository(s)
	if err := tags.ApplySystemTagsForNodes(ctx, scope, source.ID, []string{nodeID}); err != nil {
		t.Fatal(err)
	}
	if err := tags.ApplyProbeTagsForNodes(ctx, scope, []string{nodeID}); err != nil {
		t.Fatal(err)
	}
	var keys []string
	if err := s.pool.QueryRow(ctx,
		`SELECT tag_keys FROM nodes WHERE tenant_id=$1 AND id=$2`, tenantID, nodeID).Scan(&keys); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"proto:vless": true, "vis:private": true, "trust:T4": true,
		"src:" + source.ID: true, "country:us": true, "asn:64500": true,
		"iptype:datacenter": true, "speed:fast": true,
	}
	for _, key := range keys {
		delete(want, key)
	}
	if len(want) != 0 {
		t.Fatalf("missing probe tags: %v (got %v)", want, keys)
	}
}
