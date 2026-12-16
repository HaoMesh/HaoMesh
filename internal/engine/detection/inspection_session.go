package detection

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"nodehub/internal/tenancy"
)

// MaxInspectionBodyBytes is the shared response cap for inspection checks.
const MaxInspectionBodyBytes = DefaultMaxBodyBytes

// InspectionSession exposes the existing short-lived Mihomo session to the
// node-inspection engine. It deliberately does not create a second data plane:
// the process, private work dir, controller and mixed-port are the same ones
// detection plans use. The mutex serialises controller selection because one
// select group cannot serve two different nodes at the same instant.
type InspectionSession struct {
	inner     *session
	runner    *Runner
	proxyName string
	mu        sync.Mutex
}

// StartInspectionSession starts one session for exactly one tenant node. When
// the runner has a test Fetch hook, no Mihomo process is launched.
func (r *Runner) StartInspectionSession(ctx context.Context, scope tenancy.Scope, nodeID string) (*InspectionSession, error) {
	s, err := r.startSession(ctx, scope, []string{nodeID})
	if err != nil {
		return nil, err
	}
	return &InspectionSession{inner: s, runner: r, proxyName: s.proxyName(nodeID)}, nil
}

// Fetch validates the target and performs one bounded request through the
// selected node. Both controller selection and HTTP fetch are serialised.
func (s *InspectionSession) Fetch(ctx context.Context, rawURL string, limit int64) (*http.Response, error) {
	return s.FetchWithHeaders(ctx, rawURL, nil, limit)
}

// FetchWithHeaders is Fetch with additional request headers (for subscription
// downloads through a node). Proxy authentication is still applied by the
// session's own client.
func (s *InspectionSession) FetchWithHeaders(ctx context.Context, rawURL string, headers map[string]string, limit int64) (*http.Response, error) {
	if s == nil || s.inner == nil || s.runner == nil {
		return nil, fmt.Errorf("detection: inspection session not initialised")
	}
	if err := s.runner.ValidateTargetURL(ctx, rawURL); err != nil {
		return nil, fmt.Errorf("detection: inspect target: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inner.proc != nil {
		if err := s.inner.selectProxy(ctx, s.proxyName, s.runner.cfg.RequestTimeout); err != nil {
			return nil, fmt.Errorf("detection: select inspection node: %w", err)
		}
	}
	if s.inner.fetch == nil {
		return nil, fmt.Errorf("detection: no fetcher configured")
	}
	header := make(http.Header, len(headers))
	for key, value := range headers {
		header.Set(key, value)
	}
	return s.inner.fetch(ctx, rawURL, header, limit)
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

// Close terminates the short-lived process and removes its private work dir.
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
