// Package inspection implements node-centric network identity and unlock
// checks. It reuses the short-lived Mihomo session from engine/detection and
// accepts only configured check ids and target URLs; arbitrary user URLs never
// reach a proxy or an HTTP client.
package inspection

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"haomesh/internal/engine/detection"
	"haomesh/internal/tenancy"
)

// Check ids are part of the API contract (docs/design/node-inspection.md §2).
const (
	CheckIPProperties = "ip_properties"
	CheckGeolocation  = "geolocation"
	CheckMultiGeo     = "multi_geo"
	CheckLocalNetwork = "local_network"
	CheckConnectivity = "connectivity"
	CheckAIUnlock     = "ai_unlock"
	CheckWebRTCLeak   = "webrtc_leak"
	CheckDNSLeak      = "dns_leak"
	CheckCloudflare   = "cloudflare"
	CheckCDNHit       = "cdn_hit"
)

// Status is the per-check result classification.
const (
	StatusOK      = "ok"
	StatusBlocked = "blocked"
	StatusUnknown = "unknown"
	StatusError   = "error"
)

// DefaultTargets are replaceable, never user-supplied. The JSON config keys
// match the check ids (plus "multi_geo", "connectivity", "cdn", "webrtc",
// "dns", "local_network", "cloudflare").
// defaultIPProfileTargets are queried in order. The first provider that
// reports a field wins, so ippure supplies fraudScore/residential/broadcast
// while ip-api supplies proxy/hosting/mobile flags, ipwho.is supplies
// ASN/ISP/domain and ipinfo supplies a final geolocation fallback.
var defaultIPProfileTargets = []string{
	"https://my.ippure.com/v1/info",
	"http://ip-api.com/json/?fields=status,country,countryCode,region,regionName,city,zip,lat,lon,timezone,isp,org,as,asname,mobile,proxy,hosting,query",
	"https://ipwho.is/",
	"https://ipinfo.io/json",
}

// DefaultIPProfileTargets returns a copy of the built-in IP profile sources.
func DefaultIPProfileTargets() []string {
	return append([]string(nil), defaultIPProfileTargets...)
}

// MergeIPProfileTargets places tenant-configured primary sources first and
// appends built-in enrichment providers so custom targets keep precedence while
// still filling fields they do not report (fraud score, proxy flags, domain).
func MergeIPProfileTargets(primary []string) []string {
	out := make([]string, 0, len(primary)+len(defaultIPProfileTargets))
	seen := make(map[string]struct{}, len(primary)+len(defaultIPProfileTargets))
	add := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" {
			return
		}
		if _, ok := seen[u]; ok {
			return
		}
		seen[u] = struct{}{}
		out = append(out, u)
	}
	for _, u := range primary {
		add(u)
	}
	for _, u := range defaultIPProfileTargets {
		add(u)
	}
	return out
}

var DefaultTargets = map[string][]string{
	CheckIPProperties: DefaultIPProfileTargets(),
	CheckGeolocation:  DefaultIPProfileTargets(),
	CheckMultiGeo: {
		"https://ipinfo.io/json",
		"https://api.ip2location.io/?format=json",
		"https://api.db-ip.com/v2/free/self",
		"https://ipwho.is/",
	},
	CheckLocalNetwork: {"https://www.cloudflare.com/cdn-cgi/trace"},
	CheckConnectivity: {"https://www.google.com/generate_204", "https://www.gstatic.com/generate_204", "https://www.cloudflare.com/cdn-cgi/trace"},
	CheckCloudflare:   {"https://www.cloudflare.com/cdn-cgi/trace"},
	CheckCDNHit:       {"https://www.cloudflare.com/cdn-cgi/trace"},
	CheckWebRTCLeak:   {"https://browserleaks.com/webrtc"},
	CheckDNSLeak:      {"https://dnsleaktest.com/"},
}

// RegionPattern is the default matcher for provider region-block pages.
const DefaultRegionPattern = `(?i)(not available in your (country|region)|not available in your area|unavailable in your region|due to (geo|regional) restrictions|region.{0,20}(block|restrict)|geo.{0,20}block)`

// AIProviderTarget is a configured, whitelisted provider probe. RegionPattern
// may override DefaultRegionPattern; SupportedRegions is static metadata sent
// back with the result, never inferred from country.
type AIProviderTarget struct {
	Name             string   `json:"name"`
	TagSlug          string   `json:"tagSlug,omitempty"`
	URL              string   `json:"url"`
	ExpectMarker     string   `json:"expectMarker,omitempty"`
	RegionPattern    string   `json:"regionPattern,omitempty"`
	SupportedRegions []string `json:"supportedRegions,omitempty"`
	RegionSource     string   `json:"regionSource,omitempty"`
	RegionUpdatedAt  string   `json:"regionUpdatedAt,omitempty"`
}

// DefaultAIProviders is the built-in whitelist. All markets metadata is
// illustrative static reference data and is returned as-is with provenance.
var DefaultAIProviders = []AIProviderTarget{
	{Name: "OpenAI", URL: "https://chatgpt.com/", ExpectMarker: "ChatGPT", SupportedRegions: []string{"US", "CA", "GB", "DE", "JP", "SG"}, RegionSource: "static-reference", RegionUpdatedAt: "2026-12-03"},
	{Name: "Anthropic", URL: "https://claude.ai/", ExpectMarker: "Claude", SupportedRegions: []string{"US", "CA", "GB", "AU", "NZ", "JP"}, RegionSource: "static-reference", RegionUpdatedAt: "2026-12-03"},
	{Name: "Google Gemini", URL: "https://gemini.google.com/", ExpectMarker: "Gemini", SupportedRegions: []string{"US", "CA", "GB", "IN", "JP", "BR"}, RegionSource: "static-reference", RegionUpdatedAt: "2026-12-03"},
	{Name: "Perplexity", URL: "https://www.perplexity.ai/", ExpectMarker: "Perplexity", SupportedRegions: []string{"US", "CA", "GB", "DE", "FR", "JP"}, RegionSource: "static-reference", RegionUpdatedAt: "2026-12-03"},
	{Name: "Tongyi", URL: "https://tongyi.aliyun.com/", ExpectMarker: "通义", SupportedRegions: []string{"CN"}, RegionSource: "static-reference", RegionUpdatedAt: "2026-12-03"},
	{Name: "Doubao", URL: "https://www.doubao.com/", ExpectMarker: "豆包", SupportedRegions: []string{"CN"}, RegionSource: "static-reference", RegionUpdatedAt: "2026-12-03"},
	{Name: "Wenxin", URL: "https://yiyan.baidu.com/", ExpectMarker: "文心", SupportedRegions: []string{"CN"}, RegionSource: "static-reference", RegionUpdatedAt: "2026-12-03"},
	{Name: "DeepSeek", URL: "https://chat.deepseek.com/", ExpectMarker: "DeepSeek", SupportedRegions: []string{"CN", "US", "SG"}, RegionSource: "static-reference", RegionUpdatedAt: "2026-12-03"},
}

// Config is the engine configuration. Targets and AI providers are copies so
// callers cannot mutate the built-in whitelists after construction.
type Config struct {
	Targets          map[string][]string
	AIProviders      []AIProviderTarget
	RegionPattern    string
	Timeout          time.Duration
	MaxBodyBytes     int64
	Concurrency      int
	AllowPrivateURLs bool // test-only; never bound to an environment variable

	// CNConnectivityTargets replaces Targets[CheckConnectivity] for nodes
	// whose NodeContext.CNConnectivity() is true (the transparent pool and
	// country CN). Defaults to DefaultCNConnectivityTargets.
	CNConnectivityTargets []string
	// ConnectivityHTTPSProbe is the https URL used to tell whether a CN-facing
	// node can tunnel HTTPS through CONNECT at all. Empty uses the default.
	ConnectivityHTTPSProbe string
}

// DefaultCNConnectivityTargets are the mainland-China reachable 204 endpoints
// used instead of the worldwide Google/gstatic targets for CN-facing nodes.
var DefaultCNConnectivityTargets = []string{
	"http://connect.rom.miui.com/generate_204",
	"http://connectivitycheck.platform.hicloud.com/generate_204",
	"http://www.qualcomm.cn/generate_204",
}

// DefaultConnectivityHTTPSProbe is a mainland-reachable HTTPS URL used only as
// a CONNECT capability probe for CN-facing nodes.
const DefaultConnectivityHTTPSProbe = "https://www.baidu.com/"

// Response is one structured check result.
type Response struct {
	Status   string         `json:"status"`
	Data     map[string]any `json:"data"`
	Evidence string         `json:"evidence"`
}

// Provider is a transport abstraction over the detection session. Tests
// inject an httptest-backed implementation; production passes a session.
type Provider interface {
	Fetch(ctx context.Context, rawURL string, limit int64) (*http.Response, error)
	Close()
}

// Engine runs the configured check set against one node session.
type Engine struct {
	cfg        Config
	newSession func(context.Context, tenancy.Scope, string) (Provider, error)
	guard      *urlGuard
}

// New builds an Engine. newSession must be supplied by the caller and is
// responsible for validating the node against the tenant scope.
func New(cfg Config, newSession func(context.Context, tenancy.Scope, string) (Provider, error)) *Engine {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = detection.DefaultMaxBodyBytes
	}
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 4
	}
	if cfg.RegionPattern == "" {
		cfg.RegionPattern = DefaultRegionPattern
	}
	targets := make(map[string][]string, len(DefaultTargets))
	for k, v := range DefaultTargets {
		targets[k] = append([]string(nil), v...)
	}
	for k, v := range cfg.Targets {
		targets[k] = append([]string(nil), v...)
	}
	cfg.Targets = targets
	if len(cfg.CNConnectivityTargets) == 0 {
		cfg.CNConnectivityTargets = append([]string(nil), DefaultCNConnectivityTargets...)
	}
	if strings.TrimSpace(cfg.ConnectivityHTTPSProbe) == "" {
		cfg.ConnectivityHTTPSProbe = DefaultConnectivityHTTPSProbe
	}
	// The CONNECT capability probe is not a check target; whitelist it in its
	// own internal key so the guard accepts it without adding it to the
	// regular connectivity target list.
	targets["_connectivity_https_probe"] = []string{cfg.ConnectivityHTTPSProbe}
	targets["_connectivity_cn_targets"] = append([]string(nil), cfg.CNConnectivityTargets...)
	cfg.AIProviders = append([]AIProviderTarget(nil), cfg.AIProviders...)
	if len(cfg.AIProviders) == 0 {
		cfg.AIProviders = append([]AIProviderTarget(nil), DefaultAIProviders...)
	}
	// Provider probes are checked by the same URL guard as ordinary targets.
	// Fold their URLs into the whitelist so built-in providers are usable
	// without every caller having to duplicate them into cfg.Targets.
	const providerTargetKey = "_ai_providers"
	for _, p := range cfg.AIProviders {
		if strings.TrimSpace(p.URL) == "" {
			continue
		}
		targets[providerTargetKey] = append(targets[providerTargetKey], p.URL)
	}
	pattern, err := regexp.Compile(cfg.RegionPattern)
	if err != nil {
		pattern = regexp.MustCompile(DefaultRegionPattern)
		cfg.RegionPattern = DefaultRegionPattern
	}
	return &Engine{cfg: cfg, newSession: newSession, guard: &urlGuard{allowed: cfg.Targets, allowPrivate: cfg.AllowPrivateURLs, pattern: pattern}}
}

// Run executes all requested checks concurrently up to cfg.Concurrency and
// returns a deterministic map keyed by check id.
func (e *Engine) Run(ctx context.Context, scope tenancy.Scope, nodeID string, checks []string) (map[string]Response, error) {
	return e.RunWithNodeContext(ctx, scope, nodeID, checks, NodeContext{})
}

// RunWithNodeContext is Run with the node attributes that decide which
// connectivity targets apply (CN-facing nodes use the domestic 204 list).
func (e *Engine) RunWithNodeContext(ctx context.Context, scope tenancy.Scope, nodeID string, checks []string, node NodeContext) (map[string]Response, error) {
	ctx = withNodeContext(ctx, node)
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if len(checks) == 0 {
		return nil, errors.New("inspection: no checks requested")
	}
	session, err := e.newSession(ctx, scope, nodeID)
	if err != nil {
		return nil, fmt.Errorf("inspection: start session: %w", err)
	}
	defer session.Close()
	return e.runChecksOn(ctx, session, checks), nil
}

// RunWithSession runs the requested checks through a caller-provided session
// instead of opening the node's default one. The relay recheck path builds a
// chained session (target dialled through a HK/SG/US relay) and passes it here.
func (e *Engine) RunWithSession(ctx context.Context, session Provider, checks []string, node NodeContext) map[string]Response {
	return e.runChecksOn(withNodeContext(ctx, node), session, checks)
}

func (e *Engine) runChecksOn(ctx context.Context, session Provider, checks []string) map[string]Response {
	// One inspection run can request the same provider URL from several checks
	// (ip_properties, geolocation, multi_geo, cloudflare, local_network, AI
	// providers). Cache the bounded response for this session only so each URL
	// is fetched through the node once, reducing latency and provider rate-limit
	// pressure without caching across nodes or runs.
	cachedSession := newFetchCache(session)

	sem := make(chan struct{}, e.cfg.Concurrency)
	results := make(map[string]Response, len(checks))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, id := range checks {
		id := id
		if _, ok := allowedChecks[id]; !ok {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				mu.Lock()
				results[id] = Response{Status: StatusError, Data: map[string]any{}, Evidence: detection.SanitizeEvidence(ctx.Err().Error())}
				mu.Unlock()
				return
			}
			defer func() { <-sem }()
			resp := e.runCheck(ctx, id, cachedSession)
			mu.Lock()
			results[id] = resp
			mu.Unlock()
		}()
	}
	wg.Wait()
	for _, id := range checks {
		if _, ok := results[id]; !ok {
			results[id] = Response{Status: StatusUnknown, Data: map[string]any{}, Evidence: "check not available"}
		}
	}
	return results
}

type cachedFetchEntry struct {
	done    chan struct{}
	body    []byte
	headers http.Header
	status  int
	err     error
}

// fetchCache deduplicates identical URL fetches within one Engine.Run. It
// never outlives the session and never returns a cached body to a different
// node/run.
type fetchCache struct {
	inner   Provider
	mu      sync.Mutex
	entries map[string]*cachedFetchEntry
}

func newFetchCache(inner Provider) *fetchCache {
	return &fetchCache{inner: inner, entries: make(map[string]*cachedFetchEntry)}
}

func (c *fetchCache) Close() {}

func (c *fetchCache) Fetch(ctx context.Context, rawURL string, limit int64) (*http.Response, error) {
	c.mu.Lock()
	entry, ok := c.entries[rawURL]
	if !ok {
		entry = &cachedFetchEntry{done: make(chan struct{})}
		c.entries[rawURL] = entry
	}
	c.mu.Unlock()
	if ok {
		select {
		case <-entry.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return entry.response(limit), entry.err
	}
	resp, err := c.inner.Fetch(ctx, rawURL, limit)
	if err == nil && resp != nil {
		defer func() { _ = resp.Body.Close() }()
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, limit))
		if readErr != nil {
			err = readErr
		} else {
			entry.body = body
			entry.headers = resp.Header.Clone()
			entry.status = resp.StatusCode
		}
	} else if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		entry.err = err
	}
	close(entry.done)
	if entry.err != nil {
		return nil, entry.err
	}
	return entry.response(limit), nil
}

func (e *cachedFetchEntry) response(limit int64) *http.Response {
	body := e.body
	if limit > 0 && int64(len(body)) > limit {
		body = body[:limit]
	}
	return &http.Response{
		StatusCode: e.status,
		Header:     e.headers.Clone(),
		Body:       io.NopCloser(bytes.NewReader(body)),
	}
}

var allowedChecks = map[string]struct{}{
	CheckIPProperties: {}, CheckGeolocation: {}, CheckMultiGeo: {}, CheckLocalNetwork: {},
	CheckConnectivity: {}, CheckAIUnlock: {}, CheckWebRTCLeak: {}, CheckDNSLeak: {},
	CheckCloudflare: {}, CheckCDNHit: {},
}

// AllowedCheckIDs returns a copy of the stable check-id whitelist.
func AllowedCheckIDs() map[string]struct{} {
	out := make(map[string]struct{}, len(allowedChecks))
	for k := range allowedChecks {
		out[k] = struct{}{}
	}
	return out
}

func (e *Engine) runCheck(ctx context.Context, id string, session Provider) Response {
	switch id {
	case CheckIPProperties:
		return e.checkIPProperties(ctx, session)
	case CheckGeolocation:
		return e.checkGeolocation(ctx, session)
	case CheckMultiGeo:
		return e.checkMultiGeo(ctx, session)
	case CheckLocalNetwork:
		return e.checkLocalNetwork(ctx, session)
	case CheckConnectivity:
		return e.checkConnectivity(ctx, session)
	case CheckAIUnlock:
		return e.checkAIUnlock(ctx, session)
	case CheckWebRTCLeak:
		return e.checkWebRTCHTTP(ctx, session)
	case CheckDNSLeak:
		return e.checkDNSLeak(ctx, session)
	case CheckCloudflare:
		return e.checkCloudflare(ctx, session)
	case CheckCDNHit:
		return e.checkCDNHit(ctx, session)
	default:
		return Response{Status: StatusError, Data: map[string]any{}, Evidence: "unsupported check"}
	}
}

// fetchJSON fetches the first allowed target and decodes a JSON object.
func (e *Engine) fetchJSON(ctx context.Context, session Provider, checkID string) (map[string]any, []byte, http.Header, int, error) {
	targets := e.cfg.Targets[checkID]
	if len(targets) == 0 {
		return nil, nil, nil, 0, errors.New("no configured target")
	}
	body, headers, status, err := e.fetch(ctx, session, targets[0])
	if err != nil {
		return nil, nil, headers, status, err
	}
	if status < 200 || status >= 300 {
		return nil, body, headers, status, nil
	}
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, body, headers, status, fmt.Errorf("decode JSON: %w", err)
	}
	return doc, body, headers, status, nil
}

func (e *Engine) fetch(ctx context.Context, session Provider, rawURL string) ([]byte, http.Header, int, error) {
	if err := e.guard.check(rawURL); err != nil {
		return nil, nil, 0, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, e.cfg.Timeout)
	defer cancel()
	resp, err := session.Fetch(reqCtx, rawURL, e.cfg.MaxBodyBytes)
	if err != nil {
		return nil, nil, 0, err
	}
	if resp == nil {
		return nil, nil, 0, errors.New("nil response")
	}
	defer func() { _, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024)); _ = resp.Body.Close() }()
	body, readErr := detection.ReadBounded(resp.Body, e.cfg.MaxBodyBytes)
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return nil, resp.Header, resp.StatusCode, fmt.Errorf("read body: %w", readErr)
	}
	return body, resp.Header, resp.StatusCode, nil
}

func errorResponse(err error) Response {
	return Response{Status: StatusError, Data: map[string]any{}, Evidence: detection.SanitizeEvidence(err.Error())}
}

func statusFromHTTP(code int) string {
	if code >= 200 && code < 300 {
		return StatusOK
	}
	if code == http.StatusForbidden {
		return StatusBlocked
	}
	return StatusUnknown
}

func evidenceFor(status string, code int, detail string) string {
	base := fmt.Sprintf("HTTP %d", code)
	if detail != "" {
		base += "; " + detail
	}
	return detection.SanitizeEvidence(base)
}

func fieldString(doc map[string]any, keys ...string) string {
	for _, key := range keys {
		if v, ok := doc[key]; ok {
			switch typed := v.(type) {
			case string:
				if typed != "" {
					return typed
				}
			case float64:
				return strconv.FormatFloat(typed, 'f', -1, 64)
			}
		}
	}
	return ""
}

func fieldBool(doc map[string]any, keys ...string) bool {
	for _, key := range keys {
		v, ok := doc[key]
		if !ok {
			continue
		}
		switch typed := v.(type) {
		case bool:
			return typed
		case float64:
			return typed != 0
		case string:
			switch strings.ToLower(strings.TrimSpace(typed)) {
			case "true", "1", "yes":
				return true
			}
		}
	}
	return false
}

func fieldNumber(doc map[string]any, keys ...string) any {
	for _, key := range keys {
		if v, ok := doc[key]; ok {
			if f, ok := parseFloat(v); ok {
				return f
			}
		}
	}
	return nil
}
