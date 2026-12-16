package inspection

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// urlGuard is deny-by-default: only configured target URLs can be fetched.
// Even a whitelisted URL still goes through the detection runner's netguard
// validation inside the session Fetch path.
type urlGuard struct {
	allowed      map[string][]string
	allowPrivate bool
	pattern      *regexp.Regexp
}

func (g *urlGuard) check(rawURL string) error {
	normalized := strings.TrimSpace(rawURL)
	found := false
	for _, targets := range g.allowed {
		for _, candidate := range targets {
			if candidate == normalized {
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		return fmt.Errorf("target URL is not in the inspection whitelist")
	}
	parsed, err := url.Parse(normalized)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return errors.New("inspection target must be an http(s) URL without credentials")
	}
	return nil
}

func (e *Engine) regionBlocked(body []byte, pattern string) bool {
	if pattern == "" {
		return e.guard.pattern.Match(body)
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return e.guard.pattern.Match(body)
	}
	return re.Match(body)
}

// CompareCountries is a pure consistency check for multi-geo results. Empty
// country values are ignored; a single distinct value is agreement.
func CompareCountries(perProvider map[string]string) (bool, []string) {
	values := make([]string, 0, len(perProvider))
	names := make([]string, 0, len(perProvider))
	for name := range perProvider {
		names = append(names, name)
	}
	sortStrings(names)
	for _, name := range names {
		country := strings.ToUpper(strings.TrimSpace(perProvider[name]))
		if country == "" {
			continue
		}
		values = append(values, country)
	}
	mismatch := make([]string, 0)
	if len(values) < 2 {
		return true, mismatch
	}
	first := values[0]
	for _, v := range values[1:] {
		if v != first {
			mismatch = append(mismatch, v)
		}
	}
	return len(mismatch) == 0, mismatch
}

// CompareIPLists reports whether any candidate IP matches the exit IP. Loopback
// and empty entries are ignored so a placeholder cannot create a false leak.
func CompareIPLists(exitIP string, candidates []string) (bool, []string) {
	exit := strings.ToLower(strings.TrimSpace(exitIP))
	leaked := make([]string, 0)
	if exit == "" {
		return false, leaked
	}
	seen := make(map[string]struct{})
	for _, raw := range candidates {
		ip := strings.ToLower(strings.TrimSpace(raw))
		if ip == "" || ip == "127.0.0.1" || ip == "::1" {
			continue
		}
		if ip == exit {
			if _, ok := seen[ip]; !ok {
				seen[ip] = struct{}{}
				leaked = append(leaked, ip)
			}
		}
	}
	return len(leaked) > 0, leaked
}

// CompareRegions reports a DNS leak when the exit country is present and any
// resolver country differs from it.
func CompareRegions(exitCountry string, resolverCountries []string) (bool, []string) {
	exit := strings.ToUpper(strings.TrimSpace(exitCountry))
	mismatch := make([]string, 0)
	if exit == "" {
		return false, mismatch
	}
	for _, raw := range resolverCountries {
		country := strings.ToUpper(strings.TrimSpace(raw))
		if country != "" && country != exit {
			mismatch = append(mismatch, country)
		}
	}
	return len(mismatch) > 0, mismatch
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}
