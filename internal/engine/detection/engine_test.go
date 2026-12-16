package detection

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"haomesh/internal/domain"
	"haomesh/internal/store"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		body     string
		marker   string
		expected string
	}{
		{"granted with marker", 200, "<html>premium available</html>", "premium available", StatusGranted},
		{"granted without marker", 200, "ok", "", StatusGranted},
		{"no content without marker", 204, "", "", StatusGranted},
		{"no content with marker", 204, "", "marker", StatusUnknown},
		{"marker missing", 200, "proxy detected", "premium available", StatusUnknown},
		{"forbidden", 403, "access denied", "", StatusBlocked},
		{"region block text", 200, "Not available in your country", "", StatusBlocked},
		{"other status", 404, "not found", "", StatusUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Classify(tc.status, []byte(tc.body), tc.marker)
			if got != tc.expected {
				t.Fatalf("Classify(%d, %q, %q) = %q, want %q", tc.status, tc.body, tc.marker, got, tc.expected)
			}
		})
	}
}

func TestObserveGrantedBlockedUnknown(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/granted":
			_, _ = w.Write([]byte("WELCOME PREMIUM"))
			return
		case "/blocked":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("forbidden"))
			return
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("try later"))
			return
		}
	}))
	defer server.Close()
	base := strings.TrimPrefix(server.URL, "http://")
	_ = base

	cases := []struct {
		url      string
		marker   string
		expected string
	}{
		{server.URL + "/granted", "PREMIUM", StatusGranted},
		{server.URL + "/blocked", "PREMIUM", StatusBlocked},
		{server.URL + "/unknown", "PREMIUM", StatusUnknown},
	}
	for _, tc := range cases {
		client := &http.Client{}
		runner := NewRunner(Config{
			RequestTimeout:  2 * time.Second,
			MaxBodyBytes:    1 << 20,
			AllowPrivateURL: true,
			Fetch: func(ctx context.Context, rawURL string, headers http.Header, limit int64) (*http.Response, error) {
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
				if err != nil {
					return nil, err
				}
				return client.Do(req)
			},
		}, nil, nil)
		obs := runner.observe(context.Background(), "node-1", "probe", Target{
			Name: "case", URL: tc.url, ExpectMarker: tc.marker,
		}, &session{names: map[string]string{"node-1": "probe"}, fetch: runner.cfg.Fetch})
		if obs.Status != tc.expected {
			t.Fatalf("%s: status = %s (%s), want %s", tc.url, obs.Status, obs.Evidence, tc.expected)
		}
		if obs.HTTPStatus == nil {
			t.Fatalf("%s: HTTP status missing", tc.url)
		}
		if obs.DurationMS < 0 {
			t.Fatalf("negative duration: %d", obs.DurationMS)
		}
	}
}

func TestObserveTimeoutAndBodyCap(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte("late"))
	}))
	defer slow.Close()

	large := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", 4096) + "MARKER"))
	}))
	defer large.Close()

	client := &http.Client{}
	fetch := func(ctx context.Context, rawURL string, headers http.Header, limit int64) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		return client.Do(req)
	}

	runner := NewRunner(Config{
		RequestTimeout:  50 * time.Millisecond,
		MaxBodyBytes:    64,
		AllowPrivateURL: true,
		Fetch:           fetch,
	}, nil, nil)
	obs := runner.observe(context.Background(), "node-1", "probe", Target{Name: "timeout", URL: slow.URL}, &session{fetch: fetch})
	if obs.ErrorCode != ErrorCodeTimeout || obs.Status != StatusUnknown {
		t.Fatalf("timeout observation = %+v", obs)
	}

	// Body cap: marker beyond the cap must not be counted as granted.
	obs = runner.observe(context.Background(), "node-1", "probe", Target{
		Name: "capped", URL: large.URL, ExpectMarker: "MARKER",
	}, &session{fetch: fetch})
	if obs.Status != StatusUnknown {
		t.Fatalf("capped observation = %+v", obs)
	}
}

func TestValidateTargetURLRejectsSSRF(t *testing.T) {
	runner := NewRunner(Config{AllowPrivateURL: false}, nil, nil)
	for _, raw := range []string{
		"http://127.0.0.1/check",
		"http://localhost/check",
		"file:///etc/passwd",
		"http://user:pass@example.com/check",
	} {
		if err := runner.ValidateTargetURL(context.Background(), raw); err == nil {
			t.Fatalf("expected %q to be rejected", raw)
		}
	}
}

type stubNodeSource struct {
	nodes map[string]*domain.Node
	errs  map[string]error
}

func (s stubNodeSource) Node(_ context.Context, _ store.TenantScope, nodeID string) (*domain.Node, *NodeCredentials, error) {
	if err := s.errs[nodeID]; err != nil {
		return nil, nil, err
	}
	node, ok := s.nodes[nodeID]
	if !ok {
		return nil, nil, errors.New("node not found")
	}
	return node, nil, nil
}

// A node that cannot be rendered must not shift the proxy name of every node
// after it; otherwise mihomo rejects the selection with HTTP 400.
func TestLoadSessionNodesKeepsProxyNamesAligned(t *testing.T) {
	source := stubNodeSource{
		nodes: map[string]*domain.Node{
			"node-a": {Protocol: "http", Server: "a.example.com", Port: 8080},
			"node-c": {Protocol: "http", Server: "c.example.com", Port: 8080},
		},
		errs: map[string]error{"node-b": errors.New("secret: decrypt failed")},
	}
	runner := NewRunner(Config{}, source, nil)
	targets, names := runner.loadSessionNodes(context.Background(), store.TenantScope{TenantID: "tenant"}, []string{"node-a", "node-b", "node-c"})
	if len(targets) != 2 {
		t.Fatalf("targets = %d, want 2", len(targets))
	}
	if names["node-a"] != "probe-0" || names["node-c"] != "probe-1" {
		t.Fatalf("names = %#v, want node-a=probe-0 node-c=probe-1", names)
	}
	if _, ok := names["node-b"]; ok {
		t.Fatalf("skipped node must not have a proxy name: %#v", names)
	}

	session := &session{names: names}
	if !session.hasNode("node-a") || session.hasNode("node-b") {
		t.Fatalf("hasNode mismatch: %#v", names)
	}
}

func TestObserveFetchErrorIsUnknown(t *testing.T) {
	runner := NewRunner(Config{
		AllowPrivateURL: true,
		Fetch: func(context.Context, string, http.Header, int64) (*http.Response, error) {
			return nil, errors.New("network down")
		},
	}, nil, nil)
	obs := runner.observe(context.Background(), "node-1", "probe", Target{
		Name: "case", URL: "https://example.com/check",
	}, &session{fetch: runner.cfg.Fetch})
	if obs.Status != StatusUnknown || obs.ErrorCode != ErrorCodeEngine {
		t.Fatalf("fetch error observation = %+v", obs)
	}
}
