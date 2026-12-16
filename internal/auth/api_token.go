package auth

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
)

const APITokenPrefix = "nh_"

// Supported API token permission scopes.
const (
	ScopeSourcesRead    = "sources:read"
	ScopeSourcesWrite   = "sources:write"
	ScopeNodesRead      = "nodes:read"
	ScopeNodesWrite     = "nodes:write"
	ScopeDetectionRead  = "detection:read"
	ScopeDetectionWrite = "detection:write"
	ScopeRoutingRead    = "routing:read"
	ScopeRoutingWrite   = "routing:write"
	ScopeSharesRead     = "shares:read"
	ScopeSharesWrite    = "shares:write"
	ScopePoolsRead      = "pools:read"
	ScopePoolsWrite     = "pools:write"
	ScopeAdminAll       = "admin:all"
)

var allScopes = []string{
	ScopeSourcesRead,
	ScopeSourcesWrite,
	ScopeNodesRead,
	ScopeNodesWrite,
	ScopeDetectionRead,
	ScopeDetectionWrite,
	ScopeRoutingRead,
	ScopeRoutingWrite,
	ScopeSharesRead,
	ScopeSharesWrite,
	ScopePoolsRead,
	ScopePoolsWrite,
	ScopeAdminAll,
}

// AllAPIScopes returns the canonical list of supported API token scopes.
func AllAPIScopes() []string {
	out := make([]string, len(allScopes))
	copy(out, allScopes)
	return out
}

// ValidAPIScope reports whether scope is recognized.
func ValidAPIScope(scope string) bool {
	return slices.Contains(allScopes, scope)
}

// NormalizeAPIScopes validates, trims, and deduplicates scope names preserving canonical order.
func NormalizeAPIScopes(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("at least one scope is required")
	}
	seen := make(map[string]struct{}, len(raw))
	for _, entry := range raw {
		s := strings.TrimSpace(strings.ToLower(entry))
		if s == "" {
			continue
		}
		if !ValidAPIScope(s) {
			return nil, fmt.Errorf("unsupported scope %q", entry)
		}
		seen[s] = struct{}{}
	}
	if len(seen) == 0 {
		return nil, fmt.Errorf("at least one scope is required")
	}
	out := make([]string, 0, len(seen))
	for _, s := range allScopes {
		if _, ok := seen[s]; ok {
			out = append(out, s)
		}
	}
	return out, nil
}

// HasAPIScope checks whether held scopes satisfy required.
// `admin:all` satisfies any scope, and `<domain>:write` implies `<domain>:read`.
func HasAPIScope(held []string, required string) bool {
	if required == "" {
		return true
	}
	impliedWrite := ""
	if domain, action, ok := strings.Cut(required, ":"); ok && action == "read" {
		impliedWrite = domain + ":write"
	}
	for _, s := range held {
		if s == ScopeAdminAll || s == required {
			return true
		}
		if impliedWrite != "" && s == impliedWrite {
			return true
		}
	}
	return false
}

// NewAPIToken generates an external API bearer token (`nh_...`), its display prefix,
// and its SHA-256 hash. Only the hash is stored in PostgreSQL.
func NewAPIToken() (token, prefix, hash string, err error) {
	raw := make([]byte, TokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", "", "", fmt.Errorf("generate api token: %w", err)
	}
	token = APITokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	if len(token) > 12 {
		prefix = token[:12] + "..."
	} else {
		prefix = token
	}
	return token, prefix, HashSessionToken(token), nil
}
