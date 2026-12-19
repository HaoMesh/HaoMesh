package api

import (
	"context"
	"net/http"
	"testing"
)

func TestBulkNodeTagsHTTPIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()
	id1 := f.insertNode(t, testNodeInput{Server: "bulk-tag-1.example.com", DisplayName: "Bulk Tag 1"})
	id2 := f.insertNode(t, testNodeInput{Server: "bulk-tag-2.example.com", DisplayName: "Bulk Tag 2"})

	body := `{"nodeIds":["` + id1 + `","` + id2 + `"],"tagsAdd":["use:bulk"],"tagsRemove":[]}`
	rec := f.do(t, http.MethodPost, "/api/v1/nodes/bulk", f.tenantID, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk add tags status = %d body=%s", rec.Code, rec.Body.String())
	}
	var count int
	if err := f.st.Pool().QueryRow(context.Background(),
		`SELECT count(*) FROM node_tags nt JOIN tags t ON t.id=nt.tag_id AND t.tenant_id=nt.tenant_id
		 WHERE nt.tenant_id=$1 AND t.namespace='use' AND t.value='bulk' AND nt.origin='manual' AND nt.node_id = ANY($2::uuid[])`,
		f.tenantID, []string{id1, id2}).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("manual bulk tags = %d, want 2", count)
	}

	body = `{"nodeIds":["` + id1 + `","` + id2 + `"],"tagsRemove":["use:bulk"]}`
	rec = f.do(t, http.MethodPost, "/api/v1/nodes/bulk", f.tenantID, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk remove tags status = %d body=%s", rec.Code, rec.Body.String())
	}
	if err := f.st.Pool().QueryRow(context.Background(),
		`SELECT count(*) FROM node_tags nt JOIN tags t ON t.id=nt.tag_id AND t.tenant_id=nt.tenant_id
		 WHERE nt.tenant_id=$1 AND t.namespace='use' AND t.value='bulk' AND nt.node_id = ANY($2::uuid[])`,
		f.tenantID, []string{id1, id2}).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("bulk tags after remove = %d, want 0", count)
	}

	reserved := `{"nodeIds":["` + id1 + `"],"tagsAdd":["country:test"]}`
	rec = f.do(t, http.MethodPost, "/api/v1/nodes/bulk", f.tenantID, reserved)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("reserved bulk tag status = %d body=%s", rec.Code, rec.Body.String())
	}
}
