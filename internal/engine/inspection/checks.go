package inspection

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"haomesh/internal/engine/detection"
)

var (
	ipVersionPattern     = regexp.MustCompile(`(?i)\b(ipv4|ipv6)\b`)
	webrtcCandidateRegex = regexp.MustCompile(`(?i)(?:candidate[^\n]{0,120}?|ip[^\n]{0,40}?)((?:\d{1,3}\.){3}\d{1,3}|[0-9a-f]{0,4}(?::[0-9a-f]{0,4}){2,7})`)
)

const (
	webrtcOnlyHint = "服务端无法执行浏览器 RTCPeerConnection 候选收集，请在浏览器端检测；非泄露结论"
	dnsOnlyHint    = "服务端视角解析观测，无法执行浏览器 DNS 解析，请在浏览器端检测；非泄露结论"
)

func (e *Engine) checkIPProperties(ctx context.Context, session Provider) Response {
	profiles, _, failure := e.fetchIPProfiles(ctx, session, CheckIPProperties)
	if failure.Status != "" {
		// Preserve provider diagnostics on total failure without leaking raw
		// upstream bodies; sources still name which provider failed.
		if failure.Data == nil {
			failure.Data = map[string]any{}
		}
		if len(profiles) > 0 {
			failure.Data["sources"] = profileSources(profiles)
		}
		return failure
	}
	merged := mergeIPProfiles(profiles)
	okCount := 0
	for _, p := range profiles {
		if p.Status == StatusOK {
			okCount++
		}
	}
	data := ipProfilePropertiesData(merged, profiles)
	evidence := fmt.Sprintf("%d/%d providers ok", okCount, len(profiles))
	return Response{Status: StatusOK, Data: data, Evidence: detection.SanitizeEvidence(evidence)}
}

func (e *Engine) checkGeolocation(ctx context.Context, session Provider) Response {
	profiles, _, failure := e.fetchIPProfiles(ctx, session, CheckGeolocation)
	if failure.Status != "" {
		if failure.Data == nil {
			failure.Data = map[string]any{}
		}
		if len(profiles) > 0 {
			failure.Data["sources"] = profileSources(profiles)
		}
		return failure
	}
	merged := mergeIPProfiles(profiles)
	okCount := 0
	for _, p := range profiles {
		if p.Status == StatusOK {
			okCount++
		}
	}
	data := ipProfileGeolocationData(merged, profiles)
	evidence := fmt.Sprintf("geolocation observed (%d/%d providers ok)", okCount, len(profiles))
	return Response{Status: StatusOK, Data: data, Evidence: detection.SanitizeEvidence(evidence)}
}

func parseFloat(v any) (float64, bool) {
	switch typed := v.(type) {
	case float64:
		return typed, true
	case string:
		var f float64
		if _, err := fmt.Sscanf(strings.TrimSpace(typed), "%f", &f); err == nil {
			return f, true
		}
	}
	return 0, false
}

func (e *Engine) checkMultiGeo(ctx context.Context, session Provider) Response {
	perProvider := make(map[string]string)
	details := make(map[string]any)
	for _, rawURL := range e.cfg.Targets[CheckMultiGeo] {
		body, _, status, err := e.fetch(ctx, session, rawURL)
		if err != nil {
			details[providerName(rawURL)] = map[string]any{"country": "", "status": StatusError}
			continue
		}
		if status < 200 || status >= 300 {
			details[providerName(rawURL)] = map[string]any{"country": "", "status": statusFromHTTP(status)}
			continue
		}
		var doc map[string]any
		if err := json.Unmarshal(body, &doc); err != nil {
			details[providerName(rawURL)] = map[string]any{"country": "", "status": StatusUnknown}
			continue
		}
		country := strings.ToUpper(strings.TrimSpace(fieldString(doc, "country_code", "countryCode", "country")))
		if !isTwoLetterCode(country) {
			details[providerName(rawURL)] = map[string]any{"country": "", "status": StatusUnknown}
			continue
		}
		perProvider[providerName(rawURL)] = country
		details[providerName(rawURL)] = map[string]any{"country": country, "status": StatusOK}
	}
	agreement, mismatch := CompareCountries(perProvider)
	state := StatusOK
	if len(perProvider) == 0 {
		state = StatusError
	} else if !agreement {
		state = StatusUnknown
	}
	return Response{Status: state, Data: map[string]any{
		"perProvider": details,
		"countries":   perProvider,
		"agreement":   agreement,
		"mismatch":    mismatch,
	}, Evidence: detectionEvidenceForState(state, "country comparison")}
}

func providerName(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	host := parsed.Hostname()
	if net.ParseIP(host) != nil || strings.EqualFold(host, "localhost") {
		return host + parsed.RequestURI()
	}
	return host
}

func now() time.Time { return time.Now() }

func elapsedMS(start time.Time) int {
	ms := time.Since(start).Milliseconds()
	if ms < 0 {
		return 0
	}
	return int(ms)
}

func (e *Engine) checkLocalNetwork(ctx context.Context, session Provider) Response {
	body, _, status, err := e.fetch(ctx, session, firstTarget(e.cfg.Targets, CheckLocalNetwork))
	if err != nil {
		return errorResponse(err)
	}
	trace := parseTrace(body)
	visibleIP := traceString(trace, "ip")
	version := ""
	if match := ipVersionPattern.FindStringSubmatch(visibleIP); len(match) > 0 {
		version = strings.ToLower(match[1])
	}
	colo := traceString(trace, "colo", "loc")
	data := map[string]any{
		"visibleIp": visibleIP,
		"ipVersion": version,
		"protocol":  traceString(trace, "proto"),
		"tls":       traceString(trace, "tls"),
		"warp":      traceString(trace, "warp"),
		"cfNode":    colo,
		"cfLoc":     traceString(trace, "loc"),
		"http":      traceString(trace, "http"),
		"sni":       traceString(trace, "sni"),
	}
	return Response{Status: statusFromHTTP(status), Data: data, Evidence: evidenceFor(statusFromHTTP(status), status, "client-visible echo")}
}

func traceString(trace map[string]string, keys ...string) string {
	for _, key := range keys {
		if v := strings.TrimSpace(trace[key]); v != "" {
			return v
		}
	}
	return ""
}

func parseTrace(body []byte) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(string(body), "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), "=", 2)
		if len(parts) == 2 && parts[0] != "" {
			out[parts[0]] = strings.TrimSpace(parts[1])
		}
	}
	return out
}

func firstTarget(targets map[string][]string, id string) string {
	if len(targets[id]) == 0 {
		return ""
	}
	return targets[id][0]
}

// connectivityProbe is one target's outcome inside the connectivity check.
type connectivityProbe struct {
	rawURL       string
	hostKey      string
	state        string
	reason       string
	httpStatus   int
	latencyMS    int
	bodyBytes    int
	isGoogleMain bool
	isGstatic    bool
}

// probeConnectivityTarget fetches one connectivity target and classifies it
// strictly: a plain 2xx is not proof that the exit really reaches the
// internet, so a hijacked 200 page, a /sorry redirect, or a trace without ip=
// all count as blocked.
func (e *Engine) probeConnectivityTarget(ctx context.Context, session Provider, rawURL string) connectivityProbe {
	lowerURL := strings.ToLower(rawURL)
	probe := connectivityProbe{
		rawURL:       rawURL,
		hostKey:      providerName(rawURL),
		state:        StatusUnknown,
		isGoogleMain: strings.Contains(lowerURL, "google.com") && !strings.Contains(lowerURL, "gstatic.com"),
		isGstatic:    strings.Contains(lowerURL, "gstatic.com"),
	}
	is204 := strings.Contains(lowerURL, "generate_204")
	isTrace := strings.Contains(lowerURL, "cdn-cgi/trace")
	start := now()
	body, headers, status, err := e.fetch(ctx, session, rawURL)
	probe.latencyMS = elapsedMS(start)
	if err != nil {
		probe.state = StatusError
		probe.reason = "transport_error"
		return probe
	}
	probe.httpStatus = status
	probe.bodyBytes = len(body)
	probe.reason = "ok"
	switch {
	case is204:
		switch {
		case status == http.StatusNoContent && len(body) == 0:
			probe.state = StatusOK
			probe.reason = "strict_204_ok"
		case status >= 300 && status < 400:
			probe.state = StatusBlocked
			loc := strings.ToLower(headers.Get("Location"))
			if strings.Contains(loc, "/sorry") || strings.Contains(loc, "captcha") {
				probe.reason = "google_sorry_captcha"
			} else {
				probe.reason = "redirected_non_204"
			}
		case status == http.StatusForbidden || status == http.StatusTooManyRequests:
			probe.state = StatusBlocked
			probe.reason = "rate_limited_or_blocked"
		case status == http.StatusOK:
			probe.state = StatusBlocked
			probe.reason = "hijacked_200_non_204"
		default:
			probe.state = StatusUnknown
			probe.reason = fmt.Sprintf("unexpected_http_%d", status)
		}
	case isTrace:
		if status == http.StatusOK && strings.Contains(string(body), "ip=") {
			probe.state = StatusOK
			probe.reason = "payload_verified"
		} else if status == http.StatusForbidden || status == http.StatusTooManyRequests {
			probe.state = StatusBlocked
			probe.reason = "cloudflare_blocked"
		} else {
			probe.state = StatusBlocked
			probe.reason = "invalid_trace_payload"
		}
	default:
		if status >= 200 && status < 300 {
			probe.state = StatusOK
		} else if status == http.StatusForbidden || status == http.StatusTooManyRequests {
			probe.state = StatusBlocked
			probe.reason = "http_blocked"
		} else {
			probe.state = StatusUnknown
			probe.reason = fmt.Sprintf("http_%d", status)
		}
	}
	return probe
}

// probeHTTPSConnect reports whether the node can tunnel HTTPS at all (an HTTP
// proxy that only forwards plain HTTP answers CONNECT with 400).
func (e *Engine) probeHTTPSConnect(ctx context.Context, session Provider) map[string]any {
	caps := map[string]any{"httpsConnect": false}
	probe := strings.TrimSpace(e.cfg.ConnectivityHTTPSProbe)
	if probe == "" {
		return caps
	}
	start := now()
	_, _, status, err := e.fetch(ctx, session, probe)
	caps["httpsLatencyMs"] = elapsedMS(start)
	switch {
	case err == nil && status < http.StatusBadRequest:
		caps["httpsConnect"] = true
		caps["httpsStatus"] = status
	case err != nil:
		caps["httpsError"] = detection.SanitizeEvidence(err.Error())
	default:
		caps["httpsStatus"] = status
	}
	return caps
}

func (e *Engine) checkConnectivity(ctx context.Context, session Provider) Response {
	targets := e.cfg.Targets[CheckConnectivity]
	connectivityMode := "default"
	if nodeContextFrom(ctx).CNConnectivity() && len(e.cfg.CNConnectivityTargets) > 0 {
		targets = e.cfg.CNConnectivityTargets
		connectivityMode = "cn"
	}
	if len(targets) == 0 {
		return Response{Status: StatusError, Data: map[string]any{}, Evidence: "no configured targets"}
	}

	// Every target is probed concurrently: a dead proxy burns the full timeout
	// per target, and a sequential loop made one node take up to 40s (three
	// targets plus the CONNECT probe) instead of one timeout.
	probes := make([]connectivityProbe, len(targets))
	var caps map[string]any
	var wg sync.WaitGroup
	for i, rawURL := range targets {
		wg.Add(1)
		go func(i int, rawURL string) {
			defer wg.Done()
			probes[i] = e.probeConnectivityTarget(ctx, session, rawURL)
		}(i, rawURL)
	}
	if connectivityMode == "cn" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			caps = e.probeHTTPSConnect(ctx, session)
		}()
	}
	wg.Wait()

	perTarget := make(map[string]any, len(probes))
	ok := 0
	blockedCount := 0
	var (
		hasGoogle  bool
		googleOK   bool
		hasGstatic bool
		gstaticOK  bool
		latencySum int
		latencyCnt int
	)
	for _, probe := range probes {
		hostKey := probe.hostKey
		if _, exists := perTarget[hostKey]; exists {
			hostKey = probe.rawURL
		}
		var httpStatus any
		if probe.httpStatus > 0 {
			httpStatus = probe.httpStatus
		}
		perTarget[hostKey] = map[string]any{
			"status":     probe.state,
			"httpStatus": httpStatus,
			"latencyMs":  probe.latencyMS,
			"bodyBytes":  probe.bodyBytes,
			"reason":     probe.reason,
		}
		if probe.isGoogleMain {
			hasGoogle = true
		}
		if probe.isGstatic {
			hasGstatic = true
		}
		switch probe.state {
		case StatusOK:
			ok++
			latencySum += probe.latencyMS
			latencyCnt++
			if probe.isGoogleMain {
				googleOK = true
			}
			if probe.isGstatic {
				gstaticOK = true
			}
		case StatusBlocked:
			blockedCount++
		}
	}

	falsePositiveLatency := hasGstatic && gstaticOK && hasGoogle && !googleOK
	state := StatusOK
	switch {
	case falsePositiveLatency:
		state = StatusBlocked
	case ok == len(targets):
		state = StatusOK
	case blockedCount > 0 && ok < len(targets):
		state = StatusBlocked
	default:
		state = StatusUnknown
	}

	data := map[string]any{
		"perTarget":            perTarget,
		"reachable":            ok,
		"total":                len(targets),
		"usable":               state == StatusOK,
		"falsePositiveLatency": falsePositiveLatency,
		"connectivityMode":     connectivityMode,
	}
	if hasGoogle {
		data["googleReachable"] = googleOK
	}
	if latencyCnt > 0 {
		data["avgLatencyMs"] = latencySum / latencyCnt
	}
	if connectivityMode == "cn" && caps != nil {
		data["capabilities"] = caps
	}

	evidenceDetail := fmt.Sprintf("%d/%d reachable", ok, len(targets))
	if falsePositiveLatency {
		evidenceDetail = "false_positive_latency: gstatic 204 ok but Google HTTPS unreachable/blocked"
	}
	return Response{
		Status:   state,
		Data:     data,
		Evidence: detectionEvidenceForState(state, evidenceDetail),
	}
}

func (e *Engine) checkAIUnlock(ctx context.Context, session Provider) Response {
	perProvider := make(map[string]any)
	granted := 0
	blockedCount := 0
	blockedSlugs := make([]string, 0)
	seenBlocked := make(map[string]bool)
	for _, provider := range e.cfg.AIProviders {
		if err := e.guard.check(provider.URL); err != nil {
			perProvider[provider.Name] = map[string]any{
				"status":   StatusError,
				"evidence": "target not whitelisted",
				"tagSlug":  provider.TagSlug,
			}
			continue
		}
		body, _, status, err := e.fetch(ctx, session, provider.URL)
		if err != nil {
			perProvider[provider.Name] = map[string]any{
				"status":   StatusError,
				"evidence": detection.SanitizeEvidence(err.Error()),
				"tagSlug":  provider.TagSlug,
			}
			continue
		}
		state, riskReason := classifyAIWithReason(status, body, provider, e)
		if state == StatusOK {
			granted++
		}
		entry := map[string]any{
			"status":           state,
			"httpStatus":       status,
			"evidence":         detectionEvidenceForState(state, fmt.Sprintf("HTTP %d", status)),
			"supportedRegions": provider.SupportedRegions,
			"regionSource":     provider.RegionSource,
			"regionUpdatedAt":  provider.RegionUpdatedAt,
			"tagSlug":          provider.TagSlug,
		}
		if state == StatusBlocked {
			blockedCount++
			entry["riskBlocked"] = true
			if riskReason != "" {
				entry["riskReason"] = riskReason
				entry["evidence"] = detectionEvidenceForState(state, riskReason)
			}
			slug := strings.TrimSpace(provider.TagSlug)
			if slug == "" {
				slug = strings.ToLower(strings.TrimSpace(provider.Name))
			}
			if slug != "" && !seenBlocked[slug] {
				seenBlocked[slug] = true
				blockedSlugs = append(blockedSlugs, slug)
			}
		}
		perProvider[provider.Name] = entry
	}
	overall := StatusUnknown
	if granted > 0 {
		overall = StatusOK
	} else if blockedCount > 0 {
		overall = StatusBlocked
	}
	data := map[string]any{
		"perProvider":  perProvider,
		"granted":      granted,
		"blockedCount": blockedCount,
		"total":        len(e.cfg.AIProviders),
	}
	if len(blockedSlugs) > 0 {
		data["blockedSlugs"] = blockedSlugs
	}
	return Response{
		Status:   overall,
		Data:     data,
		Evidence: detectionEvidenceForState(overall, fmt.Sprintf("%d/%d granted (%d blocked)", granted, len(e.cfg.AIProviders), blockedCount)),
	}
}

func detectRiskChallengeSignal(status int, body []byte) (bool, string) {
	switch status {
	case http.StatusForbidden:
		return true, "HTTP 403 Forbidden"
	case http.StatusTooManyRequests:
		return true, "HTTP 429 Rate Limited"
	case http.StatusUnavailableForLegalReasons:
		return true, "HTTP 451 Legal/Region Block"
	}
	if len(body) == 0 {
		return false, ""
	}
	lower := strings.ToLower(string(body))
	for _, sig := range []struct {
		pattern string
		reason  string
	}{
		{"just a moment...", "Cloudflare Challenge"},
		{"attention required! | cloudflare", "Cloudflare WAF Block"},
		{"cf-chl-", "Cloudflare Turnstile/Challenge"},
		{"sorry, you have been blocked", "WAF Hard Block"},
		{"verify you are human", "Captcha / Human Verification"},
		{"unusual activity detected", "Risk Control Challenge"},
	} {
		if strings.Contains(lower, sig.pattern) {
			return true, sig.reason
		}
	}
	return false, ""
}

func classifyAIWithReason(status int, body []byte, provider AIProviderTarget, e *Engine) (string, string) {
	if blocked, reason := detectRiskChallengeSignal(status, body); blocked {
		return StatusBlocked, reason
	}
	if e.regionBlocked(body, provider.RegionPattern) {
		return StatusBlocked, "Region unsupported"
	}
	if status < 200 || status >= 300 {
		return StatusUnknown, ""
	}
	if provider.ExpectMarker != "" && !strings.Contains(string(body), provider.ExpectMarker) {
		return StatusUnknown, ""
	}
	return StatusOK, ""
}

func (e *Engine) checkWebRTCHTTP(ctx context.Context, session Provider) Response {
	body, _, _, err := e.fetch(ctx, session, firstTarget(e.cfg.Targets, CheckWebRTCLeak))
	if err != nil {
		resp := errorResponse(err)
		resp.Data = map[string]any{"hint": webrtcOnlyHint}
		return resp
	}
	candidates := extractIPs(body)
	// The echo target may include the client's public IP; compare it against
	// the candidate list in the body itself (no raw IP is persisted outside
	// the structured leak summary).
	exitIP := firstIPInBody(body)
	leaked, matched := CompareIPLists(exitIP, candidates)
	// Server-side HTTP cannot execute RTCPeerConnection, so these observations
	// are not a browser WebRTC leak verdict. Always report unknown: a HTTP 200
	// page with no candidates must never be read as "no leak".
	return Response{Status: StatusUnknown, Data: map[string]any{
		"leaked": leaked, "candidates": candidates, "exitIp": exitIP, "matched": matched,
		"hint": webrtcOnlyHint,
	}, Evidence: detection.SanitizeEvidence("server-side cannot execute browser WebRTC candidate collection; browser test required (" + fmt.Sprintf("%d candidate(s)", len(candidates)) + ")")}
}

func extractIPs(body []byte) []string {
	seen := map[string]struct{}{}
	out := []string{}
	for _, match := range webrtcCandidateRegex.FindAllStringSubmatch(string(body), -1) {
		if len(match) < 2 {
			continue
		}
		candidate := strings.TrimSpace(match[1])
		if candidate == "" {
			continue
		}
		if _, ok := seen[candidate]; ok {
			continue
		}
		seen[candidate] = struct{}{}
		out = append(out, candidate)
	}
	return out
}

func firstIPInBody(body []byte) string {
	ips := extractIPs(body)
	if len(ips) == 0 {
		return ""
	}
	return ips[0]
}

func (e *Engine) checkDNSLeak(ctx context.Context, session Provider) Response {
	body, _, _, err := e.fetch(ctx, session, firstTarget(e.cfg.Targets, CheckDNSLeak))
	if err != nil {
		resp := errorResponse(err)
		resp.Data = map[string]any{"hint": dnsOnlyHint}
		return resp
	}
	resolvers, countries := parseDNSLeak(body)
	// Exit country comes from the same endpoint's echo when available.
	exitCountry := ""
	for _, line := range strings.Split(string(body), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "exit_country=") {
			exitCountry = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "exit_country="))
		}
	}
	leaked, mismatch := CompareRegions(exitCountry, countries)
	// Browser DNS resolution is not observable from a server-side HTTP fetch;
	// report unknown with reference data rather than a leak verdict.
	return Response{Status: StatusUnknown, Data: map[string]any{
		"leaked": leaked, "resolvers": resolvers, "countries": countries,
		"exitCountry": exitCountry, "mismatch": mismatch,
		"hint": dnsOnlyHint,
	}, Evidence: detection.SanitizeEvidence("server-side cannot execute browser DNS resolution; browser test required (" + fmt.Sprintf("%d resolver(s)", len(resolvers)) + ")")}
}

func parseDNSLeak(body []byte) ([]string, []string) {
	resolvers := make([]string, 0)
	countries := make([]string, 0)
	for _, line := range strings.Split(string(body), "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), "=", 2)
		if len(parts) != 2 {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(parts[0])) {
		case "resolver":
			if v := strings.TrimSpace(parts[1]); v != "" {
				resolvers = append(resolvers, v)
			}
		case "resolver_country", "country":
			if v := strings.TrimSpace(parts[1]); v != "" {
				countries = append(countries, v)
			}
		}
	}
	return resolvers, countries
}

func (e *Engine) checkCloudflare(ctx context.Context, session Provider) Response {
	data, headers, status, err := e.fetchHeaders(ctx, session, CheckCloudflare)
	if err != nil {
		return errorResponse(err)
	}
	viaCF := headers.Get("cf-ray") != "" || strings.Contains(strings.ToLower(headers.Get("server")), "cloudflare")
	region := ""
	if ray := headers.Get("cf-ray"); ray != "" {
		parts := strings.Split(ray, "-")
		if len(parts) > 1 {
			region = strings.ToUpper(parts[len(parts)-1])
		}
	}
	return Response{Status: statusFromHTTP(status), Data: map[string]any{
		"viaCf": viaCF, "cfRayRegion": region, "cacheStatus": headers.Get("cf-cache-status"),
		"server": headers.Get("server"), "detail": data,
	}, Evidence: evidenceFor(statusFromHTTP(status), status, "cloudflare headers")}
}

func (e *Engine) fetchHeaders(ctx context.Context, session Provider, checkID string) (map[string]any, http.Header, int, error) {
	body, headers, status, err := e.fetch(ctx, session, firstTarget(e.cfg.Targets, checkID))
	if err != nil {
		return nil, headers, status, err
	}
	doc := map[string]string{}
	for _, line := range strings.Split(string(body), "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), "=", 2)
		if len(parts) == 2 {
			doc[parts[0]] = parts[1]
		}
	}
	out := make(map[string]any, len(doc))
	for k, v := range doc {
		out[k] = v
	}
	return out, headers, status, nil
}

func (e *Engine) checkCDNHit(ctx context.Context, session Provider) Response {
	body, headers, status, err := e.fetch(ctx, session, firstTarget(e.cfg.Targets, CheckCDNHit))
	if err != nil {
		return errorResponse(err)
	}
	// Identify the CDN family from common response headers, then extract the
	// edge/PoP identifier where the provider exposes one.
	server := strings.ToLower(headers.Get("server"))
	via := strings.ToLower(headers.Get("via"))
	xServedBy := headers.Get("x-served-by")
	cfRay := headers.Get("cf-ray")
	amzPop := headers.Get("x-amz-cf-pop")
	akamaiEdgescape := headers.Get("x-akamai-edgescape")
	cdn := ""
	switch {
	case cfRay != "" || strings.Contains(server, "cloudflare"):
		cdn = "cloudflare"
	case amzPop != "" || strings.Contains(via, "cloudfront"):
		cdn = "cloudfront"
	case akamaiEdgescape != "" || strings.Contains(server, "akamaighost"):
		cdn = "akamai"
	case xServedBy != "" || strings.Contains(via, "fastly") || strings.Contains(server, "fastly"):
		cdn = "fastly"
	case strings.Contains(via, "varnish") || headers.Get("x-varnish") != "":
		cdn = "varnish"
	case server != "":
		cdn = server
	default:
		cdn = "unknown"
	}
	pop := firstNonEmpty(cfRay, xServedBy, amzPop, akamaiEdgescape, headers.Get("x-cache"))
	cacheStatus := firstNonEmpty(headers.Get("cf-cache-status"), headers.Get("x-cache"), headers.Get("x-cache-status"))
	detail := map[string]string{}
	for _, line := range strings.Split(string(body), "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), "=", 2)
		if len(parts) == 2 {
			detail[parts[0]] = parts[1]
		}
	}
	data := map[string]any{
		"cdn": cdn, "cacheStatus": cacheStatus, "pop": pop,
		"viaCf": cfRay != "",
	}
	if len(detail) > 0 {
		data["detail"] = detail
	}
	return Response{Status: statusFromHTTP(status), Data: data, Evidence: evidenceFor(statusFromHTTP(status), status, "cdn headers")}
}

func detectionEvidenceForState(state, detail string) string {
	return detection.SanitizeEvidence(state + ": " + detail)
}
