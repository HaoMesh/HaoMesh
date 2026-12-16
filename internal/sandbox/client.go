// Package sandbox defines the narrow HTTP contract between the NodeHub
// control-plane worker and the outbound probe sandbox that runs L1 probes for
// T3/T4 nodes.
//
// The sandbox has no database connection and no tenant state. It receives a
// bounded list of nodes, checks every server address against netguard, runs one
// Mihomo batch and returns observations. Request bodies carry node credentials,
// so neither side logs them and every error crossing the boundary is sanitized.
//
// The control-plane worker only uses this package when it is explicitly
// configured with a sandbox URL and token. The URL may be http://, https:// or
// unix:///abs/path; a Unix URL is dialed over a Unix-domain socket so the
// sandbox needs no TCP listener or published port. There is no fallback: a
// sandbox failure must stay a failure (fail closed), never a direct probe from
// the worker.
package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"nodehub/internal/domain"
)

// Limits shared by the client and server. MaxTargets matches
// mihomo.MaxBatchSize so one request can never exceed one engine batch.
const (
	MaxTargets = 5000

	// MaxRequestBytes bounds the JSON request body. A 5000-target batch of
	// normal nodes is well below this; the cap primarily protects the sandbox
	// from a compromised or buggy worker.
	MaxRequestBytes int64 = 4 << 20

	// MaxResponseBytes bounds the JSON response body read by the client.
	MaxResponseBytes int64 = 4 << 20

	// DefaultTimeout is the default end-to-end request timeout.
	DefaultTimeout = 30 * time.Second

	maxErrorMessage = 300
)

// Stable result and transport error codes. Per-target codes are stored with
// probe results; errorResponse.Error carries the transport-level code.
const (
	// ErrorCodeInvalidTarget marks a target the sandbox refused before Mihomo
	// saw it: missing fields, duplicate name, unresolvable server, etc.
	ErrorCodeInvalidTarget = "sandbox_invalid_target"
	// ErrorCodeBlockedAddress marks a target whose server is loopback,
	// private, link-local, metadata, CGNAT or another non-public range.
	ErrorCodeBlockedAddress = "blocked_address"
	// ErrorCodeEngine marks a process-wide engine failure (binary missing,
	// Mihomo exited, malformed result set). It is returned as HTTP 503.
	ErrorCodeEngine = "sandbox_engine_error"
	// ErrorCodeTimeout marks an engine or request timeout. Returned as 503.
	ErrorCodeTimeout = "sandbox_timeout"
	// ErrorCodeTooManyTargets marks a request above MaxTargets.
	ErrorCodeTooManyTargets = "too_many_targets"
)

// Target is one node the worker asks the sandbox to probe. Node carries the
// credentials because L1 must render a real proxy; the body is never logged.
//
// SkipSpeedtest is carried for a future L2/L3 path. L1 does not measure
// throughput, so the current server ignores it.
type Target struct {
	NodeID        string       `json:"nodeId"`
	Name          string       `json:"name"`
	Node          *domain.Node `json:"node"`
	SkipSpeedtest bool         `json:"skipSpeedtest,omitempty"`
}

// Result is one sandbox observation. NodeID echoes the request. LatencyMS is
// nil unless OK is true. DurationMS is wall-clock time spent on the target and
// is never negative.
type Result struct {
	NodeID       string `json:"nodeId"`
	OK           bool   `json:"ok"`
	LatencyMS    *int   `json:"latencyMs,omitempty"`
	DurationMS   int    `json:"durationMs"`
	ErrorCode    string `json:"errorCode,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`
}

type probeRequest struct {
	Targets []Target `json:"targets"`
}

type probeResponse struct {
	Results []Result `json:"results"`
}

type errorResponse struct {
	Error  string `json:"error"`
	Detail string `json:"detail,omitempty"`
}

// Client calls a probe sandbox over HTTP. The zero value is not usable: URL and
// Token are required. HTTP may be nil; then a client with Timeout (or
// DefaultTimeout) is used.
//
// The client never logs request bodies, response bodies or credentials and
// keeps only stable status/error text in returned errors.
type Client struct {
	URL     string
	Token   string
	HTTP    *http.Client
	Timeout time.Duration
}

// Probe sends targets to POST /v1/probe and returns one result per target in
// request order. An empty target list returns an empty result without a
// request. A non-200 response, oversized body, malformed response or result
// count mismatch is an error; per-target failures are normal 200 results.
func (c *Client) Probe(ctx context.Context, targets []Target) ([]Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(targets) == 0 {
		return []Result{}, nil
	}
	if len(targets) > MaxTargets {
		return nil, fmt.Errorf("sandbox: %d targets exceeds maximum %d", len(targets), MaxTargets)
	}
	if strings.TrimSpace(c.Token) == "" {
		return nil, errors.New("sandbox: token is required")
	}

	endpoint, err := c.endpoint("/v1/probe")
	if err != nil {
		return nil, err
	}

	body, err := json.Marshal(probeRequest{Targets: targets})
	if err != nil {
		return nil, fmt.Errorf("sandbox: encode request: %w", err)
	}
	if int64(len(body)) > MaxRequestBytes {
		return nil, fmt.Errorf("sandbox: request body exceeds %d bytes", MaxRequestBytes)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("sandbox: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.httpClientFor(endpoint).Do(req)
	if err != nil {
		return nil, fmt.Errorf("sandbox: request failed: %w", err)
	}
	defer resp.Body.Close()

	data, err := readLimited(resp.Body, MaxResponseBytes)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sandbox: probe rejected: status %d: %s",
			resp.StatusCode, errorDetail(resp.StatusCode, data))
	}

	var payload probeResponse
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("sandbox: decode response: %w", err)
	}
	if len(payload.Results) != len(targets) {
		return nil, fmt.Errorf("sandbox: result count %d does not match target count %d",
			len(payload.Results), len(targets))
	}
	return payload.Results, nil
}

// Health calls GET /healthz. It is useful as a worker-side readiness gate
// before routing T3/T4 work to the sandbox.
func (c *Client) Health(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	endpoint, err := c.endpoint("/healthz")
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.url, nil)
	if err != nil {
		return fmt.Errorf("sandbox: build health request: %w", err)
	}
	if token := strings.TrimSpace(c.Token); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.httpClientFor(endpoint).Do(req)
	if err != nil {
		return fmt.Errorf("sandbox: health request failed: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("sandbox: unhealthy: status %d", resp.StatusCode)
	}
	return nil
}

// endpoint describes where a request is sent. A non-empty socket means the
// request is carried over a Unix-domain socket instead of TCP.
type endpoint struct {
	url    string
	socket string
}

func (c *Client) endpoint(path string) (endpoint, error) {
	base := strings.TrimSpace(c.URL)
	if base == "" {
		return endpoint{}, errors.New("sandbox: URL is required")
	}
	parsed, err := url.Parse(base)
	if err != nil {
		// Do not include the raw URL or the parse error: either could echo
		// userinfo from a misconfigured address.
		return endpoint{}, errors.New("sandbox: invalid URL")
	}
	if parsed.User != nil {
		return endpoint{}, errors.New("sandbox: URL must not contain credentials")
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		if parsed.Host == "" {
			return endpoint{}, errors.New("sandbox: URL host is required")
		}
		if parsed.RawQuery != "" || parsed.Fragment != "" {
			return endpoint{}, errors.New("sandbox: URL must not contain a query or fragment")
		}
		return endpoint{url: strings.TrimRight(base, "/") + path}, nil
	case "unix":
		socket, err := unixSocketPath(parsed)
		if err != nil {
			return endpoint{}, err
		}
		// The socket path is carried by the DialContext, not the URL, so
		// request errors cannot echo a filesystem path or credential.
		return endpoint{url: "http://unix" + path, socket: socket}, nil
	default:
		return endpoint{}, fmt.Errorf("sandbox: unsupported URL scheme %q", parsed.Scheme)
	}
}

// unixSocketPath extracts an absolute filesystem path from a unix:// URL.
// Accepted forms are unix:///abs/path (Unix) and unix:///C:/path or
// unix:C:/path (Windows). The authority form is rejected so a hostname cannot
// be mistaken for a socket path.
func unixSocketPath(parsed *url.URL) (string, error) {
	if parsed.User != nil {
		return "", errors.New("sandbox: unix URL must not contain credentials")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("sandbox: unix URL must not contain a query or fragment")
	}
	raw := parsed.Path
	if raw == "" {
		raw = parsed.Opaque
	}
	if parsed.Host != "" {
		// On Windows a drive letter is parsed as the URL authority, e.g.
		// unix://C:/path. Accept only that shape.
		if len(parsed.Host) != 2 || parsed.Host[1] != ':' || parsed.Path == "" {
			return "", errors.New("sandbox: unix URL must not include a host")
		}
		raw = parsed.Host + parsed.Path
	}
	if raw == "" {
		return "", errors.New("sandbox: unix URL requires an absolute socket path")
	}
	if strings.ContainsRune(raw, '\x00') {
		return "", errors.New("sandbox: unix socket path is invalid")
	}
	// URL paths use forward slashes. filepath.IsAbs("/C:/...") is false on
	// Windows, so drop the separator before a drive letter there.
	if !filepath.IsAbs(raw) && len(raw) > 2 && raw[0] == '/' && raw[2] == ':' {
		raw = raw[1:]
	}
	raw = filepath.FromSlash(raw)
	if !filepath.IsAbs(raw) {
		return "", errors.New("sandbox: unix URL requires an absolute socket path")
	}
	return raw, nil
}

func (c *Client) httpClientFor(ep endpoint) *http.Client {
	client := http.Client{}
	if c.HTTP != nil {
		client = *c.HTTP
	}
	if client.Timeout <= 0 {
		client.Timeout = c.Timeout
		if client.Timeout <= 0 {
			client.Timeout = DefaultTimeout
		}
	}
	if ep.socket != "" {
		// A Unix socket cannot use the default TCP transport. Keep-alives are
		// disabled because the transport is per request and has no pool to
		// clean up.
		client.Transport = newUnixTransport(ep.socket)
	}
	return &client
}

func newUnixTransport(socket string) *http.Transport {
	var transport *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = base.Clone()
	} else {
		transport = &http.Transport{}
	}
	transport.Proxy = nil
	transport.ForceAttemptHTTP2 = false
	transport.DisableKeepAlives = true
	transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		var dialer net.Dialer
		return dialer.DialContext(ctx, "unix", socket)
	}
	return transport
}

func readLimited(r io.Reader, max int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, fmt.Errorf("sandbox: read response: %w", err)
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("sandbox: response body exceeds %d bytes", max)
	}
	return data, nil
}

// errorDetail extracts only the sandbox's structured error code and detail. A
// non-JSON body is never echoed, so an unexpected proxy or engine response
// cannot smuggle credentials into a client error.
func errorDetail(status int, body []byte) string {
	var payload errorResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return http.StatusText(status)
	}
	message := strings.TrimSpace(payload.Error)
	if detail := strings.TrimSpace(payload.Detail); detail != "" {
		if message == "" {
			message = detail
		} else {
			message += ": " + detail
		}
	}
	if message == "" {
		return http.StatusText(status)
	}
	return sanitizeText(message, maxErrorMessage)
}
