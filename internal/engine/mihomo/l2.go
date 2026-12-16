// L2/L3 probes on the same Mihomo process.
//
// One process serves both levels through its mixed HTTP port. Before each
// target, the adapter switches the selector proxy group to that target via the
// external controller:
//
//	PUT /proxies/{group}  {"name": "<target>"}
//
// and then issues an ordinary HTTP request through the mixed port. Because the
// mixed port has one current selection, L2/L3 runs are serialized per engine
// (Engine.l2mu); L1 uses the controller delay API and keeps its parallel
// worker pool.
//
// L2 fetches ExitURL and parses the exit IP, country, ASN and IP type. L3 is
// attempted only after L2 succeeds, downloads SpeedURL with a hard byte cap and
// measures TTFB plus throughput. `no_speedtest` is a caller concern and is
// expressed per target with L2Target.SkipSpeedtest.
//
// Mixing L1 and L2/L3 on one Engine is rejected: L1 starts the process without
// a selector group, and the group is fixed in the rendered config. Use
// ProbeL2L3Batch (or a dedicated New engine) for L2/L3.
package mihomo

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
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"nodehub/internal/domain"
)

// Defaults for L2/L3 Config fields left zero.
const (
	DefaultExitURL        = "https://ipinfo.io/json"
	DefaultSpeedURL       = "https://speed.cloudflare.com/__down?bytes=1000000"
	DefaultSpeedBytes     = 1_000_000
	DefaultMaxSpeedBytes  = 5 * 1024 * 1024
	DefaultL2Timeout      = 10 * time.Second
	DefaultL3Timeout      = 20 * time.Second
	DefaultProxyGroupName = "nodehub-probe"

	// maxExitBodyBytes bounds the exit-info JSON. Real exit endpoints return a
	// few hundred bytes.
	maxExitBodyBytes = 64 << 10
	// maxErrorBodyBytes bounds how much of an error response is echoed into a
	// message. The result is sanitized and truncated again by sanitizeMessage.
	maxErrorBodyBytes = 512
)

// IP type values stored in probe_results.ip_type. They are only ever derived
// from explicit provider data; a country code never implies a type.
const (
	IPTypeResidential = "residential"
	IPTypeDatacenter  = "datacenter"
	IPTypeMobile      = "mobile"
)

// Stable L2/L3 error codes. Callers must classify by code, never by parsing
// ErrorMessage. ErrorCodeControllerUnreachable is shared with L1.
const (
	ErrorCodeL2HTTP    = "l2_http_error"
	ErrorCodeL2Timeout = "l2_timeout"
	ErrorCodeL2Parse   = "l2_parse_error"
	ErrorCodeL3HTTP    = "l3_http_error"
	ErrorCodeL3Timeout = "l3_timeout"
)

// L2Target is one node plus the per-target speedtest switch. Embedding Target
// keeps it compatible with the L1 target shape.
type L2Target struct {
	Target
	SkipSpeedtest bool
}

// SpeedResult is the L3 observation. Skipped is true when the caller set
// L2Target.SkipSpeedtest; the other fields are zero in that case.
type SpeedResult struct {
	OK            bool
	Skipped       bool
	TTFBMS        *int
	ThroughputBPS *int64
	BytesDown     int64
	Capped        bool
	ErrorCode     string
	ErrorMessage  string
	DurationMS    int
}

// L2L3Result is one L2 observation (plus optional L3). OK covers L2 only;
// inspect Speed for L3. ExitIP/Country/ASN/IPType are the values that map onto
// probe_results columns. LatencyMS is time to response headers (TTFB); BytesDown
// is the exit-info body size. DurationMS is the whole target (L2 + L3).
type L2L3Result struct {
	NodeID       string
	OK           bool
	ExitIP       string
	Country      string
	ASN          int
	IPType       string
	Org          string
	LatencyMS    *int
	BytesDown    int64
	ErrorCode    string
	ErrorMessage string
	DurationMS   int
	Speed        *SpeedResult
}

// ProbeL2L3Batch starts one engine for the batch, runs L2/L3 for every target
// and stops the engine. It is the one-shot entry point for worker shards.
func ProbeL2L3Batch(ctx context.Context, cfg Config, targets []L2Target) ([]L2L3Result, error) {
	engine, err := New(cfg)
	if err != nil {
		return nil, err
	}
	results, probeErr := engine.ProbeL2L3(ctx, targets)
	closeErr := engine.Close()
	if probeErr != nil {
		return results, probeErr
	}
	return results, closeErr
}

// ProbeL2L3 runs L2/L3 for every target on this engine. Results match the
// target order. Selection is serialized through the engine's mixed port; the
// first call starts the process with the selector group from Config.
func (e *Engine) ProbeL2L3(ctx context.Context, targets []L2Target) ([]L2L3Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(targets) > MaxBatchSize {
		return nil, fmt.Errorf("%w: got %d targets", ErrBatchTooLarge, len(targets))
	}
	if len(targets) == 0 {
		return []L2L3Result{}, nil
	}

	group := e.proxyGroupName()
	plain := make([]Target, len(targets))
	for i := range targets {
		plain[i] = targets[i].Target
	}

	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil, ErrClosed
	}
	if err := e.ensureStartedForGroupLocked(ctx, plain, group); err != nil {
		e.mu.Unlock()
		return nil, err
	}
	e.mu.Unlock()

	e.l2mu.Lock()
	defer e.l2mu.Unlock()

	results := make([]L2L3Result, len(targets))
	for i, target := range targets {
		if err := ctx.Err(); err != nil {
			for j := i; j < len(targets); j++ {
				results[j] = L2L3Result{
					NodeID:       targets[j].NodeID,
					ErrorCode:    ErrorCodeL2Timeout,
					ErrorMessage: sanitizeMessage("probe canceled: "+err.Error(), targets[j].Node),
				}
			}
			return results, err
		}
		results[i] = e.probeL2L3One(ctx, group, target)
	}
	return results, nil
}

func (e *Engine) probeL2L3One(parent context.Context, group string, target L2Target) (res L2L3Result) {
	start := time.Now()
	res.NodeID = target.NodeID
	defer func() {
		res.DurationMS = elapsedMS(start)
	}()

	name := strings.TrimSpace(target.Name)
	if name == "" {
		res.ErrorCode = ErrorCodeL2Parse
		res.ErrorMessage = "empty probe name"
		return res
	}

	l2Ctx, cancel := context.WithTimeout(parent, e.l2Timeout())
	defer cancel()

	if code, message := e.selectProxy(l2Ctx, group, name, target.Node); code != "" {
		res.ErrorCode, res.ErrorMessage = code, message
		return res
	}

	client := e.mixedClient()
	obs, err := e.fetchBody(l2Ctx, client, e.cfg.ExitURL, maxExitBodyBytes)
	if err != nil {
		res.ErrorCode, res.ErrorMessage = classifyFetchError(l2Ctx, err, target.Node, ErrorCodeL2Timeout, ErrorCodeL2HTTP)
		return res
	}
	res.LatencyMS = msPtr(obs.ttfb)
	res.BytesDown = obs.bytes

	if obs.status < http.StatusOK || obs.status >= http.StatusMultipleChoices {
		res.ErrorCode = ErrorCodeL2HTTP
		res.ErrorMessage = sanitizeMessage(fmt.Sprintf("exit endpoint status %d: %s", obs.status, errorSnippet(obs.body)), target.Node)
		return res
	}

	info, err := parseExitInfo(obs.body)
	if err != nil {
		res.ErrorCode = ErrorCodeL2Parse
		res.ErrorMessage = sanitizeMessage(err.Error(), target.Node)
		return res
	}
	res.OK = true
	res.ExitIP = info.ip
	res.Country = info.country
	res.ASN = info.asn
	res.IPType = info.ipType
	res.Org = info.org

	// L3 is only spent after a successful L2; a proxy that cannot even report
	// its exit is not worth the measurement traffic.
	if !e.cfg.L3Enabled {
		return res
	}
	if target.SkipSpeedtest {
		res.Speed = &SpeedResult{Skipped: true}
		return res
	}
	res.Speed = e.probeSpeed(parent, client, target.Node)
	return res
}

// selectProxy switches the selector group to name via the external controller.
// It returns a stable error code and sanitized message, or "" on success.
func (e *Engine) selectProxy(ctx context.Context, group, name string, node *domain.Node) (string, string) {
	payload, err := json.Marshal(map[string]string{"name": name})
	if err != nil {
		return ErrorCodeL2Parse, sanitizeMessage("encode selection: "+err.Error(), node)
	}
	endpoint := e.controllerURL + "/proxies/" + url.PathEscape(group)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, bytes.NewReader(payload))
	if err != nil {
		return ErrorCodeL2Parse, sanitizeMessage("build selection request: "+err.Error(), node)
	}
	req.Header.Set("Content-Type", "application/json")
	e.authorize(req)

	resp, err := e.client().Do(req)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
			return ErrorCodeL2Timeout, sanitizeMessage("selection timed out: "+err.Error(), node)
		}
		return ErrorCodeControllerUnreachable, sanitizeMessage("controller unreachable: "+err.Error(), node)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBodyBytes))
		_ = resp.Body.Close()
	}()

	if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
		return "", ""
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
	if resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusGatewayTimeout {
		return ErrorCodeL2Timeout, sanitizeMessage(fmt.Sprintf("controller status %d: %s", resp.StatusCode, errorSnippet(body)), node)
	}
	return ErrorCodeL2HTTP, sanitizeMessage(fmt.Sprintf("controller status %d: %s", resp.StatusCode, errorSnippet(body)), node)
}

// probeSpeed downloads SpeedURL with a hard cap and measures TTFB and
// throughput in bits per second over the body read.
func (e *Engine) probeSpeed(parent context.Context, client *http.Client, node *domain.Node) *SpeedResult {
	res := &SpeedResult{}
	start := time.Now()
	defer func() {
		res.DurationMS = elapsedMS(start)
	}()

	ctx, cancel := context.WithTimeout(parent, e.l3Timeout())
	defer cancel()

	obs, err := e.download(ctx, client, e.cfg.SpeedURL, e.speedLimit())
	res.TTFBMS = msPtr(obs.ttfb)
	res.BytesDown = obs.bytes
	res.Capped = obs.capped
	if err != nil {
		res.ErrorCode, res.ErrorMessage = classifyFetchError(ctx, err, node, ErrorCodeL3Timeout, ErrorCodeL3HTTP)
		return res
	}
	if obs.status < http.StatusOK || obs.status >= http.StatusMultipleChoices {
		res.ErrorCode = ErrorCodeL3HTTP
		res.ErrorMessage = sanitizeMessage(fmt.Sprintf("speed endpoint status %d", obs.status), node)
		return res
	}
	if obs.bytes == 0 {
		res.ErrorCode = ErrorCodeL3HTTP
		res.ErrorMessage = "speed endpoint returned an empty body"
		return res
	}

	elapsed := obs.bodyDuration
	if elapsed <= 0 {
		// A very fast read can round to zero on hosts with coarse timers; fall
		// back to the whole request, then to a floor so throughput is still
		// reported for a successful non-empty download.
		elapsed = time.Since(start)
	}
	if elapsed <= 0 {
		elapsed = time.Microsecond
	}
	bps := int64(float64(obs.bytes*8) / elapsed.Seconds())
	res.ThroughputBPS = &bps
	res.OK = true
	return res
}

// fetchObservation is the common HTTP measurement result.
type fetchObservation struct {
	ttfb         time.Duration // request start to response headers
	bodyDuration time.Duration // response headers to body completion
	bytes        int64
	capped       bool
	status       int
	body         []byte // only populated by fetchBody
}

func (e *Engine) fetchBody(ctx context.Context, client *http.Client, rawURL string, limit int64) (fetchObservation, error) {
	var obs fetchObservation
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return obs, err
	}
	req.Header.Set("User-Agent", "NodeHub-probe/1")

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return obs, err
	}
	defer resp.Body.Close()
	obs.ttfb = time.Since(start)
	obs.status = resp.StatusCode

	bodyStart := time.Now()
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	obs.bodyDuration = time.Since(bodyStart)
	obs.capped = int64(len(data)) > limit
	if obs.capped {
		data = data[:limit]
	}
	obs.bytes = int64(len(data))
	obs.body = data
	return obs, readErr
}

func (e *Engine) download(ctx context.Context, client *http.Client, rawURL string, limit int64) (fetchObservation, error) {
	var obs fetchObservation
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return obs, err
	}
	req.Header.Set("User-Agent", "NodeHub-probe/1")

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return obs, err
	}
	defer resp.Body.Close()
	obs.ttfb = time.Since(start)
	obs.status = resp.StatusCode

	bodyStart := time.Now()
	n, readErr := io.Copy(io.Discard, io.LimitReader(resp.Body, limit+1))
	obs.bodyDuration = time.Since(bodyStart)
	obs.capped = n > limit
	obs.bytes = n
	if obs.capped {
		obs.bytes = limit
	}
	return obs, readErr
}

// mixedClient returns a client whose HTTP and CONNECT traffic goes through the
// engine's mixed port. Keep-alives are disabled because a pooled connection
// could otherwise stay bound to a previous group selection.
func (e *Engine) mixedClient() *http.Client {
	proxy := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(e.mixedPort))}
	return &http.Client{
		Transport: &http.Transport{
			Proxy:              http.ProxyURL(proxy),
			DisableKeepAlives:  true,
			DisableCompression: true,
		},
	}
}

func (e *Engine) proxyGroupName() string {
	if group := strings.TrimSpace(e.cfg.ProxyGroupName); group != "" {
		return group
	}
	return DefaultProxyGroupName
}

func (e *Engine) l2Timeout() time.Duration {
	if e.cfg.L2Timeout > 0 {
		return e.cfg.L2Timeout
	}
	return DefaultL2Timeout
}

func (e *Engine) l3Timeout() time.Duration {
	if e.cfg.L3Timeout > 0 {
		return e.cfg.L3Timeout
	}
	return DefaultL3Timeout
}

// speedLimit is the smaller of the requested payload and the hard cap.
func (e *Engine) speedLimit() int64 {
	limit := e.cfg.MaxSpeedBytes
	if limit <= 0 {
		limit = DefaultMaxSpeedBytes
	}
	if e.cfg.SpeedBytes > 0 && e.cfg.SpeedBytes < limit {
		limit = e.cfg.SpeedBytes
	}
	return limit
}

// exitInfo is the subset of an exit-info JSON document the platform stores.
type exitInfo struct {
	ip      string
	country string
	asn     int
	ipType  string
	org     string
}

// parseExitInfo accepts the common fields returned by ipinfo.io and similar
// services. It never infers anything from country.
func parseExitInfo(data []byte) (exitInfo, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return exitInfo{}, fmt.Errorf("invalid exit JSON: %w", err)
	}
	ip := strings.TrimSpace(stringValue(raw["ip"]))
	if ip == "" {
		return exitInfo{}, errors.New("exit JSON is missing ip")
	}
	if net.ParseIP(ip) == nil {
		return exitInfo{}, fmt.Errorf("exit JSON has invalid ip %q", ip)
	}
	org := strings.TrimSpace(stringValue(raw["org"]))
	return exitInfo{
		ip:      ip,
		country: strings.TrimSpace(stringValue(raw["country"])),
		asn:     parseASN(raw["asn"], org),
		ipType:  inferIPType(raw),
		org:     org,
	}, nil
}

// asnPattern matches "AS15169" inside org strings such as
// "AS15169 Google LLC".
var asnPattern = regexp.MustCompile(`(?i)\bAS(\d{1,10})\b`)

func parseASN(field any, org string) int {
	if asn := parseASNValue(field); asn > 0 {
		return asn
	}
	return parseASNString(org)
}

func parseASNValue(v any) int {
	switch t := v.(type) {
	case float64:
		if t > 0 {
			return int(t)
		}
	case int:
		if t > 0 {
			return t
		}
	case string:
		return parseASNString(t)
	case map[string]any:
		return parseASNValue(t["asn"])
	}
	return 0
}

func parseASNString(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if n, err := strconv.Atoi(s); err == nil && n > 0 {
		return n
	}
	if m := asnPattern.FindStringSubmatch(s); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return n
		}
	}
	return 0
}

// inferIPType only uses explicit provider fields. It deliberately ignores
// country and never guesses.
func inferIPType(raw map[string]any) string {
	for _, key := range []string{"ip_type", "iptype", "ipType", "usage_type", "usageType"} {
		if t := normalizeIPType(stringValue(raw[key])); t != "" {
			return t
		}
	}
	if company, ok := raw["company"].(map[string]any); ok {
		if t := normalizeIPType(stringValue(company["type"])); t != "" {
			return t
		}
	}
	if b, ok := raw["is_datacenter"].(bool); ok && b {
		return IPTypeDatacenter
	}
	if b, ok := raw["is_mobile"].(bool); ok && b {
		return IPTypeMobile
	}
	return ""
}

func normalizeIPType(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "residential":
		return IPTypeResidential
	case "datacenter", "data_center", "data-center", "hosting", "host":
		return IPTypeDatacenter
	case "mobile", "cellular":
		return IPTypeMobile
	default:
		return ""
	}
}

func classifyFetchError(ctx context.Context, err error, node *domain.Node, timeoutCode, httpCode string) (string, string) {
	if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
		return timeoutCode, sanitizeMessage("probe request timed out: "+err.Error(), node)
	}
	return httpCode, sanitizeMessage("probe request failed: "+err.Error(), node)
}

func stringValue(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case json.Number:
		return t.String()
	default:
		return fmt.Sprint(t)
	}
}

func errorSnippet(body []byte) string {
	text := strings.TrimSpace(string(body))
	if len(text) > maxErrorBodyBytes {
		text = text[:maxErrorBodyBytes] + "..."
	}
	return text
}

func msPtr(d time.Duration) *int {
	ms := d.Milliseconds()
	if ms < 0 {
		ms = 0
	}
	v := int(ms)
	return &v
}
