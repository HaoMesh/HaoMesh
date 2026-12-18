// Package detection executes configured unlock-detection plans. Nodes dial
// in-process through the embedded mihomo proxy adapters (no child process,
// no temp config, no loopback mixed-port), behind the shared netguard policy.
// No persistent listener is created and no provider list is hard-coded.
package detection

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"haomesh/internal/domain"
	"haomesh/internal/engine/embedded"
	"haomesh/internal/netguard"
	"haomesh/internal/tenancy"
)

const (
	// DefaultTimeout bounds one target HTTP request.
	DefaultTimeout = 10 * time.Second
	// DefaultMaxBodyBytes bounds how much response text is read for marker
	// matching and evidence.
	DefaultMaxBodyBytes = 64 << 10
	// MinIntervalSec is the smallest configurable plan interval.
	MinIntervalSec = 300 // mirrors store.MinDetectionIntervalSec; storage enforces the same floor
	// DefaultIntervalSec is used when a plan supplies zero.
	DefaultIntervalSec = 300
	// MaxNodesPerRun bounds stored rows for one plan run.
	MaxNodesPerRun = 500
	// GroupName is the selector group rendered into the engine config.
	GroupName       = "haomesh-detection"
	maxEngineOutput = 8 << 10
)

// Status values stored in detection_results.
const (
	StatusGranted = "granted"
	StatusBlocked = "blocked"
	StatusUnknown = "unknown"
)

// Stable error codes. Callers classify by code, never by evidence text.
const (
	ErrorCodeInvalidTarget   = "invalid_target"
	ErrorCodeTimeout         = "timeout"
	ErrorCodeEngine          = "engine_error"
	ErrorCodeNodeCredentials = "node_credentials_unavailable"
)

var regionBlockPattern = regexp.MustCompile(`(?i)(not available in your (country|region)|not available in your area|unavailable in your region|due to (geo|regional) restrictions|region.{0,20}(block|restrict)|geo.{0,20}block)`)

// Target is one configured check with its validated URL and marker.
type Target struct {
	Name         string
	URL          string
	ExpectMarker string
}

// Observation is one (node,target) classification.
type Observation struct {
	NodeID     string
	Target     string
	Status     string
	Evidence   string
	HTTPStatus *int
	DurationMS int
	ErrorCode  string
}

// NodeCredentials is the decrypted credential set needed to render a proxy.
type NodeCredentials struct {
	Method   string `json:"method,omitempty"`
	UUID     string `json:"uuid,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Flow     string `json:"flow,omitempty"`
}

// NodeSource supplies the canonical node and credentials for a tenant-scoped
// node id. The composition root wires this to store + secret.Box.
type NodeSource interface {
	Node(ctx context.Context, scope tenancy.Scope, nodeID string) (*domain.Node, *NodeCredentials, error)
}

// Plan is the engine-local execution input. It deliberately does not carry
// scheduling metadata; the scheduler resolves the scope and persists results
// through the two ports below.
type Plan struct {
	ID              string
	ScopeExpression string
	Targets         []Target
}

// NodeResolver expands a plan scope expression to tenant node ids.
type NodeResolver interface {
	ResolveNodes(ctx context.Context, scope tenancy.Scope, expression string) ([]string, error)
}

// ResultRecord is one observation ready for persistence.
type ResultRecord struct {
	PlanID     string
	NodeID     string
	Target     string
	Status     string
	Evidence   string
	HTTPStatus *int
	DurationMS int
	ProbedAt   time.Time
}

// ResultSink persists one observation. Failures are logged and do not abort
// the remaining (node,target) pairs.
type ResultSink interface {
	SaveResult(ctx context.Context, scope tenancy.Scope, result ResultRecord) error
}

// FetchFunc performs one bounded GET. Tests inject an httptest-backed client;
// production uses a client pinned to the short-lived engine's mixed port.
type FetchFunc func(ctx context.Context, rawURL string, headers http.Header, bodyLimit int64) (*http.Response, error)

// Config controls one plan execution.
type Config struct {
	Binary          string
	StartupTimeout  time.Duration
	StopGrace       time.Duration
	RequestTimeout  time.Duration
	MaxBodyBytes    int64
	AllowPrivateURL bool // test-only; never bound to an environment variable
	// Fetch overrides the network path. It is set only in unit tests.
	Fetch FetchFunc
}

// Runner executes plans through short-lived Mihomo processes.
type Runner struct {
	cfg    Config
	nodes  NodeSource
	logger *slog.Logger
	guard  *netguard.Guard
}

func NewRunner(cfg Config, nodes NodeSource, logger *slog.Logger) *Runner {
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = DefaultTimeout
	}
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = DefaultMaxBodyBytes
	}
	if cfg.StartupTimeout <= 0 {
		cfg.StartupTimeout = 20 * time.Second
	}
	if cfg.StopGrace <= 0 {
		cfg.StopGrace = 8 * time.Second
	}
	return &Runner{
		cfg:    cfg,
		nodes:  nodes,
		logger: logger,
		guard:  netguard.New(netguard.Config{AllowPrivate: cfg.AllowPrivateURL}),
	}
}

// Classify is the pure decision rule: HTTP 200 + expected marker (or no marker
// configured) is granted; 403 or explicit region-block text is blocked;
// everything else is unknown. Status is never inferred from country or IP.
func Classify(httpStatus int, body []byte, expectMarker string) string {
	if httpStatus == http.StatusForbidden {
		return StatusBlocked
	}
	if regionBlockPattern.Match(body) {
		return StatusBlocked
	}
	if httpStatus == http.StatusNoContent && strings.TrimSpace(expectMarker) == "" {
		// Common connectivity targets (for example generate_204) return 204
		// with no body; treat them as granted when no marker is configured.
		return StatusGranted
	}
	if httpStatus != http.StatusOK {
		return StatusUnknown
	}
	marker := strings.TrimSpace(expectMarker)
	if marker == "" {
		return StatusGranted
	}
	if bytes.Contains(body, []byte(marker)) {
		return StatusGranted
	}
	return StatusUnknown
}

// ValidateTargetURL applies netguard before the URL reaches any proxy or HTTP
// client. Only http/https URLs with a public host and no credentials pass.
func (r *Runner) ValidateTargetURL(ctx context.Context, rawURL string) error {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("detection: invalid URL: %v", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("detection: scheme must be http or https")
	}
	if parsed.User != nil {
		return errors.New("detection: URL must not contain credentials")
	}
	host := parsed.Hostname()
	if host == "" {
		return errors.New("detection: URL has no host")
	}
	if _, err := r.guard.ResolveAndCheck(ctx, host); err != nil {
		return fmt.Errorf("detection: target host rejected: %v", err)
	}
	return nil
}

// RunPlan executes every (node,target) pair and stores each observation. One
// plan at a time is expected; the scheduler owns the single-flight lock.
func (r *Runner) RunPlan(ctx context.Context, scope tenancy.Scope, plan Plan, resolver NodeResolver, sink ResultSink) ([]Observation, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if resolver == nil {
		return nil, errors.New("detection: nil node resolver")
	}
	if sink == nil {
		return nil, errors.New("detection: nil result sink")
	}
	nodeIDs, err := resolver.ResolveNodes(ctx, scope, plan.ScopeExpression)
	if err != nil {
		return nil, fmt.Errorf("detection: resolve scope: %w", err)
	}
	if len(nodeIDs) > MaxNodesPerRun {
		nodeIDs = nodeIDs[:MaxNodesPerRun]
	}
	observations := make([]Observation, 0, len(nodeIDs)*len(plan.Targets))
	if len(nodeIDs) == 0 || len(plan.Targets) == 0 {
		return observations, nil
	}

	session, err := r.startSession(ctx, scope, nodeIDs)
	if err != nil {
		return nil, err
	}
	if session != nil {
		defer session.Close()
	}

	for _, nodeID := range nodeIDs {
		if err := ctx.Err(); err != nil {
			return observations, err
		}
		usable := session.hasNode(nodeID)
		for _, target := range plan.Targets {
			var obs Observation
			if usable {
				obs = r.observe(ctx, nodeID, session.proxyName(nodeID), target, session)
			} else {
				// The node was skipped while building the engine config (for
				// example, its credential envelope could not be decrypted).
				// Never select a proxy that was not rendered: mihomo would
				// answer 400 and hide the real cause.
				obs = Observation{
					NodeID:    nodeID,
					Target:    target.Name,
					Status:    StatusUnknown,
					Evidence:  "node credentials unavailable",
					ErrorCode: ErrorCodeNodeCredentials,
				}
			}
			observations = append(observations, obs)
			if err := sink.SaveResult(ctx, scope, ResultRecord{
				PlanID:     plan.ID,
				NodeID:     nodeID,
				Target:     obs.Target,
				Status:     obs.Status,
				Evidence:   obs.Evidence,
				HTTPStatus: obs.HTTPStatus,
				DurationMS: obs.DurationMS,
				ProbedAt:   time.Now().UTC(),
			}); err != nil && r.logger != nil {
				r.logger.Error("store detection result", "plan_id", plan.ID, "node_id", nodeID, "error", err)
			}
		}
	}
	return observations, nil
}

// session owns one embedded dialer per rendered node plus its HTTP fetchers.
// There is no child process, temp directory or mixed-port: every node dials
// in-process through mihomo's proxy adapter and nodes can be fetched
// concurrently without a shared selector lock.
type session struct {
	names    map[string]string
	fetch    FetchFunc // test hook or shared fetcher (all nodes)
	fetchers map[string]FetchFunc
	dialers  []*embedded.Dialer
}

func (s *session) proxyName(nodeID string) string {
	if s == nil {
		return "probe"
	}
	if name, ok := s.names[nodeID]; ok {
		return name
	}
	return "probe"
}

// hasNode reports whether the node was rendered into this session's config.
// A node whose credentials could not be loaded is absent and must not be
// selected through the controller.
func (s *session) hasNode(nodeID string) bool {
	if s == nil {
		return false
	}
	_, ok := s.names[nodeID]
	return ok
}

// fetchFor returns the node's own fetcher, falling back to the shared fetch
// hook used by unit tests.
func (s *session) fetchFor(nodeID string) FetchFunc {
	if s == nil {
		return nil
	}
	if s.fetchers != nil {
		if f, ok := s.fetchers[nodeID]; ok {
			return f
		}
		if s.fetch == nil {
			return nil
		}
	}
	return s.fetch
}

func (s *session) Close() {
	if s == nil {
		return
	}
	for _, d := range s.dialers {
		_ = d.Close()
	}
	s.dialers = nil
}

// sessionTarget is one node ready for dialing plus its stable proxy name.
type sessionTarget struct {
	nodeID string
	name   string
	node   *domain.Node
}

// loadSessionTargets resolves the tenant nodes that can be rendered and
// assigns proxy names from the renderable slice, not the original scope
// order, so skipping an unusable node cannot shift later names.
func (r *Runner) loadSessionTargets(ctx context.Context, scope tenancy.Scope, nodeIDs []string) []sessionTarget {
	out := make([]sessionTarget, 0, len(nodeIDs))
	for _, nodeID := range nodeIDs {
		node, creds, err := r.nodes.Node(ctx, scope, nodeID)
		if err != nil {
			if r.logger != nil {
				r.logger.Warn("detection node unavailable", "node_id", nodeID, "error", err)
			}
			continue
		}
		if creds != nil {
			node.Method, node.UUID, node.Username, node.Password, node.Flow =
				creds.Method, creds.UUID, creds.Username, creds.Password, creds.Flow
		}
		out = append(out, sessionTarget{
			nodeID: nodeID,
			name:   "probe-" + strconv.Itoa(len(out)),
			node:   node,
		})
	}
	return out
}

// loadSessionNodes returns the renderable nodes and their assigned proxy
// names. Skipped nodes are absent from the map and reported by RunPlan.
func (r *Runner) loadSessionNodes(ctx context.Context, scope tenancy.Scope, nodeIDs []string) ([]*domain.Node, map[string]string) {
	targets := r.loadSessionTargets(ctx, scope, nodeIDs)
	nodes := make([]*domain.Node, 0, len(targets))
	names := make(map[string]string, len(targets))
	for _, t := range targets {
		nodes = append(nodes, t.node)
		names[t.nodeID] = t.name
	}
	return nodes, names
}

// startSession builds one embedded dialer per selected node when no test
// fetch hook is set. Nothing is spawned and nothing listens on a port.
func (r *Runner) startSession(ctx context.Context, scope tenancy.Scope, nodeIDs []string) (*session, error) {
	if r.cfg.Fetch != nil {
		names := make(map[string]string, len(nodeIDs))
		for _, id := range nodeIDs {
			names[id] = "probe"
		}
		return &session{names: names, fetch: r.cfg.Fetch}, nil
	}
	targets := r.loadSessionTargets(ctx, scope, nodeIDs)
	if len(targets) == 0 {
		return nil, fmt.Errorf("%s: no usable nodes in scope", ErrorCodeNodeCredentials)
	}
	s := &session{
		names:    make(map[string]string, len(targets)),
		fetchers: make(map[string]FetchFunc, len(targets)),
	}
	for _, t := range targets {
		dialer, err := embedded.New(t.node, t.name)
		if err != nil {
			if r.logger != nil {
				r.logger.Warn("detection node dialer unavailable", "node_id", t.nodeID, "error", err)
			}
			continue
		}
		s.dialers = append(s.dialers, dialer)
		s.names[t.nodeID] = t.name
		s.fetchers[t.nodeID] = r.newNodeFetcher(dialer)
	}
	if len(s.names) == 0 {
		s.Close()
		return nil, fmt.Errorf("%s: no usable nodes in scope", ErrorCodeEngine)
	}
	return s, nil
}

// newNodeFetcher builds the HTTP client for one embedded dialer. Redirects
// are re-validated through netguard and /generate_204 probes never follow
// them silently (Google /sorry CAPTCHA pages and captive portals must
// classify as non-204).
func (r *Runner) newNodeFetcher(dialer *embedded.Dialer) FetchFunc {
	transport := &http.Transport{
		DialContext:        dialer.DialContext,
		DisableKeepAlives:  true,
		DisableCompression: true,
		ForceAttemptHTTP2:  true,
	}
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if err := r.ValidateTargetURL(req.Context(), req.URL.String()); err != nil {
				return err
			}
			if len(via) > 0 && strings.Contains(strings.ToLower(via[0].URL.Path), "generate_204") {
				return http.ErrUseLastResponse
			}
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			return nil
		},
	}
	return func(ctx context.Context, rawURL string, headers http.Header, _ int64) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		for key, values := range headers {
			for _, value := range values {
				req.Header.Add(key, value)
			}
		}
		return client.Do(req)
	}
}

// observe classifies one target through the selected proxy.
func (r *Runner) observe(ctx context.Context, nodeID, proxyName string, target Target, session *session) Observation {
	start := time.Now()
	obs := Observation{NodeID: nodeID, Target: target.Name, Status: StatusUnknown}
	finish := func() {
		obs.DurationMS = int(time.Since(start).Milliseconds())
		if obs.DurationMS < 0 {
			obs.DurationMS = 0
		}
	}
	if err := r.ValidateTargetURL(ctx, target.URL); err != nil {
		obs.Evidence = sanitizeEvidence(err.Error())
		obs.ErrorCode = ErrorCodeInvalidTarget
		finish()
		return obs
	}
	reqCtx, cancel := context.WithTimeout(ctx, r.cfg.RequestTimeout)
	defer cancel()
	var resp *http.Response
	var err error
	if fetch := session.fetchFor(nodeID); fetch != nil {
		resp, err = fetch(reqCtx, target.URL, nil, r.cfg.MaxBodyBytes)
	} else {
		err = errors.New("detection: no fetcher configured")
	}
	if err != nil {
		obs.Evidence = sanitizeEvidence(err.Error())
		if errors.Is(err, context.DeadlineExceeded) {
			obs.ErrorCode = ErrorCodeTimeout
		} else {
			obs.ErrorCode = ErrorCodeEngine
		}
		finish()
		return obs
	}
	body, readErr := readBounded(resp.Body, r.cfg.MaxBodyBytes)
	_ = resp.Body.Close()
	status := resp.StatusCode
	obs.HTTPStatus = &status
	obs.Status = Classify(status, body, target.ExpectMarker)
	obs.Evidence = evidenceFor(obs.Status, status, body, target.ExpectMarker)
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		obs.Evidence += " (body read truncated)"
	}
	if r.logger != nil {
		r.logger.Debug("detection observation", "node_id", nodeID, "target", target.Name, "status", obs.Status)
	}
	finish()
	return obs
}

func readBounded(body io.Reader, limit int64) ([]byte, error) {
	if body == nil {
		return nil, nil
	}
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if int64(len(data)) > limit {
		return data[:limit], nil
	}
	return data, err
}

func evidenceFor(status string, httpStatus int, body []byte, marker string) string {
	trimmed := strings.TrimSpace(string(body))
	if len(trimmed) > 300 {
		trimmed = trimmed[:300]
	}
	switch status {
	case StatusGranted:
		if marker != "" {
			return "HTTP " + strconv.Itoa(httpStatus) + "; expected marker present"
		}
		return "HTTP " + strconv.Itoa(httpStatus) + "; no marker configured"
	case StatusBlocked:
		if httpStatus == http.StatusForbidden {
			return "HTTP 403 region block"
		}
		return "region block marker in response"
	default:
		if trimmed == "" {
			return "HTTP " + strconv.Itoa(httpStatus)
		}
		return "HTTP " + strconv.Itoa(httpStatus) + ": " + trimmed
	}
}

func sanitizeEvidence(s string) string {
	s = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(s))
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}
