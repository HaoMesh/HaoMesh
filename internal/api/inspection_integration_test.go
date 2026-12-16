package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nodehub/internal/config"
	"nodehub/internal/engine/inspection"
	"nodehub/internal/store"
)

type inspectionFixture struct {
	st       *store.Store
	tenantID string
	otherID  string
	server   *Server
	cleanup  func()
}

func newInspectionFixture(t *testing.T) *inspectionFixture {
	t.Helper()
	dbURL := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	st, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	tenantID := uuid.NewString()
	otherID := uuid.NewString()
	tenants := store.NewTenantRepository(st)
	for _, id := range []string{tenantID, otherID} {
		if err := tenants.EnsureDefault(ctx, store.Tenant{
			ID: id, Name: "Inspection API", Slug: "inspection-api-" + id[:8],
		}); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Config{
		AppEnv: "test", HTTPAddr: ":0", TenantIdentityKey: "inspection-identity",
		NodeSecretKey: "inspection-secret", DefaultTenantID: tenantID,
	}
	s := newServer(cfg, st, testLogger())
	s.inspectionExec.testEngine = inspection.New(inspection.Config{
		Targets: map[string][]string{
			"ip_properties": {"https://example.invalid/json"},
			"geolocation":   {"https://example.invalid/json"},
			"multi_geo":     {"https://example.invalid/json"},
		},
		Concurrency: 1,
	}, func(context.Context, store.TenantScope, string) (inspection.Provider, error) {
		return staticInspectionProvider{}, nil
	})
	return &inspectionFixture{
		st: st, tenantID: tenantID, otherID: otherID, server: s,
		cleanup: func() {
			for _, id := range []string{tenantID, otherID} {
				_ = tenants.Delete(context.Background(), store.TenantScope{TenantID: id})
			}
			st.Close()
		},
	}
}

func (f *inspectionFixture) do(t *testing.T, method, path, tenant, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if cookie := testSessionFor(t, f.st, tenant); cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	f.server.handler().ServeHTTP(rec, req)
	return rec
}

func (f *inspectionFixture) insertNode(t *testing.T, tenantID, server string) string {
	t.Helper()
	nodeID := uuid.NewString()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := f.st.Pool().Exec(ctx,
		`INSERT INTO nodes (id, tenant_id, protocol, server, port, identity_hash, display_name)
		 VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		nodeID, tenantID, "http", server, 443, uuid.NewString(), server); err != nil {
		t.Fatal(err)
	}
	return nodeID
}

// runQueue executes the API's queue once per iteration until the job reaches a
// terminal status. Tests inject the same in-process engine as the server.
func (f *inspectionFixture) runQueue(t *testing.T, jobID string) map[string]any {
	t.Helper()
	q := newInspectionQueue(f.server.cfg, f.st, testLogger())
	q.exec.testEngine = f.server.inspectionExec.testEngine
	q.tenantID = f.tenantID
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	deadline := time.Now().Add(10 * time.Second)
	for {
		q.runItemsOnce(ctx)
		q.wait()
		rec := f.do(t, http.MethodGet, "/api/v1/inspection-jobs/"+jobID, f.tenantID, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("get job = %d: %s", rec.Code, rec.Body.String())
		}
		var job map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &job); err != nil {
			t.Fatal(err)
		}
		switch job["status"] {
		case "completed", "partial", "failed", "cancelled":
			return job
		}
		if time.Now().After(deadline) {
			t.Fatalf("job %s did not finish: %+v", jobID, job)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestInspectionJobValidationIntegration(t *testing.T) {
	f := newInspectionFixture(t)
	defer f.cleanup()

	nodeID := f.insertNode(t, f.tenantID, "example.com")
	otherNodeID := f.insertNode(t, f.otherID, "other.example.com")

	for _, body := range []string{
		`{"name":"bad","nodeIds":["` + nodeID + `"],"checks":[]}`,
		`{"name":"bad","nodeIds":["` + nodeID + `"],"checks":["not_a_check"]}`,
		`{"name":"bad","nodeIds":["` + nodeID + `"],"checks":["ip_properties","evil"]}`,
		`not-json`,
	} {
		rec := f.do(t, http.MethodPost, "/api/v1/inspection-jobs", f.tenantID, body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid body %q: got %d, want 400: %s", body, rec.Code, rec.Body.String())
		}
	}

	for _, body := range []string{
		`{"name":"missing-scope","checks":["ip_properties"]}`,
		`{"name":"both","scope":"example.com","nodeIds":["` + nodeID + `"],"checks":["ip_properties"]}`,
	} {
		rec := f.do(t, http.MethodPost, "/api/v1/inspection-jobs", f.tenantID, body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_scope"`) {
			t.Fatalf("scope body %q = %d: %s", body, rec.Code, rec.Body.String())
		}
	}

	rec := f.do(t, http.MethodPost, "/api/v1/inspection-jobs", f.tenantID,
		`{"name":"missing","nodeIds":["`+uuid.NewString()+`"],"checks":["ip_properties"]}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_nodes"`) {
		t.Fatalf("missing node = %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodPost, "/api/v1/inspection-jobs", f.tenantID,
		`{"name":"cross-tenant","nodeIds":["`+otherNodeID+`"],"checks":["ip_properties"]}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_nodes"`) {
		t.Fatalf("cross-tenant node = %d: %s", rec.Code, rec.Body.String())
	}

	tooMany := make([]string, store.MaxInspectionJobNodes+1)
	for i := range tooMany {
		tooMany[i] = uuid.NewString()
	}
	payload, err := json.Marshal(map[string]any{
		"name": "too-many", "nodeIds": tooMany, "checks": []string{"ip_properties"},
	})
	if err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, http.MethodPost, "/api/v1/inspection-jobs", f.tenantID, string(payload))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"too_many_nodes"`) {
		t.Fatalf("too many nodes = %d: %s", rec.Code, rec.Body.String())
	}

}

func TestInspectionEndpointsIntegration(t *testing.T) {
	f := newInspectionFixture(t)
	defer f.cleanup()

	nodeID := f.insertNode(t, f.tenantID, "inspect.example.com")

	body := fmt.Sprintf(`{"name":"first batch","nodeIds":[%q],"checks":["ip_properties","geolocation","multi_geo"]}`, nodeID)
	rec := f.do(t, http.MethodPost, "/api/v1/inspection-jobs", f.tenantID, body)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("create job = %d: %s", rec.Code, rec.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	jobID, _ := created["id"].(string)
	if jobID == "" || created["status"] != "queued" || created["total"] != float64(1) || created["queued"] != float64(1) {
		t.Fatalf("created job = %+v", created)
	}

	finished := f.runQueue(t, jobID)
	if finished["status"] != "completed" || finished["completed"] != float64(1) {
		t.Fatalf("finished job = %+v", finished)
	}
	items, ok := finished["items"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("finished items = %+v", finished["items"])
	}
	item, _ := items[0].(map[string]any)
	inspectionID, _ := item["inspectionId"].(string)
	if item["status"] != "completed" || inspectionID == "" {
		t.Fatalf("item = %+v", item)
	}

	rec = f.do(t, http.MethodGet, "/api/v1/nodes/"+nodeID+"/inspections?limit=10", f.tenantID, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), inspectionID) {
		t.Fatalf("list inspections = %d: %s", rec.Code, rec.Body.String())
	}

	// A later job reuses the singleton inspection row and replaces the report.
	body = fmt.Sprintf(`{"name":"second batch","nodeIds":[%q],"checks":["ip_properties"]}`, nodeID)
	rec = f.do(t, http.MethodPost, "/api/v1/inspection-jobs", f.tenantID, body)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("second create = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	secondJobID, _ := created["id"].(string)
	finished = f.runQueue(t, secondJobID)
	if finished["status"] != "completed" {
		t.Fatalf("second job = %+v", finished)
	}
	items, _ = finished["items"].([]any)
	item, _ = items[0].(map[string]any)
	secondInspectionID, _ := item["inspectionId"].(string)
	if secondInspectionID != inspectionID {
		t.Fatalf("singleton inspection id = %s, want %s", secondInspectionID, inspectionID)
	}
	rec = f.do(t, http.MethodGet, "/api/v1/nodes/"+nodeID+"/inspections?limit=10", f.tenantID, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), inspectionID) {
		t.Fatalf("second list inspections = %d: %s", rec.Code, rec.Body.String())
	}

	rec = f.do(t, http.MethodGet, "/api/v1/nodes/"+nodeID+"/inspections", f.tenantID, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), inspectionID) {
		t.Fatalf("list inspections = %d: %s", rec.Code, rec.Body.String())
	}

	// Run history endpoint retains both batch runs with their own check reports.
	rec = f.do(t, http.MethodGet, "/api/v1/nodes/"+nodeID+"/inspection-runs?limit=10", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list inspection runs = %d: %s", rec.Code, rec.Body.String())
	}
	var runsPayload struct {
		Runs []inspectionResponse `json:"runs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &runsPayload); err != nil {
		t.Fatal(err)
	}
	if len(runsPayload.Runs) != 2 {
		t.Fatalf("len(runs) = %d, want 2: %s", len(runsPayload.Runs), rec.Body.String())
	}
	if len(runsPayload.Runs[0].Results) != 1 || len(runsPayload.Runs[1].Results) != 3 {
		t.Fatalf("run results counts = (%d, %d), want (1, 3)", len(runsPayload.Runs[0].Results), len(runsPayload.Runs[1].Results))
	}
	rec = f.do(t, http.MethodGet, "/api/v1/nodes/"+nodeID+"/inspection-runs?limit=101", f.tenantID, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid limit = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodGet, "/api/v1/nodes/"+nodeID+"/inspection-runs", f.otherID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant runs = %d, want 404: %s", rec.Code, rec.Body.String())
	}

	rec = f.do(t, http.MethodGet, "/api/v1/nodes/"+nodeID+"/inspections?limit=10", f.otherID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant inspection list = %d: %s", rec.Code, rec.Body.String())
	}

	// Job list is tenant-scoped and exposes the aggregate counts.
	rec = f.do(t, http.MethodGet, "/api/v1/inspection-jobs", f.tenantID, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), secondJobID) {
		t.Fatalf("list jobs = %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodGet, "/api/v1/inspection-jobs/"+secondJobID, f.otherID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant job get = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestInspectionJobCancelIntegration(t *testing.T) {
	f := newInspectionFixture(t)
	defer f.cleanup()

	first := f.insertNode(t, f.tenantID, "cancel-a.example.com")
	second := f.insertNode(t, f.tenantID, "cancel-b.example.com")
	body := fmt.Sprintf(`{"name":"cancel batch","nodeIds":[%q,%q],"checks":["ip_properties"]}`, first, second)
	rec := f.do(t, http.MethodPost, "/api/v1/inspection-jobs", f.tenantID, body)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	jobID, _ := created["id"].(string)

	rec = f.do(t, http.MethodPost, "/api/v1/inspection-jobs/"+jobID+"/cancel", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel = %d: %s", rec.Code, rec.Body.String())
	}
	var cancelled map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &cancelled); err != nil {
		t.Fatal(err)
	}
	if cancelled["status"] != "cancelled" || cancelled["cancelled"] != float64(2) || cancelled["finishedAt"] == nil {
		t.Fatalf("cancelled job = %+v", cancelled)
	}
	rec = f.do(t, http.MethodPost, "/api/v1/inspection-jobs/"+uuid.NewString()+"/cancel", f.tenantID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cancel missing = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestInspectionJobLimitIntegration(t *testing.T) {
	f := newInspectionFixture(t)
	defer f.cleanup()

	nodeID := f.insertNode(t, f.tenantID, "limit.example.com")
	body := fmt.Sprintf(`{"name":"limit batch","nodeIds":[%q],"checks":["ip_properties"]}`, nodeID)
	for i := 0; i < store.MaxActiveInspectionJobs; i++ {
		rec := f.do(t, http.MethodPost, "/api/v1/inspection-jobs", f.tenantID, body)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("create %d = %d: %s", i, rec.Code, rec.Body.String())
		}
	}
	rec := f.do(t, http.MethodPost, "/api/v1/inspection-jobs", f.tenantID, body)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"job_limit"`) {
		t.Fatalf("job limit = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestInspectionScheduleEndpointsIntegration(t *testing.T) {
	f := newInspectionFixture(t)
	defer f.cleanup()

	f.insertNode(t, f.tenantID, "schedule.example.com")
	createBody := `{"name":"nightly","scopeExpression":"schedule.example.com","checks":["ip_properties"],"intervalSec":300}`
	rec := f.do(t, http.MethodPost, "/api/v1/inspection-schedules", f.tenantID, createBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create schedule = %d: %s", rec.Code, rec.Body.String())
	}
	var created inspectionScheduleResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.IntervalSec != 300 || !created.Enabled || created.NextRunAt == "" {
		t.Fatalf("created schedule = %+v", created)
	}

	rec = f.do(t, http.MethodPost, "/api/v1/inspection-schedules", f.tenantID, createBody)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"name_conflict"`) {
		t.Fatalf("duplicate schedule = %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodPost, "/api/v1/inspection-schedules", f.tenantID,
		`{"name":"NIGHTLY","scopeExpression":"schedule.example.com","checks":["ip_properties"],"intervalSec":300}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("case-insensitive duplicate = %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodPost, "/api/v1/inspection-schedules", f.tenantID,
		`{"name":"fast","scopeExpression":"schedule.example.com","checks":["ip_properties"],"intervalSec":60}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("short interval = %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodPost, "/api/v1/inspection-schedules", f.tenantID,
		`{"name":"default-interval","scopeExpression":"schedule.example.com","checks":["ip_properties"]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("default interval = %d: %s", rec.Code, rec.Body.String())
	}
	var defaultInterval inspectionScheduleResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &defaultInterval); err != nil {
		t.Fatal(err)
	}
	if defaultInterval.IntervalSec != 300 {
		t.Fatalf("default interval = %d, want 300", defaultInterval.IntervalSec)
	}

	rec = f.do(t, http.MethodGet, "/api/v1/inspection-schedules", f.tenantID, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), created.ID) {
		t.Fatalf("list schedules = %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodPatch, "/api/v1/inspection-schedules/"+created.ID, f.otherID, `{"name":"stolen"}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant schedule patch = %d: %s", rec.Code, rec.Body.String())
	}

	rec = f.do(t, http.MethodPatch, "/api/v1/inspection-schedules/"+created.ID, f.tenantID,
		`{"name":"nightly-v2","enabled":false,"intervalSec":600}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "nightly-v2") {
		t.Fatalf("patch schedule = %d: %s", rec.Code, rec.Body.String())
	}
	var updated inspectionScheduleResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Enabled || updated.NextRunAt != "" || updated.IntervalSec != 600 {
		t.Fatalf("updated schedule = %+v", updated)
	}

	// RunNow works even while disabled and creates one job for the scope.
	rec = f.do(t, http.MethodPost, "/api/v1/inspection-schedules/"+created.ID+"/run", f.tenantID, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("run schedule = %d: %s", rec.Code, rec.Body.String())
	}
	var runResponse struct {
		Job      map[string]any             `json:"job"`
		Schedule inspectionScheduleResponse `json:"schedule"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &runResponse); err != nil {
		t.Fatal(err)
	}
	jobID, _ := runResponse.Job["id"].(string)
	if jobID == "" || runResponse.Job["total"] != float64(1) || runResponse.Schedule.LastRunAt == "" || runResponse.Schedule.NextRunAt == "" {
		t.Fatalf("run response = %+v", runResponse)
	}

	rec = f.do(t, http.MethodDelete, "/api/v1/inspection-schedules/"+created.ID, f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete schedule = %d: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodDelete, "/api/v1/inspection-schedules/"+created.ID, f.tenantID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("second delete = %d: %s", rec.Code, rec.Body.String())
	}
}

type staticInspectionProvider struct{}

func (staticInspectionProvider) Fetch(ctx context.Context, rawURL string, limit int64) (*http.Response, error) {
	body := `{"ip":"203.0.113.7","country":"US","org":"Example","asn":"AS64500","type":"hosting"}`
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}
func (staticInspectionProvider) Close() {}
