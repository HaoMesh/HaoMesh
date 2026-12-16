package model

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"unicode"
)

const (
	PoolStrategySelect      = "select"
	PoolStrategyURLTest     = "url-test"
	PoolStrategyFallback    = "fallback"
	PoolStrategyLoadBalance = "load-balance"

	// DefaultPoolMaxNodes bounds a rendered pool. The DB CHECK accepts
	// 1..20000; the API defaults to 5000.
	DefaultPoolMaxNodes = 5000
	MaxPoolNodes        = 20000

	DefaultPoolListenAddr = "0.0.0.0"
	DefaultPoolMinTrust   = "T4"

	maxPoolNameLen = 128

	// MaxPoolDailyQuotaBytes caps a pool's per-user daily quota at 1 PiB. Zero
	// means unlimited.
	MaxPoolDailyQuotaBytes int64 = 1 << 50
	// MaxPoolRateLimitBPS caps a pool's per-user rate limit at 10 Gbps. Zero
	// means unlimited.
	MaxPoolRateLimitBPS int64 = 10_000_000_000
)

var (
	ErrPoolPortInUse         = errors.New("pool listen port is already in use")
	ErrInvalidPoolQuery      = errors.New("invalid pool query")
	ErrInvalidPoolListenAddr = errors.New("invalid pool listen address")
	ErrInvalidPoolListenPort = errors.New("invalid pool listen port")
)

// ValidatePoolName applies the same safety rules as the gateway renderer:
// non-empty, bounded, no surrounding whitespace, commas, CR/LF or control
// characters (the name becomes a YAML proxy-group reference and MATCH target).
func ValidatePoolName(name string) error {
	if name == "" {
		return errors.New("pool name is required")
	}
	if len(name) > maxPoolNameLen {
		return fmt.Errorf("pool name must be at most %d bytes", maxPoolNameLen)
	}
	if strings.TrimSpace(name) != name {
		return errors.New("pool name must not have leading or trailing whitespace")
	}
	if strings.ContainsAny(name, ",\r\n") {
		return errors.New("pool name must not contain ',', CR or LF")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return errors.New("pool name must not contain control characters")
		}
	}
	return nil
}

// ValidatePoolListenAddr accepts an IPv4/IPv6 address or "*" (Mihomo
// bind-address). Hostnames are rejected because the renderer binds directly.
func ValidatePoolListenAddr(addr string) error {
	if addr == "" {
		return errors.New("pool listen address is required")
	}
	if strings.TrimSpace(addr) != addr {
		return errors.New("pool listen address must not have leading or trailing whitespace")
	}
	if addr != "*" && net.ParseIP(addr) == nil {
		return fmt.Errorf("pool listen address %q must be an IP address or \"*\"", addr)
	}
	return nil
}

// ValidPoolStrategy reports whether s is one of the Mihomo group strategies a
// P4 pool can request.
func ValidPoolStrategy(s string) bool {
	switch s {
	case PoolStrategySelect, PoolStrategyURLTest, PoolStrategyFallback, PoolStrategyLoadBalance:
		return true
	default:
		return false
	}
}

// ValidPoolTrustClass reports whether s is T0..T4.
func ValidPoolTrustClass(s string) bool {
	switch s {
	case "T0", "T1", "T2", "T3", "T4":
		return true
	default:
		return false
	}
}

// ValidPoolLBStrategy reports whether s is a supported pool load-balancing
// strategy. The empty string means "inherit / not configured".
func ValidPoolLBStrategy(s string) bool {
	switch s {
	case "", "consistent-hashing", "round-robin", "sticky-sessions":
		return true
	default:
		return false
	}
}

// ValidRouteTargetStrategy reports whether s is a supported route rule target
// strategy. The empty string means "default".
func ValidRouteTargetStrategy(s string) bool {
	switch s {
	case "", "url-test", "sticky-sessions", "consistent-hashing", "round-robin", "fallback", "select":
		return true
	default:
		return false
	}
}
