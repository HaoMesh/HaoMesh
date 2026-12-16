package api

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEventHubTenantIsolation(t *testing.T) {
	hub := newEventHub()
	a, unsubA := hub.subscribe("tenant-a")
	defer unsubA()
	b, unsubB := hub.subscribe("tenant-b")
	defer unsubB()

	hub.publish("tenant-a", inspectionEvent{Type: "inspection.job", JobID: "job-1"})

	select {
	case data := <-a:
		var got inspectionEvent
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatalf("decode event: %v", err)
		}
		if got.JobID != "job-1" || got.Type != "inspection.job" || got.At.IsZero() {
			t.Fatalf("event = %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("tenant-a subscriber did not receive the event")
	}

	select {
	case data := <-b:
		t.Fatalf("tenant-b received another tenant's event: %s", data)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestEventHubSlowSubscriberDoesNotBlock(t *testing.T) {
	hub := newEventHub()
	_, unsubscribe := hub.subscribe("tenant-slow")
	defer unsubscribe()

	done := make(chan struct{})
	go func() {
		// More events than the channel buffer: publishing must drop, not block.
		for i := 0; i < 100; i++ {
			hub.publish("tenant-slow", inspectionEvent{Type: "inspection.item", ItemID: int64(i)})
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("publish blocked on a slow subscriber")
	}
}

func TestInspectionEventsStreamIntegration(t *testing.T) {
	f := newInspectionFixture(t)
	defer f.cleanup()

	srv := httptest.NewServer(f.server.handler())
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	if cookie := testSessionFor(t, f.st, f.tenantID); cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content type = %q", ct)
	}

	lines := make(chan string, 16)
	go func() {
		scanner := bufio.NewScanner(resp.Body)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
		close(lines)
	}()

	// Publish repeatedly: an event sent before the handler subscribes is lost
	// by design, and reconnecting clients reconcile by polling.
	publish := time.NewTicker(50 * time.Millisecond)
	defer publish.Stop()
	timeout := time.After(5 * time.Second)

	var got inspectionEvent
wait:
	for {
		select {
		case <-publish.C:
			publishInspectionEvent(f.tenantID, inspectionEvent{
				Type:   "inspection.job",
				JobID:  "job-e2e",
				Status: "running",
			})
		case line, ok := <-lines:
			if !ok {
				t.Fatal("stream closed before delivering an event")
			}
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &got); err != nil {
				t.Fatalf("decode data line %q: %v", line, err)
			}
			if got.JobID == "job-e2e" {
				break wait
			}
		case <-timeout:
			t.Fatal("timed out waiting for an inspection event")
		}
	}

	if got.Type != "inspection.job" || got.Status != "running" || got.At.IsZero() {
		t.Fatalf("event = %+v", got)
	}
}
