package inspection

import (
	"encoding/json"
	"testing"
)

// realProviderPayloads are unmodified responses captured from the default
// providers. They pin field mapping for the shapes actually served in 2026:
// ip-api uses `as`, ipwho.is nests connection, ipinfo packs org as
// "AS15169 Name", ippure uses asOrganization/isResidential.
var realProviderPayloads = map[string]string{
	"ip-api":    `{"status":"success","country":"China","countryCode":"CN","region":"GX","regionName":"Guangxi","city":"Liuzhou","zip":"545000","lat":24.3255,"lon":109.415,"timezone":"Asia/Shanghai","isp":"China Unicom Guangxi Province Network","org":"","as":"AS4837 CHINA UNICOM China169 Backbone","asname":"CHINA169-Backbone","mobile":false,"proxy":false,"hosting":false,"query":"171.37.207.129"}`,
	"ipwho.is":  `{"ip":"2408:825c:8e5:fcc0:81fd:f43c:31e3:10","success":true,"type":"IPv6","continent":"Asia","continent_code":"AS","country":"China","country_code":"CN","region":"Beijing","region_code":"BJ","city":"Beijing","latitude":39.9074752,"longitude":116.3972298,"postal":"102600","connection":{"asn":4837,"org":"China Unicom","isp":"CHINA UNICOM China169 Backbone","domain":"chinaunicom.cn"},"timezone":{"id":"Asia/Shanghai"}}`,
	"ipinfo.io": `{"ip":"171.37.207.129","city":"Nanning","region":"Guangxi","country":"CN","loc":"22.8167,108.3167","org":"AS4837 CHINA UNICOM China169 Backbone","postal":"530000","timezone":"Asia/Shanghai"}`,
	"ippure":    `{"ip":"117.182.164.127","asn":9808,"asOrganization":"China Mobile Communications Corporation","country":"China","countryCode":"CN","region":"Guangxi","regionCode":"GX","city":"Nanning","timezone":"Asia/Shanghai","longitude":"108.31667","latitude":"22.81667","postalCode":"530000","fraudScore":1,"isResidential":true,"isBroadcast":false}`,
}

func parseFixture(t *testing.T, name string) ipProviderProfile {
	t.Helper()
	raw, ok := realProviderPayloads[name]
	if !ok {
		t.Fatalf("no fixture %q", name)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return parseIPProfileJSON(name, doc)
}

// TestParseIPProfileRealProviders covers the fields the node detail panel shows,
// so a provider schema drift fails here instead of silently blanking the UI.
func TestParseIPProfileRealProviders(t *testing.T) {
	t.Run("ip-api", func(t *testing.T) {
		p := parseFixture(t, "ip-api")
		if p.Status != StatusOK {
			t.Fatalf("status = %s (%s)", p.Status, p.Error)
		}
		if p.IP != "171.37.207.129" || p.ASN != "AS4837" || p.ASOrg != "CHINA UNICOM China169 Backbone" {
			t.Fatalf("ip/asn/asOrg = %q/%q/%q", p.IP, p.ASN, p.ASOrg)
		}
		if p.ISP != "China Unicom Guangxi Province Network" {
			t.Fatalf("isp = %q", p.ISP)
		}
		if p.Country != "CN" || p.CountryName != "China" || p.Region != "GX" || p.City != "Liuzhou" || p.Postal != "545000" {
			t.Fatalf("geo = %q/%q/%q/%q/%q", p.Country, p.CountryName, p.Region, p.City, p.Postal)
		}
		if p.Lat == nil || p.Lon == nil || *p.Lat != 24.3255 || *p.Lon != 109.415 {
			t.Fatalf("coords = %v/%v", p.Lat, p.Lon)
		}
		if p.Timezone != "Asia/Shanghai" {
			t.Fatalf("timezone = %q", p.Timezone)
		}
		if p.Proxy == nil || *p.Proxy || p.Hosting == nil || *p.Hosting || p.Mobile == nil || *p.Mobile {
			t.Fatalf("flags proxy/hosting/mobile = %v/%v/%v, want false/false/false", p.Proxy, p.Hosting, p.Mobile)
		}
	})

	t.Run("ipwho.is", func(t *testing.T) {
		p := parseFixture(t, "ipwho.is")
		if p.ASN != "AS4837" || p.ASOrg != "China Unicom" {
			t.Fatalf("asn/asOrg = %q/%q", p.ASN, p.ASOrg)
		}
		if p.ISP != "CHINA UNICOM China169 Backbone" {
			t.Fatalf("isp = %q", p.ISP)
		}
		if p.Domain != "chinaunicom.cn" {
			t.Fatalf("domain = %q", p.Domain)
		}
		if p.Country != "CN" || p.CountryName != "China" || p.ContinentCode != "AS" {
			t.Fatalf("country = %q/%q/%q", p.Country, p.CountryName, p.ContinentCode)
		}
		if p.Timezone != "Asia/Shanghai" {
			t.Fatalf("timezone = %q", p.Timezone)
		}
		if p.IPType != "" {
			t.Fatalf("ipwho transport type leaked into ip type: %q", p.IPType)
		}
	})

	t.Run("ipinfo.io", func(t *testing.T) {
		p := parseFixture(t, "ipinfo.io")
		if p.ASN != "AS4837" || p.ASOrg != "CHINA UNICOM China169 Backbone" {
			t.Fatalf("asn/asOrg = %q/%q", p.ASN, p.ASOrg)
		}
		if p.Lat == nil || p.Lon == nil || *p.Lat != 22.8167 || *p.Lon != 108.3167 {
			t.Fatalf("loc parsing = %v/%v", p.Lat, p.Lon)
		}
		if p.Country != "CN" || p.City != "Nanning" {
			t.Fatalf("country/city = %q/%q", p.Country, p.City)
		}
	})

	t.Run("ippure", func(t *testing.T) {
		p := parseFixture(t, "ippure")
		if p.ASN != "AS9808" || p.ASOrg != "China Mobile Communications Corporation" {
			t.Fatalf("asn/asOrg = %q/%q", p.ASN, p.ASOrg)
		}
		if p.FraudScore == nil || *p.FraudScore != 1 {
			t.Fatalf("fraudScore = %v", p.FraudScore)
		}
		if p.IsResidential == nil || !*p.IsResidential {
			t.Fatalf("isResidential = %v", p.IsResidential)
		}
		if p.IsBroadcast == nil || *p.IsBroadcast {
			t.Fatalf("isBroadcast = %v", p.IsBroadcast)
		}
		if p.Lat == nil || p.Lon == nil || *p.Lat != 22.81667 || *p.Lon != 108.31667 {
			t.Fatalf("coords = %v/%v", p.Lat, p.Lon)
		}
		if p.Country != "CN" || p.CountryName != "China" {
			t.Fatalf("country = %q/%q", p.Country, p.CountryName)
		}
	})
}

// TestMergedProfileFillsFieldsAcrossProviders proves a single failing or thin
// provider no longer leaves the merged profile empty.
func TestMergedProfileFillsFieldsAcrossProviders(t *testing.T) {
	profiles := []ipProviderProfile{
		{Provider: "ippure", Status: StatusError, Error: `Get "https://my.ippure.com/v1/info": EOF`},
		parseFixture(t, "ip-api"),
		parseFixture(t, "ipwho.is"),
		parseFixture(t, "ipinfo.io"),
	}
	merged := mergeIPProfiles(profiles)
	for _, tc := range []struct{ name, got string }{
		{"ip", merged.IP},
		{"asn", merged.ASN},
		{"asOrg", merged.ASOrg},
		{"isp", merged.ISP},
		{"domain", merged.Domain},
		{"country", merged.Country},
		{"countryName", merged.CountryName},
		{"region", merged.Region},
		{"city", merged.City},
		{"postal", merged.Postal},
		{"timezone", merged.Timezone},
	} {
		if tc.got == "" {
			t.Fatalf("merged %s is empty; profiles=%+v", tc.name, profiles)
		}
	}
	if merged.IPType == "" {
		t.Fatal("merged ip type is empty")
	}
	if merged.Proxy == nil {
		t.Fatal("merged proxy flag is nil")
	}
	if merged.Lat == nil || merged.Lon == nil {
		t.Fatal("merged coordinates are nil")
	}
}
