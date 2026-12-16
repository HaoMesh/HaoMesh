// Package dnsname provides pure DNS-name validation shared by storage and
// delivery services without importing either.
package dnsname

import (
	"errors"
	"fmt"
	"strings"
)

const (
	maxHostnameLen  = 253
	maxHostLabelLen = 63
)

// ErrInvalidHostname reports a malformed DNS name.
var ErrInvalidHostname = errors.New("invalid hostname")

// Normalize validates and lowercases a DNS name.
func Normalize(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("%w: hostname is required", ErrInvalidHostname)
	}
	if raw != strings.TrimSpace(raw) {
		return "", fmt.Errorf("%w: hostname must not have leading or trailing whitespace", ErrInvalidHostname)
	}
	name := strings.ToLower(raw)
	if len(name) > maxHostnameLen {
		return "", fmt.Errorf("%w: hostname must be at most %d bytes", ErrInvalidHostname, maxHostnameLen)
	}
	if strings.HasSuffix(name, ".") {
		return "", fmt.Errorf("%w: hostname must not end with '.'", ErrInvalidHostname)
	}
	if strings.Contains(name, "*") {
		return "", fmt.Errorf("%w: wildcard hostnames are not supported", ErrInvalidHostname)
	}
	for _, label := range strings.Split(name, ".") {
		if label == "" {
			return "", fmt.Errorf("%w: hostname has an empty label", ErrInvalidHostname)
		}
		if len(label) > maxHostLabelLen {
			return "", fmt.Errorf("%w: hostname label must be at most %d bytes", ErrInvalidHostname, maxHostLabelLen)
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			allowed := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-'
			if !allowed {
				return "", fmt.Errorf("%w: hostname may contain only letters, digits, '.' and '-'", ErrInvalidHostname)
			}
			if c == '-' && (i == 0 || i == len(label)-1) {
				return "", fmt.Errorf("%w: hostname label must not start or end with '-'", ErrInvalidHostname)
			}
		}
	}
	return name, nil
}

// NormalizePattern validates and lowercases either an exact DNS name or a
// subdomain wildcard pattern (+.<domain> or *.<domain>) used by DNS/DoH policies.
func NormalizePattern(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("%w: hostname is required", ErrInvalidHostname)
	}
	if raw != strings.TrimSpace(raw) {
		return "", fmt.Errorf("%w: hostname must not have leading or trailing whitespace", ErrInvalidHostname)
	}
	lower := strings.ToLower(raw)
	for _, prefix := range []string{"+.", "*."} {
		if strings.HasPrefix(lower, prefix) {
			suffix := strings.TrimPrefix(lower, prefix)
			if !strings.Contains(suffix, ".") {
				return "", fmt.Errorf("%w: wildcard hostname must include a domain and TLD", ErrInvalidHostname)
			}
			normalized, err := Normalize(suffix)
			if err != nil {
				return "", err
			}
			return prefix + normalized, nil
		}
	}
	return Normalize(raw)
}
