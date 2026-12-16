package routing

import (
	"errors"
	"testing"

	"nodehub/internal/store"
)

func portPtr(v int) *int { return &v }

func TestEvaluateMatchers(t *testing.T) {
	poolRule := store.RouteRule{
		ID: "pool-1", Name: "pool", Priority: 10, Enabled: true,
		Match:      store.RouteMatch{Type: store.RouteMatchDomain, Value: "api.example.com"},
		TargetType: store.RouteTargetPool,
		TargetID:   "pool-id", TargetName: "Japan", MinTrustClass: "T1",
		TargetTrustClass: "T1",
	}
	suffixRule := store.RouteRule{
		ID: "suffix-1", Name: "suffix", Priority: 20, Enabled: true,
		Match:      store.RouteMatch{Type: store.RouteMatchDomainSuffix, Value: "example.com"},
		TargetType: store.RouteTargetReject, MinTrustClass: "T2",
	}
	cidrRule := store.RouteRule{
		ID: "cidr-1", Name: "cidr", Priority: 5, Enabled: true,
		Match:      store.RouteMatch{Type: store.RouteMatchIPCIDR, Value: "10.0.0.0/8"},
		TargetType: store.RouteTargetDirect, MinTrustClass: "T4",
	}
	portRule := store.RouteRule{
		ID: "port-1", Name: "port", Priority: 1, Enabled: true,
		Match:      store.RouteMatch{Type: store.RouteMatchPort, Value: "443"},
		TargetType: store.RouteTargetReject, MinTrustClass: "T3",
	}
	geoipRule := store.RouteRule{
		ID: "geoip-1", Name: "geoip", Priority: 2, Enabled: true,
		Match:      store.RouteMatch{Type: store.RouteMatchGeoIP, Value: "CN"},
		TargetType: store.RouteTargetDirect, MinTrustClass: "T4",
	}
	geositeRule := store.RouteRule{
		ID: "geosite-1", Name: "geosite", Priority: 3, Enabled: true,
		Match:      store.RouteMatch{Type: store.RouteMatchGeoSite, Value: "category-ads"},
		TargetType: store.RouteTargetReject, MinTrustClass: "T3",
	}
	sourceRule := store.RouteRule{
		ID: "source-1", Name: "source", Priority: 4, Enabled: true,
		Match:      store.RouteMatch{Type: store.RouteMatchSourceIP, Value: "192.0.2.0/24"},
		TargetType: store.RouteTargetDirect, MinTrustClass: "T4",
	}
	rules := []store.RouteRule{poolRule, suffixRule, cidrRule, portRule, geoipRule, geositeRule, sourceRule}

	cases := []struct {
		name       string
		in         Input
		matched    bool
		ruleID     string
		targetType string
		targetName string
		trust      string
		reason     string
	}{
		{
			name: "exact domain", in: Input{Domain: "api.example.com"},
			matched: true, ruleID: "pool-1", targetType: store.RouteTargetPool,
			targetName: "Japan", trust: "T1", reason: ReasonMatched,
		},
		{
			name: "exact domain is case insensitive", in: Input{Domain: "API.Example.COM"},
			matched: true, ruleID: "pool-1", targetType: store.RouteTargetPool,
			targetName: "Japan", trust: "T1", reason: ReasonMatched,
		},
		{
			name: "suffix bare", in: Input{Domain: "example.com"},
			matched: true, ruleID: "suffix-1", targetType: store.RouteTargetReject,
			targetName: RejectName, reason: ReasonMatched,
		},
		{
			name: "suffix subdomain", in: Input{Domain: "a.b.example.com"},
			matched: true, ruleID: "suffix-1", targetType: store.RouteTargetReject,
			targetName: RejectName, reason: ReasonMatched,
		},
		{
			name: "suffix boundary", in: Input{Domain: "notexample.com"},
			matched: false, targetType: store.RouteTargetDirect,
			targetName: DirectName, reason: ReasonNoRule,
		},
		{
			name: "ipv4 cidr", in: Input{IP: "10.1.2.3"},
			matched: true, ruleID: "cidr-1", targetType: store.RouteTargetDirect,
			targetName: DirectName, reason: ReasonMatched,
		},
		{
			name: "ipv4 outside cidr", in: Input{IP: "192.0.2.1"},
			matched: false, targetType: store.RouteTargetDirect,
			targetName: DirectName, reason: ReasonNoRule,
		},
		{
			name: "port", in: Input{Port: portPtr(443)},
			matched: true, ruleID: "port-1", targetType: store.RouteTargetReject,
			targetName: RejectName, reason: ReasonMatched,
		},
		{
			name: "geoip country", in: Input{Country: "cn"},
			matched: true, ruleID: "geoip-1", targetType: store.RouteTargetDirect,
			targetName: DirectName, reason: ReasonMatched,
		},
		{
			name: "geosite category", in: Input{Geosite: []string{"apple", "category-ads"}},
			matched: true, ruleID: "geosite-1", targetType: store.RouteTargetReject,
			targetName: RejectName, reason: ReasonMatched,
		},
		{
			name: "source cidr", in: Input{SourceIP: "192.0.2.44"},
			matched: true, ruleID: "source-1", targetType: store.RouteTargetDirect,
			targetName: DirectName, reason: ReasonMatched,
		},
		{
			name: "domain input does not match cidr or port", in: Input{Domain: "other.org"},
			matched: false, targetType: store.RouteTargetDirect,
			targetName: DirectName, reason: ReasonNoRule,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Evaluate(rules, tc.in)
			if got.Matched != tc.matched {
				t.Fatalf("matched = %v, want %v", got.Matched, tc.matched)
			}
			if got.Reason != tc.reason {
				t.Fatalf("reason = %q, want %q", got.Reason, tc.reason)
			}
			if got.TargetType != tc.targetType || got.TargetName != tc.targetName {
				t.Fatalf("target = %s/%s, want %s/%s", got.TargetType, got.TargetName, tc.targetType, tc.targetName)
			}
			if tc.ruleID == "" {
				if got.Rule != nil {
					t.Fatalf("unexpected rule %+v", got.Rule)
				}
				return
			}
			if got.Rule == nil || got.Rule.ID != tc.ruleID {
				t.Fatalf("rule = %+v, want %s", got.Rule, tc.ruleID)
			}
			if tc.trust != "" && got.TargetTrustClass != tc.trust {
				t.Fatalf("targetTrustClass = %q, want %q", got.TargetTrustClass, tc.trust)
			}
		})
	}
}

func TestEvaluatePriorityAndDisabled(t *testing.T) {
	rules := []store.RouteRule{
		{ID: "b", Name: "b", Priority: 10, Enabled: true,
			Match:      store.RouteMatch{Type: store.RouteMatchDomainSuffix, Value: "example.com"},
			TargetType: store.RouteTargetDirect, MinTrustClass: "T4"},
		{ID: "a", Name: "a", Priority: 10, Enabled: true,
			Match:      store.RouteMatch{Type: store.RouteMatchDomain, Value: "api.example.com"},
			TargetType: store.RouteTargetReject, MinTrustClass: "T4"},
		{ID: "disabled", Name: "disabled", Priority: 0, Enabled: false,
			Match:      store.RouteMatch{Type: store.RouteMatchDomain, Value: "api.example.com"},
			TargetType: store.RouteTargetReject, MinTrustClass: "T0"},
	}
	// Same priority: id order picks "a" before "b". The disabled priority-0
	// exact rule must be skipped instead of capturing the domain.
	got := Evaluate(rules, Input{Domain: "api.example.com"})
	if got.Rule == nil || got.Rule.ID != "a" {
		t.Fatalf("first match = %+v, want rule a", got.Rule)
	}

	// A disabled sole match falls through to no_rule.
	only := []store.RouteRule{{ID: "d", Name: "d", Priority: 0, Enabled: false,
		Match:      store.RouteMatch{Type: store.RouteMatchDomain, Value: "x.test"},
		TargetType: store.RouteTargetReject, MinTrustClass: "T0"}}
	got = Evaluate(only, Input{Domain: "x.test"})
	if got.Matched || got.TargetType != store.RouteTargetDirect || got.Reason != ReasonNoRule {
		t.Fatalf("disabled match = %+v", got)
	}
	if got.MinTrustClass != DefaultNoRuleTrust {
		t.Fatalf("no-rule trust = %q, want %q", got.MinTrustClass, DefaultNoRuleTrust)
	}
}

func TestEvaluateDirectAndRejectLabels(t *testing.T) {
	direct := []store.RouteRule{{ID: "dir", Name: "dir", Priority: 1, Enabled: true,
		Match:      store.RouteMatch{Type: store.RouteMatchDomain, Value: "direct.test"},
		TargetType: store.RouteTargetDirect, MinTrustClass: "T2"}}
	got := Evaluate(direct, Input{Domain: "direct.test"})
	if got.TargetName != DirectName || got.TargetType != store.RouteTargetDirect {
		t.Fatalf("direct = %+v", got)
	}
	if got.TargetTrustClass != "" {
		t.Fatalf("direct targetTrustClass = %q, want empty", got.TargetTrustClass)
	}

	reject := []store.RouteRule{{ID: "rej", Name: "rej", Priority: 1, Enabled: true,
		Match:      store.RouteMatch{Type: store.RouteMatchDomain, Value: "reject.test"},
		TargetType: store.RouteTargetReject, MinTrustClass: "T3"}}
	got = Evaluate(reject, Input{Domain: "reject.test"})
	if got.TargetName != RejectName || got.TargetType != store.RouteTargetReject {
		t.Fatalf("reject = %+v", got)
	}
}

func TestEvaluateDanglingPoolTarget(t *testing.T) {
	rules := []store.RouteRule{{ID: "p", Name: "p", Priority: 1, Enabled: true,
		Match:      store.RouteMatch{Type: store.RouteMatchDomain, Value: "gone.test"},
		TargetType: store.RouteTargetPool, TargetID: "missing-id", MinTrustClass: "T1"}}
	got := Evaluate(rules, Input{Domain: "gone.test"})
	if got.TargetName != "missing-id" {
		t.Fatalf("dangling target name = %q, want the id", got.TargetName)
	}
	if got.TargetTrustClass != "" {
		t.Fatalf("dangling target trust = %q, want empty", got.TargetTrustClass)
	}
}

func TestValidateInput(t *testing.T) {
	if err := ValidateInput(Input{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty input = %v, want ErrInvalidInput", err)
	}
	bad := []Input{
		{Domain: "*.example.com"},
		{Domain: "example.com."},
		{Domain: "example.com:443"},
		{IP: "999.1.1.1"},
		{IP: " 10.0.0.1"},
		{Port: portPtr(0)},
		{Port: portPtr(65536)},
	}
	for _, in := range bad {
		if err := ValidateInput(in); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("%+v = %v, want ErrInvalidInput", in, err)
		}
	}
	for _, in := range []Input{
		{Domain: "example.com"},
		{IP: "2001:db8::1"},
		{Port: portPtr(443)},
		{Domain: "example.com", Port: portPtr(443)},
	} {
		if err := ValidateInput(in); err != nil {
			t.Fatalf("%+v: %v", in, err)
		}
	}
}
