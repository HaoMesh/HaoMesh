package inspection

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"haomesh/internal/store"
)

// testProvider wraps an httptest client and records the URLs actually fetched.
type testProvider struct {
	client *http.Client
	urls   []string
}

func (p *testProvider) Fetch(ctx context.Context, rawURL string, limit int64) (*http.Response, error) {
	p.urls = append(p.urls, rawURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	return p.client.Do(req)
}

func (p *testProvider) Close() {}

func testEngine(t *testing.T, handler http.HandlerFunc, cfg Config) (*Engine, *testProvider) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	provider := &testProvider{client: server.Client()}
	if cfg.Targets == nil {
		cfg.Targets = map[string][]string{}
	}
	for key, targets := range DefaultTargets {
		if _, ok := cfg.Targets[key]; !ok {
			replaced := make([]string, 0, len(targets))
			for _, raw := range targets {
				replaced = append(replaced, rewriteTargetToServer(raw, server.URL))
			}
			cfg.Targets[key] = replaced
		}
	}
	if cfg.AIProviders == nil {
		cfg.AIProviders = []AIProviderTarget{{Name: "test-provider", URL: server.URL + "/ai", ExpectMarker: "GRANTED", SupportedRegions: []string{"US"}}}
	}
	cfg.AllowPrivateURLs = true
	cfg.Concurrency = 1
	cfg.Timeout = 2 * time.Second
	engine := New(cfg, func(context.Context, store.TenantScope, string) (Provider, error) { return provider, nil })
	return engine, provider
}

func rewriteTargetToServer(raw, base string) string {
	if i := strings.Index(raw, "://"); i >= 0 {
		rest := raw[i+3:]
		if j := strings.Index(rest, "/"); j >= 0 {
			return base + rest[j:]
		}
		return base + "/"
	}
	return raw
}

func runCheck(t *testing.T, engine *Engine, checkID string) Response {
	t.Helper()
	results, err := engine.Run(context.Background(), store.TenantScope{TenantID: "11111111-1111-1111-1111-111111111111"}, "22222222-2222-2222-2222-222222222222", []string{checkID})
	if err != nil {
		t.Fatal(err)
	}
	return results[checkID]
}

func TestAllTenChecksProduceStructuredResponses(t *testing.T) {
	engine, _ := testEngine(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "ai"):
			_, _ = w.Write([]byte("GRANTED"))
		case strings.Contains(r.URL.Path, "trace"):
			w.Header().Set("cf-ray", "abc-DEF")
			w.Header().Set("cf-cache-status", "HIT")
			w.Header().Set("server", "cloudflare")
			_, _ = w.Write([]byte("ip=203.0.113.7\nproto=https\ntls=TLSv1.3\nwarp=off\nloc=DEF\n"))
		case strings.Contains(r.URL.Path, "webrtc"):
			_, _ = w.Write([]byte("candidate:203.0.113.7\ncandidate:198.51.100.2\n"))
		case strings.Contains(r.URL.Path, "dns"):
			_, _ = w.Write([]byte("resolver=8.8.8.8\nresolver_country=US\nexit_country=CN\n"))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ip":"203.0.113.7","asn":"AS64500","org":"Example","country":"US","region":"CA","city":"SF","lat":37.7,"lon":-122.4,"timezone":"America/Los_Angeles","continent":"NA","type":"hosting","proxy":false}`))
		}
	}, Config{})

	for _, id := range []string{CheckIPProperties, CheckGeolocation, CheckMultiGeo, CheckLocalNetwork, CheckConnectivity, CheckAIUnlock, CheckWebRTCLeak, CheckDNSLeak, CheckCloudflare, CheckCDNHit} {
		resp := runCheck(t, engine, id)
		if resp.Status == StatusError {
			t.Fatalf("%s returned error: %+v", id, resp)
		}
		if resp.Data == nil {
			t.Fatalf("%s has no structured data", id)
		}
		if _, err := json.Marshal(resp); err != nil {
			t.Fatalf("%s is not JSON serialisable: %v", id, err)
		}
	}
}

func TestFourStatusStates(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		body     string
		marker   string
		expected string
	}{
		{"ok", 200, "GRANTED", "GRANTED", StatusOK},
		{"blocked by 403", 403, "denied", "GRANTED", StatusBlocked},
		{"blocked by 429 rate limit", 429, "too many requests", "GRANTED", StatusBlocked},
		{"blocked by cloudflare challenge", 200, "<html><title>Just a moment...</title></html>", "GRANTED", StatusBlocked},
		{"blocked by region marker", 200, "Not available in your country", "GRANTED", StatusBlocked},
		{"unknown", 200, "something else", "GRANTED", StatusUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			engine, _ := testEngine(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}, Config{AIProviders: []AIProviderTarget{{Name: "p", URL: "PLACEHOLDER", ExpectMarker: tc.marker}}})
			// Replace the placeholder provider URL with the configured server URL.
			engine.cfg.AIProviders[0].URL = engine.cfg.Targets[CheckIPProperties][0]
			resp := runCheck(t, engine, CheckAIUnlock)
			per := resp.Data["perProvider"].(map[string]any)
			first := per["p"].(map[string]any)
			if first["status"] != tc.expected {
				t.Fatalf("status = %v, want %s (%+v)", first["status"], tc.expected, resp)
			}
		})
	}

	engine, _ := testEngine(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}, Config{})
	resp := runCheck(t, engine, CheckIPProperties)
	if resp.Status != StatusUnknown {
		t.Fatalf("unexpected non-200 should be unknown: %+v", resp)
	}
}

func TestErrorStateOnTransportFailure(t *testing.T) {
	engine := New(Config{AllowPrivateURLs: true, Timeout: 100 * time.Millisecond}, func(context.Context, store.TenantScope, string) (Provider, error) {
		return &failingProvider{}, nil
	})
	resp := runCheck(t, engine, CheckIPProperties)
	if resp.Status != StatusError || resp.Evidence == "" {
		t.Fatalf("error response = %+v", resp)
	}
}

type failingProvider struct{}

func (*failingProvider) Fetch(context.Context, string, int64) (*http.Response, error) {
	return nil, fmt.Errorf("transport down")
}
func (*failingProvider) Close() {}

func TestWhitelistRejectsArbitraryURL(t *testing.T) {
	engine, _ := testEngine(t, func(w http.ResponseWriter, r *http.Request) {}, Config{})
	if err := engine.guard.check("https://evil.example/collect"); err == nil {
		t.Fatal("arbitrary URL accepted")
	}
	allowed := engine.cfg.Targets[CheckIPProperties][0]
	if err := engine.guard.check(allowed); err != nil {
		t.Fatalf("configured URL rejected: %v", err)
	}
	// Built-in AI provider probes must pass the same guard without callers
	// duplicating them into Targets.
	for _, p := range engine.cfg.AIProviders {
		if err := engine.guard.check(p.URL); err != nil {
			t.Fatalf("default provider %s URL rejected: %v", p.Name, err)
		}
	}
}

func TestIPInfoOrgAndLocParsing(t *testing.T) {
	engine, _ := testEngine(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ip":"198.51.100.9","city":"Tokyo","region":"Tokyo","country":"JP","loc":"35.68,139.69","org":"AS64500 Example ISP","postal":"100-0001","timezone":"Asia/Tokyo"}`))
	}, Config{})

	ip := runCheck(t, engine, CheckIPProperties)
	if ip.Data["asn"] != "AS64500" || ip.Data["org"] != "Example ISP" {
		t.Fatalf("org parsing = %+v", ip.Data)
	}
	geo := runCheck(t, engine, CheckGeolocation)
	if geo.Data["lat"] != 35.68 || geo.Data["lon"] != 139.69 {
		t.Fatalf("loc parsing = %+v", geo.Data)
	}
	if geo.Data["tz"] != "Asia/Tokyo" || geo.Data["country"] != "JP" {
		t.Fatalf("geolocation fields = %+v", geo.Data)
	}
}

func TestIPPropertiesMergesIPPureAndEnrichmentProviders(t *testing.T) {
	engine, _ := testEngine(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/v1/info"):
			_, _ = w.Write([]byte(`{
				"ip":"203.0.113.9","asn":4837,"asOrganization":"China Unicom",
				"country":"China","countryCode":"CN","region":"Guangxi","regionCode":"GX",
				"city":"Nanning","timezone":"Asia/Shanghai","longitude":"108.3","latitude":"22.8",
				"fraudScore":5,"isResidential":true,"isBroadcast":false}`))
		case strings.HasPrefix(r.URL.Path, "/json/"):
			_, _ = w.Write([]byte(`{
				"status":"success","query":"203.0.113.9","country":"China","countryCode":"CN",
				"regionName":"Guangxi","city":"Nanning","lat":22.8,"lon":108.3,
				"timezone":"Asia/Shanghai","isp":"China Unicom","org":"China Unicom",
				"as":"AS4837 China Unicom","asname":"CHINAUNICOM","mobile":false,"proxy":true,"hosting":false}`))
		case r.URL.Path == "/":
			_, _ = w.Write([]byte(`{
				"ip":"203.0.113.9","success":true,"type":"IPv4","country":"China","country_code":"CN",
				"region":"Guangxi","city":"Nanning","latitude":22.8,"longitude":108.3,
				"postal":"530000","continent":"Asia","continent_code":"AS",
				"timezone":{"id":"Asia/Shanghai"},
				"connection":{"asn":4837,"org":"China Unicom","isp":"China Unicom","domain":"chinaunicom.cn"}}`))
		default:
			_, _ = w.Write([]byte(`{
				"ip":"203.0.113.9","city":"Nanning","region":"Guangxi","country":"CN",
				"loc":"22.8,108.3","org":"AS4837 China Unicom","timezone":"Asia/Shanghai"}`))
		}
	}, Config{})

	ip := runCheck(t, engine, CheckIPProperties)
	if ip.Status != StatusOK {
		t.Fatalf("ip properties status = %s: %+v", ip.Status, ip)
	}
	for key, want := range map[string]any{
		"ip":          "203.0.113.9",
		"asn":         "AS4837",
		"asOrg":       "China Unicom",
		"isp":         "China Unicom",
		"org":         "China Unicom",
		"domain":      "chinaunicom.cn",
		"type":        "residential",
		"country":     "CN",
		"countryName": "China",
		"fraudScore":  float64(5),
		"native":      true,
		"proxy":       true,
		"threat":      true,
		"hosting":     false,
	} {
		if got := ip.Data[key]; got != want {
			t.Fatalf("ip properties %s = %#v, want %#v (data=%+v)", key, got, want, ip.Data)
		}
	}
	if lat, _ := ip.Data["lat"].(float64); lat != 22.8 {
		t.Fatalf("ip properties lat = %v, want 22.8", ip.Data["lat"])
	}
	sources, ok := ip.Data["sources"].(map[string]any)
	if !ok || len(sources) != 4 {
		t.Fatalf("ip properties sources = %+v, want 4 providers", ip.Data["sources"])
	}
	foundIPPure := false
	for _, rawEntry := range sources {
		entry, _ := rawEntry.(map[string]any)
		if entry["fraudScore"] == float64(5) {
			foundIPPure = true
		}
	}
	if !foundIPPure {
		t.Fatalf("sources missing ippure fraudScore entry: %+v", sources)
	}

	geo := runCheck(t, engine, CheckGeolocation)
	if geo.Status != StatusOK || geo.Data["country"] != "CN" || geo.Data["countryName"] != "China" ||
		geo.Data["lat"] != 22.8 || geo.Data["lon"] != 108.3 || geo.Data["tz"] != "Asia/Shanghai" {
		t.Fatalf("geolocation merged data = %+v", geo)
	}
}

func TestMultiGeoComparesWorkingProviders(t *testing.T) {
	engine, _ := testEngine(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "v1/info"):
			_, _ = w.Write([]byte(`{"country_code":"JP"}`))
		default:
			_, _ = w.Write([]byte(`{"country_code":"JP","countryCode":"JP","country":"JP"}`))
		}
	}, Config{})
	resp := runCheck(t, engine, CheckMultiGeo)
	if resp.Status != StatusOK {
		t.Fatalf("multi_geo status = %s: %+v", resp.Status, resp)
	}
	countries, _ := resp.Data["countries"].(map[string]string)
	if len(countries) != len(DefaultTargets[CheckMultiGeo]) {
		t.Fatalf("multi_geo countries = %+v, want %d providers", countries, len(DefaultTargets[CheckMultiGeo]))
	}
	for key, country := range countries {
		if country != "JP" {
			t.Fatalf("multi_geo country[%s] = %q, want JP", key, country)
		}
	}
}

func TestLeakChecksAreAlwaysUnknown(t *testing.T) {
	engine, _ := testEngine(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ip=203.0.113.7\ncandidate:203.0.113.7\nresolver=8.8.8.8\nresolver_country=US\nexit_country=JP\n"))
	}, Config{})

	for _, id := range []string{CheckWebRTCLeak, CheckDNSLeak} {
		resp := runCheck(t, engine, id)
		if resp.Status != StatusUnknown {
			t.Fatalf("%s status = %s, want unknown: %+v", id, resp.Status, resp)
		}
		hint, ok := resp.Data["hint"].(string)
		if !ok || !strings.Contains(hint, "浏览器") {
			t.Fatalf("%s hint missing: %+v", id, resp.Data)
		}
		if !strings.Contains(resp.Evidence, "browser test required") {
			t.Fatalf("%s evidence not explicit: %+v", id, resp)
		}
	}

	// Even when the upstream fetch fails (error status), the hint must remain:
	// an error must never be read as a completed leak verdict.
	failing, _ := testEngine(t, func(http.ResponseWriter, *http.Request) {}, Config{})
	failing.newSession = func(context.Context, store.TenantScope, string) (Provider, error) {
		return &failingProvider{}, nil
	}
	for _, id := range []string{CheckWebRTCLeak, CheckDNSLeak} {
		resp := runCheck(t, failing, id)
		hint, ok := resp.Data["hint"].(string)
		if !ok || !strings.Contains(hint, "浏览器") {
			t.Fatalf("%s error-state hint missing: %+v", id, resp.Data)
		}
	}
}

func TestStrictConnectivityDetectsFalsePositiveAndRedirects(t *testing.T) {
	// 1. All three checks genuinely pass (strict 204 + Cloudflare trace payload).
	okServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "generate_204"):
			w.WriteHeader(http.StatusNoContent)
		case strings.Contains(r.URL.Path, "cdn-cgi/trace"):
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ip=203.0.113.7\nloc=US\n"))
		}
	}))
	defer okServer.Close()

	clientNoRedirect := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	okEng := New(Config{
		AllowPrivateURLs:   true,
		StrictConnectivity: true,
		Concurrency:        1,
		Timeout:            2 * time.Second,
		Targets: map[string][]string{
			CheckConnectivity: {
				okServer.URL + "/www.google.com/generate_204",
				okServer.URL + "/www.gstatic.com/generate_204",
				okServer.URL + "/www.cloudflare.com/cdn-cgi/trace",
			},
		},
	}, func(context.Context, store.TenantScope, string) (Provider, error) {
		return &testProvider{client: clientNoRedirect}, nil
	})
	resp := runCheck(t, okEng, CheckConnectivity)
	if resp.Status != StatusOK || resp.Data["usable"] != true || resp.Data["googleReachable"] != true || resp.Data["falsePositiveLatency"] != false {
		t.Fatalf("expected true-usable connectivity, got %+v", resp)
	}

	// 2. False-positive latency: gstatic returns 204, but www.google.com redirects to /sorry!
	fakeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "gstatic.com"):
			w.WriteHeader(http.StatusNoContent)
		case strings.Contains(r.URL.Path, "google.com"):
			w.Header().Set("Location", "https://www.google.com/sorry/index")
			w.WriteHeader(http.StatusFound)
		case strings.Contains(r.URL.Path, "cdn-cgi/trace"):
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ip=203.0.113.7\nloc=HK\n"))
		}
	}))
	defer fakeServer.Close()

	fakeEng := New(Config{
		AllowPrivateURLs:   true,
		StrictConnectivity: true,
		Concurrency:        1,
		Timeout:            2 * time.Second,
		Targets: map[string][]string{
			CheckConnectivity: {
				fakeServer.URL + "/www.google.com/generate_204",
				fakeServer.URL + "/www.gstatic.com/generate_204",
				fakeServer.URL + "/www.cloudflare.com/cdn-cgi/trace",
			},
		},
	}, func(context.Context, store.TenantScope, string) (Provider, error) {
		return &testProvider{client: clientNoRedirect}, nil
	})
	fakeResp := runCheck(t, fakeEng, CheckConnectivity)
	if fakeResp.Status != StatusBlocked || fakeResp.Data["usable"] != false || fakeResp.Data["googleReachable"] != false || fakeResp.Data["falsePositiveLatency"] != true {
		t.Fatalf("expected false-positive latency to be blocked, got %+v", fakeResp)
	}

	// 3. Captive portal / hijack returning HTTP 200 HTML for generate_204 must NOT pass!
	hijackServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<html>portal login</html>"))
	}))
	defer hijackServer.Close()
	hijackEng := New(Config{
		AllowPrivateURLs:   true,
		StrictConnectivity: true,
		Concurrency:        1,
		Timeout:            2 * time.Second,
		Targets: map[string][]string{
			CheckConnectivity: {hijackServer.URL + "/www.google.com/generate_204"},
		},
	}, func(context.Context, store.TenantScope, string) (Provider, error) {
		return &testProvider{client: clientNoRedirect}, nil
	})
	hijackResp := runCheck(t, hijackEng, CheckConnectivity)
	if hijackResp.Status != StatusBlocked || hijackResp.Data["usable"] != false {
		t.Fatalf("expected hijacked 200 non-204 response to be blocked, got %+v", hijackResp)
	}
}
