package runtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestMergeController(t *testing.T) {
	base := []byte("mixed-port: 17890\nbind-address: 127.0.0.1\nproxies: []\nrules:\n  - MATCH,DIRECT\n")
	got, err := MergeController(base, "127.0.0.1:19000", "secret-value")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(got, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["external-controller"] != "127.0.0.1:19000" {
		t.Fatalf("external-controller = %v", doc["external-controller"])
	}
	if doc["secret"] != "secret-value" {
		t.Fatalf("secret = %v", doc["secret"])
	}
	if doc["geodata-mode"] != true || doc["geo-auto-update"] != false {
		t.Fatalf("geodata hardening missing: %+v", doc)
	}
	if doc["mixed-port"] != 17890 {
		t.Fatalf("base mixed-port changed: %v", doc["mixed-port"])
	}
	if strings.Contains(string(base), "external-controller") {
		t.Fatal("MergeController mutated the base document")
	}
}

func TestMergeControllerRejectsInvalidBase(t *testing.T) {
	if _, err := MergeController([]byte("[]"), "http://127.0.0.1:1", "s"); err == nil {
		t.Fatal("non-mapping YAML was accepted")
	}
	if _, err := MergeController([]byte("mixed-port: 1"), "", "s"); err == nil {
		t.Fatal("empty controller address was accepted")
	}
	if _, err := MergeController([]byte("mixed-port: 1"), "http://127.0.0.1:1", ""); err == nil {
		t.Fatal("empty secret was accepted")
	}
}

func TestBoundedBufferKeepsTail(t *testing.T) {
	b := newBoundedBuffer(8)
	_, _ = b.Write([]byte("0123456789"))
	if got := b.tail(); got != ": 23456789" {
		t.Fatalf("tail = %q", got)
	}
	_, _ = b.Write([]byte("abcdef"))
	if got := b.tail(); got != ": 89abcdef" {
		t.Fatalf("tail after second write = %q", got)
	}
}

func TestProcessDelayCallsController(t *testing.T) {
	var gotPath, gotURL, gotTimeout, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotURL = r.URL.Query().Get("url")
		gotTimeout = r.URL.Query().Get("timeout")
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"delay":42}`))
	}))
	defer srv.Close()

	p := &Process{controllerURL: srv.URL, secret: "probe-secret"}
	delay, err := p.Delay(context.Background(), "chain-abc", "https://example.com/generate_204?x=1", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if delay != 42 {
		t.Fatalf("delay = %d, want 42", delay)
	}
	if gotPath != "/proxies/chain-abc/delay" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotURL != "https://example.com/generate_204?x=1" {
		t.Fatalf("url = %q", gotURL)
	}
	if gotTimeout != "5000" {
		t.Fatalf("timeout = %q, want 5000", gotTimeout)
	}
	if gotAuth != "Bearer probe-secret" {
		t.Fatalf("authorization = %q", gotAuth)
	}
}

func TestProcessDelayErrorsOnControllerFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no such proxy", http.StatusNotFound)
	}))
	defer srv.Close()

	p := &Process{controllerURL: srv.URL, secret: "probe-secret"}
	if _, err := p.Delay(context.Background(), "chain-abc", "https://example.com", time.Second); err == nil {
		t.Fatal("controller error was ignored")
	}
}

func TestProcessDelayRetriesServiceUnavailable(t *testing.T) {
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			http.Error(w, `{"message":"An error occurred in the delay test"}`, http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"delay":7}`))
	}))
	defer srv.Close()

	p := &Process{controllerURL: srv.URL, secret: "probe-secret"}
	delay, err := p.Delay(context.Background(), "chain-abc", "https://example.com", 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if delay != 7 || attempts != 2 {
		t.Fatalf("delay = %d, attempts = %d", delay, attempts)
	}
}
