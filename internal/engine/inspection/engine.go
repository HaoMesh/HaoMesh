// Package inspection implements node-centric network identity and unlock
// checks. It reuses the short-lived Mihomo session from engine/detection and
// accepts only configured check ids and target URLs; arbitrary user URLs never
// reach a proxy or an HTTP client.
package inspection

import (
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

	"nodehub/internal/engine/detection"
	"nodehub/internal/tenancy"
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
var DefaultTargets = map[string][]string{
	CheckIPProperties: {"https://ipinfo.io/json"},
	CheckGeolocation:  {"https://ipinfo.io/json"},
	CheckMultiGeo:     {"https://ipinfo.io/json", "https://ip2location.com/json", "https://dbip.me/json"},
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
	Targets            map[string][]string
	AIProviders        []AIProviderTarget
	RegionPattern      string
	Timeout            time.Duration
	MaxBodyBytes       int64
	Concurrency        int
	StrictConnectivity bool
	AllowPrivateURLs   bool // test-only; never bound to an environment variable
}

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
			resp := e.runCheck(ctx, id, session)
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
	return results, nil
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
