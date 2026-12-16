package mihomo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"nodehub/internal/domain"
)

func testNode() *domain.Node {
	return &domain.Node{Protocol: "http", Server: "127.0.0.1", Port: 1}
}

// fakeL2Engine wires an Engine to a fake controller and a fake mixed port, so
// no Mihomo process is launched. mutate runs after New has filled defaults and
// before the fake start state is fixed.
func fakeL2Engine(t *testing.T, controllerURL string, controllerClient *http.Client, mixedPort int, secret string, mutate func(*Config)) *Engine {
	t.Helper()
	engine, err := New(Config{Binary: "mihomo"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	engine.controllerURL = controllerURL
	engine.httpClient = controllerClient
	engine.mixedPort = mixedPort
	engine.secret = secret
	if mutate != nil {
		mutate(&engine.cfg)
	}
	engine.started = true
	engine.startedGroup = engine.cfg.ProxyGroupName
	engine.proxyNames = map[string]struct{}{}
	t.Cleanup(func() { _ = engine.Close() })
	return engine
}

func serverPort(t *testing.T, srv *httptest.Server) int {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("parse server port: %v", err)
	}
	return port
}

type selectionRecorder struct {
	mu    sync.Mutex
	names []string
}

func (s *selectionRecorder) add(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.names = append(s.names, name)
}

func (s *selectionRecorder) all() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.names...)
}

func selectionController(t *testing.T, group, secret string, rec *selectionRecorder) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if secret != "" && r.Header.Get("Authorization") != "Bearer "+secret {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPut {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path != "/proxies/"+group {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		rec.add(body.Name)
		w.WriteHeader(http.StatusNoContent)
	})
}

func TestProbeL2ExitInfo(t *testing.T) {
	const secret = "test-secret"
	group := DefaultProxyGroupName
	var rec selectionRecorder
	ctrl := httptest.NewServer(selectionController(t, group, secret, &rec))
	defer ctrl.Close()

	const exitJSON = `{"ip":"198.51.100.7","country":"JP","org":"AS64500 Example Hosting","company":{"type":"hosting"}}`
	mixed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/json" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, exitJSON)
	}))
	defer mixed.Close()

	engine := fakeL2Engine(t, ctrl.URL, ctrl.Client(), serverPort(t, mixed), secret, func(cfg *Config) {
		cfg.ExitURL = "http://exit.test/json"
	})

	results, err := engine.ProbeL2L3(context.Background(), []L2Target{{
		Target: Target{NodeID: "n1", Name: "probe-1", Node: testNode()},
	}})
	if err != nil {
		t.Fatalf("ProbeL2L3: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	got := results[0]
	if !got.OK {
		t.Fatalf("L2 failed: code=%s msg=%s", got.ErrorCode, got.ErrorMessage)
	}
	if got.ExitIP != "198.51.100.7" || got.Country != "JP" {
		t.Fatalf("exit = %q/%q", got.ExitIP, got.Country)
	}
	if got.ASN != 64500 {
		t.Fatalf("asn = %d, want 64500", got.ASN)
	}
	if got.IPType != IPTypeDatacenter {
		t.Fatalf("ip type = %q, want %q", got.IPType, IPTypeDatacenter)
	}
	if got.Org != "AS64500 Example Hosting" {
		t.Fatalf("org = %q", got.Org)
	}
	if got.LatencyMS == nil || *got.LatencyMS < 0 {
		t.Fatalf("latency = %v", got.LatencyMS)
	}
	if got.BytesDown != int64(len(exitJSON)) {
		t.Fatalf("bytes = %d, want %d", got.BytesDown, len(exitJSON))
	}
	if got.Speed != nil {
		t.Fatalf("speed = %+v, want nil when L3 is disabled", got.Speed)
	}
	if selected := rec.all(); len(selected) != 1 || selected[0] != "probe-1" {
		t.Fatalf("selections = %v, want [probe-1]", selected)
	}
}

func TestProbeL2ParseErrors(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"invalid json", `{"ip":`},
		{"missing ip", `{"country":"US"}`},
		{"invalid ip", `{"ip":"not-an-ip"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var rec selectionRecorder
			ctrl := httptest.NewServer(selectionController(t, DefaultProxyGroupName, "", &rec))
			defer ctrl.Close()
			mixed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, tc.body)
			}))
			defer mixed.Close()

			engine := fakeL2Engine(t, ctrl.URL, ctrl.Client(), serverPort(t, mixed), "", func(cfg *Config) {
				cfg.ExitURL = "http://exit.test/json"
			})
			results, err := engine.ProbeL2L3(context.Background(), []L2Target{{
				Target: Target{NodeID: "n1", Name: "probe-1", Node: testNode()},
			}})
			if err != nil {
				t.Fatalf("ProbeL2L3: %v", err)
			}
			if results[0].OK || results[0].ErrorCode != ErrorCodeL2Parse {
				t.Fatalf("result = %+v, want l2_parse_error", results[0])
			}
		})
	}
}

func TestInferIPTypeUsesOnlyExplicitData(t *testing.T) {
	// A country code must never imply a type.
	info, err := parseExitInfo([]byte(`{"ip":"1.2.3.4","country":"JP"}`))
	if err != nil {
		t.Fatalf("parseExitInfo: %v", err)
	}
	if info.ipType != "" {
		t.Fatalf("ip type = %q, want empty", info.ipType)
	}

	cases := []struct {
		name string
		body string
		want string
	}{
		{"company hosting", `{"ip":"1.2.3.4","company":{"type":"hosting"}}`, IPTypeDatacenter},
		{"usage residential", `{"ip":"1.2.3.4","usage_type":"residential"}`, IPTypeResidential},
		{"explicit mobile", `{"ip":"1.2.3.4","ip_type":"mobile"}`, IPTypeMobile},
		{"is mobile", `{"ip":"1.2.3.4","is_mobile":true}`, IPTypeMobile},
		{"isp is ambiguous", `{"ip":"1.2.3.4","company":{"type":"isp"}}`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			info, err := parseExitInfo([]byte(tc.body))
			if err != nil {
				t.Fatalf("parseExitInfo: %v", err)
			}
			if info.ipType != tc.want {
				t.Fatalf("ip type = %q, want %q", info.ipType, tc.want)
			}
		})
	}
}

func TestParseASNVariants(t *testing.T) {
	cases := []struct {
		body string
		want int
	}{
		{`{"ip":"1.2.3.4","asn":15169}`, 15169},
		{`{"ip":"1.2.3.4","asn":"AS15169"}`, 15169},
		{`{"ip":"1.2.3.4","asn":{"asn":15169}}`, 15169},
		{`{"ip":"1.2.3.4","org":"AS13335 Cloudflare"}`, 13335},
		{`{"ip":"1.2.3.4","org":"no asn here"}`, 0},
	}
	for _, tc := range cases {
		info, err := parseExitInfo([]byte(tc.body))
		if err != nil {
			t.Fatalf("parseExitInfo(%s): %v", tc.body, err)
		}
		if info.asn != tc.want {
			t.Fatalf("asn(%s) = %d, want %d", tc.body, info.asn, tc.want)
		}
	}
}

func TestProbeL2HTTPErrorRedactsCredentials(t *testing.T) {
	var rec selectionRecorder
	ctrl := httptest.NewServer(selectionController(t, DefaultProxyGroupName, "", &rec))
	defer ctrl.Close()
	mixed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom supersecret", http.StatusInternalServerError)
	}))
	defer mixed.Close()

	node := testNode()
	node.Password = "supersecret"
	engine := fakeL2Engine(t, ctrl.URL, ctrl.Client(), serverPort(t, mixed), "", func(cfg *Config) {
		cfg.ExitURL = "http://exit.test/json"
	})
	results, err := engine.ProbeL2L3(context.Background(), []L2Target{{
		Target: Target{NodeID: "n1", Name: "probe-1", Node: node},
	}})
	if err != nil {
		t.Fatalf("ProbeL2L3: %v", err)
	}
	got := results[0]
	if got.OK || got.ErrorCode != ErrorCodeL2HTTP {
		t.Fatalf("result = %+v, want l2_http_error", got)
	}
	if !strings.Contains(got.ErrorMessage, "500") {
		t.Fatalf("message = %q, want status", got.ErrorMessage)
	}
	if strings.Contains(got.ErrorMessage, "supersecret") {
		t.Fatalf("credential leaked into error: %q", got.ErrorMessage)
	}
}

func TestProbeL2Timeout(t *testing.T) {
	var rec selectionRecorder
	ctrl := httptest.NewServer(selectionController(t, DefaultProxyGroupName, "", &rec))
	defer ctrl.Close()
	mixed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		_, _ = io.WriteString(w, `{"ip":"1.2.3.4"}`)
	}))
	defer mixed.Close()

	engine := fakeL2Engine(t, ctrl.URL, ctrl.Client(), serverPort(t, mixed), "", func(cfg *Config) {
		cfg.ExitURL = "http://exit.test/json"
		cfg.L2Timeout = 20 * time.Millisecond
	})
	results, err := engine.ProbeL2L3(context.Background(), []L2Target{{
		Target: Target{NodeID: "n1", Name: "probe-1", Node: testNode()},
	}})
	if err != nil {
		t.Fatalf("ProbeL2L3: %v", err)
	}
	if results[0].OK || results[0].ErrorCode != ErrorCodeL2Timeout {
		t.Fatalf("result = %+v, want l2_timeout", results[0])
	}
}

func TestProbeL3ThroughputAndByteCap(t *testing.T) {
	var rec selectionRecorder
	ctrl := httptest.NewServer(selectionController(t, DefaultProxyGroupName, "", &rec))
	defer ctrl.Close()

	payload := strings.Repeat("x", 100_000)
	mixed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/json":
			_, _ = io.WriteString(w, `{"ip":"203.0.113.9","country":"US","org":"AS64500 Example"}`)
		case "/down":
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			_, _ = io.WriteString(w, payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer mixed.Close()

	engine := fakeL2Engine(t, ctrl.URL, ctrl.Client(), serverPort(t, mixed), "", func(cfg *Config) {
		cfg.ExitURL = "http://exit.test/json"
		cfg.SpeedURL = "http://speed.test/down"
		cfg.L3Enabled = true
		cfg.SpeedBytes = 1000
		cfg.MaxSpeedBytes = 5000
		cfg.L3Timeout = 5 * time.Second
	})

	results, err := engine.ProbeL2L3(context.Background(), []L2Target{{
		Target: Target{NodeID: "n1", Name: "probe-1", Node: testNode()},
	}})
	if err != nil {
		t.Fatalf("ProbeL2L3: %v", err)
	}
	got := results[0]
	if !got.OK {
		t.Fatalf("L2 failed: %s %s", got.ErrorCode, got.ErrorMessage)
	}
	if got.Speed == nil {
		t.Fatal("speed result is nil")
	}
	speed := got.Speed
	if !speed.OK {
		t.Fatalf("L3 failed: %s %s", speed.ErrorCode, speed.ErrorMessage)
	}
	if speed.BytesDown != 1000 {
		t.Fatalf("bytes = %d, want cap 1000", speed.BytesDown)
	}
	if !speed.Capped {
		t.Fatal("capped = false, want true")
	}
	if speed.ThroughputBPS == nil || *speed.ThroughputBPS <= 0 {
		t.Fatalf("throughput = %v", speed.ThroughputBPS)
	}
	if speed.TTFBMS == nil {
		t.Fatal("ttfb is nil")
	}
	if speed.DurationMS < 0 {
		t.Fatalf("duration = %d", speed.DurationMS)
	}
}

func TestProbeL3DisabledAndSkipped(t *testing.T) {
	t.Run("disabled", func(t *testing.T) {
		var rec selectionRecorder
		ctrl := httptest.NewServer(selectionController(t, DefaultProxyGroupName, "", &rec))
		defer ctrl.Close()
		speedCalls := 0
		mixed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/down" {
				speedCalls++
			}
			_, _ = io.WriteString(w, `{"ip":"203.0.113.9"}`)
		}))
		defer mixed.Close()

		engine := fakeL2Engine(t, ctrl.URL, ctrl.Client(), serverPort(t, mixed), "", func(cfg *Config) {
			cfg.ExitURL = "http://exit.test/json"
			cfg.SpeedURL = "http://speed.test/down"
			cfg.L3Enabled = false
		})
		results, err := engine.ProbeL2L3(context.Background(), []L2Target{{
			Target: Target{NodeID: "n1", Name: "probe-1", Node: testNode()},
		}})
		if err != nil {
			t.Fatalf("ProbeL2L3: %v", err)
		}
		if results[0].Speed != nil {
			t.Fatalf("speed = %+v, want nil", results[0].Speed)
		}
		if speedCalls != 0 {
			t.Fatalf("speed calls = %d, want 0", speedCalls)
		}
	})

	t.Run("skipped per target", func(t *testing.T) {
		var rec selectionRecorder
		ctrl := httptest.NewServer(selectionController(t, DefaultProxyGroupName, "", &rec))
		defer ctrl.Close()
		speedCalls := 0
		mixed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/down" {
				speedCalls++
			}
			_, _ = io.WriteString(w, `{"ip":"203.0.113.9"}`)
		}))
		defer mixed.Close()

		engine := fakeL2Engine(t, ctrl.URL, ctrl.Client(), serverPort(t, mixed), "", func(cfg *Config) {
			cfg.ExitURL = "http://exit.test/json"
			cfg.SpeedURL = "http://speed.test/down"
			cfg.L3Enabled = true
		})
		results, err := engine.ProbeL2L3(context.Background(), []L2Target{{
			Target:        Target{NodeID: "n1", Name: "probe-1", Node: testNode()},
			SkipSpeedtest: true,
		}})
		if err != nil {
			t.Fatalf("ProbeL2L3: %v", err)
		}
		if results[0].Speed == nil || !results[0].Speed.Skipped {
			t.Fatalf("speed = %+v, want skipped", results[0].Speed)
		}
		if speedCalls != 0 {
			t.Fatalf("speed calls = %d, want 0", speedCalls)
		}
	})
}

func TestProbeL2GroupSwitchingOrder(t *testing.T) {
	var rec selectionRecorder
	ctrl := httptest.NewServer(selectionController(t, DefaultProxyGroupName, "", &rec))
	defer ctrl.Close()
	mixed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ip":"203.0.113.9","country":"US"}`)
	}))
	defer mixed.Close()

	engine := fakeL2Engine(t, ctrl.URL, ctrl.Client(), serverPort(t, mixed), "", func(cfg *Config) {
		cfg.ExitURL = "http://exit.test/json"
	})
	targets := []L2Target{
		{Target: Target{NodeID: "a", Name: "alpha", Node: testNode()}},
		{Target: Target{NodeID: "b", Name: "bravo", Node: testNode()}},
		{Target: Target{NodeID: "c", Name: "charlie", Node: testNode()}},
	}
	results, err := engine.ProbeL2L3(context.Background(), targets)
	if err != nil {
		t.Fatalf("ProbeL2L3: %v", err)
	}
	for i, r := range results {
		if !r.OK {
			t.Fatalf("target %d failed: %s %s", i, r.ErrorCode, r.ErrorMessage)
		}
	}
	selected := rec.all()
	want := []string{"alpha", "bravo", "charlie"}
	if len(selected) != len(want) {
		t.Fatalf("selections = %v, want %v", selected, want)
	}
	for i := range want {
		if selected[i] != want[i] {
			t.Fatalf("selections = %v, want %v", selected, want)
		}
	}
}

func TestProbeL2ControllerAuthAndUnreachable(t *testing.T) {
	t.Run("wrong secret", func(t *testing.T) {
		var rec selectionRecorder
		ctrl := httptest.NewServer(selectionController(t, DefaultProxyGroupName, "right-secret", &rec))
		defer ctrl.Close()
		mixed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"ip":"203.0.113.9"}`)
		}))
		defer mixed.Close()

		engine := fakeL2Engine(t, ctrl.URL, ctrl.Client(), serverPort(t, mixed), "wrong-secret", func(cfg *Config) {
			cfg.ExitURL = "http://exit.test/json"
		})
		results, err := engine.ProbeL2L3(context.Background(), []L2Target{{
			Target: Target{NodeID: "n1", Name: "probe-1", Node: testNode()},
		}})
		if err != nil {
			t.Fatalf("ProbeL2L3: %v", err)
		}
		if results[0].OK || results[0].ErrorCode != ErrorCodeL2HTTP {
			t.Fatalf("result = %+v, want l2_http_error for 401", results[0])
		}
	})

	t.Run("unreachable controller", func(t *testing.T) {
		ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		deadURL := ctrl.URL
		ctrl.Close()

		engine := fakeL2Engine(t, deadURL, http.DefaultClient, 1, "", func(cfg *Config) {
			cfg.ExitURL = "http://exit.test/json"
			cfg.L2Timeout = time.Second
		})
		results, err := engine.ProbeL2L3(context.Background(), []L2Target{{
			Target: Target{NodeID: "n1", Name: "probe-1", Node: testNode()},
		}})
		if err != nil {
			t.Fatalf("ProbeL2L3: %v", err)
		}
		if results[0].OK || results[0].ErrorCode != ErrorCodeControllerUnreachable {
			t.Fatalf("result = %+v, want controller_unreachable", results[0])
		}
	})
}

func TestProbeL2RequiresMatchingGroup(t *testing.T) {
	engine := fakeL2Engine(t, "http://127.0.0.1:1", http.DefaultClient, 1, "", nil)
	engine.startedGroup = "some-other-group"
	_, err := engine.ProbeL2L3(context.Background(), []L2Target{{
		Target: Target{NodeID: "n1", Name: "probe-1", Node: testNode()},
	}})
	if !errors.Is(err, ErrGroupMismatch) {
		t.Fatalf("ProbeL2L3 error = %v, want ErrGroupMismatch", err)
	}
}

func TestProbeL2EmptyAndOversizedBatch(t *testing.T) {
	engine := fakeL2Engine(t, "http://127.0.0.1:1", http.DefaultClient, 1, "", nil)
	results, err := engine.ProbeL2L3(context.Background(), nil)
	if err != nil || len(results) != 0 {
		t.Fatalf("empty batch = %v, %v", results, err)
	}
	_, err = engine.ProbeL2L3(context.Background(), make([]L2Target, MaxBatchSize+1))
	if !errors.Is(err, ErrBatchTooLarge) {
		t.Fatalf("oversized batch error = %v, want ErrBatchTooLarge", err)
	}
}

func TestBuildConfigWithGroup(t *testing.T) {
	targets := []Target{
		{Name: "probe-1", Node: testNode()},
		{Name: "probe-2", Node: testNode()},
	}
	data, _, err := buildConfigWithGroup(targets, "127.0.0.1:9090", 7891, "s3cret", "nodehub-probe")
	if err != nil {
		t.Fatalf("buildConfigWithGroup: %v", err)
	}
	var doc struct {
		ProxyGroups []map[string]any `yaml:"proxy-groups"`
		Rules       []string         `yaml:"rules"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(doc.ProxyGroups) != 1 {
		t.Fatalf("proxy-groups = %+v", doc.ProxyGroups)
	}
	group := doc.ProxyGroups[0]
	if group["name"] != "nodehub-probe" || group["type"] != "select" {
		t.Fatalf("group = %+v", group)
	}
	proxies, ok := group["proxies"].([]any)
	if !ok || len(proxies) != 2 || proxies[0] != "probe-1" || proxies[1] != "probe-2" {
		t.Fatalf("group proxies = %+v", group["proxies"])
	}
	if len(doc.Rules) != 1 || doc.Rules[0] != "MATCH,nodehub-probe" {
		t.Fatalf("rules = %v", doc.Rules)
	}
}

func TestBuildConfigWithoutGroupUnchanged(t *testing.T) {
	targets := []Target{{Name: "probe-1", Node: testNode()}}
	data, _, err := buildConfig(targets, "127.0.0.1:9090", 7891, "")
	if err != nil {
		t.Fatalf("buildConfig: %v", err)
	}
	var doc struct {
		ProxyGroups []map[string]any `yaml:"proxy-groups"`
		Rules       []string         `yaml:"rules"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(doc.ProxyGroups) != 0 {
		t.Fatalf("proxy-groups = %+v, want none", doc.ProxyGroups)
	}
	if len(doc.Rules) != 1 || doc.Rules[0] != "MATCH,DIRECT" {
		t.Fatalf("rules = %v", doc.Rules)
	}
}

func TestBuildConfigWithGroupRejectsCollision(t *testing.T) {
	targets := []Target{{Name: "dup", Node: testNode()}}
	if _, _, err := buildConfigWithGroup(targets, "127.0.0.1:1", 1, "", "dup"); err == nil {
		t.Fatal("buildConfigWithGroup succeeded with colliding group name")
	}
}

// forwardProxy forwards absolute-form HTTP requests and tunnels CONNECT. It
// stands in for the target HTTP proxy in the optional integration test.
var forwardTransport = &http.Transport{Proxy: nil}

func handleForwardProxy(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		handleTestProxy(w, r)
		return
	}
	outReq := r.Clone(r.Context())
	outReq.RequestURI = ""
	outReq.Header = r.Header.Clone()
	outReq.Header.Del("Proxy-Connection")
	if outReq.URL.Scheme == "" {
		outReq.URL.Scheme = "http"
	}
	if outReq.URL.Host == "" {
		outReq.URL.Host = r.Host
	}
	resp, err := forwardTransport.RoundTrip(outReq)
	if err != nil {
		http.Error(w, "proxy error: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for key, values := range resp.Header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// TestIntegrationL2L3LocalHTTPProxy launches the real Mihomo binary when
// MIHOMO_BIN is set, selects a local HTTP proxy target through the mixed port
// and fetches the exit document and speed payload. Set MIHOMO_BIN to the
// v1.19.34 build (e.g. the local bin/engines/mihomo.exe).
func TestIntegrationL2L3LocalHTTPProxy(t *testing.T) {
	binary := os.Getenv("MIHOMO_BIN")
	if binary == "" {
		t.Skip("set MIHOMO_BIN to run the Mihomo L2/L3 integration test")
	}

	const exitJSON = `{"ip":"198.51.100.7","country":"JP","org":"AS64500 Example"}`
	payload := strings.Repeat("s", 64<<10)
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, exitJSON)
		case "/down":
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			_, _ = io.WriteString(w, payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer targetSrv.Close()

	proxySrv := httptest.NewServer(http.HandlerFunc(handleForwardProxy))
	defer proxySrv.Close()
	proxyURL, err := url.Parse(proxySrv.URL)
	if err != nil {
		t.Fatalf("parse proxy URL: %v", err)
	}
	proxyPort, err := strconv.Atoi(proxyURL.Port())
	if err != nil {
		t.Fatalf("parse proxy port: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	results, err := ProbeL2L3Batch(ctx, Config{
		Binary:         binary,
		ExitURL:        targetSrv.URL + "/json",
		SpeedURL:       targetSrv.URL + "/down",
		SpeedBytes:     64 << 10,
		MaxSpeedBytes:  1 << 20,
		L2Timeout:      10 * time.Second,
		L3Timeout:      15 * time.Second,
		L3Enabled:      true,
		StartupTimeout: 20 * time.Second,
	}, []L2Target{{
		Target: Target{
			NodeID: "node-local",
			Name:   "probe-l2-0001",
			Node:   &domain.Node{Protocol: "http", Server: proxyURL.Hostname(), Port: proxyPort},
		},
	}})
	if err != nil {
		t.Fatalf("ProbeL2L3Batch: %v", err)
	}
	if len(results) != 1 || !results[0].OK {
		t.Fatalf("unexpected result: %+v", results)
	}
	if results[0].ExitIP != "198.51.100.7" || results[0].Country != "JP" {
		t.Fatalf("exit = %q/%q", results[0].ExitIP, results[0].Country)
	}
	if results[0].Speed == nil || !results[0].Speed.OK {
		t.Fatalf("speed result: %+v", results[0].Speed)
	}
	if results[0].Speed.BytesDown != int64(len(payload)) {
		t.Fatalf("speed bytes = %d, want %d", results[0].Speed.BytesDown, len(payload))
	}
}
