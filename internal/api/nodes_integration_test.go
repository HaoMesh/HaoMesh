package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"haomesh/internal/config"
	"haomesh/internal/store"
)

type nodesAPIFixture struct {
	st            *store.Store
	tenantID      string
	otherTenantID string
	handler       http.Handler
	cleanup       func()
}

func newNodesAPIFixture(t *testing.T) *nodesAPIFixture {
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
	otherTenantID := uuid.NewString()
	tenants := store.NewTenantRepository(st)
	for _, id := range []string{tenantID, otherTenantID} {
		if err := tenants.EnsureDefault(ctx, store.Tenant{
			ID: id, Name: "Nodes API " + id[:8], Slug: "nodes-api-" + id[:8],
		}); err != nil {
			st.Close()
			t.Fatal(err)
		}
	}
	cfg := config.Config{
		AppEnv: "test", HTTPAddr: ":0", TenantIdentityKey: "nodes-api-identity",
		NodeSecretKey: "nodes-api-secret", DefaultTenantID: tenantID,
	}
	return &nodesAPIFixture{
		st: st, tenantID: tenantID, otherTenantID: otherTenantID,
		handler: newServer(cfg, st, testLogger()).handler(),
		cleanup: func() {
			for _, id := range []string{tenantID, otherTenantID} {
				_ = tenants.Delete(context.Background(), store.TenantScope{TenantID: id})
			}
			st.Close()
		},
	}
}

func (f *nodesAPIFixture) do(t *testing.T, method, path, tenant, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie := testSessionFor(t, f.st, tenant); cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

type testNodeInput struct {
	ID            string
	TenantID      string
	Protocol      string
	Server        string
	DisplayName   string
	Alias         *string
	Note          *string
	SortName      string
	Visibility    string
	TrustClass    string
	Tier          string
	Score         float64
	Enabled       bool
	LastSeenAt    time.Time
	Category      string
	TagKeys       []string
	LastProbeOK   *bool
	LastProbeAt   *time.Time
	LastCheckedAt *time.Time
	// Maintained P2-A metric columns. Nil/empty values are stored as NULL.
	MetricLatencyMS     *int
	MetricThroughputBPS *int64
	MetricCountry       string
	MetricExitIP        string
	MetricUnlockGranted *int
	MetricUnlockTotal   *int
	MetricUnlockRank    *int
	Transport           string
	Security            string
	Mux                 string
	Extra               string
}

func (f *nodesAPIFixture) insertNode(t *testing.T, in testNodeInput) string {
	t.Helper()
	if in.ID == "" {
		in.ID = uuid.NewString()
	}
	if in.TenantID == "" {
		in.TenantID = f.tenantID
	}
	if in.Protocol == "" {
		in.Protocol = "vless"
	}
	if in.Visibility == "" {
		in.Visibility = "private"
	}
	if in.TrustClass == "" {
		in.TrustClass = "T1"
	}
	if in.Tier == "" {
		in.Tier = "good"
	}
	if in.Category == "" {
		in.Category = store.SourceCategoryUnclassified
	}
	if in.LastSeenAt.IsZero() {
		in.LastSeenAt = time.Now().UTC()
	}
	if in.TagKeys == nil {
		in.TagKeys = []string{}
	}
	if in.Transport == "" {
		in.Transport = `{}`
	}
	if in.Security == "" {
		in.Security = `{}`
	}
	if in.Mux == "" {
		in.Mux = `{}`
	}
	if in.Extra == "" {
		in.Extra = `{}`
	}
	sortName := in.SortName
	if sortName == "" {
		sortName = in.DisplayName
	}
	lastChecked := in.LastCheckedAt
	if lastChecked == nil {
		lastChecked = in.LastProbeAt
	}
	var metricCountry, metricExitIP any
	if in.MetricCountry != "" {
		metricCountry = in.MetricCountry
	}
	if in.MetricExitIP != "" {
		metricExitIP = in.MetricExitIP
	}
	_, err := f.st.Pool().Exec(context.Background(),
		`INSERT INTO nodes
		 (id, tenant_id, identity_hash, protocol, server, port, transport, security, mux, extra,
		  display_name, alias, note, sort_name, visibility, trust_class, tier, score, enabled, last_seen_at,
		  last_probe_ok, last_probe_at, last_checked_at, tag_keys, source_category,
		  metric_latency_ms, metric_throughput_bps, metric_country, metric_exit_ip,
		  metric_unlock_granted, metric_unlock_total, metric_unlock_rank)
		 VALUES ($1,$2,$3,$4,$5,443,$6::jsonb,$7::jsonb,$8::jsonb,$9::jsonb,
		         $10,$11,$12,$13,$14,$15,$16,$17::numeric,$18,$19,$20,$21,$22,$23,$24,
		         $25,$26,$27,$28,$29,$30,$31)`,
		in.ID, in.TenantID, in.ID, in.Protocol, in.Server,
		in.Transport, in.Security, in.Mux, in.Extra,
		in.DisplayName, in.Alias, in.Note, sortName, in.Visibility, in.TrustClass, in.Tier, in.Score,
		in.Enabled, in.LastSeenAt, in.LastProbeOK, in.LastProbeAt, lastChecked, in.TagKeys, in.Category,
		in.MetricLatencyMS, in.MetricThroughputBPS, metricCountry, metricExitIP,
		in.MetricUnlockGranted, in.MetricUnlockTotal, in.MetricUnlockRank)
	if err != nil {
		t.Fatalf("insert node %s: %v", in.Server, err)
	}
	return in.ID
}

func (f *nodesAPIFixture) insertSource(t *testing.T, tenantID, name, kind, category string, expires *time.Time) string {
	t.Helper()
	return f.insertSourceWithID(t, uuid.NewString(), tenantID, name, kind, category, expires)
}

func (f *nodesAPIFixture) insertSourceWithID(t *testing.T, id, tenantID, name, kind, category string, expires *time.Time) string {
	t.Helper()
	_, err := f.st.Pool().Exec(context.Background(),
		`INSERT INTO sources (id, tenant_id, name, kind, visibility, trust_class, category, expires_at)
		 VALUES ($1,$2,$3,$4,'private','T1',$5,$6)`,
		id, tenantID, name, kind, category, expires)
	if err != nil {
		t.Fatalf("insert source %s: %v", name, err)
	}
	return id
}

func (f *nodesAPIFixture) insertSighting(t *testing.T, tenantID, sourceID, nodeID string, active bool, lastSeen time.Time) {
	f.insertSightingNamed(t, tenantID, sourceID, nodeID, "sighting", active, lastSeen)
}

func (f *nodesAPIFixture) insertSightingNamed(t *testing.T, tenantID, sourceID, nodeID, nameInSource string, active bool, lastSeen time.Time) {
	t.Helper()
	_, err := f.st.Pool().Exec(context.Background(),
		`INSERT INTO sightings (tenant_id, source_id, node_id, name_in_source, trust_class, visibility, active, last_seen_at)
		 VALUES ($1,$2,$3,$4,'T1','private',$5,$6)`,
		tenantID, sourceID, nodeID, nameInSource, active, lastSeen)
	if err != nil {
		t.Fatalf("insert sighting: %v", err)
	}
}

func (f *nodesAPIFixture) insertTag(t *testing.T, tenantID, nodeID, key, origin string, confidence *float64) {
	t.Helper()
	namespace, value, ok := strings.Cut(key, ":")
	if !ok {
		t.Fatalf("tag %q must be namespace:value", key)
	}
	tagID := uuid.NewString()
	ctx := context.Background()
	if _, err := f.st.Pool().Exec(ctx,
		`INSERT INTO tags (id, tenant_id, namespace, value) VALUES ($1,$2,$3,$4)`,
		tagID, tenantID, namespace, value); err != nil {
		t.Fatalf("insert tag %s: %v", key, err)
	}
	if _, err := f.st.Pool().Exec(ctx,
		`INSERT INTO node_tags (tenant_id, node_id, tag_id, origin, confidence) VALUES ($1,$2,$3,$4,$5)`,
		tenantID, nodeID, tagID, origin, confidence); err != nil {
		t.Fatalf("attach tag %s: %v", key, err)
	}
}

func (f *nodesAPIFixture) insertProbe(t *testing.T, tenantID, nodeID string, level int, ok bool, at time.Time,
	latency *int, throughput *int64, country, ipType string, asn *int, exitIP string) {
	t.Helper()
	var countryArg, ipTypeArg, exitIPArg any
	if country != "" {
		countryArg = country
	}
	if ipType != "" {
		ipTypeArg = ipType
	}
	if exitIP != "" {
		exitIPArg = exitIP
	}
	var latencyArg, throughputArg, asnArg any
	if latency != nil {
		latencyArg = *latency
	}
	if throughput != nil {
		throughputArg = *throughput
	}
	if asn != nil {
		asnArg = *asn
	}
	_, err := f.st.Pool().Exec(context.Background(),
		`INSERT INTO probe_results
		 (tenant_id, node_id, vantage_id, level, ok, latency_ms, throughput_bps, country, asn, ip_type, exit_ip, probed_at)
		 VALUES ($1,$2,'00000000-0000-0000-0000-0000000000a1',$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		tenantID, nodeID, level, ok, latencyArg, throughputArg, countryArg, asnArg, ipTypeArg, exitIPArg, at)
	if err != nil {
		t.Fatalf("insert probe: %v", err)
	}
	// Mirror ProbeRepository.RecordProbeResult's maintained metric columns so
	// API projection tests exercise the same read path as production writes.
	if _, err := f.st.Pool().Exec(context.Background(),
		`UPDATE nodes SET
		   metric_latency_ms = CASE
		     WHEN $3 >= COALESCE(metric_probe_at, '-infinity'::timestamptz)
		          AND $4::int IS NOT NULL THEN $4::int ELSE metric_latency_ms END,
		   metric_probe_level = CASE
		     WHEN $3 >= COALESCE(metric_probe_at, '-infinity'::timestamptz)
		          AND $4::int IS NOT NULL THEN $8::int ELSE metric_probe_level END,
		   metric_throughput_bps = CASE
		     WHEN $3 >= COALESCE(metric_probe_at, '-infinity'::timestamptz)
		          AND $5::bigint IS NOT NULL THEN $5::bigint ELSE metric_throughput_bps END,
		   metric_country = CASE
		     WHEN $3 >= COALESCE(metric_probe_at, '-infinity'::timestamptz)
		          AND NULLIF(UPPER(TRIM($6::text)), '') IS NOT NULL
		       THEN NULLIF(UPPER(TRIM($6::text)), '') ELSE metric_country END,
		   metric_exit_ip = CASE
		     WHEN $3 >= COALESCE(metric_probe_at, '-infinity'::timestamptz)
		          AND $7::inet IS NOT NULL THEN ($7::inet)::text ELSE metric_exit_ip END,
		   metric_probe_at = CASE
		     WHEN $3 >= COALESCE(metric_probe_at, '-infinity'::timestamptz)
		          AND ($4::int IS NOT NULL OR $5::bigint IS NOT NULL
		               OR NULLIF(UPPER(TRIM($6::text)), '') IS NOT NULL
		               OR $7::inet IS NOT NULL)
		       THEN $3 ELSE metric_probe_at END
		 WHERE tenant_id=$1 AND id=$2`,
		tenantID, nodeID, at, latencyArg, throughputArg, countryArg, exitIPArg, level); err != nil {
		t.Fatalf("maintain probe metrics: %v", err)
	}
}

func (f *nodesAPIFixture) insertSchedule(t *testing.T, tenantID, nodeID string, next time.Time, failures int) {
	t.Helper()
	_, err := f.st.Pool().Exec(context.Background(),
		`INSERT INTO probe_schedule (tenant_id, node_id, next_probe_at, consecutive_failures, state)
		 VALUES ($1,$2,$3,$4,'pending')`,
		tenantID, nodeID, next, failures)
	if err != nil {
		t.Fatalf("insert schedule: %v", err)
	}
}

func (f *nodesAPIFixture) insertInspection(t *testing.T, tenantID, nodeID, results string, at time.Time) string {
	t.Helper()
	id := uuid.NewString()
	_, err := f.st.Pool().Exec(context.Background(),
		`INSERT INTO node_inspections (id, tenant_id, node_id, checks, results, status, created_at)
		 VALUES ($1,$2,$3,'[]'::jsonb,$4::jsonb,'completed',$5)`,
		id, tenantID, nodeID, results, at)
	if err != nil {
		t.Fatalf("insert inspection: %v", err)
	}
	return id
}

func (f *nodesAPIFixture) insertSecret(t *testing.T, tenantID, nodeID, sentinel string) {
	t.Helper()
	_, err := f.st.Pool().Exec(context.Background(),
		`INSERT INTO node_secrets (id, tenant_id, node_id, ciphertext, nonce, key_version, credential_fingerprint)
		 VALUES ($1,$2,$3,$4,$5,1,$6)`,
		uuid.NewString(), tenantID, nodeID, []byte(sentinel), []byte("nonce"), "fingerprint")
	if err != nil {
		t.Fatalf("insert secret: %v", err)
	}
}

func decodeNodeResponse(t *testing.T, rec *httptest.ResponseRecorder) nodeResponse {
	t.Helper()
	var got nodeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode node response: %v\nbody=%s", err, rec.Body.String())
	}
	return got
}

func findTagDetail(details []tagDetailResponse, key string) (tagDetailResponse, bool) {
	for _, detail := range details {
		if detail.Key == key {
			return detail, true
		}
	}
	return tagDetailResponse{}, false
}

func assertNoSensitiveKeys(t *testing.T, body []byte) {
	t.Helper()
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("decode raw node: %v", err)
	}
	for _, section := range []string{"transport", "security", "mux"} {
		obj, ok := raw[section].(map[string]any)
		if !ok {
			t.Fatalf("%s is not an object: %v", section, raw[section])
		}
		for _, key := range []string{"password", "uuid", "username", "privateKey", "private_key", "method", "secret"} {
			if _, ok := obj[key]; ok {
				t.Fatalf("%s leaked credential key %q: %v", section, key, obj)
			}
		}
	}
}

func TestGetNodeHTTPIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()

	now := time.Now().UTC().Truncate(time.Second)
	sourceID := f.insertSource(t, f.tenantID, "Paid source", "subscription_url",
		store.SourceCategoryPaidSubscription, nil)
	nodeID := f.insertNode(t, testNodeInput{
		Server:      "full.example.com",
		DisplayName: "Full Node",
		Protocol:    "vless",
		Visibility:  "private",
		TrustClass:  "T1",
		Tier:        "good",
		Score:       87.5,
		Enabled:     true,
		LastSeenAt:  now.Add(-2 * time.Minute),
		Category:    store.SourceCategoryPaidSubscription,
		TagKeys:     []string{"auto:fast", "manual:preferred", "proto:vless", "rule:fast", "vis:private"},
		Transport:   `{"type":"ws","path":"/ws","host":"cdn.example.com","password":"SENTINEL-TRANSPORT"}`,
		Security: `{"type":"reality","sni":"cdn.example.com","fingerprint":"chrome","publicKey":"PUBKEY123",` +
			`"shortId":"a1b2","alpn":["h2"],"insecure":true,"password":"SENTINEL-PASSWORD",` +
			`"uuid":"SENTINEL-UUID","privateKey":"SENTINEL-PRIVATE","method":"SENTINEL-METHOD"}`,
		Mux:   `{"enabled":true,"protocol":"smux","maxStreams":8,"secret":"SENTINEL-MUX"}`,
		Extra: `{"obfs-password":"SENTINEL-OBFS"}`,
	})
	f.insertSighting(t, f.tenantID, sourceID, nodeID, true, now.Add(-3*time.Minute))
	confidence := 0.875
	f.insertTag(t, f.tenantID, nodeID, "auto:fast", "auto", &confidence)
	f.insertTag(t, f.tenantID, nodeID, "manual:preferred", "manual", nil)
	f.insertTag(t, f.tenantID, nodeID, "proto:vless", "system", nil)
	f.insertTag(t, f.tenantID, nodeID, "rule:fast", "rule", nil)
	f.insertTag(t, f.tenantID, nodeID, "vis:private", "system", nil)

	latency1, latency2 := 42, 50
	throughput := int64(24_000_000)
	asn := 64500
	f.insertProbe(t, f.tenantID, nodeID, 1, true, now.Add(-10*time.Minute),
		&latency1, nil, "JP", "datacenter", &asn, "203.0.113.7")
	f.insertProbe(t, f.tenantID, nodeID, 2, true, now.Add(-5*time.Minute),
		&latency2, &throughput, "JP", "datacenter", &asn, "203.0.113.7")
	f.insertProbe(t, f.tenantID, nodeID, 1, false, now.Add(-time.Minute),
		nil, nil, "", "", nil, "")
	nextProbe := now.Add(5 * time.Minute)
	f.insertSchedule(t, f.tenantID, nodeID, nextProbe, 3)
	inspectionID := f.insertInspection(t, f.tenantID, nodeID,
		`{"ai_unlock":{"status":"ok","data":{"granted":3,"total":8}},`+
			`"geolocation":{"status":"ok","data":{"city":"Tokyo","region":"Tokyo"}}}`, now.Add(-time.Hour))
	f.insertSecret(t, f.tenantID, nodeID, "HAOMESH-SECRET-SENTINEL")

	rec := f.do(t, http.MethodGet, "/api/v1/nodes/"+nodeID, f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get node = %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.Bytes()
	for _, sentinel := range []string{
		"SENTINEL-TRANSPORT", "SENTINEL-PASSWORD", "SENTINEL-UUID", "SENTINEL-PRIVATE",
		"SENTINEL-METHOD", "SENTINEL-MUX", "SENTINEL-OBFS", "HAOMESH-SECRET-SENTINEL",
	} {
		if strings.Contains(string(body), sentinel) {
			t.Fatalf("response leaked %q: %s", sentinel, body)
		}
	}
	assertNoSensitiveKeys(t, body)

	got := decodeNodeResponse(t, rec)
	if got.ID != nodeID || got.Server != "full.example.com" || got.Score != 87.5 {
		t.Fatalf("identity = %+v", got)
	}
	if got.Transport.Type != "ws" || got.Transport.Path != "/ws" || got.Transport.Host != "cdn.example.com" {
		t.Fatalf("transport = %+v", got.Transport)
	}
	if got.Security.Type != "reality" || got.Security.SNI != "cdn.example.com" ||
		got.Security.PublicKey != "PUBKEY123" || got.Security.ShortID != "a1b2" ||
		got.Security.Fingerprint != "chrome" || !got.Security.Insecure ||
		!reflect.DeepEqual(got.Security.ALPN, []string{"h2"}) {
		t.Fatalf("security = %+v", got.Security)
	}
	if !got.Mux.Enabled || got.Mux.Protocol != "smux" || got.Mux.MaxStreams != 8 {
		t.Fatalf("mux = %+v", got.Mux)
	}
	if !reflect.DeepEqual(got.Tags, []string{"auto:fast", "manual:preferred", "proto:vless", "rule:fast", "vis:private"}) {
		t.Fatalf("tags array changed: %v", got.Tags)
	}
	if len(got.TagDetails) != 5 {
		t.Fatalf("tagDetails = %+v", got.TagDetails)
	}
	if detail, ok := findTagDetail(got.TagDetails, "auto:fast"); !ok || detail.Origin != "auto" ||
		detail.Confidence == nil || *detail.Confidence != 0.875 {
		t.Fatalf("auto tag detail = %+v, ok=%t", detail, ok)
	}
	if detail, ok := findTagDetail(got.TagDetails, "manual:preferred"); !ok || detail.Origin != "manual" ||
		detail.Confidence != nil {
		t.Fatalf("manual tag detail = %+v, ok=%t", detail, ok)
	}
	if detail, ok := findTagDetail(got.TagDetails, "proto:vless"); !ok || detail.Origin != "system" {
		t.Fatalf("proto tag detail = %+v, ok=%t", detail, ok)
	}
	if detail, ok := findTagDetail(got.TagDetails, "rule:fast"); !ok || detail.Origin != "rule" ||
		detail.Confidence != nil {
		t.Fatalf("rule tag detail = %+v, ok=%t", detail, ok)
	}
	if detail, ok := findTagDetail(got.TagDetails, "vis:private"); !ok || detail.Origin != "system" {
		t.Fatalf("vis tag detail = %+v, ok=%t", detail, ok)
	}
	if len(got.Sources) != 1 || got.Sources[0].ID != sourceID || !got.Sources[0].Active ||
		got.Sources[0].Name != "Paid source" || got.Sources[0].Category != store.SourceCategoryPaidSubscription {
		t.Fatalf("sources = %+v", got.Sources)
	}
	if got.PrimarySource == nil || got.PrimarySource.ID != sourceID {
		t.Fatalf("primarySource = %+v", got.PrimarySource)
	}
	if got.IPType != "datacenter" || got.ASN == nil || *got.ASN != 64500 {
		t.Fatalf("ip identity = %q %v", got.IPType, got.ASN)
	}
	if got.City != "Tokyo" || got.Region != "Tokyo" || got.LastInspectionID != inspectionID {
		t.Fatalf("inspection projection = %+v", got)
	}
	if got.ConsecutiveFailures == nil || *got.ConsecutiveFailures != 3 {
		t.Fatalf("consecutiveFailures = %v", got.ConsecutiveFailures)
	}
	if got.NextProbeAt == "" || got.LastSuccessAt == "" {
		t.Fatalf("times = next %q success %q", got.NextProbeAt, got.LastSuccessAt)
	}
	parsedNext, err := time.Parse(time.RFC3339, got.NextProbeAt)
	if err != nil || !parsedNext.Equal(nextProbe) {
		t.Fatalf("nextProbeAt = %q (%v), want %s", got.NextProbeAt, err, nextProbe)
	}
	parsedSuccess, err := time.Parse(time.RFC3339, got.LastSuccessAt)
	if err != nil || !parsedSuccess.Equal(now.Add(-10*time.Minute)) {
		t.Fatalf("lastSuccessAt = %q (%v)", got.LastSuccessAt, err)
	}
	if got.LatencyMS == nil || *got.LatencyMS != 50 || got.ThroughputBPS == nil ||
		*got.ThroughputBPS != throughput || got.ProbeLevel == nil || *got.ProbeLevel != 2 {
		t.Fatalf("probe metrics = %+v", got)
	}
	if got.Country != "JP" || !strings.HasPrefix(got.ExitIP, "203.0.113.7") ||
		got.InspectionUnlockStatus != "partial" || got.UnlockStatus != "partial" {
		t.Fatalf("metric projection = %+v", got)
	}

	rec = f.do(t, http.MethodGet, "/api/v1/nodes/not-a-uuid", f.tenantID, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid id = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodGet, "/api/v1/nodes/"+uuid.NewString(), f.tenantID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing id = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodGet, "/api/v1/nodes/"+nodeID, f.otherTenantID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant id = %d, want 404: %s", rec.Code, rec.Body.String())
	}

	// A flag:blocked node is hidden by the read path, but PATCH still returns
	// the updated row so an operator can toggle it.
	blockedID := f.insertNode(t, testNodeInput{
		Server: "blocked.example.com", DisplayName: "Blocked", TagKeys: []string{"flag:blocked"},
	})
	rec = f.do(t, http.MethodGet, "/api/v1/nodes/"+blockedID, f.tenantID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("blocked get = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, http.MethodPatch, "/api/v1/nodes/"+blockedID, f.tenantID, `{"enabled":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("blocked patch = %d, want 200: %s", rec.Code, rec.Body.String())
	}
}

func TestNodeSourceSummaryHTTPIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()

	now := time.Now().UTC().Truncate(time.Second)
	expires := now.Add(24 * time.Hour)
	// Deterministic ids exercise the stable source-id tiebreak: wild sorts
	// before old, so wild stays primary among the active non-paid sources.
	paidID := f.insertSourceWithID(t, "00000000-0000-0000-0000-0000000000a1",
		f.tenantID, "Paid", "manual", store.SourceCategoryPaidSubscription, &expires)
	wildID := f.insertSourceWithID(t, "00000000-0000-0000-0000-0000000000b2",
		f.tenantID, "Wild", "manual", store.SourceCategoryWild, nil)
	oldID := f.insertSourceWithID(t, "00000000-0000-0000-0000-0000000000c3",
		f.tenantID, "Old free", "manual", store.SourceCategoryPublicFree, nil)

	// Active paid older + active wild newer + inactive free newest. Sources are
	// ordered active first, then lastSeenAt; the primary prefers paid among the
	// active candidates.
	multiID := f.insertNode(t, testNodeInput{Server: "multi.example.com", DisplayName: "Multi"})
	f.insertSighting(t, f.tenantID, wildID, multiID, true, now.Add(-time.Hour))
	f.insertSighting(t, f.tenantID, paidID, multiID, true, now.Add(-2*time.Hour))
	f.insertSighting(t, f.tenantID, oldID, multiID, false, now)

	got := decodeNodeResponse(t, f.do(t, http.MethodGet, "/api/v1/nodes/"+multiID, f.tenantID, ""))
	if len(got.Sources) != 3 {
		t.Fatalf("sources = %+v", got.Sources)
	}
	if got.Sources[0].ID != wildID || got.Sources[1].ID != paidID || got.Sources[2].ID != oldID {
		t.Fatalf("source order = %+v", got.Sources)
	}
	if got.Sources[0].Active != true || got.Sources[1].Active != true || got.Sources[2].Active != false {
		t.Fatalf("source active flags = %+v", got.Sources)
	}
	if got.PrimarySource == nil || got.PrimarySource.ID != paidID {
		t.Fatalf("primary = %+v, want paid", got.PrimarySource)
	}
	if got.Sources[1].ExpiresAt == nil {
		t.Fatalf("paid source expiresAt missing: %+v", got.Sources[1])
	}

	// No active paid: the active source with the lowest id wins. The source
	// list itself stays ordered by recency (active first, then lastSeenAt).
	recentWild := f.insertNode(t, testNodeInput{Server: "wild-primary.example.com", DisplayName: "Wild primary"})
	f.insertSighting(t, f.tenantID, wildID, recentWild, true, now)
	f.insertSighting(t, f.tenantID, oldID, recentWild, true, now.Add(-time.Hour))
	f.insertSighting(t, f.tenantID, paidID, recentWild, false, now.Add(1*time.Minute))
	got = decodeNodeResponse(t, f.do(t, http.MethodGet, "/api/v1/nodes/"+recentWild, f.tenantID, ""))
	if got.PrimarySource == nil || got.PrimarySource.ID != wildID {
		t.Fatalf("active wild primary = %+v", got.PrimarySource)
	}
	if len(got.Sources) != 3 || !got.Sources[0].Active || got.Sources[2].Active {
		t.Fatalf("active-first ordering = %+v", got.Sources)
	}

	// Nothing active: paid still wins over a more recently seen inactive wild.
	paidInactive := f.insertNode(t, testNodeInput{Server: "paid-inactive.example.com", DisplayName: "Paid inactive"})
	f.insertSighting(t, f.tenantID, paidID, paidInactive, false, now.Add(-time.Hour))
	f.insertSighting(t, f.tenantID, wildID, paidInactive, false, now)
	got = decodeNodeResponse(t, f.do(t, http.MethodGet, "/api/v1/nodes/"+paidInactive, f.tenantID, ""))
	if got.PrimarySource == nil || got.PrimarySource.ID != paidID {
		t.Fatalf("inactive paid primary = %+v", got.PrimarySource)
	}
	if len(got.Sources) != 2 || got.Sources[0].ID != wildID {
		t.Fatalf("inactive ordering = %+v", got.Sources)
	}

	// No sources at all: empty array, explicit null primary.
	emptyID := f.insertNode(t, testNodeInput{Server: "empty.example.com", DisplayName: "Empty"})
	empty := decodeNodeResponse(t, f.do(t, http.MethodGet, "/api/v1/nodes/"+emptyID, f.tenantID, ""))
	if empty.Sources == nil || len(empty.Sources) != 0 {
		t.Fatalf("empty sources = %#v", empty.Sources)
	}
	if empty.PrimarySource != nil {
		t.Fatalf("empty primary = %+v", empty.PrimarySource)
	}
}

func TestNodeListProjectionHTTPIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()

	now := time.Now().UTC().Truncate(time.Second)
	sourceID := f.insertSource(t, f.tenantID, "List source", "manual",
		store.SourceCategoryPaidSubscription, nil)
	newestID := f.insertNode(t, testNodeInput{
		Server: "newest.example.com", DisplayName: "Newest", LastSeenAt: now,
		Category:  store.SourceCategoryPaidSubscription,
		TagKeys:   []string{"proto:vless"},
		Transport: `{"type":"tcp"}`,
		Security:  `{"type":"tls","sni":"newest.example.com"}`,
		Mux:       `{"enabled":true,"protocol":"smux"}`,
	})
	f.insertSighting(t, f.tenantID, sourceID, newestID, true, now)
	latency := 31
	asn := 64501
	f.insertProbe(t, f.tenantID, newestID, 2, true, now.Add(-time.Minute),
		&latency, nil, "SG", "residential", &asn, "198.51.100.9")
	f.insertSchedule(t, f.tenantID, newestID, now.Add(2*time.Minute), 0)
	f.insertInspection(t, f.tenantID, newestID,
		`{"geolocation":{"status":"ok","data":{"city":"Singapore","region":"Central"}}}`, now.Add(-time.Hour))
	f.insertTag(t, f.tenantID, newestID, "proto:vless", "system", nil)

	middleID := f.insertNode(t, testNodeInput{
		Server: "middle.example.com", DisplayName: "Middle", LastSeenAt: now.Add(-time.Hour),
	})
	// An inactive sighting must not satisfy src:.
	f.insertSighting(t, f.tenantID, sourceID, middleID, false, now.Add(-time.Hour))

	oldestID := f.insertNode(t, testNodeInput{
		Server: "oldest.example.com", DisplayName: "Oldest", LastSeenAt: now.Add(-2 * time.Hour),
	})
	staleID := f.insertNode(t, testNodeInput{
		Server: "stale-inspection.example.com", DisplayName: "Stale inspection", LastSeenAt: now.Add(-3 * time.Hour),
	})
	staleInspectionID := f.insertInspection(t, f.tenantID, staleID,
		`{"geolocation":{"status":"ok","data":{"city":"OldCity","region":"OldRegion"}}}`, now.Add(-15*24*time.Hour))

	var page struct {
		Nodes      []nodeResponse `json:"nodes"`
		NextCursor string         `json:"nextCursor"`
	}
	rec := f.do(t, http.MethodGet, "/api/v1/nodes?limit=2", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Nodes) != 2 || page.Nodes[0].ID != newestID || page.Nodes[1].ID != middleID {
		t.Fatalf("page 1 = %+v", page.Nodes)
	}
	if page.NextCursor == "" {
		t.Fatal("page 1 cursor missing")
	}
	firstCursor := page.NextCursor
	first := page.Nodes[0]
	if first.Transport.Type != "tcp" || first.Security.Type != "tls" ||
		!first.Mux.Enabled || len(first.Sources) != 1 || first.PrimarySource == nil ||
		first.IPType != "residential" || first.ASN == nil || *first.ASN != 64501 ||
		first.City != "Singapore" || first.Region != "Central" ||
		first.ConsecutiveFailures == nil || *first.ConsecutiveFailures != 0 ||
		first.NextProbeAt == "" || len(first.TagDetails) != 1 || first.TagDetails[0].Origin != "system" {
		t.Fatalf("page 1 projection = %+v", first)
	}

	page = struct {
		Nodes      []nodeResponse `json:"nodes"`
		NextCursor string         `json:"nextCursor"`
	}{}
	rec = f.do(t, http.MethodGet, "/api/v1/nodes?limit=2&cursor="+url.QueryEscape(firstCursor), f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("page 2 = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Nodes) != 2 || page.Nodes[0].ID != oldestID || page.Nodes[1].ID != staleID {
		t.Fatalf("page 2 = %+v", page.Nodes)
	}
	if page.NextCursor != "" {
		t.Fatalf("page 2 cursor = %q, want empty", page.NextCursor)
	}

	// No data: slices are [] and optional aggregate fields are absent. middleID
	// deliberately has one inactive sighting, so use a node with no relations.
	detail := decodeNodeResponse(t, f.do(t, http.MethodGet, "/api/v1/nodes/"+oldestID, f.tenantID, ""))
	if detail.TagDetails == nil || len(detail.TagDetails) != 0 {
		t.Fatalf("tagDetails = %#v", detail.TagDetails)
	}
	if detail.Sources == nil || len(detail.Sources) != 0 || detail.PrimarySource != nil {
		t.Fatalf("sources = %#v primary=%+v", detail.Sources, detail.PrimarySource)
	}
	if detail.IPType != "" || detail.ASN != nil || detail.City != "" || detail.Region != "" ||
		detail.ConsecutiveFailures != nil || detail.NextProbeAt != "" || detail.LastSuccessAt != "" {
		t.Fatalf("empty aggregates = %+v", detail)
	}

	// D-047 keeps the singleton inspection for the life of the node, so a
	// report older than 14 days is still projected.
	stale := decodeNodeResponse(t, f.do(t, http.MethodGet, "/api/v1/nodes/"+staleID, f.tenantID, ""))
	if stale.City != "OldCity" || stale.Region != "OldRegion" || stale.LastInspectionID != staleInspectionID {
		t.Fatalf("long-retained inspection missing = %+v", stale)
	}

	// List and detail share the same projection.
	single := decodeNodeResponse(t, f.do(t, http.MethodGet, "/api/v1/nodes/"+newestID, f.tenantID, ""))
	if !reflect.DeepEqual(first, single) {
		t.Fatalf("list/detail mismatch:\nlist=%+v\ndetail=%+v", first, single)
	}

	// Batch 1 query language still works through the refactored page query.
	rec = f.do(t, http.MethodGet, "/api/v1/nodes?q=srccat:paid_subscription", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("srccat query = %d: %s", rec.Code, rec.Body.String())
	}
	var byCategory struct {
		Nodes []nodeResponse `json:"nodes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &byCategory); err != nil {
		t.Fatal(err)
	}
	if len(byCategory.Nodes) != 1 || byCategory.Nodes[0].ID != newestID {
		t.Fatalf("srccat nodes = %+v", byCategory.Nodes)
	}
	rec = f.do(t, http.MethodGet, "/api/v1/nodes?q=src:"+sourceID, f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("src query = %d: %s", rec.Code, rec.Body.String())
	}
	byCategory.Nodes = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &byCategory); err != nil {
		t.Fatal(err)
	}
	if len(byCategory.Nodes) != 1 || byCategory.Nodes[0].ID != newestID {
		t.Fatalf("src nodes = %+v", byCategory.Nodes)
	}
}

// TestNodeUnlockProjectionUsesMaintainedMetricIntegration pins the P2-A
// projection contract: whenever a maintained unlock rank exists, the API
// projects its granted/status (and total when known) instead of the newest
// inspection row. That keeps the list order, the response values and the export
// row values in agreement even when the newest inspection report has no
// ai_unlock result or the maintained total is unknown. Nodes without a
// maintained rank keep the old inspection projection.
func TestNodeUnlockProjectionUsesMaintainedMetricIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()

	now := time.Now().UTC().Truncate(time.Second)
	type unlockSpec struct {
		granted int
		total   int
		rank    int
		server  string
	}
	specs := map[string]unlockSpec{
		"granted": {8, 8, 0, "unlock-granted.example.com"},
		"partial": {3, 8, 1, "unlock-partial.example.com"},
		"blocked": {0, 5, 2, "unlock-blocked.example.com"},
	}
	ids := make(map[string]string, len(specs))
	for name, spec := range specs {
		granted, total, rank := spec.granted, spec.total, spec.rank
		id := f.insertNode(t, testNodeInput{
			Server:              spec.server,
			DisplayName:         "unlock " + name,
			MetricUnlockGranted: &granted,
			MetricUnlockTotal:   &total,
			MetricUnlockRank:    &rank,
		})
		ids[name] = id
		// The newest inspection row deliberately lacks ai_unlock. The old
		// projection would render "—" even while the metric ranks the node.
		f.insertInspection(t, f.tenantID, id,
			`{"ip_properties":{"status":"ok","data":{"ip":"203.0.113.10"}}}`,
			now.Add(-time.Minute))
	}
	nullID := f.insertNode(t, testNodeInput{
		Server: "unlock-null.example.com", DisplayName: "unlock null",
	})

	wantUnlock := []string{ids["granted"], ids["partial"], ids["blocked"], nullID}
	rec := f.do(t, http.MethodGet, "/api/v1/nodes?sort=unlock&dir=asc&limit=50", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("unlock list = %d: %s", rec.Code, rec.Body.String())
	}
	page := decodeNodeListPage(t, rec.Body.Bytes())
	if len(page.Nodes) != len(wantUnlock) {
		t.Fatalf("unlock list nodes = %d, want %d: %+v", len(page.Nodes), len(wantUnlock), page.Nodes)
	}
	for i, want := range wantUnlock {
		if page.Nodes[i].ID != want {
			t.Fatalf("unlock order[%d] = %s, want %s", i, page.Nodes[i].ID, want)
		}
	}
	type projection struct {
		status  string
		granted *int
		total   *int
	}
	wantProjection := map[string]projection{
		ids["granted"]: {status: "granted", granted: nodeListIntPtr(8), total: nodeListIntPtr(8)},
		ids["partial"]: {status: "partial", granted: nodeListIntPtr(3), total: nodeListIntPtr(8)},
		ids["blocked"]: {status: "blocked", granted: nodeListIntPtr(0), total: nodeListIntPtr(5)},
		nullID:         {status: ""},
	}
	for _, node := range page.Nodes {
		want := wantProjection[node.ID]
		if node.InspectionUnlockStatus != want.status {
			t.Fatalf("node %s inspectionUnlockStatus = %q, want %q", node.ID, node.InspectionUnlockStatus, want.status)
		}
		if !intPtrEqual(node.InspectionGranted, want.granted) || !intPtrEqual(node.InspectionTotal, want.total) {
			t.Fatalf("node %s inspection counts = %v/%v, want %v/%v",
				node.ID, ptrValue(node.InspectionGranted), ptrValue(node.InspectionTotal),
				ptrValue(want.granted), ptrValue(want.total))
		}
		// Detection semantics stay independent: only an inspection projection
		// must not fabricate a detection unlock status.
		if node.ID != nullID && node.UnlockStatus != "" {
			t.Fatalf("node %s unlockStatus = %q, want empty (detection unchanged)", node.ID, node.UnlockStatus)
		}
	}

	// unlock_count orders by metric_unlock_granted, not by the inspection row.
	rec = f.do(t, http.MethodGet, "/api/v1/nodes?sort=unlock_count&dir=desc&limit=50", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("unlock_count list = %d: %s", rec.Code, rec.Body.String())
	}
	countPage := decodeNodeListPage(t, rec.Body.Bytes())
	wantCount := []string{ids["granted"], ids["partial"], ids["blocked"], nullID}
	for i, want := range wantCount {
		if countPage.Nodes[i].ID != want {
			t.Fatalf("unlock_count order[%d] = %s, want %s", i, countPage.Nodes[i].ID, want)
		}
	}

	// Fallback coverage: no maintained rank keeps the latest inspection
	// projection. A maintained rank with an unknown total still wins: it must
	// project the same granted/status the server sorts by instead of an
	// unrelated newest inspection row.
	fallbackID := f.insertNode(t, testNodeInput{Server: "unlock-fallback.example.com"})
	f.insertInspection(t, f.tenantID, fallbackID,
		`{"ai_unlock":{"status":"ok","data":{"granted":2,"total":5}}}`, now.Add(-time.Minute))
	rec = f.do(t, http.MethodGet, "/api/v1/nodes/"+fallbackID, f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("fallback get = %d: %s", rec.Code, rec.Body.String())
	}
	fallback := decodeNodeResponse(t, rec)
	if fallback.InspectionUnlockStatus != "partial" ||
		!intPtrEqual(fallback.InspectionGranted, nodeListIntPtr(2)) ||
		!intPtrEqual(fallback.InspectionTotal, nodeListIntPtr(5)) {
		t.Fatalf("fallback projection = %+v", fallback)
	}

	incompleteGranted, incompleteRank := 7, 0
	incompleteID := f.insertNode(t, testNodeInput{
		Server:              "unlock-incomplete.example.com",
		MetricUnlockGranted: &incompleteGranted,
		MetricUnlockRank:    &incompleteRank,
	})
	f.insertInspection(t, f.tenantID, incompleteID,
		`{"ai_unlock":{"status":"ok","data":{"granted":1,"total":6}}}`, now.Add(-time.Minute))
	rec = f.do(t, http.MethodGet, "/api/v1/nodes/"+incompleteID, f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("incomplete get = %d: %s", rec.Code, rec.Body.String())
	}
	incomplete := decodeNodeResponse(t, rec)
	if incomplete.InspectionUnlockStatus != "granted" ||
		!intPtrEqual(incomplete.InspectionGranted, nodeListIntPtr(7)) ||
		incomplete.InspectionTotal != nil {
		t.Fatalf("incomplete metric projection = %+v", incomplete)
	}

	// The incomplete triple must expose the same granted value the server
	// sorts by. Before the fix it displayed the 1/6 inspection row while
	// unlock_count ranked it by its maintained granted=7.
	rec = f.do(t, http.MethodGet, "/api/v1/nodes?sort=unlock_count&dir=desc&limit=50", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("incomplete unlock_count list = %d: %s", rec.Code, rec.Body.String())
	}
	incompletePage := decodeNodeListPage(t, rec.Body.Bytes())
	if len(incompletePage.Nodes) < 2 ||
		incompletePage.Nodes[0].ID != ids["granted"] ||
		incompletePage.Nodes[1].ID != incompleteID {
		t.Fatalf("incomplete unlock_count order = %+v", incompletePage.Nodes)
	}
	projected := incompletePage.Nodes[1]
	if projected.InspectionUnlockStatus != "granted" ||
		!intPtrEqual(projected.InspectionGranted, nodeListIntPtr(7)) ||
		projected.InspectionTotal != nil {
		t.Fatalf("incomplete list projection = %+v", projected)
	}
}

func intPtrEqual(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func ptrValue(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

func TestNodeProbeQueryHTTPIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()

	okTrue := true
	okFalse := false
	now := time.Now().UTC().Truncate(time.Second)
	okID := f.insertNode(t, testNodeInput{
		Server: "probe-ok.example.com", DisplayName: "Probe OK",
		LastProbeOK: &okTrue, LastProbeAt: &now,
	})
	failID := f.insertNode(t, testNodeInput{
		Server: "probe-fail.example.com", DisplayName: "Probe Fail",
		LastProbeOK: &okFalse, LastProbeAt: &now,
	})
	unkID := f.insertNode(t, testNodeInput{
		Server: "probe-unk.example.com", DisplayName: "Probe Unknown",
	})

	for _, tc := range []struct {
		q      string
		wantID string
	}{
		{"probe:ok", okID},
		{"probe:failed", failID},
		{"probe:unknown", unkID},
		{"reachability:ok", okID},
	} {
		rec := f.do(t, http.MethodGet, "/api/v1/nodes?q="+url.QueryEscape(tc.q), f.tenantID, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET nodes?q=%s = %d: %s", tc.q, rec.Code, rec.Body.String())
		}
		page := decodeNodeListPage(t, rec.Body.Bytes())
		if len(page.Nodes) != 1 || page.Nodes[0].ID != tc.wantID {
			t.Fatalf("GET nodes?q=%s = %+v, want [%s]", tc.q, page.Nodes, tc.wantID)
		}
	}

	rec := f.do(t, http.MethodGet, "/api/v1/nodes?q=probe:bogus", f.tenantID, "")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_query") {
		t.Fatalf("invalid probe token = %d: %s", rec.Code, rec.Body.String())
	}

}
