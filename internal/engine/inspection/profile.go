package inspection

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"haomesh/internal/engine/detection"
)

// ipProviderProfile is the normalized subset of one IP intelligence provider
// response. Every field is optional: unset means the provider did not report
// it. Merging keeps the first reported value in configured target order, so a
// tenant's custom primary source stays authoritative while additional public
// providers fill in fields it does not expose.
type ipProviderProfile struct {
	Provider string
	Status   string
	Error    string

	IP            string
	Hostname      string
	ASN           string
	ASOrg         string
	ISP           string
	Org           string
	Domain        string
	IPType        string
	Country       string
	CountryName   string
	Region        string
	RegionCode    string
	City          string
	Postal        string
	Continent     string
	ContinentCode string
	Timezone      string

	Lat *float64
	Lon *float64

	FraudScore    *float64
	IsResidential *bool
	IsBroadcast   *bool
	IsDatacenter  *bool

	Proxy   *bool
	VPN     *bool
	Tor     *bool
	Hosting *bool
	Relay   *bool
	Mobile  *bool
	Threat  *bool
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func mapField(doc map[string]any, key string) map[string]any {
	if m, ok := doc[key].(map[string]any); ok {
		return m
	}
	return nil
}

func stringValue(v any) string {
	switch typed := v.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return ""
	}
}

func nestedString(doc map[string]any, keys ...string) string {
	for _, key := range keys {
		parts := strings.Split(key, ".")
		var cur any = doc
		ok := true
		for _, part := range parts {
			m, isMap := cur.(map[string]any)
			if !isMap {
				ok = false
				break
			}
			cur, ok = m[part]
			if !ok {
				break
			}
		}
		if !ok {
			continue
		}
		if s := stringValue(cur); strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func nestedBoolPtr(doc map[string]any, keys ...string) *bool {
	for _, key := range keys {
		v, ok := lookupPath(doc, key)
		if !ok {
			continue
		}
		switch typed := v.(type) {
		case bool:
			return new(typed)
		case float64:
			return new(typed != 0)
		case string:
			switch strings.ToLower(strings.TrimSpace(typed)) {
			case "true", "1", "yes":
				return new(true)
			case "false", "0", "no":
				return new(false)
			}
		}
	}
	return nil
}

func lookupPath(doc map[string]any, key string) (any, bool) {
	parts := strings.Split(key, ".")
	var cur any = doc
	for _, part := range parts {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = m[part]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

func nestedFloatPtr(doc map[string]any, keys ...string) *float64 {
	for _, key := range keys {
		v, ok := lookupPath(doc, key)
		if !ok || v == nil {
			continue
		}
		if f, ok := parseFloat(v); ok && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return new(f)
		}
	}
	return nil
}

func providerLabel(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return rawURL
	}
	host := strings.ToLower(parsed.Hostname())
	switch host {
	case "my.ippure.com":
		return "ippure"
	case "ip-api.com":
		return "ip-api"
	case "api.ip2location.io":
		return "ip2location"
	case "api.db-ip.com":
		return "db-ip"
	case "ipwho.is":
		return "ipwho.is"
	case "ipinfo.io":
		return "ipinfo"
	}
	if net.ParseIP(host) != nil || host == "localhost" {
		return host + parsed.RequestURI()
	}
	return host
}

var asnPrefixPattern = regexp.MustCompile(`(?i)\bAS\s*(\d{1,10})\b`)

func normalizeASN(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if m := asnPrefixPattern.FindStringSubmatch(raw); len(m) == 2 {
		return "AS" + m[1]
	}
	if n, err := strconv.Atoi(raw); err == nil && n > 0 {
		return fmt.Sprintf("AS%d", n)
	}
	return ""
}

func normalizeASNAny(v any) string {
	switch typed := v.(type) {
	case float64:
		if typed > 0 {
			return fmt.Sprintf("AS%d", int64(typed))
		}
	case int:
		if typed > 0 {
			return fmt.Sprintf("AS%d", typed)
		}
	case string:
		return normalizeASN(typed)
	case map[string]any:
		for _, key := range []string{"asn", "number", "value"} {
			if s := normalizeASNAny(typed[key]); s != "" {
				return s
			}
		}
	}
	return ""
}

func parseASNOrgString(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	if m := asnPrefixPattern.FindStringSubmatch(raw); len(m) == 2 {
		rest := strings.TrimSpace(raw[len(m[0]):])
		return "AS" + m[1], rest
	}
	return "", raw
}

func isTwoLetterCode(v string) bool {
	v = strings.TrimSpace(v)
	if len(v) != 2 {
		return false
	}
	for _, r := range v {
		if (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') {
			return false
		}
	}
	return true
}

func parseIPVersion(ip string) string {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return ""
	}
	if parsed.To4() != nil {
		return "IPv4"
	}
	return "IPv6"
}

func validIPType(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "residential", "isp", "home", "broadband":
		return "residential"
	case "datacenter", "hosting", "idc", "cloud", "server", "business":
		return "datacenter"
	case "mobile", "cellular":
		return "mobile"
	default:
		return ""
	}
}

func parseIPProfileJSON(provider string, doc map[string]any) ipProviderProfile {
	p := ipProviderProfile{Provider: provider, Status: StatusOK}
	if status := strings.ToLower(nestedString(doc, "status")); status == "fail" || status == "error" {
		p.Status = StatusUnknown
		p.Error = firstNonEmpty(nestedString(doc, "message"), "provider returned failure status")
		return p
	}
	p.IP = nestedString(doc, "ip", "query", "ipAddress", "ip_address")
	conn := mapField(doc, "connection")
	p.Hostname = nestedString(doc, "hostname", "host")
	p.Domain = firstNonEmpty(nestedString(doc, "connection.domain", "domain"), nestedString(conn, "domain"))
	p.Region = firstNonEmpty(nestedString(doc, "region", "region_name", "regionName", "stateProv", "province"), nestedString(conn, "region"))
	p.RegionCode = nestedString(doc, "region_code", "regionCode", "stateProvCode")
	p.City = nestedString(doc, "city", "city_name", "cityName")
	p.Postal = nestedString(doc, "postal", "postalCode", "zip_code", "zip")
	p.Continent = nestedString(doc, "continent", "continent_name", "continentName")
	p.ContinentCode = nestedString(doc, "continent_code", "continentCode")
	p.Timezone = nestedString(doc, "timezone.id", "timezone", "time_zone", "tz")
	if p.Timezone == "" {
		if tz, ok := doc["timezone"].(string); ok {
			p.Timezone = strings.TrimSpace(tz)
		}
	}

	// Country: prefer the two-letter code from any source, keep the full name
	// separately. UI/store projections expect the code in the country field.
	rawCountry := nestedString(doc, "country")
	countryCode := nestedString(doc, "country_code", "countryCode")
	countryName := nestedString(doc, "country_name", "countryName")
	if isTwoLetterCode(countryCode) {
		p.Country = strings.ToUpper(countryCode)
	} else if isTwoLetterCode(rawCountry) {
		p.Country = strings.ToUpper(rawCountry)
	} else {
		p.Country = rawCountry
	}
	if countryName != "" {
		p.CountryName = countryName
	} else if rawCountry != "" && !isTwoLetterCode(rawCountry) {
		p.CountryName = rawCountry
	}

	// Coordinates.
	lat := nestedFloatPtr(doc, "lat", "latitude")
	lon := nestedFloatPtr(doc, "lon", "lng", "longitude")
	if loc := nestedString(doc, "loc"); loc != "" && (lat == nil || lon == nil) {
		parts := strings.SplitN(loc, ",", 2)
		if len(parts) == 2 {
			if v, ok := parseFloat(parts[0]); ok {
				lat = new(v)
			}
			if v, ok := parseFloat(parts[1]); ok {
				lon = new(v)
			}
		}
	}
	p.Lat, p.Lon = lat, lon

	// ASN/org/ISP. Providers encode these differently:
	//   ipinfo:  org="AS15169 Google LLC"
	//   ip-api:  as="AS15169 Google LLC", org="Google Public DNS", isp="Google LLC"
	//   ipwho:   connection={asn:15169, org, isp, domain}
	//   ippure:  asn=4837, asOrganization="China Unicom ..."
	asn := firstNonEmpty(normalizeASNAny(doc["asn"]), normalizeASNAny(nestedValue(doc, "connection.asn")))
	asOrg := ""
	if asn == "" {
		asn = firstNonEmpty(normalizeASN(nestedString(doc, "as", "asn")), normalizeASN(nestedString(conn, "asn")))
	}
	if rawAS := nestedString(doc, "as"); rawAS != "" {
		if parsedASN, org := parseASNOrgString(rawAS); parsedASN != "" {
			if asn == "" {
				asn = parsedASN
			}
			if asOrg == "" {
				asOrg = org
			}
		}
	}
	if rawOrg := nestedString(conn, "org"); rawOrg != "" && asOrg == "" {
		asOrg = rawOrg
	}
	if rawOrg := nestedString(doc, "asOrganization", "organization", "company"); rawOrg != "" && asOrg == "" {
		asOrg = rawOrg
	}
	org := nestedString(doc, "org", "organisation", "organization", "company")
	if org != "" {
		if parsedASN, stripped := parseASNOrgString(org); parsedASN != "" {
			if asn == "" {
				asn = parsedASN
			}
			if asOrg == "" {
				asOrg = stripped
			}
			org = stripped
		}
	}
	p.ASN = asn
	p.ASOrg = asOrg
	p.Org = firstNonEmpty(org, asOrg)
	p.ISP = firstNonEmpty(nestedString(conn, "isp"), nestedString(doc, "isp"), nestedString(doc, "asOrganization"), p.Org)

	// Explicit IP type string (skip ipwho.is's "IPv4"/"IPv6" transport type).
	rawType := nestedString(doc, "type", "ip_type", "ipType", "usage_type")
	if parsedType := validIPType(rawType); parsedType != "" {
		p.IPType = parsedType
	}
	p.IsResidential = nestedBoolPtr(doc, "isResidential", "is_residential", "residential")
	p.IsBroadcast = nestedBoolPtr(doc, "isBroadcast", "is_broadcast", "broadcast")
	p.IsDatacenter = nestedBoolPtr(doc, "is_datacenter", "isDatacenter", "datacenter", "is_hosting")

	// Threat and proxy flags. ip-api exposes proxy/hosting/mobile;
	// ip2location exposes is_proxy; ipwho.is may expose a security object on
	// paid plans; ipapi.is-style responses use is_* keys.
	sec := mapField(doc, "security")
	p.Proxy = firstBoolPtr(
		nestedBoolPtr(doc, "proxy", "is_proxy", "isProxy"),
		nestedBoolPtr(sec, "proxy"),
	)
	p.VPN = firstBoolPtr(
		nestedBoolPtr(doc, "vpn", "is_vpn", "isVpn"),
		nestedBoolPtr(sec, "vpn"),
	)
	p.Tor = firstBoolPtr(
		nestedBoolPtr(doc, "tor", "is_tor", "isTor"),
		nestedBoolPtr(sec, "tor"),
	)
	p.Hosting = firstBoolPtr(
		nestedBoolPtr(doc, "hosting", "is_hosting", "isHosting"),
		nestedBoolPtr(sec, "hosting"),
	)
	p.Relay = nestedBoolPtr(sec, "relay")
	p.Mobile = firstBoolPtr(
		nestedBoolPtr(doc, "mobile", "is_mobile", "isMobile"),
		nestedBoolPtr(sec, "mobile"),
	)
	p.Threat = firstBoolPtr(
		nestedBoolPtr(doc, "threat", "is_threat", "isThreat", "is_abuser", "isAbuser"),
		nestedBoolPtr(sec, "threat"),
	)

	// Fraud/risk score (0 = clean, 100 = worst). ippure's fraudScore is the
	// primary public source; accept common aliases from other providers.
	if score := nestedFloatPtr(doc, "fraudScore", "fraud_score", "riskScore", "risk_score",
		"scamalyticsScore", "scamalytics_score", "abuse_score"); score != nil {
		p.FraudScore = score
	}
	return p
}

func firstBoolPtr(values ...*bool) *bool {
	for _, v := range values {
		if v != nil {
			return v
		}
	}
	return nil
}

func nestedValue(doc map[string]any, key string) any {
	v, _ := lookupPath(doc, key)
	return v
}

func parseIPProfileResponse(provider string, status int, body []byte) ipProviderProfile {
	if status < 200 || status >= 300 {
		return ipProviderProfile{Provider: provider, Status: statusFromHTTP(status), Error: fmt.Sprintf("HTTP %d", status)}
	}
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		return ipProviderProfile{Provider: provider, Status: StatusError, Error: "invalid JSON response"}
	}
	return parseIPProfileJSON(provider, doc)
}

// fetchIPProfiles queries every configured provider URL against one inspection
// session. A failing provider is recorded in sources/evidence and does not
// abort the remaining providers. Results keep configured target order.
func (e *Engine) fetchIPProfiles(ctx context.Context, session Provider, checkID string) ([]ipProviderProfile, []string, Response) {
	targets := e.cfg.Targets[checkID]
	if len(targets) == 0 {
		return nil, nil, Response{Status: StatusError, Data: map[string]any{}, Evidence: "no configured target"}
	}
	profiles := make([]ipProviderProfile, 0, len(targets))
	urls := make([]string, 0, len(targets))
	transportErrors := 0
	lastHTTPStatus := 0
	var lastErr error
	seenProvider := map[string]int{}
	for _, rawURL := range targets {
		label := providerLabel(rawURL)
		if n := seenProvider[label]; n > 0 {
			seenProvider[label] = n + 1
			label = fmt.Sprintf("%s#%d", label, n+1)
		} else {
			seenProvider[label] = 1
		}
		urls = append(urls, rawURL)
		if err := e.guard.check(rawURL); err != nil {
			profiles = append(profiles, ipProviderProfile{Provider: label, Status: StatusError, Error: detection.SanitizeEvidence(err.Error())})
			transportErrors++
			lastErr = err
			continue
		}
		body, _, status, err := e.fetch(ctx, session, rawURL)
		if err != nil {
			profiles = append(profiles, ipProviderProfile{Provider: label, Status: StatusError, Error: detection.SanitizeEvidence(err.Error())})
			transportErrors++
			lastErr = err
			continue
		}
		lastHTTPStatus = status
		profiles = append(profiles, parseIPProfileResponse(label, status, body))
	}
	okCount := 0
	for _, p := range profiles {
		if p.Status == StatusOK {
			okCount++
		}
	}
	if okCount > 0 {
		return profiles, urls, Response{}
	}
	// Every provider failed: preserve HTTP semantics from the last response
	// (403 -> blocked, 5xx -> unknown), or report transport error when no
	// provider produced an HTTP status.
	if lastHTTPStatus == 0 {
		if lastErr != nil {
			return profiles, urls, errorResponse(lastErr)
		}
		return profiles, urls, Response{Status: StatusError, Data: map[string]any{}, Evidence: "all providers failed"}
	}
	status := statusFromHTTP(lastHTTPStatus)
	return profiles, urls, Response{
		Status:   status,
		Data:     map[string]any{},
		Evidence: evidenceFor(status, lastHTTPStatus, fmt.Sprintf("all %d providers failed (transport errors: %d)", len(profiles), transportErrors)),
	}
}

type mergedIPProfile struct {
	ipProviderProfile
	IPVersion string
}

func mergeIPProfiles(profiles []ipProviderProfile) mergedIPProfile {
	m := mergedIPProfile{}
	for _, p := range profiles {
		if p.Status != StatusOK {
			continue
		}
		if m.Provider == "" {
			m.Provider = p.Provider
		}
		m.IP = firstNonEmpty(m.IP, p.IP)
		m.Hostname = firstNonEmpty(m.Hostname, p.Hostname)
		m.ASN = firstNonEmpty(m.ASN, p.ASN)
		m.ASOrg = firstNonEmpty(m.ASOrg, p.ASOrg)
		m.ISP = firstNonEmpty(m.ISP, p.ISP)
		m.Org = firstNonEmpty(m.Org, p.Org)
		m.Domain = firstNonEmpty(m.Domain, p.Domain)
		m.IPType = firstNonEmpty(m.IPType, p.IPType)
		m.Country = firstNonEmpty(m.Country, p.Country)
		m.CountryName = firstNonEmpty(m.CountryName, p.CountryName)
		m.Region = firstNonEmpty(m.Region, p.Region)
		m.RegionCode = firstNonEmpty(m.RegionCode, p.RegionCode)
		m.City = firstNonEmpty(m.City, p.City)
		m.Postal = firstNonEmpty(m.Postal, p.Postal)
		m.Continent = firstNonEmpty(m.Continent, p.Continent)
		m.ContinentCode = firstNonEmpty(m.ContinentCode, p.ContinentCode)
		m.Timezone = firstNonEmpty(m.Timezone, p.Timezone)
		if m.Lat == nil && p.Lat != nil {
			m.Lat = p.Lat
		}
		if m.Lon == nil && p.Lon != nil {
			m.Lon = p.Lon
		}
		if m.FraudScore == nil && p.FraudScore != nil {
			m.FraudScore = p.FraudScore
		}
		if m.IsResidential == nil && p.IsResidential != nil {
			m.IsResidential = p.IsResidential
		}
		if m.IsBroadcast == nil && p.IsBroadcast != nil {
			m.IsBroadcast = p.IsBroadcast
		}
		if m.IsDatacenter == nil && p.IsDatacenter != nil {
			m.IsDatacenter = p.IsDatacenter
		}
		if m.Proxy == nil && p.Proxy != nil {
			m.Proxy = p.Proxy
		}
		if m.VPN == nil && p.VPN != nil {
			m.VPN = p.VPN
		}
		if m.Tor == nil && p.Tor != nil {
			m.Tor = p.Tor
		}
		if m.Hosting == nil && p.Hosting != nil {
			m.Hosting = p.Hosting
		}
		if m.Relay == nil && p.Relay != nil {
			m.Relay = p.Relay
		}
		if m.Mobile == nil && p.Mobile != nil {
			m.Mobile = p.Mobile
		}
		if m.Threat == nil && p.Threat != nil {
			m.Threat = p.Threat
		}
	}
	if m.IPType == "" {
		switch {
		case m.IsResidential != nil && *m.IsResidential:
			m.IPType = "residential"
		case m.IsResidential != nil && !*m.IsResidential:
			m.IPType = "datacenter"
		case m.Mobile != nil && *m.Mobile:
			m.IPType = "mobile"
		case m.IsDatacenter != nil && *m.IsDatacenter:
			m.IPType = "datacenter"
		case m.Hosting != nil && *m.Hosting:
			m.IPType = "datacenter"
		case m.IsDatacenter != nil && !*m.IsDatacenter:
			m.IPType = "residential"
		case m.Hosting != nil && !*m.Hosting:
			// A provider that explicitly reports "not hosting" is describing a
			// consumer/residential address; without this the panel shows no IP
			// type even though the provider answered the question.
			m.IPType = "residential"
		}
	}
	if m.Proxy == nil {
		var derived *bool
		for _, flag := range []*bool{m.VPN, m.Tor, m.Relay} {
			if flag != nil {
				v := derived != nil && *derived || *flag
				derived = new(v)
			}
		}
		if derived != nil {
			m.Proxy = derived
		}
	}
	if m.Threat == nil {
		var derived *bool
		for _, flag := range []*bool{m.Proxy, m.VPN, m.Tor, m.Relay} {
			if flag != nil {
				v := derived != nil && *derived || *flag
				derived = new(v)
			}
		}
		if derived != nil {
			m.Threat = derived
		}
	}
	m.IPVersion = parseIPVersion(m.IP)
	return m
}

func profileSources(profiles []ipProviderProfile) map[string]any {
	out := make(map[string]any, len(profiles))
	for _, p := range profiles {
		entry := map[string]any{"status": p.Status}
		if p.Status != StatusOK {
			if p.Error != "" {
				entry["error"] = p.Error
			}
			out[p.Provider] = entry
			continue
		}
		if p.Country != "" {
			entry["country"] = p.Country
		}
		if p.ASN != "" {
			entry["asn"] = p.ASN
		}
		if p.ISP != "" {
			entry["isp"] = p.ISP
		}
		if p.IPType != "" {
			entry["type"] = p.IPType
		}
		if p.FraudScore != nil {
			entry["fraudScore"] = *p.FraudScore
		}
		if p.Proxy != nil {
			entry["proxy"] = *p.Proxy
		}
		out[p.Provider] = entry
	}
	return out
}

func ipProfilePropertiesData(m mergedIPProfile, profiles []ipProviderProfile) map[string]any {
	data := map[string]any{
		"sources": profileSources(profiles),
	}
	if m.IP != "" {
		data["ip"] = m.IP
	}
	if m.IPVersion != "" {
		data["ipVersion"] = m.IPVersion
	}
	if m.Hostname != "" {
		data["hostname"] = m.Hostname
	}
	if m.ASN != "" {
		data["asn"] = m.ASN
	}
	if m.ASOrg != "" {
		data["asOrg"] = m.ASOrg
	}
	if m.ISP != "" {
		data["isp"] = m.ISP
	}
	if m.Org != "" {
		data["org"] = m.Org
	}
	if m.Domain != "" {
		data["domain"] = m.Domain
	}
	if m.IPType != "" {
		data["type"] = m.IPType
	}
	if m.Country != "" {
		data["country"] = m.Country
	}
	if m.CountryName != "" {
		data["countryName"] = m.CountryName
	}
	if m.Region != "" {
		data["region"] = m.Region
	}
	if m.RegionCode != "" {
		data["regionCode"] = m.RegionCode
	}
	if m.City != "" {
		data["city"] = m.City
	}
	if m.Postal != "" {
		data["postalCode"] = m.Postal
	}
	if m.Continent != "" {
		data["continent"] = m.Continent
	}
	if m.ContinentCode != "" {
		data["continentCode"] = m.ContinentCode
	}
	if m.Timezone != "" {
		data["timezone"] = m.Timezone
	}
	if m.Lat != nil {
		data["lat"] = *m.Lat
	}
	if m.Lon != nil {
		data["lon"] = *m.Lon
	}
	if m.FraudScore != nil {
		data["fraudScore"] = *m.FraudScore
	}
	if m.IsResidential != nil {
		data["isResidential"] = *m.IsResidential
	}
	if m.IsBroadcast != nil {
		data["isBroadcast"] = *m.IsBroadcast
	}
	if m.IsResidential != nil || m.IsBroadcast != nil {
		if m.IsResidential != nil {
			data["isResidential"] = *m.IsResidential
		}
		if m.IsBroadcast != nil {
			native := !*m.IsBroadcast
			data["native"] = native
		}
	}
	if m.Proxy != nil {
		data["proxy"] = *m.Proxy
	}
	if m.VPN != nil {
		data["vpn"] = *m.VPN
	}
	if m.Tor != nil {
		data["tor"] = *m.Tor
	}
	if m.Hosting != nil {
		data["hosting"] = *m.Hosting
	}
	if m.Relay != nil {
		data["relay"] = *m.Relay
	}
	if m.Mobile != nil {
		data["mobile"] = *m.Mobile
	}
	if m.Threat != nil {
		data["threat"] = *m.Threat
	}
	return data
}

func ipProfileGeolocationData(m mergedIPProfile, profiles []ipProviderProfile) map[string]any {
	data := map[string]any{
		"sources": profileSources(profiles),
	}
	if m.Country != "" {
		data["country"] = m.Country
	}
	if m.CountryName != "" {
		data["countryName"] = m.CountryName
	}
	if m.Region != "" {
		data["region"] = m.Region
	}
	if m.RegionCode != "" {
		data["regionCode"] = m.RegionCode
	}
	if m.City != "" {
		data["city"] = m.City
	}
	if m.Postal != "" {
		data["postalCode"] = m.Postal
	}
	if m.Continent != "" {
		data["continent"] = m.Continent
	}
	if m.ContinentCode != "" {
		data["continentCode"] = m.ContinentCode
	}
	if m.Timezone != "" {
		data["tz"] = m.Timezone
		data["timezone"] = m.Timezone
	}
	if m.Lat != nil {
		data["lat"] = *m.Lat
	}
	if m.Lon != nil {
		data["lon"] = *m.Lon
	}
	if m.IP != "" {
		data["ip"] = m.IP
	}
	return data
}
