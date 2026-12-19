package api

import (
	"context"
	"net/http"
	"testing"
)

func TestViewerRoleCannotMutateIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()

	rec := f.do(t, http.MethodPost, "/api/v1/node-groups", f.tenantID, `{"name":"role-test"}`)
	if rec.Code == http.StatusForbidden {
		t.Fatalf("owner was forbidden: %s", rec.Body.String())
	}
	if _, err := f.st.Pool().Exec(context.Background(), `UPDATE tenant_members SET role='viewer' WHERE tenant_id=$1`, f.tenantID); err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodPost, "/api/v1/node-groups", f.tenantID, `{"name":"viewer-denied"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer write status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec := f.do(t, http.MethodGet, "/api/v1/node-groups", f.tenantID, ""); rec.Code != http.StatusOK {
		t.Fatalf("viewer read status = %d", rec.Code)
	}
	if _, err := f.st.Pool().Exec(context.Background(), `UPDATE tenant_members SET role='member' WHERE tenant_id=$1`, f.tenantID); err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodPost, "/api/v1/node-groups", f.tenantID, `{"name":"member-denied"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("member write status = %d body=%s", rec.Code, rec.Body.String())
	}
}
