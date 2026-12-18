package model

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"haomesh/internal/domain"
)

type Node struct {
	ID          string
	Protocol    string
	Server      string
	Port        int
	DisplayName string
	Alias       *string
	Note        *string
	// SortName is the maintained list-name key: alias, primary sighting name,
	// display name, then empty. It is not part of the API response.
	SortName          string
	Visibility        string
	TrustClass        string
	Tier              string
	SourceCategory    string
	Score             float64
	Enabled           bool
	LastSeenAt        time.Time
	LastProbeOK       *bool
	LastProbeAt       *time.Time
	LastCheckedAt     *time.Time
	Tags              []string
	LastLatencyMS     *int
	LastProbeLevel    *int
	LastCountry       string
	LastExitIP        string
	LastThroughputBPS *int64
	// MetricUnlockGranted, MetricUnlockTotal and MetricUnlockRank are the
	// maintained unlock values. They are scanned from nodes.metric_* and are not
	// part of the API response directly; the API projects them onto the
	// inspection unlock fields so display, export and sorting agree.
	MetricUnlockGranted    *int
	MetricUnlockTotal      *int
	MetricUnlockRank       *int
	LastUnlockStatus       string
	LastDetectionAt        *time.Time
	LastInspectionID       string
	LastInspectionAt       *time.Time
	LastInspectionStatus   string
	LastInspectionGranted  int
	LastInspectionTotal    int
	InspectionUnlockStatus string

	// Line configuration is decoded from the nodes JSONB columns. Only the
	// canonical non-secret keys survive because decoding goes through the
	// domain structs; unknown keys (including any accidentally stored
	// credential) are dropped at the store layer.
	Transport domain.Transport
	Security  domain.Security
	Mux       domain.Mux
	Extra     map[string]string
	// DialerProxyNodeID points at another tenant node used as the upstream dialer.
	DialerProxyNodeID string

	IPType              string
	ASN                 *int
	City                string
	Region              string
	ConsecutiveFailures *int
	NextProbeAt         *time.Time
	LastSuccessAt       *time.Time

	TagDetails    []NodeTagDetail
	Sources       []NodeSource
	PrimarySource *NodeSource
	// SourceName is the primary source's sightings.name_in_source. It is the
	// fallback the list uses when Alias is empty. Empty when the node has no
	// sightings.
	SourceName string
}

// NodeTagDetail is one tag with its assignment origin. confidence is nullable
// because no current writer produces it.
type NodeTagDetail struct {
	Key        string   `json:"key"`
	Origin     string   `json:"origin"`
	Confidence *float64 `json:"confidence"`
}

// NodeSource is one source that currently (or previously) sighted a node.
type NodeSource struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	NameInSource string     `json:"nameInSource"`
	Kind         string     `json:"kind"`
	Category     string     `json:"category"`
	ExpiresAt    *time.Time `json:"expiresAt"`
	Active       bool       `json:"active"`
	LastSeenAt   time.Time  `json:"lastSeenAt"`
}

// UpdateNodeInput carries the editable PATCH fields. A nil pointer leaves the
// column untouched; a pointer to an empty string clears alias/note to NULL.
// Enabled is included so one statement can apply a combined
// enabled+alias/note update atomically.
type UpdateNodeInput struct {
	Enabled *bool
	Alias   *string
	Note    *string

	// Endpoint fields. A nil pointer leaves the existing value untouched.
	// Supplying any of these triggers identity recomputation and credential
	// re-sealing in the store layer.
	Protocol  *string
	Server    *string
	Port      *int
	Transport *domain.Transport
	Security  *domain.Security
	Mux       *domain.Mux
	Extra     *map[string]string

	// Credentials are write-only; reads never expose them. A nil pointer keeps
	// the current credential field.
	Method            *string
	UUID              *string
	Username          *string
	Password          *string
	Flow              *string
	DialerProxyNodeID *string
}

// HasEndpointChanges reports whether the update touches identity-relevant
// endpoint or credential fields.
func (in UpdateNodeInput) HasEndpointChanges() bool {
	return in.Protocol != nil || in.Server != nil || in.Port != nil ||
		in.Transport != nil || in.Security != nil || in.Mux != nil || in.Extra != nil ||
		in.Method != nil || in.UUID != nil || in.Username != nil || in.Password != nil || in.Flow != nil ||
		in.DialerProxyNodeID != nil
}

type NodeSortKey string

const (
	NodeSortLastSeen       NodeSortKey = "last_seen"
	NodeSortScore          NodeSortKey = "score"
	NodeSortTier           NodeSortKey = "tier"
	NodeSortTrust          NodeSortKey = "trust"
	NodeSortProtocol       NodeSortKey = "protocol"
	NodeSortName           NodeSortKey = "name"
	NodeSortEnabled        NodeSortKey = "enabled"
	NodeSortReachability   NodeSortKey = "reachability"
	NodeSortLastChecked    NodeSortKey = "last_checked"
	NodeSortSourceCategory NodeSortKey = "source_category"
	NodeSortEndpoint       NodeSortKey = "endpoint"
	NodeSortLatency        NodeSortKey = "latency"
	NodeSortThroughput     NodeSortKey = "throughput"
	NodeSortCountry        NodeSortKey = "country"
	NodeSortUnlock         NodeSortKey = "unlock"
	NodeSortUnlockCount    NodeSortKey = "unlock_count"
)

// NodeSortDir is the sort direction. Both directions place NULL values last.
type NodeSortDir string

const (
	NodeSortAsc  NodeSortDir = "asc"
	NodeSortDesc NodeSortDir = "desc"
)

// NodeGroupKey is the public node-list grouping dimension. Every dimension
// yields a text bucket; country maps a NULL/empty metric_country to the empty
// string, the "unknown" group.
type NodeGroupKey string

const (
	NodeGroupTier           NodeGroupKey = "tier"
	NodeGroupProtocol       NodeGroupKey = "protocol"
	NodeGroupTrust          NodeGroupKey = "trust"
	NodeGroupVisibility     NodeGroupKey = "visibility"
	NodeGroupSourceCategory NodeGroupKey = "source_category"
	NodeGroupCountry        NodeGroupKey = "country"
	NodeGroupEnabled        NodeGroupKey = "enabled"
)

var (
	ErrInvalidSort   = errors.New("invalid sort")
	ErrInvalidDir    = errors.New("invalid dir")
	ErrInvalidCursor = errors.New("invalid cursor")
	// ErrInvalidQuery marks a malformed q expression. The API maps it to 400
	// invalid_query instead of the generic 500 store error.
	ErrInvalidQuery = errors.New("invalid query")
	// ErrInvalidGroupBy marks an unknown grouping dimension. The API maps it
	// to 400 invalid_group_by.
	ErrInvalidGroupBy = errors.New("invalid group by")
	// ErrInvalidGroup marks a group value outside the dimension's domain (an
	// empty value for a non-country dimension, or a non-boolean enabled value).
	// The API maps it to 400 invalid_group.
	ErrInvalidGroup = errors.New("invalid group")
)

type NodeSearchInput struct {
	Query     string
	Limit     int
	Cursor    string
	Sort      NodeSortKey
	Dir       NodeSortDir
	Sort2     NodeSortKey
	Dir2      NodeSortDir
	WithTotal bool
	GroupBy   NodeGroupKey
	Group     string
}

// NodeSearchResult is one page plus an opaque keyset cursor. Total is set only
// when WithTotal was requested.
type NodeSearchResult struct {
	Nodes      []Node
	NextCursor string
	Total      *int64
}

type NodeGroupCount struct {
	Key   string `json:"key"`
	Count int64  `json:"count"`
}

type NodeGroups struct {
	Groups []NodeGroupCount `json:"groups"`
	Total  int64            `json:"total"`
}

type NodeStats struct {
	Total        int64
	Enabled      int64
	Healthy      int64
	Unavailable  int64
	Pending      int64
	NoConclusion int64
	Private      int64
	Public       int64
}

type NodeFacetValue struct {
	Value string `json:"value"`
	Count int64  `json:"count"`
}

// NodeFacets holds every supported dimension. Each dimension is independent:
// its counts always add up to the q-filtered total.
type NodeFacets struct {
	Protocol       []NodeFacetValue `json:"protocol"`
	TrustClass     []NodeFacetValue `json:"trustClass"`
	Tier           []NodeFacetValue `json:"tier"`
	Visibility     []NodeFacetValue `json:"visibility"`
	Enabled        []NodeFacetValue `json:"enabled"`
	SourceCategory []NodeFacetValue `json:"sourceCategory"`
	Reachability   []NodeFacetValue `json:"reachability"`
	Country        []NodeFacetValue `json:"country"`
}

func validNodeSortKey(key NodeSortKey) bool {
	switch key {
	case NodeSortLastSeen, NodeSortScore, NodeSortTier, NodeSortTrust,
		NodeSortProtocol, NodeSortName, NodeSortEnabled, NodeSortReachability,
		NodeSortLastChecked, NodeSortSourceCategory, NodeSortEndpoint,
		NodeSortLatency, NodeSortThroughput, NodeSortCountry, NodeSortUnlock,
		NodeSortUnlockCount:
		return true
	default:
		return false
	}
}

// ParseNodeSort validates a sort query parameter. An empty value selects the
// historical default.
func ParseNodeSort(v string) (NodeSortKey, error) {
	if v == "" {
		return NodeSortLastSeen, nil
	}
	key := NodeSortKey(v)
	if !validNodeSortKey(key) {
		return "", fmt.Errorf("%w: %q", ErrInvalidSort, v)
	}
	return key, nil
}

// ParseNodeSortDir validates a dir query parameter. An empty value selects the
// historical default.
func ParseNodeSortDir(v string) (NodeSortDir, error) {
	if v == "" {
		return NodeSortDesc, nil
	}
	dir := NodeSortDir(v)
	switch dir {
	case NodeSortAsc, NodeSortDesc:
		return dir, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrInvalidDir, v)
	}
}

func validNodeGroupKey(key NodeGroupKey) bool {
	switch key {
	case NodeGroupTier, NodeGroupProtocol, NodeGroupTrust, NodeGroupVisibility,
		NodeGroupSourceCategory, NodeGroupCountry, NodeGroupEnabled:
		return true
	default:
		return false
	}
}

// ParseNodeGroupKey validates a groupBy query parameter. Missing and unknown
// dimensions are both invalid: grouping is only meaningful with an explicit
// dimension.
func ParseNodeGroupKey(v string) (NodeGroupKey, error) {
	key := NodeGroupKey(v)
	if !validNodeGroupKey(key) {
		return "", fmt.Errorf("%w: %q", ErrInvalidGroupBy, v)
	}
	return key, nil
}

// ValidateNodeGroup checks a group value against the dimension's domain. The
// five categorical dimensions accept any non-empty, UTF-8 text value without a
// NUL byte (text columns reject NUL, and invalid UTF-8 would surface as a
// database encoding error); an unknown value simply matches no nodes. Country
// additionally accepts the empty string, which is the unknown-country bucket.
// Enabled only accepts "true"/"false".
func ValidateNodeGroup(key NodeGroupKey, value string) error {
	if !validNodeGroupKey(key) {
		return fmt.Errorf("%w: %q", ErrInvalidGroupBy, key)
	}
	if !utf8.ValidString(value) {
		return fmt.Errorf("%w: group is not valid UTF-8", ErrInvalidGroup)
	}
	if strings.IndexByte(value, 0) >= 0 {
		return fmt.Errorf("%w: group contains a NUL byte", ErrInvalidGroup)
	}
	switch key {
	case NodeGroupEnabled:
		if value != "true" && value != "false" {
			return fmt.Errorf("%w: enabled group must be true or false", ErrInvalidGroup)
		}
	case NodeGroupCountry:
		// The empty string is the unknown-country group.
	default:
		if value == "" {
			return fmt.Errorf("%w: group must not be empty", ErrInvalidGroup)
		}
	}
	return nil
}
