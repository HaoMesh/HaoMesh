package mihomo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"nodehub/internal/domain"
)

// fakeEngine wires an Engine to an httptest controller and marks it started,
// so no Mihomo process is launched.
func fakeEngine(t *testing.T, handler http.Handler, secret string, concurrency int, requestTimeout time.Duration) (*Engine, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &Engine{
		cfg: Config{
			TestURL:        "http://test.local/generate_204",
			RequestTimeout: requestTimeout,
			Concurrency:    concurrency,
		},
		controllerURL: srv.URL,
		secret:        secret,
		started:       true,
		httpClient:    srv.Client(),
		proxyNames:    map[string]struct{}{},
	}, srv
}

func proxyName(r *http.Request) string {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) >= 3 && parts[0] == "proxies" && parts[2] == "delay" {
		return parts[1]
	}
	return ""
}

func TestProbeSuccessAndFailure(t *testing.T) {
	const secret = "test-secret"
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if got := r.URL.Query().Get("url"); got != "http://test.local/generate_204" {
			t.Errorf("delay url query = %q", got)
		}
		if got := r.URL.Query().Get("timeout"); got != "20" {
			t.Errorf("delay timeout query = %q, want 20", got)
		}
		switch proxyName(r) {
		case "ok-1":
			_ = json.NewEncoder(w).Encode(map[string]int{"delay": 42})
		case "bad-1":
			http.Error(w, "boom password=supersecret", http.StatusBadRequest)
		case "gateway-timeout":
			w.WriteHeader(http.StatusGatewayTimeout)
		case "invalid-body":
			_, _ = w.Write([]byte(`{"foo":1}`))
		case "slow":
			time.Sleep(300 * time.Millisecond)
			_ = json.NewEncoder(w).Encode(map[string]int{"delay": 7})
		default:
			http.NotFound(w, r)
		}
	})
	engine, _ := fakeEngine(t, handler, secret, 4, 20*time.Millisecond)

	targets := []Target{
		{NodeID: "n-ok", Name: "ok-1", Node: &domain.Node{Protocol: "http", Server: "127.0.0.1", Port: 1}},
		{NodeID: "n-bad", Name: "bad-1", Node: &domain.Node{Protocol: "http", Server: "127.0.0.1", Port: 1, Password: "supersecret"}},
		{NodeID: "n-gw", Name: "gateway-timeout"},
		{NodeID: "n-body", Name: "invalid-body"},
		{NodeID: "n-slow", Name: "slow"},
	}
	results, err := engine.Probe(context.Background(), targets)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if len(results) != len(targets) {
		t.Fatalf("got %d results, want %d", len(results), len(targets))
	}

	if !results[0].OK {
		t.Fatalf("ok-1 failed: code=%s msg=%s", results[0].ErrorCode, results[0].ErrorMessage)
	}
	if results[0].LatencyMS == nil || *results[0].LatencyMS != 42 {
		t.Fatalf("ok-1 latency = %v, want 42", results[0].LatencyMS)
	}
	if results[0].NodeID != "n-ok" {
		t.Fatalf("result order changed: first NodeID = %q", results[0].NodeID)
	}
	if results[0].DurationMS < 0 {
		t.Fatalf("duration = %d", results[0].DurationMS)
	}

	if results[1].OK || results[1].ErrorCode != ErrorCodeHTTP {
		t.Fatalf("bad-1 = %+v, want non-OK l1_http_error", results[1])
	}
	if !strings.Contains(results[1].ErrorMessage, "400") {
		t.Fatalf("bad-1 message = %q, want status", results[1].ErrorMessage)
	}
	if strings.Contains(results[1].ErrorMessage, "supersecret") {
		t.Fatalf("credential leaked into error: %q", results[1].ErrorMessage)
	}

	if results[2].OK || results[2].ErrorCode != ErrorCodeTimeout {
		t.Fatalf("gateway-timeout = %+v, want l1_timeout", results[2])
	}
	if results[3].OK || results[3].ErrorCode != ErrorCodeHTTP {
		t.Fatalf("invalid-body = %+v, want l1_http_error", results[3])
	}
	if results[4].OK || results[4].ErrorCode != ErrorCodeTimeout {
		t.Fatalf("slow = %+v, want l1_timeout", results[4])
	}
	for _, r := range results {
		if r.DurationMS < 0 {
			t.Fatalf("%s duration = %d", r.NodeID, r.DurationMS)
		}
	}
}

func TestProbeBoundedConcurrency(t *testing.T) {
	var mu sync.Mutex
	inFlight, maxInFlight, calls := 0, 0, 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		inFlight++
		calls++
		if inFlight > maxInFlight {
			maxInFlight = inFlight
		}
		mu.Unlock()

		time.Sleep(20 * time.Millisecond)

		mu.Lock()
		inFlight--
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]int{"delay": 5})
	})
	const concurrency = 8
	engine, _ := fakeEngine(t, handler, "", concurrency, time.Second)

	targets := make([]Target, 40)
	for i := range targets {
		targets[i] = Target{
			NodeID: "n-" + strconv.Itoa(i),
			Name:   "probe-" + strconv.Itoa(i),
			Node:   &domain.Node{Protocol: "http", Server: "127.0.0.1", Port: 1},
		}
	}
	results, err := engine.Probe(context.Background(), targets)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	for i, r := range results {
		if !r.OK {
			t.Fatalf("target %d failed: %s %s", i, r.ErrorCode, r.ErrorMessage)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != len(targets) {
		t.Fatalf("controller calls = %d, want %d", calls, len(targets))
	}
	if maxInFlight > concurrency {
		t.Fatalf("max in flight = %d, want <= %d", maxInFlight, concurrency)
	}
	if maxInFlight < 2 {
		t.Fatalf("max in flight = %d, expected concurrent work", maxInFlight)
	}
}

func TestProbeContextCancellation(t *testing.T) {
	engine, _ := fakeEngine(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]int{"delay": 5})
	}), "", 2, time.Second)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	results, err := engine.Probe(ctx, []Target{
		{NodeID: "a", Name: "a"},
		{NodeID: "b", Name: "b"},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Probe error = %v, want context.Canceled", err)
	}
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	for _, r := range results {
		if r.OK || r.ErrorCode != ErrorCodeTimeout {
			t.Fatalf("canceled result = %+v", r)
		}
	}
}

func TestProbeBatchSizeCap(t *testing.T) {
	engine := &Engine{cfg: Config{Concurrency: 1, RequestTimeout: time.Second}, started: true}
	_, err := engine.Probe(context.Background(), make([]Target, MaxBatchSize+1))
	if !errors.Is(err, ErrBatchTooLarge) {
		t.Fatalf("Probe error = %v, want ErrBatchTooLarge", err)
	}
}

func TestBuildConfig(t *testing.T) {
	targets := []Target{
		{
			NodeID: "n1",
			Name:   "probe-000001",
			Node: &domain.Node{
				Protocol: "http",
				Server:   "127.0.0.1",
				Port:     8080,
				Username: "user",
				Password: "pass",
			},
		},
		{
			NodeID: "n2",
			Name:   "probe-000002",
			Node:   &domain.Node{Protocol: "vless", Server: "example.com", Port: 443, UUID: "u"},
		},
	}

	data, names, err := buildConfig(targets, "127.0.0.1:9090", 7891, "s3cret")
	if err != nil {
		t.Fatalf("buildConfig: %v", err)
	}
	if len(names) != 2 {
		t.Fatalf("names = %v", names)
	}
	var doc struct {
		MixedPort          int              `yaml:"mixed-port"`
		AllowLan           bool             `yaml:"allow-lan"`
		Mode               string           `yaml:"mode"`
		ExternalController string           `yaml:"external-controller"`
		Secret             string           `yaml:"secret"`
		Proxies            []map[string]any `yaml:"proxies"`
		Rules              []string         `yaml:"rules"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("unmarshal config: %v", err)
	}
	if doc.MixedPort != 7891 || doc.AllowLan || doc.Mode != "rule" {
		t.Fatalf("unexpected config header: %+v", doc)
	}
	if doc.ExternalController != "127.0.0.1:9090" {
		t.Fatalf("external-controller = %q", doc.ExternalController)
	}
	if doc.Secret != "s3cret" {
		t.Fatalf("secret = %q", doc.Secret)
	}
	if len(doc.Proxies) != 2 || doc.Proxies[0]["name"] != "probe-000001" || doc.Proxies[1]["name"] != "probe-000002" {
		t.Fatalf("proxies = %+v", doc.Proxies)
	}
	if len(doc.Rules) != 1 || doc.Rules[0] != "MATCH,DIRECT" {
		t.Fatalf("rules = %v", doc.Rules)
	}
}

func TestBuildConfigRejectsBadTargets(t *testing.T) {
	node := &domain.Node{Protocol: "http", Server: "127.0.0.1", Port: 8080}
	cases := []struct {
		name    string
		targets []Target
		want    string
	}{
		{
			name:    "nil node",
			targets: []Target{{Name: "a"}},
			want:    "nil node",
		},
		{
			name:    "empty name",
			targets: []Target{{Node: node}},
			want:    "empty name",
		},
		{
			name:    "duplicate name",
			targets: []Target{{Name: "dup", Node: node}, {Name: "dup", Node: node}},
			want:    "duplicate proxy name",
		},
		{
			name:    "unsupported protocol",
			targets: []Target{{Name: "a", Node: &domain.Node{Protocol: "wireguard", Server: "x", Port: 1}}},
			want:    "unsupported protocol",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := buildConfig(tc.targets, "127.0.0.1:1", 7891, ""); err == nil {
				t.Fatalf("buildConfig succeeded, want error containing %q", tc.want)
			} else if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("buildConfig error = %q, want %q", err, tc.want)
			}
		})
	}
}

func TestStartMissingBinary(t *testing.T) {
	engine, err := New(Config{Binary: filepath.Join(t.TempDir(), "missing-mihomo")})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer engine.Close()

	err = engine.Start(context.Background())
	if err == nil {
		t.Fatal("Start succeeded with a missing binary")
	}
	if !strings.Contains(err.Error(), ErrorCodeEngineStartFailed) {
		t.Fatalf("Start error = %q, want %s", err, ErrorCodeEngineStartFailed)
	}
}

func TestCloseIdempotent(t *testing.T) {
	engine, err := New(Config{Binary: "mihomo"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := engine.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := engine.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestSanitizeMessageRedactsCredentials(t *testing.T) {
	node := &domain.Node{
		Username: "alice",
		Password: "supersecret",
		UUID:     "uuid-secret",
		Extra:    map[string]string{"plugin-opts": "token=abc"},
	}
	got := sanitizeMessage("failed https://alice:supersecret@example.com/x uuid-secret token=abc", node)
	for _, secret := range []string{"supersecret", "uuid-secret", "token=abc", "alice:"} {
		if strings.Contains(got, secret) {
			t.Fatalf("sanitized message still contains %q: %q", secret, got)
		}
	}
	if !strings.Contains(got, "failed") {
		t.Fatalf("sanitized message lost context: %q", got)
	}
}

// handleTestProxy is a minimal HTTP proxy for the integration test: it accepts
// CONNECT tunnels and answers plain requests with 204.
func handleTestProxy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodConnect {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	dest, err := net.DialTimeout("tcp", r.Host, 5*time.Second)
	if err != nil {
		http.Error(w, "dial failed", http.StatusBadGateway)
		return
	}
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		_ = dest.Close()
		http.Error(w, "hijack unsupported", http.StatusInternalServerError)
		return
	}
	client, _, err := hijacker.Hijack()
	if err != nil {
		_ = dest.Close()
		return
	}
	_, _ = client.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
	var once sync.Once
	closeBoth := func() {
		once.Do(func() {
			_ = client.Close()
			_ = dest.Close()
		})
	}
	go func() {
		_, _ = io.Copy(dest, client)
		closeBoth()
	}()
	go func() {
		_, _ = io.Copy(client, dest)
		closeBoth()
	}()
}

// TestIntegrationProbeLocalHTTPProxy launches the real Mihomo binary when
// MIHOMO_BIN is set and probes a local HTTP proxy target. It is skipped by
// default so the normal test suite never depends on a Mihomo binary.
func TestIntegrationProbeLocalHTTPProxy(t *testing.T) {
	binary := os.Getenv("MIHOMO_BIN")
	if binary == "" {
		t.Skip("set MIHOMO_BIN to run the Mihomo integration test")
	}

	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer targetSrv.Close()

	proxySrv := httptest.NewServer(http.HandlerFunc(handleTestProxy))
	defer proxySrv.Close()

	proxyURL, err := url.Parse(proxySrv.URL)
	if err != nil {
		t.Fatalf("parse proxy URL: %v", err)
	}
	port, err := strconv.Atoi(proxyURL.Port())
	if err != nil {
		t.Fatalf("parse proxy port: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	results, err := ProbeBatch(ctx, Config{
		Binary:         binary,
		TestURL:        targetSrv.URL + "/generate_204",
		StartupTimeout: 20 * time.Second,
		RequestTimeout: 5 * time.Second,
		Concurrency:    1,
	}, []Target{{
		NodeID: "node-local",
		Name:   "probe-local-0001",
		Node:   &domain.Node{Protocol: "http", Server: proxyURL.Hostname(), Port: port},
	}})
	if err != nil {
		t.Fatalf("ProbeBatch: %v", err)
	}
	if len(results) != 1 || !results[0].OK {
		t.Fatalf("unexpected result: %+v", results)
	}
	if results[0].LatencyMS == nil {
		t.Fatalf("latency missing: %+v", results)
	}
}

func TestProbeMalformedControllerResponses(t *testing.T) {
	const secret = "test-secret"
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch proxyName(r) {
		case "malformed-json":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"delay":`))
		case "negative-delay":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"delay":-5}`))
		case "non-json-html":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<html><body>bad gateway</body></html>`))
		case "oversized-502":
			w.WriteHeader(http.StatusBadGateway)
			payload := "\xff\xfeproxy http://alice:topsecret@1.2.3.4/\t\r\n" + strings.Repeat("Z", 1500)
			_, _ = w.Write([]byte(payload))
		case "healthy":
			_ = json.NewEncoder(w).Encode(map[string]int{"delay": 17})
		default:
			http.NotFound(w, r)
		}
	})
	engine, _ := fakeEngine(t, handler, secret, 4, 200*time.Millisecond)

	targets := []Target{
		{NodeID: "n-json", Name: "malformed-json"},
		{NodeID: "n-neg", Name: "negative-delay"},
		{NodeID: "n-html", Name: "non-json-html"},
		{NodeID: "n-502", Name: "oversized-502", Node: &domain.Node{Protocol: "http", Server: "1.2.3.4", Port: 8080, Username: "alice", Password: "topsecret"}},
		{NodeID: "n-ok", Name: "healthy"},
	}
	results, err := engine.Probe(context.Background(), targets)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if len(results) != len(targets) {
		t.Fatalf("got %d results, want %d", len(results), len(targets))
	}

	for _, i := range []int{0, 1, 2} {
		if results[i].OK || results[i].ErrorCode != ErrorCodeHTTP {
			t.Fatalf("result[%d] = %+v, want non-OK %s", i, results[i], ErrorCodeHTTP)
		}
		if results[i].ErrorMessage != "invalid controller response" {
			t.Fatalf("result[%d].ErrorMessage = %q, want invalid controller response", i, results[i].ErrorMessage)
		}
	}

	res502 := results[3]
	if res502.OK || res502.ErrorCode != ErrorCodeHTTP {
		t.Fatalf("oversized-502 = %+v, want non-OK %s", res502, ErrorCodeHTTP)
	}
	if !strings.HasSuffix(res502.ErrorMessage, "...") || len(res502.ErrorMessage) > 303 {
		t.Fatalf("oversized-502 message not truncated cleanly (len=%d): %q", len(res502.ErrorMessage), res502.ErrorMessage)
	}
	if strings.Contains(res502.ErrorMessage, "alice") || strings.Contains(res502.ErrorMessage, "topsecret") {
		t.Fatalf("oversized-502 leaked credentials: %q", res502.ErrorMessage)
	}
	if strings.ContainsAny(res502.ErrorMessage, "\r\n\t") {
		t.Fatalf("oversized-502 retained control chars: %q", res502.ErrorMessage)
	}

	if !results[4].OK || results[4].LatencyMS == nil || *results[4].LatencyMS != 17 {
		t.Fatalf("healthy result = %+v, want OK delay=17", results[4])
	}
}

func startMalformedTCPListener(t *testing.T, onConn func(net.Conn)) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func(c net.Conn) {
				defer wg.Done()
				onConn(c)
			}(conn)
		}
	}()
	t.Cleanup(func() {
		close(done)
		_ = ln.Close()
		wg.Wait()
	})
	_ = done
	return ln.Addr().(*net.TCPAddr).Port
}

func TestIntegrationProbeMalformedProxyIsolation(t *testing.T) {
	binary := os.Getenv("MIHOMO_BIN")
	if binary == "" {
		t.Skip("set MIHOMO_BIN to run the Mihomo integration test")
	}

	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer targetSrv.Close()

	garbagePort := startMalformedTCPListener(t, func(c net.Conn) {
		defer c.Close()
		_, _ = c.Write([]byte{0xff, 0x00, 0xfe, 'B', 'A', 'D', '\r', '\n'})
	})
	eofPort := startMalformedTCPListener(t, func(c net.Conn) {
		_ = c.Close()
	})

	tarpitDone := make(chan struct{})
	tarpitLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("tarpit listen: %v", err)
	}
	var tarpitWG sync.WaitGroup
	tarpitWG.Add(1)
	go func() {
		defer tarpitWG.Done()
		for {
			conn, err := tarpitLn.Accept()
			if err != nil {
				return
			}
			tarpitWG.Add(1)
			go func(c net.Conn) {
				defer tarpitWG.Done()
				defer c.Close()
				<-tarpitDone
			}(conn)
		}
	}()
	t.Cleanup(func() {
		close(tarpitDone)
		_ = tarpitLn.Close()
		tarpitWG.Wait()
	})
	tarpitPort := tarpitLn.Addr().(*net.TCPAddr).Port

	proxySrv := httptest.NewServer(http.HandlerFunc(handleTestProxy))
	defer proxySrv.Close()
	proxyURL, err := url.Parse(proxySrv.URL)
	if err != nil {
		t.Fatalf("parse proxy URL: %v", err)
	}
	healthyPort, err := strconv.Atoi(proxyURL.Port())
	if err != nil {
		t.Fatalf("parse proxy port: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	results, err := ProbeBatch(ctx, Config{
		Binary:         binary,
		TestURL:        targetSrv.URL + "/generate_204",
		StartupTimeout: 20 * time.Second,
		RequestTimeout: 1200 * time.Millisecond,
		Concurrency:    4,
	}, []Target{
		{NodeID: "n-garbage", Name: "proxy-garbage", Node: &domain.Node{Protocol: "http", Server: "127.0.0.1", Port: garbagePort}},
		{NodeID: "n-eof", Name: "proxy-eof", Node: &domain.Node{Protocol: "socks5", Server: "127.0.0.1", Port: eofPort}},
		{NodeID: "n-tarpit", Name: "proxy-tarpit", Node: &domain.Node{Protocol: "http", Server: "127.0.0.1", Port: tarpitPort}},
		{NodeID: "n-healthy", Name: "proxy-healthy", Node: &domain.Node{Protocol: "http", Server: proxyURL.Hostname(), Port: healthyPort}},
	})
	if err != nil {
		t.Fatalf("ProbeBatch: %v", err)
	}
	if len(results) != 4 {
		t.Fatalf("got %d results, want 4", len(results))
	}
	for _, i := range []int{0, 1, 2} {
		if results[i].OK || results[i].ErrorCode == "" || results[i].ErrorMessage == "" {
			t.Fatalf("malformed result[%d] = %+v, want isolated per-target failure", i, results[i])
		}
	}
	if !results[3].OK || results[3].LatencyMS == nil {
		t.Fatalf("healthy proxy was poisoned by malformed batch peers: %+v", results[3])
	}
}
