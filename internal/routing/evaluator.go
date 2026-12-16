// Package routing evaluates tenant route rules against a synthetic test input.
//
// P5-2 is read-only: it validates rules at write time in the store and answers
// "where would this domain/IP/port go?" without touching any data-plane
// runtime. Rendering rules into Mihomo is P5-3.
package routing

import (
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"

	"haomesh/internal/model"
)

const (
	// ReasonMatched means an enabled rule matched. ReasonNoRule means no rule
	// matched and the default DIRECT target applies.
	ReasonMatched = "matched"
	ReasonNoRule  = "no_rule"

	DirectName = "DIRECT"
	RejectName = "REJECT"
	ProxyName  = "PROXY"

	// DefaultNoRuleTrust is reported when no rule matches: DIRECT imposes no
	// trust floor, which is expressed as the loosest class.
	DefaultNoRuleTrust = "T4"
)

// Input is one synthetic destination to evaluate. Domain should be a DNS name;
// IP an IPv4/IPv6 literal; Port an explicit destination port. At least one is
// required. A rule only matches when its matcher type has a corresponding
// input: domain rules need Domain, ip_cidr rules need IP, port rules need Port.
type Input struct {
	Domain   string
	IP       string
	Port     *int
	Country  string
	Geosite  []string
	SourceIP string
}

// RuleRef is the matched rule identity returned to callers.
type RuleRef struct {
	ID       string
	Name     string
	Priority int
}

// Result is the tester outcome. TargetName is the pool name, or DIRECT/REJECT
// for built-in targets. TargetTrustClass is set only for pool targets.
type Result struct {
	Matched          bool
	Rule             *RuleRef
	TargetType       string
	TargetID         string
	TargetName       string
	TargetNodeIDs    []string
	TargetTag        string
	MinTrustClass    string
	Reason           string
	TargetTrustClass string
}

// Evaluate returns the first enabled match in ascending priority (ties by id).
// It is pure: callers may pass any rule slice; the input is not mutated. When
// no rule matches the result is DIRECT with reason no_rule.
func Evaluate(rules []model.RouteRule, in Input) Result {
	ordered := append([]model.RouteRule(nil), rules...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Priority != ordered[j].Priority {
			return ordered[i].Priority < ordered[j].Priority
		}
		return ordered[i].ID < ordered[j].ID
	})

	for i := range ordered {
		rule := &ordered[i]
		if !rule.Enabled {
			continue
		}
		if !matchRule(rule.Match, in) {
			continue
		}
		return Result{
			Matched:          true,
			Rule:             &RuleRef{ID: rule.ID, Name: rule.Name, Priority: rule.Priority},
			TargetType:       rule.TargetType,
			TargetID:         rule.TargetID,
			TargetName:       targetName(rule),
			TargetNodeIDs:    rule.TargetNodeIDs,
			TargetTag:        rule.TargetTag,
			MinTrustClass:    rule.MinTrustClass,
			Reason:           ReasonMatched,
			TargetTrustClass: targetTrustClass(rule),
		}
	}

	return Result{
		Matched:       false,
		TargetType:    model.RouteTargetDirect,
		TargetName:    DirectName,
		MinTrustClass: DefaultNoRuleTrust,
		Reason:        ReasonNoRule,
	}
}

func matchRule(m model.RouteMatch, in Input) bool {
	switch m.Type {
	case model.RouteMatchDomain:
		return in.Domain != "" && strings.EqualFold(in.Domain, m.Value)
	case model.RouteMatchDomainSuffix:
		domain := strings.ToLower(in.Domain)
		if domain == "" {
			return false
		}
		suffix := strings.ToLower(m.Value)
		return domain == suffix || strings.HasSuffix(domain, "."+suffix)
	case model.RouteMatchIPCIDR:
		if in.IP == "" {
			return false
		}
		ip := net.ParseIP(in.IP)
		if ip == nil {
			return false
		}
		_, network, err := net.ParseCIDR(m.Value)
		if err != nil {
			return false
		}
		return network.Contains(ip)
	case model.RouteMatchPort:
		if in.Port == nil {
			return false
		}
		port, err := strconv.Atoi(m.Value)
		if err != nil {
			return false
		}
		return port == *in.Port
	case model.RouteMatchGeoIP:
		return in.Country != "" && strings.EqualFold(in.Country, m.Value)
	case model.RouteMatchGeoSite:
		for _, category := range in.Geosite {
			if strings.EqualFold(strings.TrimSpace(category), m.Value) {
				return true
			}
		}
		return false
	case model.RouteMatchSourceIP:
		if in.SourceIP == "" {
			return false
		}
		ip := net.ParseIP(in.SourceIP)
		if ip == nil {
			return false
		}
		_, network, err := net.ParseCIDR(m.Value)
		if err != nil {
			return false
		}
		return network.Contains(ip)
	default:
		// Unknown matcher types are rejected at write time. If one exists in
		// the database anyway, it must not silently capture traffic.
		return false
	}
}

func targetName(rule *model.RouteRule) string {
	switch rule.TargetType {
	case model.RouteTargetDirect:
		return DirectName
	case model.RouteTargetReject:
		return RejectName
	case model.RouteTargetProxy:
		return ProxyName
	case model.RouteTargetTag:
		return rule.TargetTag
	case model.RouteTargetNodes:
		if rule.TargetName != "" {
			return rule.TargetName
		}
		return fmt.Sprintf("%d nodes", len(rule.TargetNodeIDs))
	case model.RouteTargetGroup:
		if rule.TargetGroup != "" {
			return rule.TargetGroup
		}
		if rule.TargetName != "" {
			return rule.TargetName
		}
		return ProxyName
	default:
		if rule.TargetName != "" {
			return rule.TargetName
		}
		// A pool deleted after the rule was created leaves a dangling target
		// (no polymorphic FK). Surface the id rather than an empty label.
		return rule.TargetID
	}
}

func targetTrustClass(rule *model.RouteRule) string {
	if rule.TargetType == model.RouteTargetPool {
		return rule.TargetTrustClass
	}
	return ""
}
