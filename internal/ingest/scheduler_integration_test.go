package ingest

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"haomesh/internal/store"
)

func testIngestStore(t *testing.T, name string) (*store.Store, store.TenantScope) {
	t.Helper()
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	var st *store.Store
	var err error
	// Remote dev Postgres occasionally drops a pooled connection mid-test.
	for attempt := 0; attempt < 3; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		st, err = store.Open(ctx, dbURL)
		cancel()
		if err == nil {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	tenantID := uuid.NewString()
	slug := strings.ToLower(strings.ReplaceAll(name, " ", "-")) + "-" + tenantID[:8]
	tenants := store.NewTenantRepository(st)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := tenants.EnsureDefault(ctx, store.Tenant{ID: tenantID, Name: name, Slug: slug}); err != nil {
		t.Fatal(err)
	}
	scope := store.TenantScope{TenantID: tenantID}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })
	return st, scope
}

func TestRefreshSourceScheduledIntegration(t *testing.T) {
	st, scope := testIngestStore(t, "Scheduler Test")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	etag := `"sched-v1"`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		_, _ = io.WriteString(w, "vless://11111111-1111-1111-1111-111111111111@example.com:443?security=tls#n")
	}))
	defer server.Close()

	sources := store.NewSourceRepository(st)
	source, err := sources.Create(ctx, scope, store.Source{
		Name: "sched-source", Kind: "subscription_url", URL: server.URL,
		Visibility: "private", TrustClass: "T1", Enabled: true, RefreshIntervalSec: 300,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(testStore{st}, []byte("test-key"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc.allowPrivate = true
	snaps := store.NewSnapshotRepository(st)

	first, err := svc.RefreshSourceScheduled(ctx, scope, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if first.Nodes != 1 {
		t.Fatalf("scheduled first refresh = %+v", first)
	}
	// Scheduled refresh must ignore the 15s manual cooldown.
	second, err := svc.RefreshSourceScheduled(ctx, scope, source.ID)
	if err != nil {
		t.Fatalf("scheduled refresh hit manual cooldown: %v", err)
	}
	if !second.NotModified {
		t.Fatalf("scheduled second refresh = %+v, want not modified", second)
	}
	notModified, err := snaps.ListByStatus(ctx, scope, source.ID, "not_modified")
	if err != nil {
		t.Fatal(err)
	}
	if len(notModified) != 1 || notModified[0].HTTPStatus != http.StatusNotModified {
		t.Fatalf("not_modified snapshots = %+v", notModified)
	}
	loaded, err := sources.Get(ctx, scope, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.LastSuccessAt == nil || loaded.ConsecutiveFailures != 0 {
		t.Fatalf("success state after 304 = %+v", loaded)
	}
	if loaded.FetchSuccessRate24h <= 0.5 {
		t.Fatalf("fetchSuccessRate24h = %v, want > 0.5", loaded.FetchSuccessRate24h)
	}

	// Manual refresh immediately after a scheduled fetch must still be debounced.
	_, err = svc.RefreshSource(ctx, scope, source.ID)
	var cooldown *RefreshCooldownError
	if !errors.As(err, &cooldown) {
		t.Fatalf("manual refresh after scheduled = %v, want cooldown", err)
	}

	// Manual refresh bypasses the scheduler's soft-pause state.
	if err := sources.UpdateFetchState(ctx, scope, source.ID, store.FetchState{
		FetchedAt:           time.Now().UTC().Add(-time.Hour),
		ConsecutiveFailures: SourcePauseFailures,
	}); err != nil {
		t.Fatal(err)
	}
	manual, err := svc.RefreshSource(ctx, scope, source.ID)
	if err != nil || !manual.NotModified {
		t.Fatalf("manual refresh of soft-paused source = %+v, %v", manual, err)
	}
}

func TestRefreshSourceFailureBackoffIntegration(t *testing.T) {
	st, scope := testIngestStore(t, "Backoff Test")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	sources := store.NewSourceRepository(st)
	source, err := sources.Create(ctx, scope, store.Source{
		Name: "backoff-source", Kind: "subscription_url", URL: server.URL,
		Visibility: "private", TrustClass: "T1", Enabled: true, RefreshIntervalSec: 300,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(testStore{st}, []byte("test-key"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc.allowPrivate = true

	for want := 1; want <= 2; want++ {
		if _, err := svc.RefreshSourceScheduled(ctx, scope, source.ID); err == nil {
			t.Fatalf("scheduled failure %d unexpectedly succeeded", want)
		}
		loaded, err := sources.Get(ctx, scope, source.ID)
		if err != nil {
			t.Fatal(err)
		}
		if loaded.ConsecutiveFailures != want {
			t.Fatalf("consecutive failures = %d, want %d", loaded.ConsecutiveFailures, want)
		}
		wantBackoff := scheduledBackoff(300, want)
		next := NextFetchAt(loaded.LastFetchAt, loaded.RefreshIntervalSec, loaded.ConsecutiveFailures, time.Now(), 0.5)
		if next.Before(time.Now().Add(wantBackoff / 2)) {
			t.Fatalf("backoff after %d failures = %v, want >= %v", want, next.Sub(time.Now()), wantBackoff/2)
		}
	}
}
