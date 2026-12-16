package model

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Route targets.
const (
	RouteTargetPool   = "pool"
	RouteTargetChain  = "chain"
	RouteTargetProxy  = "proxy"
	RouteTargetGroup  = "group"
	RouteTargetDirect = "direct"
	RouteTargetReject = "reject"
	RouteTargetNodes  = "nodes"
	RouteTargetTag    = "tag"
)

// Route matchers.
const (
	RouteMatchDomain       = "domain"
	RouteMatchDomainSuffix = "domain_suffix"
	RouteMatchIPCIDR       = "ip_cidr"
	RouteMatchPort         = "port"
	RouteMatchGeoIP        = "geoip"
	RouteMatchGeoSite      = "geosite"
	RouteMatchSourceIP     = "source"
)

// Host override scopes.
const (
	HostScopeGlobal = "global"
	HostScopePool   = "pool"
	HostScopeShare  = "share"
)

// CreatePoolInput carries a pool ready for insertion.
type CreatePoolInput struct {
	Name            string
	Expression      string
	SavedQueryID    string
	Strategy        string
	LBStrategy      string
	RouteRuleSetID  string
	MinTrustClass   string
	MaxNodes        int
	ListenAddr      string
	ListenPort      int
	Enabled         bool
	DailyQuotaBytes int64
	RateLimitBPS    int64
	Username        string
	Password        string
}

// UpdatePoolSettingsInput carries optional PATCH fields.
type UpdatePoolSettingsInput struct {
	Name           *string
	Expression     *string
	SavedQueryID   *string
	Strategy       *string
	LBStrategy     *string
	RouteRuleSetID *string
	MinTrustClass  *string
	MaxNodes       *int
	ListenAddr     *string
	ListenPort     *int
	Enabled        *bool
	Username       *string
	Password       *string
}

// Pool is the runtime/delivery view of a proxy pool.
type Pool struct {
	ID              string
	TenantID        string
	Name            string
	Expression      string
	SavedQueryID    string
	Strategy        string
	LBStrategy      string
	RouteRuleSetID  string
	MinTrustClass   string
	MaxNodes        int
	ListenAddr      string
	ListenPort      int
	Enabled         bool
	DailyQuotaBytes int64
	RateLimitBPS    int64
	Username        string
	// Password is the decrypted custom inbound password. It is never
	// serialized by the API; only the preview/reveal path uses it.
	Password          string
	HasCustomPassword bool
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// RouteMatch is the single MVP matcher stored as {"type","value"}.
type RouteMatch struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// UnmarshalJSON decodes a match object strictly; port values may be integers.
func (m *RouteMatch) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return fmt.Errorf("match must be a JSON object: %w", err)
	}
	if fields == nil {
		return errors.New("match must be a JSON object")
	}
	for key := range fields {
		if key != "type" && key != "value" {
			return fmt.Errorf("match has unknown field %q", key)
		}
	}
	rawType, ok := fields["type"]
	if !ok {
		return errors.New("match.type is required")
	}
	var matchType string
	if err := json.Unmarshal(rawType, &matchType); err != nil {
		return errors.New("match.type must be a string")
	}
	rawValue, ok := fields["value"]
	if !ok {
		return errors.New("match.value is required")
	}
	if bytes.Equal(bytes.TrimSpace(rawValue), []byte("null")) {
		return errors.New("match.value must not be null")
	}

	var value string
	if len(bytes.TrimSpace(rawValue)) > 0 && bytes.TrimSpace(rawValue)[0] == '"' {
		if err := json.Unmarshal(rawValue, &value); err != nil {
			return errors.New("match.value must be a string or integer")
		}
	} else {
		if matchType != RouteMatchPort {
			return fmt.Errorf("match.value for %q must be a string", matchType)
		}
		var number json.Number
		dec := json.NewDecoder(bytes.NewReader(rawValue))
		dec.UseNumber()
		if err := dec.Decode(&number); err != nil {
			return errors.New("match.value must be a string or integer")
		}
		if number.String() == "" {
			return errors.New("match.value must be a string or integer")
		}
		value = number.String()
	}
	m.Type = matchType
	m.Value = value
	return nil
}

// RouteRule is a tenant-scoped routing rule with exactly one matcher.
type RouteRule struct {
	ID               string
	TenantID         string
	Name             string
	Priority         int
	RuleSetID        string
	Match            RouteMatch
	TargetType       string
	TargetID         string
	TargetGroup      string
	TargetName       string
	TargetNodeIDs    []string
	TargetTag        string
	TargetStrategy   string
	MinTrustClass    string
	TargetTrustClass string
	Enabled          bool
	Version          int
	SourceLabel      string
	SourceURL        string
	SourceSyncedAt   *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// CreateRouteRuleInput carries one routing rule ready for insertion.
type CreateRouteRuleInput struct {
	Name             string
	Priority         *int
	RuleSetID        string
	Match            RouteMatch
	TargetType       string
	TargetID         string
	TargetGroup      string
	TargetNodeIDs    []string
	TargetTag        string
	TargetStrategy   string
	TargetTrustClass string
	MinTrustClass    string
	Enabled          *bool
	SourceLabel      string
	SourceURL        string
	SourceSyncedAt   *time.Time
}

// UpdateRouteRuleInput is a partial update.
type UpdateRouteRuleInput struct {
	Name             *string
	Priority         *int
	RuleSetID        *string
	Match            *RouteMatch
	TargetType       *string
	TargetID         *string
	TargetGroup      *string
	TargetNodeIDs    *[]string
	TargetTag        *string
	TargetStrategy   *string
	TargetTrustClass string
	MinTrustClass    *string
	Enabled          *bool
	SourceLabel      *string
	SourceURL        *string
	SourceSyncedAt   *time.Time
}

// RouteRulePriority assigns a priority to one existing rule.
type RouteRulePriority struct {
	ID       string
	Priority int
}

// RouteRuleSet is a named collection of route rules.
type RouteRuleSet struct {
	ID          string
	TenantID    string
	Name        string
	Description string
	IsDefault   bool
	RuleCount   int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// CreateRouteRuleSetInput carries one route rule set ready for insertion.
type CreateRouteRuleSetInput struct {
	Name        string
	Description string
	IsDefault   bool
	CopyFromID  string
}

// UpdateRouteRuleSetInput is a partial update.
type UpdateRouteRuleSetInput struct {
	Name        *string
	Description *string
	IsDefault   *bool
}
