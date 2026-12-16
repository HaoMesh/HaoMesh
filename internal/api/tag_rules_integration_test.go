package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"haomesh/internal/store"
)

func TestTagRuleUpdateIntegration(t *testing.T) {
	f := newChainHTTPFixture(t)

	rec := f.do(t, http.MethodPost, "/api/v1/tag-rules", f.tenantID,
		`{"name":"Edit me","condition":"vis:private","add":["use:one"],"priority":50}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create tag rule = %d: %s", rec.Code, rec.Body.String())
	}
	var created tagRuleResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	// Partial update: only priority and enabled change; other fields survive.
	rec = f.do(t, http.MethodPatch, "/api/v1/tag-rules/"+created.ID, f.tenantID,
		`{"priority":5,"enabled":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("partial update = %d: %s", rec.Code, rec.Body.String())
	}
	var updated tagRuleResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Priority != 5 || updated.Enabled {
		t.Fatalf("partial update fields = %+v", updated)
	}
	if updated.Name != "Edit me" || updated.Condition != "vis:private" ||
		len(updated.Add) != 1 || updated.Add[0] != "use:one" {
		t.Fatalf("partial update changed untouched fields: %+v", updated)
	}

	// Supplying add/remove replaces that action list, not the other side.
	rec = f.do(t, http.MethodPatch, "/api/v1/tag-rules/"+created.ID, f.tenantID,
		`{"name":"Edited","add":["use:two"],"remove":["flag:old"],"enabled":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update actions = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Name != "Edited" || !updated.Enabled || updated.Priority != 5 {
		t.Fatalf("updated rule = %+v", updated)
	}
	if len(updated.Add) != 1 || updated.Add[0] != "use:two" ||
		len(updated.Remove) != 1 || updated.Remove[0] != "flag:old" {
		t.Fatalf("updated actions = %+v", updated)
	}

	// Empty patch is rejected.
	rec = f.do(t, http.MethodPatch, "/api/v1/tag-rules/"+created.ID, f.tenantID, `{}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty patch = %d, want 400: %s", rec.Code, rec.Body.String())
	}

	// Reserved namespace and invalid condition are rejected on update.
	rec = f.do(t, http.MethodPatch, "/api/v1/tag-rules/"+created.ID, f.tenantID,
		`{"add":["trust:T1"]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("reserved namespace update = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodPatch, "/api/v1/tag-rules/"+created.ID, f.tenantID,
		`{"condition":"proto:"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid condition update = %d, want 400: %s", rec.Code, rec.Body.String())
	}

	// Name uniqueness is enforced across rules in the same tenant.
	rec = f.do(t, http.MethodPost, "/api/v1/tag-rules", f.tenantID,
		`{"name":"Taken","condition":"vis:private","add":["use:taken"]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create second rule = %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodPatch, "/api/v1/tag-rules/"+created.ID, f.tenantID,
		`{"name":"Taken"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate name update = %d, want 409: %s", rec.Code, rec.Body.String())
	}

	// Cross-tenant updates are a 404 and leave the rule untouched.
	otherTenant := uuid.NewString()
	otherScope := store.TenantScope{TenantID: otherTenant}
	if err := store.NewTenantRepository(f.store).EnsureDefault(context.Background(), store.Tenant{
		ID: otherTenant, Name: "Tag Rule Update Other", Slug: "tag-rule-update-other-" + otherTenant[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = store.NewTenantRepository(f.store).Delete(context.Background(), otherScope)
	})
	rec = f.do(t, http.MethodPatch, "/api/v1/tag-rules/"+created.ID, otherTenant, `{"priority":-1}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant update = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodGet, "/api/v1/tag-rules", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list after cross-tenant update = %d", rec.Code)
	}
	var listed struct {
		Rules []tagRuleResponse `json:"rules"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	var after tagRuleResponse
	for _, rule := range listed.Rules {
		if rule.ID == created.ID {
			after = rule
		}
	}
	if after.Priority != 5 || after.Name != "Edited" {
		t.Fatalf("cross-tenant update mutated rule: %+v", after)
	}
}

func TestTagRuleReorderIntegration(t *testing.T) {
	f := newChainHTTPFixture(t)

	create := func(name string, priority int, tag string) tagRuleResponse {
		t.Helper()
		rec := f.do(t, http.MethodPost, "/api/v1/tag-rules", f.tenantID,
			`{"name":"`+name+`","condition":"vis:private","add":["use:`+tag+`"],"priority":`+itoa(priority)+`}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create %s = %d: %s", name, rec.Code, rec.Body.String())
		}
		var rule tagRuleResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &rule); err != nil {
			t.Fatal(err)
		}
		return rule
	}
	first := create("First", 10, "first")
	second := create("Second", 20, "second")
	third := create("Third", 30, "third")

	// Partial reorder: first moves last, second moves first; third is absent
	// from the payload and keeps its priority.
	rec := f.do(t, http.MethodPatch, "/api/v1/tag-rules/order", f.tenantID,
		`[{"id":"`+first.ID+`","priority":40},{"id":"`+second.ID+`","priority":5}]`)
	if rec.Code != http.StatusOK {
		t.Fatalf("reorder = %d: %s", rec.Code, rec.Body.String())
	}
	var reordered struct {
		Rules []tagRuleResponse `json:"rules"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &reordered); err != nil {
		t.Fatal(err)
	}
	if len(reordered.Rules) != 3 {
		t.Fatalf("reordered rules = %+v", reordered.Rules)
	}
	if reordered.Rules[0].ID != second.ID || reordered.Rules[1].ID != third.ID ||
		reordered.Rules[2].ID != first.ID {
		t.Fatalf("reorder order = %s,%s,%s", reordered.Rules[0].Name, reordered.Rules[1].Name, reordered.Rules[2].Name)
	}
	if reordered.Rules[1].Priority != 30 {
		t.Fatalf("absent rule priority = %d, want 30", reordered.Rules[1].Priority)
	}

	// A batch containing an unknown id is rejected atomically: the valid entry
	// in the same payload must not be applied.
	rec = f.do(t, http.MethodPatch, "/api/v1/tag-rules/order", f.tenantID,
		`[{"id":"`+first.ID+`","priority":1},{"id":"`+uuid.NewString()+`","priority":2}]`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("reorder with unknown id = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodGet, "/api/v1/tag-rules", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list after failed reorder = %d", rec.Code)
	}
	var listed struct {
		Rules []tagRuleResponse `json:"rules"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	for _, rule := range listed.Rules {
		if rule.ID == first.ID && rule.Priority != 40 {
			t.Fatalf("failed reorder was partially applied: first priority = %d", rule.Priority)
		}
	}

	// Cross-tenant ids are also a 404 and change nothing.
	otherTenant := uuid.NewString()
	otherScope := store.TenantScope{TenantID: otherTenant}
	if err := store.NewTenantRepository(f.store).EnsureDefault(context.Background(), store.Tenant{
		ID: otherTenant, Name: "Tag Rule Reorder Other", Slug: "tag-rule-reorder-other-" + otherTenant[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = store.NewTenantRepository(f.store).Delete(context.Background(), otherScope)
	})
	rec = f.do(t, http.MethodPatch, "/api/v1/tag-rules/order", otherTenant,
		`[{"id":"`+first.ID+`","priority":1}]`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant reorder = %d, want 404: %s", rec.Code, rec.Body.String())
	}

	// Invalid payloads are rejected before touching rows.
	rec = f.do(t, http.MethodPatch, "/api/v1/tag-rules/order", f.tenantID, `[]`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty reorder = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodPatch, "/api/v1/tag-rules/order", f.tenantID,
		`[{"id":"`+first.ID+`","priority":5000}]`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("out-of-range reorder = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodPatch, "/api/v1/tag-rules/order", f.tenantID,
		`[{"id":"`+first.ID+`","priority":1},{"id":"`+first.ID+`","priority":2}]`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("duplicate id reorder = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

func TestTagRuleEndpointsIntegration(t *testing.T) {
	f := newChainHTTPFixture(t)

	rec := f.do(t, http.MethodPost, "/api/v1/tag-rules", f.tenantID,
		`{"name":"Private verified","condition":"vis:private","add":["use:verified"],"priority":10}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create tag rule = %d: %s", rec.Code, rec.Body.String())
	}
	var created tagRuleResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.Name != "Private verified" || !created.Enabled || created.Priority != 10 {
		t.Fatalf("created rule = %+v", created)
	}
	if len(created.Add) != 1 || created.Add[0] != "use:verified" || len(created.Remove) != 0 {
		t.Fatalf("created actions = %+v", created)
	}

	rec = f.do(t, http.MethodGet, "/api/v1/tag-rules", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list tag rules = %d", rec.Code)
	}
	var listed struct {
		Rules []tagRuleResponse `json:"rules"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Rules) != 1 || listed.Rules[0].ID != created.ID {
		t.Fatalf("listed rules = %+v", listed.Rules)
	}

	rec = f.do(t, http.MethodPost, "/api/v1/tag-rules/apply", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("apply tag rules = %d: %s", rec.Code, rec.Body.String())
	}
	var applied applyTagRulesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &applied); err != nil {
		t.Fatal(err)
	}
	if applied.MatchedNodes != 3 || applied.Added != 3 {
		t.Fatalf("apply result = %+v, want 3 matched and 3 added", applied)
	}

	// Duplicate name and reserved namespaces are rejected.
	rec = f.do(t, http.MethodPost, "/api/v1/tag-rules", f.tenantID,
		`{"name":"Private verified","condition":"vis:private","add":["use:other"]}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate name = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodPost, "/api/v1/tag-rules", f.tenantID,
		`{"name":"Reserved","condition":"vis:private","add":["trust:T0"]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("reserved namespace = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodPost, "/api/v1/tag-rules", f.tenantID,
		`{"name":"No actions","condition":"vis:private","add":[],"remove":[]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty actions = %d, want 400: %s", rec.Code, rec.Body.String())
	}

	// Cross-tenant delete is a 404.
	otherTenant := uuid.NewString()
	otherScope := store.TenantScope{TenantID: otherTenant}
	if err := store.NewTenantRepository(f.store).EnsureDefault(context.Background(), store.Tenant{
		ID: otherTenant, Name: "Tag Rule Other", Slug: "tag-rule-other-" + otherTenant[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = store.NewTenantRepository(f.store).Delete(context.Background(), otherScope)
	})
	rec = f.do(t, http.MethodDelete, "/api/v1/tag-rules/"+created.ID, otherTenant, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant delete = %d, want 404: %s", rec.Code, rec.Body.String())
	}

	rec = f.do(t, http.MethodDelete, "/api/v1/tag-rules/"+created.ID, f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete tag rule = %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodGet, "/api/v1/tag-rules", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list after delete = %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Rules) != 0 {
		t.Fatalf("rules after delete = %+v", listed.Rules)
	}
}
