package auth

import (
	"strings"
	"testing"
)

func TestNewAPITokenFormat(t *testing.T) {
	token, prefix, hash, err := NewAPIToken()
	if err != nil {
		t.Fatalf("NewAPIToken: %v", err)
	}
	if !strings.HasPrefix(token, APITokenPrefix) {
		t.Fatalf("token = %q, want prefix %q", token, APITokenPrefix)
	}
	if !strings.HasPrefix(prefix, APITokenPrefix) || !strings.HasSuffix(prefix, "...") {
		t.Fatalf("unexpected prefix %q", prefix)
	}
	if len(hash) != 64 || hash != HashSessionToken(token) {
		t.Fatalf("unexpected hash %q", hash)
	}
}

func TestNormalizeAndMatchScopes(t *testing.T) {
	if _, err := NormalizeAPIScopes(nil); err == nil {
		t.Fatal("expected error for empty scopes")
	}
	if _, err := NormalizeAPIScopes([]string{"unknown:scope"}); err == nil {
		t.Fatal("expected error for unsupported scope")
	}
	normalized, err := NormalizeAPIScopes([]string{" SOURCES:WRITE ", "detection:read", "sources:write"})
	if err != nil {
		t.Fatalf("NormalizeAPIScopes: %v", err)
	}
	if len(normalized) != 2 || normalized[0] != ScopeSourcesWrite || normalized[1] != ScopeDetectionRead {
		t.Fatalf("normalized = %v", normalized)
	}

	// write implies read in same domain
	if !HasAPIScope(normalized, ScopeSourcesRead) {
		t.Fatal("sources:write should imply sources:read")
	}
	if HasAPIScope(normalized, ScopeDetectionWrite) {
		t.Fatal("detection:read must not grant detection:write")
	}
	if !HasAPIScope([]string{ScopeAdminAll}, ScopePoolsWrite) {
		t.Fatal("admin:all must satisfy every domain scope")
	}
}
