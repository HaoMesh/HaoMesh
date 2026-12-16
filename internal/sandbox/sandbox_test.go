package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"nodehub/internal/domain"
	"nodehub/internal/engine/mihomo"
	"nodehub/internal/netguard"
)

const testToken = "test-token-0123456789"

func newTestServer(t *testing.T, probe ProbeFunc) *Server {
	t.Helper()
	srv, err := NewServer(ServerConfig{
		Token:          testToken,
		MihomoBin:      "mihomo-not-used",
		TestURL:        "https://example.test/generate_204",
		RequestTimeout: time.Second,
		Concurrency:    2,
		Timeout:        5 * time.Second,
		ProbeFunc:      probe,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	return srv
}

func newTestSandbox(t *testing.T, probe ProbeFunc) (*Server, *httptest.Server) {
	t.Helper()
	srv := newTestServer(t, probe)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts
}

func startHTTPServer(t *testing.T, handler http.Handler, listener net.Listener) {
	t.Helper()
	srv := &http.Server{Handler: handler}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(listener)
	}()
	t.Cleanup(func() {
		_ = srv.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Errorf("HTTP server did not stop")
		}
	})
}

// shortSocketPath keeps the Unix socket path short enough for the Windows
// AF_UNIX limit, which is much tighter than t.TempDir's test-name-based path.
func shortSocketPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "nhsock")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "probe.sock")
}

func unixClientURL(socketPath string) string {
	path := filepath.ToSlash(socketPath)
	if runtime.GOOS == "windows" {
		// The client accepts unix:///C:/path and strips the URL separator
		// before the drive letter.
		return "unix:///" + path
	}
	return "unix://" + path
}

func writeSentinel(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "egress-guard-ok")
	if err := os.WriteFile(path, []byte("ok\n"), 0o644); err != nil {
		t.Fatalf("write sentinel: %v", err)
	}
	return path
}

func socksNode(server string, port int) *domain.Node {
	return &domain.Node{Protocol: "socks5", Server: server, Port: port}
}

func validRequest() probeRequest {
	return probeRequest{Targets: []Target{{
		NodeID: "node-1",
		Name:   "probe-0",
		Node:   socksNode("8.8.8.8", 1080),
	}}}
}

func okProbe(seen *[]mihomo.Target, calls *atomic.Int32) ProbeFunc {
	return func(_ context.Context, _ mihomo.Config, targets []mihomo.Target) ([]mihomo.Result, error) {
		if calls != nil {
			calls.Add(1)
		}
		if seen != nil {
			*seen = append([]mihomo.Target(nil), targets...)
		}
		results := make([]mihomo.Result, len(targets))
		for i, target := range targets {
			latency := 10 + i
			results[i] = mihomo.Result{
				NodeID:     target.NodeID,
				OK:         true,
				LatencyMS:  &latency,
				DurationMS: 25 + i,
			}
		}
		return results, nil
	}
}

func postProbe(t *testing.T, ts *httptest.Server, token string, req probeRequest) (int, []byte) {
	t.Helper()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	httpReq, err := http.NewRequest(http.MethodPost, ts.URL+"/v1/probe", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := ts.Client().Do(httpReq)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	return resp.StatusCode, data
}

func serveDirect(t *testing.T, srv *Server, method, path string, body []byte, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

func decodeProbe(t *testing.T, data []byte) probeResponse {
	t.Helper()
	var payload probeResponse
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("decode probe response %q: %v", string(data), err)
	}
	return payload
}

func decodeError(t *testing.T, data []byte) errorResponse {
	t.Helper()
	var payload errorResponse
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("decode error response %q: %v", string(data), err)
	}
	return payload
}

func intPtr(v int) *int { return &v }

type staticResolver map[string][]string

func (r staticResolver) LookupHost(_ context.Context, host string) ([]string, error) {
	if ips, ok := r[host]; ok {
		return ips, nil
	}
	return nil, errors.New("no such host")
}

func TestNewServerRequiresToken(t *testing.T) {
	if _, err := NewServer(ServerConfig{}); err == nil {
		t.Fatal("NewServer accepted an empty token")
	}
	if _, err := NewServer(ServerConfig{Token: "   "}); err == nil {
		t.Fatal("NewServer accepted a whitespace token")
	}
}

func TestHealthEndpoint(t *testing.T) {
	_, ts := newTestSandbox(t, okProbe(nil, nil))

	resp, err := ts.Client().Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d, want 200", resp.StatusCode)
	}
	var payload map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if payload["status"] != "ok" || payload["service"] != "probe-sandbox" {
		t.Fatalf("health payload = %+v", payload)
	}

	// Method mismatches are rejected by the mux.
	resp2, err := ts.Client().Post(ts.URL+"/healthz", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatalf("POST /healthz: %v", err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST /healthz status = %d, want 405", resp2.StatusCode)
	}
}

func TestAuthMissingAndWrongToken(t *testing.T) {
	var calls atomic.Int32
	_, ts := newTestSandbox(t, okProbe(nil, &calls))

	for _, token := range []string{"", "wrong-token"} {
		status, body := postProbe(t, ts, token, validRequest())
		if status != http.StatusUnauthorized {
			t.Fatalf("token %q status = %d, want 401 (body %s)", token, status, body)
		}
		if got := decodeError(t, body).Error; got != "unauthorized" {
			t.Fatalf("token %q error code = %q", token, got)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("engine called %d times for unauthenticated requests", calls.Load())
	}

	status, body := postProbe(t, ts, testToken, validRequest())
	if status != http.StatusOK {
		t.Fatalf("valid token status = %d, want 200 (body %s)", status, body)
	}
	if calls.Load() != 1 {
		t.Fatalf("engine calls = %d, want 1", calls.Load())
	}
}

func TestRequestBodyLimit(t *testing.T) {
	var calls atomic.Int32
	srv, _ := newTestSandbox(t, okProbe(nil, &calls))

	// Use a valid JSON prefix followed by an oversized string so the decoder
	// actually reads past the limit instead of failing on the first byte.
	body := append([]byte(`{"targets":[],"blob":"`), bytes.Repeat([]byte("a"), int(MaxRequestBytes)+1024)...)
	body = append(body, '"', '}')
	rec := serveDirect(t, srv, http.MethodPost, "/v1/probe", body, testToken)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413 (body %s)", rec.Code, rec.Body.String())
	}
	if got := decodeError(t, rec.Body.Bytes()).Error; got != "request_too_large" {
		t.Fatalf("error code = %q", got)
	}
	if calls.Load() != 0 {
		t.Fatalf("engine called %d times for oversized body", calls.Load())
	}
}

func TestTargetLimitAndEmptyRequest(t *testing.T) {
	var calls atomic.Int32
	srv, _ := newTestSandbox(t, okProbe(nil, &calls))

	targets := make([]Target, MaxTargets+1)
	for i := range targets {
		targets[i] = Target{NodeID: fmt.Sprintf("n-%d", i), Name: fmt.Sprintf("p-%d", i), Node: socksNode("8.8.8.8", 1080)}
	}
	body, err := json.Marshal(probeRequest{Targets: targets})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	rec := serveDirect(t, srv, http.MethodPost, "/v1/probe", body, testToken)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
	}
	if got := decodeError(t, rec.Body.Bytes()).Error; got != ErrorCodeTooManyTargets {
		t.Fatalf("error code = %q, want %q", got, ErrorCodeTooManyTargets)
	}

	emptyBody, _ := json.Marshal(probeRequest{})
	rec = serveDirect(t, srv, http.MethodPost, "/v1/probe", emptyBody, testToken)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty status = %d, want 400", rec.Code)
	}
	if got := decodeError(t, rec.Body.Bytes()).Error; got != "no_targets" {
		t.Fatalf("empty error code = %q", got)
	}

	if calls.Load() != 0 {
		t.Fatalf("engine called %d times for rejected requests", calls.Load())
	}
}

func TestInvalidJSON(t *testing.T) {
	_, ts := newTestSandbox(t, okProbe(nil, nil))
	status, body := postProbeRaw(t, ts, testToken, []byte("{"))
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", status)
	}
	if got := decodeError(t, body).Error; got != "invalid_request" {
		t.Fatalf("error code = %q", got)
	}
}

func postProbeRaw(t *testing.T, ts *httptest.Server, token string, raw []byte) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/v1/probe", bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	return resp.StatusCode, data
}

func TestTargetValidationAndBlockedAddresses(t *testing.T) {
	var seen []mihomo.Target
	var calls atomic.Int32
	srv, ts := newTestSandbox(t, okProbe(&seen, &calls))
	// Tests may inject a resolver; production NewServer never allows private
	// addresses. ResolveAndCheck drops blocked answers.
	srv.guard = netguard.New(netguard.Config{Resolver: staticResolver{
		"evil.example":   {"10.0.0.9"},
		"public.example": {"8.8.8.8"},
	}})

	req := probeRequest{Targets: []Target{
		{NodeID: "", Name: "missing-id", Node: socksNode("8.8.8.8", 1080)},
		{NodeID: "nil-node", Name: "nil-node"},
		{NodeID: "no-name", Name: "  ", Node: socksNode("8.8.8.8", 1080)},
		{NodeID: "rfc1918", Name: "rfc1918", Node: socksNode("10.0.0.1", 1080)},
		{NodeID: "loopback", Name: "loopback", Node: socksNode("127.0.0.1", 1080)},
		{NodeID: "metadata", Name: "metadata", Node: socksNode("169.254.169.254", 80)},
		{NodeID: "metadata-host", Name: "metadata-host", Node: socksNode("metadata.google.internal", 80)},
		{NodeID: "evil", Name: "evil", Node: socksNode("evil.example", 1080)},
		{NodeID: "dup-1", Name: "duplicate", Node: socksNode("8.8.8.8", 1080)},
		{NodeID: "dup-2", Name: "duplicate", Node: socksNode("public.example", 1080)},
		{NodeID: "by-hostname", Name: "by-hostname", Node: socksNode("public.example", 1080)},
	}}

	status, body := postProbe(t, ts, testToken, req)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", status, body)
	}
	payload := decodeProbe(t, body)
	if len(payload.Results) != len(req.Targets) {
		t.Fatalf("got %d results, want %d", len(payload.Results), len(req.Targets))
	}

	wantCodes := map[int]string{
		0:  ErrorCodeInvalidTarget,
		1:  ErrorCodeInvalidTarget,
		2:  ErrorCodeInvalidTarget,
		3:  ErrorCodeBlockedAddress,
		4:  ErrorCodeBlockedAddress,
		5:  ErrorCodeBlockedAddress,
		6:  ErrorCodeBlockedAddress,
		7:  ErrorCodeBlockedAddress,
		9:  ErrorCodeInvalidTarget,
		10: "",
	}
	for idx, want := range wantCodes {
		if payload.Results[idx].ErrorCode != want {
			t.Errorf("result[%d] code = %q, want %q (%+v)", idx, payload.Results[idx].ErrorCode, want, payload.Results[idx])
		}
	}
	if !payload.Results[8].OK || !payload.Results[10].OK {
		t.Fatalf("valid targets not OK: 8=%+v 10=%+v", payload.Results[8], payload.Results[10])
	}
	if calls.Load() != 1 {
		t.Fatalf("engine calls = %d, want 1", calls.Load())
	}
	if len(seen) != 2 {
		t.Fatalf("engine saw %d targets, want 2: %+v", len(seen), seen)
	}
	if seen[0].NodeID != "dup-1" || seen[1].NodeID != "by-hostname" {
		t.Fatalf("engine target order/ids = %+v", seen)
	}
	// Blocked and invalid targets must never reach Mihomo.
	for _, target := range seen {
		if target.Node.Server == "10.0.0.1" || target.Node.Server == "127.0.0.1" {
			t.Fatalf("unsafe target reached engine: %+v", target)
		}
	}
}

func TestEngineResultMappingAndSanitizedPerTargetError(t *testing.T) {
	probe := func(_ context.Context, _ mihomo.Config, targets []mihomo.Target) ([]mihomo.Result, error) {
		if len(targets) != 2 {
			t.Fatalf("engine got %d targets, want 2", len(targets))
		}
		return []mihomo.Result{
			{NodeID: targets[0].NodeID, OK: true, LatencyMS: intPtr(42), DurationMS: 77},
			{
				NodeID:       targets[1].NodeID,
				OK:           false,
				ErrorCode:    "l1_http_error",
				ErrorMessage: "controller status 400: password=hunter2 user=alice\nnext line",
				DurationMS:   88,
			},
		}, nil
	}
	_, ts := newTestSandbox(t, probe)

	req := probeRequest{Targets: []Target{
		{NodeID: "ok", Name: "probe-0", Node: socksNode("8.8.8.8", 1080)},
		{NodeID: "fail", Name: "probe-1", Node: &domain.Node{
			Protocol: "socks5", Server: "1.1.1.1", Port: 1080,
			Username: "alice", Password: "hunter2",
		}},
	}}
	status, body := postProbe(t, ts, testToken, req)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", status, body)
	}
	payload := decodeProbe(t, body)
	if len(payload.Results) != 2 {
		t.Fatalf("results = %d", len(payload.Results))
	}
	first := payload.Results[0]
	if !first.OK || first.LatencyMS == nil || *first.LatencyMS != 42 || first.DurationMS != 77 {
		t.Fatalf("first result = %+v", first)
	}
	second := payload.Results[1]
	if second.OK || second.ErrorCode != "l1_http_error" || second.DurationMS != 88 {
		t.Fatalf("second result = %+v", second)
	}
	if strings.Contains(second.ErrorMessage, "hunter2") || strings.Contains(second.ErrorMessage, "alice") {
		t.Fatalf("credentials leaked into result: %q", second.ErrorMessage)
	}
	if strings.Contains(second.ErrorMessage, "\n") {
		t.Fatalf("result message contains newline: %q", second.ErrorMessage)
	}
	if !strings.Contains(second.ErrorMessage, "***") {
		t.Fatalf("result message was not redacted: %q", second.ErrorMessage)
	}
}

func TestEngineErrorIsSanitized(t *testing.T) {
	const secret = "hunter2-password"
	probe := func(_ context.Context, _ mihomo.Config, _ []mihomo.Target) ([]mihomo.Result, error) {
		return nil, errors.New("mihomo start failed: config password=" + secret)
	}
	srv, _ := newTestSandbox(t, probe)

	body, _ := json.Marshal(validRequest())
	rec := serveDirect(t, srv, http.MethodPost, "/v1/probe", body, testToken)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (body %s)", rec.Code, rec.Body.String())
	}
	responseBody := rec.Body.String()
	if strings.Contains(responseBody, secret) || strings.Contains(strings.ToLower(responseBody), "password") {
		t.Fatalf("engine error leaked into response: %s", responseBody)
	}
	var payload errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if payload.Error != ErrorCodeEngine {
		t.Fatalf("error code = %q, want %q", payload.Error, ErrorCodeEngine)
	}
}

func TestEngineTimeoutIs503(t *testing.T) {
	probe := func(ctx context.Context, _ mihomo.Config, _ []mihomo.Target) ([]mihomo.Result, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	srv, err := NewServer(ServerConfig{
		Token:     testToken,
		ProbeFunc: probe,
		Timeout:   50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	body, _ := json.Marshal(validRequest())
	rec := serveDirect(t, srv, http.MethodPost, "/v1/probe", body, testToken)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (body %s)", rec.Code, rec.Body.String())
	}
	if got := decodeError(t, rec.Body.Bytes()).Error; got != ErrorCodeTimeout {
		t.Fatalf("error code = %q, want %q", got, ErrorCodeTimeout)
	}
}

func TestEngineResultCountMismatchIs503(t *testing.T) {
	probe := func(_ context.Context, _ mihomo.Config, _ []mihomo.Target) ([]mihomo.Result, error) {
		return nil, nil
	}
	srv, _ := newTestSandbox(t, probe)

	body, _ := json.Marshal(validRequest())
	rec := serveDirect(t, srv, http.MethodPost, "/v1/probe", body, testToken)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if got := decodeError(t, rec.Body.Bytes()).Error; got != ErrorCodeEngine {
		t.Fatalf("error code = %q, want %q", got, ErrorCodeEngine)
	}
}

func TestClientRoundTrip(t *testing.T) {
	_, ts := newTestSandbox(t, okProbe(nil, nil))
	client := &Client{URL: ts.URL, Token: testToken}

	results, err := client.Probe(context.Background(), validRequest().Targets)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("results = %d", len(results))
	}
	if !results[0].OK || results[0].NodeID != "node-1" || results[0].LatencyMS == nil || *results[0].LatencyMS != 10 {
		t.Fatalf("result = %+v", results[0])
	}
	if err := client.Health(context.Background()); err != nil {
		t.Fatalf("Health: %v", err)
	}
}

func TestClientValidationAndLimits(t *testing.T) {
	ctx := context.Background()
	if _, err := (&Client{Token: testToken}).Probe(ctx, validRequest().Targets); err == nil {
		t.Fatal("Probe accepted an empty URL")
	}
	if _, err := (&Client{URL: "http://127.0.0.1:1"}).Probe(ctx, validRequest().Targets); err == nil {
		t.Fatal("Probe accepted an empty token")
	}

	targets := make([]Target, MaxTargets+1)
	for i := range targets {
		targets[i] = Target{NodeID: fmt.Sprintf("n-%d", i), Name: fmt.Sprintf("p-%d", i)}
	}
	if _, err := (&Client{URL: "http://127.0.0.1:1", Token: testToken}).Probe(ctx, targets); err == nil {
		t.Fatal("Probe accepted too many targets")
	}

	empty, err := (&Client{URL: "http://127.0.0.1:1", Token: testToken}).Probe(ctx, nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty Probe = %v, %v", empty, err)
	}
}

func TestClientRejectsOversizedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(bytes.Repeat([]byte("x"), int(MaxResponseBytes)+1024))
	}))
	defer server.Close()

	client := &Client{URL: server.URL, Token: testToken}
	_, err := client.Probe(context.Background(), validRequest().Targets)
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("Probe error = %v, want oversized response", err)
	}
}

func TestClientRejectsMalformedJSONResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"results":[{"nodeId":"node-1"`))
	}))
	defer server.Close()

	client := &Client{URL: server.URL, Token: testToken}
	if _, err := client.Probe(context.Background(), validRequest().Targets); err == nil {
		t.Fatal("Probe accepted truncated JSON response")
	}
}

func TestSandboxSanitizesMalformedEngineError(t *testing.T) {
	probe := func(_ context.Context, _ mihomo.Config, targets []mihomo.Target) ([]mihomo.Result, error) {
		return []mihomo.Result{{
			NodeID:       targets[0].NodeID,
			OK:           false,
			ErrorCode:    "l1_http_error",
			ErrorMessage: "\xff\xfe\x00controller \x1b[31mbad\r\n" + strings.Repeat("x", 400),
		}}, nil
	}
	_, ts := newTestSandbox(t, probe)

	client := &Client{URL: ts.URL, Token: testToken}
	results, err := client.Probe(context.Background(), validRequest().Targets)
	if err != nil {
		t.Fatalf("Client.Probe: %v", err)
	}
	if len(results) != 1 || results[0].OK {
		t.Fatalf("unexpected results: %+v", results)
	}
	msg := results[0].ErrorMessage
	if strings.ContainsAny(msg, "\x00\x1b\r\n") {
		t.Fatalf("ErrorMessage retained control characters: %q", msg)
	}
	if !strings.HasSuffix(msg, "...") || len(msg) > 310 {
		t.Fatalf("ErrorMessage not bounded cleanly (len=%d): %q", len(msg), msg)
	}
}

func TestClientStatusError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(errorResponse{Error: ErrorCodeEngine, Detail: "probe engine unavailable"})
	}))
	defer server.Close()

	client := &Client{URL: server.URL, Token: testToken}
	_, err := client.Probe(context.Background(), validRequest().Targets)
	if err == nil {
		t.Fatal("Probe succeeded against 503")
	}
	if !strings.Contains(err.Error(), "503") || !strings.Contains(err.Error(), ErrorCodeEngine) {
		t.Fatalf("error = %q, want status and error code", err)
	}
}

func TestUnixSocketRoundTrip(t *testing.T) {
	socketPath := shortSocketPath(t)
	srv := newTestServer(t, okProbe(nil, nil))

	listener, err := ListenUnix(socketPath)
	if err != nil {
		t.Fatalf("ListenUnix: %v", err)
	}
	startHTTPServer(t, srv.Handler(), listener)

	info, err := os.Stat(socketPath)
	if err != nil {
		t.Fatalf("stat socket: %v", err)
	}
	if info.Mode()&os.ModeSocket == 0 {
		t.Fatalf("mode = %v, want a socket", info.Mode())
	}
	if runtime.GOOS != "windows" {
		// Windows ignores Unix permission bits on AF_UNIX socket files.
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("socket mode = %04o, want 0600", perm)
		}
	}

	client := &Client{URL: unixClientURL(socketPath), Token: testToken}
	results, err := client.Probe(context.Background(), validRequest().Targets)
	if err != nil {
		t.Fatalf("Probe over Unix socket: %v", err)
	}
	if len(results) != 1 || !results[0].OK || results[0].NodeID != "node-1" {
		t.Fatalf("results = %+v", results)
	}
	if err := client.Health(context.Background()); err != nil {
		t.Fatalf("Health over Unix socket: %v", err)
	}
}

func TestTCPFallbackRoundTrip(t *testing.T) {
	srv := newTestServer(t, okProbe(nil, nil))
	listener, err := Listen("", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen tcp: %v", err)
	}
	if network := listener.Addr().Network(); network != "tcp" {
		t.Fatalf("listener network = %q, want tcp", network)
	}
	startHTTPServer(t, srv.Handler(), listener)

	client := &Client{URL: "http://" + listener.Addr().String(), Token: testToken}
	results, err := client.Probe(context.Background(), validRequest().Targets)
	if err != nil {
		t.Fatalf("Probe over TCP: %v", err)
	}
	if len(results) != 1 || !results[0].OK {
		t.Fatalf("results = %+v", results)
	}
	if err := client.Health(context.Background()); err != nil {
		t.Fatalf("Health over TCP: %v", err)
	}
}

func TestListenPrefersUnixSocket(t *testing.T) {
	socketPath := shortSocketPath(t)
	// Port 1 is used as a decoy: if the socket were ignored, a TCP listen
	// would either fail or report the tcp network below.
	listener, err := Listen(socketPath, "127.0.0.1:1")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	if network := listener.Addr().Network(); network != "unix" {
		t.Fatalf("listener network = %q, want unix", network)
	}
	if _, err := os.Stat(socketPath); err != nil {
		t.Fatalf("socket missing: %v", err)
	}
}

func TestListenValidation(t *testing.T) {
	if _, err := Listen("", ""); err == nil {
		t.Fatal("Listen accepted an empty socket and address")
	}
	if _, err := ListenUnix("relative.sock"); err == nil {
		t.Fatal("ListenUnix accepted a relative path")
	}
	path := filepath.Join(t.TempDir(), "not-a-socket")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if _, err := ListenUnix(path); err == nil {
		t.Fatal("ListenUnix replaced a non-socket file")
	}
}

func TestClientUnixURLValidation(t *testing.T) {
	cases := []struct{ name, raw string }{
		{"empty", "unix://"},
		{"relative", "unix:relative.sock"},
		{"host", "unix://example/run/probe.sock"},
		{"unix credentials", "unix://alice:secret@/run/probe.sock"},
		{"http credentials", "http://alice:secret@127.0.0.1:1"},
		{"query", "unix:///run/probe.sock?token=secret"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := &Client{URL: tc.raw, Token: testToken}
			_, err := client.Probe(context.Background(), validRequest().Targets)
			if err == nil {
				t.Fatalf("Probe accepted URL %q", tc.raw)
			}
			if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "alice") {
				t.Fatalf("error leaked credentials: %q", err)
			}
		})
	}
}

func TestClientUnixDialErrorHasNoCredentials(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "missing.sock")
	const token = "top-secret-token"
	client := &Client{URL: unixClientURL(socketPath), Token: token}
	_, err := client.Probe(context.Background(), validRequest().Targets)
	if err == nil {
		t.Fatal("Probe succeeded against a missing socket")
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("error leaked token: %q", err)
	}
}

func TestEgressGuardDisabledSkipsCheck(t *testing.T) {
	called := false
	err := VerifyEgressGuard(context.Background(), EgressGuardConfig{
		Require:      false,
		SentinelPath: filepath.Join(t.TempDir(), "missing"),
		Dial: func(context.Context, string) error {
			called = true
			return nil
		},
	})
	if err != nil {
		t.Fatalf("VerifyEgressGuard = %v, want nil when disabled", err)
	}
	if called {
		t.Fatal("dial ran while the guard requirement was disabled")
	}
}

func TestEgressGuardSentinelMissing(t *testing.T) {
	called := false
	err := VerifyEgressGuard(context.Background(), EgressGuardConfig{
		Require:      true,
		SentinelPath: filepath.Join(t.TempDir(), "missing"),
		Dial: func(context.Context, string) error {
			called = true
			return errors.New("blocked")
		},
	})
	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("VerifyEgressGuard = %v, want missing sentinel", err)
	}
	if called {
		t.Fatal("dial ran before the sentinel check")
	}
}

func TestEgressGuardSentinelIsDirectory(t *testing.T) {
	err := VerifyEgressGuard(context.Background(), EgressGuardConfig{
		Require:      true,
		SentinelPath: t.TempDir(),
		Dial:         func(context.Context, string) error { return errors.New("blocked") },
	})
	if err == nil || !strings.Contains(err.Error(), "directory") {
		t.Fatalf("VerifyEgressGuard = %v, want directory error", err)
	}
}

func TestEgressGuardSelfCheckReachableFails(t *testing.T) {
	sentinel := writeSentinel(t)
	err := VerifyEgressGuard(context.Background(), EgressGuardConfig{
		Require:      true,
		SentinelPath: sentinel,
		Targets:      []string{"169.254.169.254:80"},
		Dial:         func(context.Context, string) error { return nil },
	})
	if err == nil || !strings.Contains(err.Error(), "reachable") {
		t.Fatalf("VerifyEgressGuard = %v, want reachable error", err)
	}
}

func TestEgressGuardSelfCheckBlockedPasses(t *testing.T) {
	sentinel := writeSentinel(t)
	// Omit Targets so the production default self-check list is exercised.
	want := DefaultEgressGuardTargets
	var dialed []string
	err := VerifyEgressGuard(context.Background(), EgressGuardConfig{
		Require:      true,
		SentinelPath: sentinel,
		Dial: func(_ context.Context, address string) error {
			dialed = append(dialed, address)
			return errors.New("blocked")
		},
	})
	if err != nil {
		t.Fatalf("VerifyEgressGuard = %v, want nil", err)
	}
	if len(dialed) != len(want) {
		t.Fatalf("dialed %v, want %v", dialed, want)
	}
	for i := range want {
		if dialed[i] != want[i] {
			t.Fatalf("dialed %v, want %v", dialed, want)
		}
	}
}

func TestEgressGuardHonorsCanceledContext(t *testing.T) {
	sentinel := writeSentinel(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := VerifyEgressGuard(ctx, EgressGuardConfig{
		Require:      true,
		SentinelPath: sentinel,
		Targets:      []string{"169.254.169.254:80"},
		Dial:         func(ctx context.Context, _ string) error { return ctx.Err() },
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("VerifyEgressGuard = %v, want context.Canceled", err)
	}
}

// TestIntegrationRealMihomo runs only when MIHOMO_BIN points at a real Mihomo
// binary. It asserts the sandbox produces per-target observations for a
// reachable-by-netguard but closed public endpoint. A per-target failure is a
// successful 200 response; only an engine process-wide failure fails this test.
func TestIntegrationRealMihomo(t *testing.T) {
	bin := strings.TrimSpace(os.Getenv("MIHOMO_BIN"))
	if bin == "" {
		t.Skip("MIHOMO_BIN not set")
	}
	srv, err := NewServer(ServerConfig{
		Token:          testToken,
		MihomoBin:      bin,
		RequestTimeout: 2 * time.Second,
		Concurrency:    1,
		Timeout:        25 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	client := &Client{URL: ts.URL, Token: testToken, Timeout: 25 * time.Second}
	results, err := client.Probe(context.Background(), []Target{{
		NodeID: "integration-1",
		Name:   "probe-0",
		Node:   socksNode("1.1.1.1", 1),
	}})
	if err != nil {
		t.Fatalf("engine batch returned transport error: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("results = %d", len(results))
	}
	t.Logf("integration result: ok=%t code=%s duration_ms=%d message=%q",
		results[0].OK, results[0].ErrorCode, results[0].DurationMS, results[0].ErrorMessage)
}

func handleConnectProxy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodConnect {
		http.Error(w, "connect only", http.StatusMethodNotAllowed)
		return
	}
	dest, err := net.DialTimeout("tcp", r.Host, 3*time.Second)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		_ = dest.Close()
		http.Error(w, "hijack unsupported", http.StatusInternalServerError)
		return
	}
	client, _, err := hj.Hijack()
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

func TestIntegrationSandboxMalformedProxyBatch(t *testing.T) {
	bin := strings.TrimSpace(os.Getenv("MIHOMO_BIN"))
	if bin == "" {
		t.Skip("MIHOMO_BIN not set")
	}

	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer targetSrv.Close()

	garbageLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen garbage: %v", err)
	}
	defer garbageLn.Close()
	go func() {
		for {
			c, err := garbageLn.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte{0xff, 0xfe, 0x00, 'G', 'A', 'R', 'B', '\r', '\n'})
			_ = c.Close()
		}
	}()
	garbagePort := garbageLn.Addr().(*net.TCPAddr).Port

	eofLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen eof: %v", err)
	}
	defer eofLn.Close()
	go func() {
		for {
			c, err := eofLn.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	eofPort := eofLn.Addr().(*net.TCPAddr).Port

	proxySrv := httptest.NewServer(http.HandlerFunc(handleConnectProxy))
	defer proxySrv.Close()
	proxyURL, err := url.Parse(proxySrv.URL)
	if err != nil {
		t.Fatalf("parse proxy URL: %v", err)
	}
	healthyPort, err := strconv.Atoi(proxyURL.Port())
	if err != nil {
		t.Fatalf("parse proxy port: %v", err)
	}

	srv, err := NewServer(ServerConfig{
		Token:          testToken,
		MihomoBin:      bin,
		TestURL:        targetSrv.URL + "/generate_204",
		RequestTimeout: 1500 * time.Millisecond,
		Concurrency:    3,
		Timeout:        30 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	// Allow local test listeners for this isolated process test only.
	srv.guard = netguard.New(netguard.Config{AllowPrivate: true})

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	client := &Client{URL: ts.URL, Token: testToken, Timeout: 30 * time.Second}
	results, err := client.Probe(context.Background(), []Target{
		{NodeID: "sb-garbage", Name: "sb-garbage", Node: &domain.Node{Protocol: "http", Server: "127.0.0.1", Port: garbagePort}},
		{NodeID: "sb-eof", Name: "sb-eof", Node: socksNode("127.0.0.1", eofPort)},
		{NodeID: "sb-ok", Name: "sb-ok", Node: &domain.Node{Protocol: "http", Server: proxyURL.Hostname(), Port: healthyPort}},
	})
	if err != nil {
		t.Fatalf("client.Probe: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("results = %d, want 3", len(results))
	}
	if results[0].OK || results[0].ErrorCode == "" {
		t.Fatalf("garbage proxy = %+v, want failure", results[0])
	}
	if results[1].OK || results[1].ErrorCode == "" {
		t.Fatalf("eof proxy = %+v, want failure", results[1])
	}
	if !results[2].OK || results[2].LatencyMS == nil {
		t.Fatalf("healthy proxy failed alongside malformed peers: %+v", results[2])
	}
}
