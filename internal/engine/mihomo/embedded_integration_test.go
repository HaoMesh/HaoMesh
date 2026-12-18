package mihomo

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"haomesh/internal/domain"
	"haomesh/internal/kernel"
)

// TestMain lets the test binary act as the embedded kernel host when the
// engine re-executes itself with the `kernel` subcommand.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "kernel" {
		os.Exit(kernel.Main(os.Args[2:]))
	}
	os.Exit(m.Run())
}

// handleEmbeddedTestProxy is the same minimal CONNECT proxy used by the
// external-binary integration test.
func handleEmbeddedTestProxy(w http.ResponseWriter, r *http.Request) {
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
func TestIntegrationProbeEmbeddedKernel(t *testing.T) {
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer targetSrv.Close()

	proxySrv := httptest.NewServer(http.HandlerFunc(handleEmbeddedTestProxy))
	defer proxySrv.Close()

	proxyURL, err := url.Parse(proxySrv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(proxyURL.Port())
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	results, err := ProbeBatch(ctx, Config{
		Binary:         "embedded",
		TestURL:        targetSrv.URL + "/generate_204",
		StartupTimeout: 30 * time.Second,
		RequestTimeout: 5 * time.Second,
		Concurrency:    1,
	}, []Target{{
		NodeID: "node-local",
		Name:   "probe-local-embedded",
		Node:   &domain.Node{Protocol: "http", Server: proxyURL.Hostname(), Port: port},
	}})
	if err != nil {
		t.Fatalf("ProbeBatch: %v", err)
	}
	if len(results) != 1 || !results[0].OK || results[0].LatencyMS == nil {
		t.Fatalf("unexpected result: %+v", results)
	}
}

func TestIntegrationProbeL2L3EmbeddedKernel(t *testing.T) {
	exitSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ip":"203.0.113.9","country":"JP","org":"AS64500 Example","city":"Tokyo"}`))
	}))
	defer exitSrv.Close()
	speedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(make([]byte, 4096))
	}))
	defer speedSrv.Close()
	proxySrv := httptest.NewServer(http.HandlerFunc(handleEmbeddedTestProxy))
	defer proxySrv.Close()
	proxyURL, err := url.Parse(proxySrv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(proxyURL.Port())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	results, err := ProbeL2L3Batch(ctx, Config{
		Binary:         "embedded",
		ExitURL:        exitSrv.URL,
		SpeedURL:       speedSrv.URL,
		SpeedBytes:     2048,
		MaxSpeedBytes:  4096,
		L3Enabled:      true,
		StartupTimeout: 30 * time.Second,
		L2Timeout:      10 * time.Second,
		L3Timeout:      15 * time.Second,
		Concurrency:    1,
	}, []L2Target{{
		Target: Target{
			NodeID: "node-l2",
			Name:   "probe-l2-embedded",
			Node:   &domain.Node{Protocol: "http", Server: proxyURL.Hostname(), Port: port},
		},
	}})
	if err != nil {
		t.Fatalf("ProbeL2L3Batch: %v", err)
	}
	if len(results) != 1 || !results[0].OK {
		t.Fatalf("unexpected L2 result: %+v", results)
	}
	if results[0].ExitIP != "203.0.113.9" || results[0].Country != "JP" || results[0].ASN != 64500 {
		t.Fatalf("unexpected exit info: %+v", results[0])
	}
	if results[0].Speed == nil || !results[0].Speed.OK {
		t.Fatalf("unexpected L3 result: %+v", results[0].Speed)
	}
}
