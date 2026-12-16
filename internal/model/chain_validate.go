package model

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

const (
	ChainRoleEntry = "entry"
	ChainRoleRelay = "relay"
	ChainRoleExit  = "exit"

	// MinChainHops and MaxChainHops bound an ordered chain. Two hops is the
	// smallest useful entry -> exit link; more than eight is rejected to keep
	// render and latency predictable.
	MinChainHops = 2
	MaxChainHops = 8

	maxChainNameLen = 128
)

// ErrChainNameTaken means another chain in the same tenant already uses the
// name. Names are a per-tenant human key, not an identity.
var ErrChainNameTaken = errors.New("chain name is already in use")

// ValidateChainName applies the same safety rules as pool names: bounded,
// non-empty, no surrounding whitespace, no comma/CR/LF or control characters.
func ValidateChainName(name string) error {
	if name == "" {
		return errors.New("chain name is required")
	}
	if len(name) > maxChainNameLen {
		return fmt.Errorf("chain name must be at most %d bytes", maxChainNameLen)
	}
	if strings.TrimSpace(name) != name {
		return errors.New("chain name must not have leading or trailing whitespace")
	}
	if strings.ContainsAny(name, ",\r\n") {
		return errors.New("chain name must not contain ',', CR or LF")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return errors.New("chain name must not contain control characters")
		}
	}
	return nil
}

// ValidChainRole reports whether role is entry, relay or exit.
func ValidChainRole(role string) bool {
	switch role {
	case ChainRoleEntry, ChainRoleRelay, ChainRoleExit:
		return true
	default:
		return false
	}
}
