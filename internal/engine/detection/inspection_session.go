package detection

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"haomesh/internal/engine/embedded"
	"haomesh/internal/tenancy"
)

// MaxInspectionBodyBytes is the shared response cap for inspection checks.
const MaxInspectionBodyBytes = DefaultMaxBodyBytes

// InspectionSession exposes one node's embedded proxy dialer to the
// node-inspection engine. There is no mihomo child process, temp work dir or
// loopback mixed-port: each request dials the node in-process through the
// parsed mihomo proxy adapter. Concurrent checks open parallel requests through
// the same dialer; the engine's per-node concurrency cap bounds that load.
type InspectionSession struct {
	inner  *session
	runner *Runner
	nodeID string
}

// StartInspectionSession starts an inspection session for exactly one tenant
// node. When the runner has a test Fetch hook, no embedded dialer is built.
func (r *Runner) StartInspectionSession(ctx context.Context, scope tenancy.Scope, nodeID string) (*InspectionSession, error) {
	s, err := r.startSession(ctx, scope, []string{nodeID})
	if err != nil {
		return nil, err
	}
	if !s.hasNode(nodeID) {
		s.Close()
		return nil, fmt.Errorf("%s: node %s has no usable embedded dialer", ErrorCodeEngine, nodeID)
	}
	return &InspectionSession{inner: s, runner: r, nodeID: nodeID}, nil
}

// StartChainedInspectionSession starts an inspection session for nodeID whose
// dialer first connects through relayNodeID (e.g. a HK/SG/US landing relay).
// It is used to re-check a node that direct connectivity could not reach.
func (r *Runner) StartChainedInspectionSession(ctx context.Context, scope tenancy.Scope, relayNodeID, nodeID string) (*InspectionSession, error) {
	if r.cfg.Fetch != nil {
		// Tests: the shared fetch hook has no real dialer to chain.
		return r.StartInspectionSession(ctx, scope, nodeID)
	}
	targets := r.loadSessionTargets(ctx, scope, []string{relayNodeID, nodeID})
	var relay, target *sessionTarget
	for i := range targets {
		t := &targets[i]
		if t.nodeID == relayNodeID {
			relay = t
		}
		if t.nodeID == nodeID {
			target = t
		}
	}
	if relay == nil || target == nil {
		return nil, fmt.Errorf("%s: chained session needs both relay and target nodes", ErrorCodeNodeCredentials)
	}
	relayDialer, err := embedded.New(relay.node, "relay")
	if err != nil {
		return nil, err
	}
	targetDialer, err := embedded.NewThrough(target.node, "probe-0", relayDialer)
	if err != nil {
		_ = relayDialer.Close()
		return nil, err
	}
	s := &session{
		names:    map[string]string{nodeID: "probe-0"},
		fetchers: map[string]FetchFunc{nodeID: r.newNodeFetcher(targetDialer)},
		dialers:  []*embedded.Dialer{targetDialer, relayDialer},
	}
	return &InspectionSession{inner: s, runner: r, nodeID: nodeID}, nil
}

// Fetch validates the target and performs one bounded request through the
// selected node.
func (s *InspectionSession) Fetch(ctx context.Context, rawURL string, limit int64) (*http.Response, error) {
	return s.FetchWithHeaders(ctx, rawURL, nil, limit)
}

// FetchWithHeaders is Fetch with additional request headers (for subscription
// downloads through a node). The embedded dialer carries the request without
// any local proxy authentication hop.
func (s *InspectionSession) FetchWithHeaders(ctx context.Context, rawURL string, headers map[string]string, limit int64) (*http.Response, error) {
	if s == nil || s.inner == nil || s.runner == nil {
		return nil, fmt.Errorf("detection: inspection session not initialised")
	}
	if err := s.runner.ValidateTargetURL(ctx, rawURL); err != nil {
		return nil, fmt.Errorf("detection: inspect target: %w", err)
	}
	fetch := s.inner.fetchFor(s.nodeID)
	if fetch == nil {
		return nil, fmt.Errorf("detection: no fetcher configured")
	}
	header := make(http.Header, len(headers))
	for key, value := range headers {
		header.Set(key, value)
	}
	return fetch(ctx, rawURL, header, limit)
}

// FetchViaNode opens one short-lived session for the node, fetches rawURL
// through it and closes the session. It implements the ingest NodeFetcher
// port for sources configured to download through a proxy node.
func (r *Runner) FetchViaNode(ctx context.Context, scope tenancy.Scope, nodeID, rawURL string, headers map[string]string, limit int64) (*http.Response, error) {
	if r == nil {
		return nil, fmt.Errorf("detection: runner not initialised")
	}
	session, err := r.StartInspectionSession(ctx, scope, nodeID)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	return session.FetchWithHeaders(ctx, rawURL, headers, limit)
}

// Close releases the node's embedded proxy adapter and its resources.
func (s *InspectionSession) Close() {
	if s == nil {
		return
	}
	s.inner.Close()
}

// ReadBounded reads at most limit bytes from a response body.
func ReadBounded(body io.Reader, limit int64) ([]byte, error) {
	return readBounded(body, limit)
}

// SanitizeEvidence removes control characters and bounds text for storage.
func SanitizeEvidence(s string) string {
	return sanitizeEvidence(s)
}

func (r *Runner) RequestTimeout() time.Duration { return r.cfg.RequestTimeout }
func (r *Runner) MaxBodyBytes() int64           { return r.cfg.MaxBodyBytes }
