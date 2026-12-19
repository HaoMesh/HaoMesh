package api

import (
	"context"
	"net/http"
	"testing"
)

func TestBulkNodeSourceHTTPIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()
	nodeID := f.insertNode(t, testNodeInput{Server: "bulk-source.example.com", DisplayName: "Bulk Source"})

	ctx := context.Background()
	sourceA := newBulkTestSource(t, f, ctx, "source-a")
	sourceB := newBulkTestSource(t, f, ctx, "source-b")
	if _, err := f.st.Pool().Exec(ctx,
		`INSERT INTO sightings (tenant_id, source_id, node_id, name_in_source, trust_class, visibility, active)
		 VALUES ($1,$2,$3,'n','T2','private',true), ($1,$4,$3,'n','T2','private',true)`,
		f.tenantID, sourceA, nodeID, sourceB); err != nil {
		t.Fatal(err)
	}

	body := `{"nodeIds":["` + nodeID + `"],"sourceId":"` + sourceB + `"}`
	rec := f.do(t, http.MethodPost, "/api/v1/nodes/bulk", f.tenantID, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk source status = %d body=%s", rec.Code, rec.Body.String())
	}
	var activeA, activeB bool
	if err := f.st.Pool().QueryRow(ctx,
		`SELECT (SELECT active FROM sightings WHERE tenant_id=$1 AND source_id=$2 AND node_id=$3),
		        (SELECT active FROM sightings WHERE tenant_id=$1 AND source_id=$4 AND node_id=$3)`,
		f.tenantID, sourceA, nodeID, sourceB).Scan(&activeA, &activeB); err != nil {
		t.Fatal(err)
	}
	if activeA || !activeB {
		t.Fatalf("after move activeA=%v activeB=%v, want false/true", activeA, activeB)
	}

	unknown := `{"nodeIds":["` + nodeID + `"],"sourceId":"11111111-1111-1111-1111-111111111111"}`
	if rec := f.do(t, http.MethodPost, "/api/v1/nodes/bulk", f.tenantID, unknown); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown source status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func newBulkTestSource(t *testing.T, f *nodesAPIFixture, ctx context.Context, name string) string {
	t.Helper()
	var id string
	if err := f.st.Pool().QueryRow(ctx,
		`INSERT INTO sources (id, tenant_id, name, kind, category, visibility, trust_class, refresh_interval_sec, schedule_enabled)
		 VALUES (gen_random_uuid(),$1,$2,'manual','unclassified','private','T2',3600,false) RETURNING id::text`,
		f.tenantID, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
