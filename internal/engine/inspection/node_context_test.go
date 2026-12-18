package inspection

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"haomesh/internal/store"
)

func TestNodeContextCNConnectivity(t *testing.T) {
	cases := []struct {
		name string
		nc   NodeContext
		want bool
	}{
		{"transparent source", NodeContext{SourceCategory: "transparent"}, true},
		{"country CN", NodeContext{Country: "CN"}, true},
		{"country lowercase cn", NodeContext{Country: "cn"}, true},
		{"display name marker", NodeContext{DisplayName: "免费池-HTTP-CN-透明-9160-124.105.152.179:8181"}, true},
		{"default node", NodeContext{SourceCategory: "public_free", Country: "US"}, false},
		{"empty", NodeContext{}, false},
	}
	for _, tc := range cases {
		if got := tc.nc.CNConnectivity(); got != tc.want {
			t.Errorf("%s: CNConnectivity() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestConnectivityCNModeUsesCNTargets verifies that a CN-facing node is
// judged against the domestic 204 list (not the worldwide targets a Chinese
// HTTP proxy can never reach), and that the CONNECT capability probe runs.
func TestConnectivityCNModeUsesCNTargets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cn204":
			w.WriteHeader(http.StatusNoContent)
		case "/httpsprobe":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
		default:
			// The worldwide target is unreachable from a CN proxy.
			http.Error(w, "blocked", http.StatusForbidden)
		}
	}))
	defer srv.Close()

	eng := New(Config{
		AllowPrivateURLs: true,
		Concurrency:      1,
		Timeout:          2 * time.Second,
		Targets: map[string][]string{
			CheckConnectivity: {srv.URL + "/generate_204"},
		},
		CNConnectivityTargets:  []string{srv.URL + "/cn204"},
		ConnectivityHTTPSProbe: srv.URL + "/httpsprobe",
	}, func(context.Context, store.TenantScope, string) (Provider, error) {
		return &testProvider{client: srv.Client()}, nil
	})

	resp := runCheckWithContext(t, eng, CheckConnectivity, NodeContext{SourceCategory: "transparent"})
	if resp.Status != StatusOK || resp.Data["usable"] != true || resp.Data["connectivityMode"] != "cn" {
		t.Fatalf("cn mode connectivity = %+v", resp)
	}
	caps, ok := resp.Data["capabilities"].(map[string]any)
	if !ok || caps["httpsConnect"] != true {
		t.Fatalf("capabilities = %+v, want httpsConnect=true", resp.Data["capabilities"])
	}
	if resp.Data["reachable"] != 1 {
		t.Fatalf("reachable = %v, want 1", resp.Data["reachable"])
	}

	// The same engine in default mode uses the worldwide target (blocked here)
	// and reports it as such.
	def := runCheckWithContext(t, eng, CheckConnectivity, NodeContext{})
	if def.Status != StatusBlocked || def.Data["connectivityMode"] != "default" {
		t.Fatalf("default mode connectivity = %+v", def)
	}
	if _, has := def.Data["capabilities"]; has {
		t.Fatalf("default mode must not run the CN CONNECT probe")
	}
}

func runCheckWithContext(t *testing.T, engine *Engine, checkID string, nc NodeContext) Response {
	t.Helper()
	results, err := engine.RunWithNodeContext(context.Background(),
		store.TenantScope{TenantID: "11111111-1111-1111-1111-111111111111"},
		"22222222-2222-2222-2222-222222222222", []string{checkID}, nc)
	if err != nil {
		t.Fatal(err)
	}
	return results[checkID]
}

// TestConnectivityCNModeReportsHTTPSConnectFailure: an HTTP-only proxy (204 on
// plain HTTP but 400 on CONNECT) must still count as reachable while exposing
// httpsConnect=false.
func TestConnectivityCNModeReportsHTTPSConnectFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cn204":
			w.WriteHeader(http.StatusNoContent)
		case "/httpsprobe":
			http.Error(w, "CONNECT tunnel failed, response 400", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	eng := New(Config{
		AllowPrivateURLs:       true,
		Concurrency:            1,
		Timeout:                2 * time.Second,
		Targets:                map[string][]string{CheckConnectivity: {srv.URL + "/generate_204"}},
		CNConnectivityTargets:  []string{srv.URL + "/cn204"},
		ConnectivityHTTPSProbe: srv.URL + "/httpsprobe",
	}, func(context.Context, store.TenantScope, string) (Provider, error) {
		return &testProvider{client: srv.Client()}, nil
	})
	resp := runCheckWithContext(t, eng, CheckConnectivity, NodeContext{SourceCategory: "transparent"})
	caps := resp.Data["capabilities"].(map[string]any)
	if resp.Status != StatusOK || caps["httpsConnect"] != false {
		t.Fatalf("HTTP-only CN node: status=%s caps=%+v", resp.Status, caps)
	}
	if !strings.Contains(resp.Evidence, "1/1 reachable") {
		t.Fatalf("evidence = %q", resp.Evidence)
	}
}
