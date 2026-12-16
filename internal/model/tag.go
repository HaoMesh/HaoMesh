package model

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

const maxTagKeyLen = 128

// TagKey is one namespaced tag key.
type TagKey struct {
	Namespace string
	Value     string
}

func (k TagKey) String() string { return k.Namespace + ":" + k.Value }

var reservedTagNamespaces = map[string]bool{
	"proto": true, "vis": true, "trust": true, "src": true,
	"probe": true, "reachability": true, "country": true,
	"asn": true, "iptype": true, "speed": true,
}

var rangeTagNamespaces = map[string]bool{
	"latency": true, "throughput": true, "score": true,
	"unlock_count": true, "last_seen": true, "last_checked": true,
}

// IsReservedTagNamespace reports whether a tag namespace is reserved.
func IsReservedTagNamespace(namespace string) bool {
	normalized := strings.ToLower(namespace)
	return reservedTagNamespaces[normalized] || rangeTagNamespaces[normalized]
}

// IsRangeTagNamespace reports whether a namespace is reserved for query range filters.
func IsRangeTagNamespace(namespace string) bool {
	return rangeTagNamespaces[strings.ToLower(namespace)]
}

// ReservedTagNamespaceError explains the reservation.
func ReservedTagNamespaceError(namespace, action string) error {
	if rangeTagNamespaces[strings.ToLower(namespace)] {
		return fmt.Errorf("namespace %q is reserved for query range filters and cannot be %s", namespace, action)
	}
	return fmt.Errorf("namespace %q is reserved and cannot be %s", namespace, action)
}

// ValidTagNamespace reports whether a tag namespace is syntactically valid.
func ValidTagNamespace(ns string) bool {
	if ns == "" {
		return false
	}
	for _, r := range ns {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

// TagUsage is one tag in the tenant catalog with the number of non-archived
// nodes currently carrying it.
type TagUsage struct {
	Namespace string `json:"namespace"`
	Value     string `json:"value"`
	System    bool   `json:"system"`
	NodeCount int    `json:"nodeCount"`
}

// TagRuleSuggestion proposes a tag rule derived from the current node catalog.
type TagRuleSuggestion struct {
	Name         string   `json:"name"`
	Condition    string   `json:"condition"`
	Add          []TagKey `json:"add"`
	MatchedNodes int      `json:"matchedNodes"`
	Reason       string   `json:"reason"`
}

// TagRule is a tenant-scoped condition -> tag add/remove rule.
type TagRule struct {
	ID        string
	TenantID  string
	Name      string
	Condition string
	Add       []TagKey
	Remove    []TagKey
	Priority  int
	Enabled   bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// CreateTagRuleInput carries a new rule.
type CreateTagRuleInput struct {
	Name      string
	Condition string
	Add       []TagKey
	Remove    []TagKey
	Priority  *int
	Enabled   *bool
}

// UpdateTagRuleInput is a partial update.
type UpdateTagRuleInput struct {
	Name      *string
	Condition *string
	Add       *[]TagKey
	Remove    *[]TagKey
	Priority  *int
	Enabled   *bool
}

// TagRulePriority assigns a new priority to one existing rule.
type TagRulePriority struct {
	ID       string
	Priority int
}

// ValidateRuleTagActions rejects reserved namespaces, malformed keys,
// duplicates and a key that appears in both add and remove.
func ValidateRuleTagActions(add, remove []TagKey) error {
	if len(add)+len(remove) == 0 {
		return errors.New("tag rule requires at least one add or remove action")
	}
	seenAdd := make(map[string]struct{}, len(add))
	seenRemove := make(map[string]struct{}, len(remove))
	for _, key := range add {
		if err := validateRuleTagKey(key); err != nil {
			return fmt.Errorf("invalid add tag: %w", err)
		}
		s := key.String()
		if _, ok := seenAdd[s]; ok {
			return fmt.Errorf("duplicate add tag %q", s)
		}
		if _, ok := seenRemove[s]; ok {
			return fmt.Errorf("tag %q cannot be both added and removed by one rule", s)
		}
		seenAdd[s] = struct{}{}
	}
	for _, key := range remove {
		if err := validateRuleTagKey(key); err != nil {
			return fmt.Errorf("invalid remove tag: %w", err)
		}
		s := key.String()
		if _, ok := seenRemove[s]; ok {
			return fmt.Errorf("duplicate remove tag %q", s)
		}
		if _, ok := seenAdd[s]; ok {
			return fmt.Errorf("tag %q cannot be both added and removed by one rule", s)
		}
		seenRemove[s] = struct{}{}
	}
	return nil
}

func validateRuleTagKey(key TagKey) error {
	if key.Namespace == "" || key.Value == "" {
		return errors.New("tag namespace and value are required")
	}
	if key.Namespace != strings.TrimSpace(key.Namespace) || key.Value != strings.TrimSpace(key.Value) {
		return errors.New("tag namespace and value must not have surrounding whitespace")
	}
	if IsReservedTagNamespace(key.Namespace) {
		return ReservedTagNamespaceError(key.Namespace, "changed by rules")
	}
	if !ValidTagNamespace(key.Namespace) {
		return fmt.Errorf("tag namespace %q must use lowercase letters, digits, '_' or '-'", key.Namespace)
	}
	if len(key.Namespace)+len(key.Value)+1 > maxTagKeyLen {
		return fmt.Errorf("tag key exceeds %d bytes", maxTagKeyLen)
	}
	if strings.ContainsAny(key.Value, " \t\r\n") {
		return errors.New("tag value must not contain whitespace")
	}
	for _, r := range key.Value {
		if unicode.IsControl(r) {
			return errors.New("tag value must not contain control characters")
		}
	}
	return nil
}
