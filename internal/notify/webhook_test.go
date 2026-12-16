package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPublishPayloadSignatureAndFiltering(t *testing.T) {
	tests := []struct {
		name         string
		cfg          Config
		event        string
		wantRequests int
		wantEvent    string
		wantSig      bool
	}{
		{
			name:         "disabled without URLs",
			cfg:          Config{Events: []string{"*"}},
			event:        EventGatewayError,
			wantRequests: 0,
		},
		{
			name:         "disabled without events",
			cfg:          Config{URLs: []string{"http://unused"}},
			event:        EventGatewayError,
			wantRequests: 0,
		},
		{
			name:         "subscribed event with signature",
			cfg:          Config{URLs: []string{"placeholder"}, Events: []string{EventGatewayError}, Secret: "top-secret"},
			event:        EventGatewayError,
			wantRequests: 1,
			wantEvent:    EventGatewayError,
			wantSig:      true,
		},
		{
			name:         "unsubscribed event",
			cfg:          Config{URLs: []string{"placeholder"}, Events: []string{EventGatewayActive}},
			event:        EventGatewayError,
			wantRequests: 0,
		},
		{
			name:         "wildcard subscription without secret",
			cfg:          Config{URLs: []string{"placeholder"}, Events: []string{"*"}},
			event:        EventGatewayQuotaExceeded,
			wantRequests: 1,
			wantEvent:    EventGatewayQuotaExceeded,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var bodies []string
			var signatures []string
			var methods []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				mu.Lock()
				bodies = append(bodies, string(body))
				signatures = append(signatures, r.Header.Get(SignatureHeader))
				methods = append(methods, r.Method)
				mu.Unlock()
				w.WriteHeader(http.StatusOK)
			}))
			defer server.Close()

			cfg := tc.cfg
			for i := range cfg.URLs {
				if cfg.URLs[i] == "placeholder" {
					cfg.URLs[i] = server.URL
				}
			}
			n := New(cfg, nil)
			n.Publish(context.Background(), tc.event, "pool-123", "token=abc123 bearer def456; secret: xyz")
			n.Close()

			mu.Lock()
			defer mu.Unlock()
			if len(bodies) != tc.wantRequests {
				t.Fatalf("requests = %d, want %d", len(bodies), tc.wantRequests)
			}
			if tc.wantRequests == 0 {
				return
			}
			if methods[0] != http.MethodPost {
				t.Fatalf("method = %q", methods[0])
			}
			var payload Payload
			if err := json.Unmarshal([]byte(bodies[0]), &payload); err != nil {
				t.Fatal(err)
			}
			if payload.Event != tc.wantEvent || payload.ResourceID != "pool-123" {
				t.Fatalf("payload = %+v", payload)
			}
			if _, err := time.Parse(time.RFC3339Nano, payload.Time); err != nil {
				t.Fatalf("time = %q: %v", payload.Time, err)
			}
			if strings.Contains(bodies[0], "abc123") || strings.Contains(bodies[0], "def456") || strings.Contains(bodies[0], "xyz") {
				t.Fatalf("payload leaked credentials: %s", bodies[0])
			}
			if tc.wantSig {
				mac := hmac.New(sha256.New, []byte(cfg.Secret))
				_, _ = mac.Write([]byte(bodies[0]))
				want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
				if signatures[0] != want {
					t.Fatalf("signature = %q, want %q", signatures[0], want)
				}
			} else if signatures[0] != "" {
				t.Fatalf("unexpected signature %q", signatures[0])
			}
		})
	}
}

func TestPublishRetriesOnceThenSucceeds(t *testing.T) {
	var mu sync.Mutex
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		attempts++
		n := attempts
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	n := New(Config{URLs: []string{server.URL}, Events: []string{"*"}}, nil)
	start := time.Now()
	n.Publish(context.Background(), EventGatewayError, "pool-1", "failed")
	n.Close()
	elapsed := time.Since(start)

	mu.Lock()
	defer mu.Unlock()
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("delivery blocked caller for %s", elapsed)
	}
}

func TestPublishTimeoutDoesNotBlockCaller(t *testing.T) {
	block := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-block
		w.WriteHeader(http.StatusOK)
	}))
	defer func() {
		close(block)
		server.Close()
	}()

	n := New(Config{URLs: []string{server.URL}, Events: []string{"*"}, Timeout: 150 * time.Millisecond}, nil)
	start := time.Now()
	n.Publish(context.Background(), EventGatewayError, "pool-1", "")
	elapsed := time.Since(start)
	if elapsed > 50*time.Millisecond {
		t.Fatalf("Publish blocked for %s", elapsed)
	}
	// Close drains the retries (each bounded by the configured timeout).
	drained := make(chan struct{})
	go func() { n.Close(); close(drained) }()
	select {
	case <-drained:
	case <-time.After(3 * time.Second):
		t.Fatal("Close did not finish after timeout")
	}
}

func TestPublishCancelledCallerContextStillDelivers(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	n := New(Config{URLs: []string{server.URL}, Events: []string{"*"}}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	n.Publish(ctx, EventGatewayActive, "pool-1", "")
	cancel()
	n.Close()
	mu.Lock()
	defer mu.Unlock()
	if requests != 1 {
		t.Fatalf("requests = %d, want 1", requests)
	}
}
