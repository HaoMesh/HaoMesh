package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestMembersHTTPIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()

	rec := f.do(t, http.MethodGet, "/api/v1/members", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list members status = %d body=%s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Members []memberResponse `json:"members"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode members: %v", err)
	}
	if len(listed.Members) != 1 || listed.Members[0].Role != "owner" {
		t.Fatalf("initial members = %+v", listed.Members)
	}

	email := "member-" + f.tenantID[:8] + "@example.test"
	body := `{"email":"` + email + `","displayName":"Member Test","role":"member"}`
	rec = f.do(t, http.MethodPost, "/api/v1/members", f.tenantID, body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create member status = %d body=%s", rec.Code, rec.Body.String())
	}
	var created struct {
		Member            memberResponse `json:"member"`
		TemporaryPassword string         `json:"temporaryPassword"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	if created.Member.Email != email || created.Member.Role != "member" {
		t.Fatalf("created member = %+v", created.Member)
	}
	if created.TemporaryPassword == "" {
		t.Fatal("expected a generated temporary password")
	}
	t.Cleanup(func() {
		_, _ = f.st.Pool().Exec(context.Background(), `DELETE FROM tenant_members WHERE user_id=$1`, created.Member.UserID)
		_, _ = f.st.Pool().Exec(context.Background(), `DELETE FROM users WHERE id=$1`, created.Member.UserID)
	})

	rec = f.do(t, http.MethodPatch, "/api/v1/members/"+created.Member.UserID, f.tenantID, `{"role":"admin","status":"disabled"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update member status = %d body=%s", rec.Code, rec.Body.String())
	}
	var updated struct {
		Member memberResponse `json:"member"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode updated: %v", err)
	}
	if updated.Member.Role != "admin" || updated.Member.Status != "disabled" {
		t.Fatalf("updated member = %+v", updated.Member)
	}

	rec = f.do(t, http.MethodDelete, "/api/v1/members/"+created.Member.UserID, f.tenantID, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete member status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodGet, "/api/v1/members", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list after delete status = %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode members: %v", err)
	}
	if len(listed.Members) != 1 {
		t.Fatalf("members after delete = %+v", listed.Members)
	}
}
