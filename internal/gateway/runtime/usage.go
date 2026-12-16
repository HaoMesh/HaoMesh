package runtime

import (
	"strings"
	"sync"
	"time"
)

// UsageDelta is one poll's byte/count delta for an inbound user. It is
// intentionally independent of storage so the accounting logic can be tested
// without a database.
type UsageDelta struct {
	Username       string
	UploadBytes    int64
	DownloadBytes  int64
	NewConnections int64
}

type connUsage struct {
	username string
	upload   int64
	download int64
	start    string
	seenAt   time.Time
}

// ClosedConnection is the last observed state of a connection that disappeared
// from the controller snapshot.
type ClosedConnection struct {
	ID       string
	Username string
	Start    string
	Upload   int64
	Download int64
}

// UsageTracker converts cumulative controller connection snapshots into
// deltas and detects per-connection rate violations. It is safe for concurrent
// Observe calls; the manager serializes them in practice.
type UsageTracker struct {
	mu    sync.Mutex
	conns map[string]connUsage
	now   func() time.Time
}

func NewUsageTracker() *UsageTracker {
	return &UsageTracker{conns: make(map[string]connUsage), now: time.Now}
}

// Observe returns per-user deltas, connection IDs that exceeded rateBPS during
// the interval since the previous snapshot, and connections that disappeared.
// rateBPS <= 0 disables the rate check. First-seen connections contribute their
// cumulative bytes (the controller does not expose a pre-observation baseline)
// and cannot violate a rate before a second sample unless Start is available.
func (t *UsageTracker) Observe(connections []Connection, rateBPS int64) ([]UsageDelta, []string, []ClosedConnection) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	byUser := make(map[string]*UsageDelta)
	var rateViolations []string
	seen := make(map[string]struct{}, len(connections))
	for _, c := range connections {
		seen[c.ID] = struct{}{}
		username := strings.TrimSpace(c.Metadata.InboundUser)
		if username == "" {
			username = "unknown"
		}
		prev, exists := t.conns[c.ID]
		delta := UsageDelta{Username: username}
		if !exists {
			delta.UploadBytes = max64(c.Upload, 0)
			delta.DownloadBytes = max64(c.Download, 0)
			delta.NewConnections = 1
			if rateBPS > 0 && c.Start != "" {
				if started, err := time.Parse(time.RFC3339, c.Start); err == nil {
					elapsed := now.Sub(started).Seconds()
					if elapsed > 0 && float64(delta.UploadBytes+delta.DownloadBytes)/elapsed > float64(rateBPS) {
						rateViolations = append(rateViolations, c.ID)
					}
				}
			}
		} else {
			delta.UploadBytes = max64(c.Upload-prev.upload, 0)
			delta.DownloadBytes = max64(c.Download-prev.download, 0)
			elapsed := now.Sub(prev.seenAt).Seconds()
			if rateBPS > 0 && elapsed > 0 {
				bytesPerSec := float64(delta.UploadBytes+delta.DownloadBytes) / elapsed
				if bytesPerSec > float64(rateBPS) {
					rateViolations = append(rateViolations, c.ID)
				}
			}
		}
		t.conns[c.ID] = connUsage{username: username, upload: c.Upload, download: c.Download, start: c.Start, seenAt: now}
		agg := byUser[username]
		if agg == nil {
			agg = &UsageDelta{Username: username}
			byUser[username] = agg
		}
		agg.UploadBytes += delta.UploadBytes
		agg.DownloadBytes += delta.DownloadBytes
		agg.NewConnections += delta.NewConnections
	}
	var closed []ClosedConnection
	for id, prev := range t.conns {
		if _, ok := seen[id]; ok {
			continue
		}
		closed = append(closed, ClosedConnection{
			ID: id, Username: prev.username, Start: prev.start,
			Upload: prev.upload, Download: prev.download,
		})
		delete(t.conns, id)
	}
	out := make([]UsageDelta, 0, len(byUser))
	for _, d := range byUser {
		out = append(out, *d)
	}
	return out, rateViolations, closed
}

// Reset drops all per-connection baselines. Call after a process restart so
// cumulative values from the old process are not compared with the new one.
func (t *UsageTracker) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.conns = make(map[string]connUsage)
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
