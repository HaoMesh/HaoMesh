package model

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"haomesh/internal/dnsname"
)

const (
	maxHostNoteLen     = 1024
	maxHostResolverLen = 253
)

var (
	ErrInvalidHostIP       = errors.New("invalid host ip")
	ErrInvalidHostScope    = errors.New("invalid host scope")
	ErrInvalidHostNote     = errors.New("invalid host note")
	ErrInvalidHostResolver = errors.New("invalid host resolver")
	ErrInvalidHostname     = dnsname.ErrInvalidHostname
)

// HostEntry is a tenant-scoped DNS override.
type HostEntry struct {
	ID             string
	TenantID       string
	Hostname       string
	IP             string
	Resolver       string
	Scope          string
	ScopeID        string
	Enabled        bool
	Note           string
	SourceLabel    string
	SourceURL      string
	SourceSyncedAt *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// CreateHostInput carries one host override ready for insertion.
type CreateHostInput struct {
	Hostname       string
	IP             string
	Resolver       string
	Scope          string
	ScopeID        string
	Enabled        bool
	Note           string
	SourceLabel    string
	SourceURL      string
	SourceSyncedAt *time.Time
}

// UpdateHostInput carries optional PATCH fields.
type UpdateHostInput struct {
	Hostname       *string
	IP             *string
	Resolver       *string
	Scope          *string
	ScopeID        *string
	Enabled        *bool
	Note           *string
	SourceLabel    *string
	SourceURL      *string
	SourceSyncedAt *time.Time
}

// NormalizeHostname validates and lowercases a DNS name.
func NormalizeHostname(raw string) (string, error) { return dnsname.Normalize(raw) }

// NormalizeHostTarget validates hostnames strictly for static IP mappings while
// allowing +.<domain> / *.<domain> wildcard patterns for DoH-only policies.
func NormalizeHostTarget(rawHostname, rawIP, rawResolver string) (string, error) {
	trimmedResolver := strings.TrimSpace(rawResolver)
	trimmedIP := strings.TrimSpace(rawIP)
	if trimmedResolver != "" && (trimmedIP == "" || trimmedIP == "0.0.0.0") {
		return dnsname.NormalizePattern(rawHostname)
	}
	return NormalizeHostname(rawHostname)
}

// NormalizeHostIP parses an IPv4/IPv6 literal and returns its canonical string.
func NormalizeHostIP(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("%w: IP address is required", ErrInvalidHostIP)
	}
	if raw != strings.TrimSpace(raw) {
		return "", fmt.Errorf("%w: IP address must not have leading or trailing whitespace", ErrInvalidHostIP)
	}
	parsed := net.ParseIP(raw)
	if parsed == nil {
		return "", fmt.Errorf("%w: %q is not a valid IPv4 or IPv6 address", ErrInvalidHostIP, raw)
	}
	return parsed.String(), nil
}

// ValidHostScope reports whether scope is one of the supported values.
func ValidHostScope(scope string) bool {
	switch scope {
	case HostScopeGlobal, HostScopePool, HostScopeShare:
		return true
	default:
		return false
	}
}

// ValidateHostScope checks the scope/scope_id pairing.
func ValidateHostScope(scope, scopeID string) error {
	if !ValidHostScope(scope) {
		return fmt.Errorf("%w: scope must be global, pool or share", ErrInvalidHostScope)
	}
	id := strings.TrimSpace(scopeID)
	if scope == HostScopeGlobal {
		if scopeID != "" {
			return fmt.Errorf("%w: global scope must not have a scope id", ErrInvalidHostScope)
		}
		return nil
	}
	if id == "" {
		return fmt.Errorf("%w: %s scope requires a scope id", ErrInvalidHostScope, scope)
	}
	if _, err := uuid.Parse(id); err != nil {
		return fmt.Errorf("%w: scope id must be a UUID", ErrInvalidHostScope)
	}
	return nil
}

// ValidateHostNote rejects control characters and bounds note size.
func ValidateHostNote(note string) error {
	if len(note) > maxHostNoteLen {
		return fmt.Errorf("%w: note must be at most %d bytes", ErrInvalidHostNote, maxHostNoteLen)
	}
	for _, r := range note {
		if unicode.IsControl(r) || r == 0x2028 || r == 0x2029 {
			return fmt.Errorf("%w: note must not contain control characters", ErrInvalidHostNote)
		}
	}
	return nil
}

// NormalizeHostResolver validates the reserved resolver identifier.
func NormalizeHostResolver(raw string) (string, error) {
	if raw != strings.TrimSpace(raw) {
		return "", fmt.Errorf("%w: resolver must not have leading or trailing whitespace", ErrInvalidHostResolver)
	}
	if len(raw) > maxHostResolverLen {
		return "", fmt.Errorf("%w: resolver must be at most %d bytes", ErrInvalidHostResolver, maxHostResolverLen)
	}
	for _, r := range raw {
		if unicode.IsControl(r) || r == 0x2028 || r == 0x2029 {
			return "", fmt.Errorf("%w: resolver must not contain control characters", ErrInvalidHostResolver)
		}
	}
	return raw, nil
}
